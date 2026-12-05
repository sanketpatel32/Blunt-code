package semgrep

import (
	"bluntcode/internal/analyzers"
	"bluntcode/internal/testutil/testpath"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeFixture(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "semgrep", "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{Stdout: b, Plan: analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}}})
	if err != nil || len(got) != 1 || got[0].Category != analyzers.CategorySecurity {
		t.Fatalf("got %#v, err %v", got, err)
	}
}

func TestCheckRejectsStaleRulesAndAcceptsCurrentPack(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "semgrep.exe")
	if err := os.WriteFile(exe, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	rules := filepath.Join(dir, "rules")
	if err := os.MkdirAll(rules, 0o700); err != nil {
		t.Fatal(err)
	}
	adapter := New(exe, "1.172.0", rules)
	ctx := context.Background()

	// A pre-0.16.1 extraction (no marker, or the invalid-YAML 3.0.0 pack) must
	// read as not-ready so the scan's install path re-extracts the rules.
	for name, marker := range map[string]string{"missing": "", "stale": "3.0.0\n"} {
		if marker != "" {
			if err := os.WriteFile(filepath.Join(rules, "RULES_VERSION"), []byte(marker), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		status := adapter.Check(ctx, analyzers.ToolEnvironment{})
		if status.Ready || status.Detail == "" {
			t.Fatalf("%s marker: expected not-ready with detail, got %#v", name, status)
		}
	}

	if err := os.WriteFile(filepath.Join(rules, "RULES_VERSION"), []byte(RulesVersion+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if status := adapter.Check(ctx, analyzers.ToolEnvironment{}); !status.Ready {
		t.Fatalf("current pack: expected ready, got %#v", status)
	}
}

func TestNormalizeSurfacesStdoutConfigError(t *testing.T) {
	_, _, err := New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{
		ExitCode: 7,
		Stdout:   []byte(`{"error": "invalid config: unquoted pattern at line 172"}`),
	})
	if err == nil || !strings.Contains(err.Error(), "invalid config: unquoted pattern") {
		t.Fatalf("expected stdout error surfaced, got %v", err)
	}
}

func TestPlanUsesOnlyLocalRulesAndDisablesSemgrepNetworkSignals(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules")
	adapter := New(testpath.Native(`C:\\BluntCode\\tools\\semgrep\\1.172.0\\semgrep.exe`), "1.172.0", rules)
	plan, err := adapter.Plan(context.Background(), analyzers.ScanRequest{
		WorkspaceRoot: testpath.Native(`C:\\source`),
		Files:         []string{testpath.Native(`C:\\source\\app.py`)},
		Languages:     []analyzers.Language{analyzers.LanguagePython},
	})
	if err != nil {
		t.Fatal(err)
	}
	command := plan.Commands[0]
	if command.Executable != adapter.Executable || command.Dir != testpath.Native(`C:\\source`) {
		t.Fatalf("unexpected managed process: %#v", command)
	}
	wantArgs := []string{"scan", "--json", "--config", rules, "--no-rewrite-rule-ids", "--metrics=off", "--disable-version-check", "--oss-only", testpath.Native(`C:\\source\\app.py`)}
	if !reflect.DeepEqual(command.Args, wantArgs) {
		t.Fatalf("args = %#v, want %#v", command.Args, wantArgs)
	}
	for key, want := range map[string]string{
		"SEMGREP_APP_TOKEN": "", "SEMGREP_ENABLE_VERSION_CHECK": "0", "SEMGREP_SEND_METRICS": "off",
		"SEMGREP_SETTINGS_FILE": filepath.Join(filepath.Dir(rules), "settings.yml"),
	} {
		if command.Env[key] != want {
			t.Fatalf("%s = %q, want %q", key, command.Env[key], want)
		}
	}
	if plan.Metadata["offline"] != true || plan.Metadata["rules_source"] != "bundled_local" {
		t.Fatalf("unexpected plan metadata: %#v", plan.Metadata)
	}
}

func TestPlanUntrustedDisablesGitIgnoreAndNosem(t *testing.T) {
	rules := filepath.Join(t.TempDir(), "rules")
	plan, err := New("semgrep", "1.172.0", rules).Plan(context.Background(), analyzers.ScanRequest{
		WorkspaceRoot: testpath.Native(`C:\source`), Files: []string{testpath.Native(`C:\source\app.py`)},
		Languages: []analyzers.Language{analyzers.LanguagePython}, Untrusted: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(plan.Commands[0].Args, "\x00")
	for _, flag := range []string{"--no-git-ignore", "--disable-nosem"} {
		if !strings.Contains(joined, flag) {
			t.Fatalf("untrusted args missing %s: %#v", flag, plan.Commands[0].Args)
		}
	}
	normal, err := New("semgrep", "1.172.0", rules).Plan(context.Background(), analyzers.ScanRequest{
		WorkspaceRoot: testpath.Native(`C:\source`), Files: []string{testpath.Native(`C:\source\app.py`)},
		Languages: []analyzers.Language{analyzers.LanguagePython}, TrustRepoConfig: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, flag := range []string{"--no-git-ignore", "--disable-nosem"} {
		for _, arg := range normal.Commands[0].Args {
			if arg == flag {
				t.Fatalf("trusted normal scan unexpectedly used %s: %#v", flag, normal.Commands[0].Args)
			}
		}
	}
}

func TestNormalizeSeparatesFixSuggestionFromRemediationProse(t *testing.T) {
	stdout := []byte(`{"results":[{
		"check_id":"blunt-code.python.yaml-unsafe-load",
		"path":"app.py",
		"start":{"line":3,"col":1},
		"end":{"line":3,"col":20},
		"extra":{
			"message":"yaml.load() can construct arbitrary objects.",
			"severity":"WARNING",
			"fix":"yaml.safe_load(data)",
			"metadata":{
				"category":"security",
				"remediation":"Use yaml.safe_load() so only plain data objects are constructed.",
				"documentation_url":"https://pyyaml.org/wiki/PyYAMLDocumentation",
				"references":["https://example.com/unused-first-reference"]
			}
		}
	}]}`)
	got, _, err := New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{
		Stdout: stdout,
		Plan:   analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d findings, want 1", len(got))
	}
	f := got[0]
	const prose = "Use yaml.safe_load() so only plain data objects are constructed."
	if f.Remediation != prose {
		t.Fatalf("remediation = %q, want the prose guidance %q", f.Remediation, prose)
	}
	if f.Remediation == "yaml.safe_load(data)" {
		t.Fatal("remediation must be prose guidance, not the machine replacement text")
	}
	if fix, ok := f.Metadata[fixSuggestionMetadataKey].(string); !ok || fix != "yaml.safe_load(data)" {
		t.Fatalf("metadata fix suggestion = %#v, want %q", f.Metadata[fixSuggestionMetadataKey], "yaml.safe_load(data)")
	}
	if f.DocumentationURL != "https://pyyaml.org/wiki/PyYAMLDocumentation" {
		t.Fatalf("documentation url = %q, want the explicit documentation_url metadata", f.DocumentationURL)
	}
	if f.Metadata["category"] != "security" {
		t.Fatalf("metadata must pass through verbatim, got %#v", f.Metadata)
	}
}

func TestNormalizeDocumentationURLFallbacks(t *testing.T) {
	issue := func(metadata string) string {
		return `{"check_id":"blunt-code.python.eval","path":"app.py","start":{"line":1,"col":1},"end":{"line":1,"col":5},"extra":{"message":"m","severity":"ERROR","metadata":` + metadata + `}}`
	}
	cases := []struct {
		name     string
		metadata string
		wantURL  string
	}{
		{"references first entry", `{"references":["https://docs.python.org/3/library/functions.html#eval","https://example.com/second"]}`, "https://docs.python.org/3/library/functions.html#eval"},
		{"documentation_url wins over references", `{"documentation_url":"https://example.com/doc","references":["https://example.com/ref"]}`, "https://example.com/doc"},
		{"malformed documentation_url falls back to references", `{"documentation_url":42,"references":["https://example.com/ref"]}`, "https://example.com/ref"},
		{"malformed references type", `{"references":"https://example.com/not-a-list"}`, ""},
		{"malformed first reference", `{"references":[42,"https://example.com/second"]}`, ""},
		{"absent metadata keys", `{"category":"security"}`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout := []byte(`{"results":[` + issue(tc.metadata) + `]}`)
			got, _, err := New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{
				Stdout: stdout,
				Plan:   analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != 1 {
				t.Fatalf("got %d findings, want 1", len(got))
			}
			if got[0].DocumentationURL != tc.wantURL {
				t.Fatalf("documentation url = %q, want %q", got[0].DocumentationURL, tc.wantURL)
			}
		})
	}
}

func TestNormalizeToleratesAbsentOrMalformedMetadata(t *testing.T) {
	// Absent metadata entirely: no guidance, no metadata map, no panic.
	absent := []byte(`{"results":[{"check_id":"blunt-code.python.eval","path":"app.py","start":{"line":1,"col":1},"end":{"line":1,"col":5},"extra":{"message":"m","severity":"ERROR"}}]}`)
	got, _, err := New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{
		Stdout: absent,
		Plan:   analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d findings, want 1", len(got))
	}
	if got[0].Remediation != "" || got[0].DocumentationURL != "" {
		t.Fatalf("absent metadata must yield empty guidance, got remediation %q url %q", got[0].Remediation, got[0].DocumentationURL)
	}
	if got[0].Metadata != nil {
		t.Fatalf("absent metadata must stay nil rather than an empty map, got %#v", got[0].Metadata)
	}

	// Malformed value types: prose keys that are not strings read as absent.
	malformed := []byte(`{"results":[{"check_id":"blunt-code.python.eval","path":"app.py","start":{"line":1,"col":1},"end":{"line":1,"col":5},"extra":{"message":"m","severity":"ERROR","fix":"x","metadata":{"remediation":42,"documentation_url":true}}}]}`)
	got, _, err = New("semgrep.exe", "test", "rules").Normalize(context.Background(), analyzers.AnalyzerResult{
		Stdout: malformed,
		Plan:   analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d findings, want 1", len(got))
	}
	if got[0].Remediation != "" || got[0].DocumentationURL != "" {
		t.Fatalf("malformed metadata values must read as absent, got remediation %q url %q", got[0].Remediation, got[0].DocumentationURL)
	}
	if fix, ok := got[0].Metadata[fixSuggestionMetadataKey].(string); !ok || fix != "x" {
		t.Fatalf("fix suggestion must survive malformed sibling metadata, got %#v", got[0].Metadata[fixSuggestionMetadataKey])
	}
}
