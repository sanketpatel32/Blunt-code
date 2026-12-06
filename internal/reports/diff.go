package reports

import (
	"encoding/json"
	"fmt"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

// DiffReport is the scan-level diff decision exports render. Counts derive
// from the rows in this report, so Existing-only dynamic suppression is
// reflected without a stale copied count.
type DiffReport struct {
	Verdict      string
	HeadSHA      string
	BaseSHA      string
	Source       string
	Introduced   int
	Related      int
	Existing     int
	Fixed        int
	NotEvaluated int
	Incomplete   bool
}

// DiffReportFor builds export metadata for one diff scan. It returns nil for
// full scans. The classifier's durable summary supplies only the incomplete
// bit; tier counts intentionally follow the rows passed to this report.
func DiffReportFor(scan core.Scan, findings []analyzers.Finding) *DiffReport {
	if scan.Kind != core.ScanKindDiff {
		return nil
	}
	diff := &DiffReport{Verdict: scan.DiffVerdict, HeadSHA: scan.HeadSHA, BaseSHA: scan.BaseSHA, Source: scan.DiffSource}
	if diff.Verdict == "" {
		diff.Verdict = "pass"
	}
	var summary struct {
		Incomplete bool `json:"incomplete"`
	}
	if json.Unmarshal([]byte(scan.DiffSummaryJSON), &summary) == nil {
		diff.Incomplete = summary.Incomplete
	}
	for _, finding := range findings {
		switch finding.DiffClass {
		case "introduced":
			diff.Introduced++
		case "related":
			diff.Related++
		case "existing":
			diff.Existing++
		case "fixed":
			diff.Fixed++
		case "not_evaluated":
			diff.NotEvaluated++
		}
	}
	return diff
}

// DiffMarkdown renders the diff/PR-report layout: verdict and coverage first,
// then the actionable Introduced tier, Related context, Fixed evidence, and
// finally the contextual Existing and NotEvaluated rows. It uses the same
// cell escaping as the full-scan Markdown tables.
func DiffMarkdown(m Model) string {
	d := m.Diff
	if d == nil {
		return Markdown(m)
	}
	var b strings.Builder
	b.WriteString("# Blunt Code Diff Scan - " + escape(m.WorkspaceName) + "\n\n")
	b.WriteString("**Verdict: " + escape(d.Verdict) + "**")
	if d.Incomplete {
		b.WriteString(" — incomplete coverage")
	}
	b.WriteString("\n\n")
	fmt.Fprintf(&b, "introduced %d · related %d · fixed %d · %s\n\n", d.Introduced, d.Related, d.Fixed, escape(d.Verdict))
	b.WriteString("| Base | Head | Source | Existing | Not evaluated |\n| :--- | :--- | :--- | ---: | ---: |\n")
	fmt.Fprintf(&b, "| %s | %s | %s | %d | %d |\n\n", cell(shortDigest(d.BaseSHA)), cell(shortDigest(d.HeadSHA)), cell(d.Source), d.Existing, d.NotEvaluated)
	findingsTable(&b, "Introduced Findings", diffTier(m.Findings, "introduced"))
	findingsTable(&b, "Related Findings", diffTier(m.Findings, "related"))
	findingsTable(&b, "Fixed Findings", diffTier(m.Findings, "fixed"))
	findingsTable(&b, "Existing Findings", diffTier(m.Findings, "existing"))
	findingsTable(&b, "Not Evaluated Findings", diffTier(m.Findings, "not_evaluated"))
	scanDetails(&b, m)
	analyzerSummary(&b, m)
	section(&b, "Warnings and Incomplete Analysis", bullet(m.Warnings, "None."))
	return b.String()
}

func diffTier(findings []analyzers.Finding, class string) []analyzers.Finding {
	out := make([]analyzers.Finding, 0)
	for _, finding := range findings {
		if finding.DiffClass == class {
			out = append(out, finding)
		}
	}
	return out
}
