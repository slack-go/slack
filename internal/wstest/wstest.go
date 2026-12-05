// Package wstest checks that errors do not expose the WebSocket library.
package wstest

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// RequireNoLibraryError fails the test if err, or an error it wraps, comes from the
// WebSocket library. Callers could depend on such an error, and a change of library
// would then break them without a compile error.
func RequireNoLibraryError(tb testing.TB, err error) {
	tb.Helper()
	for _, e := range chain(err) {
		for _, sentinel := range []error{websocket.ErrBadHandshake, websocket.ErrCloseSent, websocket.ErrReadLimit} {
			if errors.Is(e, sentinel) {
				tb.Fatalf("error %q wraps the library's %q", err, sentinel)
			}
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

const libraryPath = "github.com/gorilla/websocket"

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
