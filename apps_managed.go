package slack

import (
	"context"
	"net/url"
)

// ManagedAppPermission sets who can interact with a managed app.
type ManagedAppPermission string

const (
	ManagedAppPermissionEveryone ManagedAppPermission = "everyone"
	ManagedAppPermissionAppOwner ManagedAppPermission = "app_owner"
)

// SetManagedAppPermissionsResponse is the response from apps.managed.permissions.set.
// Slack's reference lists no response fields; these come from a live run in
// Slack's Java SDK.
type SetManagedAppPermissionsResponse struct {
	SlackResponse
	// PermissionType is "everyone" for ManagedAppPermissionEveryone and
	// "named_entities" for ManagedAppPermissionAppOwner.
	PermissionType string `json:"permission_type"`
	// ChannelRestrictionMode is a string Slack hasn't documented values for.
	ChannelRestrictionMode string `json:"channel_restriction_mode"`
	// UserIDs lists who can interact with the app when PermissionType is
	// "named_entities". For ManagedAppPermissionAppOwner, that's the owner.
	UserIDs []string `json:"user_ids"`
}

// SetManagedAppPermissions sets who can interact with a managed app. The client
// token must be a user or bot token of the manager app that created the app,
// with app_configurations:write; a configuration token returns
// manager_app_not_eligible. Slack only applies permissions before the app is
// installed; afterwards it changes nothing and returns the current permissions.
// Enterprise Grid only.
//
// Slack API docs: https://docs.slack.dev/reference/methods/apps.managed.permissions.set
func (api *Client) SetManagedAppPermissions(appID string, permissions ManagedAppPermission) (*SetManagedAppPermissionsResponse, error) {
	return api.SetManagedAppPermissionsContext(context.Background(), appID, permissions)
}

// SetManagedAppPermissionsContext sets who can interact with a managed app with a
// custom context.
func (api *Client) SetManagedAppPermissionsContext(ctx context.Context, appID string, permissions ManagedAppPermission) (*SetManagedAppPermissionsResponse, error) {
	values := url.Values{
		"token":       {api.token},
		"app_id":      {appID},
		"permissions": {string(permissions)},
	}

	response := &SetManagedAppPermissionsResponse{}
	if err := api.postMethod(ctx, "apps.managed.permissions.set", values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}
