package slackevents

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
)

func TestParseEventRejectsMalformedInnerEvent(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
	}{
		{name: "missing", body: `{"type":"event_callback"}`},
		{name: "null", body: `{"type":"event_callback","event":null}`},
		{name: "empty object", body: `{"type":"event_callback","event":{}}`},
		{name: "array", body: `{"type":"event_callback","event":[]}`},
		{name: "string", body: `{"type":"event_callback","event":"invalid"}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var event EventsAPIEvent
			var err error
			require.NotPanics(t, func() {
				event, err = ParseEvent(json.RawMessage(test.body), OptionNoVerifyToken())
			})
			require.Error(t, err)
			require.Equal(t, "unmarshalling_error", event.Type)
			unmarshalError, ok := event.Data.(*slack.UnmarshallingErrorEvent)
			require.True(t, ok, "expected *slack.UnmarshallingErrorEvent, got %T", event.Data)
			require.Equal(t, err, unmarshalError.ErrorObj)
		})
	}
}

func TestParseEventPreservesInnerJSONError(t *testing.T) {
	event, err := ParseEvent(json.RawMessage(`{"type":"event_callback","event":{"type":"app_mention","user":123}}`), OptionNoVerifyToken())
	require.Error(t, err)
	var typeError *json.UnmarshalTypeError
	require.ErrorAs(t, err, &typeError)
	require.Equal(t, "user", typeError.Field)
	unmarshalError, ok := event.Data.(*slack.UnmarshallingErrorEvent)
	require.True(t, ok)
	require.ErrorAs(t, unmarshalError.ErrorObj, &typeError)
}

func TestParseEventManagedAppDeleted(t *testing.T) {
	payload := `{"token":"XXYYZZ","team_id":"T123ACB456","api_app_id":"A11111111","event":{"type":"managed_app_deleted","app_id":"A12345678","event_ts":"1757550000.000100"},"type":"event_callback","event_id":"Ev0123ABC456","event_time":1757550000}`
	event, err := ParseEvent(json.RawMessage(payload), OptionNoVerifyToken())
	require.NoError(t, err)
	inner, ok := event.InnerEvent.Data.(*ManagedAppDeletedEvent)
	require.True(t, ok, "expected *ManagedAppDeletedEvent, got %T", event.InnerEvent.Data)
	require.Equal(t, "managed_app_deleted", inner.Type)
	require.Equal(t, "A12345678", inner.AppID)
	require.Equal(t, "1757550000.000100", inner.EventTimestamp)
}

func TestParseEventUserGuestStatusChanged(t *testing.T) {
	payload := `{"token":"XXYYZZ","team_id":"T123ACB456","api_app_id":"A11111111","event":{"type":"user_guest_status_changed","user":{"id":"U12345678","team_id":"T123ACB456","name":"guest","is_restricted":true,"is_ultra_restricted":false},"cache_ts":1757550000,"event_ts":"1757550000.000100"},"type":"event_callback","event_id":"Ev0123ABC456","event_time":1757550000}`
	event, err := ParseEvent(json.RawMessage(payload), OptionNoVerifyToken())
	require.NoError(t, err)
	inner, ok := event.InnerEvent.Data.(*UserGuestStatusChangedEvent)
	require.True(t, ok, "expected *UserGuestStatusChangedEvent, got %T", event.InnerEvent.Data)
	require.Equal(t, "user_guest_status_changed", inner.Type)
	require.NotNil(t, inner.User)
	require.Equal(t, "U12345678", inner.User.ID)
	require.True(t, inner.User.IsRestricted)
	require.Equal(t, int64(1757550000), inner.CacheTS)
	require.Equal(t, "1757550000.000100", inner.EventTimestamp)
}

func TestParserOuterCallBackEvent(t *testing.T) {
	eventsAPIRawCallbackEvent := `
    {
        "token": "XXYYZZ",
        "team_id": "TXXXXXXXX",
        "api_app_id": "AXXXXXXXXX",
        "event": {
            "type": "app_mention",
            "event_ts": "1234567890.123456",
            "user": "UXXXXXXX1"
        },
        "type": "event_callback",
        "authed_users": [ "UXXXXXXX1" ],
        "event_id": "Ev08MFMKH6",
        "event_time": 1234567890
        }
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}
	switch ev := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
		}
	case *slack.UnmarshallingErrorEvent:
		{
			fmt.Println("Unmarshalling Error!")
			fmt.Println(ev)
			t.Fail()
		}
	default:
		{
			fmt.Println(ev)
			t.Fail()
		}
	}
}

