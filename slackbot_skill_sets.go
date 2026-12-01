package slack

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

// SlackbotSkillSet describes a collection of canvas skills that people add to
// their library together. Access is the caller's access to the set. SkillCount
// includes skills the caller can't see. Dates are Unix seconds.
type SlackbotSkillSet struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	Access      string `json:"access"`
	IsInLibrary bool   `json:"is_in_library"`
	SkillCount  int    `json:"skill_count"`
	CreatorID   string `json:"creator_id"`
	DateCreated int64  `json:"date_created"`
	DateUpdated int64  `json:"date_updated"`
	Permalink   string `json:"permalink"`
}

// SlackbotSkillSetResponse is returned by skill set create and update calls.
type SlackbotSkillSetResponse struct {
	SlackResponse
	SkillSet SlackbotSkillSet `json:"skill_set,omitzero"`
}

type createSlackbotSkillSetParams struct{ values url.Values }

// CreateSlackbotSkillSetOption configures an optional skill set creation argument.
type CreateSlackbotSkillSetOption func(*createSlackbotSkillSetParams)

// CreateSlackbotSkillSetOptionDescription says what the skill set is for
// (2,000 characters maximum).
func CreateSlackbotSkillSetOptionDescription(description string) CreateSlackbotSkillSetOption {
	return func(p *createSlackbotSkillSetParams) { p.values.Set("description", description) }
}

// CreateSlackbotSkillSet creates an empty, private skill set owned by the caller
// and attempts to add it to the caller's library. If SkillSet.IsInLibrary is
// false, call AddSlackbotSkillSetToLibrary instead of creating another set.
// Display names are not unique and have a 255-character limit. This is not an
// upsert, and a failed call may still have created the set: retain SkillSet.ID
// for future updates. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.create
func (api *Client) CreateSlackbotSkillSet(displayName string, options ...CreateSlackbotSkillSetOption) (*SlackbotSkillSetResponse, error) {
	return api.CreateSlackbotSkillSetContext(context.Background(), displayName, options...)
}

