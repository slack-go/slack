package slack

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetUserProfileDeliversWarnings(t *testing.T) {
	var warnings int
	api := New("test-token",
		OptionHTTPClient(httpClientFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(strings.NewReader(`{"ok":true,"warning":"test_warning","profile":{"real_name":"Ada"}}`)),
			}, nil
		})),
		OptionOnWarning(func(path string, request any, warning *Warning) {
			warnings++
			assert.Equal(t, "users.profile.get", path)
		}),
	)
	profile, err := api.GetUserProfile(&GetUserProfileParameters{UserID: "U1"})
	require.NoError(t, err)
	require.Equal(t, "Ada", profile.RealName)
	require.Equal(t, 1, warnings)
}

func getTestUserProfileCustomField() UserProfileCustomField {
	return UserProfileCustomField{
		Value: "test value",
		Alt:   "",
		Label: "",
	}
}

func getTestUserProfileCustomFields() UserProfileCustomFields {
	return UserProfileCustomFields{
		fields: map[string]UserProfileCustomField{
			"Xxxxxx": getTestUserProfileCustomField(),
		}}
}

func getTestUserProfileStatusEmojiDisplayInfo() []UserProfileStatusEmojiDisplayInfo {
	return []UserProfileStatusEmojiDisplayInfo{{
		EmojiName:  "construction",
		Unicode:    "1f6a7",
		DisplayURL: "https://a.slack-edge.com/production-standard-emoji-assets/14.0/apple-large/1f6a7.png",
	}}
}

func getTestUserProfile() UserProfile {
	return UserProfile{
		StatusText:             "testStatus",
		StatusEmoji:            ":construction:",
		StatusEmojiDisplayInfo: getTestUserProfileStatusEmojiDisplayInfo(),
		RealName:               "Test Real Name",
		RealNameNormalized:     "Test Real Name Normalized",
		DisplayName:            "Test Display Name",
		DisplayNameNormalized:  "Test Display Name Normalized",
		Email:                  "test@test.com",
		Image24:                "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_24.jpg",
		Image32:                "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_32.jpg",
		Image48:                "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_48.jpg",
		Image72:                "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_72.jpg",
		Image192:               "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_192.jpg",
		Image512:               "https://s3-us-west-2.amazonaws.com/slack-files2/avatars/2016-10-18/92962080834_ef14c1469fc0741caea1_512.jpg",
		Fields:                 getTestUserProfileCustomFields(),
	}
}

func getTestUserWithId(id string) User {
	return User{
		ID:                id,
		Name:              "Test User",
		Deleted:           false,
		Color:             "9f69e7",
		RealName:          "testuser",
		TZ:                "America/Los_Angeles",
		TZLabel:           "Pacific Daylight Time",
		TZOffset:          -25200,
		Profile:           getTestUserProfile(),
		IsBot:             false,
		IsAdmin:           false,
		IsOwner:           false,
		IsPrimaryOwner:    false,
		IsRestricted:      false,
		IsUltraRestricted: false,
		Updated:           1555425715,
		Has2FA:            new(false),
	}
}

func getTestUser() User {
	return getTestUserWithId("UXXXXXXXX")
}

func getTestUsers() []User {
	return []User{
		getTestUserWithId("UYYYYYYYY"),
		getTestUserWithId("UZZZZZZZZ"),
	}
}

func getUserIdentity(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response := []byte(`{
  "ok": true,
  "user": {
	"id": "UXXXXXXXX",
	"name": "Test User",
	"email": "test@test.com",
	"image_24": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_24.jpg",
	"image_32": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_32.jpg",
	"image_48": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_48.jpg",
	"image_72": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_72.jpg",
	"image_192": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_192.jpg",
	"image_512": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_512.jpg"
  },
  "team": {
	"id": "TXXXXXXXX",
	"name": "team-name",
	"domain": "team-domain",
	"image_34": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_34.jpg",
	"image_44": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_44.jpg",
	"image_68": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_68.jpg",
	"image_88": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_88.jpg",
	"image_102": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_102.jpg",
	"image_132": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_132.jpg",
	"image_230": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_230.jpg",
	"image_original": "https:\/\/s3-us-west-2.amazonaws.com\/slack-files2\/avatars\/2016-10-18\/92962080834_ef14c1469fc0741caea1_original.jpg"
  }
}`)
	rw.Write(response)
}

func getUserInfo(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		Ok   bool `json:"ok"`
		User User `json:"user"`
	}{
		Ok:   true,
		User: getTestUser(),
	})
	rw.Write(response)
}

func getUsersInfo(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		Ok    bool   `json:"ok"`
		Users []User `json:"users"`
	}{
		Ok:    true,
		Users: getTestUsers(),
	})
	rw.Write(response)
}

func getUserByEmail(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		Ok   bool `json:"ok"`
		User User `json:"user"`
	}{
		Ok:   true,
		User: getTestUser(),
	})
	rw.Write(response)
}

