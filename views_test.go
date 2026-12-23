package slack

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/slack-go/slack/internal/errorsx"
)

var dummySlackErr = errorsx.String("dummy_error_from_slack")

type viewsHandler struct {
	rawResponse string
}

func (h *viewsHandler) handler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(h.rawResponse))
}

func TestValidateUniqueBlockID(t *testing.T) {
	input := InputBlock{BlockID: "name"}
	for _, tt := range []struct {
		name   string
		blocks []Block
		valid  bool
	}{
		{"duplicate values", []Block{input, input}, false},
		{"mixed duplicates", []Block{input, &input}, false},
		{"distinct IDs", []Block{input, &InputBlock{BlockID: "email"}}, true},
		{"empty IDs", []Block{InputBlock{}, &InputBlock{}}, true},
		{"nil input", []Block{(*InputBlock)(nil), input}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			view := ModalViewRequest{Blocks: Blocks{BlockSet: tt.blocks}}
			assert.Equal(t, tt.valid, ValidateUniqueBlockID(view))
		})
	}
}

func TestSlack_OpenView(t *testing.T) {
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	cases := []struct {
		caseName         string
		triggerID        string
		modalViewRequest ModalViewRequest
		rawResp          string
		expectedResp     *ViewResponse
		expectedErr      error
	}{
		{
			caseName:         "pass empty trigger_id",
			triggerID:        "",
			modalViewRequest: ModalViewRequest{},
			rawResp:          "",
			expectedResp:     nil,
			expectedErr:      ErrParametersMissing,
		},
		{
			caseName:  "raise an error for not having a unique block id",
			triggerID: "dummy_trigger_id",
			modalViewRequest: ModalViewRequest{
				Blocks: Blocks{
					BlockSet: []Block{
						&InputBlock{
							BlockID: "example",
						},
						&InputBlock{
							BlockID: "example",
						},
					},
				},
			},
			rawResp:      "",
			expectedResp: nil,
			expectedErr:  ErrBlockIDNotUnique,
		},
		{
			caseName:  "allow multiple blocks with empty block IDs",
			triggerID: "dummy_trigger_id",
			modalViewRequest: ModalViewRequest{
				Blocks: Blocks{
					BlockSet: []Block{
						&InputBlock{BlockID: ""},
						&InputBlock{BlockID: ""},
					},
				},
			},
			rawResp:      `{"ok": true, "view": {}}`,
			expectedResp: &ViewResponse{SlackResponse{Ok: true}, View{}},
			expectedErr:  nil,
		},
		{
			caseName:         "raise an error from Slack API",
			triggerID:        "dummy_trigger_id",
			modalViewRequest: ModalViewRequest{},
			rawResp: `{
				"ok": false,
				"error": "dummy_error_from_slack",
				"response_metadata": {
					"warnings": [
						"missing_charset"
					],
					"messages": [
						"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"
					]
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    false,
					Error: dummySlackErr.Error(),
					ResponseMetadata: ResponseMetadata{
						Messages: []string{"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"},
						Warnings: []string{"missing_charset"},
					},
				},
				View{},
			},
			expectedErr: dummySlackErr,
		},
		{
			caseName:         "success",
			triggerID:        "dummy_trigger_id",
			modalViewRequest: ModalViewRequest{},
			rawResp: `{
				"ok": true,
				"view": {
					"id": "VMHU10V25",
					"team_id": "T8N4K1JN",
					"type": "modal",
					"title": {
						"type": "plain_text",
						"text": "Quite a plain modal"
					},
					"submit": {
						"type": "plain_text",
						"text": "Create"
					},
					"blocks": [
						{
							"type": "input",
							"block_id": "a_block_id",
							"label": {
								"type": "plain_text",
								"text": "A simple label"
							},
							"optional": false,
							"element": {
								"type": "plain_text_input",
								"placeholder": {
									"type": "plain_text",
									"text": "Placeholder text"
						 		},
								"action_id": "an_action_id"
							}
						}
					],
					"private_metadata": "Shh it is a secret",
					"callback_id": "identify_your_modals",
					"external_id": "",
					"state": {
						"values": {}
					},
					"hash": "156772938.1827394",
					"clear_on_close": false,
					"notify_on_close": false,
					"root_view_id": "VMHU10V25",
					"app_id": "AA4928AQ",
					"bot_id": "BA13894H"
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    true,
					Error: "",
				},
				View{
					ID:     "VMHU10V25",
					Type:   VTModal,
					TeamID: "T8N4K1JN",
					Title: &TextBlockObject{
						Type: PlainTextType,
						Text: "Quite a plain modal",
					},
					Submit: &TextBlockObject{
						Type: PlainTextType,
						Text: "Create",
					},
					CallbackID:      "identify_your_modals",
					PrivateMetadata: "Shh it is a secret",
					State:           &ViewState{},
					Hash:            "156772938.1827394",
					RootViewID:      "VMHU10V25",
					AppID:           "AA4928AQ",
					BotID:           "BA13894H",
					Blocks: Blocks{
						BlockSet: []Block{
							NewInputBlock(
								"a_block_id",
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple label",
								},
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple hint",
								},
								NewPlainTextInputBlockElement(
									&TextBlockObject{
										Type: PlainTextType,
										Text: "Placeholder text",
									},
									"an_action_id",
								)),
						},
					},
				},
			},
			expectedErr: nil,
		},
	}

	h := &viewsHandler{}
	http.HandleFunc("/views.open", h.handler)
	for _, c := range cases {
		t.Run(c.caseName, func(t *testing.T) {
			h.rawResponse = c.rawResp

			resp, err := api.OpenView(c.triggerID, c.modalViewRequest)
			if c.expectedErr == nil && err != nil {
				t.Fatalf("unexpected error: %s\n", err)
			}
			if c.expectedErr != nil && err == nil {
				t.Fatalf("expected %s, but did not raise an error", c.expectedErr)
			}
			if c.expectedErr != nil && err != nil && c.expectedErr.Error() != err.Error() {
				t.Fatalf("expected %s as error but got %s\n", c.expectedErr, err)
			}
			if c.expectedResp == nil {
				require.Nil(t, resp)
				return
			}
			require.NotNil(t, resp)
			if !reflect.DeepEqual(resp.ResponseMetadata.Messages, c.expectedResp.ResponseMetadata.Messages) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Messages, resp.ResponseMetadata.Messages)
			}
			if !reflect.DeepEqual(resp.ResponseMetadata.Warnings, c.expectedResp.ResponseMetadata.Warnings) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Warnings, resp.ResponseMetadata.Warnings)
			}
		})
	}
}

