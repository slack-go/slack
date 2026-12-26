package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AppsManifestCreateResponseError ("/apps.manifest.create")
type AppsManifestCreateResponseError struct {
	Code             string `json:"code,omitempty"`
	Message          string `json:"message"`
	Pointer          string `json:"pointer"`
	RelatedComponent string `json:"related_component,omitempty"`
}

// ConversationsInviteResponseError ("/conversations.invite")
type ConversationsInviteResponseError struct {
	Error string `json:"error"`
	Ok    bool   `json:"ok"`
	User  string `json:"user"`
}

func (t ConversationsInviteResponseError) Err() error {
	if !t.Ok {
		return fmt.Errorf("conversations invite error (user: %s): %s", t.User, t.Error)
	}
	return nil
}

// SlackResponseErrors represents a union type for different error structures
type SlackResponseErrors struct {
	AppsManifestCreateResponseError  *AppsManifestCreateResponseError  `json:"-"`
	ConversationsInviteResponseError *ConversationsInviteResponseError `json:"-"`
	Message                          *string                           `json:"-"`
}

// MarshalJSON implements custom marshaling for SlackResponseErrors
func (e SlackResponseErrors) MarshalJSON() ([]byte, error) {
	if e.AppsManifestCreateResponseError != nil {
		return json.Marshal(e.AppsManifestCreateResponseError)
	}
	if e.ConversationsInviteResponseError != nil {
		return json.Marshal(e.ConversationsInviteResponseError)
	}
	if e.Message != nil {
		return json.Marshal(*e.Message)
	}
	return []byte("null"), nil
}

// UnmarshalJSON replaces e with the decoded error variant on success. JSON null
// leaves e unchanged. After a decoding error, callers must not rely on its contents.
func (e *SlackResponseErrors) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}

	// Try to determine the error type by checking for unique fields
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		// If we can't unmarshal as object, try as string (fallback case)
		//
		// For more details on this specific problem look up issue
		// https://github.com/slack-go/slack/issues/1446.
		var stringError string
		if stringErr := json.Unmarshal(data, &stringError); stringErr == nil {
			*e = SlackResponseErrors{Message: &stringError}
			return nil
		}
		return err
	}

	if _, hasPointer := raw["pointer"]; hasPointer {
		if _, hasMessage := raw["message"]; hasMessage {
			var amc AppsManifestCreateResponseError
			if err := json.Unmarshal(data, &amc); err != nil {
				return err
			}
			*e = SlackResponseErrors{AppsManifestCreateResponseError: &amc}
			return nil
		}
	}

	if _, hasUser := raw["user"]; hasUser {
		if _, hasError := raw["error"]; hasError {
			if _, hasOk := raw["ok"]; hasOk {
				var ci ConversationsInviteResponseError
				if err := json.Unmarshal(data, &ci); err != nil {
					return err
				}
				*e = SlackResponseErrors{ConversationsInviteResponseError: &ci}
				return nil
			}
		}
	}

	return fmt.Errorf("unknown error structure: %s", string(data))
}

// SlackResponse handles parsing out errors from the web api.
type SlackResponse struct {
	Ok               bool                  `json:"ok"`
	Error            string                `json:"error"`
	Warning          string                `json:"warning"`
	Errors           []SlackResponseErrors `json:"errors,omitempty"`
	ResponseMetadata ResponseMetadata      `json:"response_metadata"`
	Needed           string                `json:"needed,omitempty"`
	Provided         string                `json:"provided,omitempty"`
	ErrorMessages    []string              `json:"error_messages,omitempty"`
}

// Warn returns warning information from the API response, or nil if there
// are no warnings.
func (t SlackResponse) Warn() *Warning {
	if t.Warning == "" && len(t.ResponseMetadata.Warnings) == 0 {
		return nil
	}
	return &Warning{
		Codes:    strings.Split(t.Warning, ","),
		Warnings: t.ResponseMetadata.Warnings,
	}
}

// warner is satisfied by any response type that can report warnings.
type warner interface {
	Warn() *Warning
}

