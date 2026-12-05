package socketmode

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
)

type socketModeHTTPClientFunc func(*http.Request) (*http.Response, error)

func (f socketModeHTTPClientFunc) Do(r *http.Request) (*http.Response, error) { return f(r) }

// delayedReadConn holds a failed read until release is closed. It closes reading
// when a read starts after the handshake response, so the test can cancel while the
// receiver is inside a network read.
type delayedReadConn struct {
	net.Conn
	reading     chan struct{}
	failed      chan struct{}
	release     <-chan struct{}
	handshake   []byte
	readingOnce sync.Once
	failedOnce  sync.Once
}

func (c *delayedReadConn) Read(p []byte) (int, error) {
	handshakeDone := bytes.Contains(c.handshake, []byte("\r\n\r\n"))
	if handshakeDone {
		c.readingOnce.Do(func() { close(c.reading) })
	}
	n, err := c.Conn.Read(p)
	if !handshakeDone {
		c.handshake = append(c.handshake, p[:n]...)
	}
	if err != nil {
		c.failedOnce.Do(func() { close(c.failed) })
		<-c.release
	}
	return n, err
}

func TestRunContextWaitsForMessageReceiver(t *testing.T) {
	stopServer := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("upgrade local WebSocket: %v", err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		<-stopServer
	}))
	defer server.Close()
	defer close(stopServer)
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")

	synctest.Test(t, func(t *testing.T) {
		reading, failed, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
		var releaseOnce sync.Once
		defer releaseOnce.Do(func() { close(release) })
		transport := socketModeHTTPClientFunc(func(*http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader(fmt.Sprintf(`{"ok":true,"url":%q}`, wsURL))),
			}, nil
		})
		dialClient := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := (&net.Dialer{}).DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return &delayedReadConn{Conn: conn, reading: reading, failed: failed, release: release}, nil
		}}}
		client := New(slack.New("token", slack.OptionHTTPClient(transport)), OptionDialHTTPClient(dialClient))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var runError error
		done := make(chan struct{})
		go func() {
			runError = client.RunContext(ctx)
			close(done)
		}()
		for event := range client.Events {
			require.NotEqual(t, EventTypeConnectionError, event.Type, "local connection failed: %v", event.Data)
			if event.Type == EventTypeConnected {
				break
			}
		}
		// A receiver that hasn't started reading can return as soon as ctx is
		// canceled, so cancel only once it is inside a read.
		<-reading
		cancel()
		<-failed
		synctest.Wait()
		select {
		case <-done:
			t.Error("RunContext returned before its event-producing receiver exited")
		default:
		}
		releaseOnce.Do(func() { close(release) })
		<-done
		require.ErrorIs(t, runError, context.Canceled)
	})
}
