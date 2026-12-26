package slack

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

func TestMultipartUploadRequestFailure(t *testing.T) {
	dialErr := errors.New("connection failed")
	tests := []struct {
		name     string
		path     string
		canceled bool
		wantErr  error
	}{
		{name: "invalid request URL", path: "://invalid"},
		{name: "connection failure", path: "https://example.test/upload", wantErr: dialErr},
		{name: "canceled request", path: "https://example.test/upload", canceled: true, wantErr: context.Canceled},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// synctest fails if the upload returns with a writer still blocked.
			synctest.Test(t, func(t *testing.T) {
				transport := &http.Transport{
					DialContext: func(context.Context, string, string) (net.Conn, error) {
						return nil, dialErr
					},
				}
				defer transport.CloseIdleConnections()
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tt.canceled {
					cancel()
				}

				_, err := postWithMultipartResponse(ctx, &http.Client{Transport: transport}, tt.path,
					"file.txt", "file", "test-token", url.Values{"title": {"test"}}, strings.NewReader("contents"), nil, discard{})
				if err == nil {
					t.Fatal("expected the upload to fail")
				}
				if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
					t.Fatalf("got %v, want %v", err, tt.wantErr)
				}
			})
		})
	}
}

type multipartTestClient func(*http.Request) (*http.Response, error)

func (f multipartTestClient) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func (f multipartTestClient) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

// Middleware can make a separate request with the upload's context, for
// example to refresh a token. Its trace must not determine the upload result.
func TestMultipartUploadIgnoresEarlierWrite(t *testing.T) {
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		other, err := http.NewRequestWithContext(req.Context(), http.MethodGet, "https://example.test/", nil)
		if err != nil {
			return nil, err
		}
		_ = other.Write(writerFunc(func([]byte) (int, error) { return 0, io.ErrClosedPipe }))
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	if err := New("test", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
		UploadURL: "https://files.slack.com/upload", Content: "data",
	}); err != nil {
		t.Fatal(err)
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestMultipartUploadWaitsForBoundaryWrite(t *testing.T) {
	for _, test := range []struct {
		name                               string
		fail, earlier, nested, overlapping bool
	}{
		{name: "success"},
		{name: "failure", fail: true},
		{name: "earlier request", earlier: true},
		{name: "nested request", fail: true, nested: true},
		{name: "overlapping request finishes last", fail: true, overlapping: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				writing, release := make(chan struct{}), make(chan struct{})
				releaseOther := make(chan struct{})
				written := make(chan error, 1)
				// Like HTTP/2 waiting for window credit, the transport has
				// read the boundary but cannot send it yet.
				dst := writerFunc(func(p []byte) (int, error) {
					if bytes.Contains(p, []byte("--\r\n")) {
						close(writing)
						<-release
						if test.fail {
							return 0, io.ErrClosedPipe
						}
					}
					return len(p), nil
				})
				client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					other, err := http.NewRequestWithContext(req.Context(), http.MethodGet, "https://example.test/", nil)
					if err != nil {
						return nil, err
					}
					if test.earlier {
						_ = other.Write(io.Discard)
					}
					go func() { written <- req.Write(dst) }()
					<-writing
					if test.overlapping {
						go func() {
							_ = other.Write(writerFunc(func(p []byte) (int, error) {
								<-releaseOther
								return len(p), nil
							}))
						}()
					} else if test.nested {
						_ = other.Write(io.Discard)
					}
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
				})
				done := make(chan error, 1)
				go func() {
					done <- New("test-token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
						UploadURL: "https://files.slack.com/upload", Filename: "file.txt", Content: "contents",
					})
				}()
				synctest.Wait()
				if len(done) != 0 {
					t.Error("returned before writing the boundary")
				}
				close(release)
				want := <-written
				close(releaseOther)
				if err := <-done; !errors.Is(err, want) {
					t.Fatalf("got %v, want write result %v", err, want)
				}
			})
		})
	}
}

func bufferMultipartRequest(t *testing.T, req *http.Request) {
	t.Helper()
	data, err := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	req.Body = io.NopCloser(bytes.NewReader(data))
}

func failBoundaryWrite(t *testing.T, req *http.Request) error {
	t.Helper()
	err := req.Write(writerFunc(func(p []byte) (int, error) {
		if bytes.Contains(p, []byte("--\r\n")) {
			return 0, io.ErrClosedPipe
		}
		return len(p), nil
	}))
	if err == nil {
		t.Fatal("expected a failed boundary write")
	}
	return err
}