// Warning provides warning information from the web API.
// https://docs.slack.dev/apis/web-api/#responses
type Warning struct {
	Codes    []string
	Warnings []string
}

// httpHeaderSetter is satisfied by response types that can store HTTP
// response headers. The response parser checks for this interface and
// injects headers before JSON decoding.
type httpHeaderSetter interface {
	setHTTPResponseHeaders(http.Header)
}

// responseHeaders is a mix-in for internal response types that need to
// capture HTTP response headers. Embedded in types like authTestResponseFull
// so the parser can store headers that are then propagated to the public
// response type (e.g. AuthTestResponse.Header).
type responseHeaders struct {
	header http.Header
}

func (r *responseHeaders) setHTTPResponseHeaders(h http.Header) { r.header = h }

// KickUserFromConversationSlackResponse is a variant of SlackResponse that can handle the case where
// "errors" can be either an empty object {} or an array of errors.
// This addresses issue #1446 where conversations.kick endpoint returns {"ok":true,"errors":{}}
type KickUserFromConversationSlackResponse struct {
	Ok               bool                  `json:"ok"`
	Error            string                `json:"error"`
	Warning          string                `json:"warning"`
	Errors           []SlackResponseErrors `json:"-"`
	ResponseMetadata ResponseMetadata      `json:"response_metadata"`
	Needed           string                `json:"needed,omitempty"`
	Provided         string                `json:"provided,omitempty"`
	ErrorMessages    []string              `json:"error_messages,omitempty"`
}

// UnmarshalJSON implements custom unmarshaling for KickUserFromConversationSlackResponse to handle
// the case where "errors" can be either an empty object {} or an array of errors
func (s *KickUserFromConversationSlackResponse) UnmarshalJSON(data []byte) error {
	// First, unmarshal everything except errors
	type Alias KickUserFromConversationSlackResponse
	aux := &struct {
		*Alias
		ErrorsRaw json.RawMessage `json:"errors,omitempty"`
	}{
		Alias: (*Alias)(s),
	}

	if err := json.Unmarshal(data, aux); err != nil {
		return err
	}

	// Handle the errors field
	if len(aux.ErrorsRaw) > 0 {
		// Check if it's an empty object by looking for just "{}"
		trimmed := bytes.TrimSpace(aux.ErrorsRaw)
		if bytes.Equal(trimmed, []byte("{}")) {
			// Empty object, leave errors as nil/empty slice
			s.Errors = nil
		} else {
			// Try to unmarshal as array of errors
			var errors []SlackResponseErrors
			if err := json.Unmarshal(aux.ErrorsRaw, &errors); err != nil {
				return err
			}
			s.Errors = errors
		}
	}

	return nil
}

// Warn returns warning information from the API response, or nil if there
// are no warnings.
func (s KickUserFromConversationSlackResponse) Warn() *Warning {
	return SlackResponse(s).Warn()
}

// Err returns any API error present in the response.
func (s KickUserFromConversationSlackResponse) Err() error {
	return SlackResponse(s).Err()
}

func (t SlackResponse) Err() error {
	if t.Ok {
		return nil
	}

	// handle pure text based responses like chat.post
	// which while they have a slack response in their data structure
	// it doesn't actually get set during parsing.
	if strings.TrimSpace(t.Error) == "" {
		return nil
	}

	return SlackErrorResponse{Err: t.Error, Errors: t.Errors, ResponseMetadata: t.ResponseMetadata, Needed: t.Needed, Provided: t.Provided, ErrorMessages: t.ErrorMessages}
}

// SlackErrorResponse brings along the metadata of errors returned by the Slack API.
type SlackErrorResponse struct {
	Err              string
	Errors           []SlackResponseErrors
	ResponseMetadata ResponseMetadata
	// Needed and Provided contain Slack's scope diagnostics, when supplied.
	// Values are preserved verbatim without interpreting separators.
	Needed   string
	Provided string
	// ErrorMessages contains Slack's top-level error_messages details, when
	// supplied. Slack doesn't document the key; it returns it for errors such
	// as parameter_validation_failed.
	ErrorMessages []string
}

