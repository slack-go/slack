package slack

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack/internal/wstest"

	"github.com/slack-go/slack/internal/wsconn"
)

func TestRTMGetInfoZeroValue(t *testing.T) {
	var rtm RTM
	if info := rtm.GetInfo(); info != nil {
		t.Fatalf("GetInfo() = %v, want nil", info)
	}
}

func TestRTMGetInfoConcurrent(t *testing.T) {
	rtm := New("test-token").NewRTM()
	defer rtm.pingDeadman.Stop()
	var wg sync.WaitGroup
	wg.Go(func() {
		for range 1000 {
			// The connection manager uses this lock when replacing the info.
			rtm.mu.Lock()
			rtm.info = &Info{Team: &Team{ID: "T1"}}
			rtm.mu.Unlock()
		}
	})
	for range 1000 {
		_ = rtm.GetInfo()
	}
	wg.Wait()
}

// Slack API docs: https://docs.slack.dev/reference/events/group_rename/
func TestRTMGroupRenameCreated(t *testing.T) {
	for _, test := range []struct {
		name    string
		created string
		want    int64
	}{
		{"documented timestamp", `1360782804`, 1360782804},
		{"observed live timestamp", `1794131905`, 1794131905},
		{"beyond int32", `2147483648`, 2147483648},
	} {
		t.Run(test.name, func(t *testing.T) {
			rtm := New("test-token").NewRTM()
			defer rtm.pingDeadman.Stop()
			channelJSON := `{"id":"G02ELGNBH","name":"new_name","created":` + test.created + `}`
			rtm.handleRawEvent(json.RawMessage(`{"type":"group_rename","channel":` + channelJSON + `}`))

			event := <-rtm.IncomingEvents
			require.Equal(t, "group_rename", event.Type)
			rename, ok := event.Data.(*GroupRenameEvent)
			require.True(t, ok)
			require.Equal(t, "G02ELGNBH", rename.Group.ID)
			require.Equal(t, "new_name", rename.Group.Name)
			require.Equal(t, test.want, rename.Group.Created)

			encoded, err := json.Marshal(rename.Group)
			require.NoError(t, err)
			require.JSONEq(t, channelJSON, string(encoded))
		})
	}
}

// Slack API docs: https://docs.slack.dev/apis/events-api/#event-type-structure
func TestRTMGroupRenameEventTimestamp(t *testing.T) {
	const base = `{"type":"group_rename","channel":{"id":"G02ELGNBH","name":"new_name","created":1360782804}`
	for _, test := range []struct {
		name           string
		fields         string
		timestamp      string
		eventTimestamp string
		wantFields     string
	}{
		{"both timestamps", `,"ts":"1654751900.000001","event_ts":"1654751965.000300"`, "1654751900.000001", "1654751965.000300", `,"ts":"1654751900.000001","event_ts":"1654751965.000300"`},
		{"legacy timestamp only", `,"ts":"1654751900.000001"`, "1654751900.000001", "", `,"ts":"1654751900.000001"`},
		{"event timestamp only", `,"event_ts":"1654751965.000300"`, "", "1654751965.000300", `,"ts":"","event_ts":"1654751965.000300"`},
	} {
		t.Run(test.name, func(t *testing.T) {
			rtm := New("test-token").NewRTM()
			defer rtm.pingDeadman.Stop()
			rtm.handleRawEvent(json.RawMessage(base + test.fields + `}`))

			event := <-rtm.IncomingEvents
			require.Equal(t, "group_rename", event.Type)
			rename, ok := event.Data.(*GroupRenameEvent)
			require.True(t, ok)
			require.Equal(t, test.timestamp, rename.Timestamp)
			require.Equal(t, test.eventTimestamp, rename.EventTimestamp)

			encoded, err := json.Marshal(rename)
			require.NoError(t, err)
			require.JSONEq(t, base+test.wantFields+`}`, string(encoded))
		})
	}
}

type tlsConnContextKey struct{}

