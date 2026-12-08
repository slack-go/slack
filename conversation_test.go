package slack

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Channel
var simpleChannel = `{
    "id": "C024BE91L",
    "name": "fun",
    "is_channel": true,
    "created": 1360782804,
    "creator": "U024BE7LH",
    "is_archived": false,
    "is_general": false,
    "members": [
        "U024BE7LH"
    ],
    "topic": {
        "value": "Fun times",
        "creator": "U024BE7LV",
        "last_set": 1369677212
    },
    "purpose": {
        "value": "This channel is for fun",
        "creator": "U024BE7LH",
        "last_set": 1360782804
    },
    "is_member": true,
    "last_read": "1401383885.000061",
    "unread_count": 0,
    "unread_count_display": 0
}`

func unmarshalChannel(j string) (*Channel, error) {
	channel := &Channel{}
	if err := json.Unmarshal([]byte(j), &channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func TestSimpleChannel(t *testing.T) {
	channel, err := unmarshalChannel(simpleChannel)
	require.NoError(t, err)
	assertSimpleChannel(t, channel)
}

func assertSimpleChannel(t *testing.T, channel *Channel) {
	t.Helper()

	require.NotNil(t, channel)
	assert.Equal(t, "C024BE91L", channel.ID)
	assert.Equal(t, "fun", channel.Name)
	assert.True(t, channel.IsChannel)
	assert.Equal(t, JSONTime(1360782804), channel.Created)
	assert.Equal(t, "U024BE7LH", channel.Creator)
	assert.False(t, channel.IsArchived)
	assert.False(t, channel.IsGeneral)
	assert.True(t, channel.IsMember)
	assert.Equal(t, "1401383885.000061", channel.LastRead)
	assert.Equal(t, 0, channel.UnreadCount)
	assert.Equal(t, 0, channel.UnreadCountDisplay)
}

func TestCreateSimpleChannel(t *testing.T) {
	channel := &Channel{}
	channel.ID = "C024BE91L"
	channel.Name = "fun"
	channel.IsChannel = true
	channel.Created = JSONTime(1360782804)
	channel.Creator = "U024BE7LH"
	channel.IsArchived = false
	channel.IsGeneral = false
	channel.IsMember = true
	channel.LastRead = "1401383885.000061"
	channel.UnreadCount = 0
	channel.UnreadCountDisplay = 0
	assertSimpleChannel(t, channel)
}

// Shared Channel
var sharedChannel = `{
	"id": "C024BE91L",
	"name": "fun",
	"is_channel": true,
	"created": 1360782804,
	"creator": "U024BE7LH",
	"is_archived": false,
	"is_general": false,
	"members": [
			"U024BE7LH"
	],
	"is_shared": true,
	"context_team_id": "T1ABCD2E12",
	"is_ext_shared": true,
	"shared_team_ids": [
			"T07XY8FPJ5C"
	],
	"internal_team_ids": [],
	"connected_team_ids": [
			"T07XY8FPJ5C",
			"T1ABCD2E12"
	],
	"connected_limited_team_ids": [],
	"pending_connected_team_ids": [],
	"conversation_host_id": "T07XY8FPJ5C",
	"topic": {
			"value": "Fun times",
			"creator": "U024BE7LV",
			"last_set": 1369677212
	},
	"purpose": {
			"value": "This channel is for fun",
			"creator": "U024BE7LH",
			"last_set": 1360782804
	},
	"is_member": true,
	"last_read": "1401383885.000061",
	"unread_count": 0,
	"unread_count_display": 0
}`

func unmarshalSharedChannel(j string) (*Channel, error) {
	channel := &Channel{}
	if err := json.Unmarshal([]byte(j), &channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func TestSharedChannel(t *testing.T) {
	channel, err := unmarshalSharedChannel(sharedChannel)
	require.NoError(t, err)
	assertSharedChannel(t, channel)
}

func assertSharedChannel(t *testing.T, channel *Channel) {
	t.Helper()

	assertSimpleChannel(t, channel)
	assert.True(t, channel.IsShared)
	assert.True(t, channel.IsExtShared)
	assert.Equal(t, "T1ABCD2E12", channel.ContextTeamID)
	assert.Equal(t, "T07XY8FPJ5C", channel.ConversationHostID)
	if !reflect.DeepEqual([]string{"T07XY8FPJ5C"}, channel.SharedTeamIDs) {
		t.Fatal(ErrIncorrectResponse)
	}
	if !reflect.DeepEqual([]string{"T07XY8FPJ5C", "T1ABCD2E12"}, channel.ConnectedTeamIDs) {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestCreateSharedChannel(t *testing.T) {
	channel := &Channel{}
	channel.ID = "C024BE91L"
	channel.Name = "fun"
	channel.IsChannel = true
	channel.Created = JSONTime(1360782804)
	channel.Creator = "U024BE7LH"
	channel.IsArchived = false
	channel.IsGeneral = false
	channel.IsMember = true
	channel.LastRead = "1401383885.000061"
	channel.UnreadCount = 0
	channel.UnreadCountDisplay = 0
	channel.IsShared = true
	channel.IsExtShared = true
	channel.ContextTeamID = "T1ABCD2E12"
	channel.ConversationHostID = "T07XY8FPJ5C"
	channel.SharedTeamIDs = []string{"T07XY8FPJ5C"}
	channel.ConnectedTeamIDs = []string{"T07XY8FPJ5C", "T1ABCD2E12"}
	assertSharedChannel(t, channel)
}

// Group
var simpleGroup = `{
    "id": "G024BE91L",
    "name": "secretplans",
    "is_group": true,
    "created": 1360782804,
    "creator": "U024BE7LH",
    "is_archived": false,
    "members": [
        "U024BE7LH"
    ],
    "topic": {
        "value": "Secret plans on hold",
        "creator": "U024BE7LV",
        "last_set": 1369677212
    },
    "purpose": {
        "value": "Discuss secret plans that no-one else should know",
        "creator": "U024BE7LH",
        "last_set": 1360782804
    },
    "last_read": "1401383885.000061",
    "unread_count": 0,
    "unread_count_display": 0
}`

func unmarshalGroup(j string) (*Group, error) {
	group := &Group{}
	if err := json.Unmarshal([]byte(j), &group); err != nil {
		return nil, err
	}
	return group, nil
}

func TestSimpleGroup(t *testing.T) {
	group, err := unmarshalGroup(simpleGroup)
	require.NoError(t, err)
	assertSimpleGroup(t, group)
}

func assertSimpleGroup(t *testing.T, group *Group) {
	t.Helper()

	require.NotNil(t, group)
	assert.Equal(t, "G024BE91L", group.ID)
	assert.Equal(t, "secretplans", group.Name)
	assert.True(t, group.IsGroup)
	assert.Equal(t, JSONTime(1360782804), group.Created)
	assert.Equal(t, "U024BE7LH", group.Creator)
	assert.False(t, group.IsArchived)
	assert.Equal(t, "1401383885.000061", group.LastRead)
	assert.Equal(t, 0, group.UnreadCount)
	assert.Equal(t, 0, group.UnreadCountDisplay)
}

func TestCreateSimpleGroup(t *testing.T) {
	group := &Group{}
	group.ID = "G024BE91L"
	group.Name = "secretplans"
	group.IsGroup = true
	group.Created = JSONTime(1360782804)
	group.Creator = "U024BE7LH"
	group.IsArchived = false
	group.LastRead = "1401383885.000061"
	group.UnreadCount = 0
	group.UnreadCountDisplay = 0
	assertSimpleGroup(t, group)
}

// Channel with Canvas
var channelWithCanvas = `{
    "id": "C024BE91L",
    "name": "fun",
    "is_channel": true,
    "created": 1360782804,
    "creator": "U024BE7LH",
    "is_archived": false,
    "is_general": false,
    "members": [
        "U024BE7LH"
    ],
    "topic": {
        "value": "Fun times",
        "creator": "U024BE7LV",
        "last_set": 1369677212
    },
    "purpose": {
        "value": "This channel is for fun",
        "creator": "U024BE7LH",
        "last_set": 1360782804
    },
    "is_member": true,
    "last_read": "1401383885.000061",
    "unread_count": 0,
    "unread_count_display": 0,
	"properties": {
        "canvas": {
            "file_id": "F05RQ01LJU0",
            "is_empty": true,
            "quip_thread_id": "XFB9AAlvIyJ"
        }
    }
}`

func unmarshalChannelWithCanvas(j string) (*Channel, error) {
	channel := &Channel{}
	if err := json.Unmarshal([]byte(j), &channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func TestChannelWithCanvas(t *testing.T) {
	channel, err := unmarshalChannelWithCanvas(channelWithCanvas)
	require.NoError(t, err)
	assertChannelWithCanvas(t, channel)
}

func assertChannelWithCanvas(t *testing.T, channel *Channel) {
	t.Helper()

	assertSimpleChannel(t, channel)
	require.NotNil(t, channel.Properties)
	assert.Equal(t, "F05RQ01LJU0", channel.Properties.Canvas.FileId)
	assert.True(t, channel.Properties.Canvas.IsEmpty)
	assert.Equal(t, "XFB9AAlvIyJ", channel.Properties.Canvas.QuipThreadId)
}

func TestCreateChannelWithCanvas(t *testing.T) {
	channel := &Channel{}
	channel.ID = "C024BE91L"
	channel.Name = "fun"
	channel.IsChannel = true
	channel.Created = JSONTime(1360782804)
	channel.Creator = "U024BE7LH"
	channel.IsArchived = false
	channel.IsGeneral = false
	channel.IsMember = true
	channel.LastRead = "1401383885.000061"
	channel.UnreadCount = 0
	channel.UnreadCountDisplay = 0
	channel.Properties = &Properties{
		Canvas: Canvas{
			FileId:       "F05RQ01LJU0",
			IsEmpty:      true,
			QuipThreadId: "XFB9AAlvIyJ",
		},
	}
	assertChannelWithCanvas(t, channel)
}

// Channel with RecordChannel
var channelWithRecordChannel = `{
    "id": "C024BE91L",
    "name": "fun",
    "is_channel": true,
    "created": 1360782804,
    "creator": "U024BE7LH",
    "is_archived": false,
    "is_general": false,
    "members": [
        "U024BE7LH"
    ],
    "topic": {
        "value": "Fun times",
        "creator": "U024BE7LV",
        "last_set": 1369677212
    },
    "purpose": {
        "value": "This channel is for fun",
        "creator": "U024BE7LH",
        "last_set": 1360782804
    },
    "is_member": true,
    "last_read": "1401383885.000061",
    "unread_count": 0,
    "unread_count_display": 0,
	"properties": {
        "record_channel": {
            "record_id": "S:00D0000000000000EAU:0010000000000000AA2",
            "record_type": "Account",
            "record_label": "Account",
            "record_label_plural": "Accounts"
        }
    }
}`

func unmarshalChannelWithRecordChannel(j string) (*Channel, error) {
	channel := &Channel{}
	if err := json.Unmarshal([]byte(j), &channel); err != nil {
		return nil, err
	}
	return channel, nil
}

func TestChannelWithRecordChannel(t *testing.T) {
	channel, err := unmarshalChannelWithRecordChannel(channelWithRecordChannel)
	require.NoError(t, err)
	assertChannelWithRecordChannel(t, channel)
}

func assertChannelWithRecordChannel(t *testing.T, channel *Channel) {
	t.Helper()

	assertSimpleChannel(t, channel)
	require.NotNil(t, channel.Properties)
	assert.Equal(t, "S:00D0000000000000EAU:0010000000000000AA2", channel.Properties.RecordChannel.RecordID)
	assert.Equal(t, "Account", channel.Properties.RecordChannel.RecordType)
	assert.Equal(t, "Account", channel.Properties.RecordChannel.RecordLabel)
	assert.Equal(t, "Accounts", channel.Properties.RecordChannel.RecordLabelPlural)
}

func TestCreateChannelWithRecordChannel(t *testing.T) {
	channel := &Channel{}
	channel.ID = "C024BE91L"
	channel.Name = "fun"
	channel.IsChannel = true
	channel.Created = JSONTime(1360782804)
	channel.Creator = "U024BE7LH"
	channel.IsArchived = false
	channel.IsGeneral = false
	channel.IsMember = true
	channel.LastRead = "1401383885.000061"
	channel.UnreadCount = 0
	channel.UnreadCountDisplay = 0
	channel.Properties = &Properties{
		RecordChannel: RecordChannel{
			RecordID:          "S:00D0000000000000EAU:0010000000000000AA2",
			RecordType:        "Account",
			RecordLabel:       "Account",
			RecordLabelPlural: "Accounts",
		},
	}
	assertChannelWithRecordChannel(t, channel)
}

// IM
var simpleIM = `{
    "id": "D024BFF1M",
    "is_im": true,
    "user": "U024BE7LH",
    "created": 1360782804,
    "is_user_deleted": false,
    "is_open": true,
    "last_read": "1401383885.000061",
    "unread_count": 0,
    "unread_count_display": 0
}`

func unmarshalIM(j string) (*Conversation, error) {
	im := &Conversation{}
	if err := json.Unmarshal([]byte(j), &im); err != nil {
		return nil, err
	}
	return im, nil
}

func TestSimpleIM(t *testing.T) {
	im, err := unmarshalIM(simpleIM)
	require.NoError(t, err)
	assertSimpleIM(t, im)
}

func assertSimpleIM(t *testing.T, im *Conversation) {
	t.Helper()

	require.NotNil(t, im)
	assert.Equal(t, "D024BFF1M", im.ID)
	assert.True(t, im.IsIM)
	assert.Equal(t, "U024BE7LH", im.User)
	assert.Equal(t, JSONTime(1360782804), im.Created)
	assert.False(t, im.IsUserDeleted)
	assert.True(t, im.IsOpen)
	assert.Equal(t, "1401383885.000061", im.LastRead)
	assert.Equal(t, 0, im.UnreadCount)
	assert.Equal(t, 0, im.UnreadCountDisplay)
}

func TestCreateSimpleIM(t *testing.T) {
	im := &Conversation{}
	im.ID = "D024BFF1M"
	im.IsIM = true
	im.User = "U024BE7LH"
	im.Created = JSONTime(1360782804)
	im.IsUserDeleted = false
	im.IsOpen = true
	im.LastRead = "1401383885.000061"
	im.UnreadCount = 0
	im.UnreadCountDisplay = 0
	assertSimpleIM(t, im)
}

func getTestMembers() []string {
	return []string{"test"}
}

func getUsersInConversation(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		Members []string `json:"members"`
	}{
		SlackResponse: SlackResponse{Ok: true},
		Members:       getTestMembers(),
	})
	rw.Write(response)
}

func TestGetUsersInConversation(t *testing.T) {
	http.HandleFunc("/conversations.members", getUsersInConversation)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	params := GetUsersInConversationParameters{
		ChannelID: "CXXXXXXXX",
	}

	expectedMembers := getTestMembers()

	members, _, err := api.GetUsersInConversation(&params)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if !reflect.DeepEqual(expectedMembers, members) {
		t.Fatal(ErrIncorrectResponse)
	}
}

func TestArchiveConversation(t *testing.T) {
	http.HandleFunc("/conversations.archive", okJSONHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	err := api.ArchiveConversation("CXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func TestUnArchiveConversation(t *testing.T) {
	http.HandleFunc("/conversations.unarchive", okJSONHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	err := api.UnArchiveConversation("CXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func getTestChannel() *Channel {
	return &Channel{
		GroupConversation: GroupConversation{
			Topic: Topic{
				Value: "response topic",
			},
			Purpose: Purpose{
				Value: "response purpose",
			},
		}}
}

func okChannelJsonHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		Channel *Channel `json:"channel"`
	}{
		SlackResponse: SlackResponse{Ok: true},
		Channel:       getTestChannel(),
	})
	rw.Write(response)
}

func okInviteSharedJsonHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		InviteID              string `json:"invite_id"`
		IsLegacySharedChannel bool   `json:"is_legacy_shared_channel"`
	}{
		SlackResponse:         SlackResponse{Ok: true},
		InviteID:              "I01234567",
		IsLegacySharedChannel: false,
	})
	rw.Write(response)
}

func TestSetTopicOfConversation(t *testing.T) {
	http.HandleFunc("/conversations.setTopic", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	inputChannel := getTestChannel()
	channel, err := api.SetTopicOfConversation("CXXXXXXXX", inputChannel.Topic.Value)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel.Topic.Value != inputChannel.Topic.Value {
		t.Fatalf(`topic = '%s', want '%s'`, channel.Topic.Value, inputChannel.Topic.Value)
	}
}

func TestSetPurposeOfConversation(t *testing.T) {
	http.HandleFunc("/conversations.setPurpose", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	inputChannel := getTestChannel()
	channel, err := api.SetPurposeOfConversation("CXXXXXXXX", inputChannel.Purpose.Value)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel.Purpose.Value != inputChannel.Purpose.Value {
		t.Fatalf(`purpose = '%s', want '%s'`, channel.Purpose.Value, inputChannel.Purpose.Value)
	}
}

func TestRenameConversation(t *testing.T) {
	http.HandleFunc("/conversations.rename", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	inputChannel := getTestChannel()
	channel, err := api.RenameConversation("CXXXXXXXX", inputChannel.Name)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel.Name != inputChannel.Name {
		t.Fatalf(`channelName = '%s', want '%s'`, channel.Name, inputChannel.Name)
	}
}

func TestInviteUsersToConversation(t *testing.T) {
	http.HandleFunc("/conversations.invite", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	users := []string{"UXXXXXXX1", "UXXXXXXX2"}
	channel, err := api.InviteUsersToConversation("CXXXXXXXX", users...)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel == nil {
		t.Error("channel should not be nil")
		return
	}
}

func TestInviteSharedToConversation(t *testing.T) {
	http.HandleFunc("/conversations.inviteShared", okInviteSharedJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	t.Run("user_ids", func(t *testing.T) {
		userIDs := []string{"UXXXXXXX1", "UXXXXXXX2"}
		inviteID, isLegacySharedChannel, err := api.InviteSharedUserIDsToConversation("CXXXXXXXX", userIDs...)
		if err != nil {
			t.Errorf("Unexpected error: %s", err)
			return
		}
		if inviteID == "" {
			t.Error("invite id should have a value")
			return
		}
		if isLegacySharedChannel {
			t.Error("is legacy shared channel should be false")
		}
	})

	t.Run("emails", func(t *testing.T) {
		emails := []string{"nopcoder@slack.com", "nopcoder@example.com"}
		inviteID, isLegacySharedChannel, err := api.InviteSharedEmailsToConversation("CXXXXXXXX", emails...)
		if err != nil {
			t.Errorf("Unexpected error: %s", err)
			return
		}
		if inviteID == "" {
			t.Error("invite id should have a value")
			return
		}
		if isLegacySharedChannel {
			t.Error("is legacy shared channel should be false")
		}
	})

	t.Run("external_limited", func(t *testing.T) {
		userIDs := []string{"UXXXXXXX1", "UXXXXXXX2"}
		externalLimited := true
		inviteID, isLegacySharedChannel, err := api.InviteSharedToConversation(InviteSharedToConversationParams{
			ChannelID:       "CXXXXXXXX",
			UserIDs:         userIDs,
			ExternalLimited: &externalLimited,
		})
		if err != nil {
			t.Errorf("Unexpected error: %s", err)
			return
		}
		if inviteID == "" {
			t.Error("invite id should have a value")
			return
		}
		if isLegacySharedChannel {
			t.Error("is legacy shared channel should be false")
		}
	})
}

func TestKickUserFromConversation(t *testing.T) {
	http.HandleFunc("/conversations.kick", okJSONHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	err := api.KickUserFromConversation("CXXXXXXXX", "UXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func closeConversationHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		NoOp          bool `json:"no_op"`
		AlreadyClosed bool `json:"already_closed"`
	}{
		SlackResponse: SlackResponse{Ok: true}})
	rw.Write(response)
}

func TestCloseConversation(t *testing.T) {
	http.HandleFunc("/conversations.close", closeConversationHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	_, _, err := api.CloseConversation("CXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func TestCreateConversation(t *testing.T) {
	http.HandleFunc("/conversations.create", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	channel, err := api.CreateConversation(CreateConversationParams{ChannelName: "CXXXXXXXX"})
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel == nil {
		t.Error("channel should not be nil")
		return
	}
}

func TestCreateConversationContextParameters(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/conversations.create", r.URL.Path)
		if !assert.NoError(t, r.ParseForm()) {
			rw.WriteHeader(http.StatusBadRequest)
			return
		}
		assert.Equal(t, "testing-token", r.PostForm.Get("token"))
		assert.Equal(t, "a-new-history-of-the-world", r.PostForm.Get("name"))
		assert.Equal(t, "T0123456789", r.PostForm.Get("team_id"))
		assert.Equal(t, "true", r.PostForm.Get("is_private"))
		rw.Header().Set("Content-Type", "application/json")
		rw.Header().Set("X-Slack-Req-Id", "request-id")
		fmt.Fprint(rw, `{"ok":true,"warning":"missing_charset","channel":{"id":"C0123456789","name":"a-new-history-of-the-world","is_private":true}}`)
	}))
	t.Cleanup(server.Close)
	var gotWarning *Warning
	var gotRequestID string
	api := New("testing-token", OptionAPIURL(server.URL+"/"),
		OptionOnWarning(func(_ string, _ any, warning *Warning) {
			gotWarning = warning
		}),
		OptionOnResponseHeaders(func(_ string, headers http.Header) {
			gotRequestID = headers.Get("X-Slack-Req-Id")
		}),
	)
	channel, err := api.CreateConversationContext(t.Context(), CreateConversationParams{
		ChannelName: "a-new-history-of-the-world",
		IsPrivate:   true,
		TeamID:      "T0123456789",
	})
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, "C0123456789", channel.ID)
	assert.Equal(t, "a-new-history-of-the-world", channel.Name)
	assert.True(t, channel.IsPrivate)
	assert.Equal(t, "request-id", gotRequestID)
	require.NotNil(t, gotWarning)
	assert.Equal(t, []string{"missing_charset"}, gotWarning.Codes)
}

func TestCreateConversationContextErrorMetadata(t *testing.T) {
	for _, code := range []string{"missing_argument", "fatal_error"} {
		t.Run(code, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(rw, `{"ok":false,"error":%q,"response_metadata":{"messages":["diagnostic detail"],"warnings":["diagnostic warning"]}}`, code)
			}))
			t.Cleanup(server.Close)
			api := New("testing-token", OptionAPIURL(server.URL+"/"))
			channel, err := api.CreateConversationContext(t.Context(), CreateConversationParams{ChannelName: "example"})
			assert.Nil(t, channel)
			require.EqualError(t, err, code)
			slackErr, ok := errors.AsType[SlackErrorResponse](err)
			require.True(t, ok)
			assert.Equal(t, []string{"diagnostic detail"}, slackErr.ResponseMetadata.Messages)
			assert.Equal(t, []string{"diagnostic warning"}, slackErr.ResponseMetadata.Warnings)
		})
	}
}

func TestGetConversationInfo(t *testing.T) {
	http.HandleFunc("/conversations.info", okChannelJsonHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	channel, err := api.GetConversationInfo(&GetConversationInfoInput{
		ChannelID: "CXXXXXXXX",
	})
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if channel == nil {
		t.Error("channel should not be nil")
		return
	}

	// Nil Input Error
	api = New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	_, err = api.GetConversationInfo(nil)
	if err == nil {
		t.Errorf("Unexpected pass where there should have been nil input error")
		return
	}

	// No Channel Error
	api = New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	_, err = api.GetConversationInfo(&GetConversationInfoInput{})
	if err == nil {
		t.Errorf("Unexpected pass where there should have been missing channel error")
		return
	}
}

func TestGetConversationInfoTabs(t *testing.T) {
	const body = `{"ok":true,"channel":{"id":"C123ABC456","name":"general","properties":{
		"tabs":[
			{"id":"Ct0CD2AQBDBR","type":"canvas","label":"Runbook","data":{"file_id":"F0CD2AQ7XBR"}},
			{"id":"files","type":"files","label":""}
		]
	}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/conversations.info", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	api := New("testing-token", OptionAPIURL(server.URL+"/"))
	channel, err := api.GetConversationInfo(&GetConversationInfoInput{ChannelID: "C123ABC456"})
	require.NoError(t, err)
	require.NotNil(t, channel.Properties)
	assert.Equal(t, []Tab{
		{ID: "Ct0CD2AQBDBR", Type: "canvas", Label: "Runbook", Data: &TabData{FileID: "F0CD2AQ7XBR"}},
		{ID: "files", Type: "files"},
	}, channel.Properties.Tabs)
}

func TestTabJSONRoundTrip(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
	}{
		{
			name: "canvas data",
			body: `{"id":"Ct0CD2AQBDBR","type":"canvas","label":"Runbook","data":{"file_id":"F0CD2AQ7XBR"}}`,
		},
		{
			name: "absent data",
			body: `{"id":"files","type":"files","label":""}`,
		},
		{
			name: "empty data",
			body: `{"id":"Ct123ABC456","type":"canvas","label":"","data":{}}`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tab Tab
			require.NoError(t, json.Unmarshal([]byte(tt.body), &tab))
			encoded, err := json.Marshal(tab)
			require.NoError(t, err)
			assert.JSONEq(t, tt.body, string(encoded))
		})
	}
}

func leaveConversationHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		NotInChannel bool `json:"not_in_channel"`
	}{
		SlackResponse: SlackResponse{Ok: true}})
	rw.Write(response)
}

func TestLeaveConversation(t *testing.T) {
	http.HandleFunc("/conversations.leave", leaveConversationHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	_, err := api.LeaveConversation("CXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func getConversationRepliesHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		HasMore  bool      `json:"has_more"`
		Messages []Message `json:"messages"`
	}{
		SlackResponse: SlackResponse{Ok: true},
		Messages:      []Message{}})
	rw.Write(response)
}

func TestGetConversationReplies(t *testing.T) {
	http.HandleFunc("/conversations.replies", getConversationRepliesHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	params := GetConversationRepliesParameters{
		ChannelID: "CXXXXXXXX",
		Timestamp: "1234567890.123456",
	}
	_, _, _, err := api.GetConversationReplies(&params)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func getConversationsHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		Channels []Channel `json:"channels"`
	}{
		SlackResponse: SlackResponse{Ok: true},
		Channels: []Channel{
			{
				GroupConversation: GroupConversation{
					Conversation: Conversation{
						ID: "CXXXXXXXX",
					},
				},
			},
			{
				GroupConversation: GroupConversation{
					Conversation: Conversation{
						ID: "CYYYYYYYY",
					},
				},
			},
			{
				GroupConversation: GroupConversation{
					Conversation: Conversation{
						ID: "CZZZZZZZZ",
					},
				},
			},
		}})
	rw.Write(response)
}

func TestGetConversations(t *testing.T) {
	http.HandleFunc("/conversations.list", getConversationsHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	params := GetConversationsParameters{}
	_, _, err := api.GetConversations(&params)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}

	conversations, err := api.GetAllConversationsContext(context.Background())
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
	if len(conversations) != 3 {
		t.Errorf("Expected 3 conversations, got %d", len(conversations))
		return
	}
}

func openConversationHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		SlackResponse
		NoOp        bool     `json:"no_op"`
		AlreadyOpen bool     `json:"already_open"`
		Channel     *Channel `json:"channel"`
	}{
		SlackResponse: SlackResponse{Ok: true}})
	rw.Write(response)
}

func TestOpenConversation(t *testing.T) {
	http.HandleFunc("/conversations.open", openConversationHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	params := OpenConversationParameters{ChannelID: "CXXXXXXXX"}
	_, _, _, err := api.OpenConversation(&params)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func joinConversationHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(struct {
		Channel *Channel `json:"channel"`
		SlackResponse
	}{
		SlackResponse: SlackResponse{Ok: true}})
	rw.Write(response)
}

func TestJoinConversation(t *testing.T) {
	http.HandleFunc("/conversations.join", joinConversationHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	_, _, _, err := api.JoinConversation("CXXXXXXXX")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func getConversationHistoryHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(GetConversationHistoryResponse{
		SlackResponse: SlackResponse{Ok: true}})
	rw.Write(response)
}

func TestGetConversationHistory(t *testing.T) {
	http.HandleFunc("/conversations.history", getConversationHistoryHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	params := GetConversationHistoryParameters{ChannelID: "CXXXXXXXX"}
	_, err := api.GetConversationHistory(&params)
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func TestGetConversationHistoryMessageAppID(t *testing.T) {
	api := New(validToken, OptionHTTPClient(handlerTestClient(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/conversations.history", r.URL.Path)
		fmt.Fprint(w, `{"ok":true,"messages":[
			{"type":"message","user":"U123","app_id":"A123","text":"Sent by an app"},
			{"type":"message","user":"U123","text":"Sent by the same user"}
		]}`)
	})))

	history, err := api.GetConversationHistory(&GetConversationHistoryParameters{ChannelID: "C123"})
	require.NoError(t, err)
	require.Len(t, history.Messages, 2)
	assert.Equal(t, "A123", history.Messages[0].AppID)
	encoded, err := json.Marshal(history.Messages)
	require.NoError(t, err)
	var messages []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(encoded, &messages))
	assert.JSONEq(t, `"A123"`, string(messages[0]["app_id"]))
	assert.NotContains(t, messages[1], "app_id")
}

func TestGetConversationHistoryTimeWindow(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/conversations.history", r.URL.Path)
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, []string{"1700000200.000000"}, r.PostForm["latest"])
		assert.Equal(t, []string{"1700000100.000000"}, r.PostForm["oldest"])
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	api := New("testing-token", OptionAPIURL(server.URL+"/"))
	_, err := api.GetConversationHistory(&GetConversationHistoryParameters{
		ChannelID: "C123ABC456",
		Latest:    "1700000200.000000",
		Oldest:    "1700000100.000000",
	})
	require.NoError(t, err)
}

func markConversationHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	response, _ := json.Marshal(GetConversationHistoryResponse{
		SlackResponse: SlackResponse{Ok: true}})
	w.Write(response)
}

func TestMarkConversation(t *testing.T) {
	http.HandleFunc("/conversations.mark", markConversationHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))
	err := api.MarkConversation("CXXXXXXXX", "1401383885.000061")
	if err != nil {
		t.Errorf("Unexpected error: %s", err)
		return
	}
}

func createChannelCanvasHandler(rw http.ResponseWriter, r *http.Request) {
	rw.Header().Set("Content-Type", "application/json")

	response, _ := json.Marshal(struct {
		SlackResponse
		CanvasID string `json:"canvas_id"`
	}{
		SlackResponse: SlackResponse{Ok: true},
		CanvasID:      "F05RQ01LJU0",
	})
	rw.Write(response)
}

func TestCreateChannelCanvas(t *testing.T) {
	http.HandleFunc("/conversations.canvases.create", createChannelCanvasHandler)
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	documentContent := DocumentContent{
		Type:     "markdown",
		Markdown: "> channel canvas!",
	}

	canvasID, err := api.CreateChannelCanvas("C1234567890", documentContent)
	if err != nil {
		t.Errorf("Failed to create channel canvas: %v", err)
		return
	}

	assert.Equal(t, "F05RQ01LJU0", canvasID)
}

func TestCreateChannelCanvasWithTitle(t *testing.T) {
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	documentContent := DocumentContent{
		Type:     "markdown",
		Markdown: "> channel canvas with title!",
	}

	canvasID, err := api.CreateChannelCanvas(
		"C1234567890",
		documentContent,
		CreateChannelCanvasOptionTitle("Test Canvas Title"),
	)
	if err != nil {
		t.Errorf("Failed to create channel canvas with title: %v", err)
		return
	}

	assert.Equal(t, "F05RQ01LJU0", canvasID)
}

func getTestChannelWithId(id string) Channel {
	return Channel{
		GroupConversation: GroupConversation{
			Conversation: Conversation{
				ID: id,
			},
			Name: "Test Channel",
			Topic: Topic{
				Value: "Test topic",
			},
			Purpose: Purpose{
				Value: "Test purpose",
			},
		},
		IsChannel: true,
		IsGeneral: false,
		IsMember:  true,
	}
}

// returns n pages of conversations and sends rate limited errors in between successful pages.
func getConversationPagesWithRateLimitErrors(pageCount int64) func(rw http.ResponseWriter, r *http.Request) {
	var n int64
	doRateLimit := false
	return func(rw http.ResponseWriter, r *http.Request) {
		defer func() {
			doRateLimit = !doRateLimit
		}()
		if doRateLimit {
			rw.Header().Set("Retry-After", "1")
			rw.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var cpage int64
		sresp := SlackResponse{
			Ok: true,
		}
		channels := []Channel{
			getTestChannelWithId(fmt.Sprintf("C%03d", n)),
		}
		rw.Header().Set("Content-Type", "application/json")
		if cpage = atomic.AddInt64(&n, 1); cpage == pageCount {
			response, _ := json.Marshal(struct {
				SlackResponse
				Channels []Channel `json:"channels"`
			}{
				SlackResponse: sresp,
				Channels:      channels,
			})
			rw.Write(response)
			return
		}
		sresp.ResponseMetadata.Cursor = strconv.Itoa(int(cpage))
		response, _ := json.Marshal(struct {
			SlackResponse
			Channels []Channel `json:"channels"`
		}{
			SlackResponse: sresp,
			Channels:      channels,
		})
		rw.Write(response)
	}
}

func TestGetAllConversationsHandlesRateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		mux := http.NewServeMux()
		mux.HandleFunc("/api/conversations.list", getConversationPagesWithRateLimitErrors(3))
		api := New(validToken, OptionHTTPClient(handlerTestClient(mux.ServeHTTP)))

		start := time.Now()
		conversations, err := api.GetAllConversations()
		require.NoError(t, err)
		require.Len(t, conversations, 3)
		// GetAllConversations waits out the 1s Retry-After twice between the three pages.
		assert.Equal(t, 2*time.Second, time.Since(start))
		for i, want := range []string{"C000", "C001", "C002"} {
			assert.Equal(t, want, conversations[i].ID)
		}
	})
}

func TestGetAllConversationsReturnsServerError(t *testing.T) {
	http.DefaultServeMux = new(http.ServeMux)
	http.HandleFunc("/conversations.list", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	_, err := api.GetAllConversations()

	if err == nil {
		t.Errorf("Expected error but got nil")
		return
	}

	expectedErr := "slack server error: 500 Internal Server Error"
	if err.Error() != expectedErr {
		t.Errorf("Expected: %s. Got: %s", expectedErr, err.Error())
	}
}

var cursorConversationCalls = []responseMetadataCall{
	{
		name: "GetUsersInConversation",
		path: "/conversations.members",
		call: func(ctx context.Context, api *Client) (string, error) {
			_, cursor, err := api.GetUsersInConversationContext(ctx, &GetUsersInConversationParameters{ChannelID: "C0123456789"})
			return cursor, err
		},
	},
	{
		name: "GetConversationsForUser",
		path: "/users.conversations",
		call: func(ctx context.Context, api *Client) (string, error) {
			_, cursor, err := api.GetConversationsForUserContext(ctx, &GetConversationsForUserParameters{})
			return cursor, err
		},
	},
	{
		name: "GetConversationReplies",
		path: "/conversations.replies",
		call: func(ctx context.Context, api *Client) (string, error) {
			_, _, cursor, err := api.GetConversationRepliesContext(ctx, &GetConversationRepliesParameters{ChannelID: "C0123456789", Timestamp: "1700000000.000100"})
			return cursor, err
		},
	},
	{
		name: "GetConversations",
		path: "/conversations.list",
		call: func(ctx context.Context, api *Client) (string, error) {
			_, cursor, err := api.GetConversationsContext(ctx, &GetConversationsParameters{})
			return cursor, err
		},
	},
	{
		name: "GetConversationsPaginated",
		path: "/conversations.list",
		call: func(ctx context.Context, api *Client) (string, error) {
			p, err := api.GetConversationsPaginated().Next(ctx)
			if err != nil {
				return "", err
			}
			return p.previousResp.Cursor, nil
		},
	},
	{
		name: "GetConversationHistory",
		path: "/conversations.history",
		call: func(ctx context.Context, api *Client) (string, error) {
			resp, err := api.GetConversationHistoryContext(ctx, &GetConversationHistoryParameters{ChannelID: "C0123456789"})
			if err != nil {
				return "", err
			}
			return resp.ResponseMetadata.Cursor, nil
		},
	},
}

func TestConversationMethodsErrorMetadata(t *testing.T) {
	testErrorMetadata(t, append(slices.Clone(cursorConversationCalls),
		responseMetadataCall{
			name: "GetAllConversations",
			path: "/conversations.list",
			call: func(ctx context.Context, api *Client) (string, error) {
				_, err := api.GetAllConversationsContext(ctx)
				return "", err
			},
		},
		responseMetadataCall{
			name: "JoinConversation",
			path: "/conversations.join",
			call: func(ctx context.Context, api *Client) (string, error) {
				_, _, _, err := api.JoinConversationContext(ctx, "C0123456789")
				return "", err
			},
		},
	))
}

func TestConversationMethodsResponseMetadata(t *testing.T) {
	testCursorMetadata(t, cursorConversationCalls)
}

func TestJoinConversationContextWarnings(t *testing.T) {
	api := newResponseMetadataTestClient(t, "/conversations.join", `{
		"ok": true,
		"channel": {"id": "C0123456789"},
		"warning": "already_in_channel",
		"response_metadata": {
			"warnings": ["already_in_channel"]
		}
	}`)
	channel, warning, warnings, err := api.JoinConversationContext(t.Context(), "C0123456789")
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Equal(t, "C0123456789", channel.ID)
	assert.Equal(t, "already_in_channel", warning)
	assert.Equal(t, []string{"already_in_channel"}, warnings)
}
