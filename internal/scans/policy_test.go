package scans

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

type policyCaptureAnalyzer struct {
	mu     sync.Mutex
	reqs   []analyzers.ScanRequest
	id     string
	langs  []analyzers.Language
	result analyzers.AnalyzerResult
}

func (a *policyCaptureAnalyzer) ID() string {
	if a.id != "" {
		return a.id
	}
	return "policy-capture"
}
func (a *policyCaptureAnalyzer) DisplayName() string { return "Policy Capture" }
func (a *policyCaptureAnalyzer) SupportedLanguages() []analyzers.Language {
	if a.langs != nil {
		return a.langs
	}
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
	return a.result, nil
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

func TestNilPolicyKeepsHistoricalWalkerResultSelection(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"main.py", "git_ignored.py", "blunt_ignored.py"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("x=1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("git_ignored.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".bluntcodeignore"), []byte("blunt_ignored.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixture := newScanFixtureWithRoot(t, root, noisyAnalyzer{paths: []string{"main.py", "git_ignored.py", "blunt_ignored.py"}})
	scan := fixture.startScan(t)
	final := fixture.waitForTerminal(t, scan.ID)
	if final.State != "completed" {
		t.Fatalf("scan state=%q error=%q", final.State, final.ErrorSummary)
	}
	if final.Snapshot == nil {
		t.Fatal("scan snapshot missing")
	}
	for _, path := range []string{"git_ignored.py", "blunt_ignored.py"} {
		if slices.Contains(final.Snapshot.SelectedFiles, path) {
			t.Fatalf("nil policy changed root ignore discovery: %v", final.Snapshot.SelectedFiles)
		}
	}
	findings, err := fixture.db.Findings(context.Background(), scan.ID)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, finding := range findings {
		seen[finding.RelativePath] = true
	}
	for _, path := range []string{"main.py", "git_ignored.py", "blunt_ignored.py"} {
		if !seen[path] {
			t.Fatalf("nil policy dropped historical walker result %s: %#v", path, findings)
		}
	}
}

func TestPolicyRootOverrideSkipsGitDiscovery(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is unavailable")
	}
	repo := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = repo
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, output)
	}
	materialized := filepath.Join(repo, "materialized")
	if err := os.MkdirAll(materialized, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(materialized, "main.py"), []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := []core.FileEntry{{RelativePath: "main.py", Language: "python", Selected: true}}
	fixture := newScanFixtureWithRoot(t, repo, &policyCaptureAnalyzer{})
	ordinary := fixture.service.snapshotWithPolicy(context.Background(), fixture.work, "standard", files, nil, nil, nil, ScanPolicy{})
	if ordinary == nil || !ordinary.Git.Repository {
		t.Fatalf("ordinary full-scan git discovery missing: %#v", ordinary)
	}
	policy := ScanPolicy{RootOverride: materialized}
	overrideWork := policyWorkspace(fixture.work, policy)
	relocated := fixture.service.snapshotWithPolicy(context.Background(), overrideWork, "standard", files, nil, nil, nil, policy)
	if relocated == nil {
		t.Fatal("relocated snapshot missing")
	}
	if got := relocated.Git; got != (core.ScanGitSnapshot{}) {
		t.Fatalf("relocated root discovered enclosing git metadata: %#v", got)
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

	largeLicense := filepath.Join(root, "LICENSE")
	largeManifest := filepath.Join(root, "package.json")
	if err := os.WriteFile(largeLicense, append([]byte("MIT\n"), make([]byte, 64<<10)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(largeManifest, append([]byte("{"), make([]byte, 64<<10)...), 0o600); err != nil {
		t.Fatal(err)
	}
	licenseCoverage := refineEvaluatedPaths("license-scan", []string{largeLicense, largeManifest}, nil)
	if len(licenseCoverage) != 1 || licenseCoverage[0] != largeManifest {
		t.Fatalf("license capped coverage %v, want only the fully-read manifest", licenseCoverage)
	}

	batchFile := filepath.Join(root, "batch.py")
	plan := analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Args: []string{"check", "--no-fix", batchFile}}}}
	lost := batchParseFailureFiles(plan, []string{"batch 1/1 produced unparseable ruff output; its findings are not included"})
	if len(lost) != 1 || lost[0] != batchFile {
		t.Fatalf("parse-loss files %v, want %s", lost, batchFile)
	}
}

