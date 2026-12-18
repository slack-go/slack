package slacktest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"

	"github.com/slack-go/slack"
	"github.com/slack-go/slack/internal/wsconn"
)

func contextHandler(server *Server, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ServerURLContextKey, server.GetAPIURL())
		ctx = context.WithValue(ctx, ServerWSContextKey, server.GetWSURL())
		ctx = context.WithValue(ctx, ServerBotNameContextKey, server.BotName)
		ctx = context.WithValue(ctx, ServerBotIDContextKey, server.BotID)
		ctx = context.WithValue(ctx, ServerBotChannelsContextKey, server.GetChannels())
		ctx = context.WithValue(ctx, ServerBotGroupsContextKey, server.GetGroups())
		ctx = context.WithValue(ctx, ServerBotHubNameContextKey, server.ServerAddr)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// handle auth.test
func authTestHandler(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(defaultAuthTestJSON))
}

func usersInfoHandler(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(defaultUsersInfoJSON))
}

func botsInfoHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(defaultBotInfoJSON(r.Context())))
}

type GroupConversationResponse struct {
	Ok      bool                    `json:"ok"`
	Channel slack.GroupConversation `json:"channel"`
}

func (sts *Server) conversationsInfoHandler(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		msg := fmt.Sprintf("error reading body: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	values, vErr := url.ParseQuery(string(data))
	if vErr != nil {
		msg := fmt.Sprintf("Unable to decode query params: %s", vErr.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	ch := values.Get("channel")
	if ch == "" {
		_, _ = w.Write([]byte(`{"ok":false,"error":"missing_argument","arg":"channel"}`))
		return
	}

	response := GroupConversationResponse{
		Ok: true,
		Channel: slack.GroupConversation{
			Conversation: slack.Conversation{
				ID: ch,
			},
			// Since we don't join channels by name, only ID, let's strip the C prefix and use that as the name.
			Name: ch[1:],
		},
	}
	encoded, err := json.Marshal(&response)
	if err != nil {
		msg := fmt.Sprintf("Unable to encode response: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}

	_, _ = w.Write(encoded)
}

// handle conversations.create
func createConversationHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(defaultConversationJSON))
}

// handle conversations.setTopic
func setConversationTopicHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(conversionPurposeTopicJSON))
}

// handle conversations.setPurpose
func setConversationPurposeHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(conversionPurposeTopicJSON))
}

// handle conversations.rename
func renameConversationHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(renameConversationJSON))
}

// handle conversations.invite
func inviteConversationHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(inviteConversationJSON))
}

// handle conversations.inviteShared
func inviteSharedConversationHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(inviteSharedResponseJSON))
}

// handle reaction.Add
func reactionAddHandler(w http.ResponseWriter, _ *http.Request) {
	_, _ = w.Write([]byte(defaultOkJSON))
}

// handle apps.connections.open
func appsConnectionsOpenHandler(w http.ResponseWriter, r *http.Request) {
	_, _ = w.Write([]byte(defaultAppsConnectionsJSON(r.Context())))
}

