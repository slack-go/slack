package slack

import (
	"context"
	"net/http"
	"net/url"
	"sync"
	"time"
)

const (
	websocketDefaultTimeout = 10 * time.Second
	defaultPingInterval     = 30 * time.Second
)

const (
	rtmEventTypeAck                 = ""
	rtmEventTypeHello               = "hello"
	rtmEventTypeGoodbye             = "goodbye"
	rtmEventTypePong                = "pong"
	rtmEventTypeDesktopNotification = "desktop_notification"
)

// StartRTM calls the "rtm.start" endpoint and returns the provided URL and the full Info block.
//
// To have a fully managed Websocket connection, use `NewRTM`, and call `ManageConnection()` on it.
//
// Deprecated: Use [ConnectRTM] instead.
// For more details, see: https://api.slack.com/changelog/2021-10-rtm-start-to-stop
func (api *Client) StartRTM() (info *Info, websocketURL string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), websocketDefaultTimeout)
	defer cancel()

	return api.StartRTMContext(ctx)
}

// StartRTMContext calls the "rtm.start" endpoint and returns the provided URL and the full Info block with a custom context.
//
// To have a fully managed Websocket connection, use `NewRTM`, and call `ManageConnection()` on it.
//
// Deprecated: Use [ConnectRTMContext] instead.
// For more details, see: https://api.slack.com/changelog/2021-10-rtm-start-to-stop
func (api *Client) StartRTMContext(ctx context.Context) (info *Info, websocketURL string, err error) {
	response := &infoResponseFull{}
	err = api.postMethod(ctx, "rtm.start", url.Values{"token": {api.token}}, response)
	if err != nil {
		return nil, "", err
	}

	api.Debugln("Using URL:", response.Info.URL)
	return &response.Info, response.Info.URL, response.Err()
}

// ConnectRTM calls the "rtm.connect" endpoint and returns the provided URL and the compact Info block.
//
// To have a fully managed Websocket connection, use `NewRTM`, and call `ManageConnection()` on it.
func (api *Client) ConnectRTM() (info *Info, websocketURL string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), websocketDefaultTimeout)
	defer cancel()

	return api.ConnectRTMContext(ctx)
}

// ConnectRTMContext calls the "rtm.connect" endpoint and returns the
// provided URL and the compact Info block with a custom context.
//
// To have a fully managed Websocket connection, use `NewRTM`, and call `ManageConnection()` on it.
func (api *Client) ConnectRTMContext(ctx context.Context) (info *Info, websocketURL string, err error) {
	response := &infoResponseFull{}
	err = api.postMethod(ctx, "rtm.connect", url.Values{"token": {api.token}}, response)
	if err != nil {
		api.Debugf("Failed to connect to RTM: %s", err)
		return nil, "", err
	}

	api.Debugln("Using URL:", response.Info.URL)
	return &response.Info, response.Info.URL, response.Err()
}

// RTMOption options for the managed RTM.
type RTMOption func(*RTM)

// RTMOptionUseStart as of 11th July 2017 you should prefer setting this to false, see:
// https://api.slack.com/changelog/2017-04-start-using-rtm-connect-and-stop-using-rtm-start
func RTMOptionUseStart(b bool) RTMOption {
	return func(rtm *RTM) {
		rtm.useRTMStart = b
	}
}

// RTMOptionDialHTTPClient sets the HTTP client that opens the RTM WebSocket
// connection, on the first connect and every reconnect. The handshake uses the
// Proxy, DialContext, DialTLSContext, and TLSClientConfig of its Transport, which
// must be an [*http.Transport], and the client's Jar. The client's Timeout bounds
// only the opening handshake. As for [http.Client], a zero Timeout means no
// timeout, so a handshake that never completes stops the RTM client from
// reconnecting.
//
// The default client uses the proxy from the environment, as
// [http.ProxyFromEnvironment] describes, and gives up on the handshake after 45
// seconds. The client set with [OptionHTTPClient] is used for Web API calls, not
// for the WebSocket.
func RTMOptionDialHTTPClient(client *http.Client) RTMOption {
	return func(rtm *RTM) {
		rtm.dialClient = client
	}
}

// RTMOptionDialHeaders sets HTTP headers for the initial WebSocket handshake and
// every reconnect. Headers are copied when the option is applied and before each
// dial. The default Origin is used unless a non-empty Origin header is supplied.
func RTMOptionDialHeaders(headers http.Header) RTMOption {
	return func(rtm *RTM) {
		rtm.dialHeaders = headers.Clone()
	}
}

// RTMOptionReadLimit sets the maximum incoming WebSocket message size in bytes.
// The default is unlimited; a non-positive limit also disables the limit.
// The limit applies to each message, including all fragments, on every connection.
// Exceeding it closes the connection and triggers the normal reconnect handling.
func RTMOptionReadLimit(limit int64) RTMOption {
	return func(rtm *RTM) {
		rtm.readLimit = limit
	}
}

// RTMOptionPingInterval determines how often to deliver a ping message to slack.
func RTMOptionPingInterval(d time.Duration) RTMOption {
	return func(rtm *RTM) {
		rtm.pingInterval = d
		rtm.resetDeadman()
	}
}

// RTMOptionConnParams installs parameters to embed into the connection URL.
func RTMOptionConnParams(connParams url.Values) RTMOption {
	return func(rtm *RTM) {
		rtm.connParams = connParams
	}
}

// NewRTM returns a RTM, which provides a fully managed connection to
// Slack's websocket-based Real-Time Messaging protocol.
func (api *Client) NewRTM(options ...RTMOption) *RTM {
	result := &RTM{
		Client:           *api,
		IncomingEvents:   make(chan RTMEvent, 50),
		outgoingMessages: make(chan OutgoingMessage, 20),
		pingInterval:     defaultPingInterval,
		pingDeadman:      time.NewTimer(deadmanDuration(defaultPingInterval)),
		killChannel:      make(chan bool),
		disconnected:     make(chan struct{}),
		disconnectedm:    &sync.Once{},
		forcePing:        make(chan bool),
		idGen:            NewSafeID(1),
		mu:               &sync.Mutex{},
	}

	for _, opt := range options {
		opt(result)
	}

	return result
}
