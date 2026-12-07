package gitx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/discovery"
	"bluntcode/internal/process"
	"bluntcode/internal/redact"
	"bluntcode/internal/workspace"
)

const (
	// MaxFileBytes caps one ordinary materialized file.
	MaxFileBytes = int64(16 << 20)
	// MaxDependencyInputBytes gives dependency manifests and lockfiles the larger cap.
	MaxDependencyInputBytes = int64(64 << 20)
)

var errCopyOversized = errors.New("worktree file exceeds materialize size limit")

type UncoveredReason string

const (
	UncoveredRejected    UncoveredReason = "rejected"
	UncoveredSymlink     UncoveredReason = "symlink"
	UncoveredSubmodule   UncoveredReason = "submodule"
	UncoveredOversized   UncoveredReason = "oversized"
	UncoveredMissing     UncoveredReason = "missing"
	UncoveredOutsideRoot UncoveredReason = "outside_root"
	UncoveredUnsupported UncoveredReason = "unsupported"
)

// UncoveredPath is an input the materializer could not safely provide.
type UncoveredPath struct {
	Path   string
	Reason UncoveredReason
}

// MaterializeResult separates intentional policy omissions from coverage
// gaps. Omitted paths are deliberate untrusted-control-file exclusions and
// must not make a diff scan incomplete; Uncovered paths must be represented
// in coverage.
type MaterializeResult struct {
	Written   []string
	Uncovered []UncoveredPath
	Omitted   []string
}

// MaterializeOptions controls source-independent policy behavior. Untrusted
// is set by the caller for the head side of an untrusted diff scan.
type MaterializeOptions struct {
	Untrusted bool
}

// Materialize writes paths from a pinned commit object ID, SourceIndex, or
// SourceWorktree into dest without a checkout. Commit and index contents are
// read as blobs, so clean/smudge, LFS, textconv and attribute filters never
// run. Dest must be an empty directory (or a path this call can create).
func Materialize(ctx context.Context, repo, source string, paths []string, dest string, opts MaterializeOptions) (MaterializeResult, error) {
	result, err := materializeImpl(ctx, repo, source, paths, dest, opts)
	return result, redactDiagnostic(err)
}

func materializeImpl(ctx context.Context, repo, source string, paths []string, dest string, opts MaterializeOptions) (MaterializeResult, error) {
	var result MaterializeResult
	if err := validateMaterializeSource(source); err != nil {
		return result, err
	}
	absDest, err := prepareDest(dest)
	if err != nil {
		return result, err
	}
	valid, rejected := validateInputPaths(paths)
	result.Uncovered = append(result.Uncovered, rejected...)
	if opts.Untrusted {
		var kept []string
		for _, relPath := range valid {
			if isUntrustedControlPath(relPath) {
				result.Omitted = append(result.Omitted, relPath)
				continue
			}
			kept = append(kept, relPath)
		}
		valid = kept
	}
	if len(valid) > 0 {
		if source == SourceWorktree {
			err = materializeWorktree(repo, absDest, valid, &result)
		} else {
			err = materializeObjects(ctx, repo, source, absDest, valid, &result)
		}
		if err != nil {
			sortMaterializeResult(&result)
			return result, err
		}
	}
	sortMaterializeResult(&result)
	return result, nil
}

func validateMaterializeSource(source string) error {
	switch source {
	case SourceIndex, SourceWorktree:
		return nil
	default:
		if !fullObjectID(source) {
			return fmt.Errorf("source must be %q, %q, or a full commit object ID", SourceIndex, SourceWorktree)
		}
		return nil
	}
}

