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
	return "slack accepted the request before the upload completed: " + e.Err.Error()
}

func (e *IncompleteUploadError) Unwrap() error { return e.Err }

var errUploadStopped = errors.New("upload response arrived before the file was fully read")

// Writes to the pipe fail only when the upload is stopped or the transport closes
// the request body. Report both as errUploadStopped, and leave errors from the
// source reader as they are.
type multipartPipeWriter struct{ *io.PipeWriter }

func (w multipartPipeWriter) Write(p []byte) (int, error) {
	n, err := w.PipeWriter.Write(p)
	if err != nil {
		err = errUploadStopped
	}
	return n, err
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

	closed    chan struct{}
	closeOnce sync.Once
	traced    atomic.Bool
	written   chan error
}

func startMultipartUpload(values url.Values, fieldname, name string, r io.Reader) (upload *multipartUpload, contentType string) {
	pipeReader, pipeWriter := io.Pipe()
	upload = &multipartUpload{
		PipeReader: pipeReader,
		writer:     pipeWriter,
		copied:     make(chan struct{}),
		finished:   make(chan struct{}),
		closed:     make(chan struct{}),
		written:    make(chan error, 1),
	}
	wr := multipart.NewWriter(multipartPipeWriter{pipeWriter})
	go func() {
		err := writeMultipartFile(wr, values, fieldname, name, r)
		close(upload.copied)
		if err == nil {
			err = wr.Close()
		}
		upload.err = err
		close(upload.finished)
		if err != nil {
			err = &multipartWriteError{err}
		}
		_ = pipeWriter.CloseWithError(err)
	}()
	return upload, wr.FormDataContentType()
}

// Closing the request body can leave the file reader blocked indefinitely.
func (u *multipartUpload) Close() error {
	u.closeOnce.Do(func() { close(u.closed) })
	return u.PipeReader.Close()
}

// stop ends the upload and returns nil if the final boundary was already read.
// It never waits for the source reader.
func (u *multipartUpload) stop() error {
	_ = u.writer.CloseWithError(errUploadStopped)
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
	if errors.Is(err, errUploadStopped) && u.stop() == nil {
		// stop ran after the boundary was read but before the writer closed.
		err = io.EOF
	}
	return n, err
}

// uploadResponseGrace is how long to wait for an unused response to end once the
// transport has read the whole upload.
const uploadResponseGrace = 5 * time.Second

var errUploadResponseTimeout = fmt.Errorf("waiting for upload response: %w", context.DeadlineExceeded)

// Start the grace period even if Do is still waiting for response headers.
func (u *multipartUpload) limitResponse(ctx context.Context, cancel context.CancelCauseFunc) {
	select {
	case <-ctx.Done():
		return
	case <-u.finished:
	case <-u.closed:
	}
	timer := time.NewTimer(uploadResponseGrace)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
		cancel(errUploadResponseTimeout)
	}
}

// HTTP/2 can read the entire boundary before it has window credit to send it.
// Only wait for a write callback from transports that traced the headers.
func (u *multipartUpload) trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		WroteHeaders: func() { u.traced.Store(true) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if u.traced.Load() {
				select {
				case u.written <- info.Err:
				default:
				}
			}
		},
	}
}

func (u *multipartUpload) waitForWrite(ctx context.Context) error {
	if !u.traced.Load() {
		return nil
	}
	select {
	case err := <-u.written:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(uploadResponseGrace):
		return errUploadResponseTimeout
	}
}

func drainUploadResponse(ctx context.Context, body io.ReadCloser) error {
	drained := make(chan error, 1)
	go func() {
		_, err := io.Copy(io.Discard, body)
		drained <- err
		// Closing can abort a pending request write. The caller cancels ctx
		// on return. Keep Close here so it never races a custom body's Read.
		<-ctx.Done()
		_ = body.Close()
	}()
	select {
	case err := <-drained:
		return err
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func postWithMultipartResponse(ctx context.Context, client httpClient, path, name, fieldname, token string, values url.Values, r io.Reader, intf any, d Debug) (http.Header, error) {
	upload, contentType := startMultipartUpload(values, fieldname, name, r)
	// Unblock multipart writes if the request returns before consuming the body.
	defer func() { _ = upload.stop() }()

	req, err := fileUploadReq(ctx, path, upload)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	req = req.WithContext(httptrace.WithClientTrace(ctx, upload.trace()))
	req.Header.Add("Content-Type", contentType)
	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", token))
	if intf == nil {
		go upload.limitResponse(ctx, cancel)
	}
	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(context.Cause(ctx), errUploadResponseTimeout) {
			return nil, errUploadResponseTimeout
		}
		if readErr, ok := multipartSourceError(err); ok {
			return nil, readErr
		}
		return nil, err
	}
	if err := checkStatusCode(resp, d); err != nil {
		_ = upload.stop()
		_ = resp.Body.Close()
		return resp.Header, err
	}

	// Client.Timeout can shorten the deadline. Duplicating the caller's timer
	// could replace a custom cancellation cause with context.DeadlineExceeded.
	if resp.Request != nil {
		caller, hasCaller := ctx.Deadline()
		if deadline, ok := resp.Request.Context().Deadline(); ok && (!hasCaller || deadline.Before(caller)) {
			var stop context.CancelFunc
			ctx, stop = context.WithDeadline(ctx, deadline)
			defer stop()
		}
	}

	// Keep uploading while reading the response. The server may send its headers
	// early, then read the rest of the request before sending the response body.
	var parseErr error
	if intf == nil {
		parseErr = drainUploadResponse(ctx, resp.Body)
	} else {
		defer resp.Body.Close()
		parseErr = newJSONParser(intf)(resp)
	}
	uploadErr := upload.stop()

	if uploadErr == nil && parseErr == nil {
		uploadErr = upload.waitForWrite(ctx)
	}
	if uploadErr == nil {
		return resp.Header, parseErr
	}
	if parseErr != nil {
		if _, ok := multipartSourceError(parseErr); ok {
			// The transport reported uploadErr again through the response body.
			return resp.Header, uploadErr
		}
		return resp.Header, errors.Join(uploadErr, parseErr)
	}
	if response, ok := intf.(interface{ uploadError(error) error }); ok {
		return resp.Header, response.uploadError(uploadErr)
	}
	return resp.Header, uploadErr
}

func (s SlackResponse) uploadError(uploadErr error) error {
	if s.Ok {
		return &IncompleteUploadError{Err: uploadErr}
	}
	if apiErr := s.Err(); apiErr != nil {
		// A rejection can itself stop the upload. Let the caller report
		// that rejection alone, but keep independent file errors.
		if errors.Is(uploadErr, errUploadStopped) {
			return nil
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