func (r SlackErrorResponse) Error() string { return r.Err }

// RateLimitedError represents the rate limit response from slack
type RateLimitedError struct {
	RetryAfter time.Duration
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("slack rate limit exceeded, retry after %s", e.RetryAfter)
}

func (e *RateLimitedError) Retryable() bool {
	return true
}

func fileUploadReq(ctx context.Context, path string, r io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, path, r)
	if err != nil {
		return nil, err
	}

	return req, nil
}

// slackDomains are the domains whose hosts serve the Slack files that need the token.
var slackDomains = []string{"slack.com", "slack-gov.com"}

// ensureURLMayReceiveToken returns an error unless rawURL is an https Slack URL or an
// API endpoint URL. GetFile and UploadToURL attach the token to a URL the caller passes
// in, and the url_private of a remote file is whatever external_url its creator chose.
func ensureURLMayReceiveToken(apiEndpoint, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	api, err := url.Parse(apiEndpoint)
	if err != nil {
		return err
	}
	if isHTTPSSlackURL(u) || isAPIEndpointURL(api, u) {
		return nil
	}
	return fmt.Errorf("refusing to send the token to %q: not an https Slack URL or the API URL", rawURL)
}

// isHTTPSSlackURL reports whether u is an https URL on a host in slackDomains or one of
// their subdomains.
func isHTTPSSlackURL(u *url.URL) bool {
	if u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return slices.ContainsFunc(slackDomains, func(domain string) bool {
		return host == domain || strings.HasSuffix(host, "."+domain)
	})
}

// isAPIEndpointURL reports whether u has the scheme and host of the API endpoint set
// with OptionAPIURL. Every API call already sends the token there.
func isAPIEndpointURL(api, u *url.URL) bool {
	return api.Host != "" && u.Scheme == api.Scheme && strings.EqualFold(u.Host, api.Host)
}

func downloadFile(ctx context.Context, client httpClient, token, apiEndpoint, downloadURL string, writer io.Writer, d Debug) error {
	if downloadURL == "" {
		return fmt.Errorf("received empty download URL")
	}
	if err := ensureURLMayReceiveToken(apiEndpoint, downloadURL); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}

	var bearer = "Bearer " + token
	req.Header.Add("Authorization", bearer)

	resp, err := client.Do(req)
	if err != nil {
		return err
	}

	defer resp.Body.Close()

	err = checkStatusCode(resp, d)
	if err != nil {
		return err
	}

	// Without access to the file, files.slack.com redirects to the workspace sign-in
	// page with redir set to the file path, and the client follows it to an HTML
	// page. Report that instead of writing the page as the file. A file the token
	// can read, HTML or not, is served without a redirect.
	if final := resp.Request; final != nil {
		if redir := final.URL.Query().Get("redir"); redir != "" && redir == req.URL.Path {
			return fmt.Errorf("file download was redirected to the sign-in page at %s: the token cannot read this file", final.URL.Host)
		}
	}

	_, err = io.Copy(writer, resp.Body)

	return err
}

func formReq(ctx context.Context, endpoint string, values url.Values) (req *http.Request, err error) {
	if req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(values.Encode())); err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

func jsonReq(ctx context.Context, endpoint string, body any) (req *http.Request, err error) {
	buffer := bytes.NewBuffer([]byte{})
	if err = json.NewEncoder(buffer).Encode(body); err != nil {
		return nil, err
	}

	if req, err = http.NewRequestWithContext(ctx, http.MethodPost, endpoint, buffer); err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	return req, nil
}

