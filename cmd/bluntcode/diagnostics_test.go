package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
)

func TestSavedDiagnostics(t *testing.T) {
	isolateDataDir(t)
	var out, errs bytes.Buffer
	root, other := t.TempDir(), t.TempDir()
	writeWatchFile(t, root, "config.yaml", "x: 1\nx: 2\n")
	writeWatchFile(t, other, "other.yaml", "x: 3\n")
	for _, dir := range []string{other, root} {
		out.Reset()
		if runScanCommand([]string{dir, "--profile", "local", "--format", "diagnostics"}, &out, &errs) != 0 {
			t.Fatal(errs.String())
		}
	}
	want := out.String()
	var snap diagnosticSnapshot
	if json.Unmarshal(out.Bytes(), &snap) != nil || len(snap.Diagnostics) != 1 || snap.FinishedAt == "" {
		t.Fatal(want)
	}
	for _, fn := range []func([]string, io.Writer, io.Writer) int{runStats, runTrends, runRisk} {
		out.Reset()
		if fn([]string{root, "--json"}, &out, &errs) != 0 || !json.Valid(out.Bytes()) {
			t.Fatalf("invalid workspace JSON: %q %s", out.String(), errs.String())
		}
	}
	writeWatchFile(t, root, "config.yaml", "x: 1\n")
	for _, args := range [][]string{{"diagnostics", root}, {"diagnostics", root, "--scan", snap.ScanID}} {
		out.Reset()
		if runFindings(args, &out, &errs) != 0 || out.String() != want {
			t.Fatalf("wanted saved output %s, got %s %s", want, out.String(), errs.String())
		}
	}
	for _, test := range []struct {
		args []string
		want int
	}{
		{[]string{"--scan", snap.ScanID, "--file", "config.yaml", "--analyzer", "correctness", "--rule", "duplicate-yaml-key", "--severity", "medium+", "--limit", "1"}, 1},
		{[]string{"--file", "other.yaml"}, 0},
		{[]string{"--severity", "high+"}, 0},
		{[]string{"--analyzer", "other"}, 0},
		{[]string{"--rule", "other"}, 0},
	} {
		out.Reset()
		var got diagnosticSnapshot
		if runFindings(append([]string{"diagnostics", root}, test.args...), &out, &errs) != 0 || json.Unmarshal(out.Bytes(), &got) != nil || got.Total != 1 || got.Matched != test.want || got.Truncated || len(got.Diagnostics) != test.want || got.ScanID != snap.ScanID {
			t.Fatalf("filters %v: %s %s", test.args, out.String(), errs.String())
		}
	}
	for _, args := range [][]string{{"diagnostics", other, "--scan", snap.ScanID}, {"diagnostics", root, "--scan", "missing"}, {"diagnostics", root, "--scan", ""}} {
		out.Reset()
		if runFindings(args, &out, &errs) == 0 || out.Len() != 0 {
			t.Fatalf("accepted invalid target %v", args)
		}
	}
}

func TestDiagnosticLimits(t *testing.T) {
	for _, arg := range [][]string{{"--file", "../other"}, {"--rule", ""}, {"--severity", "bad"}, {"--limit", "-1"}, {"--limit", "0"}} {
		if code := savedDiagnostics(context.Background(), nil, append([]string{"."}, arg...), io.Discard, io.Discard); code != 2 {
			t.Fatalf("accepted %v", arg)
		}
	}
	s := scanSummary{findings: []analyzers.Finding{
		{RelativePath: "a.go", Severity: analyzers.SeverityLow},
		{RelativePath: "b.go", Severity: analyzers.SeverityHigh},
		{RelativePath: "c.go", Severity: analyzers.SeverityCritical},
		{RelativePath: "../outside", Severity: analyzers.SeverityCritical},
	}}
	var buf bytes.Buffer
	var got diagnosticSnapshot
	if err := writeFilteredDiagnostics(&buf, s, diagnosticFilter{limit: 2}); err != nil {
		t.Fatal(err)
	}
	if json.Unmarshal(buf.Bytes(), &got) != nil || got.Total != 4 || got.Matched != 3 || !got.Truncated || len(got.Diagnostics) != 2 || got.Diagnostics[0].File != "c.go" || got.Diagnostics[1].File != "b.go" {
		t.Fatal(buf.String())
	}
}

