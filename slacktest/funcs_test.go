package slacktest

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
)

func TestWebsocketConcurrentPongAndMessages(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()
	c := dialTestWebsocket(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	channels, err := getHubForServer(s.ServerAddr)
	require.NoError(t, err)

	const count = 100
	text := strings.Repeat("x", 8192)
	start := make(chan struct{})
	done := make(chan struct{})
	messagesDone := make(chan struct{})
	pingsDone := make(chan struct{})
	var pingErr error
	go func() {
		defer close(messagesDone)
		<-start
		for i := 1; i <= count; i++ {
			message := fmt.Sprintf(`{"type":"message","seq":%d,"text":%q}`, i, text)
			select {
			case channels.sent <- message:
			case <-done:
				return
			}
		}
	}()
	go func() {
		defer close(pingsDone)
		<-start
		for i := 1; i <= count; i++ {
			if pingErr = wsjson.Write(ctx, c, slack.Ping{Type: "ping", ID: i}); pingErr != nil {
				return
			}
		}
	}()
	defer func() {
		close(done)
		_ = c.CloseNow()
		<-messagesDone
		<-pingsDone
	}()
	close(start)

	remainingMessages := make(map[int]bool)
	remainingPongs := make(map[int]bool)
	for i := 1; i <= count; i++ {
		remainingMessages[i] = true
		remainingPongs[i] = true
	}
	for range 2 * count {
		var event struct {
			Type    string `json:"type"`
			Seq     int    `json:"seq"`
			Text    string `json:"text"`
			ReplyTo int    `json:"reply_to"`
		}
		require.NoError(t, wsjson.Read(ctx, c, &event))
		switch event.Type {
		case "message":
			require.True(t, remainingMessages[event.Seq], "unexpected or duplicate message %d", event.Seq)
			assert.Equal(t, text, event.Text)
			delete(remainingMessages, event.Seq)
		case "pong":
			require.True(t, remainingPongs[event.ReplyTo], "unexpected or duplicate pong %d", event.ReplyTo)
			delete(remainingPongs, event.ReplyTo)
		default:
			t.Fatalf("unexpected event type %q", event.Type)
		}
	}
	<-pingsDone
	require.NoError(t, pingErr)
	assert.Empty(t, remainingMessages)
	assert.Empty(t, remainingPongs)
}

func TestWebsocketReconnectReceivesNextMessage(t *testing.T) {
	var s *Server
	disconnected := make(chan struct{}, 2)
	s = NewTestServer(func(c Customize) {
		c.Handle("/ws", func(w http.ResponseWriter, r *http.Request) {
			s.wsHandler(w, r)
			disconnected <- struct{}{}
		})
	})
	t.Cleanup(s.Stop)
	s.Start()

	first := dialTestWebsocket(t, s)
	s.SendToWebsocket(`{"type":"hello"}`)
	requireWebsocketMessage(t, first, `{"type":"hello"}`)
	require.NoError(t, first.Close(websocket.StatusNormalClosure, ""))
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not close the first connection")
	}

	second := dialTestWebsocket(t, s)
	s.SendToWebsocket(`{"type":"goodbye"}`)
	requireWebsocketMessage(t, second, `{"type":"goodbye"}`)
}

func dialTestWebsocket(t *testing.T, s *Server) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, s.GetWSURL(), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func requireWebsocketMessage(t *testing.T, c *websocket.Conn, want string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, got, err := c.Read(ctx)
	require.NoError(t, err)
	assert.Equal(t, want, string(got))
}

func TestGenerateDefaultRTMInfo(t *testing.T) {
	wsurl := "ws://127.0.0.1:5555/ws"
	ctx := context.TODO()
	info := generateRTMInfo(ctx, wsurl)
	assert.Equal(t, wsurl, info.URL)
	assert.True(t, info.Ok)
	assert.Equal(t, defaultBotID, info.User.ID)
	assert.Equal(t, defaultBotName, info.User.Name)
	assert.Equal(t, defaultTeamID, info.Team.ID)
	assert.Equal(t, defaultTeamName, info.Team.Name)
	assert.Equal(t, defaultTeamDomain, info.Team.Domain)
}

func TestCustomDefaultRTMInfo(t *testing.T) {
	wsurl := "ws://127.0.0.1:5555/ws"
	defaultInfo := generateRTMInfo(context.Background(), wsurl)
	ctx := context.TODO()
	ctx = context.WithValue(ctx, ServerBotIDContextKey, "U1234567890")
	ctx = context.WithValue(ctx, ServerBotNameContextKey, "SomeTestBotThing")
	info := generateRTMInfo(ctx, wsurl)
	assert.Equal(t, wsurl, info.URL)
	assert.True(t, info.Ok)
	assert.Equal(t, "U1234567890", info.User.ID)
	assert.Equal(t, "SomeTestBotThing", info.User.Name)
	assert.Equal(t, defaultBotID, defaultInfo.User.ID)
	assert.Equal(t, defaultBotName, defaultInfo.User.Name)
	assert.Equal(t, defaultTeamID, info.Team.ID)
	assert.Equal(t, defaultTeamName, info.Team.Name)
	assert.Equal(t, defaultTeamDomain, info.Team.Domain)
}

func TestGetHubMissingServerAddr(t *testing.T) {
	mc, err := getHubForServer("")
	assert.Nil(t, mc.seen, "seen should be nil")
	assert.Nil(t, mc.sent, "sent should be nil")
	assert.Nil(t, mc.posted, "posted should be nil")
	require.Error(t, err, "should return an error")
	assert.EqualError(t, err, ErrPassedEmptyServerAddr.Error())
}

func TestGetHubNoQueuesForServer(t *testing.T) {
	mc, err := getHubForServer("foo")
	assert.Nil(t, mc.seen, "seen should be nil")
	assert.Nil(t, mc.sent, "sent should be nil")
	assert.Nil(t, mc.posted, "posted should be nil")
	require.Error(t, err, "should return an error")
	assert.EqualError(t, err, ErrNoQueuesRegisteredForServer.Error())
}

func TestUnableToAddToHub(t *testing.T) {
	err := addServerToHub(&Server{}, &messageChannels{})
	require.Error(t, err, "should return and error")
	assert.EqualError(t, err, ErrEmptyServerToHub.Error())
}
