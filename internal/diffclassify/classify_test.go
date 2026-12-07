package diffclassify

import (
	"math"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/gitx"
)

func testFinding(analyzerID, ruleID, path, message string, severity analyzers.Severity, startLine, endLine int) analyzers.Finding {
	finding := analyzers.Finding{
		AnalyzerID:   analyzerID,
		RuleID:       ruleID,
		Severity:     severity,
		Category:     analyzers.CategoryCorrectness,
		Message:      message,
		RelativePath: path,
		StartLine:    startLine,
		EndLine:      endLine,
	}
	finding.SetFingerprint()
	return finding
}

func storedFingerprints(findings []analyzers.Finding) []analyzers.Finding {
	out := append([]analyzers.Finding(nil), findings...)
	analyzers.SetFingerprints(out)
	return out
}

func changeMap(changes ...gitx.FileChange) map[string]gitx.FileChange {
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

func modifiedChange(path string) gitx.FileChange {
	return gitx.FileChange{Status: gitx.StatusModified, BasePath: path, HeadPath: path}
}

func addedChange(path string) gitx.FileChange {
	return gitx.FileChange{Status: gitx.StatusAdded, HeadPath: path}
}

func deletedChange(path string) gitx.FileChange {
	return gitx.FileChange{Status: gitx.StatusDeleted, BasePath: path}
}

type lineKey struct {
	side DiffSide
	path string
	line int
}

type lineMap map[lineKey]string

func (m lineMap) read(side DiffSide, path string, line int) (string, bool) {
	text, ok := m[lineKey{side: side, path: path, line: line}]
	return text, ok
}

func fileHunks(path string, hunks ...gitx.Hunk) []gitx.FileHunks {
	return []gitx.FileHunks{{BasePath: path, HeadPath: path, Hunks: hunks}}
}

func addedLinesHunks(path string, start, count int) []gitx.FileHunks {
	return fileHunks(path, gitx.Hunk{BaseStart: start, BaseCount: 0, HeadStart: start, HeadCount: count})
}

func successfulHeadCoverage(analyzerID string, evaluatedPaths ...string) Coverage {
	return Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{
		AnalyzerID:     analyzerID,
		Applicable:     true,
		Outcome:        OutcomeSucceeded,
		EvaluatedPaths: evaluatedPaths,
	}}}}
}

func requireHeadClass(t *testing.T, result DiffResult, index int, want DiffClass) {
	t.Helper()
	if len(result.Head) <= index {
		t.Fatalf("head result has %d rows, want index %d", len(result.Head), index)
	}
	if result.Head[index].Class != want {
		t.Fatalf("head[%d].Class = %q, want %q (row %#v)", index, result.Head[index].Class, want, result.Head[index])
	}
}

func requireBaseClass(t *testing.T, result DiffResult, index int, want DiffClass) {
	t.Helper()
	if len(result.Base) <= index {
		t.Fatalf("base result has %d rows, want index %d", len(result.Base), index)
	}
	if result.Base[index].Class != want {
		t.Fatalf("base[%d].Class = %q, want %q (row %#v)", index, result.Base[index].Class, want, result.Base[index])
	}
}

func TestClassifyExistingPreservesStoredV2Fingerprints(t *testing.T) {
	base := []analyzers.Finding{testFinding("ruff", "E501", "src/a.py", "line too long", analyzers.SeverityMedium, 2, 2)}
	head := []analyzers.Finding{testFinding("ruff", "E501", "src/a.py", "line too long", analyzers.SeverityMedium, 4, 4)}
	base[0].Fingerprint = "stored-base-v2"
	head[0].Fingerprint = "stored-head-v2"

	result := Classify(head, base, changeMap(modifiedChange("src/a.py")), nil, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
	if result.Head[0].Finding.Fingerprint != "stored-head-v2" {
		t.Fatalf("head fingerprint rewritten to %q", result.Head[0].Finding.Fingerprint)
	}
	if result.Head[0].MatchedBaseFingerprint != "stored-base-v2" {
		t.Fatalf("matched base fingerprint = %q, want stored-base-v2", result.Head[0].MatchedBaseFingerprint)
	}
	if result.Base[0].Finding.Fingerprint != "stored-base-v2" {
		t.Fatalf("base fingerprint rewritten to %q", result.Base[0].Finding.Fingerprint)
	}
}

func TestClassifyNewDuplicateAboveExisting(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 5, 5),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 1, 1),
		testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 6, 6),
	})
	lines := lineMap{
		{DiffSideHead, "main.py", 1}: "credential = value",
		{DiffSideBase, "main.py", 5}: "credential = value",
	}
	evidence := NewLineEvidence(addedLinesHunks("main.py", 1, 1), lines.read)

	result := Classify(head, base, changeMap(modifiedChange("main.py")), evidence, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	requireHeadClass(t, result, 1, DiffClassExisting)
	if result.Head[0].MatchedBaseFingerprint != "" {
		t.Fatalf("introduced duplicate carried base fingerprint %q", result.Head[0].MatchedBaseFingerprint)
	}
	if result.Head[1].MatchedBaseFingerprint != base[0].Fingerprint {
		t.Fatalf("existing duplicate matched fingerprint %q, want %q", result.Head[1].MatchedBaseFingerprint, base[0].Fingerprint)
	}
	if result.Head[0].Finding.Fingerprint != head[0].Fingerprint || result.Head[1].Finding.Fingerprint != head[1].Fingerprint {
		t.Fatal("stored head V2 fingerprints were rewritten")
	}
}