func TestRTMIncomingEventsTruncatedStream(t *testing.T) {
	truncate := make(chan struct{})
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tlsConn := r.Context().Value(tlsConnContextKey{}).(*tls.Conn)
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.CloseNow() }()
		<-truncate
		// End the TCP write side partway through a TLS record header, while
		// leaving the read side open to accept the client's ping messages.
		tcp := tlsConn.NetConn().(*net.TCPConn)
		if _, err := tcp.Write([]byte{0x17, 0x03}); err != nil {
			t.Error(err)
			return
		}
		if err := tcp.CloseWrite(); err != nil {
			t.Error(err)
			return
		}
		// Keep accepting pings: a successful write does not establish that the
		// client's read side is healthy.
		for {
			if _, _, err := conn.Read(r.Context()); err != nil {
				return
			}
		}
	}))
	// The handler needs the TLS connection under the hijacked WebSocket.
	server.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, tlsConnContextKey{}, c)
	}
	server.StartTLS()
	t.Cleanup(server.Close)

	conn, _, err := wsconn.Dial(context.Background(), "wss"+strings.TrimPrefix(server.URL, "https"), wsconn.Options{HTTPClient: server.Client()})
	close(truncate)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.CloseNow() })

	rtm := New("test-token").NewRTM()
	t.Cleanup(func() { rtm.pingDeadman.Stop() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		for {
			select {
			case <-rtm.forcePing:
				if err := wsconn.WriteJSON(ctx, conn, Ping{Type: "ping"}); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		_ = conn.CloseNow()
		<-pingDone
	})

	require.NotPanics(t, func() {
		err = rtm.handleIncomingEvents(ctx, conn, make(chan json.RawMessage, 1))
	})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Len(t, rtm.IncomingEvents, 1)
	event := <-rtm.IncomingEvents
	require.Equal(t, "incoming_error", event.Type)
	incomingErr, ok := event.Data.(*IncomingEventError)
	require.True(t, ok)
	require.ErrorIs(t, incomingErr.ErrorObj, io.ErrUnexpectedEOF)
}

func TestRTMIncomingEventsEmptyFrames(t *testing.T) {
	const hello = `{"type":"hello"}`
	const message = `{"type":"message","text":"still connected"}`
	repeatedFrames := append(make([][]byte, 1024), []byte(hello))

	for _, tt := range []struct {
		name     string
		frames   [][]byte
		messages []string
	}{
		{name: "isolated empty frame", frames: [][]byte{nil, []byte(hello)}, messages: []string{hello}},
		{name: "repeated empty frames", frames: repeatedFrames, messages: []string{hello}},
		{name: "empty and incomplete frames between messages", frames: [][]byte{nil, []byte(hello), []byte(" "), []byte("{"), []byte(message)}, messages: []string{hello, message}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			closed := make(chan error, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.CloseNow() }()
				for _, frame := range tt.frames {
					if err := conn.Write(r.Context(), websocket.MessageText, frame); err != nil {
						return
					}
				}
				closed <- conn.Close(websocket.StatusNormalClosure, "done")
			}))
			t.Cleanup(server.Close)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			require.NoError(t, err)
			t.Cleanup(func() { _ = conn.CloseNow() })

			rtm := New("test-token").NewRTM()
			t.Cleanup(func() { rtm.pingDeadman.Stop() })
			// Buffer ping requests so the reader can run without a manager.
			rtm.forcePing = make(chan bool, len(tt.frames))
			events := make(chan json.RawMessage, len(tt.frames))
			err = rtm.handleIncomingEvents(ctx, conn, events)
			requireCloseStatus(t, err, 1000)
			require.NoError(t, <-closed, "the client must answer the close frame")
			require.Len(t, events, len(tt.messages))
			for _, message := range tt.messages {
				require.JSONEq(t, message, string(<-events))
			}
		})
	}
}

// requireCloseStatus checks that err reports a close frame with code.
func requireCloseStatus(t *testing.T, err error, code int) {
	t.Helper()
	closeErr, ok := errors.AsType[*WebSocketCloseError](err)
	require.True(t, ok, "want a close frame, got %v", err)
	require.Equal(t, code, closeErr.Code)
	wstest.RequireNoLibraryError(t, err)
}