func TestMultipartUploadInvalidConfirmationAfterWriteFailure(t *testing.T) {
	var writeErr error
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		writeErr = failBoundaryWrite(t, req)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(io.MultiReader(strings.NewReader(`{"ok":true}`), strings.NewReader("!")))}, nil
	})
	err := New("token", OptionHTTPClient(client)).SetAppIcon("token", "A1", SetAppIconParameters{File: strings.NewReader("icon")})
	if _, ok := errors.AsType[*IncompleteUploadError](err); ok || !errors.Is(err, writeErr) {
		t.Fatalf("invalid JSON confirmed acceptance: %v", err)
	}
}

func TestMultipartUploadEOFOnReturn(t *testing.T) {
	var body io.ReadCloser
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		body = req.Body
		t.Cleanup(func() { body.Close() })
		if err := req.ParseMultipartForm(1024); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})

	_, err := postWithMultipartResponse(t.Context(), client, "https://example.test/upload",
		"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := body.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("last request read returned %v, want EOF", err)
	}
}

func TestMultipartUploadPartialBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			t.Cleanup(func() { req.Body.Close() })
			// Stop at the CRLF that starts the final boundary, without reading ahead.
			scanner := bufio.NewScanner(iotest.OneByteReader(req.Body))
			for scanner.Scan() {
				if scanner.Text() == "contents" {
					return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
				}
			}
			return nil, io.ErrUnexpectedEOF
		})

		_, err := postWithMultipartResponse(t.Context(), client, "https://example.test/upload",
			"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
		if !errors.Is(err, errUploadStopped) {
			t.Fatalf("got %v, want an interrupted boundary write", err)
		}
	})
}

func TestMultipartUploadReaderError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		readErr := errors.New("file read failed")
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if _, err := io.Copy(io.Discard, req.Body); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("OK"))}, nil
		})

		_, err := postWithMultipartResponse(t.Context(), client, "https://example.test/upload",
			"file.txt", "file", "test-token", nil, iotest.ErrReader(readErr), nil, discard{})
		if !errors.Is(err, readErr) {
			t.Fatalf("got %v, want the source reader error %v", err, readErr)
		}
	})
}

// Real transports must finish an upload after early headers, and abort one that
// the server answered without reading.
func TestMultipartUploadEarlyHeaders(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("http2=%t", http2), func(t *testing.T) {
			contents := strings.Repeat("x", 4<<20)
			requestErr := make(chan error, 1)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rc := http.NewResponseController(w)
				_ = rc.EnableFullDuplex() // HTTP/2 is always full duplex.
				respondFirst := r.URL.Path == "/early"
				if respondFirst {
					_, _ = io.WriteString(w, `{"ok":true}`)
				}
				if err := rc.Flush(); err != nil {
					t.Error(err)
				}
				n, err := io.Copy(io.Discard, r.Body)
				if err == nil && n < int64(len(contents)) {
					err = fmt.Errorf("request ended cleanly after %d bytes", n)
					t.Error(err)
				}
				requestErr <- err
				if !respondFirst {
					_, _ = io.WriteString(w, `{"ok":true}`)
				}
			}))
			server.EnableHTTP2 = http2
			server.StartTLS()
			defer server.Close()

			upload := func(path string, r io.Reader, intf any) error {
				_, err := postWithMultipartResponse(t.Context(), server.Client(), server.URL+path,
					"file.txt", "file", "test-token", nil, r, intf, discard{})
				return err
			}

			for _, intf := range []any{nil, &SlackResponse{}} {
				if err := upload("/complete", strings.NewReader(contents), intf); err != nil {
					t.Fatalf("complete upload with response %T: %v", intf, err)
				}
				if err := <-requestErr; err != nil {
					t.Fatalf("server read: %v", err)
				}
			}

			source, writer := io.Pipe() // blocks, so the file can never complete
			defer writer.Close()
			var incomplete *IncompleteUploadError
			if err := upload("/early", source, &SlackResponse{}); !errors.As(err, &incomplete) {
				t.Fatalf("got %v, want IncompleteUploadError", err)
			}
			if err := <-requestErr; err == nil {
				t.Fatal("server saw a truncated upload as a complete request")
			}
		})
	}
}

func TestMultipartUploadCanceledAfterHeaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		source, sourceWriter := io.Pipe()
		defer sourceWriter.Close()
		body, bodyWriter := io.Pipe()
		defer bodyWriter.Close()
		requestDone := make(chan error, 1)
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			go func() {
				defer req.Body.Close()
				_, err := io.Copy(io.Discard, req.Body)
				requestDone <- err
			}()
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		})
		ctx, cancel := context.WithCancelCause(t.Context())
		done := make(chan error, 1)
		go func() {
			done <- New("test-token", OptionHTTPClient(client)).UploadToURL(ctx, UploadToURLParameters{
				UploadURL: "https://files.slack.com/upload", Filename: "file.txt", Reader: source,
			})
		}()
		// Neither the source nor the response can make progress until we return.
		synctest.Wait()
		cause := errors.New("stop upload")
		cancel(cause)
		synctest.Wait()
		select {
		case err := <-done:
			if !errors.Is(err, cause) || !errors.Is(err, errUploadStopped) {
				t.Fatalf("got %v, want the cancellation cause and an interrupted upload", err)
			}
		default:
			t.Fatal("cancellation did not unblock UploadToURL")
		}
		if err := <-requestDone; !errors.Is(err, errUploadStopped) {
			t.Fatalf("request body returned %v, want an interrupted upload", err)
		}
	})
}

func TestMultipartUploadCanceledDuringGrace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body, writer := io.Pipe()
		defer writer.Close()
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if _, err := io.Copy(io.Discard, req.Body); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: body, Request: req}, nil
		})
		cause := errors.New("caller deadline")
		ctx, cancel := context.WithTimeoutCause(t.Context(), uploadResponseGrace/2, cause)
		defer cancel()
		_, err := postWithMultipartResponse(ctx, client, "https://example.test/upload",
			"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
		if !errors.Is(err, cause) {
			t.Fatalf("got %v, want the caller's deadline cause", err)
		}
	})
}

func TestMultipartUploadBlockedSource(t *testing.T) {
	for _, test := range []struct {
		name                  string
		abandon, webAPI, idle bool
	}{
		{name: "idle", idle: true},
		{name: "JSON idle", webAPI: true, idle: true},
		{name: "client timeout"},
		{name: "abandoned", abandon: true},
		{name: "JSON client timeout", webAPI: true},
		{name: "JSON abandoned", webAPI: true, abandon: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				reading, release := make(chan struct{}), make(chan struct{})
				defer close(release)
				source := readerFunc(func([]byte) (int, error) {
					close(reading)
					<-release
					return 0, io.EOF
				})
				body, writer := io.Pipe()
				defer writer.Close()
				time.AfterFunc(time.Hour, func() { _ = writer.Close() })
				transport := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					go func() {
						defer req.Body.Close()
						_, _ = io.Copy(io.Discard, req.Body)
					}()
					<-reading
					if test.abandon {
						_ = req.Body.Close()
					}
					return &http.Response{Request: req, StatusCode: http.StatusOK, Body: body}, nil
				})
				var client httpClient = transport
				limit := uploadResponseGrace
				if !test.abandon && !test.idle {
					limit = time.Second
					client = &http.Client{Transport: transport, Timeout: limit}
				}
				ctx := t.Context()
				start := time.Now()
				api := New("test-token", OptionHTTPClient(client))
				var err error
				if test.webAPI {
					err = api.SetAppIconContext(ctx, "token", "A1", SetAppIconParameters{File: source})
				} else {
					err = api.UploadToURL(ctx, UploadToURLParameters{
						UploadURL: "https://files.slack.com/upload", Filename: "file.txt", Reader: source,
					})
				}
				if !errors.Is(err, errUploadStopped) || !errors.Is(err, context.DeadlineExceeded) {
					t.Errorf("got %v, want interrupted upload and timeout", err)
				}
				if elapsed := time.Since(start); elapsed != limit {
					t.Errorf("returned after %v, want %v", elapsed, limit)
				}
			})
		})
	}
}

