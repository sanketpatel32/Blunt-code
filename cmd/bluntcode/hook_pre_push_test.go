package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/config"
	"bluntcode/internal/database"
	"bluntcode/internal/gitx"
	"bluntcode/internal/instance"
)

func prePushMainRepo(t *testing.T, base string) string {
	t.Helper()
	repo := hookTestRepo(t, base)
	cliDiffGit(t, repo, "branch", "-M", "main")
	return repo
}

func commitPrePushMainPy(t *testing.T, repo, content, message string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, repo, "add", "main.py")
	cliDiffGit(t, repo, "commit", "-m", message)
	return cliDiffGit(t, repo, "rev-parse", "HEAD")
}

func runPrePushInRepo(t *testing.T, repo, input string) (int, string, string) {
	t.Helper()
	chdirForHookTest(t, repo)
	previous := hookStdin
	hookStdin = strings.NewReader(input)
	t.Cleanup(func() { hookStdin = previous })
	var stdout, stderr bytes.Buffer
	code := runHook([]string{"run", "pre-push", "origin", "unused-url"}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

type prePushDiffRow struct {
	baseSHA    string
	headSHA    string
	diffSource string
	profile    string
}

func prePushDiffRows(t *testing.T, app *appCore, workspaceID string) []prePushDiffRow {
	t.Helper()
	rows, err := app.db.SQL.QueryContext(context.Background(), `SELECT COALESCE(base_sha, ''), COALESCE(head_sha, ''), COALESCE(diff_source, ''), profile FROM scans WHERE (? = '' OR workspace_id = ?) AND kind = 'diff' ORDER BY rowid`, workspaceID, workspaceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []prePushDiffRow
	for rows.Next() {
		var row prePushDiffRow
		if err := rows.Scan(&row.baseSHA, &row.headSHA, &row.diffSource, &row.profile); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func prePushInputLine(localRef, localOID, remoteRef, remoteOID string) string {
	return fmt.Sprintf("%s %s %s %s\n", localRef, localOID, remoteRef, remoteOID)
}

func zeroPrePushOID() string {
	return strings.Repeat("0", 40)
}

func TestHookPrePushExistingBranchScansRemoteTip(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	remoteSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	localSHA := commitPrePushMainPy(t, repo, "print('head')\n# BC_HIGH\n", "head")

	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/main", localSHA, "refs/heads/main", remoteSHA)
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 1 {
		t.Fatalf("exit = %d, want introduced high gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "git push --no-verify") {
		t.Fatalf("blocked push stderr lacks bypass hint:\n%s", stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 1 {
		t.Fatalf("diff scan rows = %d, want 1", len(rows))
	}
	if rows[0].baseSHA != remoteSHA || rows[0].headSHA != localSHA || rows[0].diffSource != "hook" {
		t.Fatalf("diff provenance = %+v, want base %s head %s hook", rows[0], remoteSHA, localSHA)
	}
}

func TestHookPrePushForcePushUsesPresentRemoteTipDirectly(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	remoteSHA := commitPrePushMainPy(t, repo, "print('remote')\n", "remote tip")
	cliDiffGit(t, repo, "reset", "--hard", "HEAD~1")
	localSHA := commitPrePushMainPy(t, repo, "print('force')\n# BC_HIGH\n", "force head")

	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/main", localSHA, "refs/heads/main", remoteSHA)
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 1 {
		t.Fatalf("exit = %d, want direct remote-tip diff gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 1 || rows[0].baseSHA != remoteSHA || rows[0].headSHA != localSHA {
		t.Fatalf("force-push diff rows = %+v, want base %s head %s", rows, remoteSHA, localSHA)
	}
}

func TestResolvePrePushBaseFallsBackWhenRemoteTipIsMissingLocally(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	baseSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	cliDiffGit(t, repo, "update-ref", "refs/remotes/origin/main", baseSHA)
	cliDiffGit(t, repo, "checkout", "-b", "feature")
	localSHA := commitPrePushMainPy(t, repo, "print('feature')\n", "feature")
	missingRemoteTip := strings.Repeat("f", 40)

	base, err := resolvePrePushBase(context.Background(), repo, "origin", prePushRef{
		localRef:  "refs/heads/feature",
		localOID:  localSHA,
		remoteRef: "refs/heads/feature",
		remoteOID: missingRemoteTip,
	})
	if err != nil {
		t.Fatalf("resolvePrePushBase: %v", err)
	}
	if base != baseSHA {
		t.Fatalf("base = %s, want fallback merge-base %s", base, baseSHA)
	}
}

func TestHookPrePushNewBranchUsesFallbackMergeBase(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	baseSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	cliDiffGit(t, repo, "update-ref", "refs/remotes/origin/main", baseSHA)
	cliDiffGit(t, repo, "checkout", "-b", "feature")
	localSHA := commitPrePushMainPy(t, repo, "print('feature')\n# BC_HIGH\n", "feature")

	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/feature", localSHA, "refs/heads/feature", zeroPrePushOID())
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 1 {
		t.Fatalf("exit = %d, want fallback diff gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 1 || rows[0].baseSHA != baseSHA || rows[0].headSHA != localSHA {
		t.Fatalf("new-branch diff rows = %+v, want merge-base %s head %s", rows, baseSHA, localSHA)
	}
}

func TestHookPrePushDeletionSkipsScan(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	remoteSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/main", zeroPrePushOID(), "refs/heads/main", remoteSHA)
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 0 {
		t.Fatalf("exit = %d, want deletion skip exit 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if rows := prePushDiffRows(t, app, work.ID); len(rows) != 0 {
		t.Fatalf("deletion created %d diff scans, want 0", len(rows))
	}
}

func TestHookPrePushUpToDateRefSkipsScan(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n# BC_HIGH\n")
	tip := cliDiffGit(t, repo, "rev-parse", "HEAD")
	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	code, stdout, stderr := runPrePushInRepo(t, repo, prePushInputLine("refs/heads/main", tip, "refs/heads/main", tip))
	if code != 0 {
		t.Fatalf("exit = %d, want up-to-date skip exit 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if rows := prePushDiffRows(t, app, work.ID); len(rows) != 0 {
		t.Fatalf("up-to-date ref created %d diff scans, want 0", len(rows))
	}
}

func TestHookPrePushSeveralRefsScansAllAndAggregatesWorst(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	cliDiffGit(t, repo, "checkout", "-b", "feature-one")
	firstSHA := commitPrePushMainPy(t, repo, "print('one')\n# BC_HIGH\n", "one")
	cliDiffGit(t, repo, "checkout", "main")
	cliDiffGit(t, repo, "checkout", "-b", "feature-two")
	secondSHA := commitPrePushMainPy(t, repo, "print('two')\n", "two")

	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/feature-one", firstSHA, "refs/heads/feature-one", zeroPrePushOID()) +
		prePushInputLine("refs/heads/feature-two", secondSHA, "refs/heads/feature-two", zeroPrePushOID())
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 1 {
		t.Fatalf("exit = %d, want worst gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 2 {
		t.Fatalf("diff scan rows = %d, want 2", len(rows))
	}
	if rows[0].headSHA != firstSHA || rows[1].headSHA != secondSHA {
		t.Fatalf("scan heads/order = %+v, want %s then %s", rows, firstSHA, secondSHA)
	}
}

// A clone's refs/remotes/origin/HEAD is a symref to origin's default branch;
// without it the explicit refs/remotes/origin/main candidate is used.
func TestHookPrePushCloneUsesOriginHeadSymrefOrOriginMain(t *testing.T) {
	for _, dropHead := range []bool{false, true} {
		t.Run(fmt.Sprintf("drop origin HEAD=%v", dropHead), func(t *testing.T) {
			source := prePushMainRepo(t, "print('base')\n")
			baseSHA := cliDiffGit(t, source, "rev-parse", "HEAD")
			bare := filepath.Join(t.TempDir(), "remote.git")
			cliDiffGit(t, source, "init", "--bare", bare)
			cliDiffGit(t, source, "remote", "add", "origin", bare)
			cliDiffGit(t, source, "push", "-u", "origin", "main")
			cliDiffGit(t, source, "--git-dir", bare, "symbolic-ref", "HEAD", "refs/heads/main")
			clone := filepath.Join(t.TempDir(), "clone")
			cliDiffGit(t, source, "clone", bare, clone)
			cliDiffGit(t, clone, "config", "user.email", "clone@example.test")
			cliDiffGit(t, clone, "config", "user.name", "Clone Test")
			if got := cliDiffGit(t, clone, "symbolic-ref", "refs/remotes/origin/HEAD"); got != "refs/remotes/origin/main" {
				t.Fatalf("origin/HEAD symref = %q, want refs/remotes/origin/main", got)
			}
			if dropHead {
				cliDiffGit(t, clone, "update-ref", "--no-deref", "-d", "refs/remotes/origin/HEAD")
			}

			cliDiffGit(t, clone, "checkout", "-b", "feature")
			localSHA := commitPrePushMainPy(t, clone, "print('clone')\n# BC_HIGH\n", "clone feature")
			app, work := cliDiffCore(t, clone, &cliDiffAnalyzer{})
			useTestScanCore(t, app)
			input := prePushInputLine("refs/heads/feature", localSHA, "refs/heads/feature", zeroPrePushOID())
			code, stdout, stderr := runPrePushInRepo(t, clone, input)
			if code != 1 {
				t.Fatalf("exit = %d, want tracking-ref fallback gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			rows := prePushDiffRows(t, app, work.ID)
			if len(rows) != 1 || rows[0].baseSHA != baseSHA {
				t.Fatalf("clone fallback rows = %+v, want base %s", rows, baseSHA)
			}
		})
	}
}

// Local branches and same-named tags are not evidence the remote has a commit:
// with no remote-tracking ref the whole pushed tree is scanned.
func TestHookPrePushWithoutRemoteTrackingRefScansEmptyTree(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n# BC_HIGH unpushed\n")
	cliDiffGit(t, repo, "tag", "master")
	cliDiffGit(t, repo, "checkout", "-b", "topic")
	localSHA := commitPrePushMainPy(t, repo, "print('topic')\n# BC_HIGH unpushed\n", "topic")
	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/topic", localSHA, "refs/heads/topic", zeroPrePushOID())
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 1 {
		t.Fatalf("exit = %d, want empty-tree gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 1 || rows[0].baseSHA != gitx.EmptyTree || rows[0].headSHA != localSHA {
		t.Fatalf("no-tracking-ref rows = %+v, want base %s head %s", rows, gitx.EmptyTree, localSHA)
	}
}

type realPushRepo struct {
	repo, remote, dataDir string
}

// newRealPushRepo makes a fresh repo with a bare path remote added (no clone,
// so no remote-tracking refs exist) and the pre-push hook installed. Local
// mode runs the hook against a hermetic scan core in dataDir.
func newRealPushRepo(t *testing.T, local bool) realPushRepo {
	t.Helper()
	r := realPushRepo{repo: hookTestRepo(t, ""), remote: filepath.Join(t.TempDir(), "remote.git")}
	cliDiffGit(t, r.repo, "init", "--bare", r.remote)
	cliDiffGit(t, r.repo, "remote", "add", "origin", r.remote)
	cliDiffGit(t, r.repo, "checkout", "-b", "main")
	installNamedHookHelper(t, r.repo, "pre-push")
	if local {
		isolateDataDir(t)
		r.dataDir = t.TempDir()
		t.Setenv("BLUNTCODE_HOOK_HELPER_DATA", r.dataDir)
	}
	return r
}

func (r realPushRepo) push(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"push"}, args...)...)
	cmd.Dir = r.repo
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r realPushRepo) remoteHas(t *testing.T, ref string) bool {
	t.Helper()
	cmd := exec.Command("git", "--git-dir", r.remote, "rev-parse", "--verify", "--quiet", ref)
	return cmd.Run() == nil
}

func (r realPushRepo) diffRows(t *testing.T) []prePushDiffRow {
	t.Helper()
	paths, err := config.NewPaths(r.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	return prePushDiffRows(t, &appCore{db: db}, "")
}

func TestHookPrePushRealGitFirstPushScansWholeTree(t *testing.T) {
	r := newRealPushRepo(t, true)
	tip := commitPrePushMainPy(t, r.repo, "print('first')\n# BC_HIGH first push secret\n", "first")
	out, err := r.push(t, "-u", "origin", "main")
	if err == nil || !strings.Contains(out, "push blocked") {
		t.Fatalf("first push with secret err=%v, want blocked:\n%s", err, out)
	}
	if r.remoteHas(t, "refs/heads/main") {
		t.Fatal("blocked first push still reached the remote")
	}
	rows := r.diffRows(t)
	if len(rows) != 1 || rows[0].baseSHA != gitx.EmptyTree || rows[0].headSHA != tip {
		t.Fatalf("first push rows = %+v, want base %s head %s", rows, gitx.EmptyTree, tip)
	}
}

func TestHookPrePushRealGitCleanFirstPushThenIncrementalPush(t *testing.T) {
	r := newRealPushRepo(t, true)
	first := commitPrePushMainPy(t, r.repo, "print('clean')\n", "first")
	if out, err := r.push(t, "-u", "origin", "main"); err != nil {
		t.Fatalf("clean first push: %v\n%s", err, out)
	}
	second := commitPrePushMainPy(t, r.repo, "print('clean again')\n", "second")
	if out, err := r.push(t, "origin", "main"); err != nil {
		t.Fatalf("clean second push: %v\n%s", err, out)
	}
	if !r.remoteHas(t, second) {
		t.Fatal("second push did not reach the remote")
	}
	rows := r.diffRows(t)
	if len(rows) != 2 || rows[0].baseSHA != gitx.EmptyTree || rows[0].headSHA != first || rows[1].baseSHA != first || rows[1].headSHA != second {
		t.Fatalf("push rows = %+v, want empty-tree..%s then %s..%s", rows, first, first, second)
	}
}

func TestHookPrePushRealGitUnpushedLocalMainSecretBlocksFeaturePush(t *testing.T) {
	r := newRealPushRepo(t, true)
	pushed := commitPrePushMainPy(t, r.repo, "print('clean')\n", "pushed")
	if out, err := r.push(t, "-u", "origin", "main"); err != nil {
		t.Fatalf("clean first push: %v\n%s", err, out)
	}
	commitPrePushMainPy(t, r.repo, "print('clean')\n# BC_HIGH local main secret\n", "unpushed secret")
	cliDiffGit(t, r.repo, "checkout", "-b", "feature")
	if err := os.WriteFile(filepath.Join(r.repo, "feature.txt"), []byte("feature\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, r.repo, "add", "feature.txt")
	cliDiffGit(t, r.repo, "commit", "-m", "feature")
	tip := cliDiffGit(t, r.repo, "rev-parse", "HEAD")
	out, err := r.push(t, "origin", "feature")
	if err == nil || !strings.Contains(out, "push blocked") {
		t.Fatalf("feature push carrying unpushed secret err=%v, want blocked:\n%s", err, out)
	}
	if r.remoteHas(t, "refs/heads/feature") {
		t.Fatal("blocked feature push still reached the remote")
	}
	rows := r.diffRows(t)
	if len(rows) != 2 || rows[1].baseSHA != pushed || rows[1].headSHA != tip {
		t.Fatalf("feature push rows = %+v, want base origin/main %s head %s", rows, pushed, tip)
	}
}

func TestHookPrePushRealGitHandoffFirstPushSendsEmptyTreeBase(t *testing.T) {
	r := newRealPushRepo(t, false)
	introduced := analyzers.Finding{AnalyzerID: "test", RuleID: "high", Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, RelativePath: "main.py", StartLine: 2, DiffClass: "introduced"}
	fake := &proxyFake{kind: "diff", profile: "standard", state: "completed", diffVerdict: "block", findings: []analyzers.Finding{introduced}}
	holdHookHandoffInstance(t, fake)
	tip := commitPrePushMainPy(t, r.repo, "print('first')\n# BC_HIGH first push secret\n", "first")
	out, err := r.push(t, "-u", "origin", "main")
	if err == nil || !strings.Contains(out, "push blocked") {
		t.Fatalf("handoff first push err=%v, want blocked:\n%s", err, out)
	}
	body := hookScanPostBody(t, fake)
	if body["base"] != gitx.EmptyTree || body["head"] != tip || body["merge_base"] != false {
		t.Fatalf("handoff scan body = %#v, want base %s head %s merge_base false", body, gitx.EmptyTree, tip)
	}
	if r.remoteHas(t, "refs/heads/main") {
		t.Fatal("blocked handoff push still reached the remote")
	}
}

func TestHookPrePushAnalyzerFailurePreservesOperationalExit(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	remoteSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	localSHA := commitPrePushMainPy(t, repo, "print('head')\n", "head")
	app, _ := cliDiffCore(t, repo, &cliDiffAnalyzer{fail: true})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/main", localSHA, "refs/heads/main", remoteSHA)
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 3 {
		t.Fatalf("exit = %d, want operational incomplete exit 3\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestHookPrePushRemoteScanUsesPrePushConfigAndPinnedOID(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	remoteSHA := cliDiffGit(t, repo, "rev-parse", "HEAD")
	localSHA := commitPrePushMainPy(t, repo, "print('head')\n", "head")
	writeScanRepoConfig(t, repo, `version: 1
profile: quick
gate:
  fail_on: low
hooks:
  pre_push:
    profile: deep
    fail_on: critical
    timeout: 5s
`)
	fake := &proxyFake{kind: "diff", profile: "deep", state: "completed", diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	previous := openScanCore
	openScanCore = func() (*appCore, func(), error) { return nil, func() {}, instance.ErrAlreadyRunning }
	t.Cleanup(func() { openScanCore = previous })

	input := prePushInputLine("refs/heads/main", localSHA, "refs/heads/main", remoteSHA)
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 0 {
		t.Fatalf("exit = %d, want proxy pass 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if len(fake.scanPosts) != 1 {
		t.Fatalf("scan posts = %d, want 1", len(fake.scanPosts))
	}
	body := fake.scanPosts[0]
	for _, fragment := range []string{`"base":"` + remoteSHA + `"`, `"head":"` + localSHA + `"`, `"merge_base":false`, `"profile":"deep"`, `"fail_on":"critical+"`} {
		if !strings.Contains(body, fragment) {
			t.Fatalf("remote scan body missing %s: %s", fragment, body)
		}
	}
}

func TestReadPrePushRefsRejectsInvalidInput(t *testing.T) {
	valid := strings.Repeat("1", 40)
	refs, err := readPrePushRefs(strings.NewReader(prePushInputLine("refs/heads/main", valid, "refs/heads/main", zeroPrePushOID())))
	if err != nil || len(refs) != 1 {
		t.Fatalf("valid input refs=%+v err=%v", refs, err)
	}
	for _, input := range []string{
		"refs/heads/main nothex refs/heads/main " + zeroPrePushOID() + "\n",
		"refs/heads/main " + valid + " refs/heads/main\n",
		strings.Repeat("x", prePushMaxLineBytes+1) + "\n",
	} {
		if _, err := readPrePushRefs(strings.NewReader(input)); err == nil {
			t.Fatalf("invalid input %q unexpectedly accepted", input)
		}
	}
}
