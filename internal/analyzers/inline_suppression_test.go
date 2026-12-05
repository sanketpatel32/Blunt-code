package analyzers

import (
	"strings"
	"testing"
)

func TestScanInlineSuppressionsReportsOnlyMarkersOnTouchedLines(t *testing.T) {
	content := []byte(strings.Join([]string{
		"console.log('untouched') // biome-ignore lint/suspicious/noConsoleLog: old",
		"resource \"aws_s3_bucket\" \"x\" {} # trivy:ignore:AVD-AWS-0000",
		"# checkov:skip=CKV_AWS_1: fixture",
		"# no marker here",
	}, "\n"))
	got := ScanInlineSuppressions(`iac\main.tf`, content, map[int]bool{2: true, 3: true}, UntrustedInlineSuppressionMarkers)
	if len(got) != 2 {
		t.Fatalf("findings = %#v, want trivy and checkov only", got)
	}
	if got[0].RelativePath != "iac/main.tf" || got[0].StartLine != 2 || got[0].Metadata["marker"] != "trivy:ignore:" {
		t.Fatalf("first finding = %#v", got[0])
	}
	if got[1].StartLine != 3 || got[1].Metadata["marker"] != "checkov:skip=" {
		t.Fatalf("second finding = %#v", got[1])
	}
	for _, finding := range got {
		if finding.AnalyzerID != UntrustedPolicyAnalyzerID || finding.RuleID != InlineSuppressionAddedRuleID || finding.Severity != SeverityMedium || finding.Fingerprint == "" {
			t.Fatalf("finding contract incomplete: %#v", finding)
		}
	}
}

func TestScanInlineSuppressionsIsPureAndDeterministic(t *testing.T) {
	content := []byte("// biome-ignore lint/a: fixture\n// biome-ignore lint/b: fixture\n")
	touched := map[int]bool{1: true, 2: true}
	first := ScanInlineSuppressions("app.js", content, touched, []string{"biome-ignore"})
	second := ScanInlineSuppressions("app.js", content, touched, []string{"biome-ignore"})
	if len(first) != 2 || len(second) != 2 || first[0].Fingerprint != second[0].Fingerprint || first[0].StartLine != 1 || first[1].StartLine != 2 {
		t.Fatalf("non-deterministic or incomplete findings: %#v vs %#v", first, second)
	}
	if got := ScanInlineSuppressions("app.js", content, nil, []string{"biome-ignore"}); len(got) != 0 {
		t.Fatalf("nil touched lines produced %#v", got)
	}
	if got := ScanInlineSuppressions("app.js", content, touched, nil); len(got) != 0 {
		t.Fatalf("nil markers produced %#v", got)
	}
}
