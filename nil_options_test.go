package slack

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIgnoreNilOptions(t *testing.T) {
	t.Run("New", func(t *testing.T) {
		api := New(validToken, nil, OptionDebug(true))
		require.True(t, api.Debug())
	})
	t.Run("NewSectionBlock", func(t *testing.T) {
		text := NewTextBlockObject(PlainTextType, "Title", false, false)
		block := NewSectionBlock(text, nil, nil, nil, SectionBlockOptionBlockID("section"))
		require.Equal(t, "section", block.BlockID)
	})
	t.Run("NewCallBlock", func(t *testing.T) {
		block := NewCallBlock("R123", nil, CallBlockOptionBlockID("call"))
		require.Equal(t, "call", block.BlockID)
	})
	t.Run("NewTextInput", func(t *testing.T) {
		input := NewTextInput("name", "Name", "", nil, func(el *TextInputElement) {
			el.MaxLength = 100
		})
		require.Equal(t, 100, input.MaxLength)
	})

	client := func(t *testing.T, field, want string) *Client {
		t.Helper()
		var got string
		t.Cleanup(func() { require.Equal(t, want, got, field) })
		return New(validToken, OptionHTTPClient(handlerTestClient(func(w http.ResponseWriter, r *http.Request) {
			got = r.PostFormValue(field)
			okJSONHandler(w, r)
		})))
	}
	t.Run("SendMessage", func(t *testing.T) {
		api := client(t, "text", "hello")
		_, _, _, err := api.SendMessage("C1", nil, MsgOptionText("hello", false))
		require.NoError(t, err)
	})
	t.Run("PostMessage", func(t *testing.T) {
		api := client(t, "text", "hello")
		_, _, err := api.PostMessage("C1", nil, MsgOptionText("hello", false))
		require.NoError(t, err)
	})
	t.Run("GetUserInfo", func(t *testing.T) {
		api := client(t, "include_locale", "false")
		_, err := api.GetUserInfo("U1", nil, GetUserInfoOptionIncludeLocale(false))
		require.NoError(t, err)
	})
	t.Run("GetUsersPaginated", func(t *testing.T) {
		api := client(t, "limit", "25")
		_, err := api.GetUsersPaginated(nil, GetUsersOptionLimit(25)).Next(t.Context())
		require.NoError(t, err)
	})
	t.Run("GetConversationsPaginated", func(t *testing.T) {
		api := client(t, "limit", "25")
		_, err := api.GetConversationsPaginated(nil, GetConversationsOptionLimit(25)).Next(t.Context())
		require.NoError(t, err)
	})
	t.Run("AdminUsersList", func(t *testing.T) {
		api := client(t, "limit", "25")
		_, err := api.AdminUsersList(t.Context(), nil, AdminUsersListOptionLimit(25))
		require.NoError(t, err)
	})
}