func prepareDest(dest string) (string, error) {
	if strings.TrimSpace(dest) == "" {
		return "", fmt.Errorf("destination is required")
	}
	abs, err := filepath.Abs(dest)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		if !os.IsNotExist(err) {
			return "", err
		}
		if err := os.MkdirAll(abs, 0o700); err != nil {
			return "", err
		}
		return filepath.Clean(abs), nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("destination must not be a symlink")
	}
	if _, err := os.Readlink(abs); err == nil {
		return "", fmt.Errorf("destination must not be a junction or symlink")
	}
	if !info.IsDir() {
		return "", fmt.Errorf("destination must be a directory")
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return "", err
	}
	if len(entries) != 0 {
		return "", fmt.Errorf("destination must be empty")
	}
	return filepath.Clean(abs), nil
}

func validateInputPaths(paths []string) ([]string, []UncoveredPath) {
	candidates := make([]string, 0, len(paths))
	var rejected []UncoveredPath
	seen := make(map[string]bool, len(paths))
	for _, relPath := range paths {
		if seen[relPath] {
			continue
		}
		seen[relPath] = true
		if !validRepoPath(relPath) {
			rejected = append(rejected, UncoveredPath{Path: relPath, Reason: UncoveredRejected})
			continue
		}
		candidates = append(candidates, relPath)
	}
	if len(candidates) < 2 {
		return candidates, rejected
	}

	lowerGroups := make(map[string][]int, len(candidates))
	for i, relPath := range candidates {
		lower := foldRepoPathCase(relPath)
		lowerGroups[lower] = append(lowerGroups[lower], i)
	}
	colliding := make(map[int]bool)
	for _, group := range lowerGroups {
		if len(group) < 2 {
			continue
		}
		for _, index := range group {
			colliding[index] = true
		}
	}
	// A file such as FOO and a nested path such as foo/bar also collide on a
	// case-insensitive filesystem: FOO cannot be both the file and the directory.
	for i, relPath := range candidates {
		lower := foldRepoPathCase(relPath)
		parts := strings.Split(lower, "/")
		prefix := ""
		for j := 0; j < len(parts)-1; j++ {
			if j == 0 {
				prefix = parts[0]
			} else {
				prefix += "/" + parts[j]
			}
			for _, other := range lowerGroups[prefix] {
				if other != i {
					colliding[i] = true
					colliding[other] = true
				}
			}
		}
	}
	valid := make([]string, 0, len(candidates))
	for i, relPath := range candidates {
		if colliding[i] {
			rejected = append(rejected, UncoveredPath{Path: relPath, Reason: UncoveredRejected})
			continue
		}
		valid = append(valid, relPath)
	}
	return valid, rejected
}

func validRepoPath(relPath string) bool {
	if relPath == "" || strings.Contains(relPath, "..") || strings.ContainsAny(relPath, ":\\<>\"|?*") {
		return false
	}
	for _, r := range relPath {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	for _, component := range strings.Split(relPath, "/") {
		if component == "" || component == "." {
			return false
		}
		if strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
			return false
		}
		if windowsDeviceName(component) || gitAliasComponent(component) {
			return false
		}
	}
	return true
}

func foldRepoPathCase(value string) string {
	return strings.ToLower(value)
}

func windowsDeviceName(component string) bool {
	stem := component
	if index := strings.IndexByte(stem, '.'); index >= 0 {
		stem = stem[:index]
	}
	switch foldRepoPathCase(stem) {
	case "con", "prn", "aux", "nul",
		"com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"com¹", "com²", "com³",
		"lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9",
		"lpt¹", "lpt²", "lpt³":
		return true
	}
	return false
}

func gitAliasComponent(component string) bool {
	normalized := foldRepoPathCase(strings.TrimRight(component, ". "))
	return normalized == ".git" || normalized == "git~1" || normalized == ".git~1"
}

func isUntrustedControlPath(relPath string) bool {
	folded := foldRepoPathCase(relPath)
	switch path.Base(folded) {
	case ".bluntcodeignore", ".gitignore", ".semgrepignore":
		return true
	}
	// pyproject.toml deliberately does not match here: it is a dependency
	// manifest and Ruff's untrusted mode ignores its tool section instead.
	return analyzers.IsRepoAnalyzerConfig("", folded)
}