func postLocalWithMultipartResponse(ctx context.Context, client httpClient, method, fpath, fieldname, token string, values url.Values, intf any, d Debug) (http.Header, error) {
	fullpath, err := filepath.Abs(fpath)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(fullpath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return postWithMultipartResponse(ctx, client, method, filepath.Base(fpath), fieldname, token, values, file, intf, d)
}

// net/http compares request body errors. A pointer is comparable even when
// the reader's error isn't, and lets us recover that error from client.Do.
type multipartWriteError struct{ err error }

func (e *multipartWriteError) Error() string { return "writing multipart body: " + e.err.Error() }
func (e *multipartWriteError) Unwrap() error { return e.err }

// multipartSourceError returns the reader's error, and true, if it is the only
// cause of err.
func multipartSourceError(err error) (error, bool) {
	for cause := err; cause != nil; {
		//nolint:errorlint // errors.As would also match a reader error joined with a transport failure.
		switch e := cause.(type) {
		case *multipartWriteError:
			return e.err, true
		case interface{ Unwrap() []error }:
			causes := e.Unwrap()
			if len(causes) != 1 {
				return nil, false
			}
			cause = causes[0]
		default:
			cause = errors.Unwrap(cause)
		}
	}
	return nil, false
}

// IncompleteUploadError reports that Slack accepted a Web API call before
// receiving the whole file sent with it. The call may have taken effect, so
// check for its result before retrying.
type IncompleteUploadError struct {
	// Err is the reason the upload is incomplete.
	Err error
}

func (e *IncompleteUploadError) Error() string {
	const msg = "slack accepted the request before the upload completed"
	if e.Err == nil {
		return msg
	}
	return msg + ": " + e.Err.Error()
}

func (e *IncompleteUploadError) Unwrap() error { return e.Err }

var errUploadStopped = errors.New("upload response arrived before the file was fully read")

// An independent reader error can wrap an interruption from an older upload.
func isUploadStop(err error) bool {
	return err == errUploadStopped //nolint:errorlint // Only the direct sentinel identifies this interruption.
}

// multipartUpload is the request body for a file streamed as multipart data.
type multipartUpload struct {
	*io.PipeReader
	writer *io.PipeWriter

	// A response can arrive while the source is still blocked in Read.
	// Report the copy separately so stop only waits for writes it can unblock.
	copied   chan struct{}
	finished chan struct{}
	err      error // set before finished is closed

	sourceErr atomic.Pointer[multipartWriteError]
	closed    chan struct{}
	closeOnce sync.Once

	headers, progress chan struct{}
	traceMu           sync.Mutex
	pending           chan struct{}
	writeStarted      chan struct{}
	writeErr          error
}

func startMultipartUpload(values url.Values, fieldname, name string, r io.Reader) (upload *multipartUpload, contentType string) {
	pipeReader, pipeWriter := io.Pipe()
	upload = &multipartUpload{
		PipeReader:   pipeReader,
		writer:       pipeWriter,
		copied:       make(chan struct{}),
		finished:     make(chan struct{}),
		closed:       make(chan struct{}),
		headers:      make(chan struct{}),
		progress:     make(chan struct{}, 1),
		writeStarted: make(chan struct{}, 1),
	}
	wr := multipart.NewWriter(pipeWriter)
	go func() {
		err := writeMultipartFile(wr, values, fieldname, name, multipartSource{upload, r})
		close(upload.copied)
		if err == nil {
			err = wr.Close()
		}
		// Pipe writes fail only when the transport or the caller stops
		// the upload. A source can independently return io.ErrClosedPipe.
		if source := upload.sourceErr.Load(); source != nil {
			upload.err = source.err
			err = source
		} else if err != nil {
			upload.err = errUploadStopped
			err = errUploadStopped
		}
		_ = pipeWriter.CloseWithError(err)
		close(upload.finished)
	}()
	return upload, wr.FormDataContentType()
}

type multipartSource struct {
	upload *multipartUpload
	reader io.Reader
}

func (s multipartSource) Read(p []byte) (int, error) {
	select {
	case <-s.upload.closed:
		return 0, errUploadStopped
	default:
	}
	n, err := s.reader.Read(p)
	if err != nil && err != io.EOF {
		// Read can return bytes and an error together. If the transport
		// stops midway through those bytes, io.Copy reports only the write error.
		s.upload.sourceErr.Store(&multipartWriteError{err})
	}
	return n, err
}

// Closing the request body can leave the file reader blocked indefinitely.
func (u *multipartUpload) Close() error {
	err := u.PipeReader.Close()
	u.closeOnce.Do(func() { close(u.closed) })
	return err
}

// stop ends the upload and returns nil if the final boundary was already read.
// It never waits for the source reader.
func (u *multipartUpload) stop() error {
	_ = u.writer.CloseWithError(errUploadStopped)
	u.closeOnce.Do(func() { close(u.closed) })
	return u.result()
}

// Called only after the writer finished or one end of the pipe closed.
func (u *multipartUpload) result() error {
	if e := u.sourceErr.Load(); e != nil {
		return e.err
	}
	select {
	case <-u.copied:
		<-u.finished
		return u.err
	default:
		return errUploadStopped
	}
}

// Read returns io.EOF only after the final boundary. The transport must abort a
// stopped upload, or the server would see a truncated file as a finished request.
func (u *multipartUpload) Read(p []byte) (int, error) {
	n, err := u.PipeReader.Read(p)
	if n > 0 {
		select {
		case u.progress <- struct{}{}:
		default:
		}
	}
	if errors.Is(err, errUploadStopped) && u.stop() == nil {
		// stop ran after the boundary was read but before the writer closed.
		err = io.EOF
	}
	return n, err
}

// uploadResponseGrace bounds the wait for an upload acknowledgement or
// diagnostics after an interrupted request.
const uploadResponseGrace = 5 * time.Second

var errUploadResponseTimeout = fmt.Errorf("waiting for upload response: %w", context.DeadlineExceeded)

// Before the response starts, only a finished or abandoned upload starts
// the clock. After early headers, allow any upload duration while the
// transport keeps consuming bytes.
func (u *multipartUpload) limitResponse(ctx context.Context, cancel context.CancelCauseFunc, webAPI bool) {
	select {
	case <-ctx.Done():
		_ = u.stop()
		return
	case <-u.finished:
	case <-u.closed:
	case <-u.headers:
		timer := time.NewTimer(uploadResponseGrace)
		defer timer.Stop()
	active:
		for {
			select {
			case <-ctx.Done():
				return
			case <-u.finished:
				break active
			case <-u.closed:
				break active
			case <-u.progress:
				timer.Reset(uploadResponseGrace)
			case <-timer.C:
				cancel(errUploadResponseTimeout)
				return
			}
		}
	}
	// A successful Web API call still uses the caller's normal response
	// deadline. Bound the wait for diagnostics after an interrupted request.
	if webAPI && u.result() == nil {
		// A buffering client may start the traced write after reading
		// the entire request body.
		for {
			select {
			case <-ctx.Done():
				return
			case <-u.writeStarted:
			}
			err := u.waitForWrite(ctx)
			if errors.Is(err, errUploadResponseTimeout) {
				cancel(errUploadResponseTimeout)
				return
			}
			if err != nil {
				break
			}
		}
	}
	select {
	case <-ctx.Done():
	case <-time.After(uploadResponseGrace):
		cancel(errUploadResponseTimeout)
	}
}

// HTTP/2 can read the entire boundary before it has window credit to send it.
// Only wait for a write callback from transports that traced the headers.
func (u *multipartUpload) trace() *httptrace.ClientTrace {
	// Middleware can reuse the context for other requests, including
	// after buffering the file. The callbacks have no request ID. Wait for
	// overlapping writes and retain any failure since the file was copied.
	var active int
	return &httptrace.ClientTrace{
		WroteHeaders: func() {
			u.traceMu.Lock()
			defer u.traceMu.Unlock()
			if u.writeErr != nil {
				return
			}
			if active == 0 {
				u.pending = make(chan struct{})
				select {
				case u.writeStarted <- struct{}{}:
				default:
				}
			}
			active++
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			u.traceMu.Lock()
			defer u.traceMu.Unlock()
			if active == 0 || u.writeErr != nil {
				return
			}
			select {
			case <-u.copied:
				u.writeErr = info.Err
			default:
			}
			active--
			if active == 0 || u.writeErr != nil {
				close(u.pending)
				u.pending = nil
			}
		},
	}
}

func (u *multipartUpload) writeState() (<-chan struct{}, error) {
	u.traceMu.Lock()
	defer u.traceMu.Unlock()
	return u.pending, u.writeErr
}

func (u *multipartUpload) waitForWrite(ctx context.Context) error {
	pending, err := u.writeState()
	if pending == nil || err != nil {
		return err
	}
	select {
	case <-pending:
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(uploadResponseGrace):
		return errUploadResponseTimeout
	}
	_, err = u.writeState()
	return err
}

// A client may observe the reader failure and report a different failure.
// Keep the original error unchanged if it already includes the reader error.
func (u *multipartUpload) withReaderError(err error) error {
	_ = u.stop()
	source := u.sourceErr.Load()
	if source == nil || errors.Is(err, source) || errors.Is(err, source.err) {
		return err
	}
	return errors.Join(err, source.err)
}

// A RoundTripper can omit Response.Request. In that case the deadline
// http.Client installs on its private request copy isn't available to us.
func uploadClientTimeout(client httpClient) time.Duration {
	switch c := client.(type) {
	case *http.Client:
		return c.Timeout
	case *retryClient:
		return uploadClientTimeout(c.client)
	}
	return 0
}

func postWithMultipartResponse(ctx context.Context, client httpClient, path, name, fieldname, token string, values url.Values, r io.Reader, intf any, d Debug) (http.Header, error) {
	upload, contentType := startMultipartUpload(values, fieldname, name, r)
	// Unblock multipart writes if the request returns before consuming the body.
	defer func() { _ = upload.stop() }()

	req, err := fileUploadReq(ctx, path, upload)
	if err != nil {
		return nil, err
	}
	if timeout := uploadClientTimeout(client); timeout > 0 {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, timeout)
		defer stop()
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req = req.WithContext(httptrace.WithClientTrace(ctx, upload.trace()))
	req.Header.Add("Content-Type", contentType)
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	go upload.limitResponse(ctx, cancel, intf != nil)
	resp, err := client.Do(req)
	if err != nil {
		if readErr, ok := multipartSourceError(err); ok {
			err = readErr
		} else {
			err = upload.withReaderError(err)
		}
		return nil, uploadContextError(ctx, err)
	}

	// A custom client may install a shorter deadline on its own request.
	// Keep the caller's cancellation cause when the deadlines match.
	if resp.Request != nil {
		caller, hasCaller := ctx.Deadline()
		if deadline, ok := resp.Request.Context().Deadline(); ok && (!hasCaller || deadline.Before(caller)) {
			var stop context.CancelFunc
			ctx, stop = context.WithDeadline(ctx, deadline)
			defer stop()
		}
	}

	close(upload.headers)
	return resp.Header, upload.response(ctx, resp, intf, d)
}

func uploadContextError(ctx context.Context, err error) error {
	cause := context.Cause(ctx)
	if cause == nil || errors.Is(err, cause) {
		return err
	}
	if err == nil {
		return cause
	}
	return errors.Join(err, cause)
}

type multipartReply struct {
	data           json.RawMessage
	err, uploadErr error
}

// Read and close on the same goroutine. Either can outlive cancellation, so
// decode into dst and run caller callbacks only on the calling goroutine.
func (u *multipartUpload) response(ctx context.Context, resp *http.Response, dst any, d Debug) error {
	status := checkStatusCode(resp, discard{})
	_, logStatus := errors.AsType[StatusCodeError](status)
	debug := logStatus && d.Debug()
	body := resp.Body
	result := make(chan multipartReply, 1)
	closed := make(chan struct{})
	go func() {
		var reply multipartReply
		if status != nil {
			if debug {
				reply.data, reply.err = io.ReadAll(body)
			}
			reply.uploadErr = u.stop()
		} else {
			reply = u.readResponse(ctx, body, dst != nil, resp.ProtoMajor)
		}
		// A deadline during Close must not hide a prior read error.
		result <- reply
		_ = body.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-ctx.Done():
	}
	var reply multipartReply
	select {
	case reply = <-result:
	default:
		reply.uploadErr = u.finish(ctx)
	}
	if status != nil {
		if debug && reply.err == nil && ctx.Err() == nil {
			logged := *resp
			logged.Body = io.NopCloser(bytes.NewReader(reply.data))
			_ = logResponse(&logged, d)
		}
		return uploadContextError(ctx, u.withReaderError(status))
	}
	if reply.err == nil && ctx.Err() == nil && dst != nil {
		reply.err = json.Unmarshal(reply.data, dst)
	}
	return uploadContextError(ctx, reply.errFor(dst))
}

// Closing the response can abort a pending request write.
func (u *multipartUpload) finish(ctx context.Context) error {
	if err := u.stop(); err != nil {
		return err
	}
	return u.waitForWrite(ctx)
}

func (u *multipartUpload) readResponse(ctx context.Context, body io.Reader, webAPI bool, proto int) (reply multipartReply) {
	switch {
	case ctx.Err() != nil:
		reply.err = context.Cause(ctx)
	case !webAPI:
		_, reply.err = io.Copy(io.Discard, body)
	default:
		input := &multipartResponseReader{Reader: body}
		dec := json.NewDecoder(input)
		reply.err = dec.Decode(&reply.data)
		pending, _ := u.writeState()
		reply.uploadErr = u.finish(ctx)
		if reply.err == nil && reply.uploadErr != nil {
			// A rejection is already actionable. Only a claim of success
			// needs the whole response before we return a partial result.
			var confirmation struct {
				OK bool `json:"ok"`
			}
			if json.Unmarshal(reply.data, &confirmation) == nil && confirmation.OK {
				aborted := pending != nil && input.err == nil && isUploadStop(reply.uploadErr)
				reply.err = checkMultipartResponseEnd(dec, proto, aborted)
			}
		}
		return reply
	}
	reply.uploadErr = u.finish(ctx)
	return reply
}

func (reply multipartReply) errFor(dst any) error {
	if reply.uploadErr == nil {
		return reply.err
	}
	if reply.err != nil {
		if _, ok := multipartSourceError(reply.err); ok || errors.Is(reply.uploadErr, reply.err) {
			// The transport reported the source failure again through the response.
			return reply.uploadErr
		}
		return errors.Join(reply.uploadErr, reply.err)
	}
	if response, ok := dst.(interface{ uploadError(error) error }); ok {
		return response.uploadError(reply.uploadErr)
	}
	return reply.uploadErr
}

// The JSON decoder can consume a complete value without reporting an error
// returned alongside its last bytes.
type multipartResponseReader struct {
	io.Reader
	err error
}

func (r *multipartResponseReader) Read(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	n, err := r.Reader.Read(p)
	r.err = err
	return n, err
}

func checkMultipartResponseEnd(dec *json.Decoder, proto int, aborted bool) error {
	_, err := dec.Token()
	if err == nil {
		return errors.New("multiple JSON values in upload response")
	}
	if err == io.EOF {
		return nil
	}
	// Aborting the pending request closes the HTTP/1 connection or
	// propagates our pipe error to the HTTP/2 response stream.
	if aborted && (errors.Is(err, errUploadStopped) || (proto == 1 && errors.Is(err, net.ErrClosed))) {
		return nil
	}
	return err
}

func (s SlackResponse) uploadError(uploadErr error) error {
	if s.Ok {
		return &IncompleteUploadError{Err: uploadErr}
	}
	if apiErr := s.Err(); apiErr != nil {
		// A rejection can itself stop the upload. Keep independent file errors.
		if isUploadStop(uploadErr) {
			return apiErr
		}
		return errors.Join(uploadErr, apiErr)
	}
	return uploadErr
}

func writeMultipartFile(w *multipart.Writer, values url.Values, fieldname, name string, r io.Reader) error {
	if err := createFormFields(w, values); err != nil {
		return err
	}
	part, err := w.CreateFormFile(fieldname, name)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, r)
	return err
}

