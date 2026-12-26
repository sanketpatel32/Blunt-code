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
	for _, args := range [][]string{nil, {"--workspace", t.TempDir(), "--profile", "deep"}, {"--workspace", filepath.VolumeName(t.TempDir()) + string(filepath.Separator)}, {"--workspace", t.TempDir(), "extra"}} {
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
	if len(rpc("tools/list", nil)["tools"].([]any)) != 5 {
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
	isolated("claim_issue", nil, true)
	issue := a("claim_issue", nil, false)["issue"].(mcpObject)
	if issue["file"] != "package.json" || issue["rule"] != "duplicate-json-key" {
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
