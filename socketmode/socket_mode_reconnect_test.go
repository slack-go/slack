package socketmode

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/internal/wstest"
)

// newSocketModeServer serves apps.connections.open and hands each accepted
// WebSocket connection to the test, in order.
func newSocketModeServer(t *testing.T) (*slack.Client, <-chan *websocket.Conn) {
	t.Helper()
	conns := make(chan *websocket.Conn, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apps.connections.open" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "url": "ws://" + r.Host + "/ws"})
			return
		}
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Error(err)
			return
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		conns <- conn
	}))
	t.Cleanup(server.Close)
	api := slack.New("xoxb-test", slack.OptionAPIURL(server.URL+"/"), slack.OptionAppLevelToken("xapp-test"))
	return api, conns
}

func nextServerConn(t *testing.T, conns <-chan *websocket.Conn) *websocket.Conn {
	t.Helper()
	select {
	case conn := <-conns:
		return conn
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for the client to connect")
		return nil
	}
}

// waitForConnected skips other events, but fails on an incoming error: none of
// these tests break the connection in a way the user needs to hear about.
func waitForConnected(t *testing.T, client *Client, count int) {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case event := <-client.Events:
			require.NotEqual(t, EventTypeIncomingError, event.Type, "unexpected incoming error: %v", event.Data)
			if event.Type != EventTypeConnected {
				continue
			}
			require.Equal(t, count, event.Data.(*ConnectedEvent).ConnectionCount)
			return
		case <-timeout:
			t.Fatalf("timed out waiting for connection %d", count)
		}
	}
}

func TestRunContextReconnects(t *testing.T) {
	closed := make(chan error, 1)
	for _, tt := range []struct {
		name         string
		pingInterval time.Duration
		end          func(ctx context.Context, conn *websocket.Conn)
		// closeHandshake waits for the server's Close, which needs the client's reply.
		closeHandshake bool
	}{
		{
			name: "disconnect request",
			end: func(ctx context.Context, conn *websocket.Conn) {
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"disconnect","reason":"refresh_requested"}`))
			},
		},
		{
			name: "close frame",
			end: func(_ context.Context, conn *websocket.Conn) {
				go func() { closed <- conn.Close(websocket.StatusGoingAway, "bye") }()
			},
			closeHandshake: true,
		},
		{
			name: "dropped connection",
			end:  func(_ context.Context, conn *websocket.Conn) { _ = conn.CloseNow() },
		},
		{
			// The server never pings, so the client gives up on the connection.
			name:         "ping timeout",
			pingInterval: 50 * time.Millisecond,
			end:          func(context.Context, *websocket.Conn) {},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api, conns := newSocketModeServer(t)
			var options []Option
			if tt.pingInterval > 0 {
				options = append(options, OptionPingInterval(tt.pingInterval))
			}
			client := New(api, options...)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			runErr := make(chan error, 1)
			go func() { runErr <- client.RunContext(ctx) }()

			first := nextServerConn(t, conns)
			waitForConnected(t, client, 0)
			tt.end(ctx, first)

			second := nextServerConn(t, conns)
			waitForConnected(t, client, 1)
			if tt.closeHandshake {
				require.NoError(t, <-closed, "the client must answer the close frame")
			}

			cancel()
			select {
			case err := <-runErr:
				require.ErrorIs(t, err, context.Canceled)
			case <-time.After(5 * time.Second):
				t.Fatal("RunContext did not return after cancel")
			}

			// The client drops the connection on shutdown without a close frame.
			readCtx, readCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer readCancel()
			_, _, err := second.Read(readCtx)
			require.Error(t, err)
			require.NotErrorIs(t, err, context.DeadlineExceeded)
			assert.Equal(t, websocket.StatusCode(-1), websocket.CloseStatus(err))
		})
	}
}

func TestRunContextAnswersServerPings(t *testing.T) {
	api, conns := newSocketModeServer(t)
	client := New(api)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runErr := make(chan error, 1)
	go func() { runErr <- client.RunContext(ctx) }()

	conn := nextServerConn(t, conns)
	waitForConnected(t, client, 0)
	// Ping returns once the client's pong arrives, which needs a reader on this side.
	readCtx := conn.CloseRead(ctx)
	pingCtx, pingCancel := context.WithTimeout(readCtx, 5*time.Second)
	defer pingCancel()
	require.NoError(t, conn.Ping(pingCtx))

	cancel()
	require.ErrorIs(t, <-runErr, context.Canceled)
}

// TestRunContextPingsKeepConnectionAlive checks that Slack's WebSocket pings reach
// the ping timeout: pings keep a connection past the interval, and silence ends it.
func TestRunContextPingsKeepConnectionAlive(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const pingInterval = 10 * time.Second
		type serverConn struct {
			*websocket.Conn
			closed <-chan struct{}
		}
		conns := make(chan serverConn, 2)
		dialClient := wstest.PipeClient(t, func(w http.ResponseWriter, r *http.Request) {
			conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
			if err != nil {
				t.Error(err)
				return
			}
			// Read the connection, so pings get their pongs. Returning would close
			// the pipe, so serve until the client closes.
			closed := conn.CloseRead(r.Context()).Done()
			conns <- serverConn{conn, closed}
			<-closed
		})
		open := socketModeHTTPClientFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"url":"ws://slack.test/ws"}`)),
			}, nil
		})
		client := New(slack.New("xoxb-test", slack.OptionHTTPClient(open)),
			OptionDialHTTPClient(dialClient), OptionPingInterval(pingInterval))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		runErr := make(chan error, 1)
		go func() { runErr <- client.RunContext(ctx) }()

		first := <-conns
		require.Equal(t, EventTypeConnecting, (<-client.Events).Type)
		require.Equal(t, EventTypeConnected, (<-client.Events).Type)
		start := time.Now()
		for time.Since(start) < 5*pingInterval {
			time.Sleep(pingInterval / 2)
			require.NoError(t, first.Ping(ctx))
		}
		synctest.Wait()
		require.Empty(t, client.Events, "pings must keep the connection open")

		// Without pings, the client reconnects within two intervals.
		silent := time.Now()
		<-first.closed
		second := <-conns
		assert.LessOrEqual(t, time.Since(silent), 2*pingInterval)
		require.Equal(t, EventTypeConnecting, (<-client.Events).Type)
		event := <-client.Events
		require.Equal(t, EventTypeConnected, event.Type)
		require.Equal(t, 1, event.Data.(*ConnectedEvent).ConnectionCount)

		cancel()
		require.ErrorIs(t, <-runErr, context.Canceled)
		<-second.closed
	})
}
