package main

import (
	"bytes"
	"strings"
	"testing"
)

func withUpdateCommandSupported(t *testing.T, supported bool) {
	t.Helper()
	old := updateCommandSupported
	updateCommandSupported = supported
	t.Cleanup(func() { updateCommandSupported = old })
}

func TestRunUpdateCheckUnsupportedPlatformUsesCommandError(t *testing.T) {
	withUpdateCommandSupported(t, false)
	var stdout, stderr bytes.Buffer
	code := runUpdate([]string{"check"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if got := stderr.String(); !strings.Contains(got, "bluntcode update check: in-app updates are Windows-only") {
		t.Fatalf("stderr = %q", got)
	}
}

func TestRunUpdateApplyStagedUnsupportedPlatformUsesCommandError(t *testing.T) {
	withUpdateCommandSupported(t, false)
	var stdout, stderr bytes.Buffer
	code := runUpdate([]string{"apply-staged", "--payload", "payload", "--install-dir", "install"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q", stdout.String())
	}
	if got := stderr.String(); !strings.Contains(got, "bluntcode update apply-staged: in-app updates are Windows-only") {
		t.Fatalf("stderr = %q", got)
	}
}
