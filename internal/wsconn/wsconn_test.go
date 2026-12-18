package wsconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack/internal/wstest"
)

func TestDefaultClient(t *testing.T) {
	assert.Equal(t, HandshakeTimeout, defaultClient.Timeout)
	transport, ok := defaultClient.Transport.(*http.Transport)
	require.True(t, ok)
	assert.NotSame(t, http.DefaultTransport, transport)
	require.NotNil(t, transport.Proxy)
	assert.Equal(t,
		reflect.ValueOf(http.ProxyFromEnvironment).Pointer(),
		reflect.ValueOf(transport.Proxy).Pointer())
}

func TestDialThroughProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		typ, message, err := conn.Read(r.Context())
		if err != nil {
			return
		}
		_ = conn.Write(r.Context(), typ, message)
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
	t.Cleanup(func() { _ = conn.CloseNow() })

	assert.Equal(t, strings.TrimPrefix(server.URL, "https://"), <-tunnels)
	require.NoError(t, WriteJSON(ctx, conn, map[string]string{"type": "hello"}))
	_, message, err := conn.Read(ctx)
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

// TestDialHandshakeTimeout covers custom clients. TestDefaultClient covers the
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
				require.ErrorIs(t, err, context.DeadlineExceeded)
				assert.Equal(t, tt.want, time.Since(start))
			})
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

func TestErr(t *testing.T) {
	for _, tt := range []struct {
		name string
		err  error
		want error
	}{
		{name: "nil"},
		{
			name: "close frame",
			err:  fmt.Errorf("failed to get reader: %w", websocket.CloseError{Code: websocket.StatusGoingAway, Reason: "bye"}),
			want: &CloseError{Code: 1001, Reason: "bye"},
		},
		{
			name: "message too big",
			err:  fmt.Errorf("read limited at 11 bytes: %w", websocket.ErrMessageTooBig),
			want: ErrMessageTooBig,
		},
		{
			name: "dropped connection",
			err:  fmt.Errorf("failed to read frame header: %w", io.EOF),
			want: fmt.Errorf("failed to read frame header: %w", io.EOF),
		},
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
		serve func(ctx context.Context, conn *websocket.Conn)
		check func(t *testing.T, err error)
	}{
		{
			name: "close frame",
			serve: func(_ context.Context, conn *websocket.Conn) {
				_ = conn.Close(websocket.StatusGoingAway, "bye")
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
			serve: func(ctx context.Context, conn *websocket.Conn) {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"hello"}`))
			},
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, ErrMessageTooBig)
			},
		},
		{
			name:  "dropped connection",
			serve: func(context.Context, *websocket.Conn) {},
			check: func(t *testing.T, err error) {
				t.Helper()
				require.ErrorIs(t, err, io.EOF)
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.CloseNow() }()
				tt.serve(r.Context(), conn)
			}))
			t.Cleanup(server.Close)

			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			conn, _, err := Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), Options{ReadLimit: 8})
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.CloseNow() })
			_, _, err = conn.Read(ctx)
			err = Err(err)
			tt.check(t, err)
			wstest.RequireNoLibraryError(t, err)
		})
	}
}

func TestReadLimit(t *testing.T) {
	assert.Equal(t, int64(-1), readLimit(0))
	assert.Equal(t, int64(-1), readLimit(-5))
	assert.Equal(t, int64(128), readLimit(128))
}
