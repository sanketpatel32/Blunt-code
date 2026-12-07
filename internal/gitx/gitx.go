// Package gitx provides bounded local git operations for diff inputs.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bluntcode/internal/process"
	"bluntcode/internal/redact"
)

// EmptyTree is git's well-known empty tree object. An unborn HEAD resolves to it.
const EmptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"

var ErrRevisionNotFound = errors.New("revision not found")
var ErrNoMergeBase = errors.New("no common merge base")

// Special source names accepted by ChangedFiles and Materialize. Any other
// source passed to Materialize must be a full hexadecimal object ID.
const (
	SourceIndex    = "index"
	SourceWorktree = "worktree"
)

const (
	gitTimeout            = time.Minute
	defaultGitOutputLimit = 64 << 20
)

type diagnosticError struct {
	message string
	cause   error
}

func (e *diagnosticError) Error() string { return e.message }

func (e *diagnosticError) Is(target error) bool { return errors.Is(e.cause, target) }

func (e *diagnosticError) As(target any) bool { return errors.As(e.cause, target) }

func redactDiagnostic(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*diagnosticError); ok {
		return err
	}
	return &diagnosticError{message: redact.Credentials(err.Error()), cause: err}
}

// ErrBlobTooLarge marks a cat-file payload above the caller's preview cap.
var ErrBlobTooLarge = errors.New("git blob exceeds size limit")

// CatFileBlob reads one repository-relative blob at a pinned full commit id.
// The path is never resolved against the filesystem and never accepts a
// revision expression, so callers cannot turn it into an arbitrary file read.
func CatFileBlob(ctx context.Context, repo, commit, relPath string, limit int64) ([]byte, error) {
	if !fullObjectID(commit) {
		return nil, fmt.Errorf("commit must be a full object ID")
	}
	if relPath == "" || strings.HasPrefix(relPath, "/") || strings.Contains(relPath, "\\") || strings.Contains(relPath, "\x00") {
		return nil, fmt.Errorf("blob path is invalid")
	}
	parts := strings.Split(relPath, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || strings.Contains(part, ":") {
			return nil, fmt.Errorf("blob path is invalid")
		}
	}
	if limit < 1 {
		limit = 1
	}
	result, err := runGit(ctx, repo, int(limit)+1, "cat-file", "blob", commit+":"+relPath)
	if err != nil {
		return nil, err
	}
	if result.ExitCode != 0 {
		return nil, gitExitError([]string{"cat-file"}, result)
	}
	if result.Truncated || int64(len(result.Stdout)) > limit {
		return nil, ErrBlobTooLarge
	}
	return bytes.Clone(result.Stdout), nil
}

func gitArgs(repo string, args ...string) []string {
	if repo != "" && bareGitDir(repo) {
		return bareGitArgs(repo, args...)
	}
	argv := make([]string, 0, len(args)+7)
	if repo != "" {
		argv = append(argv, "-C", repo)
	}
	argv = append(argv, "-c", "core.quotepath=false")
	return append(argv, args...)
}

func runGit(ctx context.Context, repo string, outputLimit int, args ...string) (process.Result, error) {
	return runGitInDir(ctx, repo, "", outputLimit, args...)
}

func runGitInDir(ctx context.Context, repo, dir string, outputLimit int, args ...string) (process.Result, error) {
	if err := ctx.Err(); err != nil {
		return process.Result{}, fmt.Errorf("git %s: %w", commandLabel(args), err)
	}
	if outputLimit <= 0 {
		outputLimit = defaultGitOutputLimit
	}
	timeoutCtx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	env := gitEnv(ctx)
	if repo != "" && bareGitDir(repo) {
		env = isolatedGitEnv(nil)
	}
	result, err := process.Run(timeoutCtx, process.Request{
		Command:     "git",
		Args:        gitArgs(repo, args...),
		Dir:         dir,
		Env:         env,
		OutputLimit: outputLimit,
	})
	if err != nil {
		return result, fmt.Errorf("git %s: %w", commandLabel(args), err)
	}
	return result, nil
}

func runGitChecked(ctx context.Context, repo string, outputLimit int, args ...string) ([]byte, error) {
	result, err := runGit(ctx, repo, outputLimit, args...)
	if err != nil {
		return nil, err
	}
	if result.ExitCode != 0 {
		return nil, gitExitError(args, result)
	}
	if result.Truncated {
		return nil, fmt.Errorf("git %s: output exceeded %d bytes", commandLabel(args), outputLimit)
	}
	return result.Stdout, nil
}

