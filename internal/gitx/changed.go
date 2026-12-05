package gitx

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Diff statuses returned by ChangedFiles. Copies are normalized to additions
// and type changes are normalized when only one side is a regular file.
const (
	StatusAdded      = "A"
	StatusModified   = "M"
	StatusDeleted    = "D"
	StatusRenamed    = "R"
	StatusTypeChange = "T"
)

// FileChange describes one path-level change. BasePath is empty for an
// addition and HeadPath is empty for a deletion; both use repository-relative
// slash paths.
type FileChange struct {
	Status   string
	BasePath string
	HeadPath string
}

// ChangedFiles lists changes between base and head. Head may be a revision,
// SourceIndex, or SourceWorktree. Worktree mode adds untracked, non-ignored
// files as additions.
func ChangedFiles(ctx context.Context, repo, base, head string) ([]FileChange, error) {
	changes, err := changedFiles(ctx, repo, base, head)
	return changes, redactDiagnostic(err)
}

func changedFiles(ctx context.Context, repo, base, head string) ([]FileChange, error) {
	if err := validateRev("base", base); err != nil {
		return nil, err
	}
	if err := validateRev("head", head); err != nil {
		return nil, err
	}
	args := []string{"diff", "--name-status", "-z", "-M", "--no-ext-diff", "--no-textconv"}
	switch head {
	case SourceIndex:
		args = append(args, "--cached", base, "--")
	case SourceWorktree:
		args = append(args, base, "--")
	default:
		args = append(args, base, head, "--")
	}
	out, err := runGitChecked(ctx, repo, defaultGitOutputLimit, args...)
	if err != nil {
		return nil, err
	}
	changes, err := parseNameStatus(out)
	if err != nil {
		return nil, err
	}
	for i := range changes {
		if changes[i].Status != StatusTypeChange {
			continue
		}
		resolved, err := resolveTypeChange(ctx, repo, base, head, changes[i])
		if err != nil {
			return nil, err
		}
		changes[i] = resolved
	}
	if head == SourceWorktree {
		changes, err = addUntracked(ctx, repo, changes)
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(changes, func(i, j int) bool {
		return changeSortKey(changes[i]) < changeSortKey(changes[j])
	})
	return changes, nil
}

func changeSortKey(change FileChange) string {
	if change.HeadPath != "" {
		return change.HeadPath
	}
	return change.BasePath
}

func parseNameStatus(data []byte) ([]FileChange, error) {
	if len(data) == 0 {
		return nil, nil
	}
	fields := bytes.Split(data, []byte{0})
	if len(fields) > 0 && len(fields[len(fields)-1]) == 0 {
		fields = fields[:len(fields)-1]
	}
	changes := make([]FileChange, 0, len(fields)/2)
	for i := 0; i < len(fields); {
		status := string(fields[i])
		i++
		if status == "" {
			continue
		}
		letter := status[0]
		need := 1
		if letter == 'R' || letter == 'C' {
			need = 2
		}
		if i+need > len(fields) {
			return nil, fmt.Errorf("git diff name-status ended inside %q", status)
		}
		first := string(fields[i])
		i++
		second := first
		if need == 2 {
			second = string(fields[i])
			i++
		}
		switch letter {
		case 'A':
			changes = append(changes, FileChange{Status: StatusAdded, HeadPath: first})
		case 'M':
			changes = append(changes, FileChange{Status: StatusModified, BasePath: first, HeadPath: first})
		case 'D':
			changes = append(changes, FileChange{Status: StatusDeleted, BasePath: first})
		case 'R':
			changes = append(changes, FileChange{Status: StatusRenamed, BasePath: first, HeadPath: second})
		case 'C':
			changes = append(changes, FileChange{Status: StatusAdded, HeadPath: second})
		case 'T':
			changes = append(changes, FileChange{Status: StatusTypeChange, BasePath: first, HeadPath: first})
		default:
			return nil, fmt.Errorf("unsupported git diff status %q", status)
		}
	}
	return changes, nil
}

func resolveTypeChange(ctx context.Context, repo, base, head string, change FileChange) (FileChange, error) {
	path := change.HeadPath
	baseMode, err := modeAtSource(ctx, repo, base, path)
	if err != nil {
		return change, err
	}
	headMode, err := modeAtSource(ctx, repo, head, path)
	if err != nil {
		return change, err
	}
	baseRegular := strings.HasPrefix(baseMode, "100")
	headRegular := strings.HasPrefix(headMode, "100")
	switch {
	case baseRegular && !headRegular:
		return FileChange{Status: StatusDeleted, BasePath: path}, nil
	case !baseRegular && headRegular:
		return FileChange{Status: StatusAdded, HeadPath: path}, nil
	case baseRegular && headRegular:
		return FileChange{Status: StatusModified, BasePath: path, HeadPath: path}, nil
	default:
		return change, nil
	}
}

type listedEntry struct {
	Mode  string
	OID   string
	Stage string
	Path  string
}

func modeAtSource(ctx context.Context, repo, source, relPath string) (string, error) {
	if source == SourceWorktree {
		if !validRepoPath(relPath) {
			return "", fmt.Errorf("unsafe repository path %q", relPath)
		}
		info, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(relPath)))
		if err != nil {
			if os.IsNotExist(err) {
				return "", nil
			}
			return "", err
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return "120000", nil
		case info.IsDir():
			return "160000", nil
		case info.Mode().IsRegular():
			return "100644", nil
		default:
			return "", nil
		}
	}
	var out []byte
	var err error
	if source == SourceIndex {
		out, err = runGitChecked(ctx, repo, 1<<20, "ls-files", "-s", "-z", "--", literalPathspec(relPath))
	} else {
		if err := validateRev("revision", source); err != nil {
			return "", err
		}
		out, err = runGitChecked(ctx, repo, 1<<20, "ls-tree", "-z", source, "--", literalPathspec(relPath))
	}
	if err != nil {
		return "", err
	}
	entries, err := parseListedEntries(out, source == SourceIndex)
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		if entry.Path == relPath && (source != SourceIndex || entry.Stage == "0") {
			return entry.Mode, nil
		}
	}
	return "", nil
}

