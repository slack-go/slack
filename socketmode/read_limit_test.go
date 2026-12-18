package socketmode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/internal/wstest"
)

func TestSocketModeReadLimit(t *testing.T) {
	const limit = 128
	const unlimited = 64 << 10
	for _, tt := range []struct {
		name       string
		options    []Option
		size       int
		fragmented bool
		wantLimit  bool
	}{
		// Larger than the WebSocket library's own 32 KiB default.
		{name: "unlimited by default", size: unlimited},
		{name: "zero disables limit", options: []Option{OptionReadLimit(0)}, size: unlimited},
		{name: "negative disables limit", options: []Option{OptionReadLimit(-1)}, size: unlimited},
		{name: "below limit", options: []Option{OptionReadLimit(limit)}, size: limit - 1},
		{name: "at limit", options: []Option{OptionReadLimit(limit)}, size: limit},
		{name: "over limit", options: []Option{OptionReadLimit(limit)}, size: limit + 1, wantLimit: true},
		{name: "fragmented over limit", options: []Option{OptionReadLimit(limit)}, size: limit + 1, fragmented: true, wantLimit: true},
		{name: "custom HTTP client", options: []Option{OptionReadLimit(limit), OptionDialHTTPClient(&http.Client{})}, size: limit + 1, wantLimit: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const prefix = `{"type":"hello","padding":"`
			message := prefix + strings.Repeat("x", tt.size-len(prefix)-2) + `"}`
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/apps.connections.open" {
					w.Header().Set("Content-Type", "application/json")
					json.NewEncoder(w).Encode(map[string]any{"ok": true, "url": "ws://" + r.Host + "/ws"})
					return
				}
				conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = conn.CloseNow() }()
				writeTestMessage(t, r.Context(), conn, message, tt.fragmented)
			}))
			defer server.Close()

			client := New(slack.New("test-token", slack.OptionAPIURL(server.URL+"/")), tt.options...)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			for range 2 { // The same options must apply to replacement connections.
				_, conn, err := client.openAndDial(ctx, nil)
				require.NoError(t, err)
				events := make(chan json.RawMessage, 1)
				err = client.receiveMessagesInto(ctx, conn, events)
				_ = conn.CloseNow()
				if tt.wantLimit {
					require.ErrorIs(t, err, slack.ErrWebSocketMessageTooBig)
					wstest.RequireNoLibraryError(t, err)
					require.Empty(t, events, "oversized messages must not reach handlers")
				} else {
					require.NoError(t, err)
					require.Len(t, events, 1)
					require.Equal(t, message, string(<-events))
				}
			}
		})
	}
}

// writeTestMessage writes message as one frame, or in 64-byte fragments.
func writeTestMessage(t *testing.T, ctx context.Context, conn *websocket.Conn, message string, fragmented bool) {
	t.Helper()
	if !fragmented {
		if err := conn.Write(ctx, websocket.MessageText, []byte(message)); err != nil {
			t.Error(err)
		}
		return
	}
	// Each Write on the writer sends one frame.
	writer, err := conn.Writer(ctx, websocket.MessageText)
	if err != nil {
		t.Error(err)
		return
	}
	for chunk := range slices.Chunk([]byte(message), 64) {
		if _, err := writer.Write(chunk); err != nil {
			t.Error(err)
			return
		}
	}
	if err := writer.Close(); err != nil {
		t.Error(err)
	}
}