// ListFiles returns the repository-relative file list at source. Commit and
// index sources answer Git's tracked entries; the worktree source additionally
// filters index entries that no longer exist in the filesystem. It does not
// walk untracked files: diff orchestration already receives those through
// ChangedFiles.
func ListFiles(ctx context.Context, repo, source string) ([]string, error) {
	var out []byte
	var err error
	index := source == SourceIndex
	switch {
	case source == SourceWorktree || index:
		out, err = runGitChecked(ctx, repo, defaultGitOutputLimit, "ls-files", "-s", "-z")
	default:
		if validateErr := validateRev("revision", source); validateErr != nil {
			return nil, validateErr
		}
		out, err = runGitChecked(ctx, repo, defaultGitOutputLimit, "ls-tree", "-r", "-z", source)
	}
	if err != nil {
		return nil, err
	}
	entries, err := parseListedEntries(out, index || source == SourceWorktree)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if (index || source == SourceWorktree) && entry.Stage != "0" {
			continue
		}
		if source == SourceWorktree {
			if !validRepoPath(entry.Path) {
				continue
			}
			if _, statErr := os.Lstat(filepath.Join(repo, filepath.FromSlash(entry.Path))); statErr != nil {
				continue
			}
		}
		paths = append(paths, entry.Path)
	}
	return paths, nil
}

func materializeObjects(ctx context.Context, repo, source, dest string, paths []string, result *MaterializeResult) error {
	listed, err := listSourceEntries(ctx, repo, source, paths)
	if err != nil {
		return err
	}
	sortedPaths := append([]string(nil), paths...)
	sort.Strings(sortedPaths)
	regular := make([]listedEntry, 0, len(sortedPaths))
	for _, relPath := range sortedPaths {
		entry, ok := listed[relPath]
		if !ok {
			addUncovered(result, relPath, UncoveredMissing)
			continue
		}
		switch {
		case entry.Mode == "120000":
			addUncovered(result, relPath, UncoveredSymlink)
		case entry.Mode == "160000":
			addUncovered(result, relPath, UncoveredSubmodule)
		case strings.HasPrefix(entry.Mode, "100"):
			regular = append(regular, entry)
		default:
			addUncovered(result, relPath, UncoveredUnsupported)
		}
	}
	return writeCatFileBatch(ctx, repo, dest, regular, result)
}

func listSourceEntries(ctx context.Context, repo, source string, paths []string) (map[string]listedEntry, error) {
	const batchSize = 50
	wanted := make(map[string]bool, len(paths))
	for _, relPath := range paths {
		wanted[relPath] = true
	}
	listed := make(map[string]listedEntry, len(paths))
	for start := 0; start < len(paths); start += batchSize {
		end := start + batchSize
		if end > len(paths) {
			end = len(paths)
		}
		var args []string
		if source == SourceIndex {
			args = []string{"ls-files", "-s", "-z", "--"}
		} else {
			args = []string{"ls-tree", "-r", "-z", source, "--"}
		}
		for _, relPath := range paths[start:end] {
			args = append(args, literalPathspec(relPath))
		}
		out, err := runGitChecked(ctx, repo, defaultGitOutputLimit, args...)
		if err != nil {
			return nil, err
		}
		entries, err := parseListedEntries(out, source == SourceIndex)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !wanted[entry.Path] {
				continue
			}
			if source == SourceIndex && entry.Stage != "0" {
				continue
			}
			if _, exists := listed[entry.Path]; !exists {
				listed[entry.Path] = entry
			}
		}
	}
	return listed, nil
}

