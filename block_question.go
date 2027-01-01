package slack

import (
	"encoding/json"
	"fmt"
	"unicode/utf8"
)

// QuestionBlockSubmitActionID is the action ID of the block_actions payload Slack sends
// when a user submits a QuestionBlock.
const QuestionBlockSubmitActionID = "ask_user_question_submit"

// QuestionOption is one choice in a Question.
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	// Preview is shown in a code-style panel under the option while it is selected.
	Preview string `json:"preview,omitempty"`
}

// Question is one multiple-choice question in a QuestionBlock. Slack adds an "Other"
// option to every question so the user can type their own answer.
type Question struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multi_select,omitempty"`
}

// NewQuestion returns a single-select question. header is the short label shown
// above the question text.
func NewQuestion(header, question string, options ...QuestionOption) Question {
	return Question{
		Question: question,
		Header:   header,
		Options:  append([]QuestionOption{}, options...),
	}
}

// NewMultiSelectQuestion returns a question that accepts more than one option.
func NewMultiSelectQuestion(header, question string, options ...QuestionOption) Question {
	q := NewQuestion(header, question, options...)
	q.MultiSelect = true
	return q
}

// QuestionAnswer is the answer Slack records for one question after a user submits
// a QuestionBlock.
type QuestionAnswer struct {
	Question        string   `json:"question"`
	Answer          string   `json:"answer"`
	Header          string   `json:"header,omitempty"`
	SelectedOptions []string `json:"selected_options,omitempty"`
	OtherText       string   `json:"other_text,omitempty"`
}

// QuestionBlock asks the user one or more multiple-choice questions in a message.
// Slack sends the answers to the app in a block_actions payload whose action ID is
// QuestionBlockSubmitActionID; read them with BlockAction.QuestionAnswers.
//
// Slack sets Submitted, Answers, AnsweredBy and Fallback. Send Submitted and Answers
// back unchanged when updating an answered message. Slack ignores AnsweredBy and
// Fallback from apps.
//
// Use a new block ID each time you update the message.
//
// More Information: https://docs.slack.dev/reference/block-kit/blocks/question-block
type QuestionBlock struct {
	Type       MessageBlockType `json:"type"`
	BlockID    string           `json:"block_id,omitempty"`
	Questions  []Question       `json:"questions"`
	Submitted  bool             `json:"submitted,omitempty"`
	Answers    []QuestionAnswer `json:"answers,omitempty"`
	AnsweredBy string           `json:"answered_by,omitempty"`
	// Fallback holds the read-only section blocks Slack shows on clients that cannot
	// render the question block.
	Fallback *Blocks `json:"fallback,omitempty"`
}

// BlockType returns the type of the block.
func (s QuestionBlock) BlockType() MessageBlockType {
	return s.Type
}

// ID returns the ID of the block.
func (s QuestionBlock) ID() string {
	return s.BlockID
}

// UnmarshalJSON preserves an explicit empty fallback array.
func (s *QuestionBlock) UnmarshalJSON(data []byte) error {
	type alias QuestionBlock
	var decoded alias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	if decoded.Fallback != nil && decoded.Fallback.BlockSet == nil {
		decoded.Fallback.BlockSet = []Block{}
	}
	*s = QuestionBlock(decoded)
	return nil
}

// Validate checks the question, option and length limits that Slack documents.
func (s QuestionBlock) Validate() error {
	if s.Type != MBTQuestion {
		return fmt.Errorf("type must be %q", MBTQuestion)
	}
	if utf8.RuneCountInString(s.BlockID) > 255 {
		return fmt.Errorf("block_id must be at most 255 characters")
	}
	if len(s.Questions) < 1 || len(s.Questions) > 10 {
		return fmt.Errorf("questions must have between 1 and 10 items")
	}
	questions := make(map[string]bool, len(s.Questions))
	headers := make(map[string]bool, len(s.Questions))
	for i, q := range s.Questions {
		if err := q.validate(); err != nil {
			return fmt.Errorf("question %d: %w", i, err)
		}
		if questions[q.Question] {
			return fmt.Errorf("question %d: question %q is not unique", i, q.Question)
		}
		if headers[q.Header] {
			return fmt.Errorf("question %d: header %q is not unique", i, q.Header)
		}
		questions[q.Question] = true
		headers[q.Header] = true
	}
	return nil
}

func (q Question) validate() error {
	if err := checkQuestionField("question", q.Question, 500); err != nil {
		return err
	}
	if err := checkQuestionField("header", q.Header, 30); err != nil {
		return err
	}
	if len(q.Options) < 2 || len(q.Options) > 10 {
		return fmt.Errorf("options must have between 2 and 10 items")
	}
	labels := make(map[string]bool, len(q.Options))
	for i, o := range q.Options {
		if err := checkQuestionField("label", o.Label, 75); err != nil {
			return fmt.Errorf("option %d: %w", i, err)
		}
		if utf8.RuneCountInString(o.Description) > 200 {
			return fmt.Errorf("option %d: description must be at most 200 characters", i)
		}
		if utf8.RuneCountInString(o.Preview) > 2000 {
			return fmt.Errorf("option %d: preview must be at most 2000 characters", i)
		}
		if labels[o.Label] {
			return fmt.Errorf("option %d: label %q is not unique", i, o.Label)
		}
		labels[o.Label] = true
	}
	return nil
}

func checkQuestionField(name, value string, maxLen int) error {
	if value == "" {
		return fmt.Errorf("%s is required", name)
	}
	if utf8.RuneCountInString(value) > maxLen {
		return fmt.Errorf("%s must be at most %d characters", name, maxLen)
	}
	return nil
}

// QuestionBlockOption allows configuration of options for a new question block.
type QuestionBlockOption func(*QuestionBlock)

// QuestionBlockOptionBlockID sets the block ID for the question block.
func QuestionBlockOptionBlockID(blockID string) QuestionBlockOption {
	return func(block *QuestionBlock) {
		block.BlockID = blockID
	}
}

// NewQuestionBlock returns a new question block that asks the given questions.
func NewQuestionBlock(questions []Question, options ...QuestionBlockOption) *QuestionBlock {
	block := QuestionBlock{
		Type:      MBTQuestion,
		Questions: append([]Question{}, questions...),
	}

	for _, option := range options {
		if option != nil {
			option(&block)
		}
	}

	return &block
}

// QuestionAnswers decodes the answers in a question block submit action, keyed by
// question text. A multi-select answer joins the chosen labels with ", ", an answer
// typed in the "Other" option starts with "Other:", and a skipped question has an
// empty answer.
func (b BlockAction) QuestionAnswers() (map[string]string, error) {
	if b.ActionID != QuestionBlockSubmitActionID {
		return nil, fmt.Errorf("action %q is not a question block submit action", b.ActionID)
	}
	var answers map[string]string
	if err := json.Unmarshal([]byte(b.Value), &answers); err != nil {
		return nil, fmt.Errorf("decode question block answers: %w", err)
	}
	return answers, nil
}