func httpTestErrReply(w http.ResponseWriter, clientErr bool, msg string) {
	if clientErr {
		w.WriteHeader(http.StatusBadRequest)
	} else {
		w.WriteHeader(http.StatusInternalServerError)
	}

	w.Header().Set("Content-Type", "application/json")

	body, _ := json.Marshal(&SlackResponse{
		Ok: false, Error: msg,
	})

	w.Write(body)
}

func newProfileHandler(up *UserProfile) (setter func(http.ResponseWriter, *http.Request)) {
	return func(w http.ResponseWriter, r *http.Request) {
		if up == nil {
			httpTestErrReply(w, false, "err: UserProfile is nil")
			return
		}

		if err := r.ParseForm(); err != nil {
			httpTestErrReply(w, true, fmt.Sprintf("err parsing form: %s", err.Error()))
			return
		}

		values := r.Form

		if v, ok := values["user"]; ok {
			if len(v) == 0 || v[0] == "" {
				httpTestErrReply(w, true, `POST data must not include an empty in a "user" field`)
				return
			}
		}

		if len(values["profile"]) == 0 {
			httpTestErrReply(w, true, `POST data must include a "profile" field`)
			return
		}

		profile := []byte(values["profile"][0])

		userProfile := UserProfile{}

		if err := json.Unmarshal(profile, &userProfile); err != nil {
			httpTestErrReply(w, true, fmt.Sprintf("err parsing JSON: %s\n\njson: `%s`", err.Error(), profile))
			return
		}

		*up = userProfile

		// Response only needs {"ok":true} — this handler tests request parsing, not
		// response unmarshalling
		fmt.Fprint(w, `{"ok":true}`)
	}
}