func TestClassifyReplacedSecretOnSameLineIsIntroduced(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("gitleaks-secrets", "generic-api-key", ".env", "generic-api-key: API key", analyzers.SeverityHigh, 10, 10),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("gitleaks-secrets", "generic-api-key", ".env", "generic-api-key: API key", analyzers.SeverityHigh, 10, 10),
	})
	lines := lineMap{
		{DiffSideBase, ".env", 10}: "API_KEY=old-synthetic-test-value",
		{DiffSideHead, ".env", 10}: "API_KEY=new-synthetic-test-value",
	}
	evidence := NewLineEvidence(fileHunks(".env", gitx.Hunk{BaseStart: 10, BaseCount: 1, HeadStart: 10, HeadCount: 1}), lines.read)
	coverage := successfulHeadCoverage("gitleaks-secrets", ".env")

	result := Classify(head, base, changeMap(modifiedChange(".env")), evidence, coverage, false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	requireBaseClass(t, result, 0, DiffClassFixed)
	if result.Head[0].MatchedBaseFingerprint != "" {
		t.Fatalf("replacement secret carried base fingerprint %q", result.Head[0].MatchedBaseFingerprint)
	}
}

func TestClassifyRejectsSeverityIncrease(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "S101", "main.py", "unsafe call", analyzers.SeverityMedium, 3, 3),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "S101", "main.py", "unsafe call", analyzers.SeverityHigh, 3, 3),
	})
	lines := lineMap{
		{DiffSideBase, "main.py", 3}: "unsafe()",
		{DiffSideHead, "main.py", 3}: "unsafe()",
	}
	evidence := NewLineEvidence(fileHunks("main.py", gitx.Hunk{BaseStart: 3, BaseCount: 1, HeadStart: 3, HeadCount: 1}), lines.read)

	result := Classify(head, base, changeMap(modifiedChange("main.py")), evidence, successfulHeadCoverage("ruff", "main.py"), false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	requireBaseClass(t, result, 0, DiffClassFixed)
}

func TestClassifyRenameWithDuplicates(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "DUP", "old.py", "duplicate issue", analyzers.SeverityLow, 3, 3),
		testFinding("ruff", "DUP", "old.py", "duplicate issue", analyzers.SeverityLow, 8, 8),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "DUP", "new.py", "duplicate issue", analyzers.SeverityLow, 3, 3),
		testFinding("ruff", "DUP", "new.py", "duplicate issue", analyzers.SeverityLow, 8, 8),
	})
	changes := changeMap(gitx.FileChange{Status: gitx.StatusRenamed, BasePath: "old.py", HeadPath: "new.py"})

	result := Classify(head, base, changes, nil, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
	requireHeadClass(t, result, 1, DiffClassExisting)
	if result.Head[0].MatchedBaseFingerprint != base[0].Fingerprint || result.Head[1].MatchedBaseFingerprint != base[1].Fingerprint {
		t.Fatalf("duplicate rename matches = %q, %q; want %q, %q", result.Head[0].MatchedBaseFingerprint, result.Head[1].MatchedBaseFingerprint, base[0].Fingerprint, base[1].Fingerprint)
	}
	if result.Base[0].Finding.RelativePath != "old.py" || result.Base[1].Finding.RelativePath != "old.py" {
		t.Fatalf("base output paths were rewritten: %#v", result.Base)
	}
}

