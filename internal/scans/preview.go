package scans

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
	"bluntcode/internal/gitx"
	"bluntcode/internal/workspace"
)

// ErrDiffSourceUnavailable means the pinned side cannot be read anymore:
// an index snapshot, a pruned object, or PR content whose app-owned store is
// not available. It is deliberately distinct from a missing live file.
var ErrDiffSourceUnavailable = errors.New("diff source unavailable")

// PRPreviewRepoResolver is the P4 integration seam. P4 installs a resolver
// that maps PR scan provenance to its app-owned bare store; local scans never
// use it, and PR scans never fall back to the registered workspace root.
type PRPreviewRepoResolver func(scan core.Scan) (repo string, ok bool)

// LoadDiffPreviewSource reads the pinned side for one diff finding. baseRow
// selects the base scan row fallback (Fixed/NotEvaluated); otherwise the head
// side is read. Worktree heads intentionally read the current worktree, index
// heads are unavailable, and commit heads/bases use git cat-file only.
func LoadDiffPreviewSource(ctx context.Context, scan core.Scan, finding analyzers.Finding, baseRow bool, workspaceRoot string, maxBytes int64, resolvePR PRPreviewRepoResolver) ([]byte, string, error) {
	rel, err := cleanDiffPreviewPath(finding.RelativePath)
	if err != nil {
		return nil, "", err
	}
	if maxBytes < 1 {
		maxBytes = 1
	}
	if !baseRow && scan.HeadSource == gitx.SourceWorktree {
		if scan.DiffSource == "pr" {
			return nil, rel, ErrDiffSourceUnavailable
		}
		validated, err := workspace.ValidateRelativePath(workspaceRoot, filepath.FromSlash(rel))
		if err != nil {
			return nil, rel, ErrDiffSourceUnavailable
		}
		path := filepath.Join(workspaceRoot, validated)
		info, err := os.Stat(path)
		if err != nil {
			if os.IsNotExist(err) {
				return nil, rel, os.ErrNotExist
			}
			return nil, rel, ErrDiffSourceUnavailable
		}
		if !info.Mode().IsRegular() {
			return nil, rel, fmt.Errorf("preview source is not a regular file")
		}
		if info.Size() > maxBytes {
			return nil, rel, gitx.ErrBlobTooLarge
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, rel, ErrDiffSourceUnavailable
		}
		return data, rel, nil
	}
	if !baseRow && scan.HeadSource == gitx.SourceIndex {
		return nil, rel, ErrDiffSourceUnavailable
	}
	sha := scan.BaseSHA
	if !baseRow {
		sha = scan.HeadSHA
	}
	if sha == "" {
		return nil, rel, ErrDiffSourceUnavailable
	}
	repo := ""
	switch scan.DiffSource {
	case "local", "hook":
		repo = workspaceRoot
	case "pr":
		if resolvePR != nil {
			repo, _ = resolvePR(scan)
		}
		if repo == "" {
			return nil, rel, ErrDiffSourceUnavailable
		}
	default:
		return nil, rel, ErrDiffSourceUnavailable
	}
	data, err := gitx.CatFileBlob(ctx, repo, sha, rel, maxBytes)
	if err != nil {
		if errors.Is(err, gitx.ErrBlobTooLarge) {
			return nil, rel, err
		}
		return nil, rel, ErrDiffSourceUnavailable
	}
	return data, rel, nil
}

func cleanDiffPreviewPath(path string) (string, error) {
	path = strings.ReplaceAll(strings.TrimSpace(path), "\\", "/")
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "\x00") {
		return "", ErrDiffSourceUnavailable
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", ErrDiffSourceUnavailable
		}
	}
	return strings.Join(parts, "/"), nil
}
