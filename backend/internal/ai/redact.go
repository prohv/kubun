package ai

import (
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"
)

const secretPlaceholder = "[SECRET]"

var (
	// Tier 1: multi-line and composite secrets.
	pemPrivateKeyRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	dbConnURIRe     = regexp.MustCompile(`((?:postgres|postgresql|mysql|mongodb(?:\+srv)?|redis|rediss|amqp|amqps)://)[^\s:/@]+:[^\s@]+@`)
	jwtRe           = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)

	// Tier 2: prefixed API keys, Slack webhooks, and Authorization headers.
	authHeaderRe   = regexp.MustCompile(`(?i)authorization\s*:\s*(?:bearer|basic)\s+[A-Za-z0-9._~+/=-]{8,}`)
	slackWebhookRe = regexp.MustCompile(`https://hooks\.slack\.com/services/T[A-Z0-9]+/B[A-Z0-9]+/[A-Za-z0-9]+`)
	prefixedKeyRe  = regexp.MustCompile(
		`\b(?:` +
			`(?:AKIA|ASIA)[0-9A-Z]{16}|` +
			`AIza[0-9A-Za-z_-]{35}|` +
			`sk-(?:proj-|ant-)?[A-Za-z0-9_-]{20,}|` +
			`(?:sk|rk)_live_[A-Za-z0-9]{16,}|` +
			`(?:ghp|gho|ghu|ghs)_[A-Za-z0-9]{20,}|` +
			`github_pat_[A-Za-z0-9_]{20,}|` +
			`xox[bpa]-[0-9A-Za-z-]{16,}|` +
			`npm_[A-Za-z0-9]{20,}|` +
			`pypi-[A-Za-z0-9_-]{20,}|` +
			`hf_[A-Za-z0-9]{20,}` +
			`)\b`,
	)

	// Tier 3: sensitive URL query parameter values (keeps base URL & other params intact).
	sensitiveQueryParamRe = regexp.MustCompile(`(?i)([?&](?:token|api_key|apikey|secret|sig|password|access_token|client_secret)=)([^&\s#]+)`)

	// Tier 4: structured PII (emails, Luhn-checked cards, phones, IPv4).
	emailRe      = regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	creditCardRe = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)
	e164PhoneRe  = regexp.MustCompile(`\+[1-9]\d{6,14}\b`)
	tenDigitRe   = regexp.MustCompile(`(?:\(\d{3}\)\s*|\b\d{3}[-.\s]?)\d{3}[-.\s]?\d{4}\b`)
	ipv4Re       = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
)

// RawMessage is an unredacted message loaded from PostgreSQL for AI batching.
type RawMessage struct {
	SequenceNumber int64
	SenderUsername string
	Body           string
	CreatedAt      time.Time
}

// Redactor deterministically strips secrets and PII from chat text while keeping
// per-batch stable placeholders for structured PII.
type Redactor struct {
	emails map[string]string
	phones map[string]string
	cards  map[string]string
	ips    map[string]string
}

// NewRedactor creates a stateful per-batch Redactor.
func NewRedactor() *Redactor {
	return &Redactor{
		emails: make(map[string]string),
		phones: make(map[string]string),
		cards:  make(map[string]string),
		ips:    make(map[string]string),
	}
}

// RedactMessages redacts a batch of conversation messages while preserving @username identities.
func RedactMessages(msgs []RawMessage) []RedactedMessage {
	r := NewRedactor()
	out := make([]RedactedMessage, 0, len(msgs))
	for _, m := range msgs {
		out = append(out, RedactedMessage{
			SequenceNumber: m.SequenceNumber,
			SenderUsername: m.SenderUsername,
			Body:           r.RedactText(m.Body),
			CreatedAt:      m.CreatedAt,
		})
	}
	return out
}

// RedactText applies deterministic Tiers 1-4 secret and PII redaction.
func (r *Redactor) RedactText(input string) string {
	if input == "" {
		return ""
	}
	// Tiers 1-3: secrets, credentials, and sensitive query params.
	s := pemPrivateKeyRe.ReplaceAllString(input, secretPlaceholder)
	s = dbConnURIRe.ReplaceAllString(s, "${1}"+secretPlaceholder+"@")
	s = jwtRe.ReplaceAllString(s, secretPlaceholder)
	s = authHeaderRe.ReplaceAllString(s, "Authorization: "+secretPlaceholder)
	s = slackWebhookRe.ReplaceAllString(s, secretPlaceholder)
	s = prefixedKeyRe.ReplaceAllString(s, secretPlaceholder)
	s = sensitiveQueryParamRe.ReplaceAllString(s, "${1}"+secretPlaceholder)

	// Tier 4: structured PII with per-batch stable numbered placeholders.
	s = emailRe.ReplaceAllStringFunc(s, func(match string) string {
		return r.stablePlaceholder(r.emails, "EMAIL", strings.ToLower(match))
	})
	s = creditCardRe.ReplaceAllStringFunc(s, func(match string) string {
		digits := digitsOnly(match)
		if len(digits) < 13 || len(digits) > 19 || !luhnValid(digits) {
			return match
		}
		return r.stablePlaceholder(r.cards, "CARD", digits)
	})
	s = e164PhoneRe.ReplaceAllStringFunc(s, func(match string) string {
		return r.stablePlaceholder(r.phones, "PHONE", digitsOnly(match))
	})
	s = tenDigitRe.ReplaceAllStringFunc(s, func(match string) string {
		digits := digitsOnly(match)
		if len(digits) != 10 {
			return match
		}
		return r.stablePlaceholder(r.phones, "PHONE", digits)
	})
	s = ipv4Re.ReplaceAllStringFunc(s, func(match string) string {
		if match == "127.0.0.1" {
			return match
		}
		if net.ParseIP(match) == nil {
			return match
		}
		return r.stablePlaceholder(r.ips, "IP", match)
	})
	return s
}

func (r *Redactor) stablePlaceholder(table map[string]string, prefix, key string) string {
	if p, ok := table[key]; ok {
		return p
	}
	p := fmt.Sprintf("[%s_%d]", prefix, len(table)+1)
	table[key] = p
	return p
}

func digitsOnly(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func luhnValid(digits string) bool {
	if len(digits) < 13 {
		return false
	}
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}
