package repoconfig

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bluntcode/internal/gitx"
)

func requireRepoGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func runRepoGit(t *testing.T, repo, input string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GCM_INTERACTIVE=never")
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func initBaseRepo(t *testing.T) string {
	t.Helper()
	requireRepoGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	runRepoGit(t, repo, "", "init", "-q")
	runRepoGit(t, repo, "", "config", "user.email", "repoconfig@example.test")
	runRepoGit(t, repo, "", "config", "user.name", "repoconfig test")
	return repo
}

func writeRepoFile(t *testing.T, repo, relPath, content string) {
	t.Helper()
	path := filepath.Join(repo, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func commitAll(t *testing.T, repo, message string) string {
	t.Helper()
	runRepoGit(t, repo, "", "add", "--", ".")
	runRepoGit(t, repo, "", "commit", "-qm", message)
	return runRepoGit(t, repo, "", "rev-parse", "HEAD")
}

func TestReadBaseUsesPinnedBaseOnly(t *testing.T) {
	repo := initBaseRepo(t)
	writeRepoFile(t, repo, FileName, "version: 1\nprofile: deep\nunknown_base: true\n")
	writeRepoFile(t, repo, ".bluntcodeignore", "generated/**\n")
	writeRepoFile(t, repo, ".gitignore", "dist/\n")
	base := commitAll(t, repo, "base inputs")

	// The head side is deliberately hostile: its config is invalid and its
	// ignore files name different paths. Reading the pinned base must never
	// even parse these bytes.
	writeRepoFile(t, repo, FileName, "version: nope\nprofile: pentest\n")
	writeRepoFile(t, repo, ".bluntcodeignore", "head-only/**\n")
	writeRepoFile(t, repo, ".gitignore", "head-dist/\n")
	head := commitAll(t, repo, "head controls")
	if head == base {
		t.Fatal("fixture did not create a distinct head commit")
	}
	for _, relPath := range []string{FileName, ".bluntcodeignore", ".gitignore"} {
		if err := os.Remove(filepath.Join(repo, relPath)); err != nil {
			t.Fatal(err)
		}
	}

	input, err := ReadBase(context.Background(), repo, base)
	if err != nil {
		t.Fatalf("ReadBase: %v", err)
	}
	if input.Config == nil || input.Config.Profile != "deep" {
		t.Fatalf("config = %+v, want base profile deep", input.Config)
	}
	if !reflect.DeepEqual(input.Warnings, []string{"unknown_base"}) {
		t.Fatalf("warnings = %#v", input.Warnings)
	}
	wantRules := []string{"generated/**", "dist"}
	if !reflect.DeepEqual(input.IgnoreRules, wantRules) {
		t.Fatalf("ignore rules = %#v, want base-only %#v", input.IgnoreRules, wantRules)
	}
	if input.IgnoreRules == nil {
		t.Fatal("IgnoreRules must stay non-nil so head files cannot replace them")
	}
}

func TestReadBaseMissingFiles(t *testing.T) {
	repo := initBaseRepo(t)
	writeRepoFile(t, repo, "src.py", "x=1\n")
	base := commitAll(t, repo, "base")
	input, err := ReadBase(context.Background(), repo, base)
	if err != nil {
		t.Fatalf("ReadBase: %v", err)
	}
	if input.Config != nil || len(input.Warnings) != 0 || input.IgnoreRules == nil || len(input.IgnoreRules) != 0 {
		t.Fatalf("input = %+v, want absent config plus empty non-nil rules", input)
	}
}

func commitOneSymlink(t *testing.T, repo, relPath string) string {
	t.Helper()
	runRepoGit(t, repo, "", "read-tree", "--empty")
	object := runRepoGit(t, repo, "target\n", "hash-object", "-w", "--stdin")
	runRepoGit(t, repo, "", "update-index", "--add", "--cacheinfo", "120000,"+object+","+relPath)
	tree := runRepoGit(t, repo, "", "write-tree")
	return runRepoGit(t, repo, "symlink", "commit-tree", tree)
}

func TestReadBaseRejectsSymlinkInputs(t *testing.T) {
	for _, relPath := range []string{FileName, ".bluntcodeignore", ".gitignore"} {
		t.Run(relPath, func(t *testing.T) {
			repo := initBaseRepo(t)
			commit := commitOneSymlink(t, repo, relPath)
			_, err := ReadBase(context.Background(), repo, commit)
			if !errors.Is(err, gitx.ErrCommittedSymlink) {
				t.Fatalf("err = %v, want ErrCommittedSymlink", err)
			}
		})
	}
}
