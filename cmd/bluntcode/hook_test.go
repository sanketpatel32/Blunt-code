package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/config"
	"bluntcode/internal/instance"
	"bluntcode/internal/repoconfig"
	"bluntcode/internal/scans"
)

func hookTestRepo(t *testing.T, base string) string {
	t.Helper()
	return hookTestRepoFile(t, base, "main.py")
}

func hookTestRepoFile(t *testing.T, base, name string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	cliDiffGit(t, repo, "init")
	cliDiffGit(t, repo, "config", "user.email", "hook@example.test")
	cliDiffGit(t, repo, "config", "user.name", "Hook Test")
	if base != "" {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(base), 0o600); err != nil {
			t.Fatal(err)
		}
		cliDiffGit(t, repo, "add", name)
		cliDiffGit(t, repo, "commit", "-m", "base")
	}
	return repo
}

func chdirForHookTest(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
}

func runHookInRepo(t *testing.T, repo string) (int, string, string) {
	t.Helper()
	chdirForHookTest(t, repo)
	var stdout, stderr bytes.Buffer
	code := runHook([]string{"run", "pre-commit"}, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestHookPreCommitScansHookProvidedIndexNotWorktree(t *testing.T) {
	for _, mode := range []string{"relative", "absolute"} {
		t.Run(mode, func(t *testing.T) {
			repo := hookTestRepo(t, "print('base')\n")
			staged := "print('base')\n# BC_HIGH staged-only\n"
			if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte(staged), 0o600); err != nil {
				t.Fatal(err)
			}
			cliDiffGit(t, repo, "add", "main.py")
			index, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
			if err != nil {
				t.Fatal(err)
			}
			customIndex := filepath.Join(t.TempDir(), "hook-index")
			indexEnv := customIndex
			if mode == "relative" {
				customIndex = filepath.Join(repo, ".git", "hook-index")
				indexEnv = ".git/hook-index"
			}
			if err := os.WriteFile(customIndex, index, 0o600); err != nil {
				t.Fatal(err)
			}
			cliDiffGit(t, repo, "reset", "-q", "--", "main.py")
			if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('base')\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GIT_INDEX_FILE", indexEnv)

			app, _ := cliDiffCore(t, repo, &cliDiffAnalyzer{})
			useTestScanCore(t, app)
			code, stdout, stderr := runHookInRepo(t, repo)
			if code != 1 {
				t.Fatalf("hook exit = %d, want staged high gate exit 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
			}
			if !strings.Contains(stdout, "introduced 1") {
				t.Fatalf("human output does not report the introduced staged finding:\n%s", stdout)
			}
		})
	}
}

func TestHookPreCommitStagedDeletionPasses(t *testing.T) {
	repo := hookTestRepo(t, "print('base')\n")
	cliDiffGit(t, repo, "rm", "-q", "main.py")

	app, _ := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	code, stdout, stderr := runHookInRepo(t, repo)
	if code != 0 {
		t.Fatalf("hook exit = %d, want staged deletion pass 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestHookPreCommitInitialCommitPasses(t *testing.T) {
	repo := hookTestRepo(t, "")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('initial')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, repo, "add", "main.py")

	app, _ := cliDiffCore(t, repo, &cliDiffAnalyzer{})
	useTestScanCore(t, app)
	code, stdout, stderr := runHookInRepo(t, repo)
	if code != 0 {
		t.Fatalf("hook exit = %d, want unborn HEAD pass 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestHookInstallPreservesForeignHook(t *testing.T) {
	repo := hookTestRepo(t, "")
	hookPath := filepath.Join(repo, ".git", "hooks", "pre-commit")
	foreign := []byte("#!/bin/sh\necho foreign\n")
	if err := os.WriteFile(hookPath, foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runHook([]string{"install", repo}, &stdout, &stderr)
	if code == 0 {
		t.Fatalf("install exit = 0, want refusal for foreign hook\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
	after, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, foreign) {
		t.Fatalf("foreign hook changed:\n%s", after)
	}
	if !strings.Contains(stderr.String(), "refusing to overwrite") || !strings.Contains(stderr.String(), `hook run pre-commit "$@" || exit $?`) {
		t.Fatalf("refusal output missing chaining snippet:\n%s", stderr.String())
	}
}

func TestHookInstallForceOverwritesForeignHook(t *testing.T) {
	repo := hookTestRepo(t, "")
	hookPath := filepath.Join(repo, ".git", "hooks", "pre-commit")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\necho foreign\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := runHook([]string{"install", "--force", repo}, &stdout, &stderr); code != 0 {
		t.Fatalf("force install exit = %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	content, err := os.ReadFile(hookPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(content, []byte(hookMarker)) || bytes.Contains(content, []byte("echo foreign")) {
		t.Fatalf("force install did not replace the foreign hook with an owned hook:\n%s", content)
	}
}

func TestHookInstallUsesHooksPathQuotesExecutableAndUninstallsOwnedOnly(t *testing.T) {
	repo := hookTestRepo(t, "")
	cliDiffGit(t, repo, "config", "core.hooksPath", "custom-hooks")
	exe := "C:/Tools/Blunt Code/blunt code's.exe"
	previous := hookExecutable
	hookExecutable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { hookExecutable = previous })

	var stdout, stderr bytes.Buffer
	if code := runHook([]string{"install", "--pre-commit", repo}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit nonzero: %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	hooksDir := filepath.Join(repo, "custom-hooks")
	content, err := os.ReadFile(filepath.Join(hooksDir, "pre-commit"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(content)
	if !strings.Contains(text, hookMarker) || !strings.Contains(text, `exec 'C:/Tools/Blunt Code/blunt code'"'"'s.exe' hook run pre-commit "$@"`) {
		t.Fatalf("owned hook is not safely quoted marker-owned sh:\n%s", text)
	}
	if strings.Contains(text, `\`) {
		t.Fatalf("hook executable path uses backslashes:\n%s", text)
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "hooks", "pre-commit")); !os.IsNotExist(err) {
		t.Fatalf("install ignored core.hooksPath and wrote .git/hooks: %v", err)
	}

	foreignPush := filepath.Join(hooksDir, "pre-push")
	foreign := []byte("#!/bin/sh\necho foreign-push\n")
	if err := os.WriteFile(foreignPush, foreign, 0o700); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := runHook([]string{"uninstall", "--pre-push", repo}, &stdout, &stderr); code == 0 {
		t.Fatalf("uninstall of foreign pre-push unexpectedly succeeded\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
	after, err := os.ReadFile(foreignPush)
	if err != nil || !bytes.Equal(after, foreign) {
		t.Fatalf("foreign pre-push changed, err=%v:\n%s", err, after)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runHook([]string{"uninstall", repo}, &stdout, &stderr); code != 0 {
		t.Fatalf("uninstall owned pre-commit failed: %d\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(filepath.Join(hooksDir, "pre-commit")); !os.IsNotExist(err) {
		t.Fatalf("owned pre-commit still exists after uninstall: %v", err)
	}
}

func TestHookInstallFlagForms(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		path      string
		preCommit bool
		prePush   bool
		force     bool
	}{
		{name: "default pre-commit", path: ".", preCommit: true},
		{name: "flags before path", args: []string{"--pre-commit", "--pre-push", "repo"}, path: "repo", preCommit: true, prePush: true},
		{name: "path before flags", args: []string{"repo", "--pre-push"}, path: "repo", prePush: true},
		{name: "force with path", args: []string{"--force", "repo", "--pre-commit"}, path: "repo", preCommit: true, force: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			cfg, err := parseHookInstallFlags("install", tt.args, &stderr)
			if err != nil {
				t.Fatal(err)
			}
			if cfg.path != tt.path || cfg.preCommit != tt.preCommit || cfg.prePush != tt.prePush || cfg.force != tt.force {
				t.Fatalf("parsed %+v, want path=%q preCommit=%v prePush=%v force=%v", cfg, tt.path, tt.preCommit, tt.prePush, tt.force)
			}
		})
	}
}

func installHookHelper(t *testing.T, repo string) {
	t.Helper()
	installNamedHookHelper(t, repo, "pre-commit")
}

// installNamedHookHelper installs a real git hook that re-enters this test
// binary, so git itself supplies the hook arguments, stdin and environment.
func installNamedHookHelper(t *testing.T, repo, hook string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content := "#!/bin/sh\nBLUNTCODE_HOOK_HELPER=" + hook + "\nexport BLUNTCODE_HOOK_HELPER\nexec " + shQuote(filepath.ToSlash(exe)) + " " + shQuote("-test.run=^TestHookHelperProcess$") + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(repo, ".git", "hooks", hook), []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

// TestHookHelperProcess runs as the hook. BLUNTCODE_HOOK_HELPER_DATA selects
// local scan mode against a hermetic scan core in that data directory;
// without it the real core open is used (the handoff tests hold the lock).
func TestHookHelperProcess(t *testing.T) {
	hook := os.Getenv("BLUNTCODE_HOOK_HELPER")
	if hook == "" {
		return
	}
	if dataDir := os.Getenv("BLUNTCODE_HOOK_HELPER_DATA"); dataDir != "" {
		useTestScanCore(t, cliDiffApp(t, dataDir, &cliDiffAnalyzer{}))
	}
	os.Exit(runHook(append([]string{"run", hook}, flag.Args()...), os.Stdout, os.Stderr))
}

func holdHookHandoffInstance(t *testing.T, fake *proxyFake) {
	t.Helper()
	pointProxyAt(t, newProxyFakeServer(t, fake))
	paths, err := config.DefaultPaths()
	if err != nil {
		t.Fatal(err)
	}
	guard, err := instance.Acquire(paths.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = guard.Close() })
}

func useAlreadyRunningScanCore(t *testing.T) {
	t.Helper()
	previous := openScanCore
	openScanCore = func() (*appCore, func(), error) { return nil, nil, instance.ErrAlreadyRunning }
	t.Cleanup(func() { openScanCore = previous })
}

func gitWithIndex(t *testing.T, repo, indexPath string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, "GIT_INDEX_FILE") {
			env = append(env, entry)
		}
	}
	cmd.Env = append(env, "GIT_INDEX_FILE="+indexPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s with index %s: %v\n%s", strings.Join(args, " "), indexPath, err, out)
	}
	return strings.TrimSpace(string(out))
}

func indexBlobOID(t *testing.T, repo string, indexContent []byte, relPath string) string {
	t.Helper()
	indexPath := filepath.Join(t.TempDir(), "index")
	if err := os.WriteFile(indexPath, indexContent, 0o600); err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(gitWithIndex(t, repo, indexPath, "ls-files", "-s", "--", relPath))
	if len(fields) < 3 {
		t.Fatalf("git ls-files output for %s is missing an object id", relPath)
	}
	return fields[1]
}

func hookScanPostBody(t *testing.T, fake *proxyFake) map[string]any {
	t.Helper()
	if fake.scanPostCount() != 1 {
		t.Fatalf("scan posts = %d, want 1", fake.scanPostCount())
	}
	fake.mu.Lock()
	raw := fake.scanPosts[0]
	fake.mu.Unlock()
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("scan post is not JSON: %v\n%s", err, raw)
	}
	return body
}

func TestHookPreCommitHandoffUsesCommittingIndexContent(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
	}{
		{name: "commit -a", args: []string{"commit", "-am", "test"}},
		{name: "commit path", args: []string{"commit", "-m", "test", "--", "a.txt"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := hookTestRepoFile(t, "clean\n", "a.txt")
			installHookHelper(t, repo)
			fake := &proxyFake{kind: "diff", profile: "standard", state: "completed", diffVerdict: "pass"}
			holdHookHandoffInstance(t, fake)
			cleanOID := cliDiffGit(t, repo, "rev-parse", "HEAD:a.txt")
			if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("clean\nBC_HIGH lockfile secret\n"), 0o600); err != nil {
				t.Fatal(err)
			}

			cliDiffGit(t, repo, tt.args...)

			body := hookScanPostBody(t, fake)
			encoded, ok := body["index_content"].(string)
			if !ok || encoded == "" {
				t.Fatalf("scan post missing index_content: %#v", body)
			}
			indexContent, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				t.Fatalf("index_content is not valid base64: %v", err)
			}
			oid := indexBlobOID(t, repo, indexContent, "a.txt")
			if oid == cleanOID {
				t.Fatalf("handed-off index still references the clean HEAD blob %s", oid)
			}
			blob := cliDiffGit(t, repo, "cat-file", "blob", oid)
			if !strings.Contains(blob, "BC_HIGH lockfile secret") {
				t.Fatalf("handed-off index blob does not contain the secret line:\n%s", blob)
			}
		})
	}
}

func TestHookPreCommitPlainCommitOmitsIndexOverride(t *testing.T) {
	repo := hookTestRepoFile(t, "clean\n", "a.txt")
	installHookHelper(t, repo)
	fake := &proxyFake{kind: "diff", profile: "standard", state: "completed", diffVerdict: "pass"}
	holdHookHandoffInstance(t, fake)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("clean\nBC_HIGH default index secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cliDiffGit(t, repo, "add", "a.txt")

	cliDiffGit(t, repo, "commit", "-m", "test")

	body := hookScanPostBody(t, fake)
	if _, exists := body["index_content"]; exists {
		t.Fatalf("plain commit carried an unnecessary index_content override: %#v", body)
	}
}

func TestHookRemoteIndexHandoffFailsClosed(t *testing.T) {
	for _, tt := range []struct {
		name    string
		prepare func(repo string) string
	}{
		{name: "missing", prepare: func(repo string) string { return filepath.Join(repo, ".git", "missing-index") }},
		{name: "oversize", prepare: func(repo string) string {
			path := filepath.Join(repo, ".git", "oversize-index")
			file, err := os.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := file.Truncate(scans.MaxDiffIndexContentBytes + 1); err != nil {
				_ = file.Close()
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			return path
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo := hookTestRepoFile(t, "clean\n", "a.txt")
			fake := &proxyFake{kind: "diff", profile: "standard", state: "completed", diffVerdict: "pass"}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			useAlreadyRunningScanCore(t)
			t.Setenv("GIT_INDEX_FILE", tt.prepare(repo))

			code, stdout, stderr := runHookInRepo(t, repo)
			if code == 0 {
				t.Fatalf("hook exit = 0, want fail-closed non-zero\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
			}
			if !strings.Contains(stderr, "cannot hand off the committing index") {
				t.Fatalf("failure did not name the index handoff:\n%s", stderr)
			}
			if fake.scanPostCount() != 0 {
				t.Fatalf("failure still started %d remote scans", fake.scanPostCount())
			}
		})
	}
}

func TestHookRemoteScanUsesHookConfigAndIndexMergeBaseFalse(t *testing.T) {
	root := t.TempDir()
	writeScanRepoConfig(t, root, `version: 1
profile: quick
gate:
  fail_on: low
hooks:
  pre_commit:
    profile: deep
    fail_on: critical
    timeout: 5s
    on_timeout: allow
`)
	fake := &proxyFake{kind: "diff", profile: "deep", state: "completed", diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: root, profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: "HEAD", head: "index", diffNoMergeBase: true, hookPreCommit: true}
	var stdout, stderr bytes.Buffer
	result, handled, effective := runRemoteScanDetailedWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || result.code != 0 {
		t.Fatalf("remote hook scan handled=%v code=%d\nstdout:\n%s\nstderr:\n%s", handled, result.code, stdout.String(), stderr.String())
	}
	if len(fake.scanPosts) != 1 {
		t.Fatalf("scan posts = %d, want 1", len(fake.scanPosts))
	}
	body := fake.scanPosts[0]
	for _, fragment := range []string{`"base":"HEAD"`, `"head":"index"`, `"merge_base":false`, `"profile":"deep"`, `"fail_on":"critical+"`} {
		if !strings.Contains(body, fragment) {
			t.Fatalf("remote scan body missing %s: %s", fragment, body)
		}
	}
	if effective.timeout != 5*time.Second || effective.hookOnTimeout != repoconfig.OnTimeoutAllow {
		t.Fatalf("effective hook timeout settings = %s/%s", effective.timeout, effective.hookOnTimeout)
	}
}

func TestHookScanExitTimeoutPolicy(t *testing.T) {
	var stderr bytes.Buffer
	if code := hookScanExit(scanRunResult{code: 3, timedOut: true}, repoconfig.OnTimeoutAllow, &stderr); code != 0 {
		t.Fatalf("allow timeout exit = %d, want 0", code)
	}
	stderr.Reset()
	if code := hookScanExit(scanRunResult{code: 3, timedOut: true}, repoconfig.OnTimeoutFail, &stderr); code != 3 {
		t.Fatalf("fail timeout exit = %d, want 3", code)
	}
	if code := hookScanExit(scanRunResult{code: 1}, repoconfig.OnTimeoutAllow, &stderr); code != 1 {
		t.Fatalf("non-timeout gate exit = %d, want 1", code)
	}
}
