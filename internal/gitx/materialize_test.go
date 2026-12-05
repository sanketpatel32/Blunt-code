package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUntrustedMaterializeOmitsControlFilesAndKeepsPyproject(t *testing.T) {
	repo := initRepo(t)
	controlFiles := []string{
		".bluntcodeignore", ".gitignore", ".semgrepignore",
		".gitleaks.toml", ".gitleaksignore", "osv-scanner.toml",
		".trivyignore", ".trivyignore.yaml", "trivy.yaml", "trivy-secret.yaml",
		"ruff.toml", ".ruff.toml", "biome.json", "biome.jsonc",
		".checkov.yml", ".checkov.yaml",
	}
	entries := []testIndexEntry{
		{Path: "pyproject.toml", Content: "[project]\nname='x'\n[tool.ruff]\nline-length=88\n"},
		{Path: "src.py", Content: "print('ok')\n"},
	}
	for _, relPath := range controlFiles {
		entries = append(entries, testIndexEntry{Path: relPath, Content: "repo controlled\n"})
	}
	head := commitIndexEntries(t, repo, entries, "head")
	result, dest := materialize(t, repo, head, append(append([]string{}, controlFiles...), "pyproject.toml", "src.py"), MaterializeOptions{Untrusted: true})
	omitted := make(map[string]bool, len(result.Omitted))
	for _, relPath := range result.Omitted {
		omitted[relPath] = true
	}
	for _, relPath := range controlFiles {
		if !omitted[relPath] {
			t.Errorf("control file %s missing from omissions %+v", relPath, result.Omitted)
		}
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(relPath))); !os.IsNotExist(err) {
			t.Errorf("control file %s was materialized", relPath)
		}
	}
	if omitted["pyproject.toml"] {
		t.Fatal("pyproject.toml must stay as a dependency manifest")
	}
	if got := readDestFile(t, dest, "pyproject.toml"); !strings.Contains(got, "[tool.ruff]") {
		t.Fatalf("pyproject.toml content = %q", got)
	}
	if got := readDestFile(t, dest, "src.py"); got != "print('ok')\n" {
		t.Fatalf("src.py content = %q", got)
	}
	if len(result.Uncovered) != 0 {
		t.Fatalf("intentional omissions must not be uncovered: %+v", result.Uncovered)
	}

	normal, normalDest := materialize(t, repo, head, []string{".gitignore"}, MaterializeOptions{})
	if len(normal.Omitted) != 0 || readDestFile(t, normalDest, ".gitignore") != "repo controlled\n" {
		t.Fatalf("normal materialization must preserve repo files: %+v", normal)
	}
}

func TestMaterializeRejectsWindowsAliasesAndUnsafePaths(t *testing.T) {
	repo := initRepo(t)
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "ok.txt", Content: "ok\n"}}, "head")
	invalid := []string{
		"../outside.txt", "dir/../file.txt", "/absolute.txt", "C:/absolute.txt", `C:\absolute.txt`,
		`dir\file.txt`, "NUL", "dir/nul.txt", "COM1.log", "trailing.", "trailing ",
		".git/config", ".GIT/config", "git~1/config", ".git./config", "control\nnewline.txt",
	}
	paths := append(append([]string{}, invalid...), "ok.txt")
	result, dest := materialize(t, repo, head, paths, MaterializeOptions{})
	reasons := uncoveredReasons(result)
	for _, relPath := range invalid {
		if reasons[relPath] != UncoveredRejected {
			t.Errorf("path %q reason = %q, want rejected (all uncovered %+v)", relPath, reasons[relPath], result.Uncovered)
		}
	}
	if got := readDestFile(t, dest, "ok.txt"); got != "ok\n" {
		t.Fatalf("valid path content = %q", got)
	}
}

func makeDirectoryLink(t *testing.T, link, target string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err == nil {
			return
		} else {
			t.Logf("mklink /J failed, trying os.Symlink: %v: %s", err, out)
		}
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create directory link: %v", err)
	}
}

func TestWorktreeDirectoryLinkEscapeIsRejected(t *testing.T) {
	repo := initRepo(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "escape.txt"), []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	makeDirectoryLink(t, filepath.Join(repo, "link"), outside)
	result, dest := materialize(t, repo, SourceWorktree, []string{"link/escape.txt"}, MaterializeOptions{})
	if got := uncoveredReasons(result)["link/escape.txt"]; got != UncoveredOutsideRoot {
		t.Fatalf("uncovered = %+v, want outside_root", result.Uncovered)
	}
	if _, err := os.Lstat(filepath.Join(dest, "link", "escape.txt")); !os.IsNotExist(err) {
		t.Fatalf("outside file was materialized: %v", err)
	}
}

func TestMaterializeSizeCaps(t *testing.T) {
	repo := initRepo(t)
	big := strings.Repeat("x", int(MaxFileBytes)+1)
	head := commitIndexEntries(t, repo, []testIndexEntry{
		{Path: "big.txt", Content: big},
		{Path: "package-lock.json", Content: big},
	}, "head")
	result, dest := materialize(t, repo, head, []string{"big.txt", "package-lock.json"}, MaterializeOptions{})
	if got := uncoveredReasons(result)["big.txt"]; got != UncoveredOversized {
		t.Fatalf("uncovered = %+v, want big.txt oversized", result.Uncovered)
	}
	info, err := os.Stat(filepath.Join(dest, "package-lock.json"))
	if err != nil {
		t.Fatalf("dependency input with larger cap was not written: %v", err)
	}
	if info.Size() != int64(len(big)) {
		t.Fatalf("dependency input size = %d, want %d", info.Size(), len(big))
	}
}

func TestValidateInputPathsRejectsFileDirectoryCaseCollision(t *testing.T) {
	_, rejected := validateInputPaths([]string{"FOO", "foo/bar.txt"})
	if len(rejected) != 2 {
		t.Fatalf("rejected = %+v, want FOO and foo/bar.txt", rejected)
	}
}
