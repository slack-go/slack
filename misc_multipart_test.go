package slack

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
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

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestMultipartUploadWaitsForBoundaryWrite(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprintf("fail=%t", fail), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				writing, release := make(chan struct{}), make(chan struct{})
				written := make(chan error, 1)
				// Like HTTP/2 waiting for window credit, the transport has
				// read the boundary but cannot send it yet.
				dst := writerFunc(func(p []byte) (int, error) {
					if bytes.Contains(p, []byte("--\r\n")) {
						close(writing)
						<-release
						if fail {
							return 0, io.ErrClosedPipe
						}
					}
					return len(p), nil
				})
				client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					go func() { written <- req.Write(dst) }()
					<-writing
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
				if err, want := <-done, <-written; !errors.Is(err, want) {
					t.Fatalf("got %v, want write result %v", err, want)
				}
			})
		})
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
			respondFirst := false
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				rc := http.NewResponseController(w)
				_ = rc.EnableFullDuplex() // HTTP/2 is always full duplex.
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

			upload := func(r io.Reader, intf any) error {
				_, err := postWithMultipartResponse(t.Context(), server.Client(), server.URL,
					"file.txt", "file", "test-token", nil, r, intf, discard{})
				return err
			}

			for _, intf := range []any{nil, &SlackResponse{}} {
				if err := upload(strings.NewReader(contents), intf); err != nil {
					t.Fatalf("complete upload with response %T: %v", intf, err)
				}
				if err := <-requestErr; err != nil {
					t.Fatalf("server read: %v", err)
				}
			}

			respondFirst = true
			source, writer := io.Pipe() // blocks, so the file can never complete
			defer writer.Close()
			var incomplete *IncompleteUploadError
			if err := upload(source, &SlackResponse{}); !errors.As(err, &incomplete) {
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
	for _, abandon := range []bool{false, true} {
		t.Run(fmt.Sprintf("abandon=%t", abandon), func(t *testing.T) {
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
				transport := multipartTestClient(func(req *http.Request) (*http.Response, error) {
					go func() {
						defer req.Body.Close()
						_, _ = io.Copy(io.Discard, req.Body)
					}()
					<-reading
					if abandon {
						_ = req.Body.Close()
					}
					return &http.Response{Request: req, StatusCode: http.StatusOK, Body: body}, nil
				})
				var client httpClient = transport
				limit := uploadResponseGrace
				if !abandon {
					limit = time.Second
					client = &http.Client{Transport: transport, Timeout: limit}
				}
				ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
				defer cancel()
				start := time.Now()
				err := New("test-token", OptionHTTPClient(client)).UploadToURL(ctx, UploadToURLParameters{
					UploadURL: "https://files.slack.com/upload", Filename: "file.txt", Reader: source,
				})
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