func TestSlack_View_PublishView(t *testing.T) {
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	cases := []struct {
		caseName     string
		userID       string
		rawResp      string
		expectedResp *ViewResponse
		expectedErr  error
	}{
		{
			caseName:     "pass empty user_id",
			userID:       "",
			rawResp:      "",
			expectedResp: nil,
			expectedErr:  ErrParametersMissing,
		},
		{
			caseName: "raise an error from Slack API",
			userID:   "dummy_user_id",
			rawResp: `{
				"ok": false,
				"error": "dummy_error_from_slack",
				"response_metadata": {
					"warnings": [
						"missing_charset"
					],
					"messages": [
						"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"
					]
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    false,
					Error: dummySlackErr.Error(),
					ResponseMetadata: ResponseMetadata{
						Messages: []string{"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"},
						Warnings: []string{"missing_charset"},
					},
				},
				View{},
			},
			expectedErr: dummySlackErr,
		},
		{
			caseName: "success",
			userID:   "dummy_user_id",
			rawResp: `{
				"ok": true,
				"view": {
					"id": "VMHU10V25",
					"team_id": "T8N4K1JN",
					"type": "home",
					"close": null,
					"submit": null,
					"blocks": [
						{
							"type": "input",
							"block_id": "a_block_id",
							"label": {
								"type": "plain_text",
								"text": "A simple label"
							},
							"optional": false,
							"element": {
								"type": "plain_text_input",
								"placeholder": {
									"type": "plain_text",
									"text": "Placeholder text"
						 		},
								"action_id": "an_action_id"
							}
						}
					],
					"private_metadata": "Shh it is a secret",
					"callback_id": "identify_your_home_tab",
					"state": {
						"values": {}
					},
					"hash": "156772938.1827394",
					"clear_on_close": false,
					"notify_on_close": false,
					"root_view_id": "VMHU10V25",
					"previous_view_id": null,
					"app_id": "AA4928AQ",
					"external_id": "",
					"bot_id": "BA13894H"
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    true,
					Error: "",
				},
				View{
					ID:              "VMHU10V25",
					Type:            VTHomeTab,
					TeamID:          "T8N4K1JN",
					CallbackID:      "identify_your_home_tab",
					PrivateMetadata: "Shh it is a secret",
					State:           &ViewState{},
					Hash:            "156772938.1827394",
					RootViewID:      "VMHU10V25",
					AppID:           "AA4928AQ",
					BotID:           "BA13894H",
					Blocks: Blocks{
						BlockSet: []Block{
							NewInputBlock(
								"a_block_id",
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple label",
								},
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple hint",
								},
								NewPlainTextInputBlockElement(
									&TextBlockObject{
										Type: PlainTextType,
										Text: "Placeholder text",
									},
									"an_action_id",
								)),
						},
					},
				},
			},
			expectedErr: nil,
		},
	}

	h := &viewsHandler{}
	http.HandleFunc("/views.publish", h.handler)
	for _, c := range cases {
		t.Run(c.caseName, func(t *testing.T) {
			h.rawResponse = c.rawResp

			resp, err := api.PublishView(c.userID, HomeTabViewRequest{}, "dummy_hash")
			if c.expectedErr == nil && err != nil {
				t.Fatalf("unexpected error: %s\n", err)
			}
			if c.expectedErr != nil && err == nil {
				t.Fatalf("expected %s, but did not raise an error", c.expectedErr)
			}
			if c.expectedErr != nil && err != nil && c.expectedErr.Error() != err.Error() {
				t.Fatalf("expected %s as error but got %s\n", c.expectedErr, err)
			}
			if c.expectedResp == nil {
				require.Nil(t, resp)
				return
			}
			require.NotNil(t, resp)
			if !reflect.DeepEqual(resp.ResponseMetadata.Messages, c.expectedResp.ResponseMetadata.Messages) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Messages, resp.ResponseMetadata.Messages)
			}
			if !reflect.DeepEqual(resp.ResponseMetadata.Warnings, c.expectedResp.ResponseMetadata.Warnings) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Warnings, resp.ResponseMetadata.Warnings)
			}
		})
	}
}

