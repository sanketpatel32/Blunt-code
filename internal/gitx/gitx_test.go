package gitx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

type testIndexEntry struct {
	Path    string
	Mode    string
	Content string
	Object  string
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
}

func runTestGit(t *testing.T, repo, input string, args ...string) string {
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

func initRepo(t *testing.T) string {
	t.Helper()
	requireGit(t)
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, repo, "", "init", "-q")
	runTestGit(t, repo, "", "config", "user.email", "gitx@example.test")
	runTestGit(t, repo, "", "config", "user.name", "gitx test")
	return repo
}

func writeWorktreeFile(t *testing.T, repo, relPath, content string) {
	t.Helper()
	full := filepath.Join(repo, filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commitWorktree(t *testing.T, repo, message string) string {
	t.Helper()
	runTestGit(t, repo, "", "-c", "core.autocrlf=false", "add", "--", ".")
	runTestGit(t, repo, "", "commit", "-qm", message)
	return runTestGit(t, repo, "", "rev-parse", "HEAD")
}

func commitIndexEntries(t *testing.T, repo string, entries []testIndexEntry, message string, parents ...string) string {
	t.Helper()
	runTestGit(t, repo, "", "read-tree", "--empty")
	sorted := append([]testIndexEntry(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	for _, entry := range sorted {
		object := entry.Object
		if object == "" {
			object = runTestGit(t, repo, entry.Content, "hash-object", "-w", "--stdin")
		}
		mode := entry.Mode
		if mode == "" {
			mode = "100644"
		}
		runTestGit(t, repo, "", "update-index", "--add", "--cacheinfo", mode+","+object+","+entry.Path)
	}
	tree := runTestGit(t, repo, "", "write-tree")
	args := []string{"commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	return runTestGit(t, repo, message, args...)
}

func newDest(t *testing.T) string {
	t.Helper()
	dest, err := os.MkdirTemp(t.TempDir(), "materialized-")
	if err != nil {
		t.Fatal(err)
	}
	return dest
}

func materialize(t *testing.T, repo, source string, paths []string, opts MaterializeOptions) (MaterializeResult, string) {
	t.Helper()
	dest := newDest(t)
	result, err := Materialize(context.Background(), repo, source, paths, dest, opts)
	if err != nil {
		t.Fatalf("Materialize(%s): %v", source, err)
	}
	return result, dest
}

func readDestFile(t *testing.T, dest, relPath string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dest, filepath.FromSlash(relPath)))
	if err != nil {
		t.Fatalf("read materialized %s: %v", relPath, err)
	}
	return string(data)
}

func oneChange(t *testing.T, changes []FileChange) FileChange {
	t.Helper()
	if len(changes) != 1 {
		t.Fatalf("changes = %+v, want exactly one", changes)
	}
	return changes[0]
}

func uncoveredReasons(result MaterializeResult) map[string]UncoveredReason {
	out := make(map[string]UncoveredReason, len(result.Uncovered))
	for _, uncovered := range result.Uncovered {
		out[uncovered.Path] = uncovered.Reason
	}
	return out
}

func TestMergeBaseNoCommonAncestorReturnsTypedError(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "file.txt", "one\n")
	one := commitWorktree(t, repo, "one")
	runTestGit(t, repo, "", "checkout", "-q", "--orphan", "unrelated")
	runTestGit(t, repo, "", "reset", "-q", "--hard")
	writeWorktreeFile(t, repo, "file.txt", "two\n")
	two := commitWorktree(t, repo, "two")

	_, err := MergeBase(context.Background(), repo, one, two)
	if !errors.Is(err, ErrNoMergeBase) {
		t.Fatalf("MergeBase error = %v, want ErrNoMergeBase", err)
	}
}

func TestRevParseMergeBaseAndDeleteRefs(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "file.txt", "base\n")
	base := commitWorktree(t, repo, "base")
	writeWorktreeFile(t, repo, "file.txt", "main\n")
	mainTip := commitWorktree(t, repo, "main")
	runTestGit(t, repo, "", "checkout", "-q", "-b", "feature", base)
	writeWorktreeFile(t, repo, "file.txt", "feature\n")
	featureTip := commitWorktree(t, repo, "feature")

	if got := RevParseMust(t, repo, "HEAD"); got != featureTip {
		t.Fatalf("RevParse(HEAD) = %s, want %s", got, featureTip)
	}
	mergeBase, err := MergeBase(context.Background(), repo, mainTip, featureTip)
	if err != nil {
		t.Fatal(err)
	}
	if mergeBase != base {
		t.Fatalf("MergeBase = %s, want %s", mergeBase, base)
	}

	ref := "refs/bluntcode/scans/test/head"
	runTestGit(t, repo, "", "update-ref", ref, base)
	if err := DeleteRefs(context.Background(), repo, ref); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "show-ref", "--verify", "--quiet", ref)
	cmd.Dir = repo
	if err := cmd.Run(); err == nil {
		t.Fatalf("%s still exists after DeleteRefs", ref)
	}
}