func createFormFields(mw *multipart.Writer, values url.Values) error {
	for key, value := range values {
		writer, err := mw.CreateFormField(key)
		if err != nil {
			return err
		}
		_, err = writer.Write([]byte(value[0]))
		if err != nil {
			return err
		}
	}
	return nil
}

func doPost(client httpClient, req *http.Request, parser responseParser, d Debug) (http.Header, error) {
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if err = checkStatusCode(resp, d); err != nil {
		return resp.Header, err
	}

	return resp.Header, parser(resp)
}

// post JSON.
func postJSON(ctx context.Context, client httpClient, endpoint, token string, jsonBody []byte, intf any, d Debug) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(jsonBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	// allow retry client to re-send the request body on 429/5xx.
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(jsonBody)), nil
	}
	return doPost(client, req, newJSONParser(intf), d)
}

// post a url encoded form.
func postForm(ctx context.Context, client httpClient, endpoint string, values url.Values, intf any, d Debug) (http.Header, error) {
	body := values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	// allow retry client to re-send the request body on 429/5xx.
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(body)), nil
	}
	return doPost(client, req, newJSONParser(intf), d)
}

func getResource(ctx context.Context, client httpClient, endpoint, token string, values url.Values, intf any, d Debug) (http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))

	req.URL.RawQuery = values.Encode()

	return doPost(client, req, newJSONParser(intf), d)
}

