package prscan

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/auth"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/events"
	"bluntcode/internal/forge"
	"bluntcode/internal/gitx"
	"bluntcode/internal/scans"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// prFixture is a local bare remote plus a distinct user clone. The fake forge
// points at the fixture, while the production request/prepare path is real.
type prFixture struct {
	remote       string
	userRepo     string
	repo         forge.RepoRef
	mergeBaseSHA string
	baseSHA      string
	headSHA      string
	remoteObject string
}

func newPRFixture(t *testing.T) prFixture {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	root := t.TempDir()
	remote := filepath.Join(root, "remote.git")
	work := filepath.Join(root, "seed")
	user := filepath.Join(root, "user")
	for _, dir := range []string{work, user} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	git(t, root, "init", "--bare", remote)
	git(t, work, "init")
	git(t, work, "config", "user.email", "pr@example.test")
	git(t, work, "config", "user.name", "PR Test")
	writeFile(t, work, "main.py", "print('ok')\n")
	writeFile(t, work, ".bluntcode.yml", "version: 1\npr:\n  block_on: medium+\n")
	git(t, work, "add", ".")
	git(t, work, "commit", "-m", "base")
	baseSHA := git(t, work, "rev-parse", "HEAD")
	git(t, work, "push", remote, "HEAD:refs/heads/main")
	writeFile(t, work, "main.py", "print('ok')\n# BC_MEDIUM\n")
	writeFile(t, work, ".bluntcodeignore", "main.py\n")
	git(t, work, "add", ".")
	git(t, work, "commit", "-m", "head")
	headSHA := git(t, work, "rev-parse", "HEAD")
	git(t, work, "push", remote, "HEAD:refs/heads/feature")
	git(t, work, "push", remote, "HEAD:refs/pull/7/head")

	mergeBaseSHA := baseSHA
	git(t, work, "checkout", "-q", "--detach", baseSHA)
	writeFile(t, work, ".bluntcode.yml", "version: 1\npr:\n  block_on: high+\n")
	git(t, work, "add", ".bluntcode.yml")
	git(t, work, "commit", "-m", "base advances")
	baseSHA = git(t, work, "rev-parse", "HEAD")
	git(t, work, "push", remote, "HEAD:refs/heads/main")

	git(t, user, "init")
	git(t, user, "config", "user.email", "user@example.test")
	git(t, user, "config", "user.name", "User")
	repo := forge.RepoRef{Host: forge.HostGitHub, Owner: "acme", Repo: "app"}
	git(t, user, "remote", "add", "origin", CanonicalGitURL(repo))
	return prFixture{remote: remote, userRepo: user, repo: repo, mergeBaseSHA: mergeBaseSHA, baseSHA: baseSHA, headSHA: headSHA, remoteObject: remote}
}

type transportRecorder struct {
	remote  string
	failRef string
	mu      sync.Mutex
	calls   [][]string
}

func (tr *transportRecorder) run(ctx context.Context, gitDir string, limit int, extraEnv []string, args ...string) ([]byte, error) {
	tr.mu.Lock()
	tr.calls = append(tr.calls, append([]string(nil), args...))
	tr.mu.Unlock()
	if args[0] != "clone" && args[0] != "fetch" {
		return nil, fmt.Errorf("unexpected transport command %q", args[0])
	}
	if len(args) < 3 || args[len(args)-2] == "" {
		return nil, fmt.Errorf("unexpected transport arguments")
	}
	if args[0] == "fetch" {
		refspec := args[len(args)-1]
		if tr.failRef != "" && strings.Contains(refspec, tr.failRef) {
			return nil, fmt.Errorf("scripted transport failure containing TESTSECRET")
		}
	}
	// The fake forge is a local bare repository. Substitute only the remote
	// locator, then run the production isolated git path with a test-only file
	// transport allowance; everything else (argv shape, environment isolation,
	// hooks, credential injection) is the shipped implementation.
	args[len(args)-2] = tr.remote
	return gitx.RunBareChecked(ctx, gitDir, limit, allowFileTransportEnv(extraEnv), args...)
}