func TestSlack_PushView(t *testing.T) {
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	cases := []struct {
		caseName     string
		triggerID    string
		rawResp      string
		expectedResp *ViewResponse
		expectedErr  error
	}{
		{
			caseName:     "pass empty trigger_id",
			triggerID:    "",
			rawResp:      "",
			expectedResp: nil,
			expectedErr:  ErrParametersMissing,
		},
		{
			caseName:  "raise an error from Slack API",
			triggerID: "dummy_trigger_id",
			rawResp: `{
				"ok": false,
				"error": "dummy_error_from_slack",
				"response_metadata": {
					"warnings": [
						"missing_charset"
					],
					"messages": [
						"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"
					]
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    false,
					Error: dummySlackErr.Error(),
					ResponseMetadata: ResponseMetadata{
						Messages: []string{"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"},
						Warnings: []string{"missing_charset"},
					},
				},
				View{},
			},
			expectedErr: dummySlackErr,
		},
		{
			caseName:  "success",
			triggerID: "dummy_trigger_id",
			rawResp: `{
				"ok": true,
				"view": {
					"id": "VMHU10V25",
					"team_id": "T8N4K1JN",
					"type": "modal",
					"title": {
						"type": "plain_text",
						"text": "Quite a plain modal"
					},
					"submit": {
						"type": "plain_text",
						"text": "Create"
					},
					"blocks": [
						{
							"type": "input",
							"block_id": "a_block_id",
							"label": {
								"type": "plain_text",
								"text": "A simple label"
							},
							"optional": false,
							"element": {
								"type": "plain_text_input",
								"placeholder": {
									"type": "plain_text",
									"text": "Placeholder text"
						 		},
								"action_id": "an_action_id"
							}
						}
					],
					"private_metadata": "Shh it is a secret",
					"callback_id": "identify_your_modals",
					"external_id": "",
					"state": {
						"values": {}
					},
					"hash": "156772938.1827394",
					"clear_on_close": false,
					"notify_on_close": false,
					"root_view_id": "VMHU10V25",
					"app_id": "AA4928AQ",
					"bot_id": "BA13894H"
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    true,
					Error: "",
				},
				View{
					ID:     "VMHU10V25",
					Type:   VTModal,
					TeamID: "T8N4K1JN",
					Title: &TextBlockObject{
						Type: PlainTextType,
						Text: "Quite a plain modal",
					},
					Submit: &TextBlockObject{
						Type: PlainTextType,
						Text: "Create",
					},
					CallbackID:      "identify_your_modals",
					PrivateMetadata: "Shh it is a secret",
					State:           &ViewState{},
					Hash:            "156772938.1827394",
					RootViewID:      "VMHU10V25",
					AppID:           "AA4928AQ",
					BotID:           "BA13894H",
					Blocks: Blocks{
						BlockSet: []Block{
							NewInputBlock(
								"a_block_id",
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple label",
								},
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple hint",
								},
								NewPlainTextInputBlockElement(
									&TextBlockObject{
										Type: PlainTextType,
										Text: "Placeholder text",
									},
									"an_action_id",
								)),
						},
					},
				},
			},
			expectedErr: nil,
		},
	}

	h := &viewsHandler{}
	http.HandleFunc("/views.push", h.handler)
	for _, c := range cases {
		t.Run(c.caseName, func(t *testing.T) {
			h.rawResponse = c.rawResp

			resp, err := api.PushView(c.triggerID, ModalViewRequest{})
			if c.expectedErr == nil && err != nil {
				t.Fatalf("unexpected error: %s\n", err)
			}
			if c.expectedErr != nil && err == nil {
				t.Fatalf("expected %s, but did not raise an error", c.expectedErr)
			}
			if c.expectedErr != nil && err != nil && c.expectedErr.Error() != err.Error() {
				t.Fatalf("expected %s as error but got %s\n", c.expectedErr, err)
			}
			if c.expectedResp == nil {
				require.Nil(t, resp)
				return
			}
			require.NotNil(t, resp)
			if !reflect.DeepEqual(resp.ResponseMetadata.Messages, c.expectedResp.ResponseMetadata.Messages) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Messages, resp.ResponseMetadata.Messages)
			}
			if !reflect.DeepEqual(resp.ResponseMetadata.Warnings, c.expectedResp.ResponseMetadata.Warnings) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Warnings, resp.ResponseMetadata.Warnings)
			}
		})
	}
}

