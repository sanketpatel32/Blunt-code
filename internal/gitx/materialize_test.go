package gitx

import (
	"bytes"
	"errors"
	"io"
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

func TestUntrustedMaterializeOmitsControlFileCaseVariants(t *testing.T) {
	repo := initRepo(t)
	controlFiles := []string{
		".bluntcodeignore", ".gitignore", ".semgrepignore",
		".gitleaks.toml", ".gitleaksignore", "osv-scanner.toml",
		".trivyignore", ".trivyignore.yaml", "trivy.yaml", "trivy-secret.yaml",
		"ruff.toml", ".ruff.toml", "biome.json", "biome.jsonc",
		".checkov.yml", ".checkov.yaml",
	}
	entries := []testIndexEntry{
		{Path: "PYPROJECT.TOML", Content: "[project]\nname='x'\n[tool.ruff]\nline-length=88\n"},
		{Path: "src.py", Content: "print('ok')\n"},
	}
	paths := []string{"PYPROJECT.TOML", "src.py"}
	for _, relPath := range controlFiles {
		variant := strings.ToUpper(relPath)
		entries = append(entries, testIndexEntry{Path: variant, Content: "repo controlled\n"})
		paths = append(paths, variant)
	}
	head := commitIndexEntries(t, repo, entries, "head")
	result, dest := materialize(t, repo, head, paths, MaterializeOptions{Untrusted: true})
	omitted := make(map[string]bool, len(result.Omitted))
	for _, relPath := range result.Omitted {
		omitted[relPath] = true
	}
	for _, relPath := range controlFiles {
		variant := strings.ToUpper(relPath)
		if !omitted[variant] {
			t.Errorf("control file case variant %s missing from omissions %+v", variant, result.Omitted)
		}
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(variant))); !os.IsNotExist(err) {
			t.Errorf("control file case variant %s was materialized", variant)
		}
	}
	if omitted["PYPROJECT.TOML"] {
		t.Fatal("pyproject.toml must stay as a dependency manifest regardless of case")
	}
	if got := readDestFile(t, dest, "PYPROJECT.TOML"); !strings.Contains(got, "[tool.ruff]") {
		t.Fatalf("PYPROJECT.TOML content = %q", got)
	}
	if got := readDestFile(t, dest, "src.py"); got != "print('ok')\n" {
		t.Fatalf("src.py content = %q", got)
	}
	if len(result.Uncovered) != 0 {
		t.Fatalf("intentional case-variant omissions must not be uncovered: %+v", result.Uncovered)
	}
}

func TestValidRepoPathRejectsDocumentedWindowsDeviceNames(t *testing.T) {
	names := []string{
		"CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"COM¹", "COM²", "COM³",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
		"LPT¹", "LPT²", "LPT³",
	}
	for _, name := range names {
		candidates := []string{
			name,
			strings.ToLower(name),
			name + ".txt",
			"dir/" + strings.ToLower(name) + ".tar.gz",
		}
		for _, candidate := range candidates {
			if validRepoPath(candidate) {
				t.Errorf("validRepoPath(%q) = true, want Windows device name rejected", candidate)
			}
		}
	}
}

func TestMaterializeCaseCollisionPreventsWrites(t *testing.T) {
	repo := initRepo(t)
	head := commitIndexEntries(t, repo, []testIndexEntry{
		{Path: "SRC/Report.TXT", Content: "upper\n"},
		{Path: "src/report.txt", Content: "lower\n"},
		{Path: "safe.txt", Content: "safe\n"},
	}, "head")
	result, dest := materialize(t, repo, head, []string{"SRC/Report.TXT", "src/report.txt", "safe.txt"}, MaterializeOptions{})
	reasons := uncoveredReasons(result)
	if reasons["SRC/Report.TXT"] != UncoveredRejected || reasons["src/report.txt"] != UncoveredRejected {
		t.Fatalf("uncovered = %+v, want both case-colliding paths rejected", result.Uncovered)
	}
	if len(result.Written) != 1 || result.Written[0] != "safe.txt" {
		t.Fatalf("written = %+v, want only safe.txt", result.Written)
	}
	for _, relPath := range []string{"SRC/Report.TXT", "src/report.txt"} {
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(relPath))); !os.IsNotExist(err) {
			t.Errorf("case-colliding path %s was materialized", relPath)
		}
	}
	if got := readDestFile(t, dest, "safe.txt"); got != "safe\n" {
		t.Fatalf("safe.txt content = %q", got)
	}
}

func TestWorktreeMaterializeInitialOversizedInputIsUncovered(t *testing.T) {
	repo := initRepo(t)
	full := filepath.Join(repo, "big.bin")
	file, err := os.Create(full)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(MaxFileBytes + 1); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	result, dest := materialize(t, repo, SourceWorktree, []string{"big.bin"}, MaterializeOptions{})
	if got := uncoveredReasons(result)["big.bin"]; got != UncoveredOversized {
		t.Fatalf("uncovered = %+v, want big.bin oversized", result.Uncovered)
	}
	if _, err := os.Lstat(filepath.Join(dest, "big.bin")); !os.IsNotExist(err) {
		t.Fatalf("oversized worktree file was materialized: %v", err)
	}
}

type deterministicReader struct {
	remaining int64
	consumed  int64
}

func (r *deterministicReader) Read(p []byte) (int, error) {
	if r.remaining == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > r.remaining {
		n = int(r.remaining)
	}
	for i := range p[:n] {
		p[i] = 'x'
	}
	r.remaining -= int64(n)
	r.consumed += int64(n)
	return n, nil
}

func TestCopyBoundedDetectsGrowthWithoutWritingPastLimit(t *testing.T) {
	var out bytes.Buffer
	src := &deterministicReader{remaining: 32}
	err := copyBounded(&out, src, 8)
	if !errors.Is(err, errCopyOversized) {
		t.Fatalf("copyBounded error = %v, want errCopyOversized", err)
	}
	if out.Len() != 8 {
		t.Fatalf("copied bytes = %d, want cap of 8", out.Len())
	}
	if src.consumed != 9 {
		t.Fatalf("consumed bytes = %d, want bounded cap+1 probe of 9", src.consumed)
	}
}

func TestCopyBoundedAcceptsExactlyLimit(t *testing.T) {
	var out bytes.Buffer
	src := &deterministicReader{remaining: 8}
	if err := copyBounded(&out, src, 8); err != nil {
		t.Fatalf("copyBounded exact limit: %v", err)
	}
	if out.Len() != 8 {
		t.Fatalf("copied bytes = %d, want 8", out.Len())
	}
}

func TestCopyWorktreeInputRecordsOversizedAndRemovesPartial(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.txt")
	if err := os.WriteFile(source, []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "materialized", "out.txt")
	var result MaterializeResult
	if err := copyWorktreeInput(source, dest, "big.txt", 4, &result); err != nil {
		t.Fatalf("copyWorktreeInput: %v", err)
	}
	if got := uncoveredReasons(result)["big.txt"]; got != UncoveredOversized {
		t.Fatalf("uncovered = %+v, want big.txt oversized", result.Uncovered)
	}
	if len(result.Written) != 0 {
		t.Fatalf("oversized input was written: %+v", result.Written)
	}
	if _, statErr := os.Lstat(dest); !os.IsNotExist(statErr) {
		t.Fatalf("partial oversized output remains: %v", statErr)
	}
}
