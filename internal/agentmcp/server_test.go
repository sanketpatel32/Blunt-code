package agentmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/core"
	"bluntcode/internal/database"
)

func TestRejectUnsupportedArguments(t *testing.T) {
	for _, raw := range []string{
		`{"name":"scan","arguments":{"workspace":"../other"}}`,
		`{"name":"scan","arguments":{"profile":"deep"}}`,
		`{"name":"scan","arguments":{"incremental":"true"}}`,
		`{"name":"claim_issue","arguments":{"file":"../bad"}}`,
		`{"name":"check_fix","arguments":{}}`,
		`{"name":"list_claims","arguments":{"owner":"other"}}`,
		`{"name":"list_issues","arguments":{"limit":51}}`,
		`{"name":"list_issues","arguments":{"offset":-1}}`,
		`{"name":"list_issues","arguments":{"severity":"unknown"}}`,
		`{"name":"list_findings","arguments":{"analyzer":""}}`,
		`{"name":"list_findings","arguments":{"scan_id":false}}`,
		`{"name":"list_findings","arguments":{"offset":-1}}`,
		`{"name":"list_findings","arguments":{"workspace":"other"}}`,
		`{"name":"claim_issue","arguments":{"fingerprint":null}}`,
		`{"name":"release_issue","arguments":{"fingerprint":"abc"}}`,
		`{"name":"verify_fix","arguments":{}}`,
		`{"name":"shell","arguments":{}}`,
	} {
		if _, _, ok := parseCall(json.RawMessage(raw)); ok {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestFramingAndLifecycle(t *testing.T) {
	input := strings.Join([]string{
		"{",
		`{"jsonrpc":"2.0","id":0,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":"i","method":"initialize","params":{"protocolVersion":"future"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"notifications/unknown"}`,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"scan","arguments":{"path":"../"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"not_a_method"}`,
	}, "\n")
	var out bytes.Buffer
	if err := (&Server{}).Serve(t.Context(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := []string{`"code":-32700`, `"code":-32002`, protocol, `"id":3`, `"code":-32602`, `"code":-32601`}
	if len(lines) != len(want) {
		t.Fatalf("unexpected notification reply: %v", lines)
	}
	for i, v := range want {
		if !strings.Contains(lines[i], v) {
			t.Fatalf("want %s in %s", v, lines[i])
		}
	}
}

func TestPingAndCancelDuringScan(t *testing.T) {
	root := t.TempDir()
	db, err := database.Open(t.Context(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	work, err := db.CreateWorkspace(t.Context(), core.Workspace{Name: "fixture", RootPath: root})
	if err != nil {
		t.Fatal(err)
	}
	started, cancelled := make(chan struct{}), make(chan struct{})
	s := New(db, work, "local", func(ctx context.Context, _ bool) string { close(started); <-ctx.Done(); close(cancelled); return "" })
	in, send := io.Pipe()
	recv, out := io.Pipe()
	defer recv.Close()
	defer send.Close()
	done := make(chan error, 1)
	go func() { done <- s.Serve(t.Context(), in, out); out.Close() }()
	dec := json.NewDecoder(recv)
	rpc := func(line string, id int) {
		t.Helper()
		if _, err := io.WriteString(send, line+"\n"); err != nil {
			t.Fatal(err)
		}
		if id == 0 {
			return
		}
		var reply struct{ ID int }
		if err := dec.Decode(&reply); err != nil || reply.ID != id {
			t.Fatalf("want %d, got %v %v", id, reply, err)
		}
	}
	rpc(`{"jsonrpc":"2.0","method":"initialize","id":1,"params":{"protocolVersion":"2025-11-25"}}`, 1)
	rpc(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, 0)
	rpc(`{"jsonrpc":"2.0","method":"tools/call","id":2,"params":{"name":"scan"}}`, 0)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("scan did not start")
	}
	rpc(`{"jsonrpc":"2.0","method":"ping","id":3}`, 3)
	rpc(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":2}}`, 0)
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("scan did not stop")
	}
	rpc(`{"jsonrpc":"2.0","method":"ping","id":4}`, 4)
	send.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
