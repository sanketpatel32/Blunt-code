package main

import (
	"bytes"
	"encoding/json"
	"strconv"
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
	t.Run("omitted count", func(t *testing.T) {
		withOmitted := strings.Replace(reply, `"items":[`, `"omitted":2,"items":[`, 1)
		pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listReply: withOmitted}))
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"list", t.TempDir()}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		if out := stdout.String(); !strings.Contains(out, "#7") || !strings.Contains(out, "2 pull requests omitted (unavailable") {
			t.Fatalf("table = %q, want #7 and the omitted count", out)
		}
		pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listReply: `{"repository":"github.com/acme/app","items":[],"omitted":1}`}))
		stdout.Reset()
		if code := runPR([]string{"list", t.TempDir()}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		if out := stdout.String(); !strings.Contains(out, "No readable open pull requests") || !strings.Contains(out, "1 pull request omitted (unavailable") {
			t.Fatalf("empty table = %q, want readable-empty line and omitted count", out)
		}
		pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listReply: withOmitted}))
		stdout.Reset()
		if code := runPR([]string{"list", "--json", t.TempDir()}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `"omitted": 2`) && !strings.Contains(stdout.String(), `"omitted":2`) {
			t.Fatalf("exit=%d json = %s, want omitted 2", code, stdout.String())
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

// TestTerminalSafeStripsInvisibleFormatting pins the spoofing defence: bidi
// overrides/isolates, directional marks, zero-width characters and line
// separators from forge or analyzer text never reach the terminal, while
// visible non-ASCII text survives.
func TestTerminalSafeStripsInvisibleFormatting(t *testing.T) {
	invisible := []rune{0x202A, 0x202B, 0x202C, 0x202D, 0x202E, 0x2066, 0x2067, 0x2068, 0x2069, 0x200E, 0x200F, 0x061C, 0x200B, 0x200C, 0x200D, 0x2060, 0xFEFF, 0x2028, 0x2029, 0xE0041}
	probe := "Fix \u202Eeman\u202C bob\u2066x\u2069\u200B\u2028\uFEFF"
	reply := `{"repository":"github.com/acme/app","items":[{"number":7,"title":` + strconv.Quote(probe) + `,"author":"ali\u202ece","url":"https://github.com/acme/app/pull/7","updated_at":"2026-12-05T10:00:00Z","base_branch":"main","head_branch":"fix\u2067","head_sha":"` + strings.Repeat("a", 40) + `","from_fork":false,"requested_reviewers":[]}]}`
	pointProxyAt(t, newProxyFakeServer(t, &proxyFake{listReply: reply}))
	var stdout, stderr bytes.Buffer
	if code := runPR([]string{"list", t.TempDir()}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, stderr.String())
	}
	var top bytes.Buffer
	writeTopFindings(&top, []analyzers.Finding{{RuleID: "r\u202E1", Severity: analyzers.SeverityHigh, RelativePath: "src/\u202Egnp.exe\u200B\u0085/日本語 ☕.py", StartLine: 3}}, 1)
	for name, out := range map[string]string{"pr list": stdout.String(), "top findings": top.String()} {
		for _, r := range invisible {
			if strings.ContainsRune(out, r) {
				t.Fatalf("%s output contains U+%04X: %q", name, r, out)
			}
		}
		if strings.ContainsRune(out, 0x85) {
			t.Fatalf("%s output contains C1 NEL: %q", name, out)
		}
	}
	if !strings.Contains(stdout.String(), "Fix eman bob") || !strings.Contains(stdout.String(), "alice") {
		t.Fatalf("pr list lost visible text: %q", stdout.String())
	}
	if !strings.Contains(top.String(), "src/gnp.exe /日本語 ☕.py:3") {
		t.Fatalf("top findings lost visible non-ASCII text: %q", top.String())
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

func useTerminal(t *testing.T, tty bool, input string) {
	t.Helper()
	oldTTY, oldInput := stdinIsTerminal, prCommentInput
	stdinIsTerminal = func() bool { return tty }
	prCommentInput = strings.NewReader(input)
	t.Cleanup(func() { stdinIsTerminal, prCommentInput = oldTTY, oldInput })
}

func TestPRScanCommentPreviewAndPostViaApp(t *testing.T) {
	sha := strings.Repeat("c", 64)
	t.Run("preview prints body and hash, never posts", func(t *testing.T) {
		useTerminal(t, false, "")
		fake := &proxyFake{kind: "diff", state: "completed", diffVerdict: "pass"}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		useAlreadyRunningScanCore(t)
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"scan", "7", "--comment-preview", t.TempDir()}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "### Blunt Code PR scan") || !strings.Contains(stdout.String(), "body_sha256: "+sha) {
			t.Fatalf("stdout = %s", stdout.String())
		}
		if len(fake.commentPosts) != 1 || !strings.Contains(fake.commentPosts[0], `"dry_run":true`) {
			t.Fatalf("comment requests = %q", fake.commentPosts)
		}
	})
	t.Run("post with preview sha sends only that hash", func(t *testing.T) {
		useTerminal(t, false, "")
		fake := &proxyFake{kind: "diff", state: "completed", diffVerdict: "pass"}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		useAlreadyRunningScanCore(t)
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"scan", "7", "--post", "--preview-sha", sha, t.TempDir()}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		if len(fake.commentPosts) != 1 || !strings.Contains(fake.commentPosts[0], `"body_sha256":"`+sha+`"`) || strings.Contains(fake.commentPosts[0], `"dry_run":true`) {
			t.Fatalf("comment requests = %q", fake.commentPosts)
		}
		if !strings.Contains(stderr.String(), "Summary comment created") {
			t.Fatalf("stderr = %s", stderr.String())
		}
	})
	t.Run("interactive post asks first", func(t *testing.T) {
		for _, answer := range []string{"n\n", "y\n"} {
			useTerminal(t, true, answer)
			fake := &proxyFake{kind: "diff", state: "completed", diffVerdict: "pass"}
			pointProxyAt(t, newProxyFakeServer(t, fake))
			useAlreadyRunningScanCore(t)
			var stdout, stderr bytes.Buffer
			if code := runPR([]string{"scan", "7", "--post", t.TempDir()}, &stdout, &stderr); code != 0 {
				t.Fatalf("exit=%d stderr=%s", code, stderr.String())
			}
			want := 1
			if answer == "y\n" {
				want = 2
			}
			if len(fake.commentPosts) != want {
				t.Fatalf("answer %q: comment requests = %q", answer, fake.commentPosts)
			}
		}
	})
	t.Run("refused post exits three with hint", func(t *testing.T) {
		useTerminal(t, false, "")
		fake := &proxyFake{kind: "diff", state: "completed", diffVerdict: "pass", commentStatus: 409, commentReply: `{"error":{"code":"COMMENT_CONFIRMATION_REQUIRED","message":"Couldn't confirm the earlier post — check the PR."}}`}
		pointProxyAt(t, newProxyFakeServer(t, fake))
		useAlreadyRunningScanCore(t)
		var stdout, stderr bytes.Buffer
		if code := runPR([]string{"scan", "7", "--post", "--preview-sha", sha, t.TempDir()}, &stdout, &stderr); code != 3 {
			t.Fatalf("exit=%d stderr=%s", code, stderr.String())
		}
		if !strings.Contains(stderr.String(), "--confirm-new") {
			t.Fatalf("stderr = %s", stderr.String())
		}
	})
}

func TestPRScanPostWithoutTTYOrPreviewExitsTwo(t *testing.T) {
	useTerminal(t, false, "y\n")
	fake := &proxyFake{kind: "diff", state: "completed", diffVerdict: "pass"}
	pointProxyAt(t, newProxyFakeServer(t, fake))
	useAlreadyRunningScanCore(t)
	for _, args := range [][]string{
		{"scan", "7", "--post"},
		{"scan", "7", "--post", "--preview-sha", "abc"},
		{"scan", "7", "--preview-sha", strings.Repeat("c", 64)},
		{"scan", "7", "--comment-preview", "--post"},
		{"scan", "7", "--comment-preview", "--format", "json"},
		{"scan", "7", "--confirm-new"},
	} {
		var stdout, stderr bytes.Buffer
		if code := runPR(append(args, t.TempDir()), &stdout, &stderr); code != 2 {
			t.Fatalf("runPR(%q) exit=%d, want 2 (stderr=%s)", args, code, stderr.String())
		}
	}
	if fake.scanPostCount() != 0 || len(fake.commentPosts) != 0 {
		t.Fatalf("refused invocations reached the API: scans=%d comments=%d", fake.scanPostCount(), len(fake.commentPosts))
	}
}
