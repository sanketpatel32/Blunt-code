package config

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMaxScansPerWorkspace(t *testing.T) {
	// Default when unset
	t.Setenv("BLUNTCODE_MAX_SCANS_PER_WORKSPACE", "")
	if got := MaxScansPerWorkspace(); got != DefaultMaxScansPerWorkspace {
		t.Fatalf("expected default %d, got %d", DefaultMaxScansPerWorkspace, got)
	}

	// Valid positive integers
	t.Setenv("BLUNTCODE_MAX_SCANS_PER_WORKSPACE", "5")
	if got := MaxScansPerWorkspace(); got != 5 {
		t.Fatalf("expected 5, got %d", got)
	}

	t.Setenv("BLUNTCODE_MAX_SCANS_PER_WORKSPACE", "500")
	if got := MaxScansPerWorkspace(); got != 500 {
		t.Fatalf("expected 500, got %d", got)
	}

	// Disabling retention via 0 / off / none / disable / disabled
	for _, val := range []string{"0", "off", "OFF", "none", "disable", "disabled", "  0  "} {
		t.Setenv("BLUNTCODE_MAX_SCANS_PER_WORKSPACE", val)
		if got := MaxScansPerWorkspace(); got != 0 {
			t.Fatalf("expected 0 (disabled) for %q, got %d", val, got)
		}
	}

	// Invalid strings fall back to default
	for _, val := range []string{"invalid", "-5", "abc"} {
		t.Setenv("BLUNTCODE_MAX_SCANS_PER_WORKSPACE", val)
		if got := MaxScansPerWorkspace(); got != DefaultMaxScansPerWorkspace {
			t.Fatalf("expected fallback default %d for %q, got %d", DefaultMaxScansPerWorkspace, val, got)
		}
	}
}

func testEnv(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestDataDirFromEnvWindowsUsesLocalAppData(t *testing.T) {
	base := filepath.Join("c:", "users", "me", "appdata", "local")
	got, err := dataDirFromEnv("windows", testEnv(map[string]string{"LOCALAPPDATA": base}))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(base, AppName); got != want {
		t.Fatalf("data dir = %q, want %q", got, want)
	}
}

func TestDataDirFromEnvNonWindowsUsesXDG(t *testing.T) {
	xdg := filepath.Join(t.TempDir(), "xdg-data")
	home := filepath.Join(t.TempDir(), "home")
	got, err := dataDirFromEnv("linux", testEnv(map[string]string{"XDG_DATA_HOME": xdg, "HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(xdg, linuxAppName); got != want {
		t.Fatalf("data dir = %q, want %q", got, want)
	}
}

func TestDataDirFromEnvNonWindowsFallsBackToHome(t *testing.T) {
	home := t.TempDir()
	got, err := dataDirFromEnv("linux", testEnv(map[string]string{"HOME": home}))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".local", "share", linuxAppName); got != want {
		t.Fatalf("data dir = %q, want %q", got, want)
	}
}

func TestDataDirFromEnvNonWindowsNeedsXDGOrHome(t *testing.T) {
	_, err := dataDirFromEnv("linux", testEnv(nil))
	if err == nil || !strings.Contains(err.Error(), "XDG_DATA_HOME") || !strings.Contains(err.Error(), "HOME") {
		t.Fatalf("error = %v, want XDG_DATA_HOME/HOME explanation", err)
	}
}
