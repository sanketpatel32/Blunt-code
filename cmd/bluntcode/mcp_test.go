package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bluntcode/internal/database"
)

func TestMCPConcurrentFreshStart(t *testing.T) {
	data, root := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", data)
	t.Setenv("XDG_DATA_HOME", data)
	var clients sync.WaitGroup
	for range 4 {
		clients.Go(func() {
			var errOut bytes.Buffer
			if code := runMCP([]string{"--workspace", root}, strings.NewReader(""), io.Discard, &errOut); code != 0 {
				t.Errorf("concurrent start: %s", errOut.String())
			}
		})
	}
	clients.Wait()
	cli, closeDB, err := openDBOnly()
	if err != nil {
		t.Fatal(err)
	}
	defer closeDB()
	work, err := cli.db.Workspaces(t.Context())
	if err != nil || len(work) != 1 {
		t.Fatalf("expected one shared workspace, got %d: %v", len(work), err)
	}
}

func TestMCPRequiresProject(t *testing.T) {
	for _, args := range [][]string{nil, {"--workspace", t.TempDir(), "--profile", "invalid"}, {"--workspace", filepath.VolumeName(t.TempDir()) + string(filepath.Separator)}, {"--workspace", t.TempDir(), "extra"}} {
		var out bytes.Buffer
		if code := runMCP(args, strings.NewReader(""), &out, io.Discard); code != 2 || out.Len() != 0 {
			t.Fatalf("invalid args %v: code %d, stdout %s", args, code, out.String())
		}
	}
}

type mcpObject = map[string]any

// Exercise the real CLI, scanner, SQLite and stdio framing together without
// a browser, downloaded tools or a second MCP implementation in the binary.
func connectMCP(t *testing.T, root string) func(string, mcpObject, bool) mcpObject {
	t.Helper()
	in, send := io.Pipe()
	recv, out := io.Pipe()
	done := make(chan int, 1)
	var log bytes.Buffer
	go func() {
		code := runMCP([]string{"--workspace", root}, in, out, &log)
		out.Close()
		in.Close()
		done <- code
	}()
	t.Cleanup(func() {
		send.Close()
		recv.Close()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("MCP exited %d: %s", code, log.String())
			}
		case <-time.After(10 * time.Second):
			t.Error("MCP failed to stop")
		}
	})
	enc, dec := json.NewEncoder(send), json.NewDecoder(recv)
	id := 0
	rpc := func(method string, params mcpObject) mcpObject {
		t.Helper()
		id++
		if err := enc.Encode(mcpObject{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			ID     int
			Result mcpObject
			Error  any
		}
		if err := dec.Decode(&reply); err != nil || reply.ID != id || reply.Error != nil {
			t.Fatalf("%s: %+v %v", method, reply, err)
		}
		return reply.Result
	}
	if rpc("initialize", mcpObject{"protocolVersion": "2025-06-18"})["protocolVersion"] != "2025-06-18" {
		t.Fatal("protocol negotiation")
	}
	if err := enc.Encode(mcpObject{"jsonrpc": "2.0", "method": "notifications/initialized"}); err != nil {
		t.Fatal(err)
	}
	if len(rpc("tools/list", nil)["tools"].([]any)) != 8 {
		t.Fatal("tools/list")
	}
	return func(name string, args mcpObject, wantErr bool) mcpObject {
		t.Helper()
		result := rpc("tools/call", mcpObject{"name": name, "arguments": args})
		if (result["isError"] == true) != wantErr {
			t.Fatalf("%s: %+v", name, result)
		}
		if wantErr {
			return nil
		}
		return result["structuredContent"].(mcpObject)
	}
}

