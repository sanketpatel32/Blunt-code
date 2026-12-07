package scans

// This file holds the analyzer execution core shared by both scheduling
// models: the per-analyzer pipeline (executeAnalyzer) and the two drivers
// that schedule it - the historical sequential loop (the default) and the
// bounded parallel runner behind ScanOptions.Jobs.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/cleaner"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/tools"
)

// ScanOptions tunes the execution of a single scan. The zero value keeps the
// historical behavior for every option.
type ScanOptions struct {
	// Jobs bounds how many analyzer runs may execute concurrently. Values
	// below 1 keep the default execution model (analyzers run one after
	// another in registry order); a value of N >= 1 runs at most N analyzers
	// at once. Every analyzer still runs exactly once - only the scheduling
	// changes, and events, persistence, and cancellation semantics stay the
	// same.
	Jobs int
	// Incremental reuses the previous completed scan's findings for files
	// whose content is unchanged and runs the analyzers only on changed or
	// added files. Reuse is refused (and the scan silently degrades to a full
	// run) when there is no previous completed scan, when it recorded no file
	// hashes, or when the analyzer identity (ids, versions, profile, Blunt
	// Code build) changed. Totals, suppression, and comparison semantics are
	// identical to a full scan.
	Incremental bool
	// TargetURL is the live endpoint the pentest profile's dast-probe
	// analyzer probes. Empty keeps the scan static-only. Validate it with
	// NormalizeScanTarget before starting the scan.
	TargetURL string
}

// analyzerOutcome classifies how one analyzer execution ended.
type analyzerOutcome int

const (
	analyzerSucceeded analyzerOutcome = iota
	analyzerFailed
	analyzerSkipped
	// analyzerAborted means the scan context was cancelled during or right
	// after the analyzer ran: the run result must not be persisted and the
	// coordinator has to finish the scan as cancelled.
	analyzerAborted
)

// scanCounters aggregates per-scan analyzer outcomes. Sequential scans mutate
// it from a single goroutine, bounded scans from many, so the counters stay
// atomic and the succeeded-analyzer set is mutex-guarded.
type scanCounters struct {
	successful   atomic.Int64
	failed       atomic.Int64
	warned       atomic.Int64
	mu           sync.Mutex
	succeededIDs map[string]bool
	unevaluated  map[string][]string
	ignored      map[string][]string
}

// NotInstalledDetail is the analyzer error recorded when a tool is missing and
// cannot be set up automatically. The UI matches it to group missing tools.
const NotInstalledDetail = "Not installed on this computer. Set it up from Tools."

func newScanCounters() *scanCounters {
	return &scanCounters{succeededIDs: map[string]bool{}, unevaluated: map[string][]string{}, ignored: map[string][]string{}}
}

func (c *scanCounters) markSucceeded(analyzerID string) {
	c.successful.Add(1)
	c.mu.Lock()
	c.succeededIDs[analyzerID] = true
	c.mu.Unlock()
}
func (c *scanCounters) markFailed() { c.failed.Add(1) }

// recordUnevaluated stores analyzer inputs whose results could not be
// evaluated. executePolicy subtracts them from evaluated coverage; the
// scan-level warning count continues to describe the degradation.
func (c *scanCounters) recordUnevaluated(analyzerID string, paths []string) {
	if len(paths) == 0 {
		return
	}
	c.mu.Lock()
	c.unevaluated[analyzerID] = append(c.unevaluated[analyzerID], paths...)
	c.mu.Unlock()
}

func (c *scanCounters) unevaluatedPaths(analyzerID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.unevaluated[analyzerID]...)
}

func (c *scanCounters) recordIgnored(analyzerID string, paths []string) {
	if len(paths) == 0 {
		return
	}
	c.mu.Lock()
	c.ignored[analyzerID] = append(c.ignored[analyzerID], paths...)
	c.mu.Unlock()
}

func (c *scanCounters) ignoredPaths(analyzerID string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.ignored[analyzerID]...)
}

// markWarned records a run that completed with degraded coverage (unparseable
// output batches). The scan must end completed_with_warnings — zero findings
// from a warned run is an observation about incomplete inputs, not a clean
// bill of health.
func (c *scanCounters) markWarned() { c.warned.Add(1) }

// succeeded reports whether the analyzer completed a successful run in this
// scan. Incremental reuse consults it to distinguish "skipped because nothing
// changed" from "ran and failed".
func (c *scanCounters) succeeded(analyzerID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.succeededIDs[analyzerID]
}