func allowFileTransportEnv(extra []string) []string {
	out := append([]string(nil), extra...)
	count := 0
	for _, entry := range extra {
		if strings.HasPrefix(entry, "GIT_CONFIG_KEY_") {
			count++
		}
	}
	replaced := false
	prefix := "GIT_CONFIG_COUNT="
	for i, entry := range out {
		if strings.HasPrefix(entry, prefix) {
			out[i] = prefix + fmt.Sprint(count+1)
			replaced = true
		}
	}
	if !replaced {
		out = append(out, prefix+fmt.Sprint(count+1))
	}
	return append(out,
		fmt.Sprintf("GIT_CONFIG_KEY_%d=protocol.file.allow", count),
		fmt.Sprintf("GIT_CONFIG_VALUE_%d=always", count),
	)
}

func (tr *transportRecorder) count() int {
	tr.mu.Lock()
	defer tr.mu.Unlock()
	return len(tr.calls)
}

type fakeResolver struct{ host forge.Host }

func (r fakeResolver) ResolveForRepository(context.Context, forge.Host, forge.RepoRef) (auth.Resolution, error) {
	return auth.Resolution{Credential: auth.Credential{Host: r.host, Kind: auth.KindGitHubToken, Token: "TESTSECRET", Source: auth.SourceEnvironment}}, nil
}

type fakeForge struct {
	mu   sync.Mutex
	prs  []forge.PR
	gets int
}

func (f *fakeForge) GetPR(context.Context, forge.RepoRef, int) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if len(f.prs) == 0 {
		return forge.PR{}, fmt.Errorf("no scripted PR")
	}
	if f.gets <= len(f.prs) {
		return f.prs[f.gets-1], nil
	}
	return f.prs[len(f.prs)-1], nil
}
func (f *fakeForge) ListOpenPRs(context.Context, forge.RepoRef) ([]forge.PR, int, error) {
	return nil, 0, nil
}
func (f *fakeForge) BranchTip(context.Context, forge.RepoRef, string) (string, error) {
	return "", nil
}
func (f *fakeForge) Identity(context.Context) (forge.Identity, error) { return forge.Identity{}, nil }

func serviceForTest(fx prFixture, store *Store, prs ...forge.PR) (*Service, *fakeForge, *transportRecorder) {
	transport := &transportRecorder{remote: fx.remote}
	store.runBare = transport.run
	store.remoteURL = func(forge.RepoRef) string { return "https://github.com/acme/app.git" }
	ff := &fakeForge{prs: prs}
	svc := NewService(store, fakeResolver{host: fx.repo.Host})
	svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
	return svc, ff, transport
}

func testPR(fx prFixture, headSHA string) forge.PR {
	return forge.PR{
		Number: 7, Title: "change", Author: "alice", URL: "https://github.com/acme/app/pull/7",
		BaseBranch: "main", HeadBranch: "feature", HeadSHA: headSHA,
		HeadRepo: fx.repo,
	}
}

func prepareDirect(t *testing.T, svc *Service, fx prFixture, scanID string) (scans.DiffRequest, error) {
	t.Helper()
	work := core.Workspace{ID: "w", RootPath: fx.userRepo, DefaultProfile: "standard", GitRepository: true}
	built, err := svc.BuildRequest(context.Background(), work, "7", "")
	if err != nil {
		t.Fatal(err)
	}
	err = svc.prepare(context.Background(), scanID, work, fx.repo, 7, "", &built)
	return built, err
}

func refsExist(t *testing.T, repo, scanID string) bool {
	t.Helper()
	cmd := exec.Command("git", "--git-dir="+repo, "for-each-ref", "refs/bluntcode/scans/"+scanID)
	out, err := cmd.CombinedOutput()
	return err == nil && strings.TrimSpace(string(out)) != ""
}

