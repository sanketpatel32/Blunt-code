package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/api"
	"bluntcode/internal/scans"
)

// proxyFake is the smallest stand-in for the app's loopback API that still
// exercises the real proxy HTTP flow: workspace creation, scan start/409,
// scan detail polling, findings pages, fixed-count lookup, events, and cancel.
type proxyFake struct {
	mu                sync.Mutex
	conflict          bool
	kind              string
	profile           string
	defaultProfile    string
	state             string
	completeAfterGet  int
	findings          []analyzers.Finding
	findingsPages     [][]analyzers.Finding
	findingsErrorPage int
	diffVerdict       string
	scanPosts         []string
	scanGets          int
	cancelCalls       int
	// PR endpoints: a zero status means the success reply.
	prScanStatus int
	prScanReply  string
	listStatus   int
	listReply    string
	listQuery    string
	// pr-comment: requests seen, and an optional refusal for posts.
	commentPosts  []string
	commentStatus int
	commentReply  string
}

func (f *proxyFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/meta":
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "test", "api_version": api.APIVersion})
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/workspaces":
		var input map[string]string
		_ = json.NewDecoder(r.Body).Decode(&input)
		f.mu.Lock()
		defaultProfile := f.defaultProfile
		f.mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "work-1", "name": "Demo", "root_path": input["root_path"], "default_profile": defaultProfile})
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/workspaces/work-1/diff-scans":
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.scanPosts = append(f.scanPosts, string(body))
		profile := f.profile
		f.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(proxyScanDetail("scan-1", "running", profile, "diff"))
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/workspaces/work-1/pr-scans":
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.scanPosts = append(f.scanPosts, string(body))
		status, reply, profile := f.prScanStatus, f.prScanReply, f.profile
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, reply)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(proxyScanDetail("scan-1", "running", profile, "diff"))
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/scans/scan-1/pr-comment":
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.commentPosts = append(f.commentPosts, string(body))
		status, reply := f.commentStatus, f.commentReply
		f.mu.Unlock()
		if strings.Contains(string(body), `"dry_run":true`) {
			fmt.Fprint(w, `{"body":"### Blunt Code PR scan\n","body_sha256":"`+strings.Repeat("c", 64)+`","posted":false,"pr_url":"https://github.com/acme/app/pull/7"}`)
			return
		}
		if status != 0 {
			w.WriteHeader(status)
			fmt.Fprint(w, reply)
			return
		}
		fmt.Fprint(w, `{"body":"x","body_sha256":"`+strings.Repeat("c", 64)+`","posted":true,"action":"created","comment_id":"5","pr_url":"https://github.com/acme/app/pull/7"}`)
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/workspaces/work-1/pull-requests":
		f.mu.Lock()
		f.listQuery = r.URL.RawQuery
		status, reply := f.listStatus, f.listReply
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
		}
		fmt.Fprint(w, reply)
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/workspaces/work-1/scans":
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.scanPosts = append(f.scanPosts, string(body))
		conflict := f.conflict
		profile := f.profile
		f.mu.Unlock()
		if conflict {
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"error":{"code":"SCAN_ALREADY_ACTIVE","message":"A scan is already active.","details":{"scan_id":"scan-1"}}}`)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(proxyScanDetail("scan-1", "running", profile, "full"))
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/scans/scan-1":
		f.mu.Lock()
		f.scanGets++
		gets := f.scanGets
		state := f.state
		if f.completeAfterGet > 0 && gets >= f.completeAfterGet {
			state = "completed"
		}
		kind, profile, verdict := f.kind, f.profile, f.diffVerdict
		f.mu.Unlock()
		payload := proxyScanDetail("scan-1", state, profile, kind)
		if kind == "diff" {
			payload["diff_verdict"] = verdict
		}
		_ = json.NewEncoder(w).Encode(payload)
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/scans/scan-1/findings":
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 {
			page = 1
		}
		f.mu.Lock()
		items := append([]analyzers.Finding(nil), f.findings...)
		hasNext := false
		if len(f.findingsPages) > 0 {
			items = nil
			if page <= len(f.findingsPages) {
				items = append([]analyzers.Finding(nil), f.findingsPages[page-1]...)
			}
			hasNext = page < len(f.findingsPages)
		}
		failPage := f.findingsErrorPage
		f.mu.Unlock()
		if failPage == page {
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":{"code":"FINDINGS_UNAVAILABLE","message":"findings unavailable"}}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "has_next": hasNext})
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/scans/scan-1/fixed":
		_ = json.NewEncoder(w).Encode(map[string]any{"comparison_available": false, "total_fixed": 0})
	case r.Method == http.MethodGet && r.URL.Path == "/api/v1/scans/scan-1/events":
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, ": connected\n\n")
	case r.Method == http.MethodPost && r.URL.Path == "/api/v1/scans/scan-1/cancel":
		f.mu.Lock()
		f.cancelCalls++
		f.state = "cancelled"
		f.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]string{"state": "cancelling"})
	default:
		http.NotFound(w, r)
	}
}

func proxyScanDetail(id, state, profile, kind string) map[string]any {
	payload := map[string]any{
		"id": id, "workspace_id": "work-1", "state": state, "profile": profile,
		"started_at": "2026-12-05T10:00:00Z", "new_count": 0, "analyzer_runs": []any{},
	}
	if kind != "" {
		payload["kind"] = kind
	}
	if state == "completed" || state == "completed_with_warnings" || state == "failed" || state == "cancelled" || state == "interrupted" {
		payload["finished_at"] = "2026-12-05T10:01:00Z"
	}
	return payload
}

func (f *proxyFake) counts() (scanGets, cancelCalls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scanGets, f.cancelCalls
}

func (f *proxyFake) scanPostCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.scanPosts)
}

func (f *proxyFake) currentState() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state
}

func pointProxyAt(t *testing.T, server *httptest.Server) {
	t.Helper()
	paths := isolateDataDir(t)
	portFile := filepath.Join(paths.DataDir, "server.port")
	if err := os.WriteFile(portFile, []byte(strconv.Itoa(portOfServer(t, server))), 0o600); err != nil {
		t.Fatal(err)
	}
}

func newProxyFakeServer(t *testing.T, fake *proxyFake) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	return server
}

// TestProxyConflictRefusesMismatchedOrOptionedScan pins the 409 contract:
// attach only happens after the fetched scan proves kind=full, the same
// effective profile, and a request carrying no execution-shaping options.
func TestProxyConflictRefusesMismatchedOrOptionedScan(t *testing.T) {
	cases := []struct {
		name    string
		kind    string
		profile string
		mutate  func(*scanConfig)
	}{
		{name: "diff kind", kind: "diff", profile: "standard"},
		{name: "missing kind proof", kind: "", profile: "standard"},
		{name: "profile mismatch", kind: "full", profile: "deep"},
		{name: "target option", kind: "full", profile: "pentest", mutate: func(cfg *scanConfig) {
			cfg.profile = "pentest"
			cfg.target = "http://127.0.0.1:3000"
		}},
		{name: "jobs option", kind: "full", profile: "standard", mutate: func(cfg *scanConfig) { cfg.jobs = 2 }},
		{name: "incremental option", kind: "full", profile: "standard", mutate: func(cfg *scanConfig) { cfg.incremental = true }},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			fake := &proxyFake{conflict: true, kind: item.kind, profile: item.profile, state: "running"}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10}
			if item.mutate != nil {
				item.mutate(&cfg)
			}
			var stdout, stderr bytes.Buffer
			code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
			if !handled || code != 3 {
				t.Fatalf("run = (%d, %v), want exit 3 handled", code, handled)
			}
			if got, want := stderr.String(), "bluntcode scan: another scan is running\n"; got != want {
				t.Fatalf("stderr = %q, want %q", got, want)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q", stdout.String())
			}
			scanGets, cancelCalls := fake.counts()
			if scanGets != 1 {
				t.Fatalf("scan detail GETs = %d, want exactly the attach proof", scanGets)
			}
			if cancelCalls != 0 {
				t.Fatalf("refused attach must never cancel, got %d cancel calls", cancelCalls)
			}
		})
	}
}

// TestProxyAttachInterruptDetachesWithoutCancelling pins the ownership rule:
// Ctrl+C on a client that only followed a 409 scan stops that client while
// the server-side scan is left running and no cancel request is posted.
func TestProxyAttachInterruptDetachesWithoutCancelling(t *testing.T) {
	fake := &proxyFake{conflict: true, kind: "full", profile: "standard", state: "running"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	interrupts := make(chan os.Signal, 1)
	cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10}
	var stdout, stderr bytes.Buffer
	type result struct {
		code    int
		handled bool
	}
	results := make(chan result, 1)
	go func() {
		code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, interrupts)
		results <- result{code: code, handled: handled}
	}()
	waitUntil(t, "the proxy attach proof", func() bool {
		scanGets, _ := fake.counts()
		return scanGets >= 1
	})
	interrupts <- os.Interrupt
	select {
	case got := <-results:
		if !got.handled || got.code != 130 {
			t.Fatalf("run = (%d, %v), want interrupt exit 130 handled", got.code, got.handled)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("attached client did not detach after interrupt")
	}
	_, cancelCalls := fake.counts()
	if cancelCalls != 0 {
		t.Fatalf("attached client posted %d cancel requests", cancelCalls)
	}
	if state := fake.currentState(); state != "running" {
		t.Fatalf("server scan state = %q, want still running", state)
	}
	if fake.scanPostCount() != 1 {
		t.Fatalf("scan start POSTs = %d, want 1", fake.scanPostCount())
	}
}

// TestProxyAttachTimeoutDetachesWithoutCancelling covers the other path that
// used to let an attached client cancel someone else's scan: --timeout bounds
// only how long this client follows the run.
func TestProxyAttachTimeoutDetachesWithoutCancelling(t *testing.T) {
	fake := &proxyFake{conflict: true, kind: "full", profile: "standard", state: "running"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: 5 * time.Millisecond, quiet: true, githubCap: 10}
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 3 {
		t.Fatalf("run = (%d, %v), want timeout detach exit 3 handled", code, handled)
	}
	_, cancelCalls := fake.counts()
	if cancelCalls != 0 {
		t.Fatalf("attached timeout posted %d cancel requests", cancelCalls)
	}
	if state := fake.currentState(); state != "running" {
		t.Fatalf("server scan state = %q, want still running", state)
	}
}

// TestProxyAttachGitHubFormatRendersClientSideAndGates proves --format github
// works while proxied even though the API has no github export route: the
// bytes come from fetched finalized findings and the shared reports renderer,
// --output keeps stdout free for the human summary, and the CI gate still
// resolves the process exit.
func TestProxyAttachGitHubFormatRendersClientSideAndGates(t *testing.T) {
	finding := analyzers.Finding{
		AnalyzerID: "ruff", RuleID: "F401", Severity: analyzers.SeverityHigh, Category: analyzers.CategoryCorrectness,
		Message: "unused import", RelativePath: "src/a.py", StartLine: 3, StartColumn: 7,
	}
	fake := &proxyFake{
		conflict: true, kind: "full", profile: "standard", state: "running", completeAfterGet: 2,
		findings: []analyzers.Finding{finding},
	}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	failOn, err := scans.ParseSeveritySpec("high+")
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "annotations.txt")
	cfg := scanConfig{
		path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true,
		format: scanFormatGitHub, output: output, githubCap: 10,
		gate: scans.GateConfig{FailOn: failOn},
	}
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 1 {
		t.Fatalf("run = (%d, %v), want gate exit 1 handled; stderr %q", code, handled, stderr.String())
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	want := "::error file=src/a.py,line=3,col=7,title=ruff/F401::unused import\n" +
		"Blunt Code scan of Demo (scan scan-1): 0 critical, 1 high, 0 medium, 0 low, 0 info - 1 total.\n"
	if string(data) != want {
		t.Fatalf("annotations = %q, want %q", data, want)
	}
	if !strings.Contains(stdout.String(), "Blunt Code scan of Demo") {
		t.Fatalf("--output must leave the human summary on stdout: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "fail: 1 finding(s) at or above high") {
		t.Fatalf("gate failure missing from stderr: %q", stderr.String())
	}
	scanGets, cancelCalls := fake.counts()
	if scanGets < 2 {
		t.Fatalf("scan detail GETs = %d, want attach proof plus terminal poll", scanGets)
	}
	if cancelCalls != 0 {
		t.Fatalf("attached client must never cancel, got %d cancel calls", cancelCalls)
	}
}

// TestProxyClientStartedInterruptCancelsAndExitsFour keeps the ownership
// split honest: when this invocation created the scan, Ctrl+C still posts one
// cancel and the terminal cancelled state maps to the documented exit code 4.
func TestProxyClientStartedInterruptCancelsAndExitsFour(t *testing.T) {
	fake := &proxyFake{kind: "full", profile: "standard", state: "running"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	interrupts := make(chan os.Signal, 1)
	cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10}
	var stdout, stderr bytes.Buffer
	type result struct {
		code    int
		handled bool
	}
	results := make(chan result, 1)
	go func() {
		code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, interrupts)
		results <- result{code: code, handled: handled}
	}()
	waitUntil(t, "the client-started scan POST", func() bool { return fake.scanPostCount() == 1 })
	interrupts <- os.Interrupt
	select {
	case got := <-results:
		if !got.handled || got.code != 4 {
			t.Fatalf("run = (%d, %v), want cancelled scan exit 4 handled; stderr %q", got.code, got.handled, stderr.String())
		}
	case <-time.After(4 * time.Second):
		t.Fatal("client-started scan did not finish after interrupt cancellation")
	}
	_, cancelCalls := fake.counts()
	if cancelCalls != 1 {
		t.Fatalf("client-started interrupt posted %d cancels, want 1", cancelCalls)
	}
}

func TestProxiedDiffScanPaginatesFindingsAndDropsSuppressed(t *testing.T) {
	suppressedHigh := analyzers.Finding{AnalyzerID: "test", RuleID: "suppressed-high", Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, RelativePath: "main.py", StartLine: 1, DiffClass: "introduced", Status: scans.StatusSuppressed}
	openLow := analyzers.Finding{AnalyzerID: "test", RuleID: "open-low", Severity: analyzers.SeverityLow, Category: analyzers.CategorySecurity, RelativePath: "main.py", StartLine: 2, DiffClass: "introduced"}
	fake := &proxyFake{
		kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: "warn",
		findingsPages: [][]analyzers.Finding{{suppressedHigh}, {openLow}},
	}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: "main", head: "HEAD"}
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 0 {
		t.Fatalf("run=(%d,%v), want paginated diff pass; stdout=%q stderr=%q", code, handled, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), "introduced 1") || strings.Contains(stdout.String(), "1 high") {
		t.Fatalf("pagination/suppression not reflected in summary: %q", stdout.String())
	}
}

func TestProxiedDiffScanFindingsFetchFailureExitsThree(t *testing.T) {
	suppressedHigh := analyzers.Finding{AnalyzerID: "test", RuleID: "suppressed-high", Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, RelativePath: "main.py", StartLine: 1, DiffClass: "introduced", Status: scans.StatusSuppressed}
	fake := &proxyFake{
		kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: "pass",
		findingsPages: [][]analyzers.Finding{{suppressedHigh}, {}}, findingsErrorPage: 2,
	}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: "main", head: "HEAD"}
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 3 {
		t.Fatalf("run=(%d,%v), want findings failure exit 3; stdout=%q stderr=%q", code, handled, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "could not fetch scan findings") || !strings.Contains(stderr.String(), "page 2") {
		t.Fatalf("findings failure detail missing from stderr: %q", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("failed findings fetch must not print a partial success summary: %q", stdout.String())
	}
}

func TestProxiedDiffScanExitZeroOneAndThree(t *testing.T) {
	introduced := analyzers.Finding{AnalyzerID: "test", RuleID: "high", Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, RelativePath: "main.py", StartLine: 1, DiffClass: "introduced"}
	cases := []struct {
		name     string
		verdict  string
		findings []analyzers.Finding
		want     int
	}{
		{name: "pass exits zero", verdict: "pass", want: 0},
		{name: "introduced block exits one", verdict: "block", findings: []analyzers.Finding{introduced}, want: 1},
		{name: "incomplete exits three", verdict: "incomplete", want: 3},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			fake := &proxyFake{kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: item.verdict, findings: item.findings}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			cfg := scanConfig{path: t.TempDir(), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: "main", head: "HEAD"}
			var stdout, stderr bytes.Buffer
			code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
			if !handled || code != item.want {
				t.Fatalf("run=(%d,%v), want (%d,true); stdout=%q stderr=%q", code, handled, item.want, stdout.String(), stderr.String())
			}
			if fake.scanPostCount() != 1 {
				t.Fatalf("diff scan posts=%d, want 1", fake.scanPostCount())
			}
		})
	}
}

func TestProxiedDiffScanRequestShape(t *testing.T) {
	fake := &proxyFake{kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: t.TempDir(), profile: "deep", profileSet: true, timeout: time.Minute, quiet: true, githubCap: 10, diff: "origin/main", head: "HEAD"}
	var stdout, stderr bytes.Buffer
	if code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil); !handled || code != 0 {
		t.Fatalf("run=(%d,%v), want proxy success; stderr=%q", code, handled, stderr.String())
	}
	fake.mu.Lock()
	body := fake.scanPosts[0]
	fake.mu.Unlock()
	for _, want := range []string{`"base":"origin/main"`, `"head":"HEAD"`, `"merge_base":true`, `"profile":"deep"`, `"fail_on":"high+"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("diff scan request missing %s: %s", want, body)
		}
	}
}