func RevParseMust(t *testing.T, repo, rev string) string {
	t.Helper()
	oid, err := RevParse(context.Background(), repo, rev)
	if err != nil {
		t.Fatal(err)
	}
	return oid
}

func TestChangedFilesAdd(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, nil, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "added.txt", Content: "new\n"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.BasePath != "" || change.HeadPath != "added.txt" {
		t.Fatalf("change = %+v, want added added.txt", change)
	}
	result, dest := materialize(t, repo, head, []string{"added.txt"}, MaterializeOptions{})
	if len(result.Written) != 1 || readDestFile(t, dest, "added.txt") != "new\n" {
		t.Fatalf("materialized = %+v", result)
	}
}

func TestChangedFilesModify(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "file.txt", Content: "old\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "file.txt", Content: "new\n"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusModified || change.BasePath != "file.txt" || change.HeadPath != "file.txt" {
		t.Fatalf("change = %+v, want modified file.txt", change)
	}
}

func TestChangedFilesRenameAndModify(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "old-name.txt", Content: "one\ntwo\nthree\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "new name.txt", Content: "one\nTWO\nthree\nfour\n"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusRenamed || change.BasePath != "old-name.txt" || change.HeadPath != "new name.txt" {
		t.Fatalf("change = %+v, want rename old-name.txt -> new name.txt", change)
	}
	pair := FilePair{BasePath: change.BasePath, HeadPath: change.HeadPath}
	baseDest, headDest := materializePair(t, repo, base, head, pair)
	hunks := oneFileHunks(t, baseDest, headDest, pair)
	if len(hunks.Hunks) == 0 || !hunks.Intersects(2, 4) {
		t.Fatalf("rename+modify hunks = %+v, want modified lines touched", hunks)
	}
}

func TestChangedFilesDelete(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "deleted.txt", Content: "gone\n"}}, "base")
	head := commitIndexEntries(t, repo, nil, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusDeleted || change.BasePath != "deleted.txt" || change.HeadPath != "" {
		t.Fatalf("change = %+v, want deleted deleted.txt", change)
	}
}

func TestChangedFilesSpacesAndUnicodePath(t *testing.T) {
	repo := initRepo(t)
	relPath := "dir with space/ümlaut ☃.txt"
	base := commitIndexEntries(t, repo, nil, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: relPath, Content: "unicode\n"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.HeadPath != relPath {
		t.Fatalf("change path = %q, want %q", change.HeadPath, relPath)
	}
	_, dest := materialize(t, repo, head, []string{relPath}, MaterializeOptions{})
	if got := readDestFile(t, dest, relPath); got != "unicode\n" {
		t.Fatalf("materialized content = %q", got)
	}
}

func TestSymlinkIsSkipped(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, nil, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "link.txt", Mode: "120000", Content: "target.txt"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.HeadPath != "link.txt" {
		t.Fatalf("change = %+v, want symlink addition", change)
	}
	result, dest := materialize(t, repo, head, []string{"link.txt"}, MaterializeOptions{})
	if got := uncoveredReasons(result)["link.txt"]; got != UncoveredSymlink {
		t.Fatalf("uncovered = %+v, want symlink", result.Uncovered)
	}
	if _, err := os.Lstat(filepath.Join(dest, "link.txt")); !os.IsNotExist(err) {
		t.Fatalf("symlink was materialized: %v", err)
	}
}

func TestSymlinkToFileTypeChangeCountsAsAdd(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "path.txt", Mode: "120000", Content: "target.txt"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "path.txt", Content: "regular\n"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.BasePath != "" || change.HeadPath != "path.txt" {
		t.Fatalf("change = %+v, want symlink-to-file type change normalized to add", change)
	}
	_, dest := materialize(t, repo, head, []string{"path.txt"}, MaterializeOptions{})
	if got := readDestFile(t, dest, "path.txt"); got != "regular\n" {
		t.Fatalf("materialized content = %q", got)
	}
}

func TestFileToSymlinkTypeChangeCountsAsDelete(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "path.txt", Content: "regular\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "path.txt", Mode: "120000", Content: "target.txt"}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusDeleted || change.BasePath != "path.txt" || change.HeadPath != "" {
		t.Fatalf("change = %+v, want file-to-symlink type change normalized to delete", change)
	}
}

