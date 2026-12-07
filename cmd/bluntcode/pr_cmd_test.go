package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
)

// TestPRScanViaAppExitCodes drives `pr scan` against a fake app API and pins
// the scan exit-code contract on the server-computed PR verdict.
func TestPRScanViaAppExitCodes(t *testing.T) {
	introducedHigh := []analyzers.Finding{{AnalyzerID: "semgrep", RuleID: "r", Severity: analyzers.SeverityHigh, DiffClass: "introduced", Title: "t", Message: "m", RelativePath: "a.py", StartLine: 1}}
	for _, tc := range []struct {
		name     string
		state    string
		verdict  string
		findings []analyzers.Finding
		args     []string
		want     int
		wantBody []string
	}{
		{name: "pass", state: "completed", verdict: "pass", args: []string{"7"}, want: 0, wantBody: []string{`"pr":"7"`, `"profile":""`}},
		{name: "warn stays zero", state: "completed", verdict: "warn", findings: introducedHigh, args: []string{"7"}, want: 0},
		{name: "block exits one", state: "completed", verdict: "block", findings: introducedHigh, args: []string{"https://github.com/acme/app/pull/7", "--fail-on", "high+", "--profile", "deep"}, want: 1, wantBody: []string{`"pr":"https://github.com/acme/app/pull/7"`, `"fail_on":"high+"`, `"profile":"deep"`}},
		{name: "incomplete exits three", state: "completed", verdict: "incomplete", args: []string{"7"}, want: 3},
		{name: "failed fetch exits three", state: "failed", args: []string{"7"}, want: 3},
		{name: "cancelled exits four", state: "cancelled", args: []string{"7"}, want: 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &proxyFake{kind: "diff", state: tc.state, diffVerdict: tc.verdict, findings: tc.findings}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			useAlreadyRunningScanCore(t)
			var stdout, stderr bytes.Buffer
			code := runPR(append([]string{"scan"}, append(tc.args, t.TempDir())...), &stdout, &stderr)
			if code != tc.want {
				t.Fatalf("exit=%d, want %d\nstdout=%s\nstderr=%s", code, tc.want, stdout.String(), stderr.String())
			}
			if fake.scanPostCount() != 1 {
				t.Fatalf("pr-scans posts = %d, want 1", fake.scanPostCount())
			}
			for _, want := range tc.wantBody {
				if !strings.Contains(fake.scanPosts[0], want) {
					t.Fatalf("pr-scans body %s lacks %s", fake.scanPosts[0], want)
				}
			}
			if tc.want == 1 && !strings.Contains(stderr.String(), "verdict block") {
				t.Fatalf("gate failure not explained: %s", stderr.String())
			}
		})
	}
}

func TestPRScanViaAppRefusalsExitThree(t *testing.T) {
	for _, tc := range []struct {
		status int
		reply  string
		want   string
	}{
		{409, `{"error":{"code":"OFFLINE","message":"Offline mode is enabled; turn it off in Settings to scan a pull request."}}`, "(OFFLINE)"},
		{422, `{"error":{"code":"PR_REPO_MISMATCH","message":"The pull request does not belong to this workspace's origin repository."}}`, "(PR_REPO_MISMATCH)"},
	} {
		fake := &proxyFake{prScanStatus: tc.status, prScanReply: tc.reply}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		useAlreadyRunningScanCore(t)
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"scan", "7", t.TempDir()}, &stdout, &stderr); code != 3 {
			t.Fatalf("exit=%d stderr=%s, want 3", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), tc.want) || stdout.Len() != 0 {
			t.Fatalf("stderr=%q stdout=%q, want %s", stderr.String(), stdout.String(), tc.want)
		}
		if gets, _ := fake.counts(); gets != 0 {
			t.Fatalf("refused scan was polled %d times", gets)
		}
	}
}

