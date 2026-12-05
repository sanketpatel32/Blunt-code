package semgrep

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
)

func init() {
	if os.Getenv("BLUNTCODE_SEMGREP_TEST_MOCK") == "" {
		return
	}
	os.Exit(mockSemgrepForIgnoreTests(os.Args[1:]))
}

func mockSemgrepForIgnoreTests(args []string) int {
	if logPath := os.Getenv("BLUNTCODE_SEMGREP_TEST_ARGS_LOG"); logPath != "" {
		file, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintln(file, strings.Join(args, "\x00"))
			_ = file.Close()
		}
	}
	for _, arg := range args {
		if arg == "--x-ls-long" {
			for _, target := range strings.Split(os.Getenv("BLUNTCODE_SEMGREP_TEST_IGNORED"), "|") {
				if target != "" {
					fmt.Printf("ignored %s [semgrepignored]\n", target)
				}
			}
			if os.Getenv("BLUNTCODE_SEMGREP_TEST_MALFORMED_LISTING") != "" {
				fmt.Println("not a target listing")
			}
			return 0
		}
	}
	fmt.Print(`{"results":[],"errors":[]}`)
	return 0
}

func semgrepMockPlan(t *testing.T, root string, files []string) (analyzers.AnalyzerPlan, *Adapter) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	adapter := New(executable, "test", filepath.Join(t.TempDir(), "rules"))
	plan, err := adapter.Plan(context.Background(), analyzers.ScanRequest{
		WorkspaceRoot: root,
		Files:         files,
		Languages:     []analyzers.Language{analyzers.LanguagePython},
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range plan.Commands {
		plan.Commands[i].Env["BLUNTCODE_SEMGREP_TEST_MOCK"] = "1"
	}
	return plan, adapter
}

func TestIgnoreDiscoveryFiltersOnlySemgrepIgnoredSelectedPaths(t *testing.T) {
	root := t.TempDir()
	ignoredDir := filepath.Join(root, "ignoredir")
	if err := os.MkdirAll(ignoredDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := filepath.Join(root, "space name[1]-é.py")
	drop := filepath.Join(root, "drop space[1]-é.py")
	nested := filepath.Join(ignoredDir, "nested.py")
	files := []string{keep, drop, nested}
	for _, path := range files {
		if err := os.WriteFile(path, []byte("eval('x')\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plan, adapter := semgrepMockPlan(t, root, files)
	logPath := filepath.Join(t.TempDir(), "args.log")
	for i := range plan.Commands {
		plan.Commands[i].Env["BLUNTCODE_SEMGREP_TEST_ARGS_LOG"] = logPath
		plan.Commands[i].Env["BLUNTCODE_SEMGREP_TEST_IGNORED"] = drop + "|" + ignoredDir
	}
	result, err := adapter.Run(context.Background(), plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.IgnoredPaths) != 2 {
		t.Fatalf("ignored paths = %#v, want drop.py and ignoredir/nested.py", result.IgnoredPaths)
	}
	logBytes, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	entries := strings.Split(strings.TrimSpace(string(logBytes)), "\n")
	if len(entries) != 2 || !strings.Contains(entries[0], "--x-ls-long") {
		t.Fatalf("mock invocations = %#v, want one discovery pre-pass then one scan", entries)
	}
	scanArgs := entries[1]
	if !strings.Contains(scanArgs, keep) {
		t.Fatalf("scan args lost selected file %q: %q", keep, scanArgs)
	}
	for _, removed := range []string{drop, nested} {
		if strings.Contains(scanArgs, removed) {
			t.Fatalf("scan args still contain ignored file %q: %q", removed, scanArgs)
		}
	}
}

func TestIgnoreDiscoveryMalformedListingFailsClosed(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "keep.py")
	if err := os.WriteFile(file, []byte("x=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan, adapter := semgrepMockPlan(t, root, []string{file})
	for i := range plan.Commands {
		plan.Commands[i].Env["BLUNTCODE_SEMGREP_TEST_MALFORMED_LISTING"] = "1"
	}
	if _, err := adapter.Run(context.Background(), plan, nil); err == nil || !strings.Contains(err.Error(), "ignore discovery output") {
		t.Fatalf("malformed listing error = %v, fail-closed incomplete-listing error", err)
	}
}

func TestParseIgnoredTargetsRejectsUnknownRows(t *testing.T) {
	root := t.TempDir()
	if _, err := parseIgnoredTargets([]byte("unexpected output\n"), root); err == nil {
		t.Fatal("unknown listing row was treated as complete")
	}
	ignored, err := parseIgnoredTargets([]byte("selected keep.py\nignored drop.py [cli_exclude_flags_match]\n"), root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ignored) != 0 {
		t.Fatalf("non-semgrep ignored row narrowed scope: %#v", ignored)
	}
}