func TestMultipartUploadGraceIncludesHeaders(t *testing.T) {
	for _, delay := range []time.Duration{4 * time.Second, time.Hour} {
		t.Run(delay.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn, peer := net.Pipe()
				defer peer.Close()
				transport := &http.Transport{
					DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil },
				}
				defer transport.CloseIdleConnections()
				go func() {
					req, err := http.ReadRequest(bufio.NewReader(peer))
					if err != nil {
						t.Error(err)
						return
					}
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						t.Error(err)
						return
					}
					time.AfterFunc(delay, func() {
						_, _ = io.WriteString(peer, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n")
						time.AfterFunc(2*time.Second, func() { _, _ = io.WriteString(peer, "OK") })
					})
				}()
				start := time.Now()
				_, err := postWithMultipartResponse(t.Context(), &http.Client{Transport: transport}, "http://example.test/upload",
					"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
				if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != uploadResponseGrace {
					t.Fatalf("got %v after %v, want timeout after %v", err, time.Since(start), uploadResponseGrace)
				}
			})
		})
	}
}

func TestMultipartUploadStalledResponse(t *testing.T) {
	for _, test := range []struct {
		name      string
		webAPI    bool
		status    int
		sourceErr error
		timeout   time.Duration
		cancel    bool
	}{
		{name: "missing response request", status: 200, timeout: time.Second},
		{name: "JSON client deadline", webAPI: true, status: 200, timeout: time.Second},
		{name: "JSON caller cancellation", webAPI: true, status: 200, cancel: true},
		{name: "JSON after reader failure", webAPI: true, status: 200, sourceErr: io.ErrUnexpectedEOF},
		{name: "debug log", status: 500, timeout: time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				body, writer := io.Pipe()
				defer writer.Close()
				// Let a broken implementation return instead of deadlocking.
				time.AfterFunc(time.Hour, func() { _ = writer.Close() })
				rt := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					defer req.Body.Close()
					_, _ = io.Copy(io.Discard, req.Body)
					return &http.Response{StatusCode: test.status, Body: body}, nil
				})
				client := &http.Client{Transport: rt, Timeout: test.timeout}
				api := New("token", OptionHTTPClient(client), OptionRetry(1), OptionDebug(true), OptionLog(log.New(io.Discard, "", 0)))
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				limit, cause := test.timeout, context.DeadlineExceeded
				if test.cancel {
					limit, cause = time.Second, errors.New("stop")
					time.AfterFunc(limit, func() { cancel(cause) })
				}
				var source io.Reader = strings.NewReader("contents")
				if test.sourceErr != nil {
					limit = uploadResponseGrace
					source = iotest.ErrReader(test.sourceErr)
				}
				start := time.Now()
				var err error
				if test.webAPI {
					err = api.SetAppIconContext(ctx, "token", "A1", SetAppIconParameters{File: source})
				} else {
					err = api.UploadToURL(ctx, UploadToURLParameters{UploadURL: "https://files.slack.com/upload", Reader: source})
				}
				if elapsed := time.Since(start); elapsed != limit {
					t.Errorf("returned after %v, want %v", elapsed, limit)
				}
				if test.status != http.StatusOK {
					if status, ok := errors.AsType[StatusCodeError](err); !ok || status.Code != test.status {
						t.Errorf("lost HTTP status: %v", err)
					}
				} else if !errors.Is(err, cause) || (test.sourceErr != nil && !errors.Is(err, test.sourceErr)) {
					t.Errorf("got %v, want %v and %v", err, cause, test.sourceErr)
				}
			})
		})
	}
}

func TestMultipartUploadHeaderTimeoutKeepsErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transportErr := errors.New("transport failed")
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			_, err := io.Copy(io.Discard, req.Body)
			<-req.Context().Done()
			return nil, errors.Join(err, transportErr, req.Context().Err())
		})
		err := New("test", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
			UploadURL: "https://files.slack.com/upload", Reader: iotest.ErrReader(io.ErrUnexpectedEOF),
		})
		for _, want := range []error{context.DeadlineExceeded, io.ErrUnexpectedEOF, transportErr} {
			if !errors.Is(err, want) {
				t.Errorf("got %v, missing %v", err, want)
			}
		}
	})
}