func TestPolicyCoverageReportsCappedRoutedPathAsPartial(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "small.py"), []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	oversized := append([]byte("x=1\n"), make([]byte, 1<<20)...)
	for _, path := range []string{"large.py", "large.js"} {
		if err := os.WriteFile(filepath.Join(root, path), oversized, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	adapter := &policyCaptureAnalyzer{id: "secrets"}
	fixture := newScanFixtureWithRoot(t, root, adapter)
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, ScanPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, ScanPolicy{})
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	var coverage AnalyzerCoverage
	for _, item := range execution.coverage {
		if item.AnalyzerID == adapter.ID() {
			coverage = item
		}
	}
	if !coverage.Applicable || coverage.Outcome != "succeeded" {
		t.Fatalf("capped adapter coverage = %#v", coverage)
	}
	if len(coverage.EvaluatedPaths) != 1 || coverage.EvaluatedPaths[0] != "small.py" {
		t.Fatalf("evaluated paths = %v, want [small.py]", coverage.EvaluatedPaths)
	}
	if len(coverage.UnevaluatedPaths) != 1 || coverage.UnevaluatedPaths[0] != "large.py" {
		t.Fatalf("partially read paths = %v, want only routed [large.py]", coverage.UnevaluatedPaths)
	}
}

func TestPolicyCoverageReportsOnlyRoutedParseLoss(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"small.py", "parse.py", "unrouted.js"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("x=1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	parsePath := filepath.Join(root, "parse.py")
	unroutedPath := filepath.Join(root, "unrouted.js")
	outsidePath := filepath.Join(t.TempDir(), "outside.py")
	adapter := &policyCaptureAnalyzer{id: "semgrep", result: analyzers.AnalyzerResult{
		Warnings:         []string{"parse.py could not be parsed"},
		UnevaluatedPaths: []string{parsePath, parsePath, unroutedPath, outsidePath},
	}}
	fixture := newScanFixtureWithRoot(t, root, adapter)
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, ScanPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, ScanPolicy{})
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	var coverage AnalyzerCoverage
	for _, item := range execution.coverage {
		if item.AnalyzerID == adapter.ID() {
			coverage = item
		}
	}
	if !coverage.Applicable || coverage.Outcome != "warned" {
		t.Fatalf("parse-loss adapter coverage = %#v", coverage)
	}
	if len(coverage.EvaluatedPaths) != 1 || coverage.EvaluatedPaths[0] != "small.py" {
		t.Fatalf("evaluated paths = %v, want [small.py]", coverage.EvaluatedPaths)
	}
	if len(coverage.UnevaluatedPaths) != 1 || coverage.UnevaluatedPaths[0] != "parse.py" {
		t.Fatalf("partially read paths = %v, want only routed [parse.py]", coverage.UnevaluatedPaths)
	}
}

func TestCoverageCandidatesUseActualInputRouting(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"main.py", "package.json", "package-lock.json", "LICENSE", "blob.bin"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mainPy := filepath.Join(root, "main.py")
	lockfile := filepath.Join(root, "package-lock.json")
	manifest := filepath.Join(root, "package.json")
	licenseFile := filepath.Join(root, "LICENSE")
	blob := filepath.Join(root, "blob.bin")
	scan := core.Scan{Snapshot: &core.ScanSnapshot{DependencyInputs: []string{"package-lock.json", "package.json"}}}
	routing := scanRouting{files: map[analyzers.Language][]string{analyzers.LanguagePython: {mainPy}}, full: map[analyzers.Language][]string{analyzers.LanguagePython: {mainPy}}}
	work := core.Workspace{RootPath: root}

	sourcePaths := candidateEvaluatedPaths(&policyCaptureAnalyzer{id: "ruff"}, scan, work, routing, []string{mainPy})
	if len(sourcePaths) != 1 || sourcePaths[0] != mainPy {
		t.Fatalf("source analyzer paths = %v, want [%s]", sourcePaths, mainPy)
	}
	dependencyPaths := candidateEvaluatedPaths(&policyCaptureAnalyzer{id: "osv-dependencies"}, scan, work, routing, nil)
	if !slices.Contains(dependencyPaths, lockfile) || !slices.Contains(dependencyPaths, manifest) || len(dependencyPaths) != 2 {
		t.Fatalf("dependency analyzer paths = %v, want lockfile and manifest", dependencyPaths)
	}
	walkerPaths := candidateEvaluatedPaths(&policyCaptureAnalyzer{id: "container-trivy"}, scan, work, routing, nil)
	for _, path := range []string{mainPy, lockfile, manifest, licenseFile, blob} {
		if !slices.Contains(walkerPaths, path) {
			t.Fatalf("tree-walker paths missing %s: %v", path, walkerPaths)
		}
	}
	duplicatePaths := candidateEvaluatedPaths(&policyCaptureAnalyzer{id: "duplication"}, scan, work, routing, []string{mainPy})
	if len(duplicatePaths) != 1 || duplicatePaths[0] != mainPy {
		t.Fatalf("workspace-scoped language analyzer paths = %v, want [%s]", duplicatePaths, mainPy)
	}
	licensePaths := candidateEvaluatedPaths(&policyCaptureAnalyzer{id: "license-scan"}, scan, work, routing, []string{manifest, licenseFile, mainPy})
	if !slices.Contains(licensePaths, licenseFile) || !slices.Contains(licensePaths, manifest) || slices.Contains(licensePaths, lockfile) || slices.Contains(licensePaths, mainPy) {
		t.Fatalf("license analyzer paths = %v", licensePaths)
	}
}

