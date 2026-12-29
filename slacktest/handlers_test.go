package slacktest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack"
)

func TestAuthTestHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	user, err := client.AuthTest()
	require.NoError(t, err, "should not error out")
	require.NotNil(t, user)
	assert.Equal(t, defaultTeamName, user.Team, "user ID should be correct")
	assert.Equal(t, defaultTeamID, user.TeamID, "user ID should be correct")
	assert.Equal(t, defaultNonBotUserID, user.UserID, "user ID should be correct")
	assert.Equal(t, defaultNonBotUserName, user.User, "user ID should be correct")
}

func TestPostMessageHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	channel, tstamp, message, err := client.PostMessageWithResponse("foo",
		slack.MsgOptionText("some text", false),
		slack.MsgOptionTS("123.456"),
		slack.MsgOptionAttachments(slack.Attachment{Text: "C++ 100%"}),
		slack.MsgOptionBlocks(slack.NewSectionBlock(slack.NewTextBlockObject(slack.PlainTextType, "C++ 100%", false, false), nil, nil)),
		slack.MsgOptionPostMessageParameters(slack.PostMessageParameters{}),
	)
	require.NoError(t, err, "should not error out")
	assert.Equal(t, "foo", channel, "channel should be correct")
	assert.NotEmpty(t, tstamp, "timestamp should not be empty")
	assert.Equal(t, tstamp, message.Timestamp)
	assert.Equal(t, "123.456", message.ThreadTimestamp)
	assert.Equal(t, "some text", message.Text)
	require.Len(t, message.Attachments, 1)
	assert.Equal(t, "C++ 100%", message.Attachments[0].Text)
	assert.Len(t, message.Blocks.BlockSet, 1)
}

func TestPostEphemeralHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	tstamp, err := client.PostEphemeral("fake_channel", "fake_user",
		slack.MsgOptionText("some ephemeral text", false),
		slack.MsgOptionAttachments(slack.Attachment{Text: "C++ 100%"}),
		slack.MsgOptionBlocks(slack.NewSectionBlock(slack.NewTextBlockObject(slack.PlainTextType, "C++ 100%", false, false), nil, nil)),
		slack.MsgOptionPostMessageParameters(slack.PostMessageParameters{}),
	)
	require.NoError(t, err, "should not error out")
	assert.NotEmpty(t, tstamp, "timestamp should not be empty")

	assert.True(t, s.SawOutgoingMessage("some ephemeral text"))
}

func TestServerCreateConversationHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	conversation, err := client.CreateConversation(slack.CreateConversationParams{ChannelName: "test"})
	require.NoError(t, err)
	require.NotNil(t, conversation)
	assert.Equal(t, "C0EAQDV4Z", conversation.ID)
	assert.Equal(t, "U023BECGF", conversation.Creator)
	assert.Equal(t, "endeavor", conversation.Name)
}

func TestConversationsInfoHandlerMissingChannel(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/conversations.info", http.NoBody)
	recorder := httptest.NewRecorder()
	(&Server{}).conversationsInfoHandler(recorder, req)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.JSONEq(t, `{"ok":false,"error":"missing_argument","arg":"channel"}`, recorder.Body.String())
}

func TestServerSetConversationTopicHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	response, err := client.SetTopicOfConversation("test", "Apply topically for best effects")
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, "Apply topically for best effects", response.Topic.Value)
	assert.Equal(t, "U023BECGF", response.Topic.Creator)
	assert.NotEmpty(t, response.Topic.LastSet)
}

func TestServerSetConversationPurposeHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	response, err := client.SetPurposeOfConversation("test", "I didn't set this purpose on purpose!")
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, "I didn't set this purpose on purpose!", response.Purpose.Value)
	assert.Equal(t, "U023BECGF", response.Purpose.Creator)
	assert.NotEmpty(t, response.Purpose.LastSet)
}

func TestServerRenameConversationHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	response, err := client.RenameConversation("ID", "newName")
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, "newName", response.Name)
}

func TestServerInviteConversationHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	response, err := client.InviteUsersToConversation("conversationID", "username")
	require.NoError(t, err)
	require.NotNil(t, response)
	assert.Equal(t, 1, response.NumMembers)
}

func TestUserInfoHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	user, err := client.GetUserInfo("123456")
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "W012A3CDE", user.ID)
	assert.Equal(t, "spengler", user.Name)
	assert.True(t, user.IsAdmin)
}

func TestUserLookUpByEmailHandler(t *testing.T) {
	s := NewTestServer()
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	user, err := client.GetUserByEmail("user@email.com")
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "W012A3CDE", user.ID)
	assert.Equal(t, "spengler", user.Name)
	assert.True(t, user.IsAdmin)
}

func TestBotInfoHandler(t *testing.T) {
	s := NewTestServer()
	s.BotID = "U1234567890"
	s.SetBotName(`Build "bot" \tools`)
	t.Cleanup(s.Stop)
	s.Start()

	client := slack.New("ABCDEFG", slack.OptionAPIURL(s.GetAPIURL()))
	bot, err := client.GetBotInfo(slack.GetBotInfoParameters{Bot: s.BotID})
	require.NoError(t, err)
	require.NotNil(t, bot)
	assert.Equal(t, s.BotID, bot.ID)
	assert.Equal(t, s.BotName, bot.Name)
	assert.False(t, bot.Deleted)
}