func parseAdminResponse(ctx context.Context, client httpClient, method string, teamName string, values url.Values, intf any, d Debug) error {
	endpoint := fmt.Sprintf(WEBAPIURLFormat, teamName, method, time.Now().Unix())
	_, err := postForm(ctx, client, endpoint, values, intf, d)
	return err
}

func logResponse(resp *http.Response, d Debug) error {
	if d.Debug() {
		text, err := httputil.DumpResponse(resp, true)
		if err != nil {
			return err
		}
		d.Debugln(string(text))
	}

	return nil
}

func okJSONHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(SlackResponse{
		Ok: true,
	})
	_, _ = rw.Write(response)
}

func checkStatusCode(resp *http.Response, d Debug) error {
	if resp.StatusCode == http.StatusTooManyRequests && resp.Header.Get("Retry-After") != "" {
		retry, err := strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64)
		if err != nil {
			return err
		}
		return &RateLimitedError{time.Duration(retry) * time.Second}
	}

	// Slack seems to send an HTML body along with 5xx error codes. Don't parse it.
	if resp.StatusCode != http.StatusOK {
		_ = logResponse(resp, d)
		return StatusCodeError{Code: resp.StatusCode, Status: resp.Status}
	}

	return nil
}

type responseParser func(*http.Response) error

func newJSONParser(dst any) responseParser {
	return func(resp *http.Response) error {
		if dst == nil {
			return nil
		}
		if hs, ok := dst.(httpHeaderSetter); ok {
			hs.setHTTPResponseHeaders(resp.Header.Clone())
		}
		return json.NewDecoder(resp.Body).Decode(dst)
	}
}

func newTextParser(dst any) responseParser {
	return func(resp *http.Response) error {
		if dst == nil {
			return nil
		}

		b, err := io.ReadAll(resp.Body)
		if err != nil {
			return err
		}

		if !bytes.Equal(b, []byte("ok")) {
			return errors.New(string(b))
		}

		return nil
	}
}

func newContentTypeParser(dst any) responseParser {
	return func(req *http.Response) (err error) {
		var (
			ctype string
		)

		if ctype, _, err = mime.ParseMediaType(req.Header.Get("Content-Type")); err != nil {
			return err
		}

		switch ctype {
		case "application/json":
			return newJSONParser(dst)(req)
		default:
			// newTextParser doesn't use dst, so capture headers here.
			if hs, ok := dst.(httpHeaderSetter); ok {
				hs.setHTTPResponseHeaders(req.Header.Clone())
			}
			return newTextParser(dst)(req)
		}
	}
}
