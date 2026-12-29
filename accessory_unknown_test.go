package slack

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAccessoryUnknownElementMarshalPreservesRawJSON(t *testing.T) {
	const input = `{"type":"future_element","custom_field":"value","nested":{"key":"val"}}`

	var accessory Accessory
	require.NoError(t, json.Unmarshal([]byte(input), &accessory))
	require.NotNil(t, accessory.UnknownElement)
	assert.Equal(t, MessageElementType("future_element"), accessory.UnknownElement.Type)

	encoded, err := json.Marshal(&accessory)
	require.NoError(t, err)
	assert.JSONEq(t, input, string(encoded))
}
