package scans

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"bluntcode/internal/core"
	"bluntcode/internal/discovery"
)

// ScanPolicy controls non-standard scan input handling. Its zero value is
// exactly the historical full-workspace scan. Kind and the input flags are
// deliberately policy inputs rather than mutable workspace settings: diff
// scans need a different kind and stronger input isolation without changing
// the workspace row they belong to.
type ScanPolicy struct {
	// Kind is the scan kind persisted on the scan row. Empty means "full".
	Kind string
	// ForceUntrusted forces trust of repository analyzer configuration off,
	// even for a workspace whose stored setting is trusted, and records the
	// stronger untrusted-input flag on the request and snapshot.
	ForceUntrusted bool
	// RootOverride scans this root while keeping the workspace's database
	// identity and configuration. The workspace is adjusted in memory only;
	// no synthetic workspace row is created.
	RootOverride string
	// IgnoreRules, when non-nil, replaces the scanned root's .gitignore and
	// .bluntcodeignore in both discovery and finding selection. An empty but
	// non-nil slice therefore means neither root file has any effect.
	IgnoreRules []string
	// AllowEmpty permits a scan whose discovery selects no files. Without it
	// the historical no-input failure is preserved.
	AllowEmpty bool
	// ExcludeAnalyzers removes analyzer ids from the snapshot's expected
	// coverage and from execution routing.
	ExcludeAnalyzers []string
}

func (p ScanPolicy) kindOrFull() string {
	if p.Kind == "" {
		return "full"
	}
	return p.Kind
}

func (p ScanPolicy) excludedAnalyzerIDs() map[string]bool {
	out := make(map[string]bool, len(p.ExcludeAnalyzers))
	for _, id := range p.ExcludeAnalyzers {
		out[id] = true
	}
	return out
}

func policyWorkspace(work core.Workspace, policy ScanPolicy) core.Workspace {
	if policy.RootOverride != "" {
		work.RootPath = policy.RootOverride
	}
	return work
}

func mergePolicyExcludes(base, policyRules []string) []string {
	merged := append(append([]string(nil), base...), policyRules...)
	seen := map[string]bool{}
	out := make([]string, 0, len(merged))
	for _, pattern := range merged {
		key := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(pattern), "\\", "/"))
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, pattern)
	}
	return out
}

func effectivePolicyExcludes(root string, base []string, policy ScanPolicy) []string {
	if policy.IgnoreRules != nil {
		return mergePolicyExcludes(base, policy.IgnoreRules)
	}
	return discovery.WorkspaceExcludes(root, base)
}

// policyPreparation is the reusable discovery half of a policy scan. Scan-row
// creation stays outside it because ordinary policy scans create the row here
// while diff scans must create their public queued row before a slot exists.
type policyPreparation struct {
	work              core.Workspace
	files             []core.FileEntry
	effectiveExcludes []string
	snapshot          *core.ScanSnapshot
	candidateCount    int
	deselect          func(string) bool
}

func (s *Service) preparePolicyInputs(ctx context.Context, work core.Workspace, profile string, excludes []string, policy ScanPolicy) (policyPreparation, error) {
	if profile == "" {
		profile = "standard"
	}
	work = policyWorkspace(work, policy)
	info, err := os.Stat(work.RootPath)
	switch {
	case err == nil && !info.IsDir():
		return policyPreparation{}, fmt.Errorf("%w: %s is a file, not a directory", ErrWorkspaceRootMissing, work.RootPath)
	case errors.Is(err, fs.ErrNotExist):
		return policyPreparation{}, fmt.Errorf("%w: %s no longer exists", ErrWorkspaceRootMissing, work.RootPath)
	case err != nil:
		return policyPreparation{}, fmt.Errorf("%w: %s", ErrWorkspaceRootMissing, err)
	}
	effectiveExcludes := effectivePolicyExcludes(work.RootPath, excludes, policy)
	found, err := discovery.DiscoverWithOptions(ctx, work.RootPath, excludes, discovery.DiscoverOptions{IgnoreRules: policy.IgnoreRules})
	if err != nil {
		return policyPreparation{}, err
	}
	overrides, err := s.db.PathOverrides(ctx, work.ID)
	if err != nil {
		return policyPreparation{}, err
	}
	applyPathOverrides(found.Files, overrides)
	snapshot := s.snapshotWithPolicy(ctx, work, profile, found.Files, effectiveExcludes, found.SkipCounts, found.DependencyInputs, policy)
	return policyPreparation{work: work, files: found.Files, effectiveExcludes: effectiveExcludes, snapshot: snapshot, candidateCount: len(found.Files), deselect: s.selectionDeselectedWithPolicy(ctx, work.ID, policy)}, nil
}

// preparePolicyScan performs policy-aware discovery and creates the scan row,
// but deliberately does not start the asynchronous full-scan lifecycle. It is
// the setup half used by policy callers (and later by diff orchestration);
// executePolicy is the synchronous execution half.
func (s *Service) preparePolicyScan(ctx context.Context, work core.Workspace, profile string, excludes []string, policy ScanPolicy) (core.Scan, core.Workspace, []core.FileEntry, func(string) bool, error) {
	prep, err := s.preparePolicyInputs(ctx, work, profile, excludes, policy)
	if err != nil {
		return core.Scan{}, prep.work, nil, nil, err
	}
	scan, err := s.db.CreateScanWithFiles(ctx, core.Scan{WorkspaceID: prep.work.ID, Kind: policy.kindOrFull(), Profile: profile, State: "queued", CandidateFileCount: prep.candidateCount, SelectedFileCount: prep.snapshot.SelectedFileCount, Snapshot: prep.snapshot}, prep.files)
	if err != nil {
		return core.Scan{}, prep.work, nil, nil, err
	}
	return scan, prep.work, prep.files, prep.deselect, nil
}

// selectionDeselectedWithPolicy is selectionDeselected plus the explicit
// policy rule source. Root ignore files are not read here: in ordinary scans
// their patterns already shaped discovery, and in policy scans a non-nil
// IgnoreRules slice replaces them by contract.
func (s *Service) selectionDeselectedWithPolicy(ctx context.Context, workspaceID string, policy ScanPolicy) func(string) bool {
	overrides, err := s.db.PathOverrides(ctx, workspaceID)
	if err != nil {
		overrides = nil
	}
	rules, err := s.db.Rules(ctx, workspaceID)
	var patterns []string
	if err == nil {
		for _, rule := range rules {
			if rule.RuleType == "exclude" && rule.Enabled {
				patterns = append(patterns, rule.Pattern)
			}
		}
	}
	if policy.IgnoreRules != nil {
		patterns = mergePolicyExcludes(patterns, policy.IgnoreRules)
	}
	return deselectMatcher(overrides, patterns)
}
