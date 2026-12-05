package wsconn

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack/internal/wstest"
)

func samePointer(t *testing.T, want, got any) {
	t.Helper()
	assert.Equal(t, reflect.ValueOf(want).Pointer(), reflect.ValueOf(got).Pointer())
}

func TestDefaultDialer(t *testing.T) {
	dialer, err := newDialer(nil)
	require.NoError(t, err)
	require.NotNil(t, dialer.Proxy)
	samePointer(t, http.ProxyFromEnvironment, dialer.Proxy)
	assert.Equal(t, HandshakeTimeout, dialer.HandshakeTimeout)
}

func TestDialerFromHTTPClient(t *testing.T) {
	proxy := func(*http.Request) (*url.URL, error) { return nil, nil }
	dial := func(context.Context, string, string) (net.Conn, error) { return nil, nil }
	dialTLS := func(context.Context, string, string) (net.Conn, error) { return nil, nil }
	tlsConfig := &tls.Config{ServerName: "slack.test"}
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)

	dialer, err := newDialer(&http.Client{
		Transport: &http.Transport{
			Proxy:           proxy,
			DialContext:     dial,
			DialTLSContext:  dialTLS,
			TLSClientConfig: tlsConfig,
		},
		Jar:     jar,
		Timeout: 2 * time.Second,
	})
	require.NoError(t, err)
	samePointer(t, proxy, dialer.Proxy)
	samePointer(t, dial, dialer.NetDialContext)
	samePointer(t, dialTLS, dialer.NetDialTLSContext)
	assert.Same(t, tlsConfig, dialer.TLSClientConfig)
	assert.Same(t, jar, dialer.Jar)
	assert.Equal(t, 2*time.Second, dialer.HandshakeTimeout)
}

func TestDialerFromClientWithoutTransport(t *testing.T) {
	// A nil Transport is http.DefaultTransport, which uses the environment's proxy.
	// As for http.Client, no Timeout means no handshake timeout.
	dialer, err := newDialer(&http.Client{})
	require.NoError(t, err)
	samePointer(t, http.DefaultTransport.(*http.Transport).Proxy, dialer.Proxy)
	assert.Zero(t, dialer.HandshakeTimeout)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDialRejectsOtherTransports(t *testing.T) {
	_, _, err := Dial(t.Context(), "ws://slack.test/ws", Options{HTTPClient: &http.Client{
		Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) { return nil, errors.New("unused") }),
	}})
	require.ErrorContains(t, err, "want *http.Transport")
}

var upgrader = websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

func TestDialThroughProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		typ, message, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(typ, message)
	}))
	t.Cleanup(server.Close)

	tunnels := make(chan string, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			http.Error(w, "CONNECT only", http.StatusMethodNotAllowed)
			return
		}
		tunnels <- r.Host
		target, err := net.Dial("tcp", r.Host)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer target.Close()
		w.WriteHeader(http.StatusOK)
		client, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer client.Close()
		go func() { _, _ = io.Copy(target, buffered) }()
		_, _ = io.Copy(client, target)
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)

	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, _, err := Dial(ctx, "wss"+strings.TrimPrefix(server.URL, "https"), Options{
		HTTPClient: &http.Client{Transport: transport},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	assert.Equal(t, strings.TrimPrefix(server.URL, "https://"), <-tunnels)
	require.NoError(t, conn.WriteJSON(map[string]string{"type": "hello"}))
	_, message, err := conn.ReadMessage()
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"hello"}`, string(message))
}

// hangingClient connects to a server that never answers the handshake.
func hangingClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go func() {
				// Read the request, then wait for the client to give up.
				_, _ = io.Copy(io.Discard, server)
				_ = server.Close()
			}()
			return client, nil
		},
	}}
}

// TestDialHandshakeTimeout covers custom clients. TestDefaultDialer covers the
// default's HandshakeTimeout.
func TestDialHandshakeTimeout(t *testing.T) {
	const contextTimeout = 10 * time.Minute
	for _, tt := range []struct {
		name          string
		clientTimeout time.Duration
		want          time.Duration
	}{
		{name: "client timeout", clientTimeout: 2 * time.Second, want: 2 * time.Second},
		{name: "longer client timeout", clientTimeout: 2 * time.Minute, want: 2 * time.Minute},
		// As for http.Client, the handshake then runs until the context is done.
		{name: "no client timeout", want: contextTimeout},
		{name: "negative client timeout", clientTimeout: -time.Second, want: contextTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), contextTimeout)
				defer cancel()
				start := time.Now()
				_, _, err := Dial(ctx, "ws://slack.test/ws", Options{
					HTTPClient: hangingClient(tt.clientTimeout),
				})
				require.Error(t, err)
				assert.Equal(t, tt.want, time.Since(start))
			})
		})
	}
}

func TestErr(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want error
	}{
		{name: "nil"},
		{
			name: "close frame",
			err:  &websocket.CloseError{Code: websocket.CloseGoingAway, Text: "bye"},
			want: &CloseError{Code: 1001, Reason: "bye"},
		},
		{
			name: "dropped connection",
			err:  &websocket.CloseError{Code: websocket.CloseAbnormalClosure, Text: io.ErrUnexpectedEOF.Error()},
			want: fmt.Errorf("websocket: connection closed without a close frame: %w", io.EOF),
		},
		{name: "message too big", err: websocket.ErrReadLimit, want: ErrMessageTooBig},
		{name: "close sent", err: websocket.ErrCloseSent, want: fmt.Errorf("websocket: %w", net.ErrClosed)},
		{name: "I/O error", err: io.ErrUnexpectedEOF, want: io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := Err(tt.err)
			assert.Equal(t, tt.want, got)
			wstest.RequireNoLibraryError(t, got)
		})
	}
}

func TestCloseErrorText(t *testing.T) {
	assert.Equal(t, "websocket: closed with status 1001: bye", (&CloseError{Code: 1001, Reason: "bye"}).Error())
	assert.Equal(t, "websocket: closed with status 1000", (&CloseError{Code: 1000}).Error())
}

func TestDialHandshakeFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusForbidden)
	}))
	t.Cleanup(server.Close)

	conn, resp, err := Dial(t.Context(), "ws"+strings.TrimPrefix(server.URL, "http"), Options{})
	require.Nil(t, conn)
	require.EqualError(t, err, "websocket: handshake failed with status 403 Forbidden")
	require.NotNil(t, resp)
	assert.Equal(t, http.StatusForbidden, resp.StatusCode)
	wstest.RequireNoLibraryError(t, err)
}

func TestReadErrorsHideLibrary(t *testing.T) {
	for _, tt := range []struct {
		name  string
		serve func(conn *websocket.Conn)
		check func(t *testing.T, err error)
	}{
		{
			name: "close frame",
			serve: func(conn *websocket.Conn) {
				_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseGoingAway, "bye"))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				closeErr, ok := errors.AsType[*CloseError](err)
				require.True(t, ok, "got %v", err)
				assert.Equal(t, &CloseError{Code: 1001, Reason: "bye"}, closeErr)
			},
		},
		{
			name: "message too big",
			serve: func(conn *websocket.Conn) {
				_ = conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello"}`))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, ErrMessageTooBig)
			},
		},
		{
			name:  "dropped connection",
			serve: func(*websocket.Conn) {},
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, io.EOF)
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				tt.serve(conn)
			}))
			t.Cleanup(server.Close)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conn, _, err := Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), Options{ReadLimit: 8})
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.Close() })
			require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
			_, _, err = conn.ReadMessage()
			err = Err(err)
			tt.check(t, err)
			wstest.RequireNoLibraryError(t, err)
		})
	}
}

func TestDecodeJSON(t *testing.T) {
	for _, tt := range []struct {
		name    string
		message string
		want    string
		wantErr error
	}{
		{name: "object", message: `{"type":"hello"}`, want: `{"type":"hello"}`},
		{name: "trailing data", message: `{"type":"hello"} trailing`, want: `{"type":"hello"}`},
		{name: "empty", message: ``, wantErr: io.ErrUnexpectedEOF},
		{name: "whitespace", message: ` `, wantErr: io.ErrUnexpectedEOF},
		{name: "truncated", message: `{"type":`, wantErr: io.ErrUnexpectedEOF},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var got json.RawMessage
			err := DecodeJSON([]byte(tt.message), &got)
			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(got))
		})
	}

	var got json.RawMessage
	_, ok := errors.AsType[*json.SyntaxError](DecodeJSON([]byte(`}not json{`), &got))
	assert.True(t, ok, "malformed JSON must return a *json.SyntaxError")
}

func TestReadLimit(t *testing.T) {
	assert.Equal(t, int64(0), readLimit(0))
	assert.Equal(t, int64(0), readLimit(-5))
	assert.Equal(t, int64(128), readLimit(128))
}