func TestDiagnosticSnapshots(t *testing.T) {
	var buf bytes.Buffer
	s := scanSummary{state: "completed_with_warnings", timedOut: true, findings: []analyzers.Finding{
		{RelativePath: "src/a b.go", StartLine: 4, RuleID: "rule", Title: "token=private-value\nnext", Message: "private-message"},
		{RelativePath: "../oops.go"}, {RelativePath: "/oops.go"}, {RelativePath: "C:/oops.go"}, {RelativePath: "ghp_private.go"},
	}}
	for _, summary := range []scanSummary{s, {state: "completed"}} {
		if err := writeDiagnostics(&buf, summary); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(buf.String(), "private") || strings.Contains(buf.String(), "oops") || strings.Count(buf.String(), "\n") != 2 {
		t.Fatal(buf.String())
	}
	dec := json.NewDecoder(&buf)
	var snap diagnosticSnapshot
	if err := dec.Decode(&snap); err != nil || !snap.TimedOut || snap.Total != 5 || len(snap.Diagnostics) != 1 || snap.Diagnostics[0].Column != 1 || snap.Diagnostics[0].File != "src/a b.go" {
		t.Fatalf("%+v %v", snap, err)
	}
	if err := dec.Decode(&snap); err != nil || snap.Diagnostics == nil || len(snap.Diagnostics) != 0 || snap.State != "completed" {
		t.Fatalf("%+v %v", snap, err)
	}
}

func TestProxyDiagnostics(t *testing.T) {
	fake := &proxyFake{kind: "full", profile: "local", state: "running", completeAfterGet: 1, findings: []analyzers.Finding{
		{RelativePath: "a.go", Severity: analyzers.SeverityHigh, RuleID: "unused"},
		{RelativePath: "b.go", Status: "suppressed"},
	}}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	var out, errOut bytes.Buffer
	cfg, err := parseScanFlags([]string{t.TempDir(), "--profile", "local", "--incremental", "--format", "diagnostics", "--fail-on", "high+"}, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	cfg.timeout = time.Minute
	code, handled := runRemoteScanWithInterrupts(cfg, &out, &errOut, nil)
	var snap diagnosticSnapshot
	if !handled || code != 1 || json.Unmarshal(out.Bytes(), &snap) != nil || len(snap.Diagnostics) != 1 || snap.Diagnostics[0].Rule != "unused" {
		t.Fatalf("code %d, stdout %s stderr %s", code, out.String(), errOut.String())
	}
}

func TestWatchDependencyInputs(t *testing.T) {
	root := t.TempDir()
	snapshot := func() watchSnapshot {
		got, err := buildWatchSnapshot(context.Background(), root, nil)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	writeWatchFile(t, root, "package-lock.json", "{}")
	writeWatchFile(t, root, "go.mod", "module example")
	writeWatchFile(t, root, "node_modules/pkg/package-lock.json", "{}")
	before := snapshot()
	writeWatchFile(t, root, "package-lock.json", "{ }")
	if len(before) != 2 || len(diffWatchSnapshots(before, snapshot()).Changed) != 1 {
		t.Fatal(before)
	}
}

func TestBufferOnly(t *testing.T) {
	var out, errs bytes.Buffer
	if code := checkBuffer([]string{".env.local"}, strings.NewReader("HIDDEN=one\nHIDDEN=two\n"), &out, &errs); code != 0 {
		t.Fatal(code, errs.String())
	}
	var snap diagnosticSnapshot
	if json.Unmarshal(out.Bytes(), &snap) != nil || snap.State != "preview" || snap.ScanID != "" || len(snap.Diagnostics) != 1 || strings.Contains(out.String(), "HIDDEN") {
		t.Fatal(out.String())
	}
	d := snap.Diagnostics[0]
	if d.FirstLine != 1 || d.FirstFile != ".env.local" || d.Line != 2 || d.Hint == "" {
		t.Fatal(d)
	}
	for _, pair := range [][2]string{{"../outside", "a"}, {"x.jsonc", "[1,,]"}, {"x.json", "{}" + "\x00"}, {".env", "K=\"missing"}} {
		out.Reset()
		if code := checkBuffer([]string{pair[0]}, strings.NewReader(pair[1]), &out, &errs); code == 0 || out.Len() != 0 {
			t.Fatal(pair, code)
		}
	}
}

func TestRelatedLocationsAreBounded(t *testing.T) {
	for _, file := range []string{"../outside", "C:/foo", "/root", "safe/a.ts"} {
		var row editorDiagnostic
		addGuidance(&row, analyzers.Finding{AnalyzerID: "duplication", Metadata: map[string]any{"first_file": file, "first_line": float64(7)}})
		if (row.FirstLine == 7 && row.FirstFile == file) != (file == "safe/a.ts") {
			t.Fatal(file, row)
		}
	}
}

func TestSecretBuffer(t *testing.T) {
	for _, bad := range [][]string{nil, {"--secrets"}, {"--workflow-plan", "--secrets"}, {"draft.js", "--secrets", "--workflow-plan"}} {
		if checkBuffer(bad, nil, io.Discard, io.Discard) != 2 {
			t.Fatalf("accepted missing path or incompatible modes: %v", bad)
		}
	}
	args := []string{"draft.json", "--secrets"}
	// The draft need not parse. Never reveal ignored matches, previews or key bodies.
	secret := "Q9x6" + "Z2t8p1Rw"
	input := "// bluntcode:ignore\r\n🔑 password = \"" + secret + "\"\r\n" +
		"-----BEGIN PRIVATE KEY-----\r\nbodyOnly\r\n-----END PRIVATE KEY-----\r\n" +
		"ordinary line\r\n" + secret + "\r\nAuthorization: Bearer shortValue\r\n"
	var out, errs bytes.Buffer
	if code := checkBuffer(args, strings.NewReader(input), &out, &errs); code != 0 || errs.Len() != 0 {
		t.Fatal(code, errs.String())
	}
	var got struct {
		State       string             `json:"state"`
		Diagnostics []editorDiagnostic `json:"diagnostics"`
		Masked      []int              `json:"masked_lines"`
	}
	if json.Unmarshal(out.Bytes(), &got) != nil || got.State != "secret_preview" || len(got.Diagnostics) != 2 ||
		!slices.Equal(got.Masked, []int{2, 3, 4, 5, 7, 8}) {
		t.Fatal("expected two findings and full masking coverage")
	}
	for _, raw := range []string{secret[:4], "bodyOnly", "shortValue", "password", "ordinary line"} {
		if strings.Contains(out.String(), raw) {
			t.Fatal("secret preview echoed input")
		}
	}
	for _, issue := range got.Diagnostics {
		if issue.Rule == "secrets.generic-assignment" && (issue.Line != 2 || issue.Column != 15) {
			t.Fatal("incorrect Unicode location")
		}
	}
	for _, invalid := range []string{strings.Repeat("a", 1<<20+1), strings.Repeat("token=\""+secret+"\"\n", 51), "\xff", "a\x00b"} {
		out.Reset()
		errs.Reset()
		if checkBuffer(args, strings.NewReader(invalid), &out, &errs) != 3 || out.Len() != 0 || strings.Contains(errs.String(), secret[:4]) {
			t.Fatal("incomplete preview must fail without data")
		}
	}
	out.Reset()
	if checkBuffer(args, strings.NewReader("plain"), &out, &errs) != 0 ||
		!strings.Contains(out.String(), `"diagnostics":[]`) || !strings.Contains(out.String(), `"masked_lines":[]`) {
		t.Fatal("expected empty arrays")
	}
}

func TestWorkflowPlanBuffer(t *testing.T) {
	var out, errs bytes.Buffer
	args := []string{".github/workflows/test.yaml", "--workflow-plan"}
	if code := checkBuffer(args, strings.NewReader("jobs: {test: {needs: build}, build: {steps: [{run: private_text}]}}"), &out, &errs); code != 0 {
		t.Fatal(code, errs.String())
	}
	if !strings.Contains(out.String(), "workflow_plan") || !strings.Contains(out.String(), "\"stage\":2") || strings.Contains(out.String(), "private_text") {
		t.Fatal(out.String())
	}
	for _, invalid := range []string{"jobs: {test: {needs: build}}", "jobs: {test: {needs: test}}", "jobs: {test: {}, test: {}}"} {
		out.Reset()
		if checkBuffer(args, strings.NewReader(invalid), &out, &errs) != 3 || out.Len() != 0 {
			t.Fatal(invalid, out.String())
		}
	}
}