// CreateSlackbotSkillSetContext creates a skill set with a custom context.
func (api *Client) CreateSlackbotSkillSetContext(ctx context.Context, displayName string, options ...CreateSlackbotSkillSetOption) (*SlackbotSkillSetResponse, error) {
	params := createSlackbotSkillSetParams{values: url.Values{
		"token": {api.token}, "display_name": {displayName},
	}}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	response := &SlackbotSkillSetResponse{}
	if err := api.postMethod(ctx, "slackbot.skillSets.create", params.values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}

// SlackbotSkillSetItem is a skill in a skill set. Skill is nil when the caller
// can't see the skill or it is no longer available; it still counts toward
// SkillCount. Skill.Instructions is always nil here.
type SlackbotSkillSetItem struct {
	SkillID string         `json:"skill_id"`
	Skill   *SlackbotSkill `json:"skill"`
}

// SlackbotSkillSetInfoResponse is a skill set and its skills in display order,
// which isn't the order Slackbot runs them in.
type SlackbotSkillSetInfoResponse struct {
	SlackResponse
	SkillSet SlackbotSkillSet       `json:"skill_set,omitzero"`
	Items    []SlackbotSkillSetItem `json:"items"`
}

// GetSlackbotSkillSetInfo returns a skill set and the skills in it. The caller
// needs access to the set, even as an admin. Use GetSlackbotSkillInfo to fetch a
// skill's instructions. Requires skills:read.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.info
func (api *Client) GetSlackbotSkillSetInfo(skillSetID string) (*SlackbotSkillSetInfoResponse, error) {
	return api.GetSlackbotSkillSetInfoContext(context.Background(), skillSetID)
}

// GetSlackbotSkillSetInfoContext fetches a skill set with a custom context.
func (api *Client) GetSlackbotSkillSetInfoContext(ctx context.Context, skillSetID string) (*SlackbotSkillSetInfoResponse, error) {
	response := &SlackbotSkillSetInfoResponse{}
	values := url.Values{"token": {api.token}, "skill_set_id": {skillSetID}}
	if err := api.postMethod(ctx, "slackbot.skillSets.info", values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}

type updateSlackbotSkillSetParams struct{ values url.Values }

// UpdateSlackbotSkillSetOption changes an explicitly supplied field; omitted
// fields are left unchanged. Empty strings are sent, not omitted.
type UpdateSlackbotSkillSetOption func(*updateSlackbotSkillSetParams)

// UpdateSlackbotSkillSetOptionDisplayName changes the label (1 to 255 characters).
func UpdateSlackbotSkillSetOptionDisplayName(name string) UpdateSlackbotSkillSetOption {
	return func(p *updateSlackbotSkillSetParams) { p.values.Set("display_name", name) }
}

// UpdateSlackbotSkillSetOptionDescription sets the description, or clears it
// with "" (2,000 characters maximum).
func UpdateSlackbotSkillSetOptionDescription(description string) UpdateSlackbotSkillSetOption {
	return func(p *updateSlackbotSkillSetParams) { p.values.Set("description", description) }
}

// UpdateSlackbotSkillSet changes a skill set's display name or description. The
// caller needs edit access, not ownership. A conflicting edit can return
// skill_set_update_failed; read the set with GetSlackbotSkillSetInfo before
// retrying. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.update
func (api *Client) UpdateSlackbotSkillSet(skillSetID string, options ...UpdateSlackbotSkillSetOption) (*SlackbotSkillSetResponse, error) {
	return api.UpdateSlackbotSkillSetContext(context.Background(), skillSetID, options...)
}

// UpdateSlackbotSkillSetContext updates a skill set with a custom context.
func (api *Client) UpdateSlackbotSkillSetContext(ctx context.Context, skillSetID string, options ...UpdateSlackbotSkillSetOption) (*SlackbotSkillSetResponse, error) {
	params := updateSlackbotSkillSetParams{values: url.Values{
		"token": {api.token}, "skill_set_id": {skillSetID},
	}}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	response := &SlackbotSkillSetResponse{}
	if err := api.postMethod(ctx, "slackbot.skillSets.update", params.values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}

// ListSlackbotSkillSetsResponse is one page of skill sets, without their skills.
// Continue using ResponseMetadata.Cursor even if SkillSets is empty.
type ListSlackbotSkillSetsResponse struct {
	SlackResponse
	SkillSets []SlackbotSkillSet `json:"skill_sets"`
}

type listSlackbotSkillSetsParams struct{ values url.Values }

// ListSlackbotSkillSetsOption configures a skill set listing. Omitted values use Slack's defaults.
type ListSlackbotSkillSetsOption func(*listSlackbotSkillSetsParams)

// ListSlackbotSkillSetsOptionFilter selects library (default), owned, editable,
// or accessible. All but library use search, so new sets and sharing changes
// can take time to appear.
func ListSlackbotSkillSetsOptionFilter(filter string) ListSlackbotSkillSetsOption {
	return func(p *listSlackbotSkillSetsParams) { p.values.Set("filter", filter) }
}

// ListSlackbotSkillSetsOptionCursor continues a listing with the same filter.
func ListSlackbotSkillSetsOptionCursor(cursor string) ListSlackbotSkillSetsOption {
	return func(p *listSlackbotSkillSetsParams) { p.values.Set("cursor", cursor) }
}

// ListSlackbotSkillSetsOptionLimit sets the page size. Slack defaults to 100;
// fewer results may be returned even when more remain.
func ListSlackbotSkillSetsOptionLimit(limit int) ListSlackbotSkillSetsOption {
	return func(p *listSlackbotSkillSetsParams) { p.values.Set("limit", strconv.Itoa(limit)) }
}

// ListSlackbotSkillSets lists skill sets from the caller's point of view. Admin
// roles don't bypass file access. Pagination is explicit, no sort order is
// guaranteed, and a page can be empty yet have a next cursor. Use
// GetSlackbotSkillSetInfo to fetch the skills in a set. Requires skills:read.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.list
func (api *Client) ListSlackbotSkillSets(options ...ListSlackbotSkillSetsOption) (*ListSlackbotSkillSetsResponse, error) {
	return api.ListSlackbotSkillSetsContext(context.Background(), options...)
}

// ListSlackbotSkillSetsContext lists one page of skill sets with a custom context.
func (api *Client) ListSlackbotSkillSetsContext(ctx context.Context, options ...ListSlackbotSkillSetsOption) (*ListSlackbotSkillSetsResponse, error) {
	params := listSlackbotSkillSetsParams{values: url.Values{"token": {api.token}}}
	for _, option := range options {
		if option != nil {
			option(&params)
		}
	}
	response := &ListSlackbotSkillSetsResponse{}
	if err := api.postMethod(ctx, "slackbot.skillSets.list", params.values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}

// SlackbotSkillSetItemsResponse preserves individual failures when Err returns
// failed_for_some_skills. Always inspect the response even when err is non-nil.
type SlackbotSkillSetItemsResponse struct {
	SlackResponse
	FailedSkills []SlackbotSkillFailure `json:"failed_skills,omitempty"`
}

// AddSlackbotSkillsToSkillSet appends 1 to 20 canvas skills to a skill set,
// making them available to everyone with the set in their library who can view
// them. The caller needs edit access. A set holds at most 25 skills, counting
// ones the caller can't see; skills already in the set succeed without moving.
// Each distinct ID is processed once, in order. Partial successes remain
// applied; inspect FailedSkills on error. Retrying is safe. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.items.add
func (api *Client) AddSlackbotSkillsToSkillSet(skillSetID string, skillIDs []string) (*SlackbotSkillSetItemsResponse, error) {
	return api.AddSlackbotSkillsToSkillSetContext(context.Background(), skillSetID, skillIDs)
}

// AddSlackbotSkillsToSkillSetContext adds skills to a skill set with a custom context.
func (api *Client) AddSlackbotSkillsToSkillSetContext(ctx context.Context, skillSetID string, skillIDs []string) (*SlackbotSkillSetItemsResponse, error) {
	return api.slackbotSkillSetItems(ctx, "slackbot.skillSets.items.add", skillSetID, skillIDs)
}

// RemoveSlackbotSkillsFromSkillSet removes 1 to 20 skills from a skill set for
// everyone with the set in their library. The caller needs edit access, and can
// remove skills they can't see. Skills not in the set succeed. The skills, their
// sharing, and separate library entries are unchanged. Partial successes remain
// applied; inspect FailedSkills on error. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.items.remove
func (api *Client) RemoveSlackbotSkillsFromSkillSet(skillSetID string, skillIDs []string) (*SlackbotSkillSetItemsResponse, error) {
	return api.RemoveSlackbotSkillsFromSkillSetContext(context.Background(), skillSetID, skillIDs)
}

// RemoveSlackbotSkillsFromSkillSetContext removes skills from a skill set with a custom context.
func (api *Client) RemoveSlackbotSkillsFromSkillSetContext(ctx context.Context, skillSetID string, skillIDs []string) (*SlackbotSkillSetItemsResponse, error) {
	return api.slackbotSkillSetItems(ctx, "slackbot.skillSets.items.remove", skillSetID, skillIDs)
}

func (api *Client) slackbotSkillSetItems(ctx context.Context, method, skillSetID string, skillIDs []string) (*SlackbotSkillSetItemsResponse, error) {
	ids, err := json.Marshal(append([]string{}, skillIDs...))
	if err != nil {
		return nil, err
	}
	values := url.Values{"token": {api.token}, "skill_set_id": {skillSetID}, "skill_ids": {string(ids)}}
	response := &SlackbotSkillSetItemsResponse{}
	if err := api.postMethod(ctx, method, values, response); err != nil {
		return nil, err
	}
	return response, response.Err()
}

// AddSlackbotSkillSetToLibrary adds a skill set to the caller's library, giving
// them the skills in it they can already view, now and as skills are added. It
// doesn't copy, share, or grant access to skills, and skills the caller turned
// off stay off. The set must be visible to the caller and in their organization.
// Already-added sets succeed. With a bot token, this changes the bot's own
// library. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.library.add
func (api *Client) AddSlackbotSkillSetToLibrary(skillSetID string) error {
	return api.AddSlackbotSkillSetToLibraryContext(context.Background(), skillSetID)
}

// AddSlackbotSkillSetToLibraryContext adds a skill set to the library with a custom context.
func (api *Client) AddSlackbotSkillSetToLibraryContext(ctx context.Context, skillSetID string) error {
	response := &SlackResponse{}
	values := url.Values{"token": {api.token}, "skill_set_id": {skillSetID}}
	if err := api.postMethod(ctx, "slackbot.skillSets.library.add", values, response); err != nil {
		return err
	}
	return response.Err()
}

// RemoveSlackbotSkillSetFromLibrary removes a skill set from the caller's
// library. Skills added separately, other sets, and org-enabled skills are kept,
// and the set isn't deleted or unshared. The caller must still see the set: one
// they've lost access to returns skill_set_not_found and stays in the library.
// Sets not in the library succeed. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.library.remove
func (api *Client) RemoveSlackbotSkillSetFromLibrary(skillSetID string) error {
	return api.RemoveSlackbotSkillSetFromLibraryContext(context.Background(), skillSetID)
}

// RemoveSlackbotSkillSetFromLibraryContext removes a skill set from the library with a custom context.
func (api *Client) RemoveSlackbotSkillSetFromLibraryContext(ctx context.Context, skillSetID string) error {
	response := &SlackResponse{}
	values := url.Values{"token": {api.token}, "skill_set_id": {skillSetID}}
	if err := api.postMethod(ctx, "slackbot.skillSets.library.remove", values, response); err != nil {
		return err
	}
	return response.Err()
}

// DeleteSlackbotSkillSet deletes a skill set and removes it from every library.
// The skills in it, their sharing, and separate library entries for them are
// kept. Only the owner or an admin with permission can delete a set; edit
// access isn't enough. After skill_set_delete_failed the set may already be
// gone, so a retry can return skill_set_not_found. Requires skills:write.
//
// Slack API docs: https://docs.slack.dev/reference/methods/slackbot.skillSets.delete
func (api *Client) DeleteSlackbotSkillSet(skillSetID string) error {
	return api.DeleteSlackbotSkillSetContext(context.Background(), skillSetID)
}

// DeleteSlackbotSkillSetContext deletes a skill set with a custom context.
func (api *Client) DeleteSlackbotSkillSetContext(ctx context.Context, skillSetID string) error {
	response := &SlackResponse{}
	values := url.Values{"token": {api.token}, "skill_set_id": {skillSetID}}
	if err := api.postMethod(ctx, "slackbot.skillSets.delete", values, response); err != nil {
		return err
	}
	return response.Err()
}
