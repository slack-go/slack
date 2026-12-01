package slack

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skillSetCreateResponse is the slackbot.skillSets.create reference example.
const skillSetCreateResponse = `{
  "ok": true,
  "skill_set": {
    "id": "F0123ABC456",
    "display_name": "Sales toolkit",
    "description": "Skills for preparing customer calls and following up on deals.",
    "access": "owner",
    "is_in_library": true,
    "skill_count": 0,
    "creator_id": "U0123ABCD",
    "date_created": 1790000000,
    "date_updated": 1790000000,
    "permalink": "https://example.slack.com/docs/T0123ABCD/F0123ABC456"
  }
}`

func TestCreateSlackbotSkillSet(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options []CreateSlackbotSkillSetOption
		want    string
	}{
		{"display name only", nil, `{"display_name":"Sales toolkit"}`},
		{"description", []CreateSlackbotSkillSetOption{
			nil, CreateSlackbotSkillSetOptionDescription("Skills for preparing customer calls"),
		}, `{"display_name":"Sales toolkit","description":"Skills for preparing customer calls"}`},
		{"last option wins and empty values survive", []CreateSlackbotSkillSetOption{
			CreateSlackbotSkillSetOptionDescription("old"), CreateSlackbotSkillSetOptionDescription(""),
		}, `{"display_name":"Sales toolkit","description":""}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api := skillTestClient(t, "slackbot.skillSets.create", tt.want, skillSetCreateResponse)
			response, err := api.CreateSlackbotSkillSet("Sales toolkit", tt.options...)
			require.NoError(t, err)
			assert.Equal(t, SlackbotSkillSet{
				ID:          "F0123ABC456",
				DisplayName: "Sales toolkit",
				Description: "Skills for preparing customer calls and following up on deals.",
				Access:      "owner",
				IsInLibrary: true,
				SkillCount:  0,
				CreatorID:   "U0123ABCD",
				DateCreated: 1790000000,
				DateUpdated: 1790000000,
				Permalink:   "https://example.slack.com/docs/T0123ABCD/F0123ABC456",
			}, response.SkillSet)
		})
	}
}

func TestCreateSlackbotSkillSetErrorOmitsSkillSet(t *testing.T) {
	api := skillTestClient(t, "slackbot.skillSets.create", `{"display_name":"Sales toolkit"}`, `{"ok":false,"error":"display_name_too_long"}`)
	response, err := api.CreateSlackbotSkillSet("Sales toolkit")
	require.EqualError(t, err, "display_name_too_long")
	require.NotNil(t, response)
	body, err := json.Marshal(response)
	require.NoError(t, err)
	var decoded map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &decoded))
	assert.NotContains(t, decoded, "skill_set", "failed creation must not print a fabricated empty skill set")
}

func TestGetSlackbotSkillSetInfo(t *testing.T) {
	// The slackbot.skillSets.info reference example.
	api := skillTestClient(t, "slackbot.skillSets.info", `{"skill_set_id":"F0789IJKL"}`, `{
  "ok": true,
  "skill_set": {
    "id": "F0789IJKL",
    "display_name": "Sales toolkit",
    "description": "Skills for preparing customer calls and following up on deals.",
    "access": "write",
    "is_in_library": true,
    "skill_count": 2,
    "creator_id": "U0123ABCD",
    "date_created": 1790000000,
    "date_updated": 1790100000,
    "permalink": "https://example.slack.com/docs/T0123ABCD/F0789IJKL"
  },
  "items": [
    {
      "skill_id": "F0123ABCD",
      "skill": {
        "id": "F0123ABCD",
        "type": "canvas",
        "display_name": "Call prep",
        "name": null,
        "description": "Summarizes recent conversations with a customer before a call.",
        "category": "sales",
        "example_prompt": "Use {skill} to prep for my call with Acme",
        "instructions": null,
        "visibility": "anyone_can_view",
        "is_official": true,
        "access": "read",
        "mcp_servers": [],
        "usage_count": 920,
        "library_count": 140,
        "creator_id": "U0123ABCD",
        "date_created": 1790000000,
        "date_updated": 1790100000,
        "permalink": "https://example.slack.com/docs/T0123ABCD/F0123ABCD"
      }
    },
    {
      "skill_id": "F0456EFGH",
      "skill": null
    }
  ]
}`)
	response, err := api.GetSlackbotSkillSetInfo("F0789IJKL")
	require.NoError(t, err)
	assert.Equal(t, SlackbotSkillSet{
		ID:          "F0789IJKL",
		DisplayName: "Sales toolkit",
		Description: "Skills for preparing customer calls and following up on deals.",
		Access:      "write",
		IsInLibrary: true,
		SkillCount:  2,
		CreatorID:   "U0123ABCD",
		DateCreated: 1790000000,
		DateUpdated: 1790100000,
		Permalink:   "https://example.slack.com/docs/T0123ABCD/F0789IJKL",
	}, response.SkillSet)
	require.Len(t, response.Items, 2)

	dateUpdated := int64(1790100000)
	assert.Equal(t, "F0123ABCD", response.Items[0].SkillID)
	assert.Equal(t, &SlackbotSkill{
		ID:            "F0123ABCD",
		Type:          "canvas",
		DisplayName:   "Call prep",
		Description:   "Summarizes recent conversations with a customer before a call.",
		Category:      "sales",
		ExamplePrompt: "Use {skill} to prep for my call with Acme",
		Visibility:    "anyone_can_view",
		IsOfficial:    true,
		Access:        "read",
		MCPServers:    []SlackbotSkillMCPServer{},
		UsageCount:    920,
		LibraryCount:  140,
		CreatorID:     "U0123ABCD",
		DateCreated:   1790000000,
		DateUpdated:   &dateUpdated,
		Permalink:     "https://example.slack.com/docs/T0123ABCD/F0123ABCD",
	}, response.Items[0].Skill)

	assert.Equal(t, "F0456EFGH", response.Items[1].SkillID)
	assert.Nil(t, response.Items[1].Skill, "a skill the caller can't see is null")
}

func TestUpdateSlackbotSkillSet(t *testing.T) {
	for _, tt := range []struct {
		name    string
		options []UpdateSlackbotSkillSetOption
		want    string
	}{
		{"all fields", []UpdateSlackbotSkillSetOption{
			nil, UpdateSlackbotSkillSetOptionDisplayName("Sales toolkit"),
			UpdateSlackbotSkillSetOptionDescription("Skills for preparing customer calls"),
		}, `{"skill_set_id":"F0789IJKL","display_name":"Sales toolkit","description":"Skills for preparing customer calls"}`},
		{"clears description", []UpdateSlackbotSkillSetOption{
			UpdateSlackbotSkillSetOptionDescription("old"), UpdateSlackbotSkillSetOptionDescription(""),
		}, `{"skill_set_id":"F0789IJKL","description":""}`},
		{"no changes", nil, `{"skill_set_id":"F0789IJKL"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// The slackbot.skillSets.update reference example.
			api := skillTestClient(t, "slackbot.skillSets.update", tt.want, `{
  "ok": true,
  "skill_set": {
    "id": "F0789IJKL",
    "display_name": "Sales toolkit",
    "description": "Skills for preparing customer calls, writing proposals, and following up on deals.",
    "access": "write",
    "is_in_library": true,
    "skill_count": 2,
    "creator_id": "U0123ABCD",
    "date_created": 1790000000,
    "date_updated": 1790100000,
    "permalink": "https://example.slack.com/docs/T0123ABCD/F0789IJKL"
  }
}`)
			response, err := api.UpdateSlackbotSkillSet("F0789IJKL", tt.options...)
			require.NoError(t, err)
			assert.Equal(t, "F0789IJKL", response.SkillSet.ID)
			assert.Equal(t, "write", response.SkillSet.Access)
			assert.Equal(t, 2, response.SkillSet.SkillCount)
			assert.EqualValues(t, 1790100000, response.SkillSet.DateUpdated)
		})
	}
}

