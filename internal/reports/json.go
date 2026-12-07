package reports

import (
	"bluntcode/internal/analyzers"
	"encoding/json"
	"sort"
	"strings"
	"time"
)

// The JSON export is the machine-readable twin of the Markdown report: the
// same model rendered as a stable, versioned document for CI tooling and
// editor integrations. schemaVersion must be bumped whenever a field is
// removed or changes meaning; purely additive fields keep version 1.
const (
	JSONSchema        = "bluntcode/scan-report"
	JSONSchemaVersion = 1
)

// The document is built only from structs with fixed field order plus sorted
// slices (never maps), so two renders of identical input are byte-identical
// and consumers can diff exports without normalizing first.
type jsonReport struct {
	Schema        string             `json:"schema"`
	SchemaVersion int                `json:"schemaVersion"`
	Workspace     jsonWorkspace      `json:"workspace"`
	Scan          jsonScan           `json:"scan"`
	Files         jsonFiles          `json:"files"`
	Severity      jsonSeverityCounts `json:"severity"`
	Analyzers     []jsonAnalyzerRun  `json:"analyzers"`
	Findings      []jsonFinding      `json:"findings"`
	Metrics       []jsonMetric       `json:"metrics"`
	Comparison    jsonComparison     `json:"comparison"`
	Warnings      []string           `json:"warnings"`
}
type jsonWorkspace struct {
	Name string `json:"name"`
	Path string `json:"path"`
}
type jsonScan struct {
	ID               string `json:"id"`
	Profile          string `json:"profile"`
	State            string `json:"state"`
	StartedAt        string `json:"started_at"`
	FinishedAt       string `json:"finished_at"`
	BluntCodeVersion string `json:"bluntcode_version,omitempty"`
	// Provenance block (additive; schemaVersion stays 1): identity of the
	// bytes analyzed and the machinery that analyzed them.
	InputDigest            string `json:"input_digest,omitempty"`
	ConfigDigest           string `json:"config_digest,omitempty"`
	GitCommit              string `json:"git_commit,omitempty"`
	GitDirty               bool   `json:"git_dirty,omitempty"`
	DiscoveryPolicyVersion int    `json:"discovery_policy_version,omitempty"`
	FingerprintVersion     int    `json:"fingerprint_version,omitempty"`
	PlatformOS             string `json:"platform_os,omitempty"`
	PlatformArch           string `json:"platform_arch,omitempty"`
	DriftDetected          bool   `json:"drift_detected,omitempty"`
	// Incremental reuse manifest (additive); absent on full scans.
	IncrementalReusedFrom       string    `json:"incremental_reused_from_scan_id,omitempty"`
	IncrementalReusedFileCount  int       `json:"incremental_reused_files,omitempty"`
	IncrementalChangedFileCount int       `json:"incremental_changed_files,omitempty"`
	IncrementalReusedAnalyzers  []string  `json:"incremental_reused_analyzers,omitempty"`
	IncrementalRanAnalyzers     []string  `json:"incremental_ran_analyzers,omitempty"`
	IncrementalReuseFailed      []string  `json:"incremental_reuse_failed_analyzers,omitempty"`
	Diff                        *jsonDiff `json:"diff,omitempty"`
}
type jsonDiff struct {
	Verdict      string `json:"verdict"`
	HeadSHA      string `json:"head_sha,omitempty"`
	BaseSHA      string `json:"base_sha,omitempty"`
	Source       string `json:"source,omitempty"`
	Introduced   int    `json:"introduced"`
	Related      int    `json:"related"`
	Existing     int    `json:"existing"`
	Fixed        int    `json:"fixed"`
	NotEvaluated int    `json:"not_evaluated"`
	Incomplete   bool   `json:"incomplete"`
}