func writeCatFileBatch(ctx context.Context, repo, dest string, entries []listedEntry, result *MaterializeResult) error {
	if len(entries) == 0 {
		return nil
	}
	timeoutCtx, stopTimeout := context.WithTimeout(ctx, gitTimeout)
	defer stopTimeout()
	processCtx, stopProcess := context.WithCancel(timeoutCtx)
	defer stopProcess()
	var input bytes.Buffer
	for _, entry := range entries {
		input.WriteString(entry.OID)
		input.WriteByte('\n')
	}
	cmd := exec.CommandContext(processCtx, "git", gitArgs(repo, "cat-file", "--batch")...)
	cmd.Env = gitEnv(ctx)
	if bareGitDir(repo) {
		cmd.Env = isolatedGitEnv(nil)
	}
	cmd.Stdin = &input
	stderr := process.NewCappedBuffer(1 << 20)
	cmd.Stderr = stderr
	cmd.WaitDelay = 5 * time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	reader := bufio.NewReader(stdout)
	var consumeErr error
	for _, entry := range entries {
		if err := consumeCatFileEntry(reader, dest, entry, result); err != nil {
			consumeErr = err
			stopProcess()
			break
		}
	}
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	if err := timeoutCtx.Err(); err != nil {
		return fmt.Errorf("git cat-file: %w", err)
	}
	if waitErr != nil {
		processErr := catFileProcessError(waitErr, stderr)
		if consumeErr == nil || (catFileStreamEndedEarly(consumeErr) && catFileHasDiagnostic(stderr)) {
			return processErr
		}
	}
	if consumeErr != nil {
		return consumeErr
	}
	return nil
}

func catFileStreamEndedEarly(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

func catFileHasDiagnostic(stderr *process.CappedBuffer) bool {
	return stderr.Truncated() || strings.TrimSpace(string(stderr.Bytes())) != ""
}

func catFileProcessError(waitErr error, stderr *process.CappedBuffer) error {
	message := ""
	if stderr.Truncated() {
		message = waitErr.Error() + " (diagnostic output exceeded its capture limit; raw output omitted)"
	} else {
		message = strings.TrimSpace(string(stderr.Bytes()))
		if message == "" {
			message = waitErr.Error()
		}
	}
	return fmt.Errorf("git cat-file: %s", redact.Credentials(message))
}

func consumeCatFileEntry(reader *bufio.Reader, dest string, entry listedEntry, result *MaterializeResult) error {
	header, err := reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("read cat-file header for %s: %w", entry.Path, err)
	}
	fields := strings.Fields(strings.TrimSpace(header))
	if len(fields) == 2 && fields[1] == "missing" {
		addUncovered(result, entry.Path, UncoveredMissing)
		return nil
	}
	if len(fields) < 3 || fields[0] != entry.OID {
		return fmt.Errorf("unexpected cat-file header for %s", entry.Path)
	}
	if fields[1] != "blob" {
		return fmt.Errorf("cat-file object for %s is %s, not blob", entry.Path, fields[1])
	}
	size, err := strconv.ParseInt(fields[2], 10, 64)
	if err != nil {
		return fmt.Errorf("parse cat-file size for %s: %w", entry.Path, err)
	}
	limit := materializeSizeLimit(entry.Path)
	if size > limit {
		if err := consumeBlob(reader, size, nil); err != nil {
			return fmt.Errorf("discard oversized blob for %s: %w", entry.Path, err)
		}
		addUncovered(result, entry.Path, UncoveredOversized)
		return nil
	}
	dst, err := destinationPath(dest, entry.Path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return fmt.Errorf("create directory for %s: %w", entry.Path, err)
	}
	file, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create %s: %w", entry.Path, err)
	}
	consumeErr := consumeBlob(reader, size, file)
	closeErr := file.Close()
	if consumeErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		if consumeErr != nil {
			return fmt.Errorf("write %s: %w", entry.Path, consumeErr)
		}
		return fmt.Errorf("close %s: %w", entry.Path, closeErr)
	}
	result.Written = append(result.Written, entry.Path)
	return nil
}

func consumeBlob(reader *bufio.Reader, size int64, writer io.Writer) error {
	if writer == nil {
		writer = io.Discard
	}
	if _, err := io.CopyN(writer, reader, size); err != nil {
		return err
	}
	newline, err := reader.ReadByte()
	if err != nil {
		return err
	}
	if newline != '\n' {
		return fmt.Errorf("cat-file blob missing trailing newline")
	}
	return nil
}