func literalPathspec(relPath string) string {
	return ":(literal)" + relPath
}

func parseListedEntries(data []byte, index bool) ([]listedEntry, error) {
	if len(data) == 0 {
		return nil, nil
	}
	records := bytes.Split(data, []byte{0})
	if len(records) > 0 && len(records[len(records)-1]) == 0 {
		records = records[:len(records)-1]
	}
	entries := make([]listedEntry, 0, len(records))
	for _, record := range records {
		if len(record) == 0 {
			continue
		}
		tab := bytes.IndexByte(record, '\t')
		if tab < 0 {
			return nil, fmt.Errorf("git ls output missing path separator")
		}
		meta := strings.Fields(string(record[:tab]))
		path := string(record[tab+1:])
		if index {
			if len(meta) != 3 {
				return nil, fmt.Errorf("git ls-files entry has %d metadata fields", len(meta))
			}
			entries = append(entries, listedEntry{Mode: meta[0], OID: meta[1], Stage: meta[2], Path: path})
			continue
		}
		if len(meta) != 3 {
			return nil, fmt.Errorf("git ls-tree entry has %d metadata fields", len(meta))
		}
		entries = append(entries, listedEntry{Mode: meta[0], OID: meta[2], Path: path})
	}
	return entries, nil
}

func addUntracked(ctx context.Context, repo string, changes []FileChange) ([]FileChange, error) {
	out, err := runGitChecked(ctx, repo, defaultGitOutputLimit, "ls-files", "-z", "--others", "--exclude-standard", "--")
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return changes, nil
	}
	byHead := make(map[string]int, len(changes))
	byBase := make(map[string]int, len(changes))
	for i, change := range changes {
		if change.HeadPath != "" {
			byHead[change.HeadPath] = i
		}
		if change.BasePath != "" {
			byBase[change.BasePath] = i
		}
	}
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		path := string(raw)
		if _, exists := byHead[path]; exists {
			continue
		}
		if deleted, exists := byBase[path]; exists && changes[deleted].Status == StatusDeleted {
			// A path removed from the index but still present as an untracked file is
			// a modification of the live worktree input, not a missing head file.
			changes[deleted].Status = StatusModified
			changes[deleted].HeadPath = path
			byHead[path] = deleted
			continue
		}
		changes = append(changes, FileChange{Status: StatusAdded, HeadPath: path})
		byHead[path] = len(changes) - 1
	}
	return changes, nil
}