// handle chat.postMessage
func (sts *Server) postMessageHandler(w http.ResponseWriter, r *http.Request) {
	serverAddr := r.Context().Value(ServerBotHubNameContextKey).(string)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		msg := fmt.Sprintf("error reading body: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	values, vErr := url.ParseQuery(string(data))
	if vErr != nil {
		msg := fmt.Sprintf("Unable to decode query params: %s", vErr.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}

	ts := time.Now().Unix()
	resp := &struct {
		Ok      bool            `json:"ok"`
		Channel string          `json:"channel"`
		Ts      string          `json:"ts"`
		Text    string          `json:"text"`
		Message json.RawMessage `json:"message"`
	}{
		Ok:      true,
		Channel: values.Get("channel"),
		Ts:      fmt.Sprintf("%d", ts),
		Text:    values.Get("text"),
	}

	m := slack.Message{}
	m.Type = "message"
	m.Channel = values.Get("channel")
	m.Timestamp = fmt.Sprintf("%d", ts)
	m.Text = values.Get("text")
	m.ThreadTimestamp = values.Get("thread_ts")
	if values.Get("as_user") != "true" {
		m.User = defaultNonBotUserID
		m.Username = defaultNonBotUserName
	} else {
		m.User = BotIDFromContext(r.Context())
		m.Username = BotNameFromContext(r.Context())
	}
	attachments := values.Get("attachments")
	if attachments != "" {
		var attaches []slack.Attachment
		aJErr := json.Unmarshal([]byte(attachments), &attaches)
		if aJErr != nil {
			msg := fmt.Sprintf("Unable to decode attachments string to json: %s", aJErr.Error())
			log.Printf("%s", msg)
			http.Error(w, msg, http.StatusInternalServerError)
			return
		}
		m.Attachments = attaches
	}
	blocks := values.Get("blocks")
	if blocks != "" {
		var decodedBlocks slack.Blocks
		dbJErr := json.Unmarshal([]byte(blocks), &decodedBlocks)
		if dbJErr != nil {
			msg := fmt.Sprintf("Unable to decode blocks string to json: %s", dbJErr.Error())
			log.Printf("%s", msg)
			http.Error(w, msg, http.StatusInternalServerError)
			return
		}
		m.Blocks = decodedBlocks
	}
	jsonMessage, jsonErr := json.Marshal(m)
	if jsonErr != nil {
		msg := fmt.Sprintf("Unable to marshal message: %s", jsonErr.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	go sts.queueForWebsocket(string(jsonMessage), serverAddr)
	resp.Message = jsonMessage
	_ = json.NewEncoder(w).Encode(resp)
}

// handle chat.postEphemeral
func (sts *Server) postEphemeralHandler(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(r.Body)
	if err != nil {
		msg := fmt.Sprintf("error reading body: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	values, vErr := url.ParseQuery(string(data))
	if vErr != nil {
		msg := fmt.Sprintf("Unable to decode query params: %s", vErr.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}

	ts := time.Now().Unix()
	resp := &struct {
		Ok      bool   `json:"ok"`
		Channel string `json:"channel"`
		Ts      string `json:"ts"`
		Text    string `json:"text"`
	}{
		Ok:      true,
		Channel: values.Get("channel"),
		Ts:      fmt.Sprintf("%d", ts),
		Text:    values.Get("text"),
	}

	m := slack.Message{}
	m.Type = "message"
	m.Channel = values.Get("channel")
	m.Timestamp = fmt.Sprintf("%d", ts)
	m.Text = values.Get("text")
	m.ThreadTimestamp = values.Get("thread_ts")
	m.User = values.Get("user")
	if values.Get("as_user") != "true" {
		m.Username = defaultNonBotUserName
	} else {
		m.Username = BotNameFromContext(r.Context())
	}
	attachments := values.Get("attachments")
	if attachments != "" {
		var attaches []slack.Attachment
		aJErr := json.Unmarshal([]byte(attachments), &attaches)
		if aJErr != nil {
			msg := fmt.Sprintf("Unable to decode attachments string to json: %s", aJErr.Error())
			log.Printf("%s", msg)
			http.Error(w, msg, http.StatusInternalServerError)
			return
		}
		m.Attachments = attaches
	}
	blocks := values.Get("blocks")
	if blocks != "" {
		var decodedBlocks slack.Blocks
		dbJErr := json.Unmarshal([]byte(blocks), &decodedBlocks)
		if dbJErr != nil {
			msg := fmt.Sprintf("Unable to decode blocks string to json: %s", dbJErr.Error())
			log.Printf("%s", msg)
			http.Error(w, msg, http.StatusInternalServerError)
			return
		}
		m.Blocks = decodedBlocks
	}
	jsonMessage, jsonErr := json.Marshal(m)
	if jsonErr != nil {
		msg := fmt.Sprintf("Unable to marshal message: %s", jsonErr.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	sts.SendToWebsocket(string(jsonMessage))
	_ = json.NewEncoder(w).Encode(resp)
}

// RTMConnectHandler generates a valid connection
func RTMConnectHandler(w http.ResponseWriter, r *http.Request) {
	_, err := io.ReadAll(r.Body)
	if err != nil {
		msg := fmt.Sprintf("Error reading body: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	wsurl := r.Context().Value(ServerWSContextKey).(string)
	if wsurl == "" {
		msg := "missing webservice url from context"
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}

	fullresponse := generateRTMInfo(r.Context(), wsurl)
	j, jErr := json.Marshal(fullresponse)
	if jErr != nil {
		msg := fmt.Sprintf("Unable to marshal response: %s", jErr.Error())
		log.Printf("Error: %s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	_, wErr := w.Write(j)
	if wErr != nil {
		log.Printf("Error writing response: %s", wErr.Error())
	}
}

func rtmStartHandler(w http.ResponseWriter, r *http.Request) {
	_, err := io.ReadAll(r.Body)
	if err != nil {
		msg := fmt.Sprintf("Error reading body: %s", err.Error())
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	wsurl := r.Context().Value(ServerWSContextKey).(string)
	if wsurl == "" {
		msg := "missing webservice url from context"
		log.Printf("%s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}

	fullresponse := generateRTMInfo(r.Context(), wsurl)
	j, jErr := json.Marshal(fullresponse)
	if jErr != nil {
		msg := fmt.Sprintf("Unable to marshal response: %s", jErr.Error())
		log.Printf("Error: %s", msg)
		http.Error(w, msg, http.StatusInternalServerError)
		return
	}
	_, wErr := w.Write(j)
	if wErr != nil {
		log.Printf("Error writing response: %s", wErr.Error())
	}
}

func (sts *Server) wsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	Websocket(func(c *WebsocketConn) {
		serverAddr := ctx.Value(ServerBotHubNameContextKey).(string)
		done := make(chan struct{})
		writerDone := make(chan struct{})
		go func(ctx context.Context) {
			defer close(writerDone)
			handlePendingMessages(ctx, c.conn, serverAddr, done)
		}(ctx)
		// Stop the writer before returning so a reconnecting client gets the next
		// message. Closing c unblocks a write in progress.
		defer func() {
			close(done)
			_ = c.Close()
			<-writerDone
		}()
		for {
			var (
				err   error
				m     json.RawMessage
				mtype string
			)

			if mtype, m, err = rtmRespEventType(ctx, c); err != nil {
				if errors.Is(err, ErrWebsocketClosed) {
					return
				}

				log.Printf("read error: %s", err.Error())
				continue
			}

			switch mtype {
			case "ping":
				if err = rtmRespPong(ctx, c, m); err != nil {
					log.Println("ping error:", err)
				}
			default:
				sts.postProcessMessage(string(m), serverAddr)
			}
		}
	})(w, r)
}

// WebsocketConn is the server side of a WebSocket connection that [Websocket]
// accepted. Its methods may be called concurrently, except that only one
// goroutine may call ReadJSON at a time.
type WebsocketConn struct {
	conn *websocket.Conn
}

// ReadJSON reads the next message and decodes its first JSON value into v. It
// blocks until a message arrives or the connection closes; call Close from another
// goroutine to stop it. A message with no JSON value returns io.ErrUnexpectedEOF.
// Decoding errors leave the connection open. Any other error wraps
// [ErrWebsocketClosed], and a close frame from the client also matches
// [slack.WebSocketCloseError].
func (c *WebsocketConn) ReadJSON(v any) error {
	return c.readJSON(context.Background(), v)
}

func (c *WebsocketConn) readJSON(ctx context.Context, v any) error {
	_, message, err := c.conn.Read(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrWebsocketClosed, wsconn.Err(err))
	}
	return wsconn.DecodeJSON(message, v)
}

// WriteJSON writes v as a text message.
func (c *WebsocketConn) WriteJSON(v any) error {
	return c.writeJSON(context.Background(), v)
}

func (c *WebsocketConn) writeJSON(ctx context.Context, v any) error {
	return wsconn.WriteJSON(ctx, c.conn, v)
}

// Close closes the connection without a close frame, as a dropped connection would.
func (c *WebsocketConn) Close() error {
	return wsconn.Err(c.conn.CloseNow())
}

// Websocket returns a handler that accepts a WebSocket connection from any origin
// and passes it to delegate. Incoming messages have no size limit. The connection
// closes when delegate returns.
func Websocket(delegate func(c *WebsocketConn)) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			// Accept has already written the error response.
			log.Printf("Unable to upgrade to ws connection: %s", err.Error())
			return
		}
		c.SetReadLimit(-1)
		conn := &WebsocketConn{conn: c}
		defer func() { _ = conn.Close() }()
		delegate(conn)
	}
}

// RTMServerSendGoodbye send a goodbye event
func RTMServerSendGoodbye(c *WebsocketConn) error {
	return c.WriteJSON(slack.Event{Type: "goodbye"})
}

// RTMRespEventType retrieve the event type from the next message
func RTMRespEventType(c *WebsocketConn) (t string, m json.RawMessage, err error) {
	return rtmRespEventType(context.Background(), c)
}

func rtmRespEventType(ctx context.Context, c *WebsocketConn) (t string, m json.RawMessage, err error) {
	var (
		evt slack.Event
	)

	if err = c.readJSON(ctx, &m); err != nil {
		return "", m, err
	}

	if err = json.Unmarshal(m, &evt); err != nil {
		return "", m, err
	}

	return evt.Type, m, nil
}

// RTMRespPong decode a ping and respond with a pong event.
func RTMRespPong(c *WebsocketConn, m json.RawMessage) (err error) {
	return rtmRespPong(context.Background(), c, m)
}

func rtmRespPong(ctx context.Context, c *WebsocketConn, m json.RawMessage) (err error) {
	var (
		ping slack.Ping
		pong slack.Pong
	)

	if err = json.Unmarshal(m, &ping); err != nil {
		return err
	}

	pong = slack.Pong{
		Type:    "pong",
		ReplyTo: ping.ID,
	}

	if err = c.writeJSON(ctx, pong); err != nil {
		return err
	}

	return nil
}
