package slack

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The deploy example from the question block reference.
const questionBlockDocsPayload = `{
	"type": "question",
	"block_id": "deploy_questions",
	"questions": [
		{
			"question": "Which environment should I deploy the web app to?",
			"header": "Environment",
			"options": [
				{
					"label": "Staging",
					"description": "Deploy to staging for the QA team to review.",
					"preview": "slack deploy --env staging"
				},
				{
					"label": "Production",
					"description": "Deploy to production for all customers.",
					"preview": "slack deploy --env production"
				}
			]
		},
		{
			"question": "Which checks should I run before deploying?",
			"header": "Checks",
			"multi_select": true,
			"options": [
				{"label": "Unit tests", "description": "Run the unit test suite."},
				{"label": "Smoke tests", "description": "Run the smoke tests against the deployed app."},
				{"label": "Accessibility audit", "description": "Check the changed pages for accessibility issues."}
			]
		}
	]
}`

func deployQuestionBlock() *QuestionBlock {
	return NewQuestionBlock([]Question{
		NewQuestion("Environment", "Which environment should I deploy the web app to?",
			QuestionOption{Label: "Staging", Description: "Deploy to staging for the QA team to review.", Preview: "slack deploy --env staging"},
			QuestionOption{Label: "Production", Description: "Deploy to production for all customers.", Preview: "slack deploy --env production"},
		),
		NewMultiSelectQuestion("Checks", "Which checks should I run before deploying?",
			QuestionOption{Label: "Unit tests", Description: "Run the unit test suite."},
			QuestionOption{Label: "Smoke tests", Description: "Run the smoke tests against the deployed app."},
			QuestionOption{Label: "Accessibility audit", Description: "Check the changed pages for accessibility issues."},
		),
	}, QuestionBlockOptionBlockID("deploy_questions"))
}

func TestNewQuestionBlockMatchesDocs(t *testing.T) {
	block := deployQuestionBlock()

	assert.Equal(t, MBTQuestion, block.BlockType())
	assert.Equal(t, "deploy_questions", block.ID())
	require.NoError(t, block.Validate())

	got, err := json.Marshal(block)
	require.NoError(t, err)
	assert.JSONEq(t, questionBlockDocsPayload, string(got))
}

func TestNewQuestionBlockWithNilOption(t *testing.T) {
	assert.NotPanics(t, func() {
		NewQuestionBlock([]Question{}, nil)
	})
}

func TestNewQuestionBlockCopiesInputs(t *testing.T) {
	options := []QuestionOption{{Label: "A"}, {Label: "B"}}
	questions := []Question{NewQuestion("H", "Q?", options...)}
	block := NewQuestionBlock(questions)

	options[0].Label = "changed"
	questions[0].Header = "changed"

	assert.Equal(t, "A", block.Questions[0].Options[0].Label)
	assert.Equal(t, "H", block.Questions[0].Header)
}

func TestQuestionBlockUnmarshalViaBlocks(t *testing.T) {
	var blocks Blocks
	require.NoError(t, json.Unmarshal([]byte("["+questionBlockDocsPayload+"]"), &blocks))
	require.Len(t, blocks.BlockSet, 1)

	block, ok := blocks.BlockSet[0].(*QuestionBlock)
	require.True(t, ok, "expected *QuestionBlock, got %T", blocks.BlockSet[0])
	assert.Equal(t, deployQuestionBlock(), block)
}

func TestQuestionBlockPreservesExplicitEmptyFallback(t *testing.T) {
	payload := `{"type": "question", "questions": [], "fallback": []}`

	var block QuestionBlock
	require.NoError(t, json.Unmarshal([]byte(payload), &block))
	require.NotNil(t, block.Fallback)

	got, err := json.Marshal(block)
	require.NoError(t, err)
	assert.JSONEq(t, payload, string(got))
}

func TestQuestionBlockValidate(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*QuestionBlock)
		err    string
	}{
		{"wrong type", func(b *QuestionBlock) { b.Type = MBTSection }, `type must be "question"`},
		{"long block id", func(b *QuestionBlock) { b.BlockID = strings.Repeat("a", 256) }, "block_id must be at most 255"},
		{"no questions", func(b *QuestionBlock) { b.Questions = nil }, "between 1 and 10"},
		{"too many questions", func(b *QuestionBlock) {
			for i := len(b.Questions); i < 11; i++ {
				b.Questions = append(b.Questions, b.Questions[0])
			}
		}, "between 1 and 10"},
		{"missing question", func(b *QuestionBlock) { b.Questions[0].Question = "" }, "question 0: question is required"},
		{"long question", func(b *QuestionBlock) { b.Questions[0].Question = strings.Repeat("é", 501) }, "at most 500"},
		{"missing header", func(b *QuestionBlock) { b.Questions[1].Header = "" }, "question 1: header is required"},
		{"long header", func(b *QuestionBlock) { b.Questions[0].Header = strings.Repeat("a", 31) }, "at most 30"},
		{"duplicate question", func(b *QuestionBlock) { b.Questions[1].Question = b.Questions[0].Question }, "is not unique"},
		{"duplicate header", func(b *QuestionBlock) { b.Questions[1].Header = b.Questions[0].Header }, "is not unique"},
		{"one option", func(b *QuestionBlock) { b.Questions[0].Options = b.Questions[0].Options[:1] }, "between 2 and 10"},
		{"missing label", func(b *QuestionBlock) { b.Questions[0].Options[1].Label = "" }, "option 1: label is required"},
		{"long label", func(b *QuestionBlock) { b.Questions[0].Options[0].Label = strings.Repeat("a", 76) }, "at most 75"},
		{"duplicate label", func(b *QuestionBlock) { b.Questions[1].Options[2].Label = "Unit tests" }, `label "Unit tests" is not unique`},
		{"long description", func(b *QuestionBlock) { b.Questions[0].Options[0].Description = strings.Repeat("a", 201) }, "at most 200"},
		{"long preview", func(b *QuestionBlock) { b.Questions[0].Options[0].Preview = strings.Repeat("a", 2001) }, "at most 2000"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			block := deployQuestionBlock()
			tt.mutate(block)
			err := block.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.err)
		})
	}
}

func TestBlockActionQuestionAnswers(t *testing.T) {
	// The submit action from the question block reference.
	payload := `{
		"type": "block_actions",
		"actions": [{
			"type": "button",
			"action_id": "ask_user_question_submit",
			"block_id": "deploy_questions",
			"text": {"type": "plain_text", "text": "Submit"},
			"value": "{\"Which environment should I deploy the web app to?\":\"Staging\",\"Which checks should I run before deploying?\":\"Unit tests, Smoke tests\"}"
		}]
	}`

	var callback InteractionCallback
	require.NoError(t, json.Unmarshal([]byte(payload), &callback))
	require.Len(t, callback.ActionCallback.BlockActions, 1)

	answers, err := callback.ActionCallback.BlockActions[0].QuestionAnswers()
	require.NoError(t, err)
	assert.Equal(t, map[string]string{
		"Which environment should I deploy the web app to?": "Staging",
		"Which checks should I run before deploying?":       "Unit tests, Smoke tests",
	}, answers)
}

func TestBlockActionQuestionAnswersErrors(t *testing.T) {
	_, err := BlockAction{ActionID: "other", Value: "{}"}.QuestionAnswers()
	require.ErrorContains(t, err, "not a question block submit action")

	_, err = BlockAction{ActionID: QuestionBlockSubmitActionID, Value: "not json"}.QuestionAnswers()
	assert.ErrorContains(t, err, "decode question block answers")
}
