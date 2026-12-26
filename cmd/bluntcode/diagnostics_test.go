package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
)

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
