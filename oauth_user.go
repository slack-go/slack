package slack

import (
	"context"
	"errors"
	"net/url"
)

// OAuthV2UserResponse is the user token returned by oauth.v2.user.access.
type OAuthV2UserResponse struct {
	SlackResponse
	AccessToken         string                     `json:"access_token"`
	TokenType           string                     `json:"token_type"`
	Scope               string                     `json:"scope"`
	UserID              string                     `json:"user_id"`
	AppID               string                     `json:"app_id"`
	Team                *OAuthV2ResponseTeam       `json:"team,omitempty"`
	Enterprise          *OAuthV2ResponseEnterprise `json:"enterprise,omitempty"`
	IsEnterpriseInstall bool                       `json:"is_enterprise_install"`
	RefreshToken        string                     `json:"refresh_token,omitempty"`
	ExpiresIn           int                        `json:"expires_in,omitempty"`
}

// OAuthV2UserGrant supplies one grant for a user-only token exchange.
type OAuthV2UserGrant struct {
	grantType   string
	value       string
	redirectURI string
}

// RFC 7523 defines this public OAuth grant identifier.
const jwtBearerGrant = "urn:ietf:params:oauth:grant-type:jwt-bearer" //nolint:gosec // RFC 7523 grant type.

// OAuthV2UserAuthorizationCode exchanges a callback code. Supply the original
// redirect URI if one was used for authorization.
func OAuthV2UserAuthorizationCode(code, redirectURI string) OAuthV2UserGrant {
	return OAuthV2UserGrant{grantType: "authorization_code", value: code, redirectURI: redirectURI}
}

// OAuthV2UserRefreshToken exchanges a refresh token for a new user token.
func OAuthV2UserRefreshToken(token string) OAuthV2UserGrant {
	return OAuthV2UserGrant{grantType: "refresh_token", value: token}
}

// OAuthV2UserJWTBearer exchanges an identity assertion for a user token.
func OAuthV2UserJWTBearer(assertion string) OAuthV2UserGrant {
	return OAuthV2UserGrant{grantType: jwtBearerGrant, value: assertion}
}

// GetOAuthV2UserResponse exchanges a grant for a user-only token.
//
// Slack API docs: https://docs.slack.dev/reference/methods/oauth.v2.user.access
func GetOAuthV2UserResponse(client httpClient, clientID, clientSecret string, grant OAuthV2UserGrant, opts ...OAuthOption) (*OAuthV2UserResponse, error) {
	return GetOAuthV2UserResponseContext(context.Background(), client, clientID, clientSecret, grant, opts...)
}

// GetOAuthV2UserResponseContext exchanges a grant using the supplied context.
// For public PKCE clients, pass an empty secret and OAuthOptionCodeVerifier.
//
// Slack API docs: https://docs.slack.dev/reference/methods/oauth.v2.user.access
func GetOAuthV2UserResponseContext(ctx context.Context, client httpClient, clientID, clientSecret string, grant OAuthV2UserGrant, opts ...OAuthOption) (*OAuthV2UserResponse, error) {
	cfg := resolveOAuthConfig(opts)
	values := url.Values{"grant_type": {grant.grantType}}
	switch grant.grantType {
	case "authorization_code":
		values.Set("code", grant.value)
		if grant.redirectURI != "" {
			values.Set("redirect_uri", grant.redirectURI)
		}
		if cfg.codeVerifier != "" {
			values.Set("code_verifier", cfg.codeVerifier)
		}
	case "refresh_token":
		values.Set("refresh_token", grant.value)
	case jwtBearerGrant:
		values.Set("assertion", grant.value)
	default:
		return nil, errors.New("oauth.v2.user.access requires an OAuthV2UserGrant")
	}

	if clientID != "" && clientSecret == "" {
		values.Set("client_id", clientID)
	}
	req, err := formReq(ctx, cfg.apiURL+"oauth.v2.user.access", values)
	if err != nil {
		return nil, err
	}
	if clientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(clientID), url.QueryEscape(clientSecret))
	}

	response := &OAuthV2UserResponse{}
	if _, err := doPost(client, req, newJSONParser(response), discard{}); err != nil {
		return nil, err
	}
	return response, response.Err()
}