func TestMultipartUploadIndependentFailures(t *testing.T) {
	for _, status := range []int{0, http.StatusBadRequest, http.StatusTooManyRequests} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			transportErr := errors.New("connection failed")
			client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
				defer req.Body.Close()
				_, _ = io.Copy(io.Discard, req.Body)
				if status == 0 {
					return nil, transportErr
				}
				return &http.Response{StatusCode: status, Header: http.Header{"Retry-After": {"2"}}, Body: http.NoBody}, nil
			})
			err := New("test", OptionHTTPClient(client), OptionRetry(1)).UploadToURL(t.Context(), UploadToURLParameters{
				UploadURL: "https://files.slack.com/upload", Reader: iotest.ErrReader(io.ErrUnexpectedEOF),
			})
			if !errors.Is(err, io.ErrUnexpectedEOF) {
				t.Errorf("lost reader error: %v", err)
			}
			switch status {
			case 0:
				if !errors.Is(err, transportErr) {
					t.Errorf("lost transport error: %v", err)
				}
			case http.StatusBadRequest:
				if e, ok := errors.AsType[StatusCodeError](err); !ok || e.Code != status {
					t.Errorf("lost HTTP status: %v", err)
				}
			case http.StatusTooManyRequests:
				if e, ok := errors.AsType[*RateLimitedError](err); !ok || e.RetryAfter != 2*time.Second {
					t.Errorf("lost retry information: %v", err)
				}
			}
		})
	}
}

func TestMultipartUploadStopIsNotEOF(t *testing.T) {
	source, writer := io.Pipe()
	defer writer.Close()
	upload, _ := startMultipartUpload(nil, "file", "file.txt", source)
	defer upload.Close()
	if err := upload.stop(); !errors.Is(err, errUploadStopped) {
		t.Fatalf("got %v, want an incomplete upload", err)
	}
	if _, err := io.Copy(io.Discard, upload); !errors.Is(err, errUploadStopped) {
		t.Fatalf("got %v, want the request body to fail", err)
	}
}

type stalledUploadResponse struct {
	release chan struct{}
	closed  chan struct{}
}

func (b *stalledUploadResponse) Read([]byte) (int, error) {
	<-b.release
	return 0, io.EOF
}

func (b *stalledUploadResponse) Close() error {
	close(b.closed)
	return nil
}

func TestMultipartUploadCloseAfterRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := &stalledUploadResponse{release: make(chan struct{}), closed: make(chan struct{})}
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			if _, err := io.Copy(io.Discard, req.Body); err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
		})
		_, err := postWithMultipartResponse(t.Context(), client, "https://example.test/upload",
			"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("got %v, want an upload response timeout", err)
		}
		select {
		case <-body.closed:
			t.Error("response closed while Read was blocked")
		default:
		}
		close(body.release)
		synctest.Wait()
		select {
		case <-body.closed:
		default:
			t.Error("response left open after Read returned")
		}
	})
}

func TestMultipartUploadUnfinishedResponse(t *testing.T) {
	// Closing a gzip response can wait for a blocked read.
	for _, encoding := range []string{"identity", "gzip"} {
		t.Run(encoding, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				conn, serverConn := net.Pipe()
				defer serverConn.Close()
				transport := &http.Transport{
					DialContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil },
				}
				defer transport.CloseIdleConnections()
				go func() {
					req, err := http.ReadRequest(bufio.NewReader(serverConn))
					if err != nil {
						t.Error(err)
						return
					}
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						t.Error(err)
					}
					// Confirm the upload, but never end the response.
					fmt.Fprintf(serverConn, "HTTP/1.1 200 OK\r\nContent-Encoding: %s\r\nTransfer-Encoding: chunked\r\n\r\n", encoding)
				}()

				_, err := postWithMultipartResponse(t.Context(), &http.Client{Transport: transport}, "http://example.test/upload",
					"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("got %v, want an upload response timeout", err)
				}
			})
		})
	}
}

func TestMultipartUploadBodyClosedByTransport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			// Let the writer block, then finish failing before the upload is stopped.
			synctest.Wait()
			_ = req.Body.Close()
			synctest.Wait()
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})

		_, err := postWithMultipartResponse(t.Context(), client, "https://example.test/upload",
			"file.txt", "file", "test-token", nil, strings.NewReader("contents"), nil, discard{})
		if !errors.Is(err, errUploadStopped) {
			t.Fatalf("got %v, want %v", err, errUploadStopped)
		}
	})
}