func TestClassifyRenameEvidenceReadsBaseOriginalPath(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "old.py", "line too long", analyzers.SeverityMedium, 7, 7),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "new.py", "line too long", analyzers.SeverityMedium, 9, 9),
	})
	lines := lineMap{
		{DiffSideBase, "old.py", 7}: "same logical line",
		{DiffSideHead, "new.py", 9}: "same logical line",
	}
	hunks := []gitx.FileHunks{{BasePath: "old.py", HeadPath: "new.py", Hunks: []gitx.Hunk{{BaseStart: 7, BaseCount: 1, HeadStart: 9, HeadCount: 1}}}}
	changes := changeMap(gitx.FileChange{Status: gitx.StatusRenamed, BasePath: "old.py", HeadPath: "new.py"})

	result := Classify(head, base, changes, NewLineEvidence(hunks, lines.read), Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
}

func TestClassifyTouchedMovedFindingMatchesIdenticalLineEvidence(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 5, 5),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 6, 6),
	})
	lines := lineMap{
		{DiffSideBase, "main.py", 5}: "same logical line",
		{DiffSideHead, "main.py", 6}: "same logical line",
	}
	evidence := NewLineEvidence(fileHunks("main.py", gitx.Hunk{BaseStart: 5, BaseCount: 0, HeadStart: 6, HeadCount: 1}), lines.read)

	result := Classify(head, base, changeMap(modifiedChange("main.py")), evidence, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
}

func TestClassifyMultilineRangeEvidenceUsesTouchedLines(t *testing.T) {
	newPair := func() ([]analyzers.Finding, []analyzers.Finding) {
		base := storedFingerprints([]analyzers.Finding{
			testFinding("checkov", "CKV_AWS_1", "main.tf", "unsafe block", analyzers.SeverityHigh, 8, 9),
		})
		head := storedFingerprints([]analyzers.Finding{
			testFinding("checkov", "CKV_AWS_1", "main.tf", "unsafe block", analyzers.SeverityHigh, 10, 11),
		})
		return head, base
	}
	hunks := fileHunks("main.tf", gitx.Hunk{BaseStart: 9, BaseCount: 1, HeadStart: 11, HeadCount: 1})
	changes := changeMap(modifiedChange("main.tf"))

	t.Run("identical touched endpoint matches despite unavailable untouched line", func(t *testing.T) {
		head, base := newPair()
		lines := lineMap{
			{DiffSideBase, "main.tf", 9}:  "same endpoint",
			{DiffSideHead, "main.tf", 11}: "same endpoint",
		}
		result := Classify(head, base, changes, NewLineEvidence(hunks, lines.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassExisting)
	})

	t.Run("different touched endpoint does not match", func(t *testing.T) {
		head, base := newPair()
		lines := lineMap{
			{DiffSideBase, "main.tf", 9}:  "old endpoint",
			{DiffSideHead, "main.tf", 11}: "new endpoint",
		}
		result := Classify(head, base, changes, NewLineEvidence(hunks, lines.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
	})
}

func TestClassifyHugeReportedRangeUsesOnlyHunkEvidence(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 1, math.MaxInt),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 1, math.MaxInt),
	})
	lines := lineMap{
		{DiffSideBase, "main.py", 2}: "same logical line",
		{DiffSideHead, "main.py", 2}: "same logical line",
	}
	reads := 0
	read := func(side DiffSide, path string, line int) (string, bool) {
		reads++
		return lines.read(side, path, line)
	}
	hunks := fileHunks("main.py", gitx.Hunk{BaseStart: 2, BaseCount: 1, HeadStart: 2, HeadCount: 1})

	result := Classify(head, base, changeMap(modifiedChange("main.py")), NewLineEvidence(hunks, read), Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
	if reads != 2 {
		t.Fatalf("line reads = %d, want only the head and base touched-line reads", reads)
	}
}