type jsonFiles struct {
	Candidate int `json:"candidate"`
	Selected  int `json:"selected"`
	Skipped   int `json:"skipped"`
}
type jsonSeverityCounts struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Info     int `json:"info"`
	Total    int `json:"total"`
}
type jsonAnalyzerRun struct {
	ID           string `json:"id"`
	Version      string `json:"version,omitempty"`
	State        string `json:"state"`
	Findings     int    `json:"findings"`
	WarningCount int    `json:"warning_count,omitempty"`
	DurationMS   int64  `json:"duration_ms"`
	Error        string `json:"error,omitempty"`
}
type jsonFinding struct {
	Severity         string `json:"severity"`
	Category         string `json:"category"`
	AnalyzerID       string `json:"analyzer_id"`
	RuleID           string `json:"rule_id"`
	Title            string `json:"title"`
	Message          string `json:"message"`
	File             string `json:"file"`
	StartLine        int    `json:"start_line,omitempty"`
	StartColumn      int    `json:"start_column,omitempty"`
	EndLine          int    `json:"end_line,omitempty"`
	EndColumn        int    `json:"end_column,omitempty"`
	Status           string `json:"status,omitempty"`
	RawSeverity      string `json:"raw_severity,omitempty"`
	Remediation      string `json:"remediation,omitempty"`
	DocumentationURL string `json:"documentation_url,omitempty"`
	Fingerprint      string `json:"fingerprint,omitempty"`
	DiffClass        string `json:"diff_class,omitempty"`
}
type jsonMetric struct {
	AnalyzerID string  `json:"analyzer_id"`
	Key        string  `json:"key"`
	Label      string  `json:"label,omitempty"`
	Value      float64 `json:"value"`
	Unit       string  `json:"unit,omitempty"`
}
type jsonComparison struct {
	New        int `json:"new"`
	Fixed      int `json:"fixed"`
	Persistent int `json:"persistent"`
}

// JSON renders the report model as the versioned JSON scan document served by
// GET /api/v1/scans/{id}/findings.json and printed by `bluntcode scan
// --format json`. Like Markdown and HTML it is infallible: the document holds
// only strings, numbers, and slices thereof, which json.MarshalIndent always
// accepts (the fallback below keeps that guarantee even if a future field
// breaks it).
//
// Determinism: findings are sorted by path, start line, then rule id, metrics
// by analyzer and key, and severity counts are a fixed struct rather than a
// map, so identical input yields identical bytes.
//
// Analyzer-derived strings pass through scrubControls exactly like the SARIF
// and HTML exports: encoding/json escapes the C0 controls but writes DEL
// through raw, so a hostile finding message must not reach the export
// unescaped. Tab, LF, and CR survive because JSON quotes them losslessly.
// jsonScanFromModel renders the scan identity block, provenance included:
// digests, schema versions, platform, git state, and drift are additive
// fields, so older consumers keep parsing while new ones can compare runs
// on more than a timestamp.
func jsonScanFromModel(m Model) jsonScan {
	scan := jsonScan{
		ID: scrubControls(m.ScanID), Profile: scrubControls(m.Profile), State: scrubControls(m.State),
		StartedAt: jsonTime(m.StartedAt), FinishedAt: jsonTime(m.FinishedAt), BluntCodeVersion: scrubControls(m.BluntCodeVersion),
	}
	if p := m.Provenance; p != nil {
		scan.InputDigest = p.InputDigest
		scan.ConfigDigest = p.ConfigDigest
		scan.GitCommit = scrubControls(p.GitCommit)
		scan.GitDirty = p.GitDirty
		scan.DiscoveryPolicyVersion = p.DiscoveryPolicyVersion
		scan.FingerprintVersion = p.FingerprintVersion
		scan.PlatformOS = scrubControls(p.Platform["os"])
		scan.PlatformArch = scrubControls(p.Platform["arch"])
		scan.DriftDetected = p.DriftDetected
		if reuse := p.Incremental; reuse != nil {
			scan.IncrementalReusedFrom = scrubControls(reuse.ReusedFromScanID)
			scan.IncrementalReusedFileCount = reuse.ReusedFileCount
			scan.IncrementalChangedFileCount = reuse.ChangedFileCount
			for _, id := range reuse.ReusedAnalyzers {
				scan.IncrementalReusedAnalyzers = append(scan.IncrementalReusedAnalyzers, scrubControls(id))
			}
			for _, id := range reuse.RanAnalyzers {
				scan.IncrementalRanAnalyzers = append(scan.IncrementalRanAnalyzers, scrubControls(id))
			}
			for _, id := range reuse.ReuseFailedAnalyzers {
				scan.IncrementalReuseFailed = append(scan.IncrementalReuseFailed, scrubControls(id))
			}
		}
	}
	if d := m.Diff; d != nil {
		scan.Diff = &jsonDiff{Verdict: scrubControls(d.Verdict), HeadSHA: scrubControls(d.HeadSHA), BaseSHA: scrubControls(d.BaseSHA), Source: scrubControls(d.Source), Introduced: d.Introduced, Related: d.Related, Existing: d.Existing, Fixed: d.Fixed, NotEvaluated: d.NotEvaluated, Incomplete: d.Incomplete}
	}
	return scan
}

