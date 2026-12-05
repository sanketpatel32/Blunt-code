package redact

import (
	"strings"
	"testing"
)

func TestCredentialsTable(t *testing.T) {
	known := "known-live-token-9f8e7d6c"
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{"known error", "auth failed: " + known, "auth failed: ***"},
		{"github error", "remote rejected ghp_TESTTOKEN1234567890abcdef", "remote rejected ***"},
		{"github fine pat", "token=github_pat_TESTTOKEN_1234567890abcdef", "token=***"},
		{"atlassian error", "401 using ATATTTESTTOKEN1234567890abcdef", "401 using ***"},
		{"bitbucket error", "401 using ATBBTESTTOKEN1234567890abcdef", "401 using ***"},
		{"bearer header", "Authorization: Bearer header-token-1234567890\nnext: ok", "Authorization: Bearer ***\nnext: ok"},
		{"basic header lowercase", "authorization: basic dXNlcjpwYXNz\nnext: ok", "authorization: basic ***\nnext: ok"},
		{"https userinfo", "fetch https://user:pass1234567890@example.test/repo.git failed", "fetch https://***@example.test/repo.git failed"},
		{"https token userinfo", "fetch https://x-access-token:ghp_TESTTOKEN1234567890abcdef@example.test/repo.git failed", "fetch https://***@example.test/repo.git failed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Credentials(tc.input, known); got != tc.want {
				t.Fatalf("Credentials() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCredentialsMasksEveryKnownOccurrenceAndIgnoresEmpty(t *testing.T) {
	input := "one alpha-secret two alpha-secret"
	if got := Credentials(input, "", "alpha-secret"); got != "one *** two ***" {
		t.Fatalf("Credentials() = %q", got)
	}
	if strings.Contains(Credentials(input, "alpha-secret"), "alpha-secret") {
		t.Fatal("known value survived redaction")
	}
}