func TestPrepareFetchesPinnedRefsAndBasePolicyOnly(t *testing.T) {
	fx := newPRFixture(t)
	store := NewStore(t.TempDir())
	svc, ff, _ := serviceForTest(fx, store, testPR(fx, fx.headSHA))
	req, err := prepareDirect(t, svc, fx, "11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal(err)
	}
	if req.Repo == fx.userRepo || !strings.Contains(filepath.ToSlash(req.Repo), "/git/github.com/acme/app.git") {
		t.Fatalf("repo must be canonical app store, got %q", req.Repo)
	}
	if req.Base != "refs/bluntcode/scans/11111111-1111-4111-8111-111111111111/base" || req.Head != "refs/bluntcode/scans/11111111-1111-4111-8111-111111111111/head" {
		t.Fatalf("unexpected refs: %#v", req)
	}
	if req.PRMeta == nil || req.PRMeta.HeadSHA != fx.headSHA || req.PRMeta.BaseTipSHA != fx.baseSHA || req.PRMeta.Number != 7 {
		t.Fatalf("bad PR metadata: %#v", req.PRMeta)
	}
	if req.Profile != "standard" || req.Gate.FailOn.Label != "medium+" {
		t.Fatalf("base PR policy was not frozen: profile=%q gate=%q", req.Profile, req.Gate.FailOn.Label)
	}
	if len(req.IgnoreRules) != 0 {
		t.Fatalf("head-side .bluntcodeignore leaked into base ignore rules: %#v", req.IgnoreRules)
	}
	if ff.gets != 1 {
		t.Fatalf("matching head reread the PR: gets=%d", ff.gets)
	}
	if err := store.DeleteRefsForRepo(context.Background(), fx.repo, "11111111-1111-4111-8111-111111111111"); err != nil {
		t.Fatalf("explicit ref cleanup failed: %v", err)
	}
	storePath, _ := store.Path(fx.repo)
	if refsExist(t, storePath, "11111111-1111-4111-8111-111111111111") {
		t.Fatal("explicit ref cleanup left refs")
	}
	refs, _ := exec.Command("git", "-C", fx.userRepo, "for-each-ref").CombinedOutput()
	if strings.TrimSpace(string(refs)) != "" {
		t.Fatalf("user repository gained refs: %s", refs)
	}
}

func TestPrepareRetriesOneHeadMismatchAndKeepsRefsAfterMatch(t *testing.T) {
	fx := newPRFixture(t)
	store := NewStore(t.TempDir())
	scanID := "22222222-2222-4222-8222-222222222222"
	svc, ff, _ := serviceForTest(fx, store, testPR(fx, fx.baseSHA), testPR(fx, fx.headSHA))
	_, err := prepareDirect(t, svc, fx, scanID)
	if err != nil {
		t.Fatal(err)
	}
	if ff.gets != 2 {
		t.Fatalf("expected exactly one reread, gets=%d", ff.gets)
	}
	storePath, _ := store.Path(fx.repo)
	if !refsExist(t, storePath, scanID) {
		t.Fatal("successful retry must retain scan refs for preview")
	}
}

func TestPersistentHeadMismatchAndPartialFetchCleanRefs(t *testing.T) {
	for _, tc := range []struct {
		name    string
		prs     []forge.PR
		failRef string
	}{
		{name: "persistent mismatch", prs: []forge.PR{testPR(newPRFixture(t), strings.Repeat("0", 40))}},
		{name: "partial fetch", failRef: "/base"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newPRFixture(t)
			store := NewStore(t.TempDir())
			prs := tc.prs
			if len(prs) == 0 || prs[0].HeadRepo.Host == "" {
				prs = []forge.PR{testPR(fx, fx.headSHA)}
			}
			svc, _, transport := serviceForTest(fx, store, prs...)
			transport.failRef = tc.failRef
			scanID := "33333333-3333-4333-8333-333333333333"
			_, err := prepareDirect(t, svc, fx, scanID)
			if err == nil {
				t.Fatal("expected scripted prepare failure")
			}
			if strings.Contains(err.Error(), "TESTSECRET") {
				t.Fatalf("raw transport secret leaked in error: %v", err)
			}
			storePath, _ := store.Path(fx.repo)
			if refsExist(t, storePath, scanID) {
				out, _ := exec.Command("git", "--git-dir="+storePath, "for-each-ref").CombinedOutput()
				t.Fatalf("failed prepare leaked scan refs: %s", out)
			}
		})
	}
}

