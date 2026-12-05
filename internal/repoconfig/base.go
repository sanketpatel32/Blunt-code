package repoconfig

import (
	"context"
	"errors"
	"fmt"
	"io/fs"

	"bluntcode/internal/discovery"
	"bluntcode/internal/gitx"
)

// BaseInput is everything PR scanning may inherit from the pinned base
// commit. IgnoreRules is always non-nil: even an empty slice means "no
// committed ignore rules" and prevents head/worktree ignore files from
// filling the gap downstream.
type BaseInput struct {
	Config      *Config
	Warnings    []string
	IgnoreRules []string
}

// ReadBase reads .bluntcode.yml, .bluntcodeignore, and .gitignore solely
// from baseCommit with git cat-file. It performs no checkout and no remote
// operation. Missing files are normal; invalid config and symlink control
// blobs are errors because PR mode must fail closed.
func ReadBase(ctx context.Context, repo, baseCommit string) (BaseInput, error) {
	out := BaseInput{IgnoreRules: []string{}}
	configData, err := readBaseFile(ctx, repo, baseCommit, FileName)
	if err != nil {
		return out, err
	}
	if configData != nil {
		cfg, warnings, err := Parse(configData)
		if err != nil {
			return out, fmt.Errorf("%s: %w", FileName, err)
		}
		out.Config = cfg
		out.Warnings = warnings
	}

	bluntignore, err := readBaseFile(ctx, repo, baseCommit, discovery.IgnoreFileName)
	if err != nil {
		return out, err
	}
	gitignore, err := readBaseFile(ctx, repo, baseCommit, ".gitignore")
	if err != nil {
		return out, err
	}
	if rules := discovery.IgnoreRulesFromContents(bluntignore, gitignore); len(rules) > 0 {
		out.IgnoreRules = rules
	}
	return out, nil
}

func readBaseFile(ctx context.Context, repo, baseCommit, relPath string) ([]byte, error) {
	data, err := gitx.FileAtCommit(ctx, repo, baseCommit, relPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return data, nil
}