func TestPRUsageErrorsExitTwoBeforeAnyCall(t *testing.T) {
	fake := &proxyFake{}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	useAlreadyRunningScanCore(t)
	for _, args := range [][]string{
		{"scan"},
		{"scan", "abc"},
		{"scan", "0"},
		{"scan", "http://github.com/acme/app/pull/7"},
		{"scan", "https://gitlab.com/acme/app/-/merge_requests/7"},
		{"scan", "7", "--profile", "pentest"},
		{"scan", "7", "--fail-on", ""},
		{"scan", "7", "--format", "xml"},
		{"scan", "7", "--token", "secret"},
		{"scan", "7", "a", "b"},
		{"list", "--mine", "--review"},
		{"list", "a", "b"},
		{"bogus"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runPR(args, &stdout, &stderr); code != 2 {
			t.Fatalf("runPR(%q) exit=%d, want 2 (stderr=%s)", args, code, stderr.String())
		}
	}
	if fake.scanPostCount() != 0 {
		t.Fatalf("usage errors reached the API %d times", fake.scanPostCount())
	}
}

func TestPRListViaApp(t *testing.T) {
	reply := `{"repository":"github.com/acme/app","items":[` +
		`{"number":7,"title":"Fix \u001b[31mlogin","author":"alice","url":"https://github.com/acme/app/pull/7","updated_at":"2026-12-05T10:00:00Z","base_branch":"main","head_branch":"fix","head_sha":"` + strings.Repeat("a", 40) + `","from_fork":true,"requested_reviewers":["bob"]}]}`
	t.Run("table, filter and terminal safety", func(t *testing.T) {
		fake := &proxyFake{listReply: reply}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"list", t.TempDir(), "--review"}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		out := stdout.String()
		if !strings.Contains(out, "#7") || !strings.Contains(out, "fix -> main (fork)") || strings.Contains(out, "\x1b") {
			t.Fatalf("table = %q", out)
		}
		if fake.listQuery != "filter=review" {
			t.Fatalf("query = %q, want filter=review", fake.listQuery)
		}
	})
	t.Run("json", func(t *testing.T) {
		fake := &proxyFake{listReply: reply}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"list", "--json", t.TempDir()}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		var got struct {
			Repository string `json:"repository"`
			Items      []struct {
				Number int `json:"number"`
			} `json:"items"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.Repository != "github.com/acme/app" || len(got.Items) != 1 || got.Items[0].Number != 7 {
			t.Fatalf("json = %s (%v)", stdout.String(), err)
		}
		if fake.listQuery != "" {
			t.Fatalf("unfiltered list sent query %q", fake.listQuery)
		}
	})
	t.Run("empty", func(t *testing.T) {
		pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listReply: `{"repository":"github.com/acme/app","items":[]}`}))
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"list", t.TempDir()}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "No open pull requests in github.com/acme/app.") {
			t.Fatalf("exit=%d stdout=%q", code, stdout.String())
		}
	})
	for _, tc := range []struct {
		status      int
		reply, want string
	}{
		{422, `{"error":{"code":"IDENTITY_UNAVAILABLE","message":"The credential exposes no user identity, so the mine and review filters are unavailable."}}`, "(IDENTITY_UNAVAILABLE)"},
		{409, `{"error":{"code":"OFFLINE","message":"Offline mode is enabled; turn it off in Settings to list pull requests."}}`, "(OFFLINE)"},
		{422, `{"error":{"code":"INTEGRATION_REPOSITORY_INACCESSIBLE","message":"not found or no access (no github.com credential was found; run ` + "`bluntcode auth login github`" + `)"}}`, "bluntcode auth login github"},
		{502, `{"error":{"code":"FORGE_REQUEST_FAILED","message":"github.com list pull requests: status 500"}}`, "(FORGE_REQUEST_FAILED)"},
	} {
		pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listStatus: tc.status, listReply: tc.reply}))
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"list", "--mine", t.TempDir()}, &stdout, &stderr); code != 3 {
			t.Fatalf("status %d: exit=%d, want 3", tc.status, code)
		}
		if !strings.Contains(stderr.String(), tc.want) || stdout.Len() != 0 {
			t.Fatalf("status %d: stderr=%q stdout=%q", tc.status, stderr.String(), stdout.String())
		}
	}
}

// TestPRCommandsOfflineLocally covers the no-app path: offline mode (seeded
// by isolateDataDir) refuses before any credential lookup or forge call.
func TestPRCommandsOfflineLocally(t *testing.T) {
	isolateDataDir(t)
	for _, args := range [][]string{{"list", t.TempDir()}, {"scan", "7", t.TempDir()}} {
		var stdout, stderr bytes.Buffer
		if code := runPR(args, &stdout, &stderr); code != 3 {
			t.Fatalf("%v: exit=%d stderr=%s, want 3", args, code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "offline mode is enabled") {
			t.Fatalf("%v: stderr=%q", args, stderr.String())
		}
	}
}