func TestSubmoduleIsSkipped(t *testing.T) {
	repo := initRepo(t)
	seed := commitIndexEntries(t, repo, []testIndexEntry{{Path: "seed.txt", Content: "seed\n"}}, "seed")
	base := commitIndexEntries(t, repo, nil, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "vendor/sub", Mode: "160000", Object: seed}}, "head", base)
	changes, err := ChangedFiles(context.Background(), repo, base, head)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.HeadPath != "vendor/sub" {
		t.Fatalf("change = %+v, want submodule addition", change)
	}
	result, _ := materialize(t, repo, head, []string{"vendor/sub"}, MaterializeOptions{})
	if got := uncoveredReasons(result)["vendor/sub"]; got != UncoveredSubmodule {
		t.Fatalf("uncovered = %+v, want submodule", result.Uncovered)
	}
}

func TestCaseCollisionPathsAreRejected(t *testing.T) {
	repo := initRepo(t)
	head := commitIndexEntries(t, repo, []testIndexEntry{
		{Path: "Case.txt", Content: "upper\n"},
		{Path: "case.txt", Content: "lower\n"},
	}, "head")
	result, _ := materialize(t, repo, head, []string{"Case.txt", "case.txt"}, MaterializeOptions{})
	reasons := uncoveredReasons(result)
	if reasons["Case.txt"] != UncoveredRejected || reasons["case.txt"] != UncoveredRejected {
		t.Fatalf("uncovered = %+v, want both colliding paths rejected", result.Uncovered)
	}
	if len(result.Written) != 0 {
		t.Fatalf("colliding paths were written: %+v", result.Written)
	}
}

func TestFilterDoesNotRunDuringMaterialize(t *testing.T) {
	repo := initRepo(t)
	runTestGit(t, repo, "", "config", "filter.mustnotrun.clean", "definitely-not-a-gitx-filter-command")
	runTestGit(t, repo, "", "config", "filter.mustnotrun.smudge", "definitely-not-a-gitx-filter-command")
	head := commitIndexEntries(t, repo, []testIndexEntry{
		{Path: ".gitattributes", Content: "secret.txt filter=mustnotrun\n"},
		{Path: "secret.txt", Content: "raw secret bytes\n"},
	}, "head")
	_, dest := materialize(t, repo, head, []string{"secret.txt"}, MaterializeOptions{})
	if got := readDestFile(t, dest, "secret.txt"); got != "raw secret bytes\n" {
		t.Fatalf("materialized content = %q, want unfiltered blob", got)
	}
}

