package main

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/redact"
)

// One complete snapshot per line lets consumers replace stale diagnostics
// even after a clean rescan. Do not forward raw tool messages or metadata.
type diagnosticSnapshot struct {
	ScanID      string             `json:"scan_id"`
	State       string             `json:"state"`
	TimedOut    bool               `json:"timed_out"`
	Profile     string             `json:"profile"`
	DurationMS  int64              `json:"duration_ms"`
	Total       int                `json:"total_findings"`
	Comparison  comparisonJSON     `json:"comparison"`
	Analyzers   map[string]string  `json:"analyzers"`
	Diagnostics []editorDiagnostic `json:"diagnostics"`
}

type editorDiagnostic struct {
	File        string             `json:"file"`
	Line        int                `json:"line"`
	Column      int                `json:"column"`
	Severity    analyzers.Severity `json:"severity"`
	Analyzer    string             `json:"analyzer"`
	Rule        string             `json:"rule"`
	Title       string             `json:"title"`
	Fingerprint string             `json:"fingerprint"`
}

func writeDiagnostics(w io.Writer, s scanSummary) error {
	snapshot := diagnosticSnapshot{
		ScanID: s.scanID, State: s.state, TimedOut: s.timedOut, Profile: s.profile,
		DurationMS: s.duration().Milliseconds(), Total: len(s.findings),
		Comparison:  comparisonJSON{Available: s.hasPrevious, New: s.newCount, Fixed: s.fixedCount, Persistent: s.persistent},
		Analyzers:   make(map[string]string, len(s.runs)),
		Diagnostics: make([]editorDiagnostic, 0, len(s.findings)),
	}
	for _, run := range s.runs {
		snapshot.Analyzers[run.AnalyzerID] = run.State
	}
	for _, f := range s.findings {
		file := filepath.ToSlash(f.RelativePath)
		if !filepath.IsLocal(file) || file == "." || strings.ContainsAny(file, ":\\") ||
			filepath.ToSlash(filepath.Clean(file)) != file || terminalSafe(file) != file || redact.Credentials(file) != file {
			continue
		}
		snapshot.Diagnostics = append(snapshot.Diagnostics, editorDiagnostic{
			File: file, Line: max(1, f.StartLine), Column: max(1, f.StartColumn), Severity: f.Severity,
			Analyzer: f.AnalyzerID, Rule: terminalSafe(redact.Credentials(f.RuleID)),
			Title: terminalSafe(redact.Credentials(f.Title)), Fingerprint: f.Fingerprint,
		})
	}
	return json.NewEncoder(w).Encode(snapshot)
}