func TestClassifyFullyTouchedRangeEvidenceBound(t *testing.T) {
	newPair := func(start, end int) ([]analyzers.Finding, []analyzers.Finding) {
		base := storedFingerprints([]analyzers.Finding{
			testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, start, end),
		})
		head := storedFingerprints([]analyzers.Finding{
			testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, start, end),
		})
		return head, base
	}
	newEvidence := func() ([]gitx.FileHunks, *int) {
		reads := 0
		return []gitx.FileHunks{{BasePath: "main.py", HeadPath: "main.py", FullyTouched: true}}, &reads
	}

	t.Run("small range still compares every line", func(t *testing.T) {
		head, base := newPair(2, 3)
		hunks, reads := newEvidence()
		lines := lineMap{
			{DiffSideBase, "main.py", 2}: "same first",
			{DiffSideBase, "main.py", 3}: "same second",
			{DiffSideHead, "main.py", 2}: "same first",
			{DiffSideHead, "main.py", 3}: "same second",
		}
		read := func(side DiffSide, path string, line int) (string, bool) {
			*reads++
			return lines.read(side, path, line)
		}
		result := Classify(head, base, changeMap(modifiedChange("main.py")), NewLineEvidence(hunks, read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassExisting)
	})

	t.Run("huge range fails closed", func(t *testing.T) {
		head, base := newPair(1, math.MaxInt)
		hunks, reads := newEvidence()
		read := func(DiffSide, string, int) (string, bool) {
			*reads++
			return "same", true
		}
		result := Classify(head, base, changeMap(modifiedChange("main.py")), NewLineEvidence(hunks, read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
		if *reads != 0 {
			t.Fatalf("line reads = %d, want no reads for an unbounded fully-touched range", *reads)
		}
	})
}

func TestClassifyHugeReportedRangeUnknownEvidenceFailsClosed(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 1, math.MaxInt),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 1, math.MaxInt),
	})
	evidence := &countingEvidence{}

	result := Classify(head, base, changeMap(modifiedChange("main.py")), evidence, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	if evidence.touchedCalls != 1 {
		t.Fatalf("touched calls = %d, want only the initial range probe", evidence.touchedCalls)
	}
	if evidence.lineCalls != 0 {
		t.Fatalf("line calls = %d, want no line reads for an unbounded unknown range", evidence.lineCalls)
	}
}

func TestClassifyDeletedFileIsFixedWithoutHeadCoverage(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "F401", "deleted.py", "unused import", analyzers.SeverityLow, 1, 1),
	})

	result := Classify(nil, base, changeMap(deletedChange("deleted.py")), nil, Coverage{}, false)

	requireBaseClass(t, result, 0, DiffClassFixed)
	if result.Incomplete {
		t.Fatal("delete-only input must not be incomplete merely because the head analyzer had no input")
	}
	if got := result.Verdict(false); got != DiffVerdictPass {
		t.Fatalf("verdict = %q, want pass", got)
	}
}

func TestClassifyLinelessOSVFindingOnDependencyInput(t *testing.T) {
	newOSV := testFinding("osv-dependencies", "CVE-2026-0001", "package-lock.json", "lodash is vulnerable", analyzers.SeverityHigh, 0, 0)

	t.Run("new on modified lockfile is introduced", func(t *testing.T) {
		result := Classify([]analyzers.Finding{newOSV}, nil, changeMap(modifiedChange("package-lock.json")), nil, Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
	})

	t.Run("new on scanned dependency input is introduced", func(t *testing.T) {
		result := Classify([]analyzers.Finding{newOSV}, nil, nil, nil, Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
	})

	t.Run("unchanged vulnerability still matches existing", func(t *testing.T) {
		base := []analyzers.Finding{newOSV}
		head := []analyzers.Finding{newOSV}
		result := Classify(head, base, changeMap(modifiedChange("package-lock.json")), nil, Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassExisting)
	})
}

func TestClassifyProjectLicensePath(t *testing.T) {
	licenseFinding := testFinding("license-scan", "license-copyleft-gpl", ".", "project uses GPL", analyzers.SeverityMedium, 0, 0)

	for _, tc := range []struct {
		name             string
		manifestsChanged bool
		want             DiffClass
	}{
		{name: "manifest unchanged is related", manifestsChanged: false, want: DiffClassRelated},
		{name: "manifest changed is introduced", manifestsChanged: true, want: DiffClassIntroduced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result := Classify([]analyzers.Finding{licenseFinding}, nil, nil, nil, Coverage{}, tc.manifestsChanged)
			requireHeadClass(t, result, 0, tc.want)
		})
	}
}

type countingEvidence struct {
	touchedCalls int
	lineCalls    int
}

func (e *countingEvidence) Touched(string, int, int) bool {
	e.touchedCalls++
	return true
}

func (e *countingEvidence) Line(DiffSide, string, int) (string, bool) {
	e.lineCalls++
	return "same", true
}

type recordingEvidence struct {
	starts []int
	ends   []int
	lines  lineMap
}

func (e *recordingEvidence) Touched(path string, startLine, endLine int) bool {
	e.starts = append(e.starts, startLine)
	e.ends = append(e.ends, endLine)
	return true
}

func (e *recordingEvidence) Line(side DiffSide, path string, line int) (string, bool) {
	return e.lines.read(side, path, line)
}

func TestClassifyNormalizesZeroEndLineToStartLine(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 4, 0),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 4, 0),
	})
	evidence := &recordingEvidence{lines: lineMap{
		{DiffSideBase, "main.py", 4}: "same",
		{DiffSideHead, "main.py", 4}: "same",
	}}

	result := Classify(head, base, changeMap(modifiedChange("main.py")), evidence, Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassExisting)
	if len(evidence.ends) == 0 || evidence.ends[0] != 4 {
		t.Fatalf("touched range end = %#v, want normalized end 4", evidence.ends)
	}
}