func TestUnbornHEADAndInitialIndex(t *testing.T) {
	repo := initRepo(t)
	got, err := RevParse(context.Background(), repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got != EmptyTree {
		t.Fatalf("RevParse(unborn HEAD) = %s, want empty tree", got)
	}
	if got, err := RevParse(context.Background(), repo, EmptyTree); err != nil || got != EmptyTree {
		t.Fatalf("RevParse(EmptyTree) = %s, %v; want empty tree", got, err)
	}
	writeWorktreeFile(t, repo, "initial.txt", "initial\n")
	runTestGit(t, repo, "", "-c", "core.autocrlf=false", "add", "--", "initial.txt")
	changes, err := ChangedFiles(context.Background(), repo, EmptyTree, SourceIndex)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.HeadPath != "initial.txt" {
		t.Fatalf("change = %+v, want staged initial addition", change)
	}
	_, dest := materialize(t, repo, SourceIndex, []string{"initial.txt"}, MaterializeOptions{})
	if got := readDestFile(t, dest, "initial.txt"); got != "initial\n" {
		t.Fatalf("index content = %q", got)
	}
}

func TestWorktreeIncludesUntrackedButNotIgnored(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, ".gitignore", "ignored.txt\n")
	writeWorktreeFile(t, repo, "tracked.txt", "tracked\n")
	base := commitWorktree(t, repo, "base")
	writeWorktreeFile(t, repo, "visible untracked.txt", "visible\n")
	writeWorktreeFile(t, repo, "ignored.txt", "ignored\n")
	changes, err := ChangedFiles(context.Background(), repo, base, SourceWorktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Status != StatusAdded || changes[0].HeadPath != "visible untracked.txt" {
		t.Fatalf("changes = %+v, want only visible untracked addition", changes)
	}
	_, dest := materialize(t, repo, SourceWorktree, []string{"visible untracked.txt"}, MaterializeOptions{})
	if got := readDestFile(t, dest, "visible untracked.txt"); got != "visible\n" {
		t.Fatalf("worktree content = %q", got)
	}
}

func TestIndexMaterializesPartiallyStagedContent(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "file.txt", "base\n")
	base := commitWorktree(t, repo, "base")
	writeWorktreeFile(t, repo, "file.txt", "staged\n")
	runTestGit(t, repo, "", "-c", "core.autocrlf=false", "add", "--", "file.txt")
	writeWorktreeFile(t, repo, "file.txt", "worktree\n")

	changes, err := ChangedFiles(context.Background(), repo, base, SourceIndex)
	if err != nil {
		t.Fatal(err)
	}
	if change := oneChange(t, changes); change.Status != StatusModified {
		t.Fatalf("index change = %+v, want modification", change)
	}
	_, indexDest := materialize(t, repo, SourceIndex, []string{"file.txt"}, MaterializeOptions{})
	if got := readDestFile(t, indexDest, "file.txt"); got != "staged\n" {
		t.Fatalf("index content = %q, want staged content", got)
	}
	_, worktreeDest := materialize(t, repo, SourceWorktree, []string{"file.txt"}, MaterializeOptions{})
	if got := readDestFile(t, worktreeDest, "file.txt"); got != "worktree\n" {
		t.Fatalf("worktree content = %q, want live content", got)
	}
}

func TestIndexReportsStagedDeletion(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "deleted.txt", "gone\n")
	base := commitWorktree(t, repo, "base")
	runTestGit(t, repo, "", "rm", "-q", "--", "deleted.txt")
	changes, err := ChangedFiles(context.Background(), repo, base, SourceIndex)
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusDeleted || change.BasePath != "deleted.txt" {
		t.Fatalf("change = %+v, want staged deletion", change)
	}
}

func TestParseNameStatusCopyIsTreatedAsAdd(t *testing.T) {
	changes, err := parseNameStatus([]byte("C100\x00old.txt\x00copy.txt\x00"))
	if err != nil {
		t.Fatal(err)
	}
	change := oneChange(t, changes)
	if change.Status != StatusAdded || change.BasePath != "" || change.HeadPath != "copy.txt" {
		t.Fatalf("copy change = %+v, want addition at copy.txt", change)
	}
}

func TestExplicitRepoIgnoresInheritedGitDir(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "file.txt", "base\n")
	want := commitWorktree(t, repo, "base")
	bad := t.TempDir()
	t.Setenv("GIT_DIR", bad)
	t.Setenv("GIT_WORK_TREE", bad)
	got, err := RevParse(context.Background(), repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("RevParse with inherited GIT_DIR = %s, want %s", got, want)
	}
}