func TestSlack_UpdateView(t *testing.T) {
	once.Do(startServer)
	api := New("testing-token", OptionAPIURL("http://"+serverAddr+"/"))

	cases := []struct {
		caseName     string
		externalID   string
		viewID       string
		rawResp      string
		expectedResp *ViewResponse
		expectedErr  error
	}{
		{
			caseName:     "pass empty external_id and empty view_id",
			externalID:   "",
			viewID:       "",
			rawResp:      "",
			expectedResp: nil,
			expectedErr:  ErrParametersMissing,
		},
		{
			caseName:   "raise an error from Slack API",
			externalID: "dummy_external_id",
			viewID:     "",
			rawResp: `{
				"ok": false,
				"error": "dummy_error_from_slack",
				"response_metadata": {
					"warnings": [
						"missing_charset"
					],
					"messages": [
						"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"
					]
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    false,
					Error: dummySlackErr.Error(),
					ResponseMetadata: ResponseMetadata{
						Messages: []string{"[WARN] A Content-Type HTTP header was presented but did not declare a charset, such as a 'utf-8'"},
						Warnings: []string{"missing_charset"},
					},
				},
				View{},
			},
			expectedErr: dummySlackErr,
		},
		{
			caseName:   "success",
			externalID: "",
			viewID:     "dummy_view_id",
			rawResp: `{
				"ok": true,
				"view": {
					"id": "VMHU10V25",
					"team_id": "T8N4K1JN",
					"type": "modal",
					"title": {
						"type": "plain_text",
						"text": "Quite a plain modal"
					},
					"submit": {
						"type": "plain_text",
						"text": "Create"
					},
					"blocks": [
						{
							"type": "input",
							"block_id": "a_block_id",
							"label": {
								"type": "plain_text",
								"text": "A simple label"
							},
							"optional": false,
							"element": {
								"type": "plain_text_input",
								"placeholder": {
									"type": "plain_text",
									"text": "Placeholder text"
						 		},
								"action_id": "an_action_id"
							}
						}
					],
					"private_metadata": "Shh it is a secret",
					"callback_id": "identify_your_modals",
					"external_id": "",
					"state": {
						"values": {}
					},
					"hash": "156772938.1827394",
					"clear_on_close": false,
					"notify_on_close": false,
					"root_view_id": "VMHU10V25",
					"app_id": "AA4928AQ",
					"bot_id": "BA13894H"
				}
			}`,
			expectedResp: &ViewResponse{
				SlackResponse{
					Ok:    true,
					Error: "",
				},
				View{
					ID:     "VMHU10V25",
					Type:   VTModal,
					TeamID: "T8N4K1JN",
					Title: &TextBlockObject{
						Type: PlainTextType,
						Text: "Quite a plain modal",
					},
					Submit: &TextBlockObject{
						Type: PlainTextType,
						Text: "Create",
					},
					CallbackID:      "identify_your_modals",
					PrivateMetadata: "Shh it is a secret",
					State:           &ViewState{},
					Hash:            "156772938.1827394",
					RootViewID:      "VMHU10V25",
					AppID:           "AA4928AQ",
					BotID:           "BA13894H",
					Blocks: Blocks{
						BlockSet: []Block{
							NewInputBlock(
								"a_block_id",
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple label",
								},
								&TextBlockObject{
									Type: PlainTextType,
									Text: "A simple hint",
								},
								NewPlainTextInputBlockElement(
									&TextBlockObject{
										Type: PlainTextType,
										Text: "Placeholder text",
									},
									"an_action_id",
								)),
						},
					},
				},
			},
			expectedErr: nil,
		},
	}

	h := &viewsHandler{}
	http.HandleFunc("/views.update", h.handler)
	for _, c := range cases {
		t.Run(c.caseName, func(t *testing.T) {
			h.rawResponse = c.rawResp

			resp, err := api.UpdateView(ModalViewRequest{}, c.externalID, "dummy_hash", c.viewID)
			if c.expectedErr == nil && err != nil {
				t.Fatalf("unexpected error: %s\n", err)
			}
			if c.expectedErr != nil && err == nil {
				t.Fatalf("expected %s, but did not raise an error", c.expectedErr)
			}
			if c.expectedErr != nil && err != nil && c.expectedErr.Error() != err.Error() {
				t.Fatalf("expected %s as error but got %s\n", c.expectedErr, err)
			}
			if c.expectedResp == nil {
				require.Nil(t, resp)
				return
			}
			require.NotNil(t, resp)
			if !reflect.DeepEqual(resp.ResponseMetadata.Messages, c.expectedResp.ResponseMetadata.Messages) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Messages, resp.ResponseMetadata.Messages)
			}
			if !reflect.DeepEqual(resp.ResponseMetadata.Warnings, c.expectedResp.ResponseMetadata.Warnings) {
				t.Fatalf("expected:\n\t%v\n but got:\n\t%v\n", c.expectedResp.ResponseMetadata.Warnings, resp.ResponseMetadata.Warnings)
			}
		})
	}
}

func assertViewSubmissionResponse(t *testing.T, resp *ViewSubmissionResponse, encoded string) {
	t.Helper()

	var decoded *ViewSubmissionResponse
	require.NoError(t, json.Unmarshal([]byte(encoded), &decoded))
	assert.Equal(t, decoded, resp)
}

func TestSlack_ClearViewSubmissionResponse(t *testing.T) {
	resp := NewClearViewSubmissionResponse()
	rawResp := `{
		"response_action": "clear"
	}`

	assertViewSubmissionResponse(t, resp, rawResp)
}

func TestSlack_UpdateViewSubmissionResponse(t *testing.T) {
	resp := NewUpdateViewSubmissionResponse(&ModalViewRequest{
		Type:   VTModal,
		Title:  NewTextBlockObject("plain_text", "Test update view submission response", false, false),
		Blocks: Blocks{BlockSet: []Block{NewFileBlock("file_block_id", "external_string", "source_string")}},
	})
	rawResp := `{
		"response_action": "update",
		"view": {
			"type": "modal",
			"title": {
				"type": "plain_text",
				"text": "Test update view submission response",
				"emoji": false
			},
			"blocks": [
				{
					"type": "file",
					"block_id": "file_block_id",
					"external_id": "external_string",
					"source": "source_string"
				}
			]
		}
	}`

	assertViewSubmissionResponse(t, resp, rawResp)
}

func TestSlack_PushViewSubmissionResponse(t *testing.T) {
	resp := NewPushViewSubmissionResponse(&ModalViewRequest{
		Type:  VTModal,
		Title: NewTextBlockObject("plain_text", "Test update view submission response", false, false),
		Blocks: Blocks{
			BlockSet: []Block{
				NewContextBlock(
					"context_block_id",
					NewTextBlockObject("plain_text", "Context text", false, false),
					NewImageBlockElement("image_url", "alt_text"),
				),
			},
		},
	})
	rawResp := `{
		"response_action": "push",
		"view": {
			"type": "modal",
			"title": {
				"type": "plain_text",
				"text": "Test update view submission response",
				"emoji": false
			},
			"blocks": [
				{
					"type": "context",
					"block_id": "context_block_id",
					"elements": [
						{
							"type": "plain_text",
							"text": "Context text",
							"emoji": false
						},
						{
							"type": "image",
							"image_url": "image_url",
							"alt_text": "alt_text"
						}
					]
				}
			]
		}
	}`

	assertViewSubmissionResponse(t, resp, rawResp)
}

func TestSlack_ErrorsViewSubmissionResponse(t *testing.T) {
	resp := NewErrorsViewSubmissionResponse(map[string]string{
		"name_input_block": "Please input a name that's at least 6 characters long",
		"file_input_block": "File exceeded size limit of 5 KB",
	})
	rawResp := `{
		"response_action": "errors",
		"errors": {
			"name_input_block": "Please input a name that's at least 6 characters long",
			"file_input_block": "File exceeded size limit of 5 KB"
		}
	}`

	assertViewSubmissionResponse(t, resp, rawResp)
}

func TestPublishViewContextRequest_HashOmittedWhenNil(t *testing.T) {
	tests := []struct {
		name        string
		hash        *string
		wantHashKey bool
		wantHashVal string
	}{
		{
			name:        "nil hash omits field",
			hash:        nil,
			wantHashKey: false,
		},
		{
			name:        "non-empty hash includes field",
			hash:        new("156772938.1827394"),
			wantHashKey: true,
			wantHashVal: "156772938.1827394",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := PublishViewContextRequest{
				UserID: "U12345",
				View:   HomeTabViewRequest{Type: VTHomeTab},
				Hash:   tt.hash,
			}

			data, err := json.Marshal(req)
			require.NoError(t, err)

			var decoded map[string]any
			err = json.Unmarshal(data, &decoded)
			require.NoError(t, err)

			_, hasHash := decoded["hash"]
			assert.Equal(t, tt.wantHashKey, hasHash, "hash key presence mismatch")

			if tt.wantHashKey {
				assert.Equal(t, tt.wantHashVal, decoded["hash"])
			}
		})
	}
}

func TestSlack_View_RejectsDuplicateBlockIDs(t *testing.T) {
	var requests int
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok": true, "view": {}}`))
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	api := New("testing-token", OptionAPIURL(server.URL+"/"))

	duplicate := Blocks{BlockSet: []Block{
		&InputBlock{BlockID: "example"},
		InputBlock{BlockID: "example"},
	}}
	distinct := Blocks{BlockSet: []Block{
		&InputBlock{BlockID: "example"},
		&InputBlock{BlockID: "other"},
	}}

	for _, tt := range []struct {
		name string
		call func(Blocks) (*ViewResponse, error)
	}{
		{"push", func(b Blocks) (*ViewResponse, error) {
			return api.PushView("dummy_trigger_id", ModalViewRequest{Blocks: b})
		}},
		{"update", func(b Blocks) (*ViewResponse, error) {
			return api.UpdateView(ModalViewRequest{Blocks: b}, "", "dummy_hash", "dummy_view_id")
		}},
		{"publish", func(b Blocks) (*ViewResponse, error) {
			return api.PublishView("dummy_user_id", HomeTabViewRequest{Blocks: b}, "")
		}},
	} {
		t.Run(tt.name+" rejects duplicate block IDs", func(t *testing.T) {
			before := requests
			resp, err := tt.call(duplicate)
			assert.Nil(t, resp)
			assert.Equal(t, ErrBlockIDNotUnique, err)
			assert.Equal(t, before, requests, "no request should reach Slack")
		})

		t.Run(tt.name+" accepts distinct block IDs", func(t *testing.T) {
			resp, err := tt.call(distinct)
			require.NoError(t, err)
			require.NotNil(t, resp)
		})
	}
}
