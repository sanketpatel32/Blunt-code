package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
)

// ErrCommittedSymlink rejects a symlink blob used as a control input. The
// caller must not follow it because its target is repository-controlled text.
var ErrCommittedSymlink = errors.New("committed control input is a symlink")

// FileAtCommit reads one regular blob from a pinned commit without a
// checkout, smudge/clean filters, LFS, or attributes. Missing paths report
// fs.ErrNotExist; symlinks and non-blob entries are hard errors.
func FileAtCommit(ctx context.Context, repo, commit, relPath string) ([]byte, error) {
	data, err := fileAtCommit(ctx, repo, commit, relPath)
	return data, redactDiagnostic(err)
}

func fileAtCommit(ctx context.Context, repo, commit, relPath string) ([]byte, error) {
	if !fullObjectID(commit) {
		return nil, fmt.Errorf("commit must be a full object ID")
	}
	if !validRepoPath(relPath) {
		return nil, fmt.Errorf("unsafe repository path %q", relPath)
	}
	listing, err := runGitChecked(ctx, repo, 1<<20, "ls-tree", "-z", "--full-tree", commit, "--", relPath)
	if err != nil {
		return nil, err
	}
	if len(listing) == 0 {
		return nil, fmt.Errorf("%s: %w", relPath, fs.ErrNotExist)
	}
	line := listing
	if index := bytes.IndexByte(line, 0); index >= 0 {
		line = line[:index]
	}
	meta, _, ok := bytes.Cut(line, []byte{'\t'})
	if !ok {
		return nil, fmt.Errorf("git ls-tree returned an unreadable entry for %s", relPath)
	}
	fields := bytes.Fields(meta)
	if len(fields) != 3 {
		return nil, fmt.Errorf("git ls-tree returned an unreadable entry for %s", relPath)
	}
	mode, objectType, oid := string(fields[0]), string(fields[1]), string(fields[2])
	if mode == "120000" {
		return nil, fmt.Errorf("%s: %w", relPath, ErrCommittedSymlink)
	}
	if objectType != "blob" {
		return nil, fmt.Errorf("%s is a %s, not a regular file", relPath, objectType)
	}
	data, err := runGitChecked(ctx, repo, 1<<20, "cat-file", "blob", oid)
	if err != nil {
		return nil, err
	}
	return data, nil
}