func TestHostileBranchNeverReachesTransport(t *testing.T) {
	fx := newPRFixture(t)
	store := NewStore(t.TempDir())
	pr := testPR(fx, fx.headSHA)
	pr.HeadBranch = "feature..hostile"
	svc, _, transport := serviceForTest(fx, store, pr)
	_, err := prepareDirect(t, svc, fx, "44444444-4444-4444-8444-444444444444")
	if err == nil || !strings.Contains(err.Error(), "head branch is invalid") {
		t.Fatalf("hostile branch was not rejected: %v", err)
	}
	if transport.count() != 0 {
		t.Fatalf("hostile branch reached transport %d times", transport.count())
	}
}

func TestBuildRequestRejectsPentestAndMismatchedRepo(t *testing.T) {
	fx := newPRFixture(t)
	store := NewStore(t.TempDir())
	svc, _, _ := serviceForTest(fx, store, testPR(fx, fx.headSHA))
	work := core.Workspace{RootPath: fx.userRepo, DefaultProfile: "standard", GitRepository: true}
	if _, err := svc.BuildRequest(context.Background(), work, "7", "pentest"); err == nil {
		t.Fatal("pentest profile was accepted")
	}
	if _, err := svc.BuildRequest(context.Background(), work, "https://github.com/other/app/pull/7", ""); err == nil {
		t.Fatal("mismatched repository was accepted")
	}
}

type contentAnalyzer struct{}

func (a *contentAnalyzer) ID() string          { return "content" }
func (a *contentAnalyzer) DisplayName() string { return "Content" }
func (a *contentAnalyzer) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython}
}
func (a *contentAnalyzer) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: "test"}
}
func (a *contentAnalyzer) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	return nil
}
func (a *contentAnalyzer) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	return analyzers.AnalyzerPlan{AnalyzerID: a.ID(), Version: "test", Metadata: map[string]any{"root": req.WorkspaceRoot, "files": append([]string(nil), req.Files...)}}, nil
}
func (a *contentAnalyzer) Run(_ context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	root, _ := plan.Metadata["root"].(string)
	files, _ := plan.Metadata["files"].([]string)
	var findings []analyzers.Finding
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			continue
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "BC_MEDIUM") {
				findings = append(findings, analyzers.Finding{AnalyzerID: a.ID(), RuleID: "medium", Severity: analyzers.SeverityMedium, Category: analyzers.CategorySecurity, Title: "medium", RelativePath: filepath.ToSlash(rel), StartLine: i + 1, EndLine: i + 1})
			}
		}
	}
	plan.Metadata["findings"] = findings
	return analyzers.AnalyzerResult{Plan: plan}, nil
}
func (a *contentAnalyzer) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	findings, _ := result.Plan.Metadata["findings"].([]analyzers.Finding)
	return findings, nil, nil
}

func waitTerminal(t *testing.T, db *database.DB, scanID string) core.Scan {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		scan, err := db.Scan(context.Background(), scanID)
		if err != nil {
			t.Fatal(err)
		}
		switch scan.State {
		case "completed", "completed_with_warnings", "failed", "cancelled", "interrupted":
			return scan
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan never reached a terminal state")
	return core.Scan{}
}

func waitScanDeleted(t *testing.T, db *database.DB, scanID string) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := db.Scan(context.Background(), scanID); err != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("scan %s was not deleted", scanID)
}

