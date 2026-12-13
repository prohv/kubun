package ai

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRedactor_CompositeSecretsAndAPIKeys(t *testing.T) {
	r := NewRedactor()

	pem := "Here is key:\n-----BEGIN RSA PRIVATE KEY-----\nMIIEowIBAAKCAQEA123456\n-----END RSA PRIVATE KEY-----\ndone"
	assert.Equal(t, "Here is key:\n[SECRET]\ndone", r.RedactText(pem))

	dbURI := "Connect with postgres://admin:superSecretPass@db.neon.tech:5432/kubun?sslmode=require"
	assert.Equal(t, "Connect with postgres://[SECRET]@db.neon.tech:5432/kubun?sslmode=require", r.RedactText(dbURI))

	jwt := "Token is eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	assert.Equal(t, "Token is [SECRET]", r.RedactText(jwt))

	auth := "Send Authorization: Bearer abcdef1234567890"
	assert.Equal(t, "Send Authorization: [SECRET]", r.RedactText(auth))

	keys := "aws=AKIAIOSFODNN7EXAMPLE gcp=AIzaSyDaGmWKa4JsXZ-HjGw7ISLn_3namBGtQeS gh=ghp_1234567890abcdefghij123456 slack=" + "https://hooks.slack.com/" + "services/T00000000/B00000000/XXXXXXXXXXXXXXXXXXXXXXXX"
	assert.Equal(t, "aws=[SECRET] gcp=[SECRET] gh=[SECRET] slack=[SECRET]", r.RedactText(keys))
}

func TestRedactor_SensitiveQueryParamsPreserveUtility(t *testing.T) {
	r := NewRedactor()

	in := "Check https://api.kubun.dev/v1/export?page=2&token=mySecret99&format=csv and Jira KUB-142 or https://meet.google.com/abc-defg-hij"
	want := "Check https://api.kubun.dev/v1/export?page=2&token=[SECRET]&format=csv and Jira KUB-142 or https://meet.google.com/abc-defg-hij"
	assert.Equal(t, want, r.RedactText(in))
}

func TestRedactor_StructuredPII_LuhnAndLoopbackPreservation(t *testing.T) {
	r := NewRedactor()

	// Valid Luhn 16-digit card is redacted; non-Luhn timestamp/ID is preserved.
	assert.Equal(t, "Card [CARD_1] vs order 1734092837123", r.RedactText("Card 4111-1111-1111-1111 vs order 1734092837123"))

	// Loopback IP preserved; external IPv4 redacted; invalid octets untouched.
	assert.Equal(t, "Local 127.0.0.1 vs prod [IP_1] vs ver 999.999.999.999", r.RedactText("Local 127.0.0.1 vs prod 192.168.10.42 vs ver 999.999.999.999"))

	// Emails and phones get stable numbered placeholders across calls.
	assert.Equal(t, "Email [EMAIL_1] or [PHONE_1]", r.RedactText("Email Alice@Acme.com or +14155552671"))
	assert.Equal(t, "Same [EMAIL_1], other [EMAIL_2], local [PHONE_2]", r.RedactText("Same alice@acme.com, other bob@acme.com, local (415) 555-0199"))
}

func TestRedactMessages_BatchConsistencyAndUsernamePreserved(t *testing.T) {
	now := time.Now().UTC()
	msgs := []RawMessage{
		{SequenceNumber: 1, SenderUsername: "alice", Body: "Ping me at alice@kubun.dev on 10.0.0.5", CreatedAt: now},
		{SequenceNumber: 2, SenderUsername: "bob", Body: "Got alice@kubun.dev; @alice please check KUB-42", CreatedAt: now},
	}

	got := RedactMessages(msgs)
	require.Len(t, got, 2)
	assert.Equal(t, "alice", got[0].SenderUsername)
	assert.Equal(t, "Ping me at [EMAIL_1] on [IP_1]", got[0].Body)
	assert.Equal(t, "Got [EMAIL_1]; @alice please check KUB-42", got[1].Body)
}