func TestMultipartUploadReaderErrorAfterEarlyHeaders(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()

	// The reader can fail with the same error that a closed pipe returns.
	for _, readErr := range []error{errors.New("file read failed"), io.ErrClosedPipe} {
		headers := make(chan struct{})
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer close(headers)
			return server.Client().Do(req)
		})
		source := readerFunc(func([]byte) (int, error) {
			<-headers
			return 0, readErr
		})
		// The transport reports the reader error again when the response is read.
		_, err := postWithMultipartResponse(t.Context(), client, server.URL,
			"file.txt", "file", "test-token", nil, source, nil, discard{})
		if err != readErr { //nolint:errorlint // The original error must be returned unwrapped.
			t.Fatalf("got %v, want %v", err, readErr)
		}
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestMultipartUploadProgressAfterHeaders(t *testing.T) {
	for _, stall := range []bool{false, true} {
		t.Run(fmt.Sprintf("stall=%t", stall), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				source, file := io.Pipe()
				defer file.Close()
				response, reply := io.Pipe()
				defer reply.Close()
				time.AfterFunc(time.Hour, func() { _ = reply.Close() })
				const interval = uploadResponseGrace - time.Second
				client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					go func() {
						defer req.Body.Close()
						if _, err := io.Copy(io.Discard, req.Body); err == nil {
							// The response still has time to finish after the final byte.
							time.AfterFunc(interval, func() { _ = reply.Close() })
						}
					}()
					for i := 1; i <= 3; i++ {
						time.AfterFunc(time.Duration(i)*interval, func() {
							_, _ = file.Write([]byte("x"))
							if i == 3 && !stall {
								_ = file.Close()
							}
						})
					}
					return &http.Response{StatusCode: http.StatusOK, Body: response}, nil
				})
				start := time.Now()
				err := New("token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
					UploadURL: "https://files.slack.com/upload", Reader: source,
				})
				if stall {
					if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, errUploadStopped) || time.Since(start) != 3*interval+uploadResponseGrace {
						t.Fatalf("got %v after %v, want timeout one grace period after progress stopped", err, time.Since(start))
					}
				} else if err != nil || time.Since(start) != 4*interval {
					t.Fatalf("upload stopped after %v: %v", time.Since(start), err)
				}
			})
		})
	}
}

func TestMultipartUploadLastReadFailsWithData(t *testing.T) {
	sourceErr := errors.New("source failed with partial data")
	source := readerFunc(func(p []byte) (int, error) { return copy(p, "partial"), sourceErr })
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		// Stop in the middle of the last buffer. io.Copy sees the write
		// failure before it can return the error from the same Read.
		scanner := bufio.NewScanner(iotest.OneByteReader(req.Body))
		for scanner.Scan() {
			if scanner.Text() == "" {
				break
			}
		}
		if _, err := io.CopyN(io.Discard, req.Body, 1); err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusBadRequest, Body: http.NoBody}, nil
	})
	err := New("token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
		UploadURL: "https://files.slack.com/upload", Reader: source,
	})
	if _, ok := errors.AsType[StatusCodeError](err); !ok || !errors.Is(err, sourceErr) {
		t.Fatalf("got %v, want source and HTTP errors", err)
	}
}

func TestMultipartUploadDoesNotResumeStoppedReader(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		started, release := make(chan struct{}), make(chan struct{})
		calls := 0
		source := readerFunc(func([]byte) (int, error) {
			calls++
			if calls > 1 {
				return 0, io.EOF
			}
			close(started)
			<-release
			return 0, nil
		})
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			go func() {
				defer req.Body.Close()
				_, _ = io.Copy(io.Discard, req.Body)
			}()
			<-started
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		err := New("token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
			UploadURL: "https://files.slack.com/upload", Reader: source,
		})
		close(release)
		synctest.Wait()
		if !errors.Is(err, errUploadStopped) || calls != 1 {
			t.Fatalf("got %v and %d reads, want interruption with one read", err, calls)
		}
	})
}

type blockingUploadClose struct {
	io.Reader
	ctxDone <-chan struct{}
}

func (b blockingUploadClose) Close() error {
	<-b.ctxDone
	return nil
}

