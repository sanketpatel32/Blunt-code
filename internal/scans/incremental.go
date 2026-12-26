package scans

// Incremental rescans: when a scan opts in (the CLI's --incremental flag, or
// the second and later scans of a --watch loop), the previous completed scan's
// per-file content hashes decide which files still need analysis. Analyzers
// receive only the changed and added files; findings for unchanged files are
// copied forward from the previous scan with their fingerprints intact, so
// suppression and the new/fixed/persistent comparison keep working unchanged.
//
// The equivalence invariant is the contract: an incremental scan over an
// unchanged workspace must produce the same fingerprints and totals as a full
// scan. Anything that jeopardizes it - no previous scan, a previous scan
// without hashes, a different analyzer set (id, version, profile, or Blunt
// Code build), or any lookup error - silently degrades to a full scan.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/build"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
)

// bluntCodeVersion mirrors the version stamped into scan snapshots; it is part
// of the analyzer identity so a new build (with potentially changed
// normalization) invalidates reuse.
//
// Keep in lockstep with cmd/bluntcode/main.go's version const: it had drifted
// at "0.5.0" through 0.16.0, letting incremental findings survive version
// upgrades that should have invalidated reuse and mislabeling reports.
const bluntCodeVersion = build.Version

// scanHashIdentity is the complete configuration a set of file hashes was
// produced under. Any difference between two scans' identities - a changed
// analyzer version, a different profile (deep widens ruff's rule set), a new
// Blunt Code build, changed rules/exclusions/overrides (ConfigDigest),
// changed dependency manifests (DependencyDigest), a discovery-classifier
// change (DiscoveryPolicyVersion), or a finding-identity schema change
// (FingerprintVersion) - means the previous findings may not reproduce, so
// reuse is refused and every file re-runs. The bundled semgrep rulepack ships
// with the build, so BluntCodeVersion covers rule updates too.
type scanHashIdentity struct {
	BluntCodeVersion       string            `json:"bluntcode_version"`
	Profile                string            `json:"profile"`
	Analyzers              map[string]string `json:"analyzers"`
	ConfigDigest           string            `json:"config_digest,omitempty"`
	DependencyDigest       string            `json:"dependency_digest,omitempty"`
	DiscoveryPolicyVersion int               `json:"discovery_policy_version,omitempty"`
	FingerprintVersion     int               `json:"fingerprint_version,omitempty"`
}

// incrementalState is the prepared plan of one incremental scan. active is
// false (nil state) whenever reuse degraded to a full scan.
type incrementalState struct {
	previousID string
	// unchanged holds the normalized relative paths of selected files whose
	// (path, content hash) matches the previous completed scan.
	unchanged map[string]bool
	// changedByLanguage is the per-language map of files analyzers receive:
	// added or modified files only, in discovery order like scanInputs.
	changedByLanguage map[analyzers.Language][]string
	// changedCount is the number of added plus modified files.
	changedCount     int
	workspaceChanged bool
	// reusedFindings maps analyzer id to the previous scan's findings on
	// unchanged files, and projectFindings maps analyzer id to the previous
	// scan's path-less findings. Project-level findings cannot be attributed
	// to a file, so they are only copied for analyzers that did not re-run
	// at all; for an analyzer that ran, its fresh output is authoritative.
	reusedFindings  map[string][]analyzers.Finding
	projectFindings map[string][]analyzers.Finding
	// reusedMetrics maps analyzer id to the previous scan's metrics; like
	// project findings they are copied only for fully-reused analyzers,
	// because a partial run's metrics describe just the changed subset.
	reusedMetrics map[string][]analyzers.Metric
	// identityAnalyzers lists, in registry order, the analyzers selected for
	// this scan (profile-allowed with matching files) - the set whose results
	// must exist for the scan to complete.
	identityAnalyzers []string
	// changedByAnalyzer caches which analyzers have at least one changed file,
	// so a skipped analyzer can be told apart from a failed one.
	changedForAnalyzer map[string]bool
}

