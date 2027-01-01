package slack

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newSetAppIconTestClient(t *testing.T, handler http.HandlerFunc, options ...Option) *Client {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	return New("client-token", append(options, OptionAPIURL(ts.URL+"/"))...)
}

// The handlers run on the server goroutine, so they use assert, not require.

func TestSetAppIconURL(t *testing.T) {
	api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/apps.icon.set", r.URL.Path)
		assert.Equal(t, "application/x-www-form-urlencoded", r.Header.Get("Content-Type"))
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, "caller-token", r.FormValue("token"))
		assert.Equal(t, "A123", r.FormValue("app_id"))
		assert.Equal(t, "https://example.com/icon.png", r.FormValue("url"))

		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"ok": true}`))
	})

	err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{
		URL: "https://example.com/icon.png",
	})
	require.NoError(t, err)
}

func TestSetAppIconFile(t *testing.T) {
	api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer caller-token", r.Header.Get("Authorization"))
		if !assert.NoError(t, r.ParseMultipartForm(1024)) {
			return
		}
		assert.Equal(t, "A123", r.FormValue("app_id"))
		assert.Empty(t, r.FormValue("url"))

		file, header, err := r.FormFile("file")
		if !assert.NoError(t, err) {
			return
		}
		defer file.Close()
		contents, err := io.ReadAll(file)
		assert.NoError(t, err)
		assert.Equal(t, "app-icon.png", header.Filename)
		assert.Equal(t, "image contents", string(contents))

		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"ok": true}`))
	})

	err := api.SetAppIconContext(context.Background(), "caller-token", "A123", SetAppIconParameters{
		File:     strings.NewReader("image contents"),
		Filename: "app-icon.png",
	})
	require.NoError(t, err)
}

func TestSetAppIconDefaultFilename(t *testing.T) {
	api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
		if !assert.NoError(t, r.ParseMultipartForm(1024)) {
			return
		}
		file, header, err := r.FormFile("file")
		if !assert.NoError(t, err) {
			return
		}
		defer file.Close()
		assert.Equal(t, "icon.png", header.Filename)

		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"ok": true}`))
	})

	err := api.SetAppIconContext(context.Background(), "caller-token", "A123", SetAppIconParameters{
		File: strings.NewReader("image contents"),
	})
	require.NoError(t, err)
}

func TestSetAppIconConfigTokenFallback(t *testing.T) {
	api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, "config-token", r.FormValue("token"))

		rw.Header().Set("Content-Type", "application/json")
		_, _ = rw.Write([]byte(`{"ok": true}`))
	}, OptionConfigToken("config-token"))

	err := api.SetAppIcon("", "A123", SetAppIconParameters{
		URL: "https://example.com/icon.png",
	})
	require.NoError(t, err)
}

func TestSetAppIconValidation(t *testing.T) {
	tests := []struct {
		name  string
		token string
		appID string
		icon  SetAppIconParameters
		error string
	}{
		{
			name:  "missing token and no configuration token",
			appID: "A123",
			icon:  SetAppIconParameters{URL: "https://example.com/icon.png"},
			error: "apps.icon.set: token cannot be empty",
		},
		{
			name:  "missing app ID",
			token: "caller-token",
			icon:  SetAppIconParameters{URL: "https://example.com/icon.png"},
			error: "apps.icon.set: app ID cannot be empty",
		},
		{
			name:  "missing image source",
			token: "caller-token",
			appID: "A123",
			error: "apps.icon.set: exactly one of URL or file must be provided",
		},
		{
			name:  "multiple image sources",
			token: "caller-token",
			appID: "A123",
			icon: SetAppIconParameters{
				URL:  "https://example.com/icon.png",
				File: strings.NewReader("image contents"),
			},
			error: "apps.icon.set: exactly one of URL or file must be provided",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			api := New("client-token")
			err := api.SetAppIconContext(context.Background(), test.token, test.appID, test.icon)
			assert.EqualError(t, err, test.error)
		})
	}
}

func TestSetAppIconErrors(t *testing.T) {
	t.Run("URL", func(t *testing.T) {
		api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{"ok": false, "error": "invalid_icon_size"}`))
		})

		err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{
			URL: "https://example.com/small.png",
		})
		assert.EqualError(t, err, "invalid_icon_size")
	})

	t.Run("file", func(t *testing.T) {
		api := newSetAppIconTestClient(t, func(rw http.ResponseWriter, r *http.Request) {
			assert.NoError(t, r.ParseMultipartForm(1024))
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{"ok": false, "error": "error_bad_format"}`))
		})

		err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{
			File: strings.NewReader("not an image"),
		})
		assert.EqualError(t, err, "error_bad_format")
	})
}

func TestSetAppIconReaderErrorWithEmptyResponse(t *testing.T) {
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		_, _ = io.Copy(io.Discard, req.Body)
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	api := New("client-token", OptionHTTPClient(client))
	err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{
		File: iotest.ErrReader(io.ErrUnexpectedEOF),
	})
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestSetAppIconReaderAndSlackErrors(t *testing.T) {
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		_, err := io.Copy(io.Discard, req.Body)
		require.ErrorIs(t, err, io.ErrUnexpectedEOF)
		body := `{"ok":false,"error":"error_bad_format","warning":"missing_charset","response_metadata":{"messages":["invalid image"]}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	var warnings []string
	api := New("client-token", OptionHTTPClient(client), OptionOnWarning(func(_ string, _ any, w *Warning) {
		warnings = append(warnings, w.Codes...)
	}))
	err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{
		File: iotest.ErrReader(io.ErrUnexpectedEOF),
	})
	var slackErr SlackErrorResponse
	require.ErrorAs(t, err, &slackErr)
	assert.Equal(t, "error_bad_format", slackErr.Err)
	assert.Equal(t, []string{"invalid image"}, slackErr.ResponseMetadata.Messages)
	assert.Equal(t, []string{"missing_charset"}, warnings)
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
}

func TestSetAppIconEarlyResponseReadError(t *testing.T) {
	// net/http reports the cause passed to a context.CancelCauseFunc.
	customCause := errors.New("shutting down")
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded, customCause, syscall.ECONNRESET} {
		t.Run(cause.Error(), func(t *testing.T) {
			client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
				t.Cleanup(func() { req.Body.Close() })
				readErr := fmt.Errorf("reading response: %w", cause)
				body := io.MultiReader(strings.NewReader(`{"ok":`), iotest.ErrReader(readErr))
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})
			api := New("client-token", OptionHTTPClient(client))
			err := api.SetAppIconContext(t.Context(), "caller-token", "A123", SetAppIconParameters{
				File: strings.NewReader("icon"),
			})
			require.ErrorContains(t, err, "upload response arrived before the file was fully read")
			require.ErrorIs(t, err, cause)
		})
	}
}