func TestClassifyDeleteOnlyHunkAnchorsTouchedLine(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "file.txt", "line too long", analyzers.SeverityMedium, 2, 2),
	})
	head := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "E501", "file.txt", "line too long", analyzers.SeverityMedium, 1, 1),
	})
	hunks := fileHunks("file.txt", gitx.Hunk{BaseStart: 2, BaseCount: 1, HeadStart: 1, HeadCount: 0})
	lines := lineMap{
		{DiffSideBase, "file.txt", 2}: "old issue text",
		{DiffSideHead, "file.txt", 1}: "different shifted text",
	}

	result := Classify(head, base, changeMap(modifiedChange("file.txt")), NewLineEvidence(hunks, lines.read), successfulHeadCoverage("ruff", "file.txt"), false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
}

func TestClassifySkippedOrRejectedChangedFileIsIncomplete(t *testing.T) {
	for _, reason := range []gitx.UncoveredReason{gitx.UncoveredOversized, gitx.UncoveredRejected} {
		t.Run(string(reason), func(t *testing.T) {
			coverage := Coverage{Head: SideCoverage{Uncovered: []gitx.UncoveredPath{{Path: "big.py", Reason: reason}}}}
			result := Classify(nil, nil, changeMap(modifiedChange("big.py")), nil, coverage, false)
			if !result.Incomplete {
				t.Fatalf("uncovered %s changed file did not make the result incomplete", reason)
			}
			if got := result.Verdict(false); got != DiffVerdictIncomplete {
				t.Fatalf("verdict = %q, want incomplete", got)
			}
		})
	}
}

func TestClassifyUnevaluatedChangedFileIsIncomplete(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "F401", "big.py", "unused import", analyzers.SeverityLow, 1, 1),
	})
	coverage := Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{
		AnalyzerID:       "ruff",
		Applicable:       true,
		Outcome:          OutcomeSucceeded,
		UnevaluatedPaths: []string{"big.py"},
	}}}}

	result := Classify(nil, base, changeMap(modifiedChange("big.py")), nil, coverage, false)

	if !result.Incomplete {
		t.Fatal("successful analyzer with an unevaluated changed file did not make the result incomplete")
	}
	requireBaseClass(t, result, 0, DiffClassNotEvaluated)
	if got := result.Verdict(false); got != DiffVerdictIncomplete {
		t.Fatalf("verdict = %q, want incomplete", got)
	}
}

func TestClassifyUnevaluatedPathsStayExplicit(t *testing.T) {
	changes := changeMap(modifiedChange("main.py"))

	t.Run("missing evaluated paths are not inferred as gaps", func(t *testing.T) {
		coverage := successfulHeadCoverage("ruff")
		result := Classify(nil, nil, changes, nil, coverage, false)
		if result.Incomplete {
			t.Fatal("missing evaluated paths were treated as an explicit coverage gap")
		}
	})

	t.Run("out of scope unevaluated path is not a gap", func(t *testing.T) {
		coverage := Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{
			AnalyzerID:       "ruff",
			Applicable:       true,
			Outcome:          OutcomeSucceeded,
			EvaluatedPaths:   []string{"main.py"},
			UnevaluatedPaths: []string{"other.py"},
		}}}}
		result := Classify(nil, nil, changes, nil, coverage, false)
		if result.Incomplete {
			t.Fatal("out-of-scope unevaluated path made the result incomplete")
		}
	})

	t.Run("inapplicable analyzer has no inputs to miss", func(t *testing.T) {
		coverage := Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{
			AnalyzerID:       "ruff",
			Applicable:       false,
			Outcome:          OutcomeSkipped,
			UnevaluatedPaths: []string{"main.py"},
		}}}}
		result := Classify(nil, nil, changes, nil, coverage, false)
		if result.Incomplete {
			t.Fatal("inapplicable analyzer made the result incomplete")
		}
	})
}

