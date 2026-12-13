package ai

import (
	"context"
	"errors"
	"time"
)

const maxErrorCodeLen = 64

var (
	// ErrEmptyInput indicates no eligible messages were provided to summarize.
	ErrEmptyInput = errors.New("ai: no messages to summarize")
	// ErrInvalidOutput indicates the provider returned malformed, empty, or unsafe JSON.
	ErrInvalidOutput = errors.New("ai: invalid structured output")
	// ErrProviderTimeout indicates the LLM call exceeded its context deadline.
	ErrProviderTimeout = errors.New("ai: provider timeout")
	// ErrRateLimited indicates the upstream provider throttled the request (HTTP 429).
	ErrRateLimited = errors.New("ai: rate limited")
	// ErrSafetyBlocked indicates the provider blocked output due to safety/policy filters.
	ErrSafetyBlocked = errors.New("ai: safety blocked")
	// ErrBadRequest indicates a non-retryable client/configuration error (HTTP 400/401/403).
	ErrBadRequest = errors.New("ai: bad request")
)

// RedactedMessage represents a single sanitized message safe to pass to an LLM.
type RedactedMessage struct {
	SequenceNumber int64
	SenderUsername string
	Body           string
	CreatedAt      time.Time
}

// ActionItem represents a concrete task extracted from a conversation.
type ActionItem struct {
	Task     string `json:"task"`
	Assignee string `json:"assignee"`
	DueHint  string `json:"due_hint"`
	Status   string `json:"status"`
}

// IntelligencePayload is the strict structured snapshot persisted per conversation.
type IntelligencePayload struct {
	Summary     string       `json:"summary"`
	Decisions   []string     `json:"decisions"`
	ActionItems []ActionItem `json:"action_items"`
	Questions   []string     `json:"questions"`
	Deadlines   []string     `json:"deadlines"`
	Topics      []string     `json:"topics"`
}

// SummarizeRequest holds the isolated single-conversation context for inference.
type SummarizeRequest struct {
	ConversationID   string
	ConversationType string
	PreviousSnapshot *IntelligencePayload
	Messages         []RedactedMessage
}

// UsageMetrics captures token consumption reported by the AI provider.
type UsageMetrics struct {
	InputTokens  int32
	OutputTokens int32
	TotalTokens  int32
}

// AIProvider summarizes redacted conversation batches into structured intelligence.
type AIProvider interface {
	Summarize(ctx context.Context, req SummarizeRequest) (*IntelligencePayload, UsageMetrics, error)
}

// ProviderError classifies upstream AI failures for safe logging and worker retry decisions.
type ProviderError struct {
	Code      string
	Retryable bool
	Err       error
}

func (e *ProviderError) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Err.Error()
	}
	return e.Code
}

func (e *ProviderError) Unwrap() error {
	return e.Err
}

// NewProviderError constructs a ProviderError with a bounded sanitized code (<= 64 chars).
func NewProviderError(code string, retryable bool, err error) *ProviderError {
	if len(code) > maxErrorCodeLen {
		code = code[:maxErrorCodeLen]
	}
	if code == "" {
		code = "provider_error"
	}
	return &ProviderError{
		Code:      code,
		Retryable: retryable,
		Err:       err,
	}
}

// ClassifyError extracts a sanitized error code and whether Slice 4 worker should retry.
func ClassifyError(err error) (code string, retryable bool) {
	if err == nil {
		return "", false
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return pe.Code, pe.Retryable
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrProviderTimeout):
		return "provider_timeout", true
	case errors.Is(err, ErrRateLimited):
		return "rate_limited", true
	case errors.Is(err, ErrInvalidOutput):
		return "invalid_output", true
	case errors.Is(err, ErrSafetyBlocked):
		return "safety_blocked", false
	case errors.Is(err, ErrBadRequest):
		return "bad_request", false
	case errors.Is(err, ErrEmptyInput):
		return "empty_input", false
	default:
		return "provider_unknown", true
	}
}
