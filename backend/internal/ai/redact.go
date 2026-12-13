package ai

import "regexp"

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
)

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

// RedactText applies deterministic Tiers 1-3 secret/credential redaction.
func (r *Redactor) RedactText(input string) string {
	if input == "" {
		return ""
	}
	s := pemPrivateKeyRe.ReplaceAllString(input, secretPlaceholder)
	s = dbConnURIRe.ReplaceAllString(s, "${1}"+secretPlaceholder+"@")
	s = jwtRe.ReplaceAllString(s, secretPlaceholder)
	s = authHeaderRe.ReplaceAllString(s, "Authorization: "+secretPlaceholder)
	s = slackWebhookRe.ReplaceAllString(s, secretPlaceholder)
	s = prefixedKeyRe.ReplaceAllString(s, secretPlaceholder)
	s = sensitiveQueryParamRe.ReplaceAllString(s, "${1}"+secretPlaceholder)
	return s
}
