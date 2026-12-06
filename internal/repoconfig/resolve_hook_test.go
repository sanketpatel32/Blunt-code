package repoconfig

import (
	"testing"
	"time"
)

func TestResolvePreCommitHookDefaults(t *testing.T) {
	resolved := ResolvePreCommitHook(nil, WorkspaceSettings{})
	if resolved.Profile != "standard" || resolved.Gate.FailOn.Label != "high+" || resolved.Timeout != time.Minute || resolved.OnTimeout != OnTimeoutFail {
		t.Fatalf("defaults = %+v", resolved)
	}
}

func TestResolvePreCommitHookSpecificSettingsBeatGeneralAndWorkspace(t *testing.T) {
	cfg, warnings, err := Parse([]byte(`version: 1
profile: quick
gate:
  fail_on: low
hooks:
  pre_commit:
    profile: deep
    fail_on: critical
    timeout: 5s
    on_timeout: allow
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings: %v", warnings)
	}
	resolved := ResolvePreCommitHook(cfg, WorkspaceSettings{Profile: "comprehensive"})
	if resolved.Profile != "deep" || resolved.Gate.FailOn.Label != "critical+" || resolved.Timeout != 5*time.Second || resolved.OnTimeout != OnTimeoutAllow {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestResolvePreCommitHookFallsThroughIndependentLayers(t *testing.T) {
	cfg, _, err := Parse([]byte(`version: 1
profile: deep
gate:
  fail_on: medium
hooks:
  pre_commit:
    timeout: 2s
`))
	if err != nil {
		t.Fatal(err)
	}
	resolved := ResolvePreCommitHook(cfg, WorkspaceSettings{Profile: "quick"})
	if resolved.Profile != "deep" || resolved.Gate.FailOn.Label != "medium" || resolved.Timeout != 2*time.Second || resolved.OnTimeout != OnTimeoutFail {
		t.Fatalf("resolved = %+v", resolved)
	}
}

func TestResolvePrePushHookUsesPrePushSettings(t *testing.T) {
	cfg, _, err := Parse([]byte(`version: 1
profile: quick
gate:
  fail_on: low
hooks:
  pre_commit:
    profile: standard
    fail_on: high
  pre_push:
    profile: deep
    fail_on: critical
    timeout: 5s
    on_timeout: allow
`))
	if err != nil {
		t.Fatal(err)
	}
	resolved := ResolvePrePushHook(cfg, WorkspaceSettings{Profile: "standard"})
	if resolved.Profile != "deep" || resolved.Gate.FailOn.Label != "critical+" || resolved.Timeout != 5*time.Second || resolved.OnTimeout != OnTimeoutAllow {
		t.Fatalf("resolved = %+v", resolved)
	}
}