func TestParseURLVerificationEvent(t *testing.T) {
	urlVerificationEvent := `
		{
			"token": "fake-token",
			"challenge": "aljdsflaji3jj",
			"type": "url_verification"
		}
	`
	msg, e := ParseEvent(json.RawMessage(urlVerificationEvent), OptionVerifyToken(&TokenComparator{"fake-token"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}
	switch ev := msg.Data.(type) {
	case *EventsAPIURLVerificationEvent:
		{
		}
	default:
		{
			fmt.Println(ev)
			t.Fail()
		}
	}
}

func TestParseAppRateLimitedEvent(t *testing.T) {
	event := `
		{
			"token": "fake-token",
			"team_id": "T123ABC456",
			"minute_rate_limited": 1518467820,
			"api_app_id": "A123ABC456",
			"type": "app_rate_limited"
		}
	`
	msg, e := ParseEvent(json.RawMessage(event), OptionVerifyToken(&TokenComparator{"fake-token"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}
	switch ev := msg.Data.(type) {
	case *EventsAPIAppRateLimited:
		{
		}
	default:
		{
			fmt.Println(ev)
			t.Fail()
		}
	}
}

func TestThatOuterCallbackEventHasInnerEvent(t *testing.T) {
	eventsAPIRawCallbackEvent := `
			{
				"token": "XXYYZZ",
				"team_id": "TXXXXXXXX",
				"api_app_id": "AXXXXXXXXX",
				"event": {
								"type": "app_mention",
								"event_ts": "1234567890.123456",
								"user": "UXXXXXXX1"
				},
				"type": "event_callback",
				"authed_users": [ "UXXXXXXX1" ],
				"event_id": "Ev08MFMKH6",
				"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}
	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *AppMentionEvent:
				{
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventExposesIsExtSharedChannel(t *testing.T) {
	// is_ext_shared_channel lives on the outer event_callback wrapper. Verify
	// that it survives all the way through ParseEvent for a callback event that
	// carries an inner event (the common case), not just on the outer parse.
	eventsAPIRawCallbackEvent := `
			{
				"token": "XXYYZZ",
				"team_id": "TXXXXXXXX",
				"api_app_id": "AXXXXXXXXX",
				"event": {
								"type": "app_mention",
								"event_ts": "1234567890.123456",
								"user": "UXXXXXXX1"
				},
				"type": "event_callback",
				"event_id": "Ev08MFMKH6",
				"event_time": 1234567890,
				"is_ext_shared_channel": true
		}
	`
	msg, err := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if err != nil {
		t.Fatal(err)
	}
	if !msg.IsExtSharedChannel {
		t.Fatalf("expected IsExtSharedChannel to be true, got false")
	}
}

func TestBadTokenVerification(t *testing.T) {
	urlVerificationEvent := `
		{
			"token": "fake-token",
			"challenge": "aljdsflaji3jj",
			"type": "url_verification"
		}
	`
	_, e := ParseEvent(json.RawMessage(urlVerificationEvent), OptionVerifyToken(TokenComparator{"real-token"}))
	if e == nil {
		t.Fail()
	}
}

func TestNoTokenVerification(t *testing.T) {
	urlVerificationEvent := `
		{
			"token": "fake-token",
			"challenge": "aljdsflaji3jj",
			"type": "url_verification"
		}
	`
	_, e := ParseEvent(json.RawMessage(urlVerificationEvent), OptionNoVerifyToken())
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}
}

func TestParseEventAPIAppMentionWithAssistantThread(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "app_mention",
				"event_ts": "1234567890.123456",
				"user": "UXXXXXXX1",
				"text": "<@U0LAN0Z89> help me with something",
				"ts": "1515449522.000016",
				"channel": "C0LAN2Q65",
				"assistant_thread": {
					"action_token": "1234567.abcdefg"
				}
			},
			"type": "event_callback",
			"authed_users": [ "UXXXXXXX1" ],
			"event_id": "Ev08MFMKH6",
			"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}

	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *AppMentionEvent:
				{
					if innerEvent.AssistantThread == nil {
						t.Error("Expected AssistantThread to be non-nil")
					}
					if innerEvent.AssistantThread.ActionToken != "1234567.abcdefg" {
						t.Errorf("Expected ActionToken to be '1234567.abcdefg', got %s", innerEvent.AssistantThread.ActionToken)
					}
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventAPIAppMentionWithActionToken(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "app_mention",
				"event_ts": "1234567890.123456",
				"user": "UXXXXXXX1",
				"text": "<@U0LAN0Z89> search slack",
				"ts": "1515449522.000016",
				"channel": "C0LAN2Q65",
				"action_token": "1234567.top-level"
			},
			"type": "event_callback",
			"authed_users": [ "UXXXXXXX1" ],
			"event_id": "Ev08MFMKH6",
			"event_time": 1234567890
		}
	`
	msg, err := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if err != nil {
		t.Fatal(err)
	}

	innerEvent, ok := msg.InnerEvent.Data.(*AppMentionEvent)
	if !ok {
		t.Fatalf("Expected *AppMentionEvent, got %T", msg.InnerEvent.Data)
	}
	if innerEvent.ActionToken != "1234567.top-level" {
		t.Errorf("Expected ActionToken to be '1234567.top-level', got %s", innerEvent.ActionToken)
	}
}

func TestParseEventAPIMessageIMWithAssistantThread(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "message",
				"channel": "D024BE91L",
				"user": "U2147483697",
				"text": "Hello, I need help with something.",
				"ts": "1355517523.000005",
				"event_ts": "1355517523.000005",
				"channel_type": "im",
				"assistant_thread": {
					"action_token": "9876543.hijklmnop"
				}
			},
			"type": "event_callback",
			"authed_users": [ "U2147483697" ],
			"event_id": "Ev08MFMKH7",
			"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}

	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *MessageEvent:
				{
					if innerEvent.AssistantThread == nil {
						t.Error("Expected AssistantThread to be non-nil")
					}
					if innerEvent.AssistantThread.ActionToken != "9876543.hijklmnop" {
						t.Errorf("Expected ActionToken to be '9876543.hijklmnop', got %s", innerEvent.AssistantThread.ActionToken)
					}
					if innerEvent.ChannelType != "im" {
						t.Errorf("Expected ChannelType to be 'im', got %s", innerEvent.ChannelType)
					}
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventAPIMessageIMWithActionToken(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "message",
				"channel": "D024BE91L",
				"user": "U2147483697",
				"text": "Search slack",
				"ts": "1355517523.000005",
				"event_ts": "1355517523.000005",
				"channel_type": "im",
				"action_token": "9876543.top-level"
			},
			"type": "event_callback",
			"authed_users": [ "U2147483697" ],
			"event_id": "Ev08MFMKH7",
			"event_time": 1234567890
		}
	`
	msg, err := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if err != nil {
		t.Fatal(err)
	}

	innerEvent, ok := msg.InnerEvent.Data.(*MessageEvent)
	if !ok {
		t.Fatalf("Expected *MessageEvent, got %T", msg.InnerEvent.Data)
	}
	if innerEvent.ActionToken != "9876543.top-level" {
		t.Errorf("Expected ActionToken to be '9876543.top-level', got %s", innerEvent.ActionToken)
	}
}

func TestParseEventAPIMessageChannelWithAssistantThread(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "message",
				"channel": "C024BE91L",
				"user": "U2147483697",
				"text": "Hello everyone, I need help with something.",
				"ts": "1355517523.000005",
				"event_ts": "1355517523.000005",
				"channel_type": "channel",
				"assistant_thread": {
					"action_token": "abcd1234.qwerty"
				}
			},
			"type": "event_callback",
			"authed_users": [ "U2147483697" ],
			"event_id": "Ev08MFMKH8",
			"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}

	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *MessageEvent:
				{
					if innerEvent.AssistantThread == nil {
						t.Error("Expected AssistantThread to be non-nil")
					}
					if innerEvent.AssistantThread.ActionToken != "abcd1234.qwerty" {
						t.Errorf("Expected ActionToken to be 'abcd1234.qwerty', got %s", innerEvent.AssistantThread.ActionToken)
					}
					if innerEvent.ChannelType != "channel" {
						t.Errorf("Expected ChannelType to be 'channel', got %s", innerEvent.ChannelType)
					}
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventAPIMessageMPIMWithAssistantThread(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "message",
				"channel": "G024BE91L",
				"user": "U2147483697",
				"text": "Hey team, I need some assistance.",
				"ts": "1355517523.000005",
				"event_ts": "1355517523.000005",
				"channel_type": "mpim",
				"assistant_thread": {
					"action_token": "xyz789.multiparty"
				}
			},
			"type": "event_callback",
			"authed_users": [ "U2147483697" ],
			"event_id": "Ev08MFMKH9",
			"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}

	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *MessageEvent:
				{
					if innerEvent.AssistantThread == nil {
						t.Error("Expected AssistantThread to be non-nil")
					}
					if innerEvent.AssistantThread.ActionToken != "xyz789.multiparty" {
						t.Errorf("Expected ActionToken to be 'xyz789.multiparty', got %s", innerEvent.AssistantThread.ActionToken)
					}
					if !innerEvent.IsMpIM() {
						t.Errorf("Expected ChannelType to be 'mpim', got %s", innerEvent.ChannelType)
					}
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventAPIMessageGroupWithAssistantThread(t *testing.T) {
	eventsAPIRawCallbackEvent := `
		{
			"token": "XXYYZZ",
			"team_id": "TXXXXXXXX",
			"api_app_id": "AXXXXXXXXX",
			"event": {
				"type": "message",
				"channel": "G124BE91L",
				"user": "U2147483697",
				"text": "Private group message with assistant request.",
				"ts": "1355517523.000005",
				"event_ts": "1355517523.000005",
				"channel_type": "group",
				"assistant_thread": {
					"action_token": "group123.private"
				}
			},
			"type": "event_callback",
			"authed_users": [ "U2147483697" ],
			"event_id": "Ev08MFMK10",
			"event_time": 1234567890
		}
	`
	msg, e := ParseEvent(json.RawMessage(eventsAPIRawCallbackEvent), OptionVerifyToken(&TokenComparator{"XXYYZZ"}))
	if e != nil {
		fmt.Println(e)
		t.Fail()
	}

	switch outerEvent := msg.Data.(type) {
	case *EventsAPICallbackEvent:
		{
			switch innerEvent := msg.InnerEvent.Data.(type) {
			case *MessageEvent:
				{
					if innerEvent.AssistantThread == nil {
						t.Error("Expected AssistantThread to be non-nil")
					}
					if innerEvent.AssistantThread.ActionToken != "group123.private" {
						t.Errorf("Expected ActionToken to be 'group123.private', got %s", innerEvent.AssistantThread.ActionToken)
					}
					if innerEvent.ChannelType != "group" {
						t.Errorf("Expected ChannelType to be 'group', got %s", innerEvent.ChannelType)
					}
				}
			default:
				fmt.Println(innerEvent)
				t.Fail()
			}
		}
	default:
		{
			fmt.Println(outerEvent)
			t.Fail()
		}
	}
}

func TestParseEventIgnoresNilOption(t *testing.T) {
	// A nil option must be skipped rather than called, the same way the other
	// option-taking functions in this module skip it.
	payload := json.RawMessage(`{"type":"event_callback","token":"x","event":{"type":"app_mention"}}`)

	event, err := ParseEvent(payload, nil, OptionNoVerifyToken())
	require.NoError(t, err)
	require.NotEmpty(t, event.Type)

	_, err = ParseEvent(payload, nil)
	require.EqualError(t, err, "invalid verification token")
}

func TestParseActionEventIgnoresNilOption(t *testing.T) {
	_, err := ParseActionEvent(`{"type":"interactive_message","token":"x"}`, nil)
	require.EqualError(t, err, "invalid verification token")
}
