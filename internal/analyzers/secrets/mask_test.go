package secrets

import (
	"strings"
	"testing"
)

func TestMaskUsesDetectorMatches(t *testing.T) {
	secret := "npm_9f8e7d6c5b4a3210fedcba9876543210abcd"
	input := `stderr fragment {"Secret":"` + secret + `"} end`
	got := Mask(input)
	if strings.Contains(got, secret) {
		t.Fatalf("secret survived masking: %q", got)
	}
	if !strings.Contains(got, `"Secret":"***"`) {
		t.Fatalf("generic assignment was not masked in place: %q", got)
	}
}

func TestMaskLeavesOrdinaryText(t *testing.T) {
	input := "ordinary compiler diagnostic with no credential material"
	if got := Mask(input); got != input {
		t.Fatalf("Mask() = %q, want unchanged input", got)
	}
}

func TestMaskRedactsPrivateKeyBlockMaterial(t *testing.T) {
	body := "MIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEAreview"
	input := "before\n-----BEGIN PRIVATE KEY-----\n" + body + "\nmorekeymaterial==\n-----END PRIVATE KEY-----\nafter\n"
	got := Mask(input)
	if strings.Contains(got, body) || strings.Contains(got, "morekeymaterial") {
		t.Fatalf("key material survived masking: %q", got)
	}
	if !strings.HasPrefix(got, "before\n") || !strings.HasSuffix(got, "after\n") {
		t.Fatalf("lines outside the key block were redacted: %q", got)
	}
	if strings.Count(got, "\n") != strings.Count(input, "\n") {
		t.Fatalf("line count changed: got %d want %d", strings.Count(got, "\n"), strings.Count(input, "\n"))
	}
}

func TestMaskRedactsTruncatedPrivateKeyBlock(t *testing.T) {
	body := "MIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEAreview"
	input := "head\n-----BEGIN OPENSSH PRIVATE KEY-----\n" + body + "\n"
	got := Mask(input)
	if strings.Contains(got, body) {
		t.Fatalf("truncated key body survived masking: %q", got)
	}
	if !strings.HasPrefix(got, "head\n***\n") {
		t.Fatalf("truncated block was not redacted from the BEGIN line onward: %q", got)
	}
}
