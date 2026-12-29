package slackevents

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStarEventsItem(t *testing.T) {
	for _, tt := range []struct {
		name, item string
		want       Item
	}{
		{
			name: "message",
			item: `{"type":"message","channel":"C123","message":{"type":"message","user":"U456","text":"ship it","ts":"1655762568.324229","permalink":"https://example.slack.com/archives/C123/p1655762568324229"},"date_create":1656014995}`,
			want: Item{Type: "message", Channel: "C123", Message: &ItemMessage{Type: "message", User: "U456", Text: "ship it", Timestamp: "1655762568.324229"}},
		},
		{
			name: "file",
			item: `{"type":"file","file":{"id":"F123","name":"plan.pdf","size":2048},"date_create":1656014995}`,
			want: Item{Type: "file", File: &File{ID: "F123", Name: "plan.pdf", Size: 2048}},
		},
		{
			name: "channel",
			item: `{"type":"channel","channel":"C123","date_create":1656014995}`,
			want: Item{Type: "channel", Channel: "C123"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parse := func(eventType string) any {
				event, err := ParseEvent(json.RawMessage(`{"type":"event_callback","event":{"type":"`+eventType+`","user":"U123","item":`+tt.item+`,"event_ts":"1360782804.083113"}}`), OptionNoVerifyToken())
				require.NoError(t, err)
				return event.InnerEvent.Data
			}

			assert.Equal(t, &StarAddedEvent{Type: "star_added", User: "U123", Item: tt.want, EventTS: "1360782804.083113"}, parse("star_added"))
			assert.Equal(t, &StarRemovedEvent{Type: "star_removed", User: "U123", Item: tt.want, EventTS: "1360782804.083113"}, parse("star_removed"))
		})
	}
}
