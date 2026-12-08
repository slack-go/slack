package slackevents

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEntityCommentsRequested(t *testing.T) {
	const fields = `"type":"entity_comments_requested","user":"U1","trigger_id":"trigger","event_ts":"1723500000.000001",
		"external_ref":{"id":"item-1","type":"item"},"entity_url":"https://example.com/item/1",
		"link":{"url":"https://example.com/item/1","domain":"example.com"},"limit":20`
	for _, tt := range []struct{ name, extra string }{
		{"first page", ""},
		{"thread replies", `,"cursor":"next-page","thread_root_id":"parent"`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			payload := "{" + fields + tt.extra + "}"
			event, err := ParseEvent(json.RawMessage(`{"type":"event_callback","event":`+payload+`}`), OptionNoVerifyToken())
			require.NoError(t, err)
			require.IsType(t, &EntityCommentsRequestedEvent{}, event.InnerEvent.Data)
			got, err := json.Marshal(event.InnerEvent.Data)
			require.NoError(t, err)
			assert.JSONEq(t, payload, string(got))
		})
	}
}
