package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// FilePair names the two sides of one changed file. An empty path means the
// file is absent on that side.
type FilePair struct {
	BasePath string
	HeadPath string
}

// Hunk is a zero-context unified-diff hunk. Counts follow the unified diff
// format; a head count of zero is a deletion-only hunk.
type Hunk struct {
	BaseStart int
	BaseCount int
	HeadStart int
	HeadCount int
}

// FileHunks is the line evidence for one pair. FullyTouched means the files
// differed but no complete hunk set could be parsed, so classification must
// conservatively treat every line as touched.
type FileHunks struct {
	BasePath     string
	HeadPath     string
	Hunks        []Hunk
	FullyTouched bool
}

// Intersects reports whether [start,end] intersects a touched head line. A
// deletion-only hunk (+N,0) anchors at max(N,1), as D2 expects.
func (f FileHunks) Intersects(start, end int) bool {
	if f.FullyTouched {
		return true
	}
	if start < 1 {
		start = 1
	}
	if end < start {
		end = start
	}
	for _, hunk := range f.Hunks {
		headStart := hunk.HeadStart
		if headStart < 1 {
			headStart = 1
		}
		headEnd := headStart
		if hunk.HeadCount > 0 {
			headEnd = headStart + hunk.HeadCount - 1
		}
		if start <= headEnd && end >= headStart {
			return true
		}
	}
	return false
}

var hunkHeaderPattern = regexp.MustCompile(`^@@ -([0-9]+)(?:,([0-9]+))? \+([0-9]+)(?:,([0-9]+))? @@`)

// Hunks diffs materialized file pairs with git's no-index mode. The input
// bytes are exactly the bytes written by Materialize; no repository,
// attributes, clean/smudge filters, textconv, or external diff driver take
// part. Nonempty pair paths must exist in their materialized root.
func Hunks(ctx context.Context, baseDir, headDir string, pairs []FilePair) ([]FileHunks, error) {
	hunks, err := diffHunks(ctx, baseDir, headDir, pairs)
	return hunks, redactDiagnostic(err)
}

func diffHunks(ctx context.Context, baseDir, headDir string, pairs []FilePair) ([]FileHunks, error) {
	if len(pairs) == 0 {
		return nil, nil
	}
	scratch, err := os.MkdirTemp("", "bluntcode-gitx-hunks-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	empty := filepath.Join(scratch, "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		return nil, err
	}

	results := make([]FileHunks, 0, len(pairs))
	for _, pair := range pairs {
		if pair.BasePath == "" && pair.HeadPath == "" {
			return nil, fmt.Errorf("file pair has no paths")
		}
		baseFile, err := materializedInput(baseDir, pair.BasePath, empty)
		if err != nil {
			return nil, err
		}
		headFile, err := materializedInput(headDir, pair.HeadPath, empty)
		if err != nil {
			return nil, err
		}
		result, err := runGitInDir(ctx, "", scratch, 160<<20,
			"-c", "core.autocrlf=false", "diff", "--no-index", "-U0", "--text", "--no-color", "--no-ext-diff", "--no-textconv", "--", baseFile, headFile)
		if err != nil {
			return nil, err
		}
		if result.ExitCode != 0 && result.ExitCode != 1 {
			return nil, gitExitError([]string{"diff"}, result)
		}
		// git also uses exit 1 for some no-index access errors. Valid input
		// comparisons produce no stderr with conversion disabled, so any
		// stderr means this was not a usable diff.
		if len(bytes.TrimSpace(result.Stderr)) != 0 {
			return nil, gitExitError([]string{"diff"}, result)
		}
		hunks := parseHunkHeaders(result.Stdout)
		fullyTouched := false
		if result.ExitCode == 1 && (len(hunks) == 0 || result.Truncated) {
			hunks = nil
			fullyTouched = true
		}
		results = append(results, FileHunks{
			BasePath:     pair.BasePath,
			HeadPath:     pair.HeadPath,
			Hunks:        hunks,
			FullyTouched: fullyTouched,
		})
	}
	return results, nil
}

func materializedInput(root, relPath, empty string) (string, error) {
	if relPath == "" {
		return empty, nil
	}
	if !validRepoPath(relPath) {
		return "", fmt.Errorf("unsafe repository path %q", relPath)
	}
	full, err := destinationPath(root, relPath)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(full)
	if err != nil {
		return "", fmt.Errorf("materialized input %s: %w", relPath, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("materialized input %s is not a regular file", relPath)
	}
	return full, nil
}

func parseHunkHeaders(output []byte) []Hunk {
	var hunks []Hunk
	for _, line := range bytes.Split(output, []byte{'\n'}) {
		match := hunkHeaderPattern.FindSubmatch(line)
		if match == nil {
			continue
		}
		baseStart, baseCount := parseHunkRange(match[1], match[2])
		headStart, headCount := parseHunkRange(match[3], match[4])
		hunks = append(hunks, Hunk{BaseStart: baseStart, BaseCount: baseCount, HeadStart: headStart, HeadCount: headCount})
	}
	return hunks
}

func parseHunkRange(startRaw, countRaw []byte) (int, int) {
	start, _ := strconv.Atoi(string(startRaw))
	count := 1
	if len(countRaw) != 0 {
		count, _ = strconv.Atoi(string(countRaw))
	}
	return start, count
}