func gitExitError(args []string, result process.Result) error {
	detail := ""
	if !result.Truncated {
		detail = strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
	}
	if detail == "" {
		detail = fmt.Sprintf("exit code %d", result.ExitCode)
		if result.Truncated {
			detail += " (captured output exceeded its limit; raw output omitted)"
		}
	}
	return fmt.Errorf("git %s: %s", commandLabel(args), redact.Credentials(detail))
}

func commandLabel(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return ""
}

type indexFileContextKey struct{}

// WithIndexFile pins SourceIndex git operations in ctx to one index file.
// The path is caller-owned and must be absolute; callers use this only for
// scan-scoped overrides, never for input supplied as a filesystem path.
func WithIndexFile(ctx context.Context, indexPath string) context.Context {
	if indexPath == "" {
		return ctx
	}
	return context.WithValue(ctx, indexFileContextKey{}, indexPath)
}

func gitEnv(ctx context.Context) []string {
	env := os.Environ()
	// Repository location is explicit in every gitx call. A hook or caller's
	// relative GIT_DIR would otherwise redirect or break every command, while
	// GIT_INDEX_FILE must survive so SourceIndex really is the committing index.
	env = removeEnv(env, "GIT_DIR")
	env = removeEnv(env, "GIT_WORK_TREE")
	if indexPath, ok := ctx.Value(indexFileContextKey{}).(string); ok && indexPath != "" {
		env = upsertEnv(env, "GIT_INDEX_FILE", indexPath)
	}
	env = upsertEnv(env, "GIT_TERMINAL_PROMPT", "0")
	return upsertEnv(env, "GCM_INTERACTIVE", "never")
}

func removeEnv(env []string, keys ...string) []string {
	out := env[:0]
	for _, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		drop := false
		for _, key := range keys {
			if strings.EqualFold(name, key) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, entry)
		}
	}
	return out
}

func upsertEnv(env []string, key, value string) []string {
	prefix := key + "="
	for i, entry := range env {
		name, _, _ := strings.Cut(entry, "=")
		if strings.EqualFold(name, key) {
			env[i] = prefix + value
			return env
		}
	}
	return append(env, prefix+value)
}

func validateRev(name, rev string) error {
	if strings.TrimSpace(rev) == "" {
		return fmt.Errorf("%s is required", name)
	}
	if strings.HasPrefix(rev, "-") {
		return fmt.Errorf("%s must not begin with '-'", name)
	}
	return nil
}

// RevParse resolves rev to a full commit object ID. HEAD on an unborn branch
// resolves to EmptyTree so initial commits can use it as their base, and
// EmptyTree itself resolves to itself so callers can pass it as a base.
func RevParse(ctx context.Context, repo, rev string) (string, error) {
	if rev == EmptyTree {
		return EmptyTree, nil
	}
	oid, err := revParse(ctx, repo, rev)
	return oid, redactDiagnostic(err)
}

