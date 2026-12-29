package slack

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInputBlockUnmarshalJSONElementErrors(t *testing.T) {
	for _, tt := range []struct {
		name    string
		element string
	}{
		{"array", `,"element":[]`},
		{"string", `,"element":"invalid"`},
		{"number", `,"element":42`},
		{"boolean", `,"element":false`},
		{"numeric type", `,"element":{"type":42}`},
		{"array type", `,"element":{"type":[]}`},
		{"object type", `,"element":{"type":{}}`},
		{"boolean type", `,"element":{"type":true}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inputJSON := fmt.Sprintf(`{"type":"input","label":{"type":"plain_text","text":"Name"}%s}`, tt.element)
			for _, decoder := range []struct {
				name    string
				payload string
				target  any
			}{
				{"InputBlock", inputJSON, &InputBlock{}},
				{"Blocks", "[" + inputJSON + "]", &Blocks{}},
			} {
				t.Run(decoder.name, func(t *testing.T) {
					err := json.Unmarshal([]byte(decoder.payload), decoder.target)
					require.Error(t, err)
					var typeErr *json.UnmarshalTypeError
					assert.ErrorAs(t, err, &typeErr)
				})
			}
		})
	}
}

func TestInputBlockUnmarshalJSONWithoutElement(t *testing.T) {
	for _, tt := range []struct {
		name    string
		payload string
	}{
		{"null", `null`},
		{"empty object", `{}`},
		{"missing element", `{"type":"input","label":{"type":"plain_text","text":"Name"}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var input InputBlock
			require.NoError(t, json.Unmarshal([]byte(tt.payload), &input))
			assert.Nil(t, input.Element)

			var blocks Blocks
			require.NoError(t, json.Unmarshal([]byte("["+tt.payload+"]"), &blocks))
			require.Len(t, blocks.BlockSet, 1)
		})
	}
}

func TestWorkflowButtonBlockElementUnmarshal(t *testing.T) {
	workflowButtonJSON := `{
		"type": "workflow_button",
		"text": {"type": "plain_text", "text": "Run Workflow"},
		"workflow": {"trigger": {"url": "https://slack.com/shortcuts/Ft0123ABC/xyz"}},
		"action_id": "start_workflow"
	}`

	t.Run("BlockElements", func(t *testing.T) {
		elementsJSON := fmt.Sprintf("[%s]", workflowButtonJSON)
		var elements BlockElements
		err := json.Unmarshal([]byte(elementsJSON), &elements)
		require.NoError(t, err)
		require.Len(t, elements.ElementSet, 1)
		require.IsType(t, &WorkflowButtonBlockElement{}, elements.ElementSet[0])

		wb := elements.ElementSet[0].(*WorkflowButtonBlockElement)
		assert.Equal(t, METWorkflowButton, wb.Type)
		assert.Equal(t, "Run Workflow", wb.Text.Text)
		assert.Equal(t, "start_workflow", wb.ActionID)
		assert.Equal(t, "https://slack.com/shortcuts/Ft0123ABC/xyz", wb.Workflow.Trigger.URL)
	})

	t.Run("InputBlock", func(t *testing.T) {
		inputJSON := fmt.Sprintf(`{
			"type": "input",
			"label": {"type": "plain_text", "text": "Workflow"},
			"element": %s
		}`, workflowButtonJSON)
		var input InputBlock
		err := json.Unmarshal([]byte(inputJSON), &input)
		require.NoError(t, err)
		require.NotNil(t, input.Element)
		assert.IsType(t, &WorkflowButtonBlockElement{}, input.Element)
	})

	t.Run("Accessory", func(t *testing.T) {
		var accessory Accessory
		err := json.Unmarshal([]byte(workflowButtonJSON), &accessory)
		require.NoError(t, err)
		require.NotNil(t, accessory.WorkflowButtonElement)
		assert.Equal(t, METWorkflowButton, accessory.WorkflowButtonElement.Type)
	})
}