func TestSetAppIconResponseBeforeRequestEOF(t *testing.T) {
	upload := func(body string) error {
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			t.Cleanup(func() { req.Body.Close() })
			if err := req.ParseMultipartForm(1024); err != nil {
				return nil, err
			}
			// Return headers after the final boundary, but make the response
			// body wait for the transport's last read of the request.
			response := io.MultiReader(req.Body, strings.NewReader(body))
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(response)}, nil
		})
		api := New("client-token", OptionHTTPClient(client))
		return api.SetAppIcon("caller-token", "A123", SetAppIconParameters{File: strings.NewReader("icon")})
	}

	t.Run("success", func(t *testing.T) {
		require.NoError(t, upload(`{"ok":true}`))
	})
	t.Run("Slack error", func(t *testing.T) {
		err := upload(`{"ok":false,"error":"missing_scope","needed":"apps:write","provided":"apps:read"}`)
		var slackErr SlackErrorResponse
		require.ErrorAs(t, err, &slackErr)
		assert.Equal(t, "missing_scope", slackErr.Err)
		assert.Equal(t, "apps:write", slackErr.Needed)
		assert.Equal(t, "apps:read", slackErr.Provided)
	})
}

func TestSetAppIconKeepsUploadingWhileReadingResponse(t *testing.T) {
	upload := func(t *testing.T, status int) error {
		t.Helper()
		var rest strings.Builder
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			t.Cleanup(func() { req.Body.Close() })
			if _, err := io.CopyN(io.Discard, req.Body, 1); err != nil {
				return nil, err
			}
			// After flushing headers, the server reads the rest of the request
			// before sending its response.
			pr, pw := io.Pipe()
			go func() {
				if _, err := io.Copy(&rest, req.Body); err != nil {
					_ = pw.CloseWithError(err)
					return
				}
				_, _ = io.WriteString(pw, `{"ok":true}`)
				_ = pw.Close()
			}()
			return &http.Response{StatusCode: status, Body: pr}, nil
		})
		api := New("client-token", OptionHTTPClient(client), OptionDebug(true), OptionLog(log.New(io.Discard, "", 0)))
		err := api.SetAppIcon("caller-token", "A123", SetAppIconParameters{File: strings.NewReader("icon")})
		assert.Contains(t, rest.String(), "\r\n\r\nicon\r\n--")
		return err
	}

	t.Run("success", func(t *testing.T) {
		require.NoError(t, upload(t, http.StatusOK))
	})
	t.Run("debug logging on HTTP error", func(t *testing.T) {
		var statusErr StatusCodeError
		require.ErrorAs(t, upload(t, http.StatusBadRequest), &statusErr)
		assert.Equal(t, http.StatusBadRequest, statusErr.Code)
	})
}

func TestSetAppIconEarlyResponse(t *testing.T) {
	upload := func(body string, options ...Option) error {
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			// Respond after one byte of framing, before any icon data is sent.
			if _, err := io.CopyN(io.Discard, req.Body, 1); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		api := New("client-token", append(options, OptionHTTPClient(client))...)
		return api.SetAppIcon("caller-token", "A123", SetAppIconParameters{File: strings.NewReader("icon")})
	}

	t.Run("Slack error", func(t *testing.T) {
		var warnings []string
		err := upload(`{
			"ok":false, "error":"missing_scope", "needed":"apps:write", "provided":"apps:read",
			"warning":"missing_charset"
		}`, OptionOnWarning(func(_ string, _ any, w *Warning) {
			warnings = append(warnings, w.Codes...)
		}))
		assert.Equal(t, []string{"missing_charset"}, warnings)
		var slackErr SlackErrorResponse
		require.ErrorAs(t, err, &slackErr)
		assert.Equal(t, "missing_scope", slackErr.Err)
		assert.Equal(t, "apps:write", slackErr.Needed)
		assert.Equal(t, "apps:read", slackErr.Provided)
	})

	t.Run("incomplete success", func(t *testing.T) {
		var incomplete *IncompleteUploadError
		require.ErrorAs(t, upload(`{"ok":true}`), &incomplete)
	})

	for _, body := range []string{`{"ok":false}`, `{}`, `null`} {
		t.Run(body, func(t *testing.T) {
			err := upload(body)
			require.ErrorIs(t, err, errUploadStopped)
			var incomplete *IncompleteUploadError
			require.NotErrorAs(t, err, &incomplete)
		})
	}
}
