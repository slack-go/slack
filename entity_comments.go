package slack

import (
	"context"
	"encoding/json"
)

// EntityCommentsMetadata enables the comments tab on a Work Object.
// Count may be zero. LatestTimestamp is in Unix seconds.
type EntityCommentsMetadata struct {
	Count           int   `json:"count"`
	LatestTimestamp int64 `json:"latest_timestamp,omitempty"`
}

// EntityComment is a comment stored by the app and displayed in Slack.
type EntityComment struct {
	ID            string               `json:"id"`
	Sender        EntityCommentUser    `json:"sender"`
	Timestamp     int64                `json:"timestamp"`
	Comment       EntityCommentContent `json:"comment"`
	URL           string               `json:"url,omitempty"`
	Cursor        string               `json:"cursor,omitempty"`
	CanEdit       *bool                `json:"can_edit,omitempty"`
	CanDelete     *bool                `json:"can_delete,omitempty"`
	CanReply      *bool                `json:"can_reply,omitempty"`
	ThreadRootID  string               `json:"thread_root_id,omitempty"`
	ReplyCount    *int                 `json:"reply_count,omitempty"`
	ReplyUsers    []EntityCommentUser  `json:"reply_users,omitzero"`
	LatestReplyTS int64                `json:"latest_reply_ts,omitempty"`
	LastEditTS    int64                `json:"last_edit_ts,omitempty"`
}

// EntityCommentContent holds a rich text block or a text value.
// Set Format to "markdown" to format a text value.
type EntityCommentContent struct {
	Blocks *RichTextBlock `json:"blocks,omitempty"`
	Value  string         `json:"value,omitempty"`
	Format string         `json:"format,omitempty"`
}

// EntityCommentUser identifies a Slack user by ID or describes an external user.
type EntityCommentUser struct {
	UserID  string                 `json:"user_id,omitempty"`
	Text    string                 `json:"text,omitempty"`
	Email   string                 `json:"email,omitempty"`
	URL     string                 `json:"url,omitempty"`
	Caption string                 `json:"caption,omitempty"`
	Icon    *EntityCommentUserIcon `json:"icon,omitempty"`
}

// EntityCommentUserIcon supplies an avatar from either a public URL or a Slack file.
type EntityCommentUserIcon struct {
	URL       string           `json:"url,omitempty"`
	AltText   string           `json:"alt_text,omitempty"`
	SlackFile *SlackFileObject `json:"slack_file,omitempty"`
}

type entityPresentCommentsRequest struct {
	TriggerID        string              `json:"trigger_id"`
	Comments         []EntityComment     `json:"comments,omitzero"`
	Cursor           string              `json:"cursor,omitempty"`
	CanPostComment   *bool               `json:"can_post_comment,omitempty"`
	DeleteActionID   string              `json:"delete_action_id,omitempty"`
	UserAuthRequired bool                `json:"user_auth_required,omitempty"`
	UserAuthURL      string              `json:"user_auth_url,omitempty"`
	Error            *EntityDetailsError `json:"error,omitempty"`
}

// EntityPresentCommentsOption configures a Work Object comment page.
type EntityPresentCommentsOption func(*entityPresentCommentsRequest)

// EntityPresentCommentsOptionCursor supplies the cursor for the next page.
func EntityPresentCommentsOptionCursor(cursor string) EntityPresentCommentsOption {
	return func(r *entityPresentCommentsRequest) { r.Cursor = cursor }
}

// EntityPresentCommentsOptionCanPostComment controls whether the user can post.
func EntityPresentCommentsOptionCanPostComment(allowed bool) EntityPresentCommentsOption {
	return func(r *entityPresentCommentsRequest) { r.CanPostComment = &allowed }
}

// EntityPresentCommentsOptionDeleteActionID identifies the block action Slack sends for a deletion.
func EntityPresentCommentsOptionDeleteActionID(actionID string) EntityPresentCommentsOption {
	return func(r *entityPresentCommentsRequest) { r.DeleteActionID = actionID }
}

// EntityPresentCommentsOptionUserAuth directs the user to a valid sign-in URL.
func EntityPresentCommentsOptionUserAuth(authURL string) EntityPresentCommentsOption {
	return func(r *entityPresentCommentsRequest) {
		r.UserAuthRequired = true
		r.UserAuthURL = authURL
	}
}

// EntityPresentCommentsOptionError displays an error in the comments tab.
func EntityPresentCommentsOptionError(detail EntityDetailsError) EntityPresentCommentsOption {
	return func(r *entityPresentCommentsRequest) { r.Error = &detail }
}

// EntityPresentComments answers an entity_comments_requested event. Pass an
// empty slice for an empty page, or nil to omit comments for authentication or an error.
//
// Slack API docs: https://docs.slack.dev/reference/methods/entity.presentComments
func (api *Client) EntityPresentComments(triggerID string, comments []EntityComment, options ...EntityPresentCommentsOption) error {
	return api.EntityPresentCommentsContext(context.Background(), triggerID, comments, options...)
}

// EntityPresentCommentsContext presents a page of comments with a custom context.
//
// Slack API docs: https://docs.slack.dev/reference/methods/entity.presentComments
func (api *Client) EntityPresentCommentsContext(ctx context.Context, triggerID string, comments []EntityComment, options ...EntityPresentCommentsOption) error {
	request := entityPresentCommentsRequest{TriggerID: triggerID, Comments: comments}
	for _, option := range options {
		if option != nil {
			option(&request)
		}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	var response SlackResponse
	if err := api.postJSONMethod(ctx, "entity.presentComments", api.token, body, &response); err != nil {
		return err
	}
	return response.Err()
}
