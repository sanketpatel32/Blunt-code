package scans

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/diffclassify"
	"bluntcode/internal/discovery"
	"bluntcode/internal/gitx"
	"bluntcode/internal/workspace"
)

// MaxDiffIndexContentBytes caps the committing-index bytes a scan handoff may
// carry. The cap is deliberately far above ordinary repository indexes while
// keeping one loopback request bounded.
const MaxDiffIndexContentBytes = 64 << 20

// DiffRequest requests one asynchronous diff scan. Head accepts a revision or
// gitx.SourceIndex/gitx.SourceWorktree; an empty head means the worktree.
// IgnoreRules and the scan profile apply identically to both materialized
// sides. PRMeta is provenance supplied by the caller or Prepare; diff
// orchestration never contacts a forge or derives it on its own. Prepare runs
// inside the scan queue slot before any other diff preparation. It may fill
// Repo, Base, Head, IgnoreRules and Profile when they are unset, and owns the
// final PRMeta value; it may not replace values the request already supplied
// or mutate the request-owned lifecycle fields. IndexContent is valid only
// with an index head and pins that scan to the supplied index bytes.
type DiffRequest struct {
	Repo         string
	Base         string
	Head         string
	UseMergeBase bool
	DiffSource   string
	DiffKey      string
	Profile      string
	Untrusted    bool
	IgnoreRules  []string
	Gate         GateConfig
	IndexContent []byte
	Prepare      func(ctx context.Context, scanID string, req *DiffRequest) error
	PRMeta       *core.PRScanMeta
}

// StartDiff accepts a diff scan into the same capacity queue as full scans.
// Unlike full scans, the public diff row is created before the slot: preparing
// it would require git materialization, and that work belongs inside the slot.
func (s *Service) StartDiff(ctx context.Context, work core.Workspace, req DiffRequest) (core.Scan, error) {
	if req.DiffSource == "" {
		if req.PRMeta != nil || req.Prepare != nil {
			req.DiffSource = "pr"
		} else {
			req.DiffSource = "local"
		}
	}
	switch req.DiffSource {
	case "pr", "local", "hook":
	default:
		return core.Scan{}, fmt.Errorf("diff source must be pr, local, or hook")
	}
	// Pull-request preparation is deliberately lazy: the forge fetch is slot-
	// local work and may supply the refs. Explicit local and hook requests keep
	// the synchronous validation contract because there is no forge callback
	// that can legitimately invent their inputs.
	lazyPrepare := req.Prepare != nil && req.DiffSource == "pr"
	if !lazyPrepare {
		if err := validateDiffRefs(req); err != nil {
			return core.Scan{}, err
		}
		if req.DiffSource == "local" {
			if err := validateLocalDiffWorkspaceRoot(ctx, work, req.Repo); err != nil {
				return core.Scan{}, err
			}
		}
		applyDiffRequestDefaults(&req)
	}

	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return core.Scan{}, ErrShuttingDown
	}
	atCapacity := s.active >= MaxConcurrentScans
	if atCapacity && len(s.queue) >= MaxScanQueue {
		s.mu.Unlock()
		return core.Scan{}, ErrTooManyScans
	}
	if !atCapacity {
		s.active++
		s.runs.Add(1)
	}
	s.mu.Unlock()

	scan, err := s.db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiff, Profile: req.Profile, State: "queued", DiffKey: req.DiffKey})
	if err != nil {
		if !atCapacity {
			s.mu.Lock()
			s.active--
			s.mu.Unlock()
			s.runs.Done()
		}
		return core.Scan{}, err
	}
	runCtx, cancel := context.WithCancel(context.Background())
	reqCopy := req
	if atCapacity {
		s.mu.Lock()
		s.queue = append(s.queue, queuedScan{scan: scan, work: work, diff: &reqCopy, ctx: runCtx})
		s.cancels[scan.ID] = func() { cancel(); s.dequeue(scan.ID) }
		closing := s.closing
		s.mu.Unlock()
		if closing {
			cancel()
		}
		s.drainQueue()
		return scan, nil
	}
	s.mu.Lock()
	s.cancels[scan.ID] = cancel
	closing := s.closing
	s.mu.Unlock()
	if closing {
		cancel()
	}
	go s.runDiff(runCtx, scan, work, reqCopy)
	return scan, nil
}

