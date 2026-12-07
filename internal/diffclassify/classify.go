// Package diffclassify contains the pure diff-finding classification stage.
// It performs no file I/O, logging, database writes, or analyzer execution;
// callers provide materialized-line evidence and execution coverage.
package diffclassify

import (
	"math"
	pathpkg "path"
	"sort"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/discovery"
	"bluntcode/internal/gitx"
)

// DiffClass is the PR-review tier assigned to one finding.
type DiffClass string

const (
	DiffClassIntroduced   DiffClass = "introduced"
	DiffClassRelated      DiffClass = "related"
	DiffClassExisting     DiffClass = "existing"
	DiffClassFixed        DiffClass = "fixed"
	DiffClassNotEvaluated DiffClass = "not_evaluated"
)

// DiffVerdict is the diff-scan verdict. The blocking threshold itself belongs
// to the scan caller; Verdict receives only its already-evaluated result.
type DiffVerdict string

const (
	DiffVerdictIncomplete DiffVerdict = "incomplete"
	DiffVerdictBlock      DiffVerdict = "block"
	DiffVerdictWarn       DiffVerdict = "warn"
	DiffVerdictPass       DiffVerdict = "pass"
)

// DiffSide selects the materialized side a line belongs to.
type DiffSide string

const (
	DiffSideBase DiffSide = "base"
	DiffSideHead DiffSide = "head"
)

// LineEvidence is the pure boundary to the materialized inputs. Touched uses
// head-side, normalized repository-relative paths and reports whether the
// normalized finding range intersects a touched head line. Line returns the
// normalized text at a one-based line on either side; ok is false when that
// line is unavailable. An available empty string is a real blank line and is
// evidence, while ok=false means the absence of evidence.
type LineEvidence interface {
	Touched(path string, startLine, endLine int) bool
	Line(side DiffSide, path string, line int) (text string, ok bool)
}

// ReadLineFunc reads one materialized line without retaining it. The returned
// text is normalized by NewLineEvidence before comparison.
type ReadLineFunc func(side DiffSide, path string, line int) (text string, ok bool)

type hunkLineEvidence struct {
	hunks map[string]gitx.FileHunks
	read  ReadLineFunc
}

// NewLineEvidence adapts D1 hunk data and a materialized-line reader to the
// classifier boundary. Hunks are indexed by their head path (or base path for
// a deletion-only pair, although deleted files have no head lines). The read
// callback remains responsible for opening the correct materialized root.
func NewLineEvidence(hunks []gitx.FileHunks, read ReadLineFunc) LineEvidence {
	byPath := make(map[string]gitx.FileHunks, len(hunks))
	for _, hunkSet := range hunks {
		path := hunkSet.HeadPath
		if path == "" {
			path = hunkSet.BasePath
		}
		byPath[normalizeDiffPath(path)] = hunkSet
	}
	return hunkLineEvidence{hunks: byPath, read: read}
}

func (e hunkLineEvidence) Touched(path string, startLine, endLine int) bool {
	hunkSet, ok := e.hunks[normalizeDiffPath(path)]
	return ok && hunkSet.Intersects(startLine, endLine)
}

func (e hunkLineEvidence) Line(side DiffSide, path string, line int) (string, bool) {
	if e.read == nil {
		return "", false
	}
	text, ok := e.read(side, normalizeDiffPath(path), line)
	if !ok {
		return "", false
	}
	return normalizeEvidenceLine(text), true
}

// maxEvidenceLineComparisons bounds analyzer-reported ranges when the evidence
// source cannot enumerate real touched lines; crossing it fails closed.
const maxEvidenceLineComparisons = 4096

type touchedLineWalker interface {
	walkTouchedLinesInRange(path string, startLine, endLine int, visit func(int) bool) bool
}

func (e hunkLineEvidence) walkTouchedLinesInRange(path string, startLine, endLine int, visit func(int) bool) bool {
	if startLine < 1 || endLine < startLine {
		return false
	}
	hunkSet, ok := e.hunks[normalizeDiffPath(path)]
	if !ok {
		return true
	}
	if hunkSet.FullyTouched {
		return walkLimitedLineRange(startLine, endLine, visit)
	}
	for _, hunk := range hunkSet.Hunks {
		hunkStart, hunkEnd, ok := touchedHunkRange(hunk)
		if !ok {
			return false
		}
		if hunkEnd < startLine || hunkStart > endLine {
			continue
		}
		if hunkStart < startLine {
			hunkStart = startLine
		}
		if hunkEnd > endLine {
			hunkEnd = endLine
		}
		if !walkLineRange(hunkStart, hunkEnd, visit) {
			return true
		}
	}
	return true
}

