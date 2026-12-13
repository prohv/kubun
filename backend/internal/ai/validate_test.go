package ai

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateAndSanitize_ValidAndStripsUnsafeMarkup(t *testing.T) {
	raw := []byte(`{
		"summary": "Team agreed to ship Friday.<script>alert(1)</script> ![leak](https://evil.test/x?q=1)\u200B\u202E",
		"decisions": ["Use Postgres outbox", "Use Postgres outbox", "<b>Keep Redis out</b>"],
		"action_items": [
			{"task": "Write redactor\nwith tests", "assignee": "@alice", "due_hint": "Tomorrow", "status": "completed"},
			{"task": "   ", "assignee": "@bob", "due_hint": "", "status": "open"}
		],
		"questions": ["Should we cap at 25 messages?"],
		"deadlines": ["Friday 5pm"],
		"topics": ["architecture", "security"]
	}`)

	got, err := ValidateAndSanitize(raw)
	require.NoError(t, err)

	assert.Equal(t, "Team agreed to ship Friday.alert(1)", got.Summary)
	assert.Equal(t, []string{"Use Postgres outbox", "Keep Redis out"}, got.Decisions)
	require.Len(t, got.ActionItems, 1)
	assert.Equal(t, ActionItem{
		Task:     "Write redactor with tests",
		Assignee: "@alice",
		DueHint:  "Tomorrow",
		Status:   "done",
	}, got.ActionItems[0])
	assert.Equal(t, []string{"Should we cap at 25 messages?"}, got.Questions)
	assert.Equal(t, []string{"Friday 5pm"}, got.Deadlines)
	assert.Equal(t, []string{"architecture", "security"}, got.Topics)
}

func TestValidateAndSanitize_RejectsMalformedAndUnknownFields(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", "   "},
		{"invalid json", "{not-json"},
		{"unknown field", `{"summary":"ok","injected_admin":true}`},
		{"trailing json", `{"summary":"ok"}{"extra":1}`},
		{"empty content", `{"summary":"   ","decisions":[],"action_items":[]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateAndSanitize([]byte(tc.raw))
			require.ErrorIs(t, err, ErrInvalidOutput)
		})
	}
}

func TestValidateAndSanitize_EnforcesHardBounds(t *testing.T) {
	var decisions []string
	for i := 0; i < 35; i++ {
		decisions = append(decisions, fmt.Sprintf(`"Decision %d %s"`, i, strings.Repeat("x", 400)))
	}
	raw := fmt.Sprintf(`{"summary":"%s","decisions":[%s]}`,
		strings.Repeat("a", 2000),
		strings.Join(decisions, ","),
	)

	got, err := ValidateAndSanitize([]byte(raw))
	require.NoError(t, err)
	assert.LessOrEqual(t, len([]rune(got.Summary)), maxSummaryRunes)
	assert.Len(t, got.Decisions, maxItemsPerSlice)
	for _, d := range got.Decisions {
		assert.LessOrEqual(t, len([]rune(d)), maxItemRunes)
	}
}
