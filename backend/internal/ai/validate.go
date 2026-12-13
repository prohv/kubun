package ai

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxRawPayloadBytes = 64 * 1024
	maxSummaryRunes    = 1500
	maxItemsPerSlice   = 20
	maxTopics          = 12
	maxItemRunes       = 300
	maxAssigneeRunes   = 40
	maxDueHintRunes    = 64
	maxTopicRunes      = 40
)

var (
	markdownImageRe = regexp.MustCompile(`!\[[^\]]*\]\([^)]*\)`)
	htmlTagRe       = regexp.MustCompile(`<[^>]+>`)
)

// ValidateAndSanitize parses untrusted LLM JSON and enforces strict bounds and sanitization.
func ValidateAndSanitize(raw []byte) (*IntelligencePayload, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || len(trimmed) > maxRawPayloadBytes {
		return nil, fmt.Errorf("%w: empty or oversized payload", ErrInvalidOutput)
	}

	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()

	var payload IntelligencePayload
	if err := dec.Decode(&payload); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidOutput, err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: trailing json data", ErrInvalidOutput)
	}

	if err := NormalizePayload(&payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

// NormalizePayload sanitizes and bounds an IntelligencePayload in place.
func NormalizePayload(p *IntelligencePayload) error {
	if p == nil {
		return fmt.Errorf("%w: nil payload", ErrInvalidOutput)
	}

	p.Summary = sanitizeText(p.Summary, maxSummaryRunes, true)
	p.Decisions = sanitizeStringSlice(p.Decisions, maxItemsPerSlice, maxItemRunes)
	p.Questions = sanitizeStringSlice(p.Questions, maxItemsPerSlice, maxItemRunes)
	p.Deadlines = sanitizeStringSlice(p.Deadlines, maxItemsPerSlice, maxItemRunes)
	p.Topics = sanitizeStringSlice(p.Topics, maxTopics, maxTopicRunes)
	p.ActionItems = sanitizeActionItems(p.ActionItems, maxItemsPerSlice)

	if p.Summary == "" &&
		len(p.Decisions) == 0 &&
		len(p.ActionItems) == 0 &&
		len(p.Questions) == 0 &&
		len(p.Deadlines) == 0 &&
		len(p.Topics) == 0 {
		return fmt.Errorf("%w: empty intelligence content", ErrInvalidOutput)
	}
	return nil
}

func sanitizeStringSlice(in []string, maxItems, maxRunes int) []string {
	out := make([]string, 0, min(len(in), maxItems))
	seen := make(map[string]struct{}, min(len(in), maxItems))
	for _, item := range in {
		if len(out) >= maxItems {
			break
		}
		clean := sanitizeText(item, maxRunes, false)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func sanitizeActionItems(in []ActionItem, maxItems int) []ActionItem {
	out := make([]ActionItem, 0, min(len(in), maxItems))
	for _, item := range in {
		if len(out) >= maxItems {
			break
		}
		task := sanitizeText(item.Task, maxItemRunes, false)
		if task == "" {
			continue
		}
		assignee := sanitizeText(item.Assignee, maxAssigneeRunes, false)
		dueHint := sanitizeText(item.DueHint, maxDueHintRunes, false)
		status := normalizeStatus(item.Status)
		out = append(out, ActionItem{
			Task:     task,
			Assignee: assignee,
			DueHint:  dueHint,
			Status:   status,
		})
	}
	return out
}

func normalizeStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "resolved":
		return "done"
	case "blocked":
		return "blocked"
	default:
		return "open"
	}
}

func sanitizeText(s string, maxRunes int, allowNewlines bool) string {
	// Remove markdown image exfiltration and raw HTML tags before rune filtering.
	s = markdownImageRe.ReplaceAllString(s, "")
	s = htmlTagRe.ReplaceAllString(s, "")

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if r == '\n' && allowNewlines {
			b.WriteRune('\n')
			continue
		}
		if unicode.IsControl(r) {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}

	cleaned := strings.TrimSpace(b.String())
	if !allowNewlines {
		cleaned = strings.Join(strings.Fields(cleaned), " ")
	}
	return truncateRunes(cleaned, maxRunes)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	count := 0
	for i := range s {
		if count == maxRunes {
			return strings.TrimSpace(s[:i])
		}
		count++
	}
	return s
}