func (c *scanCounters) snapshot() (successful, failed, warned int) {
	return int(c.successful.Load()), int(c.failed.Load()), int(c.warned.Load())
}

// severityCounts buckets a normalized findings slice by severity for the
// analyzer.completed event, so live progress pages can show real per-severity
// totals before the scan's final summary lands. Keys are the canonical
// severity strings; an empty slice yields an empty map, not nil, so the JSON
// payload always decodes as an object.
func severityCounts(findings []analyzers.Finding) map[string]int {
	counts := make(map[string]int, 5)
	for i := range findings {
		counts[string(findings[i].Severity)]++
	}
	return counts
}

// scanDependencyInputs surfaces the discovery-tracked dependency manifests
// (workspace-relative) from the scan snapshot; nil-safe for scans whose
// snapshot predates the field.
func scanTargetURL(scan core.Scan) string {
	if scan.Snapshot == nil {
		return ""
	}
	return scan.Snapshot.TargetURL
}

func scanDependencyInputs(scan core.Scan) []string {
	if scan.Snapshot == nil {
		return nil
	}
	return scan.Snapshot.DependencyInputs
}

// scanRouting carries the two file views an incremental scan produces: the
// changed-file subset that file-scope analyzers re-analyze, and the full
// selection. A full scan has both views identical. Workspace-scope analyzers
// (directory walkers, managed-server project scans) always rescan the whole
// tree, so once anything changed they get the full selection — handing them
// the subset would only misreport their inputs, and their fresh output is
// authoritative for the entire workspace either way.
type scanRouting struct {
	files       map[analyzers.Language][]string
	full        map[analyzers.Language][]string
	incremental bool
	anyChange   bool
}

// fullRouting is the routing of a non-incremental scan.
func fullRouting(filesByLanguage map[analyzers.Language][]string) scanRouting {
	return scanRouting{files: filesByLanguage, full: filesByLanguage}
}

// forAnalyzer picks the file view one adapter should receive.
func (r scanRouting) forAnalyzer(analyzerID string) map[analyzers.Language][]string {
	if r.incremental && r.anyChange && analyzers.ReusesWorkspaceScope(analyzerID) {
		return r.full
	}
	return r.files
}

