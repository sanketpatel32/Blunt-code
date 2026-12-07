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

func TestMaskRedactsEveryPrivateKeyArmorShape(t *testing.T) {
	body := "MIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEAreview"
	for _, header := range []string{"PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY", "DSA PRIVATE KEY", "OPENSSH PRIVATE KEY", "ENCRYPTED PRIVATE KEY", "PGP PRIVATE KEY BLOCK"} {
		input := "before\n-----BEGIN " + header + "-----\n" + body + "\n-----END " + header + "-----\nafter\n"
		got := Mask(input)
		if strings.Contains(got, body) {
			t.Fatalf("%s body survived masking: %q", header, got)
		}
		if strings.Contains(got, "PRIVATE KEY") {
			t.Fatalf("%s armor survived masking: %q", header, got)
		}
		if !strings.HasPrefix(got, "before\n") || !strings.HasSuffix(got, "after\n") {
			t.Fatalf("%s redaction escaped its block: %q", header, got)
		}
	}
}

func TestMaskRedactsPuTTYPrivateLinesAndMAC(t *testing.T) {
	keyMaterial := "AAAAC3NzaC1lZDI1NTE5AAAAIReview"
	input := "PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nPublic-Lines: 1\npubline\nPrivate-Lines: 2\n" + keyMaterial + "\nmorekeymaterial\nPrivate-MAC: 0123456789abcdef\nafter\n"
	got := Mask(input)
	for _, forbidden := range []string{keyMaterial, "morekeymaterial", "0123456789abcdef"} {
		if strings.Contains(got, forbidden) {
			t.Fatalf("PuTTY material %q survived masking: %q", forbidden, got)
		}
	}
	if !strings.Contains(got, "Private-Lines: 2\n") || !strings.HasSuffix(got, "after\n") {
		t.Fatalf("PuTTY redaction escaped the key section: %q", got)
	}
	if strings.Count(got, "\n") != strings.Count(input, "\n") {
		t.Fatalf("line count changed: got %d want %d", strings.Count(got, "\n"), strings.Count(input, "\n"))
	}
}
