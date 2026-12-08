package slack

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntityCommentsMetadata(t *testing.T) {
	for _, tt := range []struct{ name, field string }{
		{"unsupported", ""},
		{"no comments", `{"count":0}`},
		{"latest comment", `{"count":2,"latest_timestamp":1741165000}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wire := `{}`
			if tt.field != "" {
				wire = `{"entity_comments":` + tt.field + `}`
			}
			for _, model := range []any{&WorkObjectEntity{}, &EntityDetailsMetadata{}} {
				require.NoError(t, json.Unmarshal([]byte(wire), model))
				encoded, err := json.Marshal(model)
				require.NoError(t, err)
				var fields map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(encoded, &fields))
				if tt.field == "" {
					assert.NotContains(t, fields, "entity_comments", "%T", model)
				} else {
					assert.JSONEq(t, tt.field, string(fields["entity_comments"]), "%T", model)
				}
			}
		})
	}
}

func TestEntityPresentComments(t *testing.T) {
	const parent = `{"id":"parent","timestamp":1741164235,"sender":{"user_id":"U1"},
		"comment":{"blocks":{"type":"rich_text","elements":[{"type":"rich_text_section","elements":[{"type":"text","text":"Question"}]}]}},
		"can_edit":true,"can_delete":true,"can_reply":true,"reply_count":2,
		"reply_users":[{"user_id":"U2"},{"text":"Guest","icon":{"slack_file":{"id":"F1"}}}],
		"latest_reply_ts":1741165000,"last_edit_ts":1741164300,"cursor":"position"}`
	const reply = `{"id":"reply","timestamp":1741165000,"thread_root_id":"parent","url":"https://example.com/reply",
		"can_edit":false,"can_delete":false,"can_reply":false,"reply_count":0,"reply_users":[],
		"sender":{"text":"Guest","caption":"Reviewer","icon":{"url":"https://example.com/icon","alt_text":"Guest avatar"},
			"url":"https://example.com/guest","email":"guest@example.com"},
		"comment":{"value":"An **answer**","format":"markdown"}}`
	for _, tt := range []struct {
		name, comments, want string
		options              []EntityPresentCommentsOption
	}{
		{"parent", "[" + parent + "]", `"comments":[` + parent + `],"cursor":"next","can_post_comment":false,"delete_action_id":"delete"`,
			[]EntityPresentCommentsOption{nil, EntityPresentCommentsOptionCursor("next"), EntityPresentCommentsOptionCanPostComment(false), EntityPresentCommentsOptionDeleteActionID("delete")}},
		{"reply", "[" + reply + "]", `"comments":[` + reply + `]`, nil},
		{"empty list", "[]", `"comments":[]`, nil},
		{"authentication", "", `"user_auth_required":true,"user_auth_url":"https://example.com/auth"`,
			[]EntityPresentCommentsOption{EntityPresentCommentsOptionUserAuth("https://example.com/auth")}},
		{"error", "", `"error":{"status":"custom","custom_message":"Access denied"}`,
			[]EntityPresentCommentsOption{EntityPresentCommentsOptionError(EntityDetailsError{Status: "custom", CustomMessage: "Access denied"})}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var comments []EntityComment
			if tt.comments != "" {
				require.NoError(t, json.Unmarshal([]byte(tt.comments), &comments))
			}
			api := testEntityCommentRequest(t, "entity.presentComments", `{"trigger_id":"trigger",`+tt.want+`}`, `{"ok":true}`)
			require.NoError(t, api.EntityPresentComments("trigger", comments, tt.options...))
		})
	}
}

func TestEntityPresentCommentsError(t *testing.T) {
	api := testEntityCommentRequest(t, "entity.presentComments", `{"trigger_id":"expired","comments":[]}`,
		`{"ok":false,"error":"invalid_trigger_id","response_metadata":{"messages":["Expired trigger"]}}`)
	err := api.EntityPresentCommentsContext(context.Background(), "expired", []EntityComment{})
	var apiErr SlackErrorResponse
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, "invalid_trigger_id", apiErr.Err)
	assert.Equal(t, []string{"Expired trigger"}, apiErr.ResponseMetadata.Messages)
}

func testEntityCommentRequest(t *testing.T, method, want, response string) *Client {
	t.Helper()
	called := false
	t.Cleanup(func() { assert.True(t, called, "expected %s request", method) })
	return New(validToken, OptionHTTPClient(handlerTestClient(func(w http.ResponseWriter, r *http.Request) {
		called = true
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/api/"+method, r.URL.Path)
		assert.Equal(t, "Bearer "+validToken, r.Header.Get("Authorization"))
		assert.Equal(t, "application/json; charset=utf-8", r.Header.Get("Content-Type"))
		body, err := io.ReadAll(r.Body)
		if !assert.NoError(t, err) {
			return
		}
		assert.JSONEq(t, want, string(body))
		_, _ = io.WriteString(w, response)
	})))
}
