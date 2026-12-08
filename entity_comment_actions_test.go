package slack

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntityAcknowledgeCommentAction(t *testing.T) {
	saved := EntityComment{
		ID: "reply", Sender: EntityCommentUser{UserID: "U1"}, Timestamp: 1741165000, ThreadRootID: "parent",
		Comment: EntityCommentContent{Value: "Saved", Format: "markdown"},
	}
	for _, tt := range []struct {
		name, want string
		options    []EntityAcknowledgeCommentActionOption
	}{
		{"post or edit", `{"trigger_id":"trigger","comment":{"id":"reply","sender":{"user_id":"U1"},"timestamp":1741165000,
			"thread_root_id":"parent","comment":{"value":"Saved","format":"markdown"}}}`,
			[]EntityAcknowledgeCommentActionOption{EntityAcknowledgeCommentActionOptionError("stale error"), EntityAcknowledgeCommentActionOptionComment(saved)}},
		{"delete", `{"trigger_id":"trigger"}`, []EntityAcknowledgeCommentActionOption{nil}},
		{"app error", `{"trigger_id":"trigger","error":"Access denied"}`,
			[]EntityAcknowledgeCommentActionOption{EntityAcknowledgeCommentActionOptionComment(saved), EntityAcknowledgeCommentActionOptionError("Access denied")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api := testEntityCommentRequest(t, "entity.acknowledgeCommentAction", tt.want, `{"ok":true}`)
			require.NoError(t, api.EntityAcknowledgeCommentAction("trigger", tt.options...))
		})
	}
}

func TestEntityAcknowledgeCommentActionError(t *testing.T) {
	api := testEntityCommentRequest(t, "entity.acknowledgeCommentAction", `{"trigger_id":"expired"}`,
		`{"ok":false,"error":"invalid_trigger_id","response_metadata":{"messages":["Expired trigger"]}}`)
	err := api.EntityAcknowledgeCommentActionContext(context.Background(), "expired")
	var apiErr SlackErrorResponse
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, "invalid_trigger_id", apiErr.Err)
	assert.Equal(t, []string{"Expired trigger"}, apiErr.ResponseMetadata.Messages)
}

func TestEntityCommentInteraction(t *testing.T) {
	const entity = `"type":"entity_comment","external_ref":{"id":"item-1","type":"item"},"entity_url":"https://example.com/item/1"`
	wantRef := WorkObjectExternalRef{ID: "item-1", Type: "item"}
	const richText = `{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Edited"}]}]}`
	for _, tt := range []struct{ action, commentID string }{{"post", ""}, {"edit", "comment-1"}} {
		t.Run(tt.action, func(t *testing.T) {
			payload := fmt.Sprintf(`{"type":"view_submission","user":{"id":"U1"},"trigger_id":"trigger",
				"view":{%s,"callback_id":"work-object-%s-comment","external_id":%q,
				"state":{"values":{"comment_input_block":{"comment_input_action":{"type":"rich_text_input","rich_text_value":%s}}}}}}`,
				entity, tt.action, tt.commentID, richText)
			var callback InteractionCallback
			require.NoError(t, json.Unmarshal([]byte(payload), &callback))
			assert.Equal(t, "U1", callback.User.ID)
			assert.Equal(t, "trigger", callback.TriggerID)
			assert.Equal(t, VTEntityComment, callback.View.Type)
			assert.Equal(t, "work-object-"+tt.action+"-comment", callback.View.CallbackID)
			assert.Equal(t, tt.commentID, callback.View.ExternalID)
			assert.Equal(t, wantRef, callback.View.ExternalRef)
			assert.Equal(t, "https://example.com/item/1", callback.View.EntityURL)
			require.NotNil(t, callback.View.State)
			action := callback.View.State.Values["comment_input_block"]["comment_input_action"]
			encoded, err := json.Marshal(action.RichTextValue)
			require.NoError(t, err)
			assert.JSONEq(t, richText, string(encoded))
		})
	}
	t.Run("delete", func(t *testing.T) {
		payload := `{"type":"block_actions","user":{"id":"U1"},"trigger_id":"trigger","container":{` + entity + `},
			"actions":[{"action_id":"delete","block_id":"block","value":"comment-1"}]}`
		var callback InteractionCallback
		require.NoError(t, json.Unmarshal([]byte(payload), &callback))
		assert.Equal(t, "U1", callback.User.ID)
		assert.Equal(t, "trigger", callback.TriggerID)
		assert.Equal(t, "entity_comment", callback.Container.Type)
		assert.Equal(t, wantRef, callback.Container.ExternalRef)
		assert.Equal(t, "https://example.com/item/1", callback.Container.EntityURL)
		require.Len(t, callback.ActionCallback.BlockActions, 1)
		action := callback.ActionCallback.BlockActions[0]
		assert.Equal(t, "delete", action.ActionID)
		assert.Equal(t, "comment-1", action.Value)

		var other InteractionCallback
		require.NoError(t, json.Unmarshal([]byte(payload), &other))
		if other.Container != callback.Container {
			t.Error("identical delete callbacks decoded to unequal containers")
		}
	})
}

func TestEntityCommentIdentityOmitted(t *testing.T) {
	for _, v := range []any{View{Type: VTModal}, Container{Type: "message"}} {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(data, &fields))
		assert.NotContains(t, fields, "external_ref", "%T", v)
		assert.NotContains(t, fields, "entity_url", "%T", v)
	}
}
