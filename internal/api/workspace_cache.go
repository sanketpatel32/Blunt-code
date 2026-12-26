package api

import (
	"context"
	"database/sql"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"bluntcode/internal/core"
	"bluntcode/internal/discovery"
	"bluntcode/internal/scans"
)

// languageCacheTTL bounds how long a never-scanned workspace's discovered
// language list is reused. Languages only matter for workspaces without a scan
// snapshot, and a folder's language mix rarely changes within minutes.
const languageCacheTTL = 5 * time.Minute

// workspaceCaches keeps the dashboard list off the filesystem and away from
// per-request full finding loads:
//
//   - languages: workspaces that were never scanned have no snapshot, so their
//     language chips need a directory walk. The list endpoint never walks;
//     it reads this cache and, on a miss, warms it in the background (one walk
//     at a time) so the next list refresh has the chips.
//   - comparisons: the new/fixed pair for a finished scan only changes when
//     its previous scan or the workspace's suppressions change. Entries are
//     keyed by scan and previous scan, and suppression changes drop the
//     workspace's entries.
type workspaceCaches struct {
	mu          sync.Mutex
	languages   map[string]languageEntry
	warming     map[string]bool
	comparisons map[string]comparisonEntry
	revision    uint64
	walk        chan struct{}
}

type languageEntry struct {
	key   string
	names []string
	at    time.Time
}

type comparisonEntry struct {
	workspaceID     string
	newCount        int
	fixedCount      int
	persistentCount int
	notEvaluated    []string
}

func newWorkspaceCaches() *workspaceCaches {
	return &workspaceCaches{languages: map[string]languageEntry{}, warming: map[string]bool{}, comparisons: map[string]comparisonEntry{}, walk: make(chan struct{}, 1)}
}

func languageKey(root string, patterns []string) string {
	return root + "\x00" + strings.Join(patterns, "\x00")
}

func (c *workspaceCaches) cachedLanguages(id, key string) ([]string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.languages[id]
	if !ok || entry.key != key || time.Since(entry.at) > languageCacheTTL {
		return nil, false
	}
	return entry.names, true
}

func (c *workspaceCaches) storeLanguages(id, key string, names []string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.languages[id] = languageEntry{key: key, names: names, at: time.Now()}
}

// languageMatches lists workspaces whose cached language names contain needle
// (case-insensitive), so list search covers never-scanned workspaces. Entries
// past their TTL still count: a folder's language mix rarely changes, and the
// search refreshes them (warmUnscannedLanguages).
func (c *workspaceCaches) languageMatches(needle string) []string {
	needle = strings.ToLower(strings.TrimSpace(needle))
	if needle == "" {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var ids []string
	for id, entry := range c.languages {
		for _, name := range entry.names {
			if strings.Contains(strings.ToLower(name), needle) {
				ids = append(ids, id)
				break
			}
		}
	}
	sort.Strings(ids)
	return ids
}

// invalidate drops everything cached for one workspace.
func (c *workspaceCaches) invalidate(workspaceID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.revision++
	delete(c.languages, workspaceID)
	for key, entry := range c.comparisons {
		if entry.workspaceID == workspaceID {
			delete(c.comparisons, key)
		}
	}
}

// workspaceLanguages returns the discovered language names for a workspace
// without a scan snapshot. With wait it walks synchronously on a miss (the
// single-workspace page); without it, a miss returns nil and warms the cache
// in the background (the list).
func (s *Server) workspaceLanguages(ctx context.Context, work core.Workspace, wait bool) []string {
	patterns, err := s.userExcludes(ctx, work.ID)
	if err != nil {
		return nil
	}
	key := languageKey(work.RootPath, patterns)
	if names, ok := s.cache.cachedLanguages(work.ID, key); ok {
		return names
	}
	if wait {
		discovered, err := discovery.Discover(ctx, work.RootPath, patterns)
		if err != nil {
			return nil
		}
		names := languageNames(discovered.Languages)
		s.cache.storeLanguages(work.ID, key, names)
		return names
	}
	s.cache.mu.Lock()
	if s.cache.warming[work.ID] {
		s.cache.mu.Unlock()
		return nil
	}
	s.cache.warming[work.ID] = true
	s.cache.mu.Unlock()
	go func() {
		defer func() {
			s.cache.mu.Lock()
			delete(s.cache.warming, work.ID)
			s.cache.mu.Unlock()
		}()
		s.cache.walk <- struct{}{}
		defer func() { <-s.cache.walk }()
		walkCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		if discovered, err := discovery.Discover(walkCtx, work.RootPath, patterns); err == nil {
			s.cache.storeLanguages(work.ID, key, languageNames(discovered.Languages))
		}
	}()
	return nil
}

// scanComparison shares compact results between the library, scan detail
// and report. Never cache running scans or retain finding text in the cache.
func (s *Server) scanComparison(ctx context.Context, scan core.Scan) (comparisonEntry, error) {
	previousID, err := s.db.PreviousCompletedScanID(ctx, scan.WorkspaceID, scan.ID)
	if errors.Is(err, sql.ErrNoRows) {
		return comparisonEntry{}, nil
	}
	if err != nil {
		return comparisonEntry{}, err
	}
	key := scan.ID + "|" + previousID
	cacheable := terminalScanState(scan.State)
	var revision uint64
	if cacheable {
		s.cache.mu.Lock()
		entry, ok := s.cache.comparisons[key]
		revision = s.cache.revision
		s.cache.mu.Unlock()
		if ok {
			return entry, nil
		}
	}
	findings, err := s.db.FindingIdentities(ctx, scan.ID)
	if err != nil {
		return comparisonEntry{}, err
	}
	suppressed, err := s.db.SuppressedFingerprints(ctx, scan.WorkspaceID)
	if err != nil {
		return comparisonEntry{}, err
	}
	findings = scans.FilterSuppressed(findings, suppressed)
	previous, err := s.db.FindingIdentities(ctx, previousID)
	if err != nil {
		return comparisonEntry{}, err
	}
	succeeded, err := s.db.SuccessfulAnalyzerIDs(ctx, scan.ID)
	if err != nil {
		return comparisonEntry{}, err
	}
	var selectedPaths []string
	if scan.Snapshot != nil {
		selectedPaths = scan.Snapshot.SelectedFiles
	}
	comparison := scans.Compare(findings, scans.FilterSuppressed(previous, suppressed), scans.NewComparisonCoverage(succeeded, selectedPaths))
	entry := comparisonEntry{
		workspaceID: scan.WorkspaceID, newCount: len(comparison.New),
		fixedCount: len(comparison.Fixed), persistentCount: len(comparison.Persistent),
		notEvaluated: comparison.NotEvaluatedAnalyzerIDs,
	}
	if cacheable {
		s.cache.mu.Lock()
		// A suppression or deletion during the read must invalidate this result too.
		if revision == s.cache.revision {
			s.cache.comparisons[key] = entry
		}
		s.cache.mu.Unlock()
	}
	return entry, nil
}

// warmUnscannedLanguages starts background discovery for never-scanned
// workspaces whose language cache is missing or stale, so a language search
// that misses one now finds it once the walk lands.
func (s *Server) warmUnscannedLanguages(ctx context.Context) {
	works, err := s.db.UnscannedWorkspaces(ctx)
	if err != nil {
		return
	}
	for _, work := range works {
		s.workspaceLanguages(context.WithoutCancel(ctx), work, false)
	}
}
