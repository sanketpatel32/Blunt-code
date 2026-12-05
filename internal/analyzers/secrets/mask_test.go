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