func JSON(m Model) []byte {
	doc := jsonReport{
		Schema:        JSONSchema,
		SchemaVersion: JSONSchemaVersion,
		Workspace:     jsonWorkspace{Name: scrubControls(m.WorkspaceName), Path: scrubControls(m.WorkspacePath)},
		Scan:          jsonScanFromModel(m),
		Files:         jsonFiles{Candidate: len(m.Files) + len(m.SkippedFiles), Selected: len(m.Files), Skipped: len(m.SkippedFiles)},
		Severity:      severityCountsJSON(m),
		Analyzers:     make([]jsonAnalyzerRun, 0, len(m.Runs)),
		Findings:      make([]jsonFinding, 0, len(m.Findings)),
		Metrics:       make([]jsonMetric, 0, len(m.Metrics)),
		Comparison:    jsonComparison{New: len(m.Comparison.New), Fixed: len(m.Comparison.Fixed), Persistent: len(m.Comparison.Persistent)},
		Warnings:      make([]string, 0, len(m.Warnings)),
	}
	for _, r := range m.Runs {
		doc.Analyzers = append(doc.Analyzers, jsonAnalyzerRun{
			ID: scrubControls(r.AnalyzerID), Version: scrubControls(r.Version), State: scrubControls(r.State),
			Findings: r.FindingCount, WarningCount: r.WarningCount, DurationMS: r.Duration.Milliseconds(), Error: scrubControls(strings.TrimSpace(r.ErrorSummary)),
		})
	}
	persistent, appeared := comparisonFingerprints(m.Comparison)
	for _, f := range sortedFindingsJSON(m.Findings) {
		doc.Findings = append(doc.Findings, jsonFinding{
			Severity: string(f.Severity), Category: string(f.Category),
			AnalyzerID: scrubControls(f.AnalyzerID), RuleID: scrubControls(f.RuleID),
			Title: scrubControls(f.Title), Message: scrubControls(f.Message), File: scrubControls(jsonFilePath(f.RelativePath)),
			StartLine: f.StartLine, StartColumn: f.StartColumn, EndLine: f.EndLine, EndColumn: f.EndColumn,
			Status: derivedStatus(f, persistent, appeared), RawSeverity: scrubControls(f.RawSeverity),
			Remediation: scrubControls(strings.TrimSpace(f.Remediation)), DocumentationURL: scrubControls(strings.TrimSpace(f.DocumentationURL)),
			Fingerprint: scrubControls(strings.TrimSpace(f.Fingerprint)), DiffClass: scrubControls(f.DiffClass),
		})
	}
	for _, metric := range sortedMetrics(m.Metrics) {
		doc.Metrics = append(doc.Metrics, jsonMetric{
			AnalyzerID: scrubControls(metric.AnalyzerID), Key: scrubControls(metric.Key), Label: scrubControls(metric.Label),
			Value: metric.Value, Unit: scrubControls(metric.Unit),
		})
	}
	for _, warning := range m.Warnings {
		doc.Warnings = append(doc.Warnings, scrubControls(warning))
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		// Unreachable with the field types above; kept so JSON stays infallible
		// like Markdown and HTML no matter how the document evolves.
		return []byte("{\n  \"schema\": \"bluntcode/scan-report\",\n  \"schemaVersion\": 1,\n  \"findings\": []\n}\n")
	}
	// json.MarshalIndent emits LF-only indentation and no trailing newline;
	// the export is one JSON document per file terminated by a single LF.
	return append(data, '\n')
}