func TestProxiedDiffUsageErrorExitsTwo(t *testing.T) {
	fake := &proxyFake{kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := scanConfig{path: filepath.Join(t.TempDir(), "missing"), profile: "standard", timeout: time.Minute, quiet: true, githubCap: 10, diff: "main"}
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 2 {
		t.Fatalf("run=(%d,%v), want proxied usage exit 2; stderr=%q", code, handled, stderr.String())
	}
	if fake.scanPostCount() != 0 {
		t.Fatalf("usage error reached scan creation")
	}
}

func parseProxyDiffConfig(t *testing.T, root string, extraArgs ...string) scanConfig {
	t.Helper()
	args := []string{root, "--diff", "main", "--head", "HEAD", "--quiet"}
	args = append(args, extraArgs...)
	cfg, err := parseScanFlags(args, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("parseScanFlags: %v", err)
	}
	return cfg
}

// TestProxiedDiffScanResolvesRepoConfig pins the same effective policy the
// direct CLI uses before the request crosses the existing API envelope.
func TestProxiedDiffScanResolvesRepoConfig(t *testing.T) {
	cases := []struct {
		name        string
		repoProfile bool
		extraArgs   []string
		wantProfile string
		wantMax     string
	}{
		{"repo config beats workspace and default", true, nil, "deep", `"max_findings":50`},
		{"workspace fills an omitted repo profile", false, nil, "pentest", `"max_findings":50`},
		{"cli profile and max pieces win independently", true, []string{"--profile", "quick", "--max-findings", "3"}, "quick", `"max_findings":3`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			root := t.TempDir()
			config := "version: 1\n"
			if item.repoProfile {
				config += "profile: deep\n"
			}
			config += "baseline: .bluntcode/missing.sarif\ngate: { fail_on: critical, max_findings: 50 }\nunknown_proxy_key: true\n"
			writeScanRepoConfig(t, root, config)
			fake := &proxyFake{kind: "diff", profile: "standard", defaultProfile: "pentest", state: "running", completeAfterGet: 1, diffVerdict: "pass"}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			cfg := parseProxyDiffConfig(t, root, item.extraArgs...)
			var stdout, stderr bytes.Buffer
			code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
			if !handled || code != 0 {
				t.Fatalf("run=(%d,%v), want proxy success; stdout=%q stderr=%q", code, handled, stdout.String(), stderr.String())
			}
			if fake.scanPostCount() != 1 {
				t.Fatalf("diff scan posts=%d, want 1", fake.scanPostCount())
			}
			fake.mu.Lock()
			body := fake.scanPosts[0]
			fake.mu.Unlock()
			for _, want := range []string{`"profile":"` + item.wantProfile + `"`, `"fail_on":"critical+"`, item.wantMax} {
				if !strings.Contains(body, want) {
					t.Fatalf("diff scan request missing %s: %s", want, body)
				}
			}
			if !strings.Contains(stderr.String(), "unknown_proxy_key") {
				t.Fatalf("unknown-key warning missing: %q", stderr.String())
			}
		})
	}
}