// TestAllBlockElementTypesUnmarshal ensures every known MET* element type can be
// unmarshalled through BlockElements.UnmarshalJSON without error. This test acts
// as a safety net: when a new element type constant is added to block_element.go
// but its case is not added to the switch statement, this test will fail.
func TestAllBlockElementTypesUnmarshal(t *testing.T) {
	allTypes := []string{
		string(METCheckboxGroups),
		string(METImage),
		string(METButton),
		string(METOverflow),
		string(METDatepicker),
		string(METTimepicker),
		string(METDatetimepicker),
		string(METPlainTextInput),
		string(METRadioButtons),
		string(METRichTextInput),
		string(METEmailTextInput),
		string(METURLTextInput),
		string(METNumber),
		string(METFileInput),
		string(METFeedbackButtons),
		string(METIconButton),
		string(METWorkflowButton),
		OptTypeStatic,
		OptTypeExternal,
		OptTypeUser,
		OptTypeConversations,
		OptTypeChannels,
		MultiOptTypeStatic,
		MultiOptTypeExternal,
		MultiOptTypeUser,
		MultiOptTypeConversations,
		MultiOptTypeChannels,
	}

	for _, typ := range allTypes {
		t.Run(typ, func(t *testing.T) {
			elemJSON := fmt.Sprintf(`[{"type": "%s"}]`, typ)
			var elements BlockElements
			err := json.Unmarshal([]byte(elemJSON), &elements)
			require.NoError(t, err, "BlockElements.UnmarshalJSON should handle type %q", typ)
			require.Len(t, elements.ElementSet, 1)
		})
	}
}

func TestRichTextUnknownRoundTrip(t *testing.T) {
	input := `{"type":"rich_text","block_id":"b1","elements":[{"type":"rich_text_unknown_type","key":"val"}]}`
	var block RichTextBlock
	err := json.Unmarshal([]byte(input), &block)
	require.NoError(t, err)
	require.Len(t, block.Elements, 1)

	u, ok := block.Elements[0].(*RichTextUnknown)
	require.True(t, ok, "expected *RichTextUnknown")
	assert.Equal(t, RichTextElementType("rich_text_unknown_type"), u.Type)

	out, err := json.Marshal(block)
	require.NoError(t, err)

	var roundTripped map[string]any
	err = json.Unmarshal(out, &roundTripped)
	require.NoError(t, err)
	elems := roundTripped["elements"].([]any)
	elem := elems[0].(map[string]any)
	assert.Equal(t, "rich_text_unknown_type", elem["type"])
	assert.Equal(t, "val", elem["key"])
}

func TestRichTextSectionUnknownElementRoundTrip(t *testing.T) {
	input := `{"type":"rich_text_section","elements":[{"type":"unknown_elem","data":42}]}`
	var section RichTextSection
	err := json.Unmarshal([]byte(input), &section)
	require.NoError(t, err)
	require.Len(t, section.Elements, 1)

	_, ok := section.Elements[0].(*RichTextSectionUnknownElement)
	require.True(t, ok, "expected *RichTextSectionUnknownElement")

	out, err := json.Marshal(section)
	require.NoError(t, err)

	var roundTripped map[string]any
	err = json.Unmarshal(out, &roundTripped)
	require.NoError(t, err)
	elems := roundTripped["elements"].([]any)
	elem := elems[0].(map[string]any)
	assert.Equal(t, "unknown_elem", elem["type"])
	assert.Equal(t, float64(42), elem["data"]) //nolint:testifylint // This JSON integer is exact; also verify its decoded type.
}

// TestAllAccessoryTypesRoundTrip checks value and pointer construction and JSON
// round trips for the known accessory types.
func TestAllAccessoryTypesRoundTrip(t *testing.T) {
	text := NewTextBlockObject("plain_text", "test", false, false)
	workflow := &Workflow{Trigger: &WorkflowTrigger{URL: "https://example.com"}}

	cases := []struct {
		name    string
		element BlockElement
		check   func(t *testing.T, a *Accessory)
	}{
		{"image", &ImageBlockElement{Type: METImage}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.ImageElement)
		}},
		{"button", &ButtonBlockElement{Type: METButton}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.ButtonElement)
		}},
		{"overflow", &OverflowBlockElement{Type: METOverflow}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.OverflowElement)
		}},
		{"datepicker", &DatePickerBlockElement{Type: METDatepicker}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.DatePickerElement)
		}},
		{"timepicker", &TimePickerBlockElement{Type: METTimepicker}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.TimePickerElement)
		}},
		{"plain_text_input", &PlainTextInputBlockElement{Type: METPlainTextInput}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.PlainTextInputElement)
		}},
		{"rich_text_input", &RichTextInputBlockElement{Type: METRichTextInput}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.RichTextInputElement)
		}},
		{"radio_buttons", &RadioButtonsBlockElement{Type: METRadioButtons}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.RadioButtonsElement)
		}},
		{"static_select", &SelectBlockElement{Type: OptTypeStatic}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.SelectElement)
		}},
		{"multi_static_select", &MultiSelectBlockElement{Type: MultiOptTypeStatic}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.MultiSelectElement)
		}},
		{"checkboxes", &CheckboxGroupsBlockElement{Type: METCheckboxGroups}, func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.CheckboxGroupsBlockElement)
		}},
		{"workflow_button", NewWorkflowButtonBlockElement(text, workflow, "action1"), func(t *testing.T, a *Accessory) {
			t.Helper()
			assert.NotNil(t, a.WorkflowButtonElement)
		}},
	}

	var unmarshalled Accessory
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			accessory := NewAccessory(tc.element)
			if value, ok := reflect.TypeAssert[BlockElement](reflect.ValueOf(tc.element).Elem()); ok {
				require.Equal(t, accessory, NewAccessory(value))
			}

			data, err := json.Marshal(accessory)
			require.NoError(t, err, "Marshal failed for %s", tc.name)

			err = json.Unmarshal(data, &unmarshalled)
			require.NoError(t, err, "Unmarshal failed for %s", tc.name)

			tc.check(t, &unmarshalled)
			require.Equal(t, *accessory, unmarshalled)
			encoded, err := json.Marshal(&unmarshalled)
			require.NoError(t, err)
			require.JSONEq(t, string(data), string(encoded))
		})
	}
}

