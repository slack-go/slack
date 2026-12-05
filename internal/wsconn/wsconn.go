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
	"net"
	"net/http"
	"time"

	"github.com/gorilla/websocket"

	"github.com/slack-go/slack/internal/errorsx"
)

// HandshakeTimeout bounds the opening handshake with the default client.
const HandshakeTimeout = 45 * time.Second

// Options configure [Dial].
type Options struct {
	// HTTPClient supplies the proxy, dialing, TLS, cookie, and timeout settings for
	// the opening handshake. Its Transport must be an *http.Transport. Its Timeout
	// bounds only the handshake; zero means no timeout, as for http.Client. Nil uses
	// the proxy from the environment and HandshakeTimeout.
	HTTPClient *http.Client
	// Header is sent with the opening handshake.
	Header http.Header
	// ReadLimit is the maximum size of an incoming message in bytes. A
	// non-positive limit disables it.
	ReadLimit int64
	// WriteBufferSize is the size of the write buffer. A message larger than the
	// buffer is sent as several frames. Zero uses the library's default.
	WriteBufferSize int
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
// and an oversized message ErrMessageTooBig. A connection that ends without a
// close frame matches io.EOF. Other errors, such as I/O and context errors, are
// returned unchanged.
func Err(err error) error {
	if err == nil {
		return nil
	}
	if closeErr, ok := errors.AsType[*websocket.CloseError](err); ok {
		// The library reports a connection that ended without a close frame as
		// status 1006, which is never sent on the wire.
		if closeErr.Code == websocket.CloseAbnormalClosure {
			return fmt.Errorf("websocket: connection closed without a close frame: %w", io.EOF)
		}
		return &CloseError{Code: closeErr.Code, Reason: closeErr.Text}
	}
	switch {
	case errors.Is(err, websocket.ErrReadLimit):
		return ErrMessageTooBig
	case errors.Is(err, websocket.ErrCloseSent):
		return fmt.Errorf("websocket: %w", net.ErrClosed)
	}
	return err
}

// Dial opens a WebSocket connection to url. A handshake that the server answers
// with a status other than 101 fails with an error that names the status.
func Dial(ctx context.Context, url string, opts Options) (*websocket.Conn, *http.Response, error) {
	dialer, err := newDialer(opts.HTTPClient)
	if err != nil {
		return nil, nil, err
	}
	dialer.WriteBufferSize = opts.WriteBufferSize
	conn, resp, err := dialer.DialContext(ctx, url, opts.Header)
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, resp, fmt.Errorf("websocket: handshake failed with status %s", resp.Status)
		}
		return nil, resp, Err(err)
	}
	conn.SetReadLimit(readLimit(opts.ReadLimit))
	return conn, resp, nil
}

// newDialer returns a dialer with client's settings. A nil Transport is
// http.DefaultTransport, as it is for the client itself.
func newDialer(client *http.Client) (*websocket.Dialer, error) {
	if client == nil {
		return &websocket.Dialer{
			Proxy:            http.ProxyFromEnvironment,
			HandshakeTimeout: HandshakeTimeout,
		}, nil
	}
	// As for http.Client, a Timeout of zero or less means no timeout.
	dialer := &websocket.Dialer{Jar: client.Jar, HandshakeTimeout: max(client.Timeout, 0)}
	roundTripper := client.Transport
	if roundTripper == nil {
		roundTripper = http.DefaultTransport
	}
	transport, ok := roundTripper.(*http.Transport)
	if !ok {
		return nil, fmt.Errorf("websocket: dial client Transport is %T, want *http.Transport", roundTripper)
	}
	dialer.Proxy = transport.Proxy
	dialer.NetDialContext = transport.DialContext
	dialer.NetDialTLSContext = transport.DialTLSContext
	dialer.TLSClientConfig = transport.TLSClientConfig
	return dialer, nil
}

func readLimit(limit int64) int64 {
	if limit <= 0 {
		return 0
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