func materializeWorktree(repo, dest string, paths []string, result *MaterializeResult) error {
	sortedPaths := append([]string(nil), paths...)
	sort.Strings(sortedPaths)
	for _, relPath := range sortedPaths {
		full := filepath.Join(repo, filepath.FromSlash(relPath))
		info, err := os.Lstat(full)
		if err != nil {
			if os.IsNotExist(err) {
				addUncovered(result, relPath, UncoveredMissing)
				continue
			}
			return fmt.Errorf("stat worktree path %s: %w", relPath, err)
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			addUncovered(result, relPath, UncoveredSymlink)
			continue
		case !info.Mode().IsRegular():
			addUncovered(result, relPath, UncoveredUnsupported)
			continue
		}
		if _, err := workspace.ValidateRelativePath(repo, filepath.FromSlash(relPath)); err != nil {
			reason := UncoveredRejected
			if strings.Contains(err.Error(), "outside") {
				reason = UncoveredOutsideRoot
			}
			addUncovered(result, relPath, reason)
			continue
		}
		limit := materializeSizeLimit(relPath)
		if info.Size() > limit {
			addUncovered(result, relPath, UncoveredOversized)
			continue
		}
		dst, err := destinationPath(dest, relPath)
		if err != nil {
			return err
		}
		if err := copyWorktreeInput(full, dst, relPath, limit, result); err != nil {
			return err
		}
	}
	return nil
}

func copyWorktreeInput(source, dest, relPath string, limit int64, result *MaterializeResult) error {
	if err := copyRegularFile(source, dest, limit); err != nil {
		if errors.Is(err, errCopyOversized) {
			addUncovered(result, relPath, UncoveredOversized)
			return nil
		}
		return fmt.Errorf("copy worktree path %s: %w", relPath, err)
	}
	result.Written = append(result.Written, relPath)
	return nil
}

func copyRegularFile(source, dest string, limit int64) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return err
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	copyErr := copyBounded(out, in, limit)
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		if removeErr := os.Remove(dest); removeErr != nil && !os.IsNotExist(removeErr) {
			return fmt.Errorf("remove partial output: %w", removeErr)
		}
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	return nil
}

func copyBounded(dst io.Writer, src io.Reader, limit int64) error {
	if _, err := io.CopyN(dst, src, limit); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	var extra [1]byte
	_, err := io.ReadFull(src, extra[:])
	if err == io.EOF {
		return nil
	}
	if err == nil {
		return errCopyOversized
	}
	return err
}

func destinationPath(dest, relPath string) (string, error) {
	if !validRepoPath(relPath) {
		return "", fmt.Errorf("unsafe repository path %q", relPath)
	}
	full := filepath.Join(dest, filepath.FromSlash(relPath))
	within, err := workspace.IsWithin(dest, full)
	if err != nil {
		return "", err
	}
	if !within {
		return "", fmt.Errorf("path %q escapes destination", relPath)
	}
	return full, nil
}

func materializeSizeLimit(relPath string) int64 {
	if discovery.IsDependencyInput(path.Base(relPath)) {
		return MaxDependencyInputBytes
	}
	return MaxFileBytes
}

func addUncovered(result *MaterializeResult, relPath string, reason UncoveredReason) {
	for _, existing := range result.Uncovered {
		if existing.Path == relPath && existing.Reason == reason {
			return
		}
	}
	result.Uncovered = append(result.Uncovered, UncoveredPath{Path: relPath, Reason: reason})
}

func sortMaterializeResult(result *MaterializeResult) {
	sort.Strings(result.Written)
	sort.Strings(result.Omitted)
	sort.Slice(result.Uncovered, func(i, j int) bool {
		if result.Uncovered[i].Path == result.Uncovered[j].Path {
			return result.Uncovered[i].Reason < result.Uncovered[j].Reason
		}
		return result.Uncovered[i].Path < result.Uncovered[j].Path
	})
}