func TestPolicyCoverageDistinguishesUnroutedAndEvaluated(t *testing.T) {
	pythonAdapter := &policyCaptureAnalyzer{}
	jsAdapter := &policyCaptureAnalyzer{id: "biome", langs: []analyzers.Language{analyzers.LanguageJavaScript}}
	fixture := newScanFixture(t, pythonAdapter, jsAdapter)
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, ScanPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, ScanPolicy{})
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	byID := map[string]AnalyzerCoverage{}
	for _, coverage := range execution.coverage {
		byID[coverage.AnalyzerID] = coverage
	}
	pythonCoverage, ok := byID[pythonAdapter.ID()]
	if !ok || !pythonCoverage.Applicable || pythonCoverage.Outcome != "succeeded" {
		t.Fatalf("routed python coverage = %#v present=%v", pythonCoverage, ok)
	}
	if len(pythonCoverage.EvaluatedPaths) != 1 || pythonCoverage.EvaluatedPaths[0] != "main.py" {
		t.Fatalf("python evaluated paths = %v, want [main.py]", pythonCoverage.EvaluatedPaths)
	}
	jsCoverage, ok := byID["biome"]
	if !ok || jsCoverage.Applicable || jsCoverage.Outcome != "skipped" || len(jsCoverage.EvaluatedPaths) != 0 {
		t.Fatalf("unrouted biome coverage = %#v present=%v", jsCoverage, ok)
	}
}

func TestForceUntrustedExcludesTrivyAndSurfacesIaCNotChecked(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.tf"), []byte("resource \"aws_s3_bucket\" \"fixture\" {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := &policyCaptureAnalyzer{id: "container-trivy", langs: []analyzers.Language{analyzers.LanguageTerraform}}
	fixture := newScanFixtureWithRoot(t, root, adapter)
	policy := ScanPolicy{ForceUntrusted: true}
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "deep", nil, policy)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(scan.Snapshot.EnabledAnalyzers, adapter.ID()) {
		t.Fatalf("untrusted snapshot still expects trivy: %v", scan.Snapshot.EnabledAnalyzers)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, policy)
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	if len(adapter.requests()) != 0 {
		t.Fatal("untrusted trivy adapter was planned or executed")
	}
	var coverage *AnalyzerCoverage
	for i := range execution.coverage {
		if execution.coverage[i].AnalyzerID == adapter.ID() {
			coverage = &execution.coverage[i]
		}
	}
	if coverage == nil || !coverage.Applicable || coverage.Outcome != "skipped" || !coverage.Excluded || !strings.Contains(coverage.Detail, "IaC not checked in untrusted mode") {
		t.Fatalf("untrusted trivy coverage = %#v", coverage)
	}
}

func TestPolicyCoverageSeparatesDeliberateIgnoreFromCoverageLoss(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"kept.py", "ignored.py", "lost.py"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("x=1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ignored := filepath.Join(root, "ignored.py")
	lost := filepath.Join(root, "lost.py")
	adapter := &policyCaptureAnalyzer{id: "semgrep", result: analyzers.AnalyzerResult{
		IgnoredPaths:     []string{ignored},
		UnevaluatedPaths: []string{lost},
	}}
	fixture := newScanFixtureWithRoot(t, root, adapter)
	scan, _, _, _, err := fixture.service.preparePolicyScan(context.Background(), fixture.work, "standard", nil, ScanPolicy{})
	if err != nil {
		t.Fatal(err)
	}
	execution := fixture.service.executePolicy(context.Background(), scan, ScanPolicy{})
	if execution.err != nil {
		t.Fatal(execution.err)
	}
	var coverage AnalyzerCoverage
	for _, item := range execution.coverage {
		if item.AnalyzerID == adapter.ID() {
			coverage = item
		}
	}
	if strings.Join(coverage.EvaluatedPaths, ",") != "kept.py" {
		t.Fatalf("evaluated paths = %v, want only kept.py", coverage.EvaluatedPaths)
	}
	if strings.Join(coverage.UnevaluatedPaths, ",") != "lost.py" {
		t.Fatalf("unevaluated paths = %v, want only lost.py", coverage.UnevaluatedPaths)
	}
	if strings.Join(coverage.IgnoredPaths, ",") != "ignored.py" {
		t.Fatalf("ignored paths = %v, want only ignored.py", coverage.IgnoredPaths)
	}
}