// normalizeReusePath canonicalizes a workspace-relative path for reuse
// matching: slash separators, no leading "./", and "" for path-less
// (project-level) rows, mirroring the fingerprint normalizer in SetFingerprint.
// The implementation lives in core so the database layer's fixed-finding
// coverage filter normalizes identically.
func normalizeReusePath(path string) string {
	return core.NormalizePath(path)
}

// hashFileContent streams the file through sha256 and returns the hex digest.
// Discovery imposes no size limit on selected files, so neither does hashing;
// streaming keeps memory flat for large inputs.
func hashFileContent(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// hashSelectedFiles hashes every selected, language-classified file (the same
// set scanInputs feeds to analyzers). A file that cannot be read hashes to ""
// and therefore always counts as changed - the analyzers will fail on it too,
// which is the honest outcome.
func hashSelectedFiles(root string, files []core.FileEntry) map[string]string {
	hashes := make(map[string]string, len(files))
	for _, file := range files {
		if !file.Selected || file.Language == "" {
			continue
		}
		hash, err := hashFileContent(filepath.Join(root, filepath.FromSlash(file.RelativePath)))
		if err != nil {
			log.Printf("incremental: hashing %s failed: %v", file.RelativePath, err)
			continue
		}
		hashes[normalizeReusePath(file.RelativePath)] = hash
	}
	return hashes
}

// profileAllowsAnalyzer defers to the capability inventory
// (analyzers.ProfileAllows): the quick tier runs only the language-specific
// analyzers, and deep-only analyzers wait for the deep tier.
func profileAllowsAnalyzer(profile, analyzerID string) bool {
	return analyzers.ProfileAllows(profile, analyzerID)
}

// selectedAnalyzerIdentity computes the analyzer identity for this scan: the
// profile-allowed analyzers that have at least one matching selected file,
// each with the version the scan snapshot probed at start. ok is false when a
// version is unknown or no analyzer is selected; the caller then skips hash
// persistence (and reuse) rather than recording an identity it cannot stand
// behind.
func (s *Service) selectedAnalyzerIdentity(scan core.Scan, filesByLanguage map[analyzers.Language][]string) (scanHashIdentity, bool) {
	versions := map[string]string{}
	identity := scanHashIdentity{BluntCodeVersion: bluntCodeVersion, Profile: scan.Profile, Analyzers: map[string]string{}}
	if scan.Snapshot != nil {
		versions = scan.Snapshot.AnalyzerVersions
		// The provenance fields (IMP-07) become reuse-eligibility inputs
		// (IMP-09): findings are only comparable when the shaping config,
		// dependency set, and schema versions match. Their omission in a
		// snapshot predating IMP-07 leaves them empty here, which mismatches
		// any modern identity and correctly forces a full scan.
		identity.ConfigDigest = scan.Snapshot.ConfigDigest
		identity.DependencyDigest = scan.Snapshot.DependencyDigest
		identity.DiscoveryPolicyVersion = scan.Snapshot.DiscoveryPolicyVersion
		identity.FingerprintVersion = scan.Snapshot.FingerprintVersion
	}
	for _, adapter := range s.registry.All() {
		if !profileAllowsAnalyzer(scan.Profile, adapter.ID()) || analyzers.RequiresTarget(adapter.ID()) {
			continue
		}
		if len(filesForLanguages(filesByLanguage, adapter.SupportedLanguages()...)) == 0 {
			continue
		}
		version, known := versions[adapter.ID()]
		if !known || version == "" {
			return scanHashIdentity{}, false
		}
		identity.Analyzers[adapter.ID()] = version
	}
	if len(identity.Analyzers) == 0 {
		return scanHashIdentity{}, false
	}
	return identity, true
}

func (s *Service) analyzerIdentityJSON(scan core.Scan, filesByLanguage map[analyzers.Language][]string) (string, bool) {
	identity, ok := s.selectedAnalyzerIdentity(scan, filesByLanguage)
	if !ok {
		return "", false
	}
	data, err := json.Marshal(identity)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// prepareIncremental decides whether this scan can reuse the previous
// completed scan's findings and, if so, returns the prepared state. Every
// degradation path (no previous scan, no stored hashes, a different analyzer
// identity, any lookup error) logs the reason and returns nil so the caller
// runs a full scan.
func (s *Service) prepareIncremental(ctx context.Context, scan core.Scan, work core.Workspace, files []core.FileEntry, fileHashes map[string]string, filesByLanguage map[analyzers.Language][]string) *incrementalState {
	// A DAST probe describes a live server, which file hashes cannot vouch
	// for; a scan with a target always runs in full.
	if scanTargetURL(scan) != "" {
		log.Printf("incremental: scan %s probes a live target; running a full scan", scan.ID)
		return nil
	}
	previousID, err := s.db.PreviousCompletedScanID(ctx, work.ID, scan.ID)
	if errors.Is(err, sql.ErrNoRows) {
		log.Printf("incremental: no previous completed scan for workspace %s; running a full scan", work.ID)
		return nil
	}
	if err != nil {
		log.Printf("incremental: could not resolve the previous completed scan (%v); running a full scan", err)
		return nil
	}
	storedIdentity, err := s.db.ScanHashAnalyzerSet(ctx, previousID)
	if errors.Is(err, sql.ErrNoRows) {
		log.Printf("incremental: previous scan %s recorded no file hashes; running a full scan", previousID)
		return nil
	}
	if err != nil {
		log.Printf("incremental: could not load the previous scan's analyzer identity (%v); running a full scan", err)
		return nil
	}
	identity, ok := s.selectedAnalyzerIdentity(scan, filesByLanguage)
	if !ok {
		log.Printf("incremental: analyzer identity for this scan is unknown; running a full scan")
		return nil
	}
	current, err := json.Marshal(identity)
	if err != nil {
		log.Printf("incremental: could not encode the analyzer identity (%v); running a full scan", err)
		return nil
	}
	if string(current) != storedIdentity {
		log.Printf("incremental: analyzer set changed since scan %s; running a full scan", previousID)
		return nil
	}
	previousHashes, err := s.db.ScanFileHashes(ctx, previousID)
	if err != nil {
		log.Printf("incremental: could not load the previous scan's file hashes (%v); running a full scan", err)
		return nil
	}

	state := &incrementalState{
		previousID:         previousID,
		unchanged:          map[string]bool{},
		changedByLanguage:  map[analyzers.Language][]string{},
		reusedFindings:     map[string][]analyzers.Finding{},
		projectFindings:    map[string][]analyzers.Finding{},
		reusedMetrics:      map[string][]analyzers.Metric{},
		changedForAnalyzer: map[string]bool{},
	}
	for _, adapter := range s.registry.All() {
		if _, selected := identity.Analyzers[adapter.ID()]; selected {
			state.identityAnalyzers = append(state.identityAnalyzers, adapter.ID())
		}
	}
	for _, file := range files {
		if !file.Selected || file.Language == "" {
			continue
		}
		normalized := normalizeReusePath(file.RelativePath)
		hash, hashed := fileHashes[normalized]
		if hashed && previousHashes[normalized] == hash {
			state.unchanged[normalized] = true
			continue
		}
		// Added, modified, or unreadable: the analyzers must see it.
		state.changedCount++
		state.changedByLanguage[analyzers.Language(file.Language)] = append(state.changedByLanguage[analyzers.Language(file.Language)], filepath.Join(work.RootPath, file.RelativePath))
	}
	// A deleted caller can leave a function unused or break a cycle without
	// changing the contents of any remaining file.
	state.workspaceChanged = state.changedCount > 0 || len(previousHashes) > len(state.unchanged)
	for _, adapter := range s.registry.All() {
		if len(filesForLanguages(state.changedByLanguage, adapter.SupportedLanguages()...)) > 0 {
			state.changedForAnalyzer[adapter.ID()] = true
		}
		// Workspace-scope analyzers (directory walkers, duplicate
		// checks) cannot have their cross-file impact modeled from
		// routed languages alone: their output depends on the whole tree, so
		// any change anywhere re-runs them. scanRouting hands them the full
		// selection; this flag keeps a failed walker from having stale
		// findings copied forward as if its result were still authoritative.
		if analyzers.ReusesWorkspaceScope(adapter.ID()) && state.workspaceChanged {
			state.changedForAnalyzer[adapter.ID()] = true
		}
	}

	previousFindings, err := s.db.Findings(ctx, previousID)
	if err != nil {
		log.Printf("incremental: could not load the previous scan's findings (%v); running a full scan", err)
		return nil
	}
	for _, finding := range previousFindings {
		switch {
		case state.unchanged[normalizeReusePath(finding.RelativePath)]:
			state.reusedFindings[finding.AnalyzerID] = append(state.reusedFindings[finding.AnalyzerID], finding)
		case normalizeReusePath(finding.RelativePath) == "":
			state.projectFindings[finding.AnalyzerID] = append(state.projectFindings[finding.AnalyzerID], finding)
		}
	}
	previousMetrics, err := s.db.Metrics(ctx, previousID)
	if err != nil {
		// Copying findings forward without their metrics would silently
		// shrink a fully-reused analyzer's result set; re-run instead.
		log.Printf("incremental: could not load the previous scan's metrics (%v); running a full scan", err)
		return nil
	}
	for _, metric := range previousMetrics {
		state.reusedMetrics[metric.AnalyzerID] = append(state.reusedMetrics[metric.AnalyzerID], metric)
	}
	return state
}

// finishIncremental runs after the analyzers finished on the changed-file
// subset and copies the previous scan's findings for unchanged files into the
// new scan:
//
//   - a file-scope analyzer that ran and succeeded gets its reused findings
//     appended to the real run (finding counts updated; runs stay honest);
//   - a workspace-scope analyzer that ran already rescanned the entire tree,
//     so its fresh output is authoritative for everything — appending reused
//     findings on top would double-count every unchanged finding;
//   - an analyzer with zero changed files never re-ran, so its entire result
//     set (including path-less project findings and metrics) is copied forward
//     under a zero-duration succeeded run - the run row is what keeps the
//     comparison coverage rule identical to a full scan;
//   - an analyzer that ran and failed contributes nothing, exactly like in a
//     full scan.
//
// Fully-reused analyzers are marked succeeded so an unchanged workspace still
// completes (a full scan of it would too). A reuse write that fails loses
// findings, so it is never silent: the analyzer lands in the manifest's
// ReuseFailedAnalyzers, a scan.warning is emitted, and the counters are
// degraded (a partial fresh run is warned, a fully-reused analyzer with no
// recorded result is failed) so the scan cannot end a clean "completed". The
// returned manifest records what was reused versus freshly evaluated
// (persisted on the snapshot).
func (s *Service) finishIncremental(scan core.Scan, state *incrementalState, counters *scanCounters) *core.IncrementalReuse {
	manifest := &core.IncrementalReuse{ReusedFromScanID: state.previousID, ReusedFileCount: len(state.unchanged), ChangedFileCount: state.changedCount}
	for _, analyzerID := range state.identityAnalyzers {
		reused := state.reusedFindings[analyzerID]
		if counters.succeeded(analyzerID) {
			if analyzers.ReusesWorkspaceScope(analyzerID) || len(reused) == 0 {
				// A walker's fresh run covered the whole workspace, so
				// anything copied on top would be a duplicate; with nothing
				// to copy the fresh run is the whole result either way.
				manifest.RanAnalyzers = append(manifest.RanAnalyzers, analyzerID)
				continue
			}
			if err := s.db.AppendReusedFindings(context.Background(), scan.ID, analyzerID, reused); err != nil {
				log.Printf("incremental: could not copy reused findings from analyzer %s (%v)", analyzerID, err)
				// The fresh run only saw changed files: without the
				// copied-forward findings its coverage is partial.
				counters.markWarned()
				s.reportReuseFailure(scan.ID, manifest, analyzerID, len(reused))
				continue
			}
			manifest.RanAnalyzers = append(manifest.RanAnalyzers, analyzerID)
			s.emit(scan.ID, "analyzer.completed", map[string]any{"analyzer_id": analyzerID, "findings": len(reused), "reused": true})
			continue
		}
		if state.changedForAnalyzer[analyzerID] {
			// The analyzer had changed files and still did not succeed: its
			// result set is not authoritative, so nothing is reused.
			continue
		}
		reused = append(append([]analyzers.Finding(nil), reused...), state.projectFindings[analyzerID]...)
		version := ""
		if scan.Snapshot != nil {
			version = scan.Snapshot.AnalyzerVersions[analyzerID]
		}
		note := fmt.Sprintf("findings reused from previous scan %s (%d unchanged file(s); analyzer did not re-run)", state.previousID, len(state.unchanged))
		if _, err := s.db.SaveAnalyzerResult(context.Background(), scan.ID, analyzerRunInputForReuse(analyzerID, version, note), reused, state.reusedMetrics[analyzerID]); err != nil {
			log.Printf("incremental: could not record reused results for analyzer %s (%v)", analyzerID, err)
			// Neither re-ran nor reused: the analyzer has no result in this
			// scan, which must count as lost coverage, not as absent.
			counters.markFailed()
			s.reportReuseFailure(scan.ID, manifest, analyzerID, len(reused))
			continue
		}
		counters.markSucceeded(analyzerID)
		manifest.ReusedAnalyzers = append(manifest.ReusedAnalyzers, analyzerID)
		s.emit(scan.ID, "analyzer.completed", map[string]any{"analyzer_id": analyzerID, "findings": len(reused), "reused": true})
	}
	return manifest
}

// reportReuseFailure makes a failed copy-forward visible: the analyzer is
// recorded in the manifest and a scan.warning names it and the number of
// findings that could not be carried into this scan.
func (s *Service) reportReuseFailure(scanID string, manifest *core.IncrementalReuse, analyzerID string, lost int) {
	manifest.ReuseFailedAnalyzers = append(manifest.ReuseFailedAnalyzers, analyzerID)
	s.emit(scanID, "scan.warning", map[string]any{
		"message":     fmt.Sprintf("Incremental reuse failed for %s: %d finding(s) from unchanged files could not be carried forward; coverage is incomplete.", analyzerID, lost),
		"analyzer_id": analyzerID,
		"lost":        lost,
	})
}

// reuseFailureNote is the scan-note fragment for a manifest whose reuse
// writes failed; empty when every reuse landed.
func reuseFailureNote(manifest *core.IncrementalReuse) string {
	if manifest == nil || len(manifest.ReuseFailedAnalyzers) == 0 {
		return ""
	}
	return fmt.Sprintf("incremental reuse failed for %s; findings from unchanged files are missing, run a full scan", strings.Join(manifest.ReuseFailedAnalyzers, ", "))
}

// analyzerRunInputForReuse shapes the run row for a fully-reused analyzer: a
// succeeded zero-duration run whose error_summary note explains where the
// findings came from (renderers surface it as the run's detail column).
func analyzerRunInputForReuse(analyzerID, version, note string) database.AnalyzerRunInput {
	now := time.Now()
	return database.AnalyzerRunInput{AnalyzerID: analyzerID, Version: version, State: "succeeded", StartedAt: now, FinishedAt: now, Error: note}
}
