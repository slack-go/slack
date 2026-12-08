package slack

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetConversationInfoAgentProperties(t *testing.T) {
	// Session and origin fields follow the Node response type and reference.
	// Context-bar ownership and the managed views also reflect live responses.
	const body = `{"ok":true,"channel":{"id":"C123ABC456","name":"SDK review","properties":{
		"is_channel_setup_eligible":false,
		"record_channel":{"record_type":"agent_channel"},
		"agent_session":{
			"status":"active","title":"SDK review","agent_bot_user_ids":[],
			"encoded_agent_bot_user_ids":["U123ABC456"],"encoded_initiator_user_id":"U234ABC567",
			"origin_link":{"channel_id":"C234ABC567","ts":"1717171717.123456"}
		},
		"code_channel":{
			"context_bar_items":[
				{"key":"repo","label":"Repository","icon":"code","url":"https://github.com/slack-go/slack","bot_user_id":"U123ABC456"},
				{"key":"capture-test","label":"Test action","item_type":"action","bot_user_id":"U123ABC456"}
			],
			"summary_message":{"message_ts":"1717182000.456789","thread_ts":"1717171717.123456"},
			"pr_status":"open",
			"agent_session_views":[
				{"view_id":"Ct1234567890","type":"block_kit","view_key":"review/status","name":"Status","content_version":1,"date_added":1793197616,"date_updated":1793197616,"file_id":"F1234567890","owner_bot_user_id":"U123ABC456"},
				{"view_id":"code","type":"diff","content_version":1,"date_added":1793197642,"date_updated":1793197642,"file_id":"F2345678901"},
				{"view_id":"Ct2345678901","type":"canvas","name":"Plan","date_added":1793199493,"date_updated":1793199493,"canvas_id":"F3456789012","owner_bot_user_id":"U123ABC456"}
			]
		}
	}}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/conversations.info", r.URL.Path)
		if !assert.NoError(t, r.ParseForm()) {
			return
		}
		assert.Equal(t, "C123ABC456", r.PostForm.Get("channel"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	api := New("testing-token", OptionAPIURL(server.URL+"/"))
	channel, err := api.GetConversationInfo(&GetConversationInfoInput{ChannelID: "C123ABC456"})
	require.NoError(t, err)
	require.NotNil(t, channel.Properties)
	assert.Equal(t, new(false), channel.Properties.IsChannelSetupEligible)
	assert.Equal(t, "agent_channel", channel.Properties.RecordChannel.RecordType)
	assert.Equal(t, &AgentSessionProperties{
		Status: "active", Title: "SDK review", AgentBotUserIDs: []string{},
		EncodedAgentBotUserIDs: []string{"U123ABC456"}, EncodedInitiatorUserID: "U234ABC567",
		OriginLink: &AgentSessionOriginLink{ChannelID: "C234ABC567", Timestamp: "1717171717.123456"},
	}, channel.Properties.AgentSession)
	require.NotNil(t, channel.Properties.CodeChannel)
	code := channel.Properties.CodeChannel
	assert.Equal(t, []AgentContextBarItemInfo{
		{AgentContextBarItem: AgentContextBarItem{Key: "repo", Label: "Repository", Icon: "code", URL: "https://github.com/slack-go/slack"}, BotUserID: "U123ABC456"},
		{AgentContextBarItem: AgentContextBarItem{Key: "capture-test", Label: "Test action", ItemType: "action"}, BotUserID: "U123ABC456"},
	}, code.ContextBarItems)
	assert.Equal(t, &AgentSummaryMessage{MessageTS: "1717182000.456789", ThreadTS: "1717171717.123456"}, code.SummaryMessage)
	assert.Equal(t, AgentPRStatusOpen, code.PRStatus)
	assert.Equal(t, []AgentCodeChannelView{
		{AgentConversationSessionView: AgentConversationSessionView{ViewID: "Ct1234567890", Type: AgentViewTypeBlockKit, ViewKey: "review/status", Name: "Status", ContentVersion: 1, DateAdded: 1793197616, FileID: "F1234567890", OwnerBotUserID: "U123ABC456"}, DateUpdated: 1793197616},
		{AgentConversationSessionView: AgentConversationSessionView{ViewID: "code", Type: AgentViewTypeDiff, ContentVersion: 1, DateAdded: 1793197642, FileID: "F2345678901"}, DateUpdated: 1793197642},
		{AgentConversationSessionView: AgentConversationSessionView{ViewID: "Ct2345678901", Type: AgentViewTypeCanvas, Name: "Plan", DateAdded: 1793199493, OwnerBotUserID: "U123ABC456"}, DateUpdated: 1793199493, CanvasID: "F3456789012"},
	}, code.AgentSessionViews)
}

func TestChannelAgentPropertiesOptional(t *testing.T) {
	for _, body := range []string{
		`{"id":"C123ABC456"}`,
		`{"id":"C123ABC456","properties":{"record_channel":{"record_type":"Account"}}}`,
	} {
		var channel Channel
		require.NoError(t, json.Unmarshal([]byte(body), &channel))
		if channel.Properties != nil {
			assert.Nil(t, channel.Properties.AgentSession)
			assert.Nil(t, channel.Properties.CodeChannel)
		}
		encoded, err := json.Marshal(channel)
		require.NoError(t, err)
		assert.NotContains(t, string(encoded), `"is_channel_setup_eligible"`)
		assert.NotContains(t, string(encoded), `"agent_session"`)
		assert.NotContains(t, string(encoded), `"code_channel"`)
	}

	var channel Channel
	require.NoError(t, json.Unmarshal([]byte(`{"properties":{"agent_session":{},"code_channel":{}}}`), &channel))
	require.NotNil(t, channel.Properties.AgentSession)
	require.NotNil(t, channel.Properties.CodeChannel)
	assert.Empty(t, channel.Properties.CodeChannel.ContextBarItems)
	assert.Empty(t, channel.Properties.CodeChannel.AgentSessionViews)
}

func TestConversationListAgentProperties(t *testing.T) {
	const body = `{"ok":true,"channels":[
		{"properties":{
			"record_channel":{"name_override":false,"name_sync":true},
			"agent_session":{
				"agent_statuses":[{"agent_bot_user_id":"UAgent","status":"processing"}],
				"date_status_processing_expire":1793197616
			}
		}},
		{"properties":{"record_channel":{},"agent_session":{}}}
	]}`
	api := New(validToken, OptionHTTPClient(handlerTestClient(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})))
	channels, _, err := api.GetConversations(&GetConversationsParameters{})
	require.NoError(t, err)
	userChannels, _, err := api.GetConversationsForUser(&GetConversationsForUserParameters{})
	require.NoError(t, err)

	for method, result := range map[string][]Channel{"conversations.list": channels, "users.conversations": userChannels} {
		t.Run(method, func(t *testing.T) {
			require.Len(t, result, 2)
			props := result[0].Properties
			require.NotNil(t, props)
			assert.Equal(t, new(false), props.RecordChannel.NameOverride)
			assert.Equal(t, new(true), props.RecordChannel.NameSync)
			require.NotNil(t, props.AgentSession)
			assert.Equal(t, []AgentSessionAgentStatus{{AgentBotUserID: "UAgent", Status: "processing"}}, props.AgentSession.AgentStatuses)
			assert.Equal(t, new(int64(1793197616)), props.AgentSession.DateStatusProcessingExpire)

			props = result[1].Properties
			require.NotNil(t, props)
			assert.Nil(t, props.RecordChannel.NameOverride)
			assert.Nil(t, props.RecordChannel.NameSync)
			require.NotNil(t, props.AgentSession)
			assert.Nil(t, props.AgentSession.AgentStatuses)
			assert.Nil(t, props.AgentSession.DateStatusProcessingExpire)
		})
	}
}

func TestGetConversationsAttachmentMessageAgentSession(t *testing.T) {
	const body = `{"ok":true,"channels":[{"latest":{"attachments":[{"message_blocks":[{
		"channel":"COrigin","team":"T1","ts":"1717171717.123456",
		"message":{"text":"Review","agent_session":{"status":"active","agent_statuses":[{"agent_bot_user_id":"UAgent","status":"processing"}]}}
	}]}]}}]}`
	api := New(validToken, OptionHTTPClient(handlerTestClient(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	})))
	channels, _, err := api.GetConversations(&GetConversationsParameters{})
	require.NoError(t, err)
	require.Len(t, channels, 1)
	require.NotNil(t, channels[0].Latest)
	require.Len(t, channels[0].Latest.Attachments, 1)
	blocks := channels[0].Latest.Attachments[0].MessageBlocks
	require.Len(t, blocks, 1)
	assert.Equal(t, "COrigin", blocks[0].Channel)
	assert.Equal(t, "T1", blocks[0].Team)
	assert.Equal(t, "1717171717.123456", blocks[0].Timestamp)
	require.NotNil(t, blocks[0].Message)
	assert.Equal(t, "Review", blocks[0].Message.Text)
	session := blocks[0].Message.AgentSession
	require.NotNil(t, session)
	assert.Equal(t, "active", session.Status)
	assert.Equal(t, []AgentSessionAgentStatus{{AgentBotUserID: "UAgent", Status: "processing"}}, session.AgentStatuses)
}