func TestDeleteSlackbotSkillSet(t *testing.T) {
	api := skillTestClient(t, "slackbot.skillSets.delete", `{"skill_set_id":"F0789IJKL"}`, `{"ok":true}`)
	require.NoError(t, api.DeleteSlackbotSkillSet("F0789IJKL"))
	api = skillTestClient(t, "slackbot.skillSets.delete", `{"skill_set_id":"F0789IJKL"}`, `{"ok":false,"error":"skill_set_not_found"}`)
	require.EqualError(t, api.DeleteSlackbotSkillSetContext(context.Background(), "F0789IJKL"), "skill_set_not_found")
}

func TestListSlackbotSkillSets(t *testing.T) {
	// The slackbot.skillSets.list reference example.
	api := skillTestClient(t, "slackbot.skillSets.list", `{"filter":"editable","cursor":"next","limit":0}`, `{
  "ok": true,
  "skill_sets": [
    {
      "id": "F0789IJKL",
      "display_name": "Sales toolkit",
      "description": "Skills for preparing customer calls and following up on deals.",
      "access": "write",
      "is_in_library": true,
      "skill_count": 2,
      "creator_id": "U0123ABCD",
      "date_created": 1790000000,
      "date_updated": 1790100000,
      "permalink": "https://example.slack.com/docs/T0123ABCD/F0789IJKL"
    }
  ],
  "response_metadata": {
    "next_cursor": "dGVhbTpDMDYxRkE1UEI="
  }
}`)
	response, err := api.ListSlackbotSkillSets(nil,
		ListSlackbotSkillSetsOptionFilter("owned"), ListSlackbotSkillSetsOptionFilter("editable"),
		ListSlackbotSkillSetsOptionCursor("next"), ListSlackbotSkillSetsOptionLimit(0))
	require.NoError(t, err)
	assert.Equal(t, []SlackbotSkillSet{{
		ID:          "F0789IJKL",
		DisplayName: "Sales toolkit",
		Description: "Skills for preparing customer calls and following up on deals.",
		Access:      "write",
		IsInLibrary: true,
		SkillCount:  2,
		CreatorID:   "U0123ABCD",
		DateCreated: 1790000000,
		DateUpdated: 1790100000,
		Permalink:   "https://example.slack.com/docs/T0123ABCD/F0789IJKL",
	}}, response.SkillSets)
	assert.Equal(t, "dGVhbTpDMDYxRkE1UEI=", response.ResponseMetadata.Cursor)

	api = skillTestClient(t, "slackbot.skillSets.list", `{}`, `{"ok":true,"skill_sets":[],"response_metadata":{"next_cursor":"continue"}}`)
	response, err = api.ListSlackbotSkillSets()
	require.NoError(t, err)
	assert.Empty(t, response.SkillSets)
	assert.Equal(t, "continue", response.ResponseMetadata.Cursor, "an empty page can still have a next page")
}