func TestNewAccessoryUnknownElementValue(t *testing.T) {
	element := UnknownBlockElement{Type: "future"}
	require.Equal(t, &Accessory{UnknownElement: &element}, NewAccessory(element))
}

func TestAccessoryUnmarshalInvalidInput(t *testing.T) {
	const original = `{"type":"image","image_url":"https://example.com/old.png","alt_text":"old image"}`
	for _, test := range []struct {
		name  string
		input string
	}{
		{"invalid JSON", `{"type":`},
		{"invalid type", `{"type":42}`},
		{"image", `{"type":"image","alt_text":"new image","image_url":42}`},
		{"button", `{"type":"button","text":42}`},
		{"overflow", `{"type":"overflow","options":42}`},
		{"datepicker", `{"type":"datepicker","initial_date":42}`},
		{"timepicker", `{"type":"timepicker","initial_time":42}`},
		{"plain text input", `{"type":"plain_text_input","action_id":42}`},
		{"rich text input", `{"type":"rich_text_input","action_id":42}`},
		{"radio buttons", `{"type":"radio_buttons","options":42}`},
		{"select", `{"type":"static_select","options":42}`},
		{"multi select", `{"type":"multi_static_select","options":42}`},
		{"checkboxes", `{"type":"checkboxes","options":42}`},
		{"workflow button", `{"type":"workflow_button","workflow":42}`},
		{"unknown", `{"type":"future","elements":42}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var accessory Accessory
			require.NoError(t, json.Unmarshal([]byte(original), &accessory))

			require.Error(t, json.Unmarshal([]byte(test.input), &accessory))
		})
	}
}

func TestAccessoryUnmarshalNullAndUnknown(t *testing.T) {
	for _, test := range []struct {
		name  string
		input string
		want  Accessory
	}{
		{"null", `null`, Accessory{UnknownElement: &UnknownBlockElement{}}},
		{"legacy wrapper", `{"accessory":null}`, Accessory{ButtonElement: &ButtonBlockElement{Type: METButton}}},
		{"unknown", `{"type":"future"}`, Accessory{UnknownElement: &UnknownBlockElement{Type: "future"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			accessory := Accessory{ButtonElement: &ButtonBlockElement{Type: METButton}}
			require.NoError(t, json.Unmarshal([]byte(test.input), &accessory))
			require.Equal(t, test.want, accessory)
		})
	}
}

func TestNewAccessoryUnsupportedElementTypes(t *testing.T) {
	text := NewTextBlockObject(PlainTextType, "label", false, false)
	for _, element := range []BlockElement{
		NewDateTimePickerBlockElement("action"),
		NewEmailTextInputBlockElement(text, "action"),
		NewURLTextInputBlockElement(text, "action"),
		NewNumberInputBlockElement(text, "action", false),
		NewFileInputBlockElement("action"),
		NewFeedbackButtonsBlockElement("action", nil, nil),
		NewIconButtonBlockElement("trash", text, "action"),
	} {
		accessory := NewAccessory(element)
		require.NotNil(t, accessory.UnknownElement, "element type %s", element.ElementType())
		assert.Equal(t, element.ElementType(), accessory.UnknownElement.Type)
	}

	assert.Equal(t, &Accessory{}, NewAccessory(nil))
}