// executeAnalyzer runs the full pipeline for one adapter: language gating,
// profile filtering, tool readiness (with managed installation), planning,
// execution, normalization, persistence, and events. It is the exact body the
// sequential loop historically ran inline, extracted so the bounded driver can
// share it; the loop's continue/return statements became outcome returns.
func (s *Service) executeAnalyzer(ctx context.Context, scan core.Scan, work core.Workspace, languages []analyzers.Language, routing scanRouting, adapter analyzers.Analyzer, counters *scanCounters, deselect func(string) bool) analyzerOutcome {
	// Each adapter is handed only the selected files whose language it
	// supports. Gating on the workspace language list alone was not
	// enough: a mixed-language workspace used to pass every file to
	// every analyzer, so ruff received minified JavaScript and failed
	// parsing it as Python.
	adapterFiles := filesForLanguages(routing.forAnalyzer(adapter.ID()), adapter.SupportedLanguages()...)
	targetURL := scanTargetURL(scan)
	if analyzers.RequiresTarget(adapter.ID()) {
		// Target-driven analyzers (the DAST probe) read a live endpoint, not
		// files: the file gate does not apply, the target does.
		if !analyzers.ProfileAllows(scan.Profile, adapter.ID()) {
			return analyzerSkipped
		}
		if targetURL == "" {
			s.emit(scan.ID, "analyzer.skipped", map[string]any{"analyzer_id": adapter.ID(), "reason": "No target URL given: dynamic probing runs only when a pentest scan names one (--target / target_url)."})
			return analyzerSkipped
		}
	} else if len(adapterFiles) == 0 {
		// Dependency-driven adapters (osv, trivy) key off dependency inputs,
		// not source languages: a workspace whose only dependency signal is a
		// lockfile has no language-routable file at all (lockfiles are
		// smart-skipped as artifacts), and skipping here would hide dependency
		// coverage from exactly the workspaces that need it.
		var dependencyInputs []string
		if scan.Snapshot != nil {
			dependencyInputs = scan.Snapshot.DependencyInputs
		}
		if !analyzers.TakesDependencyInputs(adapter.ID()) || len(dependencyInputs) == 0 {
			return analyzerSkipped
		}
	}
	// Profile tiers:
	//   quick    - ruff and biome only: a fast language-specific pass that
	//              skips semgrep and sonarqube entirely.
	//   standard - every code analyzer with its default rules, including
	//              ruff's built-in default rule set (E4, E7, E9, F);
	//              deep-only analyzers (osv-dependencies, later trivy and
	//              checkov) are recorded as skipped.
	//   pentest  - everything deep runs, plus dast-probe against the scan's
	//              target URL when one is given (skipped otherwise).
	//   deep     - every analyzer, with ruff's rule selection widened via
	//              --select for a broader correctness and maintainability
	//              sweep. Biome, semgrep, and sonarqube already run their
	//              full configuration in every non-quick tier, so ruff is
	//              the only analyzer that changes behavior here.
	if !analyzers.ProfileAllows(scan.Profile, adapter.ID()) {
		reason := "Quick profile runs language-specific analyzers only."
		if scan.Profile != analyzers.ProfileQuick {
			reason = fmt.Sprintf("Not part of the %s profile.", profileOrStandard(scan.Profile))
		}
		s.emit(scan.ID, "analyzer.skipped", map[string]any{"analyzer_id": adapter.ID(), "reason": reason})
		return analyzerSkipped
	}
	if scan.Snapshot != nil && scan.Snapshot.Untrusted {
		if reason, excluded := analyzers.UntrustedExclusion(adapter.ID()); excluded {
			s.emit(scan.ID, "analyzer.skipped", map[string]any{"analyzer_id": adapter.ID(), "reason": reason})
			return analyzerSkipped
		}
	}
	started := time.Now()
	s.emit(scan.ID, "analyzer.started", map[string]any{"analyzer_id": adapter.ID(), "name": adapter.DisplayName()})
	if err := s.setState(scan.ID, "running", ""); err != nil {
		counters.markFailed()
		s.emit(scan.ID, "analyzer.failed", map[string]any{"analyzer_id": adapter.ID(), "error": err.Error()})
		return analyzerFailed
	}
	status := adapter.Check(ctx, analyzers.ToolEnvironment{ToolsDir: s.toolsDir})
	if !status.Ready && s.tools != nil && analyzers.InstallableTool(adapter.ID()) {
		// First-run installs can pull close to a gigabyte (SonarQube's bundle
		// alone is ~0.9 GB); an unqualified "Preparing" stage reads as a hang
		// for minutes. Naming the download size sets the right expectation.
		stage := "Preparing " + adapter.DisplayName()
		var downloadBytes int64
		if pending := s.tools.PendingDownloadBytes(adapter.ID()); pending > 0 {
			downloadBytes = pending
			stage += fmt.Sprintf(" (downloading ~%s, first run only)", cleaner.FormatBytes(pending))
		}
		s.emit(scan.ID, "scan.stage", map[string]any{"stage": stage, "download_bytes": downloadBytes})
		if installErr := s.tools.Ensure(ctx, adapter.ID()); installErr == nil {
			status = adapter.Check(ctx, analyzers.ToolEnvironment{ToolsDir: s.toolsDir})
		} else if notInstallable := (*tools.NotInstallableError)(nil); errors.As(installErr, &notInstallable) {
			status.Detail = NotInstalledDetail
		} else {
			status.Detail = installErr.Error()
		}
	}
	if !status.Ready {
		errorText := scrubCredentialText(status.Detail)
		if errorText == "" {
			errorText = "Analyzer is not ready."
		}
		s.recordFailedRun(scan.ID, database.AnalyzerRunInput{AnalyzerID: adapter.ID(), Version: status.Version, State: "failed", StartedAt: started, FinishedAt: time.Now(), Error: errorText})
		counters.markFailed()
		s.emit(scan.ID, "analyzer.failed", map[string]any{"analyzer_id": adapter.ID(), "error": errorText})
		return analyzerFailed
	}
	plan, err := adapter.Plan(ctx, analyzers.ScanRequest{WorkspaceID: work.ID, ScanID: scan.ID, WorkspaceRoot: work.RootPath, Files: adapterFiles, Languages: languages, Profile: scan.Profile, DependencyInputs: scanDependencyInputs(scan), TrustRepoConfig: scan.Snapshot != nil && scan.Snapshot.TrustRepoAnalyzerConfig, Untrusted: scan.Snapshot != nil && scan.Snapshot.Untrusted, TargetURL: targetURL})
	if err != nil {
		errorText := scrubCredentialText(err.Error())
		s.recordFailedRun(scan.ID, database.AnalyzerRunInput{AnalyzerID: adapter.ID(), Version: status.Version, State: "failed", StartedAt: started, FinishedAt: time.Now(), Error: errorText})
		counters.markFailed()
		s.emit(scan.ID, "analyzer.failed", map[string]any{"analyzer_id": adapter.ID(), "error": errorText})
		return analyzerFailed
	}
	timeout := analyzerTimeout(adapter.ID())
	analyzerCtx, analyzerCancel := context.WithTimeout(ctx, timeout)
	result, err := adapter.Run(analyzerCtx, plan, eventEmitter{service: s, scanID: scan.ID})
	timedOut := errors.Is(analyzerCtx.Err(), context.DeadlineExceeded)
	analyzerCancel()
	finished := time.Now()
	s.writeDiagnosticLog(scan.ID, adapter.ID(), result)
	if ctx.Err() != nil {
		return analyzerAborted
	}
	// A run that hit its own deadline was killed mid-output; never hand that
	// fragment to Normalize (it could parse as a clean run with fewer
	// findings and mark the rest "fixed"). Record a plain timeout instead.
	if timedOut {
		err = fmt.Errorf("%s timed out after %s and was stopped; its partial output was discarded", adapter.DisplayName(), timeout)
	}
	if err == nil {
		var findings []analyzers.Finding
		var metrics []analyzers.Metric
		// Normalize gets its own analyzer-class deadline: it is where slow
		// post-run work lives (SonarQube polls its compute engine for up to
		// twenty minutes), and running it on the raw scan context left that
		// wait outside every timeout.
		normalizeCtx, normalizeCancel := context.WithTimeout(ctx, analyzerTimeout(adapter.ID()))
		findings, metrics, err = adapter.Normalize(normalizeCtx, result)
		normalizeCancel()
		// Directory-walking analyzers traverse the workspace root no matter
		// which files they were handed, so their reports can name files the
		// workspace configuration excludes. Enforcement lands here, once for
		// every adapter, instead of trusting each tool's scoping.
		findings = dropDeselectedFindings(findings, deselect)
		// The same walkers also report inside generated artifacts that
		// discovery never selected (style findings on dist bundles, code
		// smells in vendored packages). Those findings are noise about
		// files nobody edits, so they go too — except from secret
		// detectors, where a credential inside shipped output is exactly
		// the leak a scan must surface (see keepsArtifactFindings).
		if !keepsArtifactFindings(adapter.ID()) {
			findings = dropArtifactFindings(findings)
		}
		if err == nil {
			_, err = s.db.SaveAnalyzerResult(context.Background(), scan.ID, database.AnalyzerRunInput{AnalyzerID: adapter.ID(), Version: plan.Version, State: "succeeded", StartedAt: started, FinishedAt: finished, ExitCode: result.ExitCode, WarningCount: len(result.Warnings)}, findings, metrics)
			if err == nil {
				counters.markSucceeded(adapter.ID())
				counters.recordUnevaluated(adapter.ID(), result.UnevaluatedPaths)
				counters.recordIgnored(adapter.ID(), result.IgnoredPaths)
				if len(result.Warnings) > 0 {
					counters.markWarned()
					counters.recordUnevaluated(adapter.ID(), batchParseFailureFiles(plan, result.Warnings))
				}
				event := map[string]any{"analyzer_id": adapter.ID(), "findings": len(findings), "severities": severityCounts(findings)}
				if len(result.Warnings) > 0 {
					event["warnings"] = len(result.Warnings)
					event["warning"] = scrubCredentialText(result.Warnings[0])
				}
				s.emit(scan.ID, "analyzer.completed", event)
				return analyzerSucceeded
			}
		}
	}
	errorText := scrubCredentialText(err.Error())
	s.recordFailedRun(scan.ID, database.AnalyzerRunInput{AnalyzerID: adapter.ID(), Version: plan.Version, State: "failed", StartedAt: started, FinishedAt: finished, ExitCode: result.ExitCode, Error: errorText})
	counters.markFailed()
	s.emit(scan.ID, "analyzer.failed", map[string]any{"analyzer_id": adapter.ID(), "error": errorText})
	return analyzerFailed
}