func seedTerminalPRScan(t *testing.T, db *database.DB, workspaceID, diffKey string, started time.Time) string {
	t.Helper()
	id := database.NewID()
	if _, err := db.CreateScan(context.Background(), core.Scan{ID: id, WorkspaceID: workspaceID, Kind: core.ScanKindDiff, Profile: "standard", State: "completed", DiffKey: diffKey}); err != nil {
		t.Fatal(err)
	}
	stamp := started.UTC().Format(time.RFC3339Nano)
	if _, err := db.SQL.ExecContext(context.Background(), `UPDATE scans SET started_at=?,finished_at=? WHERE id=?`, stamp, stamp, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func writeScanRefs(t *testing.T, storePath, scanID, headSHA, baseSHA string) {
	t.Helper()
	for _, item := range []struct{ ref, sha string }{{"head", headSHA}, {"base", baseSHA}} {
		cmd := exec.Command("git", "--git-dir="+storePath, "update-ref", "refs/bluntcode/scans/"+scanID+"/"+item.ref, item.sha)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("write scan ref: %v\n%s", err, out)
		}
	}
}

func TestAutomaticPruneCleansPRRefsBeforeTerminalState(t *testing.T) {
	fx := newPRFixture(t)
	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	work, err := db.CreateWorkspace(context.Background(), core.Workspace{Name: "user", RootPath: fx.userRepo, GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	registry := analyzers.NewRegistry()
	if err := registry.Register(&contentAnalyzer{}); err != nil {
		t.Fatal(err)
	}
	engine := scans.New(db, registry, events.New(), paths.ReportsDir, paths.ToolsDir, nil)
	store := NewStore(paths.DataDir)
	svc, _, _ := serviceForTest(fx, store, testPR(fx, fx.headSHA))
	credential := auth.Credential{Host: fx.repo.Host, Kind: auth.KindGitHubToken, Token: "TESTSECRET", Source: auth.SourceEnvironment}
	storePath, err := store.EnsureClone(context.Background(), fx.repo, credential)
	if err != nil {
		t.Fatal(err)
	}
	diffKey := "github.com/acme/app#7"
	baseStarted := time.Now().UTC().Add(-time.Hour)
	var oldIDs []string
	for i := 0; i < 5; i++ {
		id := seedTerminalPRScan(t, db, work.ID, diffKey, baseStarted.Add(time.Duration(i)*time.Minute))
		oldIDs = append(oldIDs, id)
		writeScanRefs(t, storePath, id, fx.headSHA, fx.baseSHA)
	}

	var scan core.Scan
	var mu sync.Mutex
	cleanedBeforeTerminal := false
	engine.SetDiffRefCleaner(func(ctx context.Context, ids []string) {
		for _, id := range ids {
			if id != oldIDs[0] {
				continue
			}
			mu.Lock()
			scanID := scan.ID
			current, err := db.Scan(context.Background(), scanID)
			if err == nil && scanID != "" && current.State != "completed" && current.State != "completed_with_warnings" && current.State != "failed" && current.State != "cancelled" && current.State != "interrupted" {
				cleanedBeforeTerminal = true
			}
			mu.Unlock()
		}
		if err := store.DeleteScanRefsMany(ctx, ids); err != nil {
			t.Errorf("clean scan refs: %v", err)
		}
	})

	req, err := svc.BuildRequest(context.Background(), work, "7", "")
	if err != nil {
		t.Fatal(err)
	}
	started, err := engine.StartDiff(context.Background(), work, req)
	if err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	scan = started
	mu.Unlock()
	final := waitTerminal(t, db, scan.ID)
	if final.State != "completed" && final.State != "completed_with_warnings" {
		t.Fatalf("scan failed: state=%s error=%q", final.State, final.ErrorSummary)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	if err := engine.Shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
	cancel()
	mu.Lock()
	ordered := cleanedBeforeTerminal
	mu.Unlock()
	if !ordered {
		t.Fatal("oldest PR refs were not cleaned before the completing scan became terminal")
	}
	waitScanDeleted(t, db, oldIDs[0])
	if refsExist(t, storePath, oldIDs[0]) {
		t.Fatal("automatic prune left oldest scan refs")
	}
	if !refsExist(t, storePath, oldIDs[1]) {
		t.Fatal("automatic prune removed refs for a retained scan")
	}
	if !refsExist(t, storePath, scan.ID) {
		t.Fatal("automatic prune removed refs for the completing scan")
	}
}

func TestEndToEndPRScanUsesStoreAndIgnoresHeadControlFile(t *testing.T) {
	fx := newPRFixture(t)
	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	work, err := db.CreateWorkspace(context.Background(), core.Workspace{Name: "user", RootPath: fx.userRepo, GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	registry := analyzers.NewRegistry()
	if err := registry.Register(&contentAnalyzer{}); err != nil {
		t.Fatal(err)
	}
	engine := scans.New(db, registry, events.New(), paths.ReportsDir, paths.ToolsDir, nil)
	store := NewStore(paths.DataDir)
	svc, _, _ := serviceForTest(fx, store, testPR(fx, fx.headSHA))
	hostileHome := t.TempDir()
	hostileHooks := filepath.Join(hostileHome, "hooks")
	if err := os.MkdirAll(hostileHooks, 0o700); err != nil {
		t.Fatal(err)
	}
	hookMarker := filepath.Join(hostileHome, "hook-ran")
	writeFile(t, hostileHooks, "pre-auto-gc", "#!/bin/sh\necho ran > \""+filepath.ToSlash(hookMarker)+"\"\n")
	globalConfig := filepath.Join(hostileHome, ".gitconfig")
	git(t, "", "config", "--file", globalConfig, "url.file:///definitely-not-a-repo/.insteadOf", fx.remote)
	git(t, "", "config", "--file", globalConfig, "core.hooksPath", hostileHooks)
	t.Setenv("HOME", hostileHome)
	t.Setenv("USERPROFILE", hostileHome)
	req, err := svc.BuildRequest(context.Background(), work, "https://github.com/acme/app/pull/7", "")
	if err != nil {
		t.Fatal(err)
	}
	scan, err := engine.StartDiff(context.Background(), work, req)
	if err != nil {
		t.Fatal(err)
	}
	final := waitTerminal(t, db, scan.ID)
	if final.State != "completed" && final.State != "completed_with_warnings" {
		t.Fatalf("scan failed: state=%s error=%q", final.State, final.ErrorSummary)
	}
	if final.DiffSource != "pr" || final.PRMeta == nil || final.PRMeta.HeadSHA != fx.headSHA || final.PRMeta.BaseTipSHA != fx.baseSHA {
		t.Fatalf("PR provenance was not persisted: %#v", final.PRMeta)
	}
	if final.BaseSHA != fx.mergeBaseSHA {
		t.Fatalf("diff base SHA=%q, want live-base merge-base %q (base tip %q)", final.BaseSHA, fx.mergeBaseSHA, fx.baseSHA)
	}
	if _, err := os.Stat(hookMarker); !os.IsNotExist(err) {
		t.Fatal("hostile global hook ran inside the isolated PR store")
	}
	var introduced int
	if err := db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM findings WHERE scan_id=? AND rule_id='medium' AND diff_class='introduced'`, scan.ID).Scan(&introduced); err != nil {
		t.Fatal(err)
	}
	if introduced != 1 {
		t.Fatalf("head-side .bluntcodeignore hid or duplicated the changed file, introduced=%d", introduced)
	}
	if final.DiffVerdict != "block" {
		t.Fatalf("base pr.block_on=medium+ did not fail the medium finding: verdict=%q", final.DiffVerdict)
	}
	storePath, _ := store.Path(fx.repo)
	if !refsExist(t, storePath, scan.ID) {
		t.Fatal("successful scan did not retain scan refs for preview")
	}
	refs, _ := exec.Command("git", "-C", fx.userRepo, "for-each-ref").CombinedOutput()
	objects, _ := exec.Command("git", "-C", fx.userRepo, "count-objects").CombinedOutput()
	if strings.TrimSpace(string(refs)) != "" || !strings.HasPrefix(strings.TrimSpace(string(objects)), "0 objects") {
		t.Fatalf("user repository gained refs or objects: refs=%q objects=%q", refs, objects)
	}
	resolved, ok := store.PreviewRepo(final)
	if !ok || resolved != storePath {
		t.Fatalf("preview did not resolve canonical store: %q %v", resolved, ok)
	}
	if err := store.DeleteScanRefsMany(context.Background(), []string{scan.ID}); err != nil {
		t.Fatal(err)
	}
	if refsExist(t, storePath, scan.ID) {
		t.Fatal("scan ref cleanup left refs behind")
	}
}