func touchedHunkRange(hunk gitx.Hunk) (int, int, bool) {
	start := hunk.HeadStart
	if start < 1 {
		start = 1
	}
	if hunk.HeadCount < 0 {
		return 0, 0, false
	}
	end := start
	if hunk.HeadCount > 0 {
		if hunk.HeadCount-1 > math.MaxInt-start {
			return 0, 0, false
		}
		end = start + hunk.HeadCount - 1
	}
	return start, end, true
}

func walkTouchedLines(lines LineEvidence, path string, startLine, endLine int, visit func(int) bool) bool {
	if walker, ok := lines.(touchedLineWalker); ok {
		return walker.walkTouchedLinesInRange(path, startLine, endLine, visit)
	}
	return walkLimitedLineRange(startLine, endLine, func(line int) bool {
		if !lines.Touched(path, line, line) {
			return true
		}
		return visit(line)
	})
}

func walkLimitedLineRange(startLine, endLine int, visit func(int) bool) bool {
	if startLine < 1 || endLine < startLine || endLine-startLine+1 > maxEvidenceLineComparisons {
		return false
	}
	walkLineRange(startLine, endLine, visit)
	return true
}

func walkLineRange(startLine, endLine int, visit func(int) bool) bool {
	count := endLine - startLine + 1
	for offset := 0; offset < count; offset++ {
		if !visit(startLine + offset) {
			return false
		}
	}
	return true
}

// normalizeEvidenceLine removes line terminators while preserving the bytes
// inside the logical line. Indentation and other whitespace remain significant:
// the materialized inputs are exact bytes, so collapsing them could hide a
// semantic change (especially in whitespace-sensitive languages).
func normalizeEvidenceLine(text string) string {
	text = strings.TrimSuffix(text, "\n")
	return strings.TrimSuffix(text, "\r")
}

