package discovery

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// IgnoreFileName is the per-workspace ignore file that teams can commit so
// every scan (CLI or web UI, any machine) honors the same excludes without
// re-entering rules in the UI.
const IgnoreFileName = ".bluntcodeignore"

// gitIgnoreFileName is the workspace's own declaration of "not source":
// paths a team deliberately never versions are noise for a source audit
// (tool output dirs, local env files, vendored caches). Discovery applies
// the root .gitignore exactly like .bluntcodeignore — nested .gitignore
// files under subdirectories are not consulted.
const gitIgnoreFileName = ".gitignore"

// Caps that keep a hostile or accidentally huge ignore file from hurting scan
// startup: the file is read only up to ignoreFileMaxBytes and at most
// ignoreFileMaxPatterns patterns are kept.
const (
	ignoreFileMaxBytes    = 64 << 10
	ignoreFileMaxPatterns = 1000
)

// parseIgnoreFile parses ignore-file content. The format is a small
// gitignore-inspired subset:
//
//   - one pattern per line, UTF-8, LF or CRLF line endings (CR is whitespace
//     and trimmed along with other leading/trailing space),
//   - blank lines and lines whose first non-space character is '#' are
//     ignored (comment; there is no '\#' escape),
//   - patterns use the same matching semantics as user exclude rules
//     (basename, "dir/**" prefix, and "**/name" suffix forms,
//     case-insensitive; see excludedByUser),
//   - negation ('!'-prefixed lines) is NOT supported: such lines are counted
//     in the negated return so callers can surface them, then skipped.
//
// Patterns beyond ignoreFileMaxPatterns are silently dropped. Content that is
// not valid UTF-8 yields no patterns at all: a broken ignore file must never
// fail a scan.
func parseIgnoreFile(data []byte) (patterns []string, negated int) {
	if !utf8.Valid(data) {
		return nil, 0
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "!") {
			negated++
			continue
		}
		if len(patterns) >= ignoreFileMaxPatterns {
			break
		}
		patterns = append(patterns, strings.ReplaceAll(line, `\`, "/")) // .bluntcodeignore is shared text; normalize on every OS
	}
	return patterns, negated
}

// loadIgnorePatterns reads and parses root's ignore file. A missing file is
// the normal case and returns nothing; any other failure (unreadable file,
// invalid UTF-8) is logged and swallowed so discovery always proceeds.
func loadIgnorePatterns(path string) (patterns []string, negated int) {
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("discovery: ignoring unreadable %s: %v", filepath.Base(path), err)
		}
		return nil, 0
	}
	return ignorePatternsFromData(data, filepath.Base(path))
}

func ignorePatternsFromData(data []byte, label string) (patterns []string, negated int) {
	if len(data) > ignoreFileMaxBytes {
		truncated := data[:ignoreFileMaxBytes]
		// Drop a trailing partial line so a pattern cut in half by the byte
		// cap cannot accidentally match. A single line longer than the whole
		// cap is dropped entirely.
		if index := bytes.LastIndexByte(truncated, '\n'); index >= 0 {
			truncated = truncated[:index]
		} else {
			truncated = nil
		}
		log.Printf("discovery: %s exceeds %d bytes; everything after byte %d was skipped", label, ignoreFileMaxBytes, len(truncated))
		data = truncated
	}
	patterns, negated = parseIgnoreFile(data)
	if negated > 0 {
		log.Printf("discovery: %s contained %d '!' pattern(s); negation is not supported and they were skipped", label, negated)
	}
	return patterns, negated
}

// IgnoreRulesFromContents applies the same root-file parsing and gitignore
// translation as WorkspaceExcludes to bytes supplied by a caller. It exists
// for pinned-commit readers, where the files must not be read from disk.
func IgnoreRulesFromContents(bluntcodeignore, gitignore []byte) []string {
	bluntPatterns, _ := ignorePatternsFromData(bluntcodeignore, IgnoreFileName)
	rawGit, _ := ignorePatternsFromData(gitignore, gitIgnoreFileName)
	gitPatterns := make([]string, 0, len(rawGit))
	for _, pattern := range rawGit {
		if pattern = strings.TrimSuffix(pattern, "/"); pattern != "" {
			gitPatterns = append(gitPatterns, pattern)
		}
	}
	return mergeExcludes(nil, append(bluntPatterns, gitPatterns...))
}

// gitIgnorePatterns translates the root .gitignore's entries into exclude
// patterns. The matcher's forms already carry gitignore semantics — bare
// names basename-match at any depth, "/x" anchors to the root, "dir/**" and
// "**/name" prefix/suffix forms behave like git's — so the only translation
// is dropping the trailing "/" dir marker: a directory and its contents are
// excluded as one unit anyway.
func gitIgnorePatterns(root string) []string {
	raw, _ := loadIgnorePatterns(filepath.Join(root, gitIgnoreFileName))
	patterns := make([]string, 0, len(raw))
	for _, pattern := range raw {
		if pattern = strings.TrimSuffix(pattern, "/"); pattern != "" {
			patterns = append(patterns, pattern)
		}
	}
	return patterns
}

// WorkspaceExcludes merges the patterns from the workspace root's
// .bluntcodeignore and .gitignore into userExcludes and returns the combined
// list. The files' patterns are purely additive excludes, exactly like DB
// exclude rules; they never cancel include rules. The result is deduplicated
// (case-insensitively, mirroring how the matcher normalizes patterns), so
// applying WorkspaceExcludes to an already-merged list is a no-op and callers
// such as the scan service can merge for snapshot purposes even though
// Discover and Tree merge again internally.
func WorkspaceExcludes(root string, userExcludes []string) []string {
	bluntPatterns, _ := loadIgnorePatterns(filepath.Join(root, IgnoreFileName))
	filePatterns := append(bluntPatterns, gitIgnorePatterns(root)...)
	return mergeExcludes(userExcludes, filePatterns)
}

// mergeExcludes appends additional patterns to userExcludes and
// deduplicates case-insensitively, mirroring how the matcher normalizes
// patterns. It is the shared core of WorkspaceExcludes and policy-driven
// discovery, where an explicit non-nil rule set replaces the root files
// rather than augmenting them.
func mergeExcludes(userExcludes, additional []string) []string {
	if len(additional) == 0 {
		return append([]string(nil), userExcludes...)
	}
	merged := make([]string, 0, len(userExcludes)+len(additional))
	seen := make(map[string]struct{}, len(userExcludes)+len(additional))
	for _, pattern := range append(append([]string(nil), userExcludes...), additional...) {
		key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/"))
		if key == "" {
			continue
		}
		if _, duplicate := seen[key]; duplicate {
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, pattern)
	}
	return merged
}
