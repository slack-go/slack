// Package wstest serves WebSocket handshakes over in-memory connections for tests,
// and checks that errors do not expose the WebSocket library.
package wstest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// PipeClient returns an HTTP client whose connections are in-memory pipes served by
// serve. In a testing/synctest bubble, the virtual clock can advance while both ends
// wait for frames. The handshake times out after one second.
func PipeClient(tb testing.TB, serve http.HandlerFunc) *http.Client {
	tb.Helper()
	return &http.Client{Timeout: time.Second, Transport: &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go func() {
				defer server.Close()
				rw := bufio.NewReadWriter(bufio.NewReader(server), bufio.NewWriter(server))
				req, err := http.ReadRequest(rw.Reader)
				if err != nil {
					tb.Errorf("read WebSocket upgrade request: %v", err)
					return
				}
				serve(&pipeResponseWriter{
					ResponseRecorder: httptest.NewRecorder(),
					conn:             server,
					rw:               rw,
				}, req)
			}()
			return client, nil
		},
	}}
}

type pipeResponseWriter struct {
	*httptest.ResponseRecorder
	conn net.Conn
	rw   *bufio.ReadWriter
}

// Hijack writes the response header first, as net/http does for a handler that
// set a status before hijacking.
func (w *pipeResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if _, err := fmt.Fprintf(w.rw, "HTTP/1.1 %d %s\r\n", w.Code, http.StatusText(w.Code)); err != nil {
		return nil, nil, err
	}
	if err := w.Header().Write(w.rw); err != nil {
		return nil, nil, err
	}
	if _, err := w.rw.WriteString("\r\n"); err != nil {
		return nil, nil, err
	}
	if err := w.rw.Flush(); err != nil {
		return nil, nil, err
	}
	return w.conn, w.rw, nil
}

// RequireNoLibraryError fails the test if err, or an error it wraps, comes from the
// WebSocket library. Callers could depend on such an error, and a change of library
// would then break them without a compile error.
func RequireNoLibraryError(tb testing.TB, err error) {
	tb.Helper()
	for _, e := range chain(err) {
		if errors.Is(e, websocket.ErrMessageTooBig) {
			tb.Fatalf("error %q wraps the library's ErrMessageTooBig", err)
		}
		typ := reflect.TypeOf(e)
		for typ.Kind() == reflect.Pointer {
			typ = typ.Elem()
		}
		if strings.HasPrefix(typ.PkgPath(), libraryPath) {
			tb.Fatalf("error %q wraps %s from the WebSocket library", err, typ)
		}
	}
}

const libraryPath = "github.com/coder/websocket"

// chain returns err and every error it wraps.
func chain(err error) []error {
	if err == nil {
		return nil
	}
	errs := []error{err}
	if e, ok := err.(interface{ Unwrap() error }); ok {
		errs = append(errs, chain(e.Unwrap())...)
	}
	if e, ok := err.(interface{ Unwrap() []error }); ok {
		for _, wrapped := range e.Unwrap() {
			errs = append(errs, chain(wrapped)...)
		}
	}
	return errs
}