func TestProxiedDiffScanUsesWorkspaceProfileWithoutRepoConfig(t *testing.T) {
	cases := []struct {
		name        string
		extraArgs   []string
		wantProfile string
	}{
		{"workspace default applies", nil, analyzers.ProfileDeep},
		{"cli profile wins", []string{"--profile", "quick"}, analyzers.ProfileQuick},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			root := t.TempDir()
			fake := &proxyFake{kind: "diff", profile: item.wantProfile, defaultProfile: analyzers.ProfileDeep, state: "running", completeAfterGet: 1, diffVerdict: "pass"}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			cfg := parseProxyDiffConfig(t, root, item.extraArgs...)
			var stdout, stderr bytes.Buffer
			code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
			if !handled || code != 0 {
				t.Fatalf("run=(%d,%v), want proxy success; stdout=%q stderr=%q", code, handled, stdout.String(), stderr.String())
			}
			if fake.scanPostCount() != 1 {
				t.Fatalf("diff scan posts=%d, want 1", fake.scanPostCount())
			}
			fake.mu.Lock()
			body := fake.scanPosts[0]
			fake.mu.Unlock()
			if want := `"profile":"` + item.wantProfile + `"`; !strings.Contains(body, want) {
				t.Fatalf("diff scan request missing %s: %s", want, body)
			}
		})
	}
}

func TestProxiedDiffScanRepoSchemaErrorExitsTwo(t *testing.T) {
	root := t.TempDir()
	writeScanRepoConfig(t, root, "version: 1\ngate: { max_findings: 0 }\n")
	fake := &proxyFake{kind: "diff", profile: "standard", state: "running", completeAfterGet: 1, diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	cfg := parseProxyDiffConfig(t, root)
	var stdout, stderr bytes.Buffer
	code, handled := runRemoteScanWithInterrupts(cfg, &stdout, &stderr, nil)
	if !handled || code != 2 {
		t.Fatalf("run=(%d,%v), want schema exit 2; stderr=%q", code, handled, stderr.String())
	}
	if fake.scanPostCount() != 0 {
		t.Fatalf("schema error reached diff scan creation")
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "positive integer") || !strings.Contains(stderr.String(), "usage: bluntcode scan") {
		t.Fatalf("schema error output stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}