// normalizeDiffPath uses the same OS-independent relative-path normalization
// as fingerprint V1. Diff scans must reach the same answer on Windows and the
// Linux CLI, so filepath semantics are deliberately not involved here.
func normalizeDiffPath(path string) string {
	if path == "" {
		return ""
	}
	path = pathpkg.Clean(strings.ReplaceAll(path, `\`, "/"))
	path = strings.TrimPrefix(path, "./")
	if path == "." {
		return ""
	}
	return path
}

const (
	OutcomeSucceeded = "succeeded"
	OutcomeFailed    = "failed"
	OutcomeWarned    = "warned"
	OutcomeSkipped   = "skipped"
)

// AnalyzerCoverage is the per-side execution truth for one analyzer. Include
// profile analyzers even when Applicable is false: that explicit false is how
// the classifier knows they had nothing to do on a single-language or
// delete-only side. EvaluatedPaths are repository-relative paths the analyzer
// read in full. UnevaluatedPaths are only paths proven to be partially read or
// unparseable; absent paths and deliberate omissions are not coverage gaps.
type AnalyzerCoverage struct {
	AnalyzerID       string   `json:"analyzer_id"`
	Applicable       bool     `json:"applicable"`
	Outcome          string   `json:"outcome"`
	EvaluatedPaths   []string `json:"evaluated_paths,omitempty"`
	UnevaluatedPaths []string `json:"unevaluated_paths,omitempty"`
}

// SideCoverage is the execution and materialization truth for one side.
// Uncovered contains materializer skipped or rejected inputs; deliberate
// untrusted-control omissions are not coverage gaps and must not be included.
type SideCoverage struct {
	Analyzers []AnalyzerCoverage   `json:"analyzers"`
	Uncovered []gitx.UncoveredPath `json:"uncovered,omitempty"`
}

// Coverage carries the base-side and head-side execution truth.
type Coverage struct {
	Base SideCoverage `json:"base"`
	Head SideCoverage `json:"head"`
}

// ClassifiedFinding keeps the original finding (including its stored V2
// fingerprint) and adds only the diff decision. MatchedBaseFingerprint is
// populated solely for Existing rows: on a head row it is the stored
// fingerprint of the matched base row; on the matched base row itself it is
// that row's own stored fingerprint.
type ClassifiedFinding struct {
	Finding                analyzers.Finding
	Class                  DiffClass
	MatchedBaseFingerprint string
}

// DiffCounts counts the rows a diff report can act on: head rows for
// Introduced, Related and Existing, and base rows for Fixed and NotEvaluated.
// Matched base-side Existing rows are bookkeeping duplicates of head Existing
// rows and are not counted a second time.
type DiffCounts struct {
	Introduced   int `json:"introduced"`
	Related      int `json:"related"`
	Existing     int `json:"existing"`
	Fixed        int `json:"fixed"`
	NotEvaluated int `json:"not_evaluated"`
}

// DiffResult is the complete pure decision. Head and Base preserve their
// input order and their original finding values.
type DiffResult struct {
	Head       []ClassifiedFinding
	Base       []ClassifiedFinding
	Counts     DiffCounts
	Incomplete bool
}

// Verdict applies the section-5.4 priority order without owning gate
// configuration. blocked must be true only when the caller's configured
// block_on rule trips on unsuppressed Introduced findings. Introduced and
// Related findings are never suppressed by the classifier.
func (r DiffResult) Verdict(blocked bool) DiffVerdict {
	if r.Incomplete {
		return DiffVerdictIncomplete
	}
	if blocked {
		return DiffVerdictBlock
	}
	if r.Counts.Introduced > 0 || r.Counts.Related > 0 {
		return DiffVerdictWarn
	}
	return DiffVerdictPass
}

type changeIndex struct {
	headForBase map[string]string
	byHead      map[string]gitx.FileChange
	byBase      map[string]gitx.FileChange
	inScope     map[string]bool
}

func indexChanges(changes map[string]gitx.FileChange) changeIndex {
	index := changeIndex{
		headForBase: make(map[string]string, len(changes)),
		byHead:      make(map[string]gitx.FileChange, len(changes)),
		byBase:      make(map[string]gitx.FileChange, len(changes)),
		inScope:     make(map[string]bool, len(changes)*2),
	}
	for _, change := range changes {
		change.BasePath = normalizeDiffPath(change.BasePath)
		change.HeadPath = normalizeDiffPath(change.HeadPath)
		if change.BasePath != "" {
			index.byBase[change.BasePath] = change
			index.inScope[change.BasePath] = true
		}
		if change.HeadPath != "" {
			index.byHead[change.HeadPath] = change
			index.inScope[change.HeadPath] = true
		}
		if change.BasePath != "" && change.HeadPath != "" {
			index.headForBase[change.BasePath] = change.HeadPath
		}
	}
	return index
}

type findingEntry struct {
	index        int
	finding      analyzers.Finding
	key          string
	comparePath  string
	evidencePath string
	startLine    int
	endLine      int
	touched      bool
}

func makeHeadEntries(findings []analyzers.Finding, lines LineEvidence) []findingEntry {
	entries := make([]findingEntry, len(findings))
	for i, finding := range findings {
		path := normalizeDiffPath(finding.RelativePath)
		start, end := normalizedLineRange(finding)
		entries[i] = findingEntry{
			index:        i,
			finding:      finding,
			key:          comparisonKey(finding, path),
			comparePath:  path,
			evidencePath: path,
			startLine:    start,
			endLine:      end,
			touched:      lines != nil && (start > 0 || end > 0) && lines.Touched(path, start, end),
		}
	}
	return entries
}

func makeBaseEntries(findings []analyzers.Finding, changes changeIndex) []findingEntry {
	entries := make([]findingEntry, len(findings))
	for i, finding := range findings {
		evidencePath := normalizeDiffPath(finding.RelativePath)
		comparePath := evidencePath
		if headPath, ok := changes.headForBase[evidencePath]; ok && headPath != "" {
			comparePath = headPath
		}
		start, end := normalizedLineRange(finding)
		entries[i] = findingEntry{
			index:        i,
			finding:      finding,
			key:          comparisonKey(finding, comparePath),
			comparePath:  comparePath,
			evidencePath: evidencePath,
			startLine:    start,
			endLine:      end,
		}
	}
	return entries
}

func normalizedLineRange(finding analyzers.Finding) (int, int) {
	start := finding.StartLine
	end := finding.EndLine
	if end < start {
		end = start
	}
	return start, end
}

// comparisonKey deliberately recomputes the V1 identity on a copy. The stored
// V2 fingerprint remains untouched for display and suppression lookup, while
// occurrence suffixes never participate in diff matching.
func comparisonKey(finding analyzers.Finding, normalizedPath string) string {
	clone := finding
	clone.RelativePath = normalizedPath
	clone.SetFingerprint()
	return clone.Fingerprint
}

func positionOrder(entries []findingEntry) []int {
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := entries[order[i]], entries[order[j]]
		if a.comparePath != b.comparePath {
			return a.comparePath < b.comparePath
		}
		if a.startLine != b.startLine {
			return a.startLine < b.startLine
		}
		if a.finding.StartColumn != b.finding.StartColumn {
			return a.finding.StartColumn < b.finding.StartColumn
		}
		if a.endLine != b.endLine {
			return a.endLine < b.endLine
		}
		if a.finding.EndColumn != b.finding.EndColumn {
			return a.finding.EndColumn < b.finding.EndColumn
		}
		return a.index < b.index
	})
	return order
}

// Classify compares head and base analyzer output using V1 comparison keys
// after base-path renames, then applies the section-5.4 tiers. It never
// rewrites the input findings and never retains line text or comparison keys
// in the result.
func Classify(head, base []analyzers.Finding, changes map[string]gitx.FileChange, lines LineEvidence, coverage Coverage, manifestsChanged bool) DiffResult {
	changeIndex := indexChanges(changes)
	headEntries := makeHeadEntries(head, lines)
	baseEntries := makeBaseEntries(base, changeIndex)

	baseByKey := make(map[string][]int, len(baseEntries))
	for _, baseIndex := range positionOrder(baseEntries) {
		key := baseEntries[baseIndex].key
		baseByKey[key] = append(baseByKey[key], baseIndex)
	}

	matchedBase := make([]bool, len(baseEntries))
	headMatches := make(map[int]int, len(headEntries))
	headOrder := positionOrder(headEntries)
	for pass := 0; pass < 2; pass++ {
		for _, headIndex := range headOrder {
			headEntry := &headEntries[headIndex]
			if (pass == 0 && headEntry.touched) || (pass == 1 && !headEntry.touched) {
				continue
			}
			for _, baseIndex := range baseByKey[headEntry.key] {
				if matchedBase[baseIndex] {
					continue
				}
				baseEntry := &baseEntries[baseIndex]
				if severityIncreased(headEntry.finding.Severity, baseEntry.finding.Severity) {
					continue
				}
				if headEntry.touched && !identicalLineEvidence(lines, headEntry, baseEntry) {
					continue
				}
				headMatches[headIndex] = baseIndex
				matchedBase[baseIndex] = true
				break
			}
		}
	}

	result := DiffResult{
		Head:       make([]ClassifiedFinding, len(headEntries)),
		Base:       make([]ClassifiedFinding, len(baseEntries)),
		Incomplete: incompleteCoverage(coverage, changeIndex),
	}
	for i, entry := range headEntries {
		classified := ClassifiedFinding{Finding: entry.finding}
		if baseIndex, ok := headMatches[i]; ok {
			classified.Class = DiffClassExisting
			classified.MatchedBaseFingerprint = baseEntries[baseIndex].finding.Fingerprint
			result.Counts.Existing++
		} else {
			classified.Class = unmatchedHeadClass(entry, changeIndex, manifestsChanged)
			if classified.Class == DiffClassIntroduced {
				result.Counts.Introduced++
			} else {
				result.Counts.Related++
			}
		}
		result.Head[i] = classified
	}

	headAnalyzers := indexAnalyzerCoverage(coverage.Head.Analyzers)
	for i, entry := range baseEntries {
		classified := ClassifiedFinding{Finding: entry.finding}
		switch {
		case matchedBase[i]:
			classified.Class = DiffClassExisting
			classified.MatchedBaseFingerprint = entry.finding.Fingerprint
		case deletedBaseFinding(entry, changeIndex) || fixedByHeadCoverage(entry, headAnalyzers):
			classified.Class = DiffClassFixed
			result.Counts.Fixed++
		default:
			classified.Class = DiffClassNotEvaluated
			result.Counts.NotEvaluated++
		}
		result.Base[i] = classified
	}
	return result
}

func severityIncreased(head, base analyzers.Severity) bool {
	return severityRank(head) > severityRank(base)
}

func severityRank(severity analyzers.Severity) int {
	switch severity {
	case analyzers.SeverityCritical:
		return 5
	case analyzers.SeverityHigh:
		return 4
	case analyzers.SeverityMedium:
		return 3
	case analyzers.SeverityLow:
		return 2
	case analyzers.SeverityInfo:
		return 1
	default:
		return 0
	}
}

// identicalLineEvidence compares every touched line in the finding range,
// aligned relative to each side's own start line so a moved but otherwise
// unchanged range can still match. Every compared line must be available;
// missing evidence is not equal to another missing value, while two available
// blank lines are equal.
func identicalLineEvidence(lines LineEvidence, headEntry, baseEntry *findingEntry) bool {
	if lines == nil || headEntry.startLine < 1 || baseEntry.startLine < 1 {
		return false
	}
	compared := false
	matched := true
	bounded := walkTouchedLines(lines, headEntry.comparePath, headEntry.startLine, headEntry.endLine, func(headLineNumber int) bool {
		baseLineNumber, ok := alignedBaseLineNumber(baseEntry.startLine, headEntry.startLine, headLineNumber)
		if !ok || baseLineNumber < baseEntry.startLine || baseLineNumber > baseEntry.endLine {
			matched = false
			return false
		}
		headLine, headOK := lines.Line(DiffSideHead, headEntry.evidencePath, headLineNumber)
		baseLine, baseOK := lines.Line(DiffSideBase, baseEntry.evidencePath, baseLineNumber)
		if !headOK || !baseOK || headLine != baseLine {
			matched = false
			return false
		}
		compared = true
		return true
	})
	return bounded && matched && compared
}

func alignedBaseLineNumber(baseStart, headStart, headLine int) (int, bool) {
	if headLine < headStart {
		return 0, false
	}
	offset := headLine - headStart
	if offset > math.MaxInt-baseStart {
		return 0, false
	}
	return baseStart + offset, true
}

func unmatchedHeadClass(entry findingEntry, changes changeIndex, manifestsChanged bool) DiffClass {
	if entry.comparePath == "" {
		if manifestsChanged {
			return DiffClassIntroduced
		}
		return DiffClassRelated
	}
	if change, ok := changes.byHead[entry.comparePath]; ok && change.Status == gitx.StatusAdded {
		return DiffClassIntroduced
	}
	if entry.touched {
		return DiffClassIntroduced
	}
	if entry.startLine <= 0 {
		_, changedFile := changes.byHead[entry.comparePath]
		if changedFile || discovery.IsDependencyInput(pathpkg.Base(entry.comparePath)) {
			return DiffClassIntroduced
		}
	}
	return DiffClassRelated
}

func deletedBaseFinding(entry findingEntry, changes changeIndex) bool {
	change, ok := changes.byBase[entry.evidencePath]
	return ok && change.Status == gitx.StatusDeleted
}

type analyzerCoverageView struct {
	coverage    AnalyzerCoverage
	evaluated   map[string]bool
	unevaluated map[string]bool
}

func indexAnalyzerCoverage(items []AnalyzerCoverage) map[string]analyzerCoverageView {
	out := make(map[string]analyzerCoverageView, len(items))
	for _, item := range items {
		if item.AnalyzerID == "" {
			continue
		}
		if _, exists := out[item.AnalyzerID]; exists {
			continue
		}
		evaluated := make(map[string]bool, len(item.EvaluatedPaths))
		for _, path := range item.EvaluatedPaths {
			evaluated[normalizeDiffPath(path)] = true
		}
		unevaluated := make(map[string]bool, len(item.UnevaluatedPaths))
		for _, path := range item.UnevaluatedPaths {
			unevaluated[normalizeDiffPath(path)] = true
		}
		out[item.AnalyzerID] = analyzerCoverageView{coverage: item, evaluated: evaluated, unevaluated: unevaluated}
	}
	return out
}

func fixedByHeadCoverage(entry findingEntry, analyzersByID map[string]analyzerCoverageView) bool {
	view, ok := analyzersByID[entry.finding.AnalyzerID]
	if !ok || !view.coverage.Applicable || view.coverage.Outcome != OutcomeSucceeded {
		return false
	}
	if entry.comparePath == "" {
		return true
	}
	return view.evaluated[entry.comparePath] && !view.unevaluated[entry.comparePath]
}

func incompleteCoverage(coverage Coverage, changes changeIndex) bool {
	for _, side := range []SideCoverage{coverage.Base, coverage.Head} {
		for _, analyzer := range side.Analyzers {
			if !analyzer.Applicable {
				continue
			}
			if analyzer.Outcome != OutcomeSucceeded {
				return true
			}
			for _, path := range analyzer.UnevaluatedPaths {
				if uncoveredInScope(path, changes) {
					return true
				}
			}
		}
		for _, uncovered := range side.Uncovered {
			if uncoveredInScope(uncovered.Path, changes) {
				return true
			}
		}
	}
	return false
}

func uncoveredInScope(path string, changes changeIndex) bool {
	normalized := normalizeDiffPath(path)
	if normalized == "" {
		return false
	}
	if changes.inScope[normalized] {
		return true
	}
	// Deep diff scans can include unchanged dependency inputs beside a changed
	// manifest. Those inputs are not in the changed-file map, but losing one is
	// still a coverage gap rather than a pass.
	return discovery.IsDependencyInput(pathpkg.Base(normalized))
}