// diffTempRoot returns the scan-owned materialization root inside the
// application data directory. Service construction places reportsDir at
// <data>/reports; the diagnostic-log layout already relies on that parent as
// the data dir. The scan ID is generated internally, but validate it anyway
// so containment does not depend on that invariant.
func (s *Service) diffTempRoot(scanID string) (string, error) {
	if scanID == "" || scanID == "." || scanID == ".." || strings.ContainsAny(scanID, `/\`) {
		return "", fmt.Errorf("diff scan id %q is unsafe for a temporary path", scanID)
	}
	dataDir := filepath.Dir(filepath.Clean(s.reportsDir))
	diffRoot, err := filepath.Abs(filepath.Join(dataDir, "temp", "diff"))
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(filepath.Join(diffRoot, scanID))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(diffRoot, root)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("diff temporary root escapes %s", diffRoot)
	}
	return root, nil
}

func validateDiffRefs(req DiffRequest) error {
	if req.Repo == "" {
		return fmt.Errorf("diff repo is required")
	}
	if req.Base == "" {
		return fmt.Errorf("diff base is required")
	}
	if req.IndexContent != nil && req.Head != gitx.SourceIndex {
		return fmt.Errorf("diff index content requires head %q", gitx.SourceIndex)
	}
	if req.IndexContent != nil && len(req.IndexContent) == 0 {
		return fmt.Errorf("diff index content is empty")
	}
	if len(req.IndexContent) > MaxDiffIndexContentBytes {
		return fmt.Errorf("diff index content exceeds %d bytes", MaxDiffIndexContentBytes)
	}
	return nil
}

// validateLocalDiffWorkspaceRoot keeps a workspace-scoped local diff from
// silently becoming a whole-repository scan when the workspace is registered
// below the repository root. PR and hook scans resolve their own repositories
// and keep their separate contracts.
func validateLocalDiffWorkspaceRoot(ctx context.Context, work core.Workspace, repo string) error {
	topLevel, err := gitx.WorktreeRoot(ctx, repo)
	if err != nil {
		return fmt.Errorf("diff scans require the workspace root to be the repository root: %w", err)
	}
	workspaceRoot, err := workspace.NormalizeRoot(work.RootPath)
	if err != nil {
		return fmt.Errorf("diff workspace root: %w", err)
	}
	repositoryRoot, err := workspace.NormalizeRoot(topLevel)
	if err != nil {
		return fmt.Errorf("diff repository root: %w", err)
	}
	if workspace.CanonicalKey(workspaceRoot) != workspace.CanonicalKey(repositoryRoot) {
		return fmt.Errorf("diff scans require the workspace root to be the repository root (workspace root: %s, repository root: %s)", workspaceRoot, repositoryRoot)
	}
	return nil
}

func applyDiffRequestDefaults(req *DiffRequest) {
	if req.Head == "" {
		req.Head = gitx.SourceWorktree
	}
	if req.Profile == "" {
		req.Profile = analyzers.ProfileStandard
	}
	if req.DiffKey == "" {
		req.DiffKey = req.DiffSource + ":" + req.Base + "..." + req.Head
	}
}

// prepareDiffRequest is the first slot-local preparation step. The callback
// receives the durable scan ID and mutates req in place, but explicit request
// inputs and lifecycle ownership win over callback mutations.
func (s *Service) prepareDiffRequest(ctx context.Context, scanID string, req *DiffRequest) error {
	if req.Prepare != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
		original := *req
		if err := req.Prepare(ctx, scanID, req); err != nil {
			return fmt.Errorf("prepare diff scan: %w", err)
		}
		if original.Repo != "" {
			req.Repo = original.Repo
		}
		if original.Base != "" {
			req.Base = original.Base
		}
		if original.Head != "" {
			req.Head = original.Head
		}
		if original.IgnoreRules != nil {
			req.IgnoreRules = original.IgnoreRules
		}
		if original.Profile != "" {
			req.Profile = original.Profile
		}
		req.UseMergeBase = original.UseMergeBase
		req.DiffSource = original.DiffSource
		req.DiffKey = original.DiffKey
		req.Untrusted = original.Untrusted
		req.IndexContent = original.IndexContent
	}
	if err := validateDiffRefs(*req); err != nil {
		return err
	}
	applyDiffRequestDefaults(req)
	return nil
}

type diffSidePrepared struct {
	root        string
	scan        core.Scan
	files       []core.FileEntry
	deselect    func(string) bool
	policy      ScanPolicy
	materialize gitx.MaterializeResult
}

// runDiff owns the one reserved scan slot for the entire base+head scan. The
// public diff scan's completion event is deliberately last: database classes,
// metadata, base finalization, and the diff row's terminal state all land
// first.
func (s *Service) runDiff(ctx context.Context, scan core.Scan, work core.Workspace, req DiffRequest) {
	defer func() { s.runs.Done() }()
	defer func() {
		s.mu.Lock()
		s.active--
		delete(s.cancels, scan.ID)
		s.mu.Unlock()
		s.drainQueue()
	}()

	tempRoot := ""
	baseScanID := ""
	completed := false
	defer func() {
		panicValue := recover()
		if completed {
			return
		}
		state, summary := "failed", "Diff scan failed."
		if panicValue != nil {
			summary = fmt.Sprintf("Diff scan failed: internal panic (%v)", panicValue)
			log.Printf("diff scan %s panic: %v", scan.ID, panicValue)
		} else if ctx.Err() != nil {
			state, summary = "cancelled", "Cancelled by user."
		}
		s.finishDiffAbnormal(scan.ID, baseScanID, state, summary)
	}()
	// Deferred cleanup is registered after the abnormal-completion handler so
	// it runs first (defers run LIFO): a terminal scan state must never be
	// observable while the scan's materialization root still exists. The
	// success path cleans up explicitly before writing its terminal state for
	// the same reason.
	defer func() {
		if tempRoot != "" {
			if err := os.RemoveAll(tempRoot); err != nil {
				log.Printf("diff scan %s: could not remove temporary root %s: %v", scan.ID, tempRoot, err)
			}
		}
	}()

	if ctx.Err() != nil {
		return
	}
	if err := s.prepareDiffRequest(ctx, scan.ID, &req); err != nil {
		log.Printf("diff scan %s prepare callback failed: %v", scan.ID, err)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if err := s.db.UpdateDiffScanProfile(context.Background(), scan.ID, req.Profile); err != nil {
		log.Printf("diff scan %s could not persist effective profile: %v", scan.ID, err)
		return
	}
	if scan.DiffKey == "" && req.DiffKey != "" {
		if err := s.db.UpdateDiffScanKey(context.Background(), scan.ID, req.DiffKey); err != nil {
			log.Printf("diff scan %s could not persist derived diff key: %v", scan.ID, err)
			return
		}
		scan.DiffKey = req.DiffKey
	}
	if err := s.setState(scan.ID, "preparing", ""); err != nil {
		return
	}
	s.emit(scan.ID, "scan.started", map[string]any{"state": "preparing"})

	root, err := s.diffTempRoot(scan.ID)
	if err != nil {
		log.Printf("diff scan %s temporary root rejected: %v", scan.ID, err)
		return
	}
	tempRoot = root
	prepared, err := s.prepareDiff(ctx, scan, work, req, tempRoot, &baseScanID)
	if err != nil {
		log.Printf("diff scan %s prepare failed: %v", scan.ID, err)
		return
	}
	if ctx.Err() != nil {
		return
	}

	if err := s.setState(baseScanID, "running", ""); err != nil {
		return
	}
	if err := s.setState(scan.ID, "running", ""); err != nil {
		return
	}
	baseExecution := s.executePolicy(ctx, prepared.baseScan, prepared.basePolicy)
	if baseExecution.cancelled || baseExecution.panicValue != "" || baseExecution.err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	headExecution := s.executePolicy(ctx, prepared.headScan, prepared.headPolicy)
	if headExecution.cancelled || headExecution.panicValue != "" || headExecution.err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}

	if err := s.saveDiffSuppressionFindings(ctx, prepared); err != nil {
		log.Printf("diff scan %s suppression policy failed: %v", scan.ID, err)
		return
	}
	baseFindings, err := s.db.Findings(ctx, prepared.base.scan.ID)
	if err != nil {
		return
	}
	headFindings, err := s.db.Findings(ctx, scan.ID)
	if err != nil {
		return
	}
	if ctx.Err() != nil {
		return
	}

	coverage := diffclassify.Coverage{
		Base: diffCoverage(baseExecution, prepared.baseMaterialize),
		Head: diffCoverage(headExecution, prepared.headMaterialize),
	}
	reader := newDiffLineReader(prepared.base.root, prepared.head.root)
	evidence := diffclassify.NewLineEvidence(prepared.hunks, reader.read)
	classified := diffclassify.Classify(headFindings, baseFindings, diffChangeMap(prepared.changes), evidence, coverage, prepared.manifestsChanged)
	introduced := make([]analyzers.Finding, 0)
	for i, item := range classified.Head {
		if item.Class == diffclassify.DiffClassIntroduced && i < len(headFindings) {
			introduced = append(introduced, headFindings[i])
		}
	}
	gate := EvaluateGate(introduced, configuredDiffGate(req.Gate))
	verdict := classified.Verdict(gate.Failed)

	summaryJSON, err := diffSummaryJSON(classified, coverage, prepared, verdict)
	if err != nil {
		return
	}
	if err := s.db.PersistDiffResult(ctx, database.DiffScanResultInput{
		ScanID:          scan.ID,
		BaseScanID:      prepared.base.scan.ID,
		HeadSHA:         prepared.headSHA,
		HeadSource:      prepared.headSourceKind,
		BaseSHA:         prepared.baseSHA,
		DiffSource:      req.DiffSource,
		DiffVerdict:     string(verdict),
		DiffSummaryJSON: summaryJSON,
		PRMeta:          prepared.prMeta,
		Head:            diffClassUpdates(classified.Head, headFindings),
		Base:            diffClassUpdates(classified.Base, baseFindings),
	}); err != nil {
		log.Printf("diff scan %s persist result failed: %v", scan.ID, err)
		return
	}
	if ctx.Err() != nil {
		return
	}

	// Everything that reads the materialized roots is done; remove them before
	// any terminal state becomes observable so completion implies cleanup.
	if tempRoot != "" {
		if err := os.RemoveAll(tempRoot); err != nil {
			log.Printf("diff scan %s: could not remove temporary root %s: %v", scan.ID, tempRoot, err)
		}
		tempRoot = ""
	}

	baseState := diffExecutionState(baseExecution)
	diffState := combinedDiffExecutionState(baseExecution, headExecution)
	keep := config.MaxScansPerWorkspace()
	s.retentionMu.Lock()
	defer s.retentionMu.Unlock()
	if keep > 0 && req.DiffSource == "pr" {
		s.cleanIncomingDiffScanRefs(scan)
	}
	if _, err := s.completeDiffRow(prepared.base.scan.ID, baseState); err != nil {
		log.Printf("diff base scan %s finalization failed: %v", prepared.base.scan.ID, err)
		return
	}
	durableDiffState, err := s.completeDiffRow(scan.ID, diffState)
	if err != nil {
		log.Printf("diff scan %s finalization failed: %v", scan.ID, err)
		return
	}
	if keep > 0 {
		if err := s.pruneOldScansLocked(scan.WorkspaceID, keep); err != nil {
			log.Printf("diff scan %s retention failed: %v", scan.ID, err)
		}
	}
	s.emit(scan.ID, "scan.completed", map[string]any{"state": durableDiffState, "diff_verdict": string(verdict)})
	completed = true
}

func (s *Service) finishDiffAbnormal(scanID, baseScanID, state, summary string) {
	var finalizeErr error
	if baseScanID != "" {
		if err := s.db.FinalizeDiffScanIfActive(context.Background(), baseScanID, state, summary); err != nil {
			log.Printf("diff base scan %s abnormal finalization failed: %v", baseScanID, err)
			finalizeErr = err
		}
	}
	if err := s.db.FinalizeDiffScanIfActive(context.Background(), scanID, state, summary); err != nil {
		log.Printf("diff scan %s abnormal finalization failed: %v", scanID, err)
		finalizeErr = errors.Join(finalizeErr, err)
	}

	durableState := ""
	stored, readErr := s.db.Scan(context.Background(), scanID)
	switch {
	case readErr == nil && terminalScanState(stored.State):
		durableState = stored.State
	case readErr == nil:
		readErr = fmt.Errorf("diff scan remains in non-terminal state %q", stored.State)
	}

	data := map[string]any{}
	if durableState != "" {
		data["state"] = durableState
	}
	if err := errors.Join(finalizeErr, readErr); err != nil {
		data["error"] = err.Error()
	}
	eventType := "scan.completed"
	if durableState == "cancelled" || (durableState == "" && state == "cancelled") {
		eventType = "scan.cancelled"
	}
	s.emit(scanID, eventType, data)
}

func terminalScanState(state string) bool {
	switch state {
	case "completed", "completed_with_warnings", "failed", "cancelled", "interrupted":
		return true
	default:
		return false
	}
}

// completeDiffRow writes the intended successful terminal state and verifies
// the row that is actually durable. If the ordered completion write fails,
// the row is failed as a fallback and an error is returned so the diff scan
// never emits a successful event backed only by a fallback or missing write.
func (s *Service) completeDiffRow(scanID, state string) (string, error) {
	var completeErr error
	if err := s.db.CompleteScan(context.Background(), scanID, state, ""); err != nil {
		completeErr = err
		if fallbackErr := s.db.FinalizeDiffScanIfActive(context.Background(), scanID, "failed", err.Error()); fallbackErr != nil {
			return "", fmt.Errorf("complete diff row as %s: %v; fallback finalization: %w", state, err, fallbackErr)
		}
	}
	stored, err := s.db.Scan(context.Background(), scanID)
	if err != nil {
		if completeErr != nil {
			return "", fmt.Errorf("complete diff row as %s: %v; read terminal state: %w", state, completeErr, err)
		}
		return "", fmt.Errorf("read finalized diff row: %w", err)
	}
	if !terminalScanState(stored.State) {
		return "", fmt.Errorf("diff row remains in non-terminal state %q", stored.State)
	}
	if completeErr != nil {
		return stored.State, fmt.Errorf("complete diff row as %s: %w", state, completeErr)
	}
	if stored.State != state {
		return stored.State, fmt.Errorf("diff row finalized as %q, want %q", stored.State, state)
	}
	return stored.State, nil
}

type preparedDiff struct {
	tempRoot         string
	base             diffSidePrepared
	head             diffSidePrepared
	baseScan         core.Scan
	baseWork         core.Workspace
	baseFiles        []core.FileEntry
	basePolicy       ScanPolicy
	baseDeselect     func(string) bool
	baseMaterialize  gitx.MaterializeResult
	headScan         core.Scan
	headWork         core.Workspace
	headFiles        []core.FileEntry
	headPolicy       ScanPolicy
	headDeselect     func(string) bool
	headMaterialize  gitx.MaterializeResult
	hunks            []gitx.FileHunks
	baseSHA          string
	headSHA          string
	headSourceKind   string
	prMeta           *core.PRScanMeta
	changes          []gitx.FileChange
	manifestsChanged bool
}

// writeDiffIndexContent writes the committing index under the scan-owned
// temporary root with a server-chosen name. The root is reset beforehand and
// the file is exclusive, so neither the client nor repository content can
// direct the write through a pre-existing symlink.
func writeDiffIndexContent(tempRoot string, content []byte) (string, error) {
	if len(content) == 0 {
		return "", fmt.Errorf("index content is empty")
	}
	if err := os.MkdirAll(tempRoot, 0o700); err != nil {
		return "", err
	}
	indexPath := filepath.Join(tempRoot, "index")
	file, err := os.OpenFile(indexPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	written, writeErr := file.Write(content)
	if writeErr == nil && written != len(content) {
		writeErr = fmt.Errorf("short index write: wrote %d of %d bytes", written, len(content))
	}
	closeErr := file.Close()
	if writeErr != nil {
		_ = os.Remove(indexPath)
		return "", writeErr
	}
	if closeErr != nil {
		_ = os.Remove(indexPath)
		return "", closeErr
	}
	return indexPath, nil
}

func (s *Service) prepareDiff(ctx context.Context, scan core.Scan, work core.Workspace, req DiffRequest, tempRoot string, baseScanID *string) (*preparedDiff, error) {
	baseTip, err := gitx.RevParse(ctx, req.Repo, req.Base)
	if err != nil {
		return nil, fmt.Errorf("resolve diff base: %w", err)
	}
	headSHA := ""
	headSource := req.Head
	mergeBaseHead := ""
	headSourceKind := gitx.SourceWorktree
	if headSource == gitx.SourceIndex {
		headSourceKind = gitx.SourceIndex
	} else if headSource != gitx.SourceWorktree {
		headSourceKind = "ref"
	}
	if headSource != gitx.SourceIndex && headSource != gitx.SourceWorktree {
		headSHA, err = gitx.RevParse(ctx, req.Repo, headSource)
		if err != nil {
			return nil, fmt.Errorf("resolve diff head: %w", err)
		}
		headSource = headSHA
		mergeBaseHead = headSHA
	} else if req.UseMergeBase {
		headSHA, err = gitx.RevParse(ctx, req.Repo, "HEAD")
		if err != nil {
			return nil, fmt.Errorf("resolve diff head: %w", err)
		}
		mergeBaseHead = headSHA
	}
	baseSHA := baseTip
	if req.UseMergeBase {
		if baseTip == gitx.EmptyTree || mergeBaseHead == gitx.EmptyTree {
			baseSHA = gitx.EmptyTree
		} else {
			mergeBase, mergeErr := gitx.MergeBase(ctx, req.Repo, baseTip, mergeBaseHead)
			if mergeErr != nil {
				return nil, fmt.Errorf("compute diff merge-base: %w", mergeErr)
			}
			if mergeBase == "" {
				return nil, fmt.Errorf("compute diff merge-base: empty result")
			}
			baseSHA = mergeBase
		}
	}

	if err := os.RemoveAll(tempRoot); err != nil {
		return nil, fmt.Errorf("reset diff temporary root: %w", err)
	}
	if req.IndexContent != nil {
		indexPath, err := writeDiffIndexContent(tempRoot, req.IndexContent)
		if err != nil {
			return nil, fmt.Errorf("write diff index override: %w", err)
		}
		ctx = gitx.WithIndexFile(ctx, indexPath)
	}
	changes, err := gitx.ChangedFiles(ctx, req.Repo, baseSHA, headSource)
	if err != nil {
		return nil, fmt.Errorf("list changed files: %w", err)
	}
	baseRoot := filepath.Join(tempRoot, "base")
	headRoot := filepath.Join(tempRoot, "head")
	if err := os.MkdirAll(baseRoot, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(headRoot, 0o700); err != nil {
		return nil, err
	}

	basePaths, headPaths := changedMaterializePaths(changes)
	if req.Profile == analyzers.ProfileDeep {
		baseInputs, headInputs := unchangedDependencyInputs(ctx, req.Repo, baseSHA, headSource, changes)
		basePaths = appendUniquePaths(basePaths, baseInputs)
		headPaths = appendUniquePaths(headPaths, headInputs)
	}
	baseMaterialize, err := gitx.Materialize(ctx, req.Repo, baseSHA, basePaths, baseRoot, gitx.MaterializeOptions{})
	if err != nil {
		return nil, fmt.Errorf("materialize diff base: %w", err)
	}
	headMaterialize, err := gitx.Materialize(ctx, req.Repo, headSource, headPaths, headRoot, gitx.MaterializeOptions{Untrusted: req.Untrusted})
	if err != nil {
		return nil, fmt.Errorf("materialize diff head: %w", err)
	}
	hunks, err := materializedHunks(ctx, baseRoot, headRoot, changes, baseMaterialize, headMaterialize)
	if err != nil {
		return nil, fmt.Errorf("compute diff hunks: %w", err)
	}

	excludes, err := s.workspaceExcludePatterns(ctx, work.ID)
	if err != nil {
		return nil, err
	}
	makePolicy := func(root, kind string) ScanPolicy {
		return ScanPolicy{Kind: kind, ForceUntrusted: req.Untrusted, RootOverride: root, IgnoreRules: req.IgnoreRules, AllowEmpty: true, ExcludeAnalyzers: []string{"license-scan", "duplication", "structure", "dast-probe"}}
	}
	basePolicy := makePolicy(baseRoot, core.ScanKindDiffBase)
	headPolicy := makePolicy(headRoot, core.ScanKindDiff)
	basePrep, err := s.preparePolicyInputs(ctx, work, req.Profile, excludes, basePolicy)
	if err != nil {
		return nil, fmt.Errorf("prepare diff base input: %w", err)
	}
	baseScan, err := s.db.CreateScanWithFiles(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiffBase, Profile: req.Profile, State: "queued", CandidateFileCount: basePrep.candidateCount, SelectedFileCount: basePrep.snapshot.SelectedFileCount, Snapshot: basePrep.snapshot}, basePrep.files)
	if err != nil {
		return nil, err
	}
	*baseScanID = baseScan.ID

	headPrep, err := s.preparePolicyInputs(ctx, work, req.Profile, excludes, headPolicy)
	if err != nil {
		return nil, fmt.Errorf("prepare diff head input: %w", err)
	}
	if err := s.db.UpdateScanPreparation(ctx, scan.ID, req.Profile, headPrep.candidateCount, headPrep.snapshot.SelectedFileCount, headPrep.snapshot, headPrep.files); err != nil {
		return nil, err
	}
	headScan, err := s.db.Scan(ctx, scan.ID)
	if err != nil {
		return nil, err
	}
	prMeta := req.PRMeta

	return &preparedDiff{
		tempRoot: tempRoot,
		base:     diffSidePrepared{root: baseRoot, scan: baseScan, files: basePrep.files, deselect: basePrep.deselect, policy: basePolicy, materialize: baseMaterialize},
		head:     diffSidePrepared{root: headRoot, scan: headScan, files: headPrep.files, deselect: headPrep.deselect, policy: headPolicy, materialize: headMaterialize},

		baseScan: baseScan, baseWork: basePrep.work, baseFiles: basePrep.files, basePolicy: basePolicy, baseDeselect: basePrep.deselect, baseMaterialize: baseMaterialize,
		headScan: headScan, headWork: headPrep.work, headFiles: headPrep.files, headPolicy: headPolicy, headDeselect: headPrep.deselect, headMaterialize: headMaterialize,
		hunks: hunks, baseSHA: baseSHA, headSHA: headSHA, headSourceKind: headSourceKind, prMeta: prMeta, changes: changes, manifestsChanged: diffManifestsChanged(changes),
	}, nil
}

func (s *Service) workspaceExcludePatterns(ctx context.Context, workspaceID string) ([]string, error) {
	rules, err := s.db.Rules(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	patterns := make([]string, 0)
	for _, rule := range rules {
		if rule.RuleType == "exclude" && rule.Enabled {
			patterns = append(patterns, rule.Pattern)
		}
	}
	return patterns, nil
}

func changedMaterializePaths(changes []gitx.FileChange) (basePaths, headPaths []string) {
	baseSeen := map[string]bool{}
	headSeen := map[string]bool{}
	for _, change := range changes {
		if change.BasePath != "" && !baseSeen[change.BasePath] {
			baseSeen[change.BasePath] = true
			basePaths = append(basePaths, change.BasePath)
		}
		if change.HeadPath != "" && !headSeen[change.HeadPath] {
			headSeen[change.HeadPath] = true
			headPaths = append(headPaths, change.HeadPath)
		}
	}
	return basePaths, headPaths
}

func unchangedDependencyInputs(ctx context.Context, repo, baseSHA, headSource string, changes []gitx.FileChange) (baseInputs, headInputs []string) {
	dirs := map[string]bool{}
	alreadyBase := map[string]bool{}
	alreadyHead := map[string]bool{}
	for _, change := range changes {
		for _, relPath := range []string{change.BasePath, change.HeadPath} {
			if relPath == "" || !discovery.IsDependencyInput(path.Base(relPath)) {
				continue
			}
			dirs[path.Dir(relPath)] = true
		}
		if change.BasePath != "" {
			alreadyBase[change.BasePath] = true
		}
		if change.HeadPath != "" {
			alreadyHead[change.HeadPath] = true
		}
	}
	if len(dirs) == 0 {
		return nil, nil
	}
	scoped := func(all []string, already map[string]bool) []string {
		out := make([]string, 0)
		for _, relPath := range all {
			if already[relPath] || !discovery.IsDependencyInput(path.Base(relPath)) || !dirs[path.Dir(relPath)] {
				continue
			}
			out = append(out, relPath)
		}
		return out
	}
	if all, err := gitx.ListFiles(ctx, repo, baseSHA); err == nil {
		baseInputs = scoped(all, alreadyBase)
	}
	if all, err := gitx.ListFiles(ctx, repo, headSource); err == nil {
		headInputs = scoped(all, alreadyHead)
	}
	return baseInputs, headInputs
}

func appendUniquePaths(paths, additions []string) []string {
	seen := make(map[string]bool, len(paths)+len(additions))
	for _, relPath := range paths {
		seen[relPath] = true
	}
	for _, relPath := range additions {
		if !seen[relPath] {
			seen[relPath] = true
			paths = append(paths, relPath)
		}
	}
	sort.Strings(paths)
	return paths
}

func materializedHunks(ctx context.Context, baseRoot, headRoot string, changes []gitx.FileChange, baseResult, headResult gitx.MaterializeResult) ([]gitx.FileHunks, error) {
	baseWritten := writtenPathSet(baseResult)
	headWritten := writtenPathSet(headResult)
	pairs := make([]gitx.FilePair, 0, len(changes))
	preHunks := make([]gitx.FileHunks, 0)
	for _, change := range changes {
		pair := gitx.FilePair{BasePath: change.BasePath, HeadPath: change.HeadPath}
		baseOK := pair.BasePath == "" || baseWritten[pair.BasePath]
		headOK := pair.HeadPath == "" || headWritten[pair.HeadPath]
		if !baseOK || !headOK {
			preHunks = append(preHunks, gitx.FileHunks{BasePath: change.BasePath, HeadPath: change.HeadPath, FullyTouched: true})
			continue
		}
		pairs = append(pairs, pair)
	}
	gitHunks, err := gitx.Hunks(ctx, baseRoot, headRoot, pairs)
	if err != nil {
		return nil, err
	}
	out := make([]gitx.FileHunks, 0, len(gitHunks)+len(preHunks))
	for _, hunk := range gitHunks {
		out = append(out, hunk)
	}
	out = append(out, preHunks...)
	return out, nil
}

func writtenPathSet(result gitx.MaterializeResult) map[string]bool {
	out := make(map[string]bool, len(result.Written))
	for _, relPath := range result.Written {
		out[relPath] = true
	}
	return out
}

func diffCoverage(execution policyExecution, materialized gitx.MaterializeResult) diffclassify.SideCoverage {
	coverage := diffclassify.SideCoverage{Analyzers: make([]diffclassify.AnalyzerCoverage, 0, len(execution.coverage))}
	for _, item := range execution.coverage {
		coverage.Analyzers = append(coverage.Analyzers, diffclassify.AnalyzerCoverage{
			AnalyzerID:       item.AnalyzerID,
			Applicable:       item.Applicable && !item.Excluded,
			Outcome:          item.Outcome,
			EvaluatedPaths:   append([]string(nil), item.EvaluatedPaths...),
			UnevaluatedPaths: append([]string(nil), item.UnevaluatedPaths...),
		})
	}
	for _, item := range materialized.Uncovered {
		coverage.Uncovered = append(coverage.Uncovered, item)
	}
	return coverage
}

type diffLineReader struct {
	baseRoot string
	headRoot string
	cache    map[string][]string
	missing  map[string]bool
}

func newDiffLineReader(baseRoot, headRoot string) *diffLineReader {
	return &diffLineReader{baseRoot: baseRoot, headRoot: headRoot, cache: map[string][]string{}, missing: map[string]bool{}}
}

func (r *diffLineReader) Lines(side, relPath string, maxLines int) []string {
	if maxLines <= 0 || relPath == "" || filepath.IsAbs(relPath) {
		return nil
	}
	clean := filepath.Clean(filepath.FromSlash(relPath))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return nil
	}
	root := r.headRoot
	if side == "base" {
		root = r.baseRoot
	}
	key := side + "\x00" + clean
	if r.missing[key] {
		return nil
	}
	lines, ok := r.cache[key]
	if !ok {
		data, err := os.ReadFile(filepath.Join(root, clean))
		if err != nil {
			r.missing[key] = true
			return nil
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		lines = strings.Split(strings.TrimSuffix(text, "\n"), "\n")
		r.cache[key] = lines
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return append([]string(nil), lines...)
}

func (r *diffLineReader) read(side diffclassify.DiffSide, relPath string, line int) (string, bool) {
	if line < 1 {
		return "", false
	}
	lines := r.Lines(string(side), relPath, line)
	if len(lines) < line {
		return "", false
	}
	return lines[line-1], true
}

func diffChangeMap(changes []gitx.FileChange) map[string]gitx.FileChange {
	out := make(map[string]gitx.FileChange, len(changes))
	for _, change := range changes {
		key := change.HeadPath
		if key == "" {
			key = change.BasePath
		}
		out[key] = change
	}
	return out
}

func diffManifestsChanged(changes []gitx.FileChange) bool {
	for _, change := range changes {
		for _, relPath := range []string{change.BasePath, change.HeadPath} {
			if relPath != "" && discovery.IsDependencyInput(path.Base(relPath)) {
				return true
			}
		}
	}
	return false
}

func diffClassUpdates(classified []diffclassify.ClassifiedFinding, findings []analyzers.Finding) []database.DiffFindingClassUpdate {
	out := make([]database.DiffFindingClassUpdate, 0, len(classified))
	for i, item := range classified {
		if i >= len(findings) {
			break
		}
		out = append(out, database.DiffFindingClassUpdate{FindingID: findings[i].ID, DiffClass: string(item.Class), MatchedBaseFingerprint: item.MatchedBaseFingerprint})
	}
	return out
}

func diffGateConfig() GateConfig {
	failOn, err := ParseSeveritySpec("high+")
	if err != nil {
		panic(err)
	}
	return GateConfig{FailOn: failOn}
}

// DefaultDiffGateConfig is the shared diff-scan blocking rule: high and
// critical Introduced findings block unless the caller configured another rule.
func DefaultDiffGateConfig() GateConfig { return diffGateConfig() }

func configuredDiffGate(gate GateConfig) GateConfig {
	if !gate.Enabled() {
		return diffGateConfig()
	}
	return gate
}

func diffExecutionState(execution policyExecution) string {
	succeeded, failed, warned := 0, 0, 0
	if execution.counters != nil {
		succeeded, failed, warned = execution.counters.snapshot()
	}
	return diffExecutionStateFromCounts(succeeded, failed, warned)
}

func diffExecutionStateFromCounts(succeeded, failed, warned int) string {
	if failed > 0 && succeeded == 0 {
		return "failed"
	}
	if failed > 0 || warned > 0 {
		return "completed_with_warnings"
	}
	return "completed"
}

func combinedDiffExecutionState(base, head policyExecution) string {
	baseSucceeded, baseFailed, baseWarned := 0, 0, 0
	if base.counters != nil {
		baseSucceeded, baseFailed, baseWarned = base.counters.snapshot()
	}
	headSucceeded, headFailed, headWarned := 0, 0, 0
	if head.counters != nil {
		headSucceeded, headFailed, headWarned = head.counters.snapshot()
	}
	return diffExecutionStateFromCounts(baseSucceeded+headSucceeded, baseFailed+headFailed, baseWarned+headWarned)
}

func diffSummaryJSON(classified diffclassify.DiffResult, coverage diffclassify.Coverage, prepared *preparedDiff, verdict diffclassify.DiffVerdict) (string, error) {
	summary := map[string]any{
		"verdict":    verdict,
		"counts":     classified.Counts,
		"coverage":   coverage,
		"incomplete": classified.Incomplete,
		"omitted":    map[string]any{"base": prepared.baseMaterialize.Omitted, "head": prepared.headMaterialize.Omitted},
	}
	data, err := json.Marshal(summary)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s *Service) saveDiffSuppressionFindings(ctx context.Context, prepared *preparedDiff) error {
	if !prepared.headPolicy.ForceUntrusted {
		return nil
	}
	touchedByPath := make(map[string]map[int]bool)
	for _, fileHunks := range prepared.hunks {
		if fileHunks.HeadPath == "" {
			continue
		}
		touched := touchedByPath[fileHunks.HeadPath]
		if touched == nil {
			touched = map[int]bool{}
			touchedByPath[fileHunks.HeadPath] = touched
		}
		for _, hunk := range fileHunks.Hunks {
			startLine := hunk.HeadStart
			if startLine < 1 {
				startLine = 1
			}
			count := hunk.HeadCount
			if count == 0 {
				count = 1
			}
			for line := startLine; line < startLine+count; line++ {
				touched[line] = true
			}
		}
	}
	paths := make([]string, 0, len(touchedByPath))
	for relPath := range touchedByPath {
		paths = append(paths, relPath)
	}
	sort.Strings(paths)
	findings := make([]analyzers.Finding, 0)
	for _, relPath := range paths {
		data, err := os.ReadFile(filepath.Join(prepared.head.root, filepath.FromSlash(relPath)))
		if err != nil {
			continue
		}
		touched := touchedByPath[relPath]
		if len(touched) == 0 {
			lineCount := 1
			for _, b := range data {
				if b == 10 {
					lineCount++
				}
			}
			for line := 1; line <= lineCount; line++ {
				touched[line] = true
			}
		}
		findings = append(findings, analyzers.ScanInlineSuppressions(relPath, data, touched, analyzers.UntrustedInlineSuppressionMarkers)...)
	}
	started := time.Now().UTC()
	run := database.AnalyzerRunInput{AnalyzerID: analyzers.UntrustedPolicyAnalyzerID, Version: "1", State: "succeeded", StartedAt: started, FinishedAt: time.Now().UTC()}
	_, err := s.db.SaveAnalyzerResult(ctx, prepared.head.scan.ID, run, findings, nil)
	return err
}
