package slackevents

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/slack-go/slack"
)

// eventsMap checks both slackevents.EventsAPIInnerEventMapping and slack.EventMapping
// (RTM). EventsAPI mapping is checked first because both define a "message" type, and
// EventsAPI's MessageEvent is the correct choice for Events API payloads.
func eventsMap(t string) (any, bool) {
	// EventsAPI mapping takes precedence over RTM mapping.
	v, exists := EventsAPIInnerEventMapping[EventsAPIType(t)]
	if exists {
		return v, exists
	}
	v, exists = slack.EventMapping[t]
	return v, exists
}

func parseOuterEvent(rawE json.RawMessage) (EventsAPIEvent, error) {
	e := &EventsAPIEvent{}
	err := json.Unmarshal(rawE, e)
	if err != nil {
		return EventsAPIEvent{
			"",
			"",
			"unmarshalling_error",
			"",
			"",
			false,
			&slack.UnmarshallingErrorEvent{ErrorObj: err},
			EventsAPIInnerEvent{},
		}, err
	}
	if e.Type == CallbackEvent {
		cbEvent := &EventsAPICallbackEvent{}
		err = json.Unmarshal(rawE, cbEvent)
		if err != nil {
			return EventsAPIEvent{
				"",
				"",
				"unmarshalling_error",
				"",
				"",
				false,
				&slack.UnmarshallingErrorEvent{ErrorObj: err},
				EventsAPIInnerEvent{},
			}, err
		}
		return EventsAPIEvent{
			e.Token,
			e.TeamID,
			e.Type,
			e.APIAppID,
			e.EnterpriseID,
			e.IsExtSharedChannel,
			cbEvent,
			EventsAPIInnerEvent{},
		}, nil
	}
	urlVE := &EventsAPIURLVerificationEvent{}
	err = json.Unmarshal(rawE, urlVE)
	if err != nil {
		return EventsAPIEvent{
			"",
			"",
			"unmarshalling_error",
			"",
			"",
			false,
			&slack.UnmarshallingErrorEvent{ErrorObj: err},
			EventsAPIInnerEvent{},
		}, err
	}
	return EventsAPIEvent{
		e.Token,
		e.TeamID,
		e.Type,
		e.APIAppID,
		e.EnterpriseID,
		e.IsExtSharedChannel,
		urlVE,
		EventsAPIInnerEvent{},
	}, nil
}

func parseInnerEvent(e *EventsAPICallbackEvent) (EventsAPIEvent, error) {
	iE := &slack.Event{}
	rawInnerJSON := e.InnerEvent
	var err error
	if rawInnerJSON == nil {
		err = errors.New("event_callback has a missing or null event")
	} else {
		err = json.Unmarshal(*rawInnerJSON, iE)
	}
	if err != nil {
		return EventsAPIEvent{
			e.Token,
			e.TeamID,
			"unmarshalling_error",
			e.APIAppID,
			e.EnterpriseID,
			false,
			&slack.UnmarshallingErrorEvent{ErrorObj: err},
			EventsAPIInnerEvent{},
		}, err
	}
	v, exists := eventsMap(iE.Type)
	if !exists {
		return EventsAPIEvent{
			e.Token,
			e.TeamID,
			iE.Type,
			e.APIAppID,
			e.EnterpriseID,
			false,
			nil,
			EventsAPIInnerEvent{},
		}, fmt.Errorf("inner Event does not exist! %s", iE.Type)
	}
	t := reflect.TypeOf(v)
	recvEvent := reflect.New(t).Interface()
	err = json.Unmarshal(*rawInnerJSON, recvEvent)
	if err != nil {
		return EventsAPIEvent{
			e.Token,
			e.TeamID,
			"unmarshalling_error",
			e.APIAppID,
			e.EnterpriseID,
			false,
			&slack.UnmarshallingErrorEvent{ErrorObj: err},
			EventsAPIInnerEvent{},
		}, err
	}
	return EventsAPIEvent{
		e.Token,
		e.TeamID,
		e.Type,
		e.APIAppID,
		e.EnterpriseID,
		e.IsExtSharedChannel,
		e,
		EventsAPIInnerEvent{iE.Type, recvEvent},
	}, nil
}

type Config struct {
	VerificationToken string
	TokenVerified     bool
}

type Option func(cfg *Config)

type verifier interface {
	Verify(token string) bool
}

func OptionVerifyToken(v verifier) Option {
	return func(cfg *Config) {
		cfg.TokenVerified = v.Verify(cfg.VerificationToken)
	}
}