func TestClassifyApplicableAnalyzerFailuresAreIncomplete(t *testing.T) {
	for _, outcome := range []string{OutcomeFailed, OutcomeWarned, OutcomeSkipped, ""} {
		t.Run("outcome "+outcome, func(t *testing.T) {
			coverage := Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{AnalyzerID: "ruff", Applicable: true, Outcome: outcome}}}}
			result := Classify(nil, nil, changeMap(modifiedChange("main.py")), nil, coverage, false)
			if !result.Incomplete {
				t.Fatalf("applicable analyzer outcome %q did not make the result incomplete", outcome)
			}
		})
	}

	t.Run("base side failure also incomplete", func(t *testing.T) {
		coverage := Coverage{Base: SideCoverage{Analyzers: []AnalyzerCoverage{{AnalyzerID: "ruff", Applicable: true, Outcome: OutcomeWarned}}}}
		result := Classify(nil, nil, changeMap(modifiedChange("main.py")), nil, coverage, false)
		if !result.Incomplete {
			t.Fatal("base-side applicable warned analyzer did not make the result incomplete")
		}
	})
}

func TestClassifySingleLanguageAndDeleteOnlyDiffsIgnoreInapplicableAnalyzers(t *testing.T) {
	t.Run("single language", func(t *testing.T) {
		coverage := Coverage{
			Base: SideCoverage{Analyzers: []AnalyzerCoverage{
				{AnalyzerID: "ruff", Applicable: true, Outcome: OutcomeSucceeded, EvaluatedPaths: []string{"main.py"}},
				{AnalyzerID: "biome", Applicable: false, Outcome: OutcomeSkipped},
			}},
			Head: SideCoverage{Analyzers: []AnalyzerCoverage{
				{AnalyzerID: "ruff", Applicable: true, Outcome: OutcomeSucceeded, EvaluatedPaths: []string{"main.py"}},
				{AnalyzerID: "biome", Applicable: false, Outcome: OutcomeSkipped},
			}},
		}
		result := Classify(nil, nil, changeMap(modifiedChange("main.py")), nil, coverage, false)
		if result.Incomplete {
			t.Fatal("inapplicable JavaScript analyzer made a Python-only diff incomplete")
		}
	})

	t.Run("delete only", func(t *testing.T) {
		base := storedFingerprints([]analyzers.Finding{
			testFinding("ruff", "F401", "deleted.py", "unused import", analyzers.SeverityLow, 1, 1),
		})
		coverage := Coverage{
			Base: SideCoverage{Analyzers: []AnalyzerCoverage{{AnalyzerID: "ruff", Applicable: true, Outcome: OutcomeSucceeded, EvaluatedPaths: []string{"deleted.py"}}}},
			Head: SideCoverage{Analyzers: []AnalyzerCoverage{{AnalyzerID: "ruff", Applicable: false, Outcome: OutcomeSkipped}}},
		}
		result := Classify(nil, base, changeMap(deletedChange("deleted.py")), nil, coverage, false)
		if result.Incomplete {
			t.Fatal("delete-only diff became incomplete when head analyzers had nothing to do")
		}
		requireBaseClass(t, result, 0, DiffClassFixed)
		if got := result.Verdict(false); got != DiffVerdictPass {
			t.Fatalf("verdict = %q, want pass", got)
		}
	})
}