func revParse(ctx context.Context, repo, rev string) (string, error) {
	if err := validateRev("revision", rev); err != nil {
		return "", err
	}
	result, err := runGit(ctx, repo, 1<<20, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
	if err != nil {
		return "", err
	}
	if result.ExitCode == 0 {
		if result.Truncated {
			return "", fmt.Errorf("git rev-parse: output exceeded %d bytes", 1<<20)
		}
		return strings.TrimSpace(string(result.Stdout)), nil
	}
	if revParseNotFound(result) {
		if (rev == "HEAD" || rev == "@") && unbornHEAD(ctx, repo) {
			return EmptyTree, nil
		}
		return "", ErrRevisionNotFound
	}
	return "", gitExitError([]string{"rev-parse"}, result)
}

func revParseNotFound(result process.Result) bool {
	if result.Truncated {
		return false
	}
	detail := strings.ToLower(string(result.Stderr) + "\n" + string(result.Stdout))
	return strings.Contains(detail, "needed a single revision") ||
		strings.Contains(detail, "unknown revision") ||
		strings.Contains(detail, "ambiguous argument") ||
		strings.Contains(detail, "bad revision")
}

// WorktreeRoot returns the top-level directory of the working tree containing
// repo. Git accepts any subdirectory as -C, so callers that need a root
// boundary must compare this answer rather than the input path.
func WorktreeRoot(ctx context.Context, repo string) (string, error) {
	root, err := worktreeRoot(ctx, repo)
	return root, redactDiagnostic(err)
}

func worktreeRoot(ctx context.Context, repo string) (string, error) {
	out, err := runGitChecked(ctx, repo, 1<<20, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	root := strings.TrimSpace(string(out))
	if root == "" {
		return "", fmt.Errorf("git rev-parse --show-toplevel: empty result")
	}
	return root, nil
}

func unbornHEAD(ctx context.Context, repo string) bool {
	branchOut, err := runGitChecked(ctx, repo, 1<<20, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return false
	}
	branch := strings.TrimSpace(string(branchOut))
	if branch == "" {
		return false
	}
	result, err := runGit(ctx, repo, 1<<20, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil && result.ExitCode == 1
}

// GitDir resolves the repository or linked-worktree git directory without
// consulting GIT_INDEX_FILE, which is intentionally unrelated to the default
// index location.
func GitDir(ctx context.Context, repo string) (string, error) {
	out, err := runGitChecked(ctx, repo, 1<<20, "rev-parse", "--git-dir")
	if err != nil {
		return "", redactDiagnostic(err)
	}
	path, err := cleanGitOutputPath(repo, strings.TrimSpace(string(out)))
	if err != nil {
		return "", redactDiagnostic(err)
	}
	return path, nil
}

// GitPath resolves one git path (for example hooks) exactly as
// `git rev-parse --git-path` does, including core.hooksPath and worktree
// layouts. Relative output is interpreted from the repository working directory
// because every gitx call uses -C before running git.
func GitPath(ctx context.Context, repo, name string) (string, error) {
	path, err := gitPath(ctx, repo, name)
	return path, redactDiagnostic(err)
}

func gitPath(ctx context.Context, repo, name string) (string, error) {
	if strings.TrimSpace(name) == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "\x00\\") {
		return "", fmt.Errorf("git path name is invalid")
	}
	out, err := runGitChecked(ctx, repo, 1<<20, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	return cleanGitOutputPath(repo, strings.TrimSpace(string(out)))
}

func cleanGitOutputPath(base, value string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("git returned an empty path")
	}
	clean := filepath.Clean(filepath.FromSlash(value))
	if !filepath.IsAbs(clean) {
		clean = filepath.Join(base, clean)
	}
	return filepath.Clean(clean), nil
}

// MergeBase returns the best common ancestor of two revisions. The special
// index and worktree heads use HEAD, because neither is a commit.
func MergeBase(ctx context.Context, repo, base, head string) (string, error) {
	oid, err := mergeBase(ctx, repo, base, head)
	return oid, redactDiagnostic(err)
}

func mergeBase(ctx context.Context, repo, base, head string) (string, error) {
	if err := validateRev("base", base); err != nil {
		return "", err
	}
	if head == SourceIndex || head == SourceWorktree {
		head = "HEAD"
	}
	if err := validateRev("head", head); err != nil {
		return "", err
	}
	result, err := runGit(ctx, repo, 1<<20, "merge-base", "--", base, head)
	if err != nil {
		return "", err
	}
	if result.ExitCode == 0 {
		if result.Truncated {
			return "", fmt.Errorf("git merge-base: output exceeded %d bytes", 1<<20)
		}
		oid := strings.TrimSpace(string(result.Stdout))
		if oid == "" {
			return "", ErrNoMergeBase
		}
		return oid, nil
	}
	if result.ExitCode == 1 && !result.Truncated && strings.TrimSpace(string(result.Stdout)) == "" && strings.TrimSpace(string(result.Stderr)) == "" {
		return "", ErrNoMergeBase
	}
	return "", gitExitError([]string{"merge-base"}, result)
}

// DeleteRefs deletes refs best-effort and returns their joined errors.
func DeleteRefs(ctx context.Context, repo string, refs ...string) error {
	return redactDiagnostic(deleteRefs(ctx, repo, refs...))
}

func deleteRefs(ctx context.Context, repo string, refs ...string) error {
	var errs []error
	for _, ref := range refs {
		if !strings.HasPrefix(ref, "refs/") {
			errs = append(errs, fmt.Errorf("ref %q must start with refs/", ref))
			continue
		}
		if _, err := runGitChecked(ctx, repo, 1<<20, "update-ref", "-d", "--", ref); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func fullObjectID(oid string) bool {
	if len(oid) != 40 && len(oid) != 64 {
		return false
	}
	for _, c := range oid {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