// OptionNoVerifyToken skips the check of the Slack verification token
func OptionNoVerifyToken() Option {
	return func(cfg *Config) {
		cfg.TokenVerified = true
	}
}

type TokenComparator struct {
	VerificationToken string
}

func (c TokenComparator) Verify(t string) bool {
	return subtle.ConstantTimeCompare([]byte(c.VerificationToken), []byte(t)) == 1
}

// ParseEvent parses the outer and inner parts of an Events API event.
// For a url_verification event, the inner event is empty.
//
// Configure EventsAPIInnerEventMapping and slack.EventMapping sequentially
// before starting event processing. Parsing does not synchronize access to
// these process-wide registries; keep them unchanged while parsing is running.
func ParseEvent(rawEvent json.RawMessage, opts ...Option) (EventsAPIEvent, error) {
	e, err := parseOuterEvent(rawEvent)
	if err != nil {
		return EventsAPIEvent{}, err
	}

	cfg := &Config{}
	cfg.VerificationToken = e.Token
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}

	if !cfg.TokenVerified {
		return EventsAPIEvent{}, errors.New("invalid verification token")
	}

	if e.Type == CallbackEvent {
		cbEvent := e.Data.(*EventsAPICallbackEvent)
		innerEvent, err := parseInnerEvent(cbEvent)
		if err != nil {
			err := fmt.Errorf("EventsAPI Error parsing inner event: %s, %w", innerEvent.Type, err)
			return EventsAPIEvent{
				"",
				"",
				"unmarshalling_error",
				"",
				"",
				false,
				&slack.UnmarshallingErrorEvent{ErrorObj: err},
				EventsAPIInnerEvent{},
			}, err
		}
		return innerEvent, nil
	}

	if e.Type == AppRateLimited {
		appRateLimitedEvent := &EventsAPIAppRateLimited{}
		err = json.Unmarshal(rawEvent, appRateLimitedEvent)
		if err != nil {
			return EventsAPIEvent{
				"",
				"",
				"unmarshalling_error",
				"",
				"",
				false,
				&slack.UnmarshallingErrorEvent{ErrorObj: err},
				EventsAPIInnerEvent{},
			}, err
		}
		return EventsAPIEvent{
			e.Token,
			e.TeamID,
			e.Type,
			e.APIAppID,
			e.EnterpriseID,
			e.IsExtSharedChannel,
			appRateLimitedEvent,
			EventsAPIInnerEvent{},
		}, nil
	}

	urlVerificationEvent := &EventsAPIURLVerificationEvent{}
	err = json.Unmarshal(rawEvent, urlVerificationEvent)
	if err != nil {
		return EventsAPIEvent{
			"",
			"",
			"unmarshalling_error",
			"",
			"",
			false,
			&slack.UnmarshallingErrorEvent{ErrorObj: err},
			EventsAPIInnerEvent{},
		}, err
	}
	return EventsAPIEvent{
		e.Token,
		e.TeamID,
		e.Type,
		e.APIAppID,
		e.EnterpriseID,
		e.IsExtSharedChannel,
		urlVerificationEvent,
		EventsAPIInnerEvent{},
	}, nil
}

// Deprecated: ParseActionEvent cannot parse block_actions payloads and will return an
// unmarshalling error for them. Use [slack.InteractionCallback] with [json.Unmarshal]
// instead, or [slack.InteractionCallbackParse] to parse directly from an HTTP request.
// InteractionCallback handles all interaction types (block_actions, interactive_message,
// view_submission, etc.).
//
// Migration example:
//
//	// Before (broken for block_actions):
//	action, err := slackevents.ParseActionEvent(payload, slackevents.OptionNoVerifyToken())
//
//	// After (handles all interaction types):
//	var ic slack.InteractionCallback
//	err := json.Unmarshal([]byte(payload), &ic)
//	// Use ic.ActionCallback.BlockActions for block actions
//	// Use ic.ActionCallback.AttachmentActions for legacy attachment actions
func ParseActionEvent(payloadString string, opts ...Option) (MessageAction, error) {
	byteString := []byte(payloadString)
	action := MessageAction{}
	err := json.Unmarshal(byteString, &action)
	if err != nil {
		return MessageAction{}, errors.New("MessageAction unmarshalling failed")
	}

	cfg := &Config{}
	cfg.VerificationToken = action.Token
	for _, opt := range opts {
		if opt != nil {
			opt(cfg)
		}
	}

	if !cfg.TokenVerified {
		return MessageAction{}, errors.New("invalid verification token")
	} else {
		return action, nil
	}
}