func TestClassifyFixedRequiresSameAnalyzerSuccessfulHeadCoverage(t *testing.T) {
	baseFinding := func() []analyzers.Finding {
		return storedFingerprints([]analyzers.Finding{
			testFinding("ruff", "F401", "main.py", "unused import", analyzers.SeverityLow, 1, 1),
		})
	}
	changes := changeMap(modifiedChange("main.py"))

	t.Run("same analyzer evaluated path is fixed", func(t *testing.T) {
		result := Classify(nil, baseFinding(), changes, nil, successfulHeadCoverage("ruff", "main.py"), false)
		requireBaseClass(t, result, 0, DiffClassFixed)
	})

	t.Run("same analyzer did not evaluate path is not evaluated", func(t *testing.T) {
		result := Classify(nil, baseFinding(), changes, nil, successfulHeadCoverage("ruff", "other.py"), false)
		requireBaseClass(t, result, 0, DiffClassNotEvaluated)
	})

	t.Run("missing analyzer coverage is not evaluated", func(t *testing.T) {
		result := Classify(nil, baseFinding(), changes, nil, Coverage{}, false)
		requireBaseClass(t, result, 0, DiffClassNotEvaluated)
	})

	t.Run("other analyzer success is not enough", func(t *testing.T) {
		result := Classify(nil, baseFinding(), changes, nil, successfulHeadCoverage("biome", "main.py"), false)
		requireBaseClass(t, result, 0, DiffClassNotEvaluated)
	})

	t.Run("warned analyzer is not successful", func(t *testing.T) {
		coverage := Coverage{Head: SideCoverage{Analyzers: []AnalyzerCoverage{{AnalyzerID: "ruff", Applicable: true, Outcome: OutcomeWarned, EvaluatedPaths: []string{"main.py"}}}}}
		result := Classify(nil, baseFinding(), changes, nil, coverage, false)
		requireBaseClass(t, result, 0, DiffClassNotEvaluated)
	})
}

func TestClassifyFixedAfterRenameUsesHeadPath(t *testing.T) {
	base := storedFingerprints([]analyzers.Finding{
		testFinding("ruff", "F401", "old.py", "unused import", analyzers.SeverityLow, 1, 1),
	})
	changes := changeMap(gitx.FileChange{Status: gitx.StatusRenamed, BasePath: "old.py", HeadPath: "new.py"})

	result := Classify(nil, base, changes, nil, successfulHeadCoverage("ruff", "new.py"), false)
	requireBaseClass(t, result, 0, DiffClassFixed)

	result = Classify(nil, base, changes, nil, successfulHeadCoverage("ruff", "old.py"), false)
	requireBaseClass(t, result, 0, DiffClassNotEvaluated)
}