// runAnalyzersSequential is the historical execution model and stays the
// default: analyzers run one at a time, in registry order, and a cancellation
// observed between runs or right after a run stops the whole scan. It returns
// false when the scan was cancelled; the scan is already marked cancelled, so
// the caller must stop without writing a report.
func (s *Service) runAnalyzersSequential(ctx context.Context, scan core.Scan, work core.Workspace, languages []analyzers.Language, routing scanRouting, adapters []analyzers.Analyzer, counters *scanCounters, deselect func(string) bool) bool {
	for _, adapter := range adapters {
		if ctx.Err() != nil {
			s.finishCancelled(scan.ID)
			return false
		}
		if s.executeAnalyzer(ctx, scan, work, languages, routing, adapter, counters, deselect) == analyzerAborted {
			s.finishCancelled(scan.ID)
			return false
		}
	}
	return true
}

// runAnalyzersBounded runs every registered analyzer with at most jobs runs in
// flight at once. A run waiting for a slot aborts as soon as the scan context
// is cancelled; in-flight runs observe cancellation through their per-analyzer
// contexts and skip persisting their results. The return value is the message
// of a recovered adapter panic (empty when none panicked): the caller fails
// the scan with it, mirroring what run()'s recover does for sequential scans.
func (s *Service) runAnalyzersBounded(ctx context.Context, scan core.Scan, work core.Workspace, languages []analyzers.Language, routing scanRouting, adapters []analyzers.Analyzer, counters *scanCounters, jobs int, deselect func(string) bool) string {
	sem := make(chan struct{}, jobs)
	var wg sync.WaitGroup
	// Every panic is recorded with its analyzer id — a shared atomic.Value
	// silently kept only the LAST panic when two adapters crashed.
	var panicsMu sync.Mutex
	var panics []string
	for _, adapter := range adapters {
		adapter := adapter
		wg.Add(1)
		go func() {
			defer wg.Done()
			// A panicking adapter must not take the process down. run()'s
			// recover cannot see worker goroutines, so a panic is contained
			// here and reported to the coordinator.
			defer func() {
				if r := recover(); r != nil {
					panicsMu.Lock()
					panics = append(panics, fmt.Sprintf("%s panicked: %v", adapter.ID(), r))
					panicsMu.Unlock()
				}
			}()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			s.executeAnalyzer(ctx, scan, work, languages, routing, adapter, counters, deselect)
		}()
	}
	wg.Wait()
	panicsMu.Lock()
	defer panicsMu.Unlock()
	return strings.Join(panics, "; ")
}