func TestSlackbotSkillSetItems(t *testing.T) {
	for _, tt := range []struct {
		method string
		call   func(*Client, string, []string) (*SlackbotSkillSetItemsResponse, error)
	}{
		{"slackbot.skillSets.items.add", (*Client).AddSlackbotSkillsToSkillSet},
		{"slackbot.skillSets.items.remove", (*Client).RemoveSlackbotSkillsFromSkillSet},
	} {
		t.Run(tt.method, func(t *testing.T) {
			api := skillTestClient(t, tt.method, `{"skill_set_id":"F0789IJKL","skill_ids":["F0123ABCD","F0456EFGH"]}`, `{"ok":true}`)
			response, err := tt.call(api, "F0789IJKL", []string{"F0123ABCD", "F0456EFGH"})
			require.NoError(t, err)
			assert.Empty(t, response.FailedSkills)

			// The slackbot.skillSets.items.add reference error example.
			api = skillTestClient(t, tt.method, `{"skill_set_id":"F0789IJKL","skill_ids":["F0123ABCD","F0456EFGH"]}`, `{
  "ok": false,
  "error": "failed_for_some_skills",
  "failed_skills": [
    {
      "skill_id": "F0456EFGH",
      "error": "skill_set_full"
    }
  ]
}`)
			response, err = tt.call(api, "F0789IJKL", []string{"F0123ABCD", "F0456EFGH"})
			require.EqualError(t, err, "failed_for_some_skills")
			require.NotNil(t, response, "partial failures must be inspectable")
			assert.Equal(t, []SlackbotSkillFailure{{SkillID: "F0456EFGH", Error: "skill_set_full"}}, response.FailedSkills)

			api = skillTestClient(t, tt.method, `{"skill_set_id":"F0789IJKL","skill_ids":[]}`, `{"ok":false,"error":"invalid_arguments"}`)
			_, err = tt.call(api, "F0789IJKL", nil)
			require.EqualError(t, err, "invalid_arguments", "nil IDs send an explicit [] for Slack to validate")
		})
	}
}

func TestAddSlackbotSkillSetToLibrary(t *testing.T) {
	api := skillTestClient(t, "slackbot.skillSets.library.add", `{"skill_set_id":"F0789IJKL"}`, `{"ok":true}`)
	require.NoError(t, api.AddSlackbotSkillSetToLibrary("F0789IJKL"))
	api = skillTestClient(t, "slackbot.skillSets.library.add", `{"skill_set_id":"F0789IJKL"}`, `{"ok":false,"error":"skill_set_not_found"}`)
	require.EqualError(t, api.AddSlackbotSkillSetToLibraryContext(context.Background(), "F0789IJKL"), "skill_set_not_found")
}

func TestRemoveSlackbotSkillSetFromLibrary(t *testing.T) {
	api := skillTestClient(t, "slackbot.skillSets.library.remove", `{"skill_set_id":"F0789IJKL"}`, `{"ok":true}`)
	require.NoError(t, api.RemoveSlackbotSkillSetFromLibrary("F0789IJKL"))
	api = skillTestClient(t, "slackbot.skillSets.library.remove", `{"skill_set_id":"F0789IJKL"}`, `{"ok":false,"error":"skill_set_not_found"}`)
	require.EqualError(t, api.RemoveSlackbotSkillSetFromLibraryContext(context.Background(), "F0789IJKL"), "skill_set_not_found")
}
