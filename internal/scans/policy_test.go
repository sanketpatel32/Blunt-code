package scans

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"bluntcode/internal/analyzers"
)

type policyCaptureAnalyzer struct {
	mu   sync.Mutex
	reqs []analyzers.ScanRequest
}

func (a *policyCaptureAnalyzer) ID() string          { return "policy-capture" }
func (a *policyCaptureAnalyzer) DisplayName() string { return "Policy Capture" }
func (a *policyCaptureAnalyzer) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython}
}
func (a *policyCaptureAnalyzer) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: "test"}
}
func (a *policyCaptureAnalyzer) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	return nil
}
func (a *policyCaptureAnalyzer) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	a.mu.Lock()
	a.reqs = append(a.reqs, req)
	a.mu.Unlock()
	return analyzers.AnalyzerPlan{AnalyzerID: a.ID(), Version: "test"}, nil
}
func (a *policyCaptureAnalyzer) Run(context.Context, analyzers.AnalyzerPlan, analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	return analyzers.AnalyzerResult{}, nil
}
func (a *policyCaptureAnalyzer) Normalize(context.Context, analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	return nil, nil, nil
}
func (a *policyCaptureAnalyzer) requests() []analyzers.ScanRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]analyzers.ScanRequest(nil), a.reqs...)
}

func TestPolicyForceUntrustedWinsOverTrustedWorkspace(t *testing.T) {
	adapter := &policyCaptureAnalyzer{}
	fixture := newScanFixture(t, adapter)
	work, err := fixture.db.Workspace(context.Background(), fixture.work.ID)
	if err != nil {
		t.Fatal(err)
	}
	work.TrustRepoAnalyzerConfig = true
	if _, err := fixture.db.UpdateWorkspace(context.Background(), work); err != nil {
		t.Fatal(err)
	}
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), work, "standard", nil, ScanPolicy{ForceUntrusted: true})
	if err != nil {
		t.Fatal(err)
	}
	if scan.Snapshot == nil || scan.Snapshot.TrustRepoAnalyzerConfig || !scan.Snapshot.Untrusted {
		t.Fatalf("snapshot trust/untrusted = %#v", scan.Snapshot)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, ScanPolicy{ForceUntrusted: true})
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	reqs := adapter.requests()
	if len(reqs) != 1 {
		t.Fatalf("capture analyzer requests = %d", len(reqs))
	}
	if reqs[0].TrustRepoConfig || !reqs[0].Untrusted {
		t.Fatalf("request trust=%v untrusted=%v", reqs[0].TrustRepoConfig, reqs[0].Untrusted)
	}
}

func TestPolicyIgnoreRulesReplaceRootIgnoreFilesInDiscoveryAndSelection(t *testing.T) {
	root := t.TempDir()
	override := t.TempDir()
	for _, path := range []string{"main.py", "git_ignored.py", "blunt_ignored.py"} {
		if err := os.WriteFile(filepath.Join(override, path), []byte("x=1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(override, ".gitignore"), []byte("git_ignored.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(override, ".bluntcodeignore"), []byte("blunt_ignored.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := newScanFixtureWithRoot(t, root, &policyCaptureAnalyzer{})
	policy := ScanPolicy{RootOverride: override, IgnoreRules: []string{}}
	scan, effectiveWork, _, deselect, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if effectiveWork.RootPath != override || scan.Snapshot.WorkspaceRoot != override {
		t.Fatalf("root override not applied in memory: work=%q snapshot=%q", effectiveWork.RootPath, scan.Snapshot.WorkspaceRoot)
	}
	for _, path := range []string{"main.py", "git_ignored.py", "blunt_ignored.py"} {
		if !slices.Contains(scan.Snapshot.SelectedFiles, path) {
			t.Fatalf("%s missing despite non-nil policy rules: %v", path, scan.Snapshot.SelectedFiles)
		}
		if deselect(path) {
			t.Fatalf("%s deselected even though root ignore files are inactive", path)
		}
	}
	if stored, err := fixture.db.Workspace(context.Background(), fixture.work.ID); err != nil || stored.RootPath != root {
		t.Fatalf("root override leaked into workspace row: %#v err=%v", stored, err)
	}

	customPolicy := ScanPolicy{RootOverride: override, IgnoreRules: []string{"git_ignored.py"}}
	customScan, _, _, customDeselect, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, customPolicy)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(customScan.Snapshot.SelectedFiles, "git_ignored.py") {
		t.Fatalf("explicit policy rule did not exclude discovery input: %v", customScan.Snapshot.SelectedFiles)
	}
	if !slices.Contains(customScan.Snapshot.SelectedFiles, "blunt_ignored.py") {
		t.Fatalf("root .bluntcodeignore still applied beside explicit policy rules: %v", customScan.Snapshot.SelectedFiles)
	}
	if !customDeselect("git_ignored.py") || customDeselect("blunt_ignored.py") {
		t.Fatalf("selection did not follow explicit policy rules: git=%v blunt=%v", customDeselect("git_ignored.py"), customDeselect("blunt_ignored.py"))
	}
}

func TestPolicyAllowEmptyCompletesCleanly(t *testing.T) {
	fixture := newScanFixtureWithRoot(t, t.TempDir(), &policyCaptureAnalyzer{})
	scan, err := fixture.service.startWithPolicy(context.Background(), fixture.work, "standard", nil, nil, ScanOptions{}, discoveryExtras{}, ScanPolicy{AllowEmpty: true})
	if err != nil {
		t.Fatal(err)
	}
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("empty AllowEmpty scan state=%q error=%q", final.State, final.ErrorSummary)
	}
}

func TestPolicyExcludeAnalyzersAffectsSnapshotAndExecution(t *testing.T) {
	adapter := &policyCaptureAnalyzer{}
	fixture := newScanFixture(t, adapter)
	policy := ScanPolicy{ExcludeAnalyzers: []string{adapter.ID()}}
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(scan.Snapshot.EnabledAnalyzers, adapter.ID()) {
		t.Fatalf("excluded analyzer remained in snapshot: %v", scan.Snapshot.EnabledAnalyzers)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, policy)
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	if len(adapter.requests()) != 0 {
		t.Fatal("excluded analyzer still executed")
	}
	for _, coverage := range execution.coverage {
		if coverage.AnalyzerID == adapter.ID() {
			t.Fatalf("excluded analyzer appeared in coverage: %#v", coverage)
		}
	}
}

func TestEvaluatedPathsAccountForReadCapsAndParseLoss(t *testing.T) {
	root := t.TempDir()
	small := filepath.Join(root, "small.py")
	large := filepath.Join(root, "large.py")
	if err := os.WriteFile(small, []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(large, append([]byte("x=1\n"), make([]byte, 1<<20)...), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, analyzerID := range []string{"secrets", "todo"} {
		got := refineEvaluatedPaths(analyzerID, []string{small, large}, nil)
		if len(got) != 1 || got[0] != small {
			t.Fatalf("%s capped coverage %v, want only small", analyzerID, got)
		}
	}

	batchFile := filepath.Join(root, "batch.py")
	plan := analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Args: []string{"check", "--no-fix", batchFile}}}}
	lost := batchParseFailureFiles(plan, []string{"batch 1/1 produced unparseable ruff output; its findings are not included"})
	if len(lost) != 1 || lost[0] != batchFile {
		t.Fatalf("parse-loss files %v, want %s", lost, batchFile)
	}
}