func TestMCPClaimAndVerify(t *testing.T) {
	paths := isolateDataDir(t)
	root := t.TempDir()
	file := filepath.Join(root, "package.json")
	save := func(data string) {
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	save(`{"name":"one","name":"two"}`)
	a, b := connectMCP(t, root), connectMCP(t, root)
	a("list_issues", nil, true)
	first := a("scan", nil, false)
	if len(first["issues"].([]any)) != 1 {
		t.Fatalf("scan: %v", first)
	}
	isolated := connectMCP(t, t.TempDir())
	isolated("list_findings", mcpObject{"scan_id": first["scan_id"]}, true)
	isolated("claim_issue", nil, true)
	issue := a("claim_issue", nil, false)["issue"].(mcpObject)
	if issue["file"] != "package.json" || issue["rule"] != "duplicate-json-key" || issue["first_line"] != float64(1) {
		t.Fatal(issue)
	}
	fp := mcpObject{"fingerprint": issue["fingerprint"]}
	a("claim_issue", fp, false)
	b("claim_issue", fp, true)
	b("release_issue", fp, true)
	b("verify_fix", fp, true)
	if len(b("list_issues", nil, false)["issues"].([]any)) != 0 {
		t.Fatal("another agent saw a claimed issue")
	}
	report := b("list_findings", mcpObject{"scan_id": first["scan_id"]}, false)
	if report["total_findings"] != float64(1) || report["findings"].([]any)[0].(mcpObject)["claimable"] != false {
		t.Fatal("claimed findings should remain visible in the report")
	}
	a("release_issue", fp, false)
	b("claim_issue", fp, false)
	// A stale client cannot remove a new owner's lease.
	db, err := database.Open(t.Context(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.SQL.Exec("UPDATE agent_claims SET expires_at=0"); err != nil {
		t.Fatal(err)
	}
	a("claim_issue", fp, false)
	b("release_issue", fp, true)
	verify := func(want string) {
		t.Helper()
		r := a("verify_fix", fp, false)
		if r["status"] != want || r["scan_id"] == first["scan_id"] {
			t.Fatalf("want %s, got %v", want, r)
		}
	}
	verify("still_present")
	save(`{"name":`)
	verify("unverified")
	save(`{"name":"one"}`)
	verify("verified")
	if len(a("list_issues", nil, false)["issues"].([]any)) != 0 {
		t.Fatal("fixed finding still listed")
	}
	a("verify_fix", fp, true)
}

func TestMCPIgnoreIsNotAFix(t *testing.T) {
	paths := isolateDataDir(t)
	root := t.TempDir()
	file := filepath.Join(root, "source.go")
	const conflict = "<<<<<<< ours\nvar x=1\n=======\nvar x=2\n>>>>>>> theirs\n"
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("package main\n" + conflict)
	a := connectMCP(t, root)
	a("scan", nil, false)
	issue := a("claim_issue", nil, false)["issue"].(mcpObject)
	fp := mcpObject{"fingerprint": issue["fingerprint"]}
	ctx := context.Background()
	db, err := database.Open(ctx, paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	work, err := db.Workspaces(ctx)
	if err != nil || len(work) != 1 {
		t.Fatalf("workspaces: %v %v", work, err)
	}
	if _, err := db.AddSuppression(ctx, work[0].ID, issue["fingerprint"].(string), "dismiss"); err != nil {
		t.Fatal(err)
	}
	if a("list_findings", nil, false)["total_findings"] != float64(0) {
		t.Fatal("dismissed finding visible")
	}
	if r := a("verify_fix", fp, false); r["status"] != "still_present" {
		t.Fatal(r)
	}
	write("package main\n// bluntcode:ignore merge-conflict\n" + conflict)
	if r := a("verify_fix", fp, false); r["status"] != "unverified" {
		t.Fatal(r)
	}
	write("package main\nvar x=1\n")
	if r := a("verify_fix", fp, false); r["status"] != "verified" {
		t.Fatal(r)
	}
}

func TestMCPFileReservationsAndPreview(t *testing.T) {
	paths := isolateDataDir(t)
	root := t.TempDir()
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, file), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("first.json", `{"x":1,"x":2}`)
	write("second.json", `{"y":1,"y":2}`)
	a, b := connectMCP(t, root), connectMCP(t, root)
	id := a("scan", nil, false)["scan_id"]
	db, err := database.Open(t.Context(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// A different rule in the same file must not be issued to a second
	// agent, even if it explicitly requests that fingerprint.
	other := strings.Repeat("d", 64)
	_, err = db.SQL.Exec(`INSERT INTO findings(id,scan_id,analyzer_run_id,analyzer_id,rule_id,fingerprint,severity,category,message,relative_path,start_line)
 SELECT ?,scan_id,analyzer_run_id,'correctness','other',?,'low','test','another rule',relative_path,1 FROM findings WHERE scan_id=? AND relative_path='first.json'`, database.NewID(), other, id)
	if err != nil {
		t.Fatal(err)
	}
	receipt := a("claim_issue", mcpObject{"file": "first.json", "severity": "medium", "analyzer": "correctness", "scan_id": id}, false)
	fp := mcpObject{"fingerprint": receipt["issue"].(mcpObject)["fingerprint"]}
	b("claim_issue", mcpObject{"fingerprint": other}, true)
	if len(b("list_issues", mcpObject{"file": "first.json"}, false)["issues"].([]any)) != 0 {
		t.Fatal("reserved file visible")
	}
	if len(b("list_findings", mcpObject{"file": "first.json"}, false)["findings"].([]any)) != 2 {
		t.Fatal("report incomplete")
	}
	if b("claim_issue", nil, false)["issue"].(mcpObject)["file"] != "second.json" {
		t.Fatal("agent didn't skip busy file")
	}
	claims := a("list_claims", nil, false)["claims"].([]any)
	if len(claims) != 2 || claims[0].(mcpObject)["mine"] == claims[1].(mcpObject)["mine"] {
		t.Fatal(claims)
	}
	b("check_fix", fp, true)
	preview := func(want string) {
		t.Helper()
		if r := a("check_fix", fp, false); r["status"] != want {
			t.Fatal(r)
		}
	}
	preview("unchanged")
	write("first.json", `{"x":1,"x":3}`)
	preview("still_present")
	write("first.json", `{"x":`)
	preview("unverified")
	write("first.json", `{"x":3}`)
	preview("ready")
	if a("list_issues", nil, false)["scan_id"] != id {
		t.Fatal("preview started a scan")
	}
	if r := a("verify_fix", fp, false); r["status"] != "verified" || r["reused_files"] != float64(1) {
		t.Fatal(r)
	}
	if len(b("list_claims", nil, false)["claims"].([]any)) != 1 {
		t.Fatal("wrong lease released")
	}
	a("claim_issue", mcpObject{"scan_id": id}, true)
}

func TestMCPRejectsStaleAndRegressiveFixes(t *testing.T) {
	isolateDataDir(t)
	root := t.TempDir()
	write := func(text string) {
		if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"x":`)
	a := connectMCP(t, root)
	first := a("scan", nil, false)
	write(`{"x":1}`)
	a("claim_issue", nil, true)
	write(`{"x":`)
	a("scan", mcpObject{"incremental": true}, false)
	a("claim_issue", mcpObject{"scan_id": first["scan_id"]}, true)
	fp := mcpObject{"fingerprint": a("claim_issue", nil, false)["issue"].(mcpObject)["fingerprint"]}
	write(`{"x":1,"x":2}`)
	if r := a("verify_fix", fp, false); r["status"] != "unverified" || r["new_in_file"] != float64(1) {
		t.Fatal(r)
	}
	write(`{"x":2}`)
	if r := a("verify_fix", fp, false); r["status"] != "verified" {
		t.Fatal(r)
	}
}

func TestMCPCompleteReport(t *testing.T) {
	paths := isolateDataDir(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "example.json"), []byte(`{"a":1,"a":2}`), 0600); err != nil {
		t.Fatal(err)
	}
	call := connectMCP(t, root)
	id := call("scan", nil, false)["scan_id"]
	db, err := database.Open(t.Context(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Simulate external diagnostics, repeated occurrences and a project-level
	// finding without starting a managed tool or using real credentials.
	for i, name := range []string{"secrets", "secrets", "license-scan"} {
		_, err := db.SQL.Exec(`INSERT INTO findings(id,scan_id,analyzer_run_id,analyzer_id,rule_id,fingerprint,severity,category,message,relative_path,start_line,remediation)
   SELECT ?,scan_id,analyzer_run_id,?,'example',?,'high','test','private example data',?,?,'private example data' FROM findings WHERE scan_id=? LIMIT 1`,
			database.NewID(), name, strings.Repeat([]string{"a", "a", "b"}[i], 64), []string{"example.json", "example.json", ""}[i], i+1, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	q := call("list_issues", nil, false)
	if rows := call("list_issues", mcpObject{"claimable_only": true}, false)["issues"].([]any); len(rows) != 1 || rows[0].(mcpObject)["analyzer"] != "correctness" {
		t.Fatal(rows)
	}
	if len(q["issues"].([]any)) != 3 || q["total_findings"] != float64(4) || len(q["analyzers"].([]any)) == 0 {
		t.Fatal(q)
	}
	args := mcpObject{"analyzer": "secrets", "severity": "high", "scan_id": id, "limit": 1}
	for i := 1; i <= 2; i++ {
		r := call("list_findings", args, false)
		rows := r["findings"].([]any)
		if len(rows) != 1 {
			t.Fatal(r)
		}
		item := rows[0].(mcpObject)
		data, _ := json.Marshal(item)
		if bytes.Contains(data, []byte("private example")) || item["line"] != float64(i) || item["claimable"] != false {
			t.Fatal(item)
		}
		if i == 1 {
			args["offset"] = r["next_offset"]
		} else if r["next_offset"] != nil {
			t.Fatal(r)
		}
	}
	call("claim_issue", mcpObject{"fingerprint": strings.Repeat("a", 64)}, true)
	if call("claim_issue", nil, false)["issue"].(mcpObject)["analyzer"] != "correctness" {
		t.Fatal("unexpected claim")
	}
	call("scan", nil, false)
	if call("list_findings", mcpObject{"scan_id": id}, false)["total_findings"] != float64(4) {
		t.Fatal("pinned scan changed")
	}
}