// policyExecutionConfig carries the already prepared routing of the full-scan
// lifecycle into executePolicy. Policy callers may omit it; executePolicy
// then reconstructs a non-incremental, default-jobs routing from the scan's
// immutable manifest.
type policyExecutionConfig struct {
	work      core.Workspace
	languages []analyzers.Language
	routing   scanRouting
	jobs      int
	deselect  func(string) bool
}

type policyExecution struct {
	counters   *scanCounters
	panicValue string
	cancelled  bool
	coverage   []AnalyzerCoverage
	err        error
}

func policyAnalyzerList(all []analyzers.Analyzer, policy ScanPolicy) []analyzers.Analyzer {
	excluded := policy.excludedAnalyzerIDs()
	out := make([]analyzers.Analyzer, 0, len(all))
	for _, adapter := range all {
		if !excluded[adapter.ID()] {
			out = append(out, adapter)
		}
	}
	return out
}

// executePolicy is the synchronous analyzer phase of a scan. It persists
// analyzer runs/results and returns their coverage, but deliberately performs
// none of the full-scan completion stages: no report, no CompleteScan, no file
// hashes, no pruning, and no completion event.
func (s *Service) executePolicy(ctx context.Context, scan core.Scan, policy ScanPolicy, configs ...policyExecutionConfig) policyExecution {
	if policy.ForceUntrusted && scan.Snapshot != nil {
		// The scan row is normally prepared with this policy already, but a
		// direct caller can hand executePolicy a legacy or caller-built scan.
		// Keep the execution-time view honest without writing snapshot state
		// from the analyzer-only phase.
		snapshot := *scan.Snapshot
		snapshot.TrustRepoAnalyzerConfig = false
		snapshot.Untrusted = true
		scan.Snapshot = &snapshot
	}
	cfg := policyExecutionConfig{}
	if len(configs) > 0 {
		cfg = configs[0]
	} else {
		work, err := s.db.Workspace(ctx, scan.WorkspaceID)
		if err != nil {
			return policyExecution{err: err}
		}
		cfg.work = policyWorkspace(work, policy)
		files, err := s.db.ScanFiles(ctx, scan.ID)
		if err != nil {
			return policyExecution{err: err}
		}
		var absoluteFiles []string
		var filesByLanguage map[analyzers.Language][]string
		cfg.languages, absoluteFiles, filesByLanguage = scanInputs(cfg.work.RootPath, files)
		if len(absoluteFiles) == 0 && len(scanDependencyInputs(scan)) == 0 && scanTargetURL(scan) == "" && !policy.AllowEmpty {
			return policyExecution{err: fmt.Errorf("no supported source files were selected")}
		}
		cfg.routing = fullRouting(filesByLanguage)
		cfg.deselect = s.selectionDeselectedWithPolicy(ctx, scan.WorkspaceID, policy)
	}
	jobs := cfg.jobs
	if jobs < 1 {
		jobs = DefaultAnalyzerJobs
	}
	adapters := policyAnalyzerList(s.registry.All(), policy)
	counters := newScanCounters()
	execution := policyExecution{counters: counters}
	if jobs > 1 {
		execution.panicValue = s.runAnalyzersBounded(ctx, scan, cfg.work, cfg.languages, cfg.routing, adapters, counters, jobs, cfg.deselect)
	} else {
		execution.cancelled = !s.runAnalyzersSequential(ctx, scan, cfg.work, cfg.languages, cfg.routing, adapters, counters, cfg.deselect)
	}
	execution.coverage = s.policyCoverage(ctx, scan, cfg.work, cfg.routing, adapters, counters)
	return execution
}

