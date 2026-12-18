// Package wsconn dials and decodes the WebSocket connections behind the RTM and
// Socket Mode clients, so both pick the same defaults. Its errors never expose the
// WebSocket library's types, so the library can change without breaking callers.
package wsconn

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/slack-go/slack/internal/errorsx"
)

// HandshakeTimeout bounds the opening handshake with the default client.
const HandshakeTimeout = 45 * time.Second

// defaultClient dials through the proxy from the environment and gives up on the
// handshake after HandshakeTimeout; the library applies a client's Timeout to the
// handshake only. It has its own Transport, so changes a program makes to
// http.DefaultTransport don't apply. A failed handshake can leave a connection in
// the idle pool, so idle connections expire.
var defaultClient = &http.Client{
	Transport: &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		IdleConnTimeout: 90 * time.Second,
	},
	Timeout: HandshakeTimeout,
}

// Options configure [Dial].
type Options struct {
	// HTTPClient performs the opening handshake. Its Timeout bounds only the
	// handshake; zero means no timeout, as for http.Client. Nil uses a client with
	// the proxy from the environment and HandshakeTimeout.
	HTTPClient *http.Client
	// Header is sent with the opening handshake. A Host header sets the
	// request's Host.
	Header http.Header
	// ReadLimit is the maximum size of an incoming message in bytes. A
	// non-positive limit disables it.
	ReadLimit int64
	// OnPing, if set, is called with the payload of each ping the peer sends,
	// before the pong is written. It runs on the reading goroutine.
	OnPing func(payload []byte)
}

// CloseError is a close frame from the peer.
type CloseError struct {
	// Code is the close status code, such as 1000 for a normal closure.
	Code int
	// Reason is the reason the peer gave, which may be empty.
	Reason string
}

func (e *CloseError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("websocket: closed with status %d", e.Code)
	}
	return fmt.Sprintf("websocket: closed with status %d: %s", e.Code, e.Reason)
}

// ErrMessageTooBig is the error for an incoming message over the read limit.
const ErrMessageTooBig = errorsx.String("websocket: message exceeds the read limit")

// Err replaces the WebSocket library's errors: a close frame becomes a *CloseError
// and an oversized message ErrMessageTooBig. Other errors, such as I/O and context
// errors, are returned unchanged.
func Err(err error) error {
	if err == nil {
		return nil
	}
	if closeErr, ok := errors.AsType[websocket.CloseError](err); ok {
		return &CloseError{Code: int(closeErr.Code), Reason: closeErr.Reason}
	}
	if errors.Is(err, websocket.ErrMessageTooBig) {
		return ErrMessageTooBig
	}
	return err
}

// Dial opens a WebSocket connection to url. A handshake that the server answers
// with a status other than 101 fails with an error that names the status.
func Dial(ctx context.Context, url string, opts Options) (*websocket.Conn, *http.Response, error) {
	client := opts.HTTPClient
	if client == nil {
		client = defaultClient
	}
	dialOptions := &websocket.DialOptions{HTTPClient: client, HTTPHeader: opts.Header}
	// net/http ignores a Host header; the request's Host field sets it.
	if host := opts.Header.Get("Host"); host != "" {
		dialOptions.Host = host
		dialOptions.HTTPHeader = opts.Header.Clone()
		dialOptions.HTTPHeader.Del("Host")
	}
	if onPing := opts.OnPing; onPing != nil {
		dialOptions.OnPingReceived = func(_ context.Context, payload []byte) bool {
			onPing(payload)
			return true
		}
	}
	conn, resp, err := websocket.Dial(ctx, url, dialOptions)
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, resp, fmt.Errorf("websocket: handshake failed with status %s", resp.Status)
		}
		return nil, resp, Err(err)
	}
	conn.SetReadLimit(readLimit(opts.ReadLimit))
	return conn, resp, nil
}

func readLimit(limit int64) int64 {
	if limit <= 0 {
		return -1
	}
	return limit
}

// DecodeJSON decodes the first JSON value in a message into v, ignoring trailing
// data. A message with no JSON value, or a truncated one, returns
// io.ErrUnexpectedEOF, which the read loops treat as an unusable message rather
// than a malformed one; json.Unmarshal would return a *json.SyntaxError instead.
//
// It doesn't use the WebSocket library. It lives here only because every reader
// of a WebSocket message imports this package.
func DecodeJSON(message []byte, v any) error {
	err := json.NewDecoder(bytes.NewReader(message)).Decode(v)
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

// WriteJSON writes v as a single text frame.
func WriteJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	message, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return Err(conn.Write(ctx, websocket.MessageText, message))
}