// severityCountsJSON projects the model's severity map onto the fixed struct
// so the document always carries all five counts in a stable order.
func severityCountsJSON(m Model) jsonSeverityCounts {
	return jsonSeverityCounts{
		Critical: m.Counts[analyzers.SeverityCritical],
		High:     m.Counts[analyzers.SeverityHigh],
		Medium:   m.Counts[analyzers.SeverityMedium],
		Low:      m.Counts[analyzers.SeverityLow],
		Info:     m.Counts[analyzers.SeverityInfo],
		Total:    len(m.Findings),
	}
}

// sortedMetrics orders metrics by analyzer id then key so identical input
// renders identical bytes regardless of how the metrics slice was assembled.
func sortedMetrics(metrics []analyzers.Metric) []analyzers.Metric {
	out := append([]analyzers.Metric(nil), metrics...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AnalyzerID != out[j].AnalyzerID {
			return out[i].AnalyzerID < out[j].AnalyzerID
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// sortedFindingsJSON orders findings by the file value the export actually
// carries (slash-normalized), then start line, then rule id. Sorting on the
// normalized path matters: raw stored paths may mix separators, and '\' sorts
// after '/' would make the exported order disagree with the exported files.
func sortedFindingsJSON(findings []analyzers.Finding) []analyzers.Finding {
	out := append([]analyzers.Finding(nil), findings...)
	sort.SliceStable(out, func(i, j int) bool {
		pathI, pathJ := jsonFilePath(out[i].RelativePath), jsonFilePath(out[j].RelativePath)
		if pathI != pathJ {
			return pathI < pathJ
		}
		if out[i].StartLine != out[j].StartLine {
			return out[i].StartLine < out[j].StartLine
		}
		return out[i].RuleID < out[j].RuleID
	})
	return out
}

// comparisonFingerprints indexes the comparison buckets a finding's status is
// derived from: persistent holds the fingerprints the previous completed scan
// also had, and appeared holds every fingerprint the comparison classified at
// all. The lookup sets are built per render, never serialized, so the document
// itself stays map-free and byte-stable.
func comparisonFingerprints(comparison Comparison) (persistent, appeared map[string]bool) {
	persistent = make(map[string]bool, len(comparison.Persistent))
	appeared = make(map[string]bool, len(comparison.New)+len(comparison.Persistent))
	for _, f := range comparison.Persistent {
		persistent[f.Fingerprint] = true
		appeared[f.Fingerprint] = true
	}
	for _, f := range comparison.New {
		appeared[f.Fingerprint] = true
	}
	return persistent, appeared
}

// derivedStatus fills a finding's comparison status when the loader did not
// populate it. The loaders behind the Markdown/SARIF/JSON model return
// findings without a status column, but the model already carries the
// comparison buckets, so the same rule the CSV export's SQL applies —
// persistent when a fingerprint also existed in the previous completed scan,
// new otherwise — is derived here instead of a second query. An explicit
// Status always wins; without a fingerprint or comparison the field stays
// empty rather than guessed.
func derivedStatus(f analyzers.Finding, persistent, appeared map[string]bool) string {
	if f.Status != "" {
		return scrubControls(f.Status)
	}
	if f.Fingerprint == "" || !appeared[f.Fingerprint] {
		return ""
	}
	if persistent[f.Fingerprint] {
		return "persistent"
	}
	return "new"
}

// jsonTime renders report timestamps as RFC 3339 UTC strings, matching the
// CLI summary's convention; a zero time exports as an empty string.
func jsonTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// jsonFilePath normalizes a stored relative path to forward slashes without a
// leading "./" so the document is platform-stable, mirroring the SARIF and
// Markdown exports.
func jsonFilePath(path string) string {
	return strings.TrimPrefix(slashPath(path), "./")
}

// slashPath turns every backslash into '/'. Stored paths come from Windows
// scans, so the conversion must not depend on the exporting OS the way
// filepath.ToSlash does (a no-op off Windows); every export uses this.
func slashPath(path string) string {
	return strings.ReplaceAll(path, `\`, "/")
}