func TestClassifyRangeEndpointsAreInclusive(t *testing.T) {
	mk := func(start, end int) analyzers.Finding {
		return testFinding("ruff", "X", "main.py", "issue "+string(rune('a'+start)), analyzers.SeverityLow, start, end)
	}
	head := []analyzers.Finding{mk(4, 5), mk(7, 9), mk(1, 4), mk(8, 10)}
	hunks := fileHunks("main.py", gitx.Hunk{BaseStart: 5, BaseCount: 3, HeadStart: 5, HeadCount: 3})
	result := Classify(head, nil, changeMap(modifiedChange("main.py")), NewLineEvidence(hunks, nil), Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	requireHeadClass(t, result, 1, DiffClassIntroduced)
	requireHeadClass(t, result, 2, DiffClassRelated)
	requireHeadClass(t, result, 3, DiffClassRelated)
}

func TestClassifyUnknownLineEvidenceDiffersFromBlankEvidence(t *testing.T) {
	newPair := func() ([]analyzers.Finding, []analyzers.Finding) {
		base := storedFingerprints([]analyzers.Finding{testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 2, 2)})
		head := storedFingerprints([]analyzers.Finding{testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityMedium, 2, 2)})
		return head, base
	}
	hunks := fileHunks("main.py", gitx.Hunk{BaseStart: 2, BaseCount: 1, HeadStart: 2, HeadCount: 1})
	changes := changeMap(modifiedChange("main.py"))

	t.Run("equal blank lines match", func(t *testing.T) {
		head, base := newPair()
		lines := lineMap{
			{DiffSideBase, "main.py", 2}: "",
			{DiffSideHead, "main.py", 2}: "",
		}
		result := Classify(head, base, changes, NewLineEvidence(hunks, lines.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassExisting)
	})

	t.Run("unknown on both sides is not equality", func(t *testing.T) {
		head, base := newPair()
		result := Classify(head, base, changes, NewLineEvidence(hunks, lineMap{}.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
	})

	t.Run("unknown is not equal to blank", func(t *testing.T) {
		head, base := newPair()
		lines := lineMap{{DiffSideHead, "main.py", 2}: ""}
		result := Classify(head, base, changes, NewLineEvidence(hunks, lines.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
	})
}

func TestClassifySuppressedBaselineDoesNotCarryToIntroduced(t *testing.T) {
	t.Run("new duplicate above suppressed finding", func(t *testing.T) {
		base := storedFingerprints([]analyzers.Finding{
			testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 5, 5),
		})
		base[0].Status = "suppressed"
		head := storedFingerprints([]analyzers.Finding{
			testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 1, 1),
			testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 6, 6),
		})
		lines := lineMap{
			{DiffSideHead, "main.py", 1}: "credential = value",
			{DiffSideBase, "main.py", 5}: "credential = value",
		}
		result := Classify(head, base, changeMap(modifiedChange("main.py")), NewLineEvidence(addedLinesHunks("main.py", 1, 1), lines.read), Coverage{}, false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
		requireHeadClass(t, result, 1, DiffClassExisting)
		if result.Head[0].Finding.Status == "suppressed" || result.Head[0].MatchedBaseFingerprint != "" {
			t.Fatalf("introduced duplicate inherited suppression state: %#v", result.Head[0])
		}
	})

	t.Run("real secret replaces suppressed fake one", func(t *testing.T) {
		base := storedFingerprints([]analyzers.Finding{
			testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 10, 10),
		})
		base[0].Status = "suppressed"
		head := storedFingerprints([]analyzers.Finding{
			testFinding("secrets", "hardcoded-token", "main.py", "hardcoded credential", analyzers.SeverityHigh, 10, 10),
		})
		lines := lineMap{
			{DiffSideBase, "main.py", 10}: "credential = fake-test-double",
			{DiffSideHead, "main.py", 10}: "credential = replacement-test-double",
		}
		hunks := fileHunks("main.py", gitx.Hunk{BaseStart: 10, BaseCount: 1, HeadStart: 10, HeadCount: 1})
		result := Classify(head, base, changeMap(modifiedChange("main.py")), NewLineEvidence(hunks, lines.read), successfulHeadCoverage("secrets", "main.py"), false)
		requireHeadClass(t, result, 0, DiffClassIntroduced)
		if result.Head[0].Finding.Status == "suppressed" || result.Head[0].MatchedBaseFingerprint != "" {
			t.Fatalf("replacement secret inherited suppression state: %#v", result.Head[0])
		}
	})
}

func TestClassifyAddedAndUnchangedUnmatchedTiers(t *testing.T) {
	head := []analyzers.Finding{
		testFinding("ruff", "E501", "added.py", "line too long", analyzers.SeverityLow, 1, 1),
		testFinding("ruff", "E501", "main.py", "line too long", analyzers.SeverityLow, 20, 20),
	}
	changes := changeMap(addedChange("added.py"), modifiedChange("main.py"))
	hunks := fileHunks("main.py", gitx.Hunk{BaseStart: 1, BaseCount: 1, HeadStart: 1, HeadCount: 1})

	result := Classify(head, nil, changes, NewLineEvidence(hunks, nil), Coverage{}, false)

	requireHeadClass(t, result, 0, DiffClassIntroduced)
	requireHeadClass(t, result, 1, DiffClassRelated)
}

func TestNormalizeDiffPathIsOSIndependent(t *testing.T) {
	for input, want := range map[string]string{
		".":               "",
		"./src//a.py":     "src/a.py",
		`src\a.py`:        "src/a.py",
		"src/../src/a.py": "src/a.py",
	} {
		if got := normalizeDiffPath(input); got != want {
			t.Errorf("normalizeDiffPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestLineEvidenceNormalizesLineTerminatorsOnly(t *testing.T) {
	evidence := NewLineEvidence(nil, func(DiffSide, string, int) (string, bool) {
		return "  content\r\n", true
	})
	got, ok := evidence.Line(DiffSideHead, "main.py", 1)
	if !ok || got != "  content" {
		t.Fatalf("line evidence = %q, %v; want indentation preserved and terminator removed", got, ok)
	}
}

func TestDiffResultVerdictPriority(t *testing.T) {
	if got := (DiffResult{Incomplete: true, Counts: DiffCounts{Introduced: 1}}).Verdict(true); got != DiffVerdictIncomplete {
		t.Fatalf("incomplete verdict = %q", got)
	}
	if got := (DiffResult{Counts: DiffCounts{Introduced: 1}}).Verdict(true); got != DiffVerdictBlock {
		t.Fatalf("blocked verdict = %q", got)
	}
	if got := (DiffResult{Counts: DiffCounts{Introduced: 1}}).Verdict(false); got != DiffVerdictWarn {
		t.Fatalf("introduced verdict = %q", got)
	}
	if got := (DiffResult{Counts: DiffCounts{Related: 1}}).Verdict(false); got != DiffVerdictWarn {
		t.Fatalf("related verdict = %q", got)
	}
	if got := (DiffResult{}).Verdict(false); got != DiffVerdictPass {
		t.Fatalf("empty verdict = %q", got)
	}
}
