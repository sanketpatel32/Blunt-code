package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBareGitArgsAndEnvironmentAreIsolated(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "store.git")
	for _, dir := range []string{filepath.Join(bare, "objects"), filepath.Join(bare, "refs")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := gitArgs(bare, "cat-file", "-e", "abc")
	joined := strings.Join(args, "\x00")
	for _, want := range []string{"--git-dir=", "http.sslVerify=true", "http.followRedirects=false", "protocol.allow=never", "protocol.https.allow=always", "credential.helper=", "core.hooksPath="} {
		if !strings.Contains(joined, want) {
			t.Fatalf("bare git args lack %s: %#v", want, args)
		}
	}
	t.Setenv("GIT_DIR", "evil")
	t.Setenv("GIT_SSL_NO_VERIFY", "true")
	t.Setenv("GIT_TRACE", "1")
	env := strings.Join(isolatedGitEnv(nil), "\n")
	for _, hostile := range []string{"GIT_DIR=", "GIT_SSL_NO_VERIFY=", "GIT_TRACE="} {
		if strings.Contains(env, hostile) {
			t.Fatalf("hostile parent git environment survived: %s", env)
		}
	}
	for _, want := range []string{"GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=", "GCM_INTERACTIVE=never"} {
		if !strings.Contains(env, want) {
			t.Fatalf("isolated environment lacks %s", want)
		}
	}
}

func TestRunBareDoesNotReadParentGlobalConfigOrHooks(t *testing.T) {
	root := t.TempDir()
	bare := filepath.Join(root, "store.git")
	for _, dir := range []string{filepath.Join(bare, "objects"), filepath.Join(bare, "refs")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bare, "HEAD"), []byte("ref: refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	hostile := "[url \"file:///evil/\"]\n\tinsteadOf = https://github.com/\n[core]\n\thooksPath = evil-hooks\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(hostile), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	urls, err := RunBare(context.Background(), bare, 1<<20, nil, "config", "--get-regexp", `^url\.`)
	if err != nil {
		t.Fatal(err)
	}
	if urls.ExitCode == 0 || strings.Contains(string(urls.Stdout), "evil") {
		t.Fatalf("parent global url rewrite leaked into isolated git: exit=%d stdout=%q stderr=%q", urls.ExitCode, urls.Stdout, urls.Stderr)
	}

	_, hooksDir, supportErr := isolatedSupportPaths()
	if supportErr != nil {
		t.Fatal(supportErr)
	}
	hooks, err := RunBare(context.Background(), bare, 1<<20, nil, "config", "--get", "core.hooksPath")
	if err != nil {
		t.Fatal(err)
	}
	if hooks.ExitCode != 0 || strings.TrimSpace(string(hooks.Stdout)) != hooksDir {
		t.Fatalf("isolated hooks path exit=%d stdout=%q stderr=%q, want %q", hooks.ExitCode, hooks.Stdout, hooks.Stderr, hooksDir)
	}
	if strings.Contains(string(hooks.Stdout), "evil-hooks") {
		t.Fatalf("parent global hook path leaked into isolated git: %q", hooks.Stdout)
	}
}