func TestMultipartUploadTimeoutDuringClose(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("read errors=%t", fail), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				responseErr := errors.New("response failed")
				var source io.Reader = strings.NewReader("contents")
				var response io.Reader = http.NoBody
				if fail {
					source = iotest.ErrReader(io.ErrUnexpectedEOF)
					response = iotest.ErrReader(responseErr)
				}
				client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					defer req.Body.Close()
					_, _ = io.Copy(io.Discard, req.Body)
					body := blockingUploadClose{response, req.Context().Done()}
					return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
				})
				start := time.Now()
				err := New("token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
					UploadURL: "https://files.slack.com/upload", Reader: source,
				})
				if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != uploadResponseGrace {
					t.Errorf("got %v after %v, want deadline during response cleanup", err, time.Since(start))
				}
				if fail && (!errors.Is(err, io.ErrUnexpectedEOF) || !errors.Is(err, responseErr)) {
					t.Errorf("lost request or response read failure: %v", err)
				}
			})
		})
	}
}

func TestMultipartUploadFailedBoundaryWithStalledReply(t *testing.T) {
	for _, buffered := range []bool{false, true} {
		t.Run(fmt.Sprintf("buffered=%t", buffered), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				response, reply := io.Pipe()
				defer reply.Close()
				time.AfterFunc(time.Hour, func() { _ = reply.Close() })
				var writeErr error
				client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					if buffered {
						bufferMultipartRequest(t, req)
						synctest.Wait()
					}
					writeErr = failBoundaryWrite(t, req)
					return &http.Response{StatusCode: http.StatusOK, Body: response}, nil
				})
				start := time.Now()
				err := New("token", OptionHTTPClient(client)).SetAppIcon("token", "A1", SetAppIconParameters{File: strings.NewReader("icon")})
				if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, writeErr) || time.Since(start) != uploadResponseGrace {
					t.Fatalf("got %v after %v, want deadline and boundary failure", err, time.Since(start))
				}
			})
		})
	}
}

func TestMultipartUploadBufferedBeforeWrite(t *testing.T) {
	var writeErr error
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		// Middleware buffers the body, then refreshes credentials before
		// sending the actual request. Both requests share the same trace.
		bufferMultipartRequest(t, req)
		other, err := http.NewRequestWithContext(req.Context(), http.MethodGet, "https://example.test/", nil)
		if err != nil {
			return nil, err
		}
		if err := other.Write(io.Discard); err != nil {
			return nil, err
		}
		writeErr = failBoundaryWrite(t, req)
		return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
	})
	err := New("token", OptionHTTPClient(client)).UploadToURL(t.Context(), UploadToURLParameters{
		UploadURL: "https://files.slack.com/upload", Content: "data",
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("got %v, want %v", err, writeErr)
	}
}

func TestMultipartUploadReaderReturnsEarlierInterruption(t *testing.T) {
	// A pipe can pass on a previous upload error with its own independent cause.
	sourceErr := errors.Join(&IncompleteUploadError{Err: errUploadStopped}, io.ErrUnexpectedEOF)
	client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
		defer req.Body.Close()
		_, _ = io.Copy(io.Discard, req.Body)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":false,"error":"bad_format"}`))}, nil
	})
	err := New("token", OptionHTTPClient(client)).SetAppIcon("token", "A1", SetAppIconParameters{File: iotest.ErrReader(sourceErr)})
	if rejection, ok := errors.AsType[SlackErrorResponse](err); !ok || rejection.Err != "bad_format" || !errors.Is(err, sourceErr) {
		t.Fatalf("got %v, want the Slack error and the original source failure", err)
	}
}

func TestMultipartUploadBufferedWriteStalls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		response, reply := io.Pipe()
		defer reply.Close()
		time.AfterFunc(time.Hour, func() { _ = reply.Close() })
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			bufferMultipartRequest(t, req)
			synctest.Wait()
			writing := make(chan struct{})
			go func() {
				_ = req.Write(writerFunc(func(p []byte) (int, error) {
					if bytes.Contains(p, []byte("--\r\n")) {
						close(writing)
						<-req.Context().Done()
						return 0, req.Context().Err()
					}
					return len(p), nil
				}))
			}()
			<-writing
			return &http.Response{StatusCode: http.StatusOK, Body: response}, nil
		})
		start := time.Now()
		err := New("token", OptionHTTPClient(client)).SetAppIcon("token", "A1", SetAppIconParameters{File: strings.NewReader("icon")})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != uploadResponseGrace {
			t.Fatalf("got %v after %v, want deadline while sending the boundary", err, time.Since(start))
		}
	})
}
