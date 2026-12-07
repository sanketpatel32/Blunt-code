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
	rows, err := app.db.SQL.QueryContext(context.Background(), `SELECT COALESCE(base_sha, ''), COALESCE(head_sha, ''), COALESCE(diff_source, ''), profile FROM scans WHERE workspace_id = ? AND kind = 'diff' ORDER BY rowid`, workspaceID)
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

func TestHookPrePushCloneWithoutOriginHeadFallsBackToMain(t *testing.T) {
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
	cmd := exec.Command("git", "update-ref", "-d", "refs/remotes/origin/HEAD")
	cmd.Dir = clone
	_ = cmd.Run()

	cliDiffGit(t, clone, "checkout", "-b", "feature")
	localSHA := commitPrePushMainPy(t, clone, "print('clone')\n# BC_HIGH\n", "clone feature")
	app, work := cliDiffCore(t, clone, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/feature", localSHA, "refs/heads/feature", zeroPrePushOID())
	code, stdout, stderr := runPrePushInRepo(t, clone, input)
	if code != 1 {
		t.Fatalf("exit = %d, want main fallback gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	rows := prePushDiffRows(t, app, work.ID)
	if len(rows) != 1 || rows[0].baseSHA != baseSHA {
		t.Fatalf("clone fallback rows = %+v, want base %s", rows, baseSHA)
	}
}

func TestHookPrePushNoMergeBaseCandidateWarnsAndAllows(t *testing.T) {
	repo := prePushMainRepo(t, "print('base')\n")
	cliDiffGit(t, repo, "branch", "-M", "topic")
	localSHA := commitPrePushMainPy(t, repo, "print('topic')\n# BC_HIGH\n", "topic")
	app, work := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	input := prePushInputLine("refs/heads/topic", localSHA, "refs/heads/topic", zeroPrePushOID())
	code, stdout, stderr := runPrePushInRepo(t, repo, input)
	if code != 0 {
		t.Fatalf("exit = %d, want no-candidate allow exit 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if !strings.Contains(stderr, "no merge-base candidate resolved") {
		t.Fatalf("missing no-candidate warning:\n%s", stderr)
	}
	if rows := prePushDiffRows(t, app, work.ID); len(rows) != 0 {
		t.Fatalf("no-candidate fallback created %d diff scans, want 0", len(rows))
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
