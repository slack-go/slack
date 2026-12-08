package slack

import (
	"context"
	"encoding/json"
)

type entityAcknowledgeCommentActionRequest struct {
	TriggerID string         `json:"trigger_id"`
	Comment   *EntityComment `json:"comment,omitempty"`
	Error     string         `json:"error,omitempty"`
}

// EntityAcknowledgeCommentActionOption sets the outcome of a comment action.
// If several outcomes are supplied, the last one wins.
type EntityAcknowledgeCommentActionOption func(*entityAcknowledgeCommentActionRequest)

// EntityAcknowledgeCommentActionOptionComment returns the saved comment after a post or edit.
func EntityAcknowledgeCommentActionOptionComment(comment EntityComment) EntityAcknowledgeCommentActionOption {
	return func(r *entityAcknowledgeCommentActionRequest) {
		r.Comment = &comment
		r.Error = ""
	}
}

// EntityAcknowledgeCommentActionOptionError reports why the app could not apply the change.
func EntityAcknowledgeCommentActionOptionError(message string) EntityAcknowledgeCommentActionOption {
	return func(r *entityAcknowledgeCommentActionRequest) {
		r.Comment = nil
		r.Error = message
	}
}

// EntityAcknowledgeCommentAction confirms a Work Object comment mutation. Use
// the interaction's trigger ID alone to acknowledge a successful deletion.
//
// Slack API docs: https://docs.slack.dev/reference/methods/entity.acknowledgeCommentAction
func (api *Client) EntityAcknowledgeCommentAction(triggerID string, options ...EntityAcknowledgeCommentActionOption) error {
	return api.EntityAcknowledgeCommentActionContext(context.Background(), triggerID, options...)
}

// EntityAcknowledgeCommentActionContext confirms a comment mutation with a custom context.
//
// Slack API docs: https://docs.slack.dev/reference/methods/entity.acknowledgeCommentAction
func (api *Client) EntityAcknowledgeCommentActionContext(ctx context.Context, triggerID string, options ...EntityAcknowledgeCommentActionOption) error {
	request := entityAcknowledgeCommentActionRequest{TriggerID: triggerID}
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
	if err := api.postJSONMethod(ctx, "entity.acknowledgeCommentAction", api.token, body, &response); err != nil {
		return err
	}
	return response.Err()
}
