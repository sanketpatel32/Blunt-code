package analyzers

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	UntrustedPolicyAnalyzerID    = "untrusted-policy"
	InlineSuppressionAddedRuleID = "inline-suppression-added"
)

var UntrustedInlineSuppressionMarkers = []string{"biome-ignore", "checkov:skip=", "trivy:ignore:"}

func ScanInlineSuppressions(relPath string, content []byte, touchedLines map[int]bool, markers []string) []Finding {
	if len(touchedLines) == 0 || len(markers) == 0 {
		return nil
	}
	relPath = strings.ReplaceAll(relPath, `\`, "/")
	findings := make([]Finding, 0)
	for index, line := range bytes.Split(content, []byte{'\n'}) {
		lineNumber := index + 1
		if !touchedLines[lineNumber] {
			continue
		}
		text := string(line)
		for _, marker := range markers {
			if marker == "" || !strings.Contains(text, marker) {
				continue
			}
			finding := Finding{
				AnalyzerID:   UntrustedPolicyAnalyzerID,
				RuleID:       InlineSuppressionAddedRuleID,
				Severity:     SeverityMedium,
				Category:     CategorySecurity,
				Title:        "Inline suppression added",
				Message:      fmt.Sprintf("Inline suppression marker %q appears on a touched line; review whether it hides findings.", marker),
				RelativePath: relPath,
				StartLine:    lineNumber,
				EndLine:      lineNumber,
				Metadata:     map[string]any{"marker": marker},
			}
			finding.SetFingerprint()
			findings = append(findings, finding)
		}
	}
	return findings
}
