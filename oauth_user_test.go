package slack

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetOAuthV2UserResponse(t *testing.T) {
	for _, tt := range []struct {
		name   string
		secret string
		grant  OAuthV2UserGrant
		want   url.Values
	}{
		{"public PKCE", "", OAuthV2UserAuthorizationCode("code", "https://example.org/callback"), url.Values{"client_id": {"client"}, "grant_type": {"authorization_code"}, "code": {"code"}, "redirect_uri": {"https://example.org/callback"}, "code_verifier": {"verifier"}}},
		{"refresh", "secret", OAuthV2UserRefreshToken("refresh"), url.Values{"grant_type": {"refresh_token"}, "refresh_token": {"refresh"}}},
		{"JWT bearer", "secret", OAuthV2UserJWTBearer("assertion"), url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {"assertion"}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/oauth.v2.user.access", r.URL.Path)
				assert.NoError(t, r.ParseForm())
				assert.Equal(t, tt.want, r.PostForm)
				user, secret, ok := r.BasicAuth()
				assert.Equal(t, tt.secret != "", ok)
				if ok {
					assert.Equal(t, "client", user)
					assert.Equal(t, tt.secret, secret)
				}
				fmt.Fprint(w, `{"ok":true,"user_id":"U123","access_token":"user-token","token_type":"Bearer","scope":"users:read","team":{"id":"T1","name":"team"},"enterprise":null,"refresh_token":"new-refresh","expires_in":43200}`)
			}))
			defer server.Close()
			response, err := GetOAuthV2UserResponse(server.Client(), "client", tt.secret, tt.grant, OAuthOptionAPIURL(server.URL+"/"), nil, OAuthOptionCodeVerifier("verifier"))
			require.NoError(t, err)
			assert.Equal(t, "U123", response.UserID)
			assert.Equal(t, "user-token", response.AccessToken)
			require.NotNil(t, response.Team)
			assert.Equal(t, "T1", response.Team.ID)
			assert.Nil(t, response.Enterprise)
			assert.Equal(t, "new-refresh", response.RefreshToken)
			assert.Equal(t, 43200, response.ExpiresIn)
		})
	}
}

func TestGetOAuthV2UserResponseErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":false,"error":"invalid_code"}`)
	}))
	defer server.Close()
	options := OAuthOptionAPIURL(server.URL + "/")
	grant := OAuthV2UserAuthorizationCode("expired", "")
	response, err := GetOAuthV2UserResponse(server.Client(), "client", "secret", grant, options)
	require.EqualError(t, err, "invalid_code")
	require.NotNil(t, response)
	assert.False(t, response.Ok)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	response, err = GetOAuthV2UserResponseContext(ctx, server.Client(), "client", "secret", grant, options)
	require.ErrorIs(t, err, context.Canceled)
	assert.Nil(t, response)
	_, err = GetOAuthV2UserResponse(server.Client(), "client", "secret", OAuthV2UserGrant{}, options)
	require.Error(t, err)
}