func TestGetUserIdentity(t *testing.T) {
	http.HandleFunc("/users.identity", getUserIdentity)

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	identity, err := api.GetUserIdentity()
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}

	// t.Fatal refers to -> t.Errorf & return
	if identity.User.ID != "UXXXXXXXX" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.User.Name != "Test User" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.User.Email != "test@test.com" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.Team.ID != "TXXXXXXXX" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.Team.Name != "team-name" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.Team.Domain != "team-domain" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.User.Image24 == "" {
		t.Fatal(ErrIncorrectResponse)
	}
	if identity.Team.Image34 == "" {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestGetUserInfo(t *testing.T) {
	http.HandleFunc("/users.info", getUserInfo)
	expectedUser := getTestUser()

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	user, err := api.GetUserInfo("UXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if !reflect.DeepEqual(expectedUser, *user) {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestGetUsersInfo(t *testing.T) {
	http.DefaultServeMux = new(http.ServeMux)
	http.HandleFunc("/users.info", getUsersInfo)
	expectedUsers := getTestUsers()

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	user, err := api.GetUsersInfo("UYYYYYYYY", "UZZZZZZZZ")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if !reflect.DeepEqual(expectedUsers, *user) {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestGetUserByEmail(t *testing.T) {
	http.HandleFunc("/users.lookupByEmail", getUserByEmail)
	expectedUser := getTestUser()

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	user, err := api.GetUserByEmail("test@test.com")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if !reflect.DeepEqual(expectedUser, *user) {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestUserProfileSet(t *testing.T) {
	up := &UserProfile{}

	setUserProfile := newProfileHandler(up)

	http.HandleFunc("/users.profile.set", setUserProfile)

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	testSetUserCustomStatus(t, api, up)
	testUnsetUserCustomStatus(t, api, up)

	up.RealName = "Test User"
	testSetUserCustomStatusWithUser(t, api, "Test User", up)

	up.RealName = "Real Name Test"
	testSetUserRealName(t, api, up)

	testSetUserProfile(t, api, up)
}

type customFieldsTestClient func(*http.Request) (*http.Response, error)

func (client customFieldsTestClient) Do(r *http.Request) (*http.Response, error) {
	return client(r)
}

func TestSetUserCustomFieldsEndpoint(t *testing.T) {
	fields := map[string]UserProfileCustomField{
		"Xf123": {Value: "café + &", Alt: "Alt & +", Label: "Field"},
	}
	for _, endpoint := range []string{"", "https://custom-fields.invalid/slack/api/"} {
		name := "default endpoint"
		if endpoint != "" {
			name = "configured endpoint with prefix"
		}
		t.Run(name, func(t *testing.T) {
			for _, method := range []struct {
				name string
				call func(*Client) error
			}{
				{"wrapper", func(api *Client) error { return api.SetUserCustomFields("U123", fields) }},
				{"context", func(api *Client) error {
					return api.SetUserCustomFieldsContext(context.Background(), "U123", fields)
				}},
			} {
				t.Run(method.name, func(t *testing.T) {
					var request *http.Request
					calls := 0
					client := customFieldsTestClient(func(r *http.Request) (*http.Response, error) {
						calls++
						request = r
						if err := r.ParseForm(); err != nil {
							return nil, err
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"ok":true}`))}, nil
					})
					opts := []Option{OptionHTTPClient(client)}
					baseURL := APIURL
					if endpoint != "" {
						opts = append(opts, OptionAPIURL(endpoint))
						baseURL = endpoint
					}
					if err := method.call(New("testing-token", opts...)); err != nil {
						t.Fatal(err)
					}
					if calls != 1 {
						t.Fatalf("request count = %d, want 1", calls)
					}
					if got, want := request.URL.String(), baseURL+"users.profile.set"; got != want {
						t.Errorf("request URL = %q, want %q", got, want)
					}
					if request.Method != http.MethodPost {
						t.Errorf("request method = %q, want POST", request.Method)
					}
					if len(request.PostForm) != 3 || !reflect.DeepEqual(request.PostForm["token"], []string{"testing-token"}) || !reflect.DeepEqual(request.PostForm["user"], []string{"U123"}) || len(request.PostForm["profile"]) != 1 {
						t.Fatalf("unexpected form values: %v", request.PostForm)
					}
					var profile struct {
						Fields map[string]UserProfileCustomField `json:"fields"`
					}
					if err := json.Unmarshal([]byte(request.PostForm.Get("profile")), &profile); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(profile.Fields, fields) {
						t.Errorf("profile fields = %#v, want %#v", profile.Fields, fields)
					}
				})
			}
		})
	}
}

func testSetUserRealName(t *testing.T, api *Client, up *UserProfile) {
	t.Helper()

	const (
		realName = "Real Name Test"
	)
	if err := api.SetUserRealName(realName); err != nil {
		t.Fatalf(`SetUserRealName(%q) = %#v, want <nil>`, realName, err)
	}

	if up.RealName != realName {
		t.Fatalf(`UserProfile.RealName = %q, want %q`, up.RealName, realName)
	}
}

func testSetUserCustomStatus(t *testing.T, api *Client, up *UserProfile) {
	t.Helper()

	const (
		statusText       = "testStatus"
		statusEmoji      = ":construction:"
		statusExpiration = 1551619082
	)
	if err := api.SetUserCustomStatus(statusText, statusEmoji, statusExpiration); err != nil {
		t.Fatalf(`SetUserCustomStatus(%q, %q, %d) = %#v, want <nil>`, statusText, statusEmoji, statusExpiration, err)
	}

	if up.StatusText != statusText {
		t.Fatalf(`UserProfile.StatusText = %q, want %q`, up.StatusText, statusText)
	}

	if up.StatusEmoji != statusEmoji {
		t.Fatalf(`UserProfile.StatusEmoji = %q, want %q`, up.StatusEmoji, statusEmoji)
	}
	if up.StatusExpiration != statusExpiration {
		t.Fatalf(`UserProfile.StatusExpiration = %d, want %d`, up.StatusExpiration, statusExpiration)
	}
}

func testSetUserCustomStatusWithUser(t *testing.T, api *Client, user string, up *UserProfile) {
	t.Helper()

	const (
		statusText       = "testStatus"
		statusEmoji      = ":construction:"
		statusExpiration = 1551619082
	)
	if err := api.SetUserCustomStatusWithUser(user, statusText, statusEmoji, statusExpiration); err != nil {
		t.Fatalf(`SetUserCustomStatusWithUser(%q, %q, %q, %d) = %#v, want <nil>`, user, statusText, statusEmoji, statusExpiration, err)
	}

	if up.StatusText != statusText {
		t.Fatalf(`UserProfile.StatusText = %q, want %q`, up.StatusText, statusText)
	}

	if up.StatusEmoji != statusEmoji {
		t.Fatalf(`UserProfile.StatusEmoji = %q, want %q`, up.StatusEmoji, statusEmoji)
	}
	if up.StatusExpiration != statusExpiration {
		t.Fatalf(`UserProfile.StatusExpiration = %d, want %d`, up.StatusExpiration, statusExpiration)
	}
}

func testSetUserProfile(t *testing.T, api *Client, up *UserProfile) {
	t.Helper()

	profile := &UserProfile{
		RealName:    "Set Profile Test",
		DisplayName: "setprofile",
		Title:       "Engineer",
	}

	if err := api.SetUserProfile("U1234567", profile); err != nil {
		t.Fatalf("SetUserProfile() = %#v, want <nil>", err)
	}

	if up.RealName != profile.RealName {
		t.Fatalf("UserProfile.RealName = %q, want %q", up.RealName, profile.RealName)
	}
	if up.DisplayName != profile.DisplayName {
		t.Fatalf("UserProfile.DisplayName = %q, want %q", up.DisplayName, profile.DisplayName)
	}
	if up.Title != profile.Title {
		t.Fatalf("UserProfile.Title = %q, want %q", up.Title, profile.Title)
	}
}

func testUnsetUserCustomStatus(t *testing.T, api *Client, up *UserProfile) {
	t.Helper()

	if err := api.UnsetUserCustomStatus(); err != nil {
		t.Fatalf(`UnsetUserCustomStatus() = %#v, want <nil>`, err)
	}

	if up.StatusText != "" {
		t.Fatalf(`UserProfile.StatusText = %q, want %q`, up.StatusText, "")
	}

	if up.StatusEmoji != "" {
		t.Fatalf(`UserProfile.StatusEmoji = %q, want %q`, up.StatusEmoji, "")
	}
}

func TestGetUsers(t *testing.T) {
	http.DefaultServeMux = new(http.ServeMux)
	http.HandleFunc("/users.list", getUserPage(4))

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	t.Run("Get all users", func(t *testing.T) {

		users, err := api.GetUsers()
		if err != nil {
			t.Errorf("Unexpected error: %s", err)
			return
		}

		if !reflect.DeepEqual([]User{
			getTestUserWithId("U000"),
			getTestUserWithId("U001"),
			getTestUserWithId("U002"),
			getTestUserWithId("U003"),
		}, users) {
			t.Fatal(ErrIncorrectResponse)
		}
	})

	t.Run("Get users with cursor", func(t *testing.T) {
		page := api.GetUsersPaginated(GetUsersOptionCursor("2"), GetUsersOptionLimit(1))
		nextPage, err := page.Next(context.TODO())
		if err != nil {
			t.Errorf("Unexpected error: %s", err)
			return
		}

		if !reflect.DeepEqual([]User{
			getTestUserWithId("U002"),
		}, nextPage.Users) {
			t.Fatal(ErrIncorrectResponse)
		}

		if nextPage.Cursor != "3" {
			t.Fatal(ErrIncorrectResponse)
		}
	})
}

// returns n pages users.
func getUserPage(pageCount int64) func(rw http.ResponseWriter, r *http.Request) {
	return func(rw http.ResponseWriter, r *http.Request) {
		var (
			n   int64
			err error
		)

		_ = r.ParseForm()
		if cursor := r.FormValue("cursor"); cursor != "" {
			n, err = strconv.ParseInt(cursor, 10, 64)
		}
		if err != nil || n >= pageCount { // invalid cursor
			rw.WriteHeader(http.StatusBadRequest)
			return
		}

		sresp := SlackResponse{
			Ok: true,
		}
		members := []User{
			getTestUserWithId(fmt.Sprintf("U%03d", n)),
		}
		rw.Header().Set("Content-Type", "application/json")

		nextPage := n + 1
		if nextPage == pageCount {
			response, _ := json.Marshal(userResponseFull{
				SlackResponse: sresp,
				Members:       members,
			})
			rw.Write(response)
			return
		}

		sresp.ResponseMetadata.Cursor = strconv.Itoa(int(nextPage))
		response, _ := json.Marshal(userResponseFull{
			SlackResponse: sresp,
			Members:       members,
		})
		rw.Write(response)
	}
}

// returns n pages of users and sends rate limited errors in between successful pages.
func getUserPagesWithRateLimitErrors(pageCount int64) func(rw http.ResponseWriter, r *http.Request) {
	var n int64
	doRateLimit := false
	return func(rw http.ResponseWriter, r *http.Request) {
		defer func() {
			doRateLimit = !doRateLimit
		}()
		if doRateLimit {
			rw.Header().Set("Retry-After", "1")
			rw.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var cpage int64
		sresp := SlackResponse{
			Ok: true,
		}
		members := []User{
			getTestUserWithId(fmt.Sprintf("U%03d", n)),
		}
		rw.Header().Set("Content-Type", "application/json")
		if cpage = atomic.AddInt64(&n, 1); cpage == pageCount {
			response, _ := json.Marshal(userResponseFull{
				SlackResponse: sresp,
				Members:       members,
			})
			rw.Write(response)
			return
		}
		sresp.ResponseMetadata.Cursor = strconv.Itoa(int(cpage))
		response, _ := json.Marshal(userResponseFull{
			SlackResponse: sresp,
			Members:       members,
		})
		rw.Write(response)
	}
}

func TestSetUserPhoto(t *testing.T) {
	photoPath, fileContent := createUserPhoto(t)

	params := UserSetPhotoParams{CropX: 1, CropY: 2, CropW: 32}

	http.HandleFunc("/users.setPhoto", setUserPhotoHandler(fileContent, params))

	once.Do(startServer)
	api := New(validToken, OptionAPIURL("http://"+serverAddr+"/"))

	err := api.SetUserPhoto(photoPath, params)
	if err != nil {
		t.Fatalf("unexpected error: %+v\n", err)
	}
}

func TestSetUserPhotoEarlyRejection(t *testing.T) {
	photo, _ := createUserPhoto(t)
	synctest.Test(t, func(t *testing.T) {
		tail, writer := io.Pipe()
		defer writer.Close()
		client := multipartTestClient(func(req *http.Request) (*http.Response, error) {
			defer req.Body.Close()
			_, _ = io.CopyN(io.Discard, req.Body, 1)
			body := io.MultiReader(strings.NewReader(`{"ok":false,"error":"bad_image","warning":"missing_charset"}`), tail)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"X-Slack-Req-Id": {"abc"}}, Body: io.NopCloser(body)}, nil
		})
		var warnings []string
		var requestID string
		api := New("token", OptionHTTPClient(client), OptionOnWarning(func(_ string, _ any, w *Warning) {
			warnings = append(warnings, w.Codes...)
		}), OptionOnResponseHeaders(func(path string, headers http.Header) {
			assert.Equal(t, "users.setPhoto", path)
			requestID = headers.Get("X-Slack-Req-Id")
		}))
		err := api.SetUserPhotoContext(t.Context(), photo, UserSetPhotoParams{})
		var rejection SlackErrorResponse
		require.ErrorAs(t, err, &rejection)
		assert.Equal(t, "bad_image", rejection.Err)
		assert.Equal(t, []string{"missing_charset"}, warnings)
		assert.Equal(t, "abc", requestID)
	})
}

func setUserPhotoHandler(wantBytes []byte, wantParams UserSetPhotoParams) http.HandlerFunc {
	const maxMemory = 1 << 20 // 1 MB

	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(maxMemory); err != nil {
			httpTestErrReply(w, false, fmt.Sprintf("failed to parse multipart/form: %+v", err))
			return
		}

		// Test for expected token
		actualToken := strings.Split(r.Header.Get("Authorization"), "Bearer ")[1]
		if actualToken != validToken {
			httpTestErrReply(w, true, fmt.Sprintf("expected multipart form value token=%v", validToken))
			return
		}

		// Test for expected crop params
		if wantParams.CropX != DEFAULT_USER_PHOTO_CROP_X {
			if cx, err := strconv.Atoi(r.Form.Get("crop_x")); err != nil || cx != wantParams.CropX {
				httpTestErrReply(w, true, fmt.Sprintf("expected multipart form value crop_x=%d", wantParams.CropX))
				return
			}
		}
		if wantParams.CropY != DEFAULT_USER_PHOTO_CROP_Y {
			if cy, err := strconv.Atoi(r.Form.Get("crop_y")); err != nil || cy != wantParams.CropY {
				httpTestErrReply(w, true, fmt.Sprintf("expected multipart form value crop_y=%d", wantParams.CropY))
				return
			}
		}
		if wantParams.CropW != DEFAULT_USER_PHOTO_CROP_W {
			if cw, err := strconv.Atoi(r.Form.Get("crop_w")); err != nil || cw != wantParams.CropW {
				httpTestErrReply(w, true, fmt.Sprintf("expected multipart form value crop_w=%d", wantParams.CropW))
				return
			}
		}

		// Test for expected image
		f, ok := r.MultipartForm.File["image"]
		if !ok || len(f) == 0 {
			httpTestErrReply(w, true, `expected multipart form file "image"`)
			return
		}
		file, err := f[0].Open()
		if err != nil {
			httpTestErrReply(w, true, fmt.Sprintf("failed to open uploaded file: %+v", err))
			return
		}
		gotBytes, err := io.ReadAll(file)
		if err != nil {
			httpTestErrReply(w, true, fmt.Sprintf("failed to read uploaded file: %+v", err))
			return
		}
		if !bytes.Equal(wantBytes, gotBytes) {
			httpTestErrReply(w, true, "uploaded bytes did not match expected bytes")
			return
		}

		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}
}

// createUserPhoto returns the path and contents of an automatically cleaned-up test photo.
func createUserPhoto(t *testing.T) (string, []byte) {
	t.Helper()

	photo := image.NewRGBA(image.Rect(0, 0, 64, 64))
	draw.Draw(photo, photo.Bounds(), image.Black, image.Point{}, draw.Src)

	var buf bytes.Buffer
	if err := png.Encode(&buf, photo); err != nil {
		t.Fatalf("failed to encode test photo: %v", err)
	}

	photoPath := filepath.Join(t.TempDir(), "profile.png")
	if err := os.WriteFile(photoPath, buf.Bytes(), 0o600); err != nil {
		t.Fatalf("failed to write test photo: %v", err)
	}

	return photoPath, buf.Bytes()
}

func getUserProfileHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	profile := getTestUserProfile()
	resp, _ := json.Marshal(&getUserProfileResponse{
		SlackResponse: SlackResponse{Ok: true},
		Profile:       &profile})
	rw.Write(resp)
}

func TestGetUserProfile(t *testing.T) {
	http.HandleFunc("/users.profile.get", getUserProfileHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	profile, err := api.GetUserProfile(&GetUserProfileParameters{UserID: "UXXXXXXXX"})
	if err != nil {
		t.Fatalf("Unexpected error: %s", err)
	}
	exp := getTestUserProfile()
	if profile.DisplayName != exp.DisplayName {
		t.Fatalf(`profile.DisplayName = "%s", wanted "%s"`, profile.DisplayName, exp.DisplayName)
	}
	if len(profile.StatusEmojiDisplayInfo) != 1 {
		t.Fatalf(`expected 1 emoji, got %d`, len(profile.StatusEmojiDisplayInfo))
	}
}

func TestSetFieldsMap(t *testing.T) {
	p := &UserProfile{}
	exp := map[string]UserProfileCustomField{
		"Xxxxxx": getTestUserProfileCustomField(),
	}
	p.SetFieldsMap(exp)
	act := p.FieldsMap()
	if !reflect.DeepEqual(act, exp) {
		t.Fatalf(`p.FieldsMap() = %v, wanted %v`, act, exp)
	}
}

func TestUserProfileCustomFieldsUnmarshalJSON(t *testing.T) {
	fields := &UserProfileCustomFields{}
	if err := json.Unmarshal([]byte(`[]`), fields); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{
	  "Xxxxxx": {
		"value": "test value",
		"alt": ""
	  }
	}`), fields); err != nil {
		t.Fatal(err)
	}
	act := fields.ToMap()["Xxxxxx"].Value
	exp := "test value"
	if act != exp {
		t.Fatalf(`fields.ToMap()["Xxxxxx"]["value"] = "%s", wanted "%s"`, act, exp)
	}
}

func TestUserProfileCustomFieldsUnmarshalJSONReusedValue(t *testing.T) {
	old := map[string]UserProfileCustomField{"Xxxxxx": {Value: "old"}}
	for _, test := range []struct {
		name    string
		input   string
		want    map[string]UserProfileCustomField
		wantErr bool
	}{
		{"object replaces", `{"Yyyyyy":{"value":"new","alt":""}}`, map[string]UserProfileCustomField{"Yyyyyy": {Value: "new"}}, false},
		{"empty array clears", `[]`, nil, false},
		{"null clears", `null`, nil, false},
		{"error keeps previous", `{"Yyyyyy":{"value":42}}`, old, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var fields UserProfileCustomFields
			require.NoError(t, json.Unmarshal([]byte(`{"Xxxxxx":{"value":"old","alt":""}}`), &fields))
			previous := fields.ToMap()

			err := json.Unmarshal([]byte(test.input), &fields)
			if test.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, len(test.want), fields.Len())
			for k, v := range test.want {
				assert.Equal(t, v, fields.ToMap()[k])
			}
			assert.Equal(t, old, previous, "decoding changed a map returned before the decode")
		})
	}
}

func TestUserProfileCustomFieldsMarshalJSON(t *testing.T) {
	fields := UserProfileCustomFields{}
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "{}" {
		t.Fatalf(`string(b) = "%s", wanted "{}"`, string(b))
	}
	fields = getTestUserProfileCustomFields()
	if _, err := json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
}

func TestUserProfileCustomFieldsToMap(t *testing.T) {
	m := map[string]UserProfileCustomField{
		"Xxxxxx": getTestUserProfileCustomField(),
	}
	fields := UserProfileCustomFields{fields: m}
	act := fields.ToMap()
	if !reflect.DeepEqual(act, m) {
		t.Fatalf(`fields.ToMap() = %v, wanted %v`, act, m)
	}
}

func TestUserProfileCustomFieldsLen(t *testing.T) {
	fields := UserProfileCustomFields{
		fields: map[string]UserProfileCustomField{
			"Xxxxxx": getTestUserProfileCustomField(),
		}}
	if fields.Len() != 1 {
		t.Fatalf(`fields.Len() = %d, wanted 1`, fields.Len())
	}
}

func TestUserProfileCustomFieldsSetMap(t *testing.T) {
	fields := UserProfileCustomFields{}
	m := map[string]UserProfileCustomField{
		"Xxxxxx": getTestUserProfileCustomField(),
	}
	fields.SetMap(m)
	if !reflect.DeepEqual(fields.fields, m) {
		t.Fatalf(`fields.fields = %v, wanted %v`, fields.fields, m)
	}
}

func TestGetUsersHandlesRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/users.list", getUserPagesWithRateLimitErrors(4))
		api := New(validToken, OptionHTTPClient(handlerTestClient(mux.ServeHTTP)))

		users, err := api.GetUsers()
		require.NoError(t, err)
		assert.Equal(t, []User{
			getTestUserWithId("U000"),
			getTestUserWithId("U001"),
			getTestUserWithId("U002"),
			getTestUserWithId("U003"),
		}, users)
	})
}

func TestUserUnmarshalJSON(t *testing.T) {
	userJSON := `{
		"id": "U12345678",
		"team_id": "T12345678",
		"name": "testuser",
		"deleted": false,
		"color": "4bbe2e",
		"real_name": "Test User",
		"tz": "America/Los_Angeles",
		"tz_label": "Pacific Daylight Time",
		"tz_offset": -25200,
		"profile": {
			"first_name": "Test",
			"last_name": "User",
			"real_name": "Test User",
			"real_name_normalized": "Test User",
			"display_name": "testuser",
			"display_name_normalized": "testuser",
			"pronouns": "they/them",
			"avatar_hash": "abc123",
			"email": "test@example.com",
			"skype": "",
			"phone": "+1234567890",
			"image_24": "https://example.com/24.png",
			"image_32": "https://example.com/32.png",
			"image_48": "https://example.com/48.png",
			"image_72": "https://example.com/72.png",
			"image_192": "https://example.com/192.png",
			"image_512": "https://example.com/512.png",
			"image_1024": "https://example.com/1024.png",
			"image_original": "https://example.com/original.png",
			"is_custom_image": true,
			"always_active": true,
			"status_text": "Working",
			"status_emoji": ":computer:",
			"status_expiration": 0,
			"status_text_canonical": "",
			"huddle_state": "in_a_huddle",
			"huddle_state_expiration_ts": 1648596421,
			"start_date": "2022-01-01",
			"team": "T12345678",
			"fields": {}
		},
		"is_bot": false,
		"is_admin": true,
		"is_owner": false,
		"is_primary_owner": false,
		"is_restricted": false,
		"is_ultra_restricted": false,
		"is_stranger": false,
		"is_app_user": false,
		"is_invited_user": false,
		"is_email_confirmed": true,
		"has_2fa": false,
		"has_files": true,
		"presence": "active",
		"locale": "en-US",
		"updated": 1648596421,
		"who_can_share_contact_card": "EVERYONE",
		"enterprise_user": {
			"id": "E12345678",
			"enterprise_id": "E99999999",
			"enterprise_name": "Test Enterprise",
			"is_admin": false,
			"is_owner": false,
			"is_primary_owner": false,
			"teams": ["T12345678", "T87654321"]
		}
	}`

	var user User
	if err := json.Unmarshal([]byte(userJSON), &user); err != nil {
		t.Fatalf("Failed to unmarshal User: %s", err)
	}

	// Verify User fields
	if user.WhoCanShareContactCard != "EVERYONE" {
		t.Fatalf(`user.WhoCanShareContactCard = %q, want "EVERYONE"`, user.WhoCanShareContactCard)
	}

	// Verify UserProfile fields
	if user.Profile.AlwaysActive != true {
		t.Fatalf(`user.Profile.AlwaysActive = %v, want true`, user.Profile.AlwaysActive)
	}
	if user.Profile.Pronouns != "they/them" {
		t.Fatalf(`user.Profile.Pronouns = %q, want "they/them"`, user.Profile.Pronouns)
	}
	if user.Profile.Image1024 != "https://example.com/1024.png" {
		t.Fatalf(`user.Profile.Image1024 = %q, want "https://example.com/1024.png"`, user.Profile.Image1024)
	}
	if user.Profile.IsCustomImage != true {
		t.Fatalf(`user.Profile.IsCustomImage = %v, want true`, user.Profile.IsCustomImage)
	}
	if user.Profile.HuddleState != "in_a_huddle" {
		t.Fatalf(`user.Profile.HuddleState = %q, want "in_a_huddle"`, user.Profile.HuddleState)
	}
	if user.Profile.HuddleStateExpirationTS != 1648596421 {
		t.Fatalf(`user.Profile.HuddleStateExpirationTS = %d, want 1648596421`, user.Profile.HuddleStateExpirationTS)
	}
	if user.Profile.StartDate != "2022-01-01" {
		t.Fatalf(`user.Profile.StartDate = %q, want "2022-01-01"`, user.Profile.StartDate)
	}
	if user.Profile.StatusTextCanonical != "" {
		t.Fatalf(`user.Profile.StatusTextCanonical = %q, want ""`, user.Profile.StatusTextCanonical)
	}

	// Verify EnterpriseUser fields
	if user.Enterprise.IsPrimaryOwner != false {
		t.Fatalf(`user.Enterprise.IsPrimaryOwner = %v, want false`, user.Enterprise.IsPrimaryOwner)
	}
	if user.Enterprise.EnterpriseID != "E99999999" {
		t.Fatalf(`user.Enterprise.EnterpriseID = %q, want "E99999999"`, user.Enterprise.EnterpriseID)
	}

	// Verify round-trip: marshal and unmarshal should produce the same result
	marshaled, err := json.Marshal(user)
	if err != nil {
		t.Fatalf("Failed to marshal User: %s", err)
	}
	var roundTripped User
	if err := json.Unmarshal(marshaled, &roundTripped); err != nil {
		t.Fatalf("Failed to unmarshal round-tripped User: %s", err)
	}
	if !reflect.DeepEqual(user, roundTripped) {
		t.Fatal("Round-trip marshal/unmarshal produced different result")
	}
}

func TestUserHas2FA_ThreeStates(t *testing.T) {
	// When has_2fa is present and true
	withTrue := []byte(`{"id":"U1","has_2fa":true}`)
	var u1 User
	if err := json.Unmarshal(withTrue, &u1); err != nil {
		t.Fatal(err)
	}
	if u1.Has2FA == nil || *u1.Has2FA != true {
		t.Fatalf("expected Has2FA=true, got %v", u1.Has2FA)
	}

	// When has_2fa is present and false
	withFalse := []byte(`{"id":"U2","has_2fa":false}`)
	var u2 User
	if err := json.Unmarshal(withFalse, &u2); err != nil {
		t.Fatal(err)
	}
	if u2.Has2FA == nil || *u2.Has2FA != false {
		t.Fatalf("expected Has2FA=false, got %v", u2.Has2FA)
	}

	// When has_2fa is absent (bot token response)
	withoutField := []byte(`{"id":"U3"}`)
	var u3 User
	if err := json.Unmarshal(withoutField, &u3); err != nil {
		t.Fatal(err)
	}
	if u3.Has2FA != nil {
		t.Fatalf("expected Has2FA=nil, got %v", *u3.Has2FA)
	}
}

func TestGetUsersReturnsServerError(t *testing.T) {
	http.DefaultServeMux = new(http.ServeMux)
	http.HandleFunc("/users.list", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	_, err := api.GetUsers()
	require.EqualError(t, err, "slack server error: 500 Internal Server Error")
}

// TestGetUsersIncludeLocale checks that include_locale stays true by default, can be
// set to false, and keeps its value on every page.
func TestGetUsersIncludeLocale(t *testing.T) {
	tests := []struct {
		name       string
		options    []GetUsersOption
		wantLocale string
		wantPages  int32
	}{
		{name: "default", wantLocale: "true", wantPages: 1},
		{name: "false", options: []GetUsersOption{GetUsersOptionIncludeLocale(false)}, wantLocale: "false", wantPages: 2},
		{name: "true", options: []GetUsersOption{GetUsersOptionIncludeLocale(true)}, wantLocale: "true", wantPages: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := requests.Add(1)
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm() error = %v", err)
				}
				if got := r.PostForm.Get("include_locale"); got != tt.wantLocale {
					t.Errorf("page %d: include_locale = %q, want %q", n, got, tt.wantLocale)
				}
				w.Header().Set("Content-Type", "application/json")
				cursor := ""
				if n < tt.wantPages {
					cursor = "next"
				}
				_, _ = fmt.Fprintf(w, `{"ok":true,"members":[],"response_metadata":{"next_cursor":%q}}`, cursor)
			}))
			defer server.Close()

			api := New("test-token", OptionAPIURL(server.URL+"/"))
			if _, err := api.GetUsers(tt.options...); err != nil {
				t.Fatalf("GetUsers() error = %v", err)
			}
			if got := requests.Load(); got != tt.wantPages {
				t.Fatalf("requests = %d, want %d", got, tt.wantPages)
			}
		})
	}
}

// TestGetUserInfoIncludeLocale checks that include_locale stays true by default and
// can be set to false.
func TestGetUserInfoIncludeLocale(t *testing.T) {
	tests := []struct {
		name       string
		options    []GetUserInfoOption
		wantLocale string
	}{
		{name: "default", wantLocale: "true"},
		{name: "false", options: []GetUserInfoOption{GetUserInfoOptionIncludeLocale(false)}, wantLocale: "false"},
		{name: "true", options: []GetUserInfoOption{GetUserInfoOptionIncludeLocale(true)}, wantLocale: "true"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Errorf("ParseForm() error = %v", err)
				}
				if got := r.PostForm.Get("include_locale"); got != tt.wantLocale {
					t.Errorf("include_locale = %q, want %q", got, tt.wantLocale)
				}
				if got := r.PostForm.Get("user"); got != "U123" {
					t.Errorf("user = %q, want %q", got, "U123")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprint(w, `{"ok":true,"user":{"id":"U123"}}`)
			}))
			defer server.Close()

			api := New("test-token", OptionAPIURL(server.URL+"/"))
			user, err := api.GetUserInfo("U123", tt.options...)
			if err != nil {
				t.Fatalf("GetUserInfo() error = %v", err)
			}
			if user.ID != "U123" {
				t.Fatalf("user.ID = %q, want %q", user.ID, "U123")
			}
		})
	}
}

var cursorUserCalls = []responseMetadataCall{
	{
		name: "GetUsersPaginated",
		path: "/users.list",
		call: func(ctx context.Context, api *Client) (string, error) {
			p, err := api.GetUsersPaginated().Next(ctx)
			if err != nil {
				return "", err
			}
			return p.Cursor, nil
		},
	},
}

func TestUserMethodsErrorMetadata(t *testing.T) {
	testErrorMetadata(t, append(slices.Clone(cursorUserCalls),
		responseMetadataCall{
			name: "GetUserInfo",
			path: "/users.info",
			call: func(ctx context.Context, api *Client) (string, error) {
				_, err := api.GetUserInfoContext(ctx, "U0123456789")
				return "", err
			},
		},
		responseMetadataCall{
			name: "SetUserRealName",
			path: "/users.profile.set",
			call: func(ctx context.Context, api *Client) (string, error) {
				return "", api.SetUserRealNameContextWithUser(ctx, "U0123456789", "Ada Lovelace")
			},
		},
	))
}

func TestUserMethodsResponseMetadata(t *testing.T) {
	testCursorMetadata(t, cursorUserCalls)
}
