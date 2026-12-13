package ai

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