func (s *Service) policyCoverage(ctx context.Context, scan core.Scan, work core.Workspace, routing scanRouting, adapters []analyzers.Analyzer, counters *scanCounters) []AnalyzerCoverage {
	runs, err := s.db.AnalyzerRuns(ctx, scan.ID)
	if err != nil {
		runs = nil
	}
	byID := map[string]int{}
	for i := range runs {
		byID[runs[i].AnalyzerID] = i
	}
	out := make([]AnalyzerCoverage, 0, len(adapters))
	for _, adapter := range adapters {
		adapterFiles := filesForLanguages(routing.forAnalyzer(adapter.ID()), adapter.SupportedLanguages()...)
		applicable := false
		if !analyzers.ProfileAllows(scan.Profile, adapter.ID()) {
			// Profile-gated analyzers are outside this scan's expected
			// coverage, not unrouted-on-input coverage.
			applicable = false
		} else if analyzers.RequiresTarget(adapter.ID()) {
			applicable = scanTargetURL(scan) != ""
		} else {
			applicable = len(adapterFiles) > 0 || (analyzers.TakesDependencyInputs(adapter.ID()) && len(scanDependencyInputs(scan)) > 0)
		}
		coverage := AnalyzerCoverage{AnalyzerID: adapter.ID(), Applicable: applicable, Outcome: "skipped"}
		if scan.Snapshot != nil && scan.Snapshot.Untrusted {
			if reason, excluded := analyzers.UntrustedExclusion(adapter.ID()); excluded {
				coverage.Excluded = true
				coverage.Detail = reason
				coverage.Outcome = "skipped"
			}
		}
		if applicable && !coverage.Excluded {
			coverage.Outcome = "failed"
			if index, ok := byID[adapter.ID()]; ok {
				coverage.Outcome = runs[index].State
				if runs[index].State == "succeeded" && runs[index].WarningCount > 0 {
					coverage.Outcome = "warned"
				}
			}
			if coverage.Outcome == "succeeded" || coverage.Outcome == "warned" {
				paths := candidateEvaluatedPaths(adapter, scan, work, routing, adapterFiles)
				evaluated, unevaluated, ignored := refineCoveragePathsWithIgnored(adapter.ID(), paths, counters.unevaluatedPaths(adapter.ID()), counters.ignoredPaths(adapter.ID()))
				coverage.EvaluatedPaths = relativeEvaluatedPaths(work.RootPath, evaluated)
				coverage.UnevaluatedPaths = relativeSortedUniquePaths(work.RootPath, unevaluated)
				coverage.IgnoredPaths = relativeSortedUniquePaths(work.RootPath, ignored)
			}
		}
		out = append(out, coverage)
	}
	return out
}

// recordFailedRun persists a failed analyzer run. The run is counted as failed
// either way; a write failure is logged so the missing row is explainable.
func (s *Service) recordFailedRun(scanID string, run database.AnalyzerRunInput) {
	if _, err := s.db.SaveAnalyzerResult(context.Background(), scanID, run, nil, nil); err != nil {
		log.Printf("scan %s: could not record failed %s run (%v)", scanID, run.AnalyzerID, err)
	}
}
