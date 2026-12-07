package prscan

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/auth"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/diffclassify"
	"bluntcode/internal/forge"
)

var (
	commentHead = strings.Repeat("a", 40)
	commentBase = strings.Repeat("b", 40)
	commentRepo = forge.RepoRef{Host: forge.HostGitHub, Owner: "acme", Repo: "app"}
)

func TestRenderCommentGolden(t *testing.T) {
	got := renderComment(commentInput{
		Repo: commentRepo, HeadSHA: commentHead, BaseTipSHA: commentBase, Verdict: "block",
		Counts: diffclassify.DiffCounts{Introduced: 2, Related: 1, Existing: 4, Fixed: 3},
		Rows: []database.PRCommentFinding{
			{Severity: "high", RuleID: "py.sqli", AnalyzerID: "semgrep", Path: "src/db.py", Line: 12},
			{Severity: "medium", RuleID: "CVE-1", AnalyzerID: "osv", Path: ""},
		},
		Version: "1.2.3", InstallID: "abc",
	}, maxCommentChars)
	want := "### Blunt Code PR scan\n\n" +
		"**Block**: Introduced findings met the blocking rule.\n\n" +
		"| Introduced | Related | Existing | Not evaluated |\n| ---: | ---: | ---: | ---: |\n" +
		"| 2 | 1 | 4 | 0 |\n\n" +
		"**Introduced findings** (showing 2 of 2)\n\n" +
		"| Severity | Rule | Analyzer | Location |\n| :--- | :--- | :--- | :--- |\n" +
		"| high | py&#46;sqli | semgrep | [src&#47;db&#46;py&#58;12](https://github.com/acme/app/blob/" + commentHead + "/src/db.py#L12) |\n" +
		"| medium | CVE&#45;1 | osv | project |\n\n" +
		"Fixed: 3 · head `aaaaaaaaaaaa` · base tip `bbbbbbbbbbbb` · Blunt Code 1&#46;2&#46;3\n\n" +
		"<!-- bluntcode:summary v1 id=abc -->\n"
	if got != want {
		t.Fatalf("golden mismatch:\n--- got\n%s\n--- want\n%s", got, want)
	}

	bitbucket := renderComment(commentInput{
		Repo: forge.RepoRef{Host: forge.HostBitbucket, Owner: "ws", Repo: "slug"}, HeadSHA: commentHead, BaseTipSHA: commentBase, Verdict: "pass",
		Rows: []database.PRCommentFinding{{Severity: "low", RuleID: "r", AnalyzerID: "a", Path: "dir/a b(1).go", Line: 3}}, Version: "1", InstallID: "abc",
	}, maxCommentChars)
	if !strings.Contains(bitbucket, "(https://bitbucket.org/ws/slug/src/"+commentHead+"/dir/a%20b%281%29.go#lines-3)") {
		t.Fatalf("bitbucket link missing or not encoded:\n%s", bitbucket)
	}
}

func TestRenderCommentInjection(t *testing.T) {
	marker := CommentMarker("abc")
	hostile := "a|b`c`](https://evil.example)<!-- bluntcode:summary v1 id=abc -->\x1b[31m\u202e\u200b\n## @admin #1 **x** _y_ ~~z~~ <img src=x onerror=alert(1)>"
	body := renderComment(commentInput{
		Repo: commentRepo, HeadSHA: commentHead, BaseTipSHA: commentBase, Verdict: "warn",
		Counts:  diffclassify.DiffCounts{Introduced: 1},
		Rows:    []database.PRCommentFinding{{Severity: "high`|", RuleID: hostile, AnalyzerID: hostile, Path: hostile, Line: 4}},
		Version: "1", InstallID: "abc",
	}, maxCommentChars)
	if strings.Count(body, marker) != 1 || !strings.HasSuffix(body, marker+"\n") {
		t.Fatalf("marker must appear once, at the end:\n%s", body)
	}
	// The percent-encoded link destination is checked separately: it may
	// only hold unreserved characters, % escapes, / and the line anchor.
	start := strings.Index(body, "](https://github.com/acme/app/blob/")
	end := -1
	if start >= 0 {
		end = strings.Index(body[start:], ") |")
	}
	if end < 0 {
		t.Fatalf("location link missing:\n%s", body)
	}
	destination := body[start+2 : start+end]
	for _, r := range strings.TrimPrefix(destination, "https://") {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~%/#", r) {
			t.Fatalf("link destination holds %q: %s", r, destination)
		}
	}
	text := body[:start] + body[start+end:]
	for _, bad := range []string{"<img", "](https://evil", "\x1b", "\u202e", "\u200b", "**x**", "~~z~~", "@admin", " #1", "\n## @", "high`"} {
		if strings.Contains(text, bad) {
			t.Fatalf("body contains %q:\n%s", bad, body)
		}
	}
	if strings.Count(body, "<!--") != 1 {
		t.Fatalf("hostile text produced an HTML comment opener:\n%s", body)
	}
	if strings.Count(body, "`") != 4 {
		t.Fatalf("backticks outside the SHA footer:\n%s", body)
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "| unknown") && strings.Count(line, "|") != 5 {
			t.Fatalf("hostile cell split the table row: %q", line)
		}
	}
	if strings.Count(body, "](") != 1 {
		t.Fatalf("only the location link may open a link destination:\n%s", body)
	}
}

func TestRenderCommentSizeCap(t *testing.T) {
	long := strings.Repeat("é/", 2000)
	rows := make([]database.PRCommentFinding, 25)
	for i := range rows {
		rows[i] = database.PRCommentFinding{Severity: "high", RuleID: strings.Repeat("|", 500), AnalyzerID: "x", Path: long + strconv.Itoa(i), Line: i + 1}
	}
	in := commentInput{Repo: commentRepo, HeadSHA: commentHead, BaseTipSHA: commentBase, Verdict: "warn", Counts: diffclassify.DiffCounts{Introduced: 25}, Rows: rows, Version: "1", InstallID: "abc"}
	body := renderComment(in, maxCommentChars)
	if len(body) > maxCommentChars || !strings.HasSuffix(body, CommentMarker("abc")+"\n") {
		t.Fatalf("body is %d bytes (cap %d) or lost its marker", len(body), maxCommentChars)
	}
	if !strings.Contains(body, "more rows left out to fit the comment size limit") {
		t.Fatal("dropping rows must be stated")
	}
	if strings.Count(body, "| high |") > maxCommentRows {
		t.Fatal("more than 20 rows rendered")
	}
	small := renderComment(in, 2000)
	if len(small) > 2000 || strings.Contains(small, "| high |") || !strings.HasSuffix(small, CommentMarker("abc")+"\n") {
		t.Fatalf("small cap body = %d bytes:\n%s", len(small), small)
	}
}

// commentForge is a fake host with one PR and its comment list. It never
// touches the network.
type commentForge struct {
	mu          sync.Mutex
	pr          forge.PR
	tip         string
	identity    forge.Identity
	identityErr error
	author      string
	comments    []forge.Comment
	nextID      int
	dropCreate  bool
	createErr   error
	creates     int
	updates     int
	calls       int
}

func (f *commentForge) GetPR(context.Context, forge.RepoRef, int) (forge.PR, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.pr, nil
}
func (f *commentForge) ListOpenPRs(context.Context, forge.RepoRef) ([]forge.PR, int, error) {
	return nil, 0, nil
}
func (f *commentForge) BranchTip(context.Context, forge.RepoRef, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return f.tip, nil
}
func (f *commentForge) Identity(context.Context) (forge.Identity, error) {
	return f.identity, f.identityErr
}
func (f *commentForge) ListPRComments(context.Context, forge.RepoRef, int) ([]forge.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]forge.Comment(nil), f.comments...), nil
}
func (f *commentForge) CreatePRComment(_ context.Context, _ forge.RepoRef, _ int, body string) (forge.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	if f.createErr != nil {
		return forge.Comment{}, f.createErr
	}
	f.nextID++
	comment := forge.Comment{ID: strconv.Itoa(f.nextID), Body: body, AuthorID: f.author}
	f.comments = append(f.comments, comment)
	if f.dropCreate {
		f.dropCreate = false
		return forge.Comment{}, &forge.Error{Op: "create comment", Err: context.DeadlineExceeded, Message: "response lost"}
	}
	return comment, nil
}
func (f *commentForge) UpdatePRComment(_ context.Context, _ forge.RepoRef, _ int, id, body string) (forge.Comment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates++
	for i := range f.comments {
		if f.comments[i].ID == id {
			f.comments[i].Body = body
			return f.comments[i], nil
		}
	}
	return forge.Comment{}, &forge.Error{StatusCode: 404, Err: forge.ErrNotFound}
}

func newCommentForge() *commentForge {
	return &commentForge{
		pr:       forge.PR{Number: 7, BaseBranch: "main", HeadBranch: "feature", HeadSHA: commentHead[:12]},
		tip:      commentBase,
		identity: forge.Identity{Username: "me", ID: "acct-me"},
		author:   "acct-me",
	}
}

// newCommentService stores one completed PR scan of acme/app#7 in a fresh
// database (one database = one installation) and returns its ID.
func newCommentService(t *testing.T, ff *commentForge, resolver CredentialResolver) (*Service, *database.DB, string) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, filepath.Join(t.TempDir(), "bluntcode.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	work, err := db.CreateWorkspace(ctx, core.Workspace{Name: "app", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	scanID := storePRScan(t, db, work.ID, "SECRETVALUE-TESTONLY leaked in message")
	svc := NewService(nil, resolver)
	svc.readOrigin = func(context.Context, string) (string, error) { return "https://github.com/acme/app.git", nil }
	svc.newForge = func(auth.Credential) (forge.Forge, error) { return ff, nil }
	svc.SetCommentDB(db)
	return svc, db, scanID
}

func storePRScan(t *testing.T, db *database.DB, workspaceID, message string) string {
	t.Helper()
	ctx := context.Background()
	scan, err := db.CreateScan(ctx, core.Scan{WorkspaceID: workspaceID, Kind: core.ScanKindDiff, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	finding := analyzers.Finding{AnalyzerID: "gitleaks", RuleID: "aws-access-token", Fingerprint: "fp-" + scan.ID, Severity: analyzers.SeverityHigh, Category: analyzers.CategorySecurity, Title: "Secret: " + message, Message: message, RelativePath: "config.py", StartLine: 3}
	if _, err := db.SaveAnalyzerResult(ctx, scan.ID, database.AnalyzerRunInput{AnalyzerID: "gitleaks", State: "succeeded"}, []analyzers.Finding{finding}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.ExecContext(ctx, `UPDATE findings SET diff_class='introduced' WHERE scan_id=?`, scan.ID); err != nil {
		t.Fatal(err)
	}
	err = db.PersistDiffResult(ctx, database.DiffScanResultInput{
		ScanID: scan.ID, DiffSource: "pr", DiffVerdict: "block", HeadSHA: commentHead, BaseSHA: commentBase,
		DiffSummaryJSON: `{"counts":{"introduced":1,"related":0,"existing":2,"fixed":1,"not_evaluated":0},"incomplete":false}`,
		PRMeta:          &core.PRScanMeta{Host: "github.com", Repo: "acme/app", Number: 7, URL: "https://github.com/acme/app/pull/7", HeadSHA: commentHead, BaseTipSHA: commentBase},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDiffScanKey(ctx, scan.ID, ScanKey(commentRepo, 7)); err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteScan(ctx, scan.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	return scan.ID
}

func previewAndPost(t *testing.T, svc *Service, scanID string, confirmNew bool) (CommentResult, error) {
	t.Helper()
	preview, err := svc.Comment(context.Background(), scanID, CommentRequest{DryRun: true})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	return svc.Comment(context.Background(), scanID, CommentRequest{BodySHA256: preview.BodySHA256, ConfirmNew: confirmNew})
}

func TestCommentPreviewHasNoFindingText(t *testing.T) {
	ff := newCommentForge()
	svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	preview, err := svc.Comment(context.Background(), scanID, CommentRequest{DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(preview.Body, "SECRETVALUE") || strings.Contains(preview.Body, "leaked") || strings.Contains(preview.Body, "Secret") {
		t.Fatalf("finding free text reached the comment:\n%s", preview.Body)
	}
	if !strings.Contains(preview.Body, "aws&#45;access&#45;token") || !strings.Contains(preview.Body, "config&#46;py&#58;3") {
		t.Fatalf("expected the rule and location:\n%s", preview.Body)
	}
	if len(preview.BodySHA256) != 64 || ff.calls != 0 {
		t.Fatalf("preview hash %q, forge calls %d (preview must stay local)", preview.BodySHA256, ff.calls)
	}
}

func TestCommentPostThenUpdateInPlace(t *testing.T) {
	ff := newCommentForge()
	svc, db, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	first, err := previewAndPost(t, svc, scanID, false)
	if err != nil || first.Action != "created" || !first.Posted {
		t.Fatalf("first post = %#v, %v", first, err)
	}
	work, _ := db.Scan(context.Background(), scanID)
	second := storePRScan(t, db, work.WorkspaceID, "x")
	again, err := previewAndPost(t, svc, second, false)
	if err != nil || again.Action != "updated" || again.CommentID != first.CommentID {
		t.Fatalf("second post = %#v, %v", again, err)
	}
	if len(ff.comments) != 1 || ff.creates != 1 || ff.updates != 1 {
		t.Fatalf("comments=%d creates=%d updates=%d, want one comment edited in place", len(ff.comments), ff.creates, ff.updates)
	}
}

func TestCommentRefusals(t *testing.T) {
	ctx := context.Background()
	t.Run("hash required and changed", func(t *testing.T) {
		ff := newCommentForge()
		svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		if _, err := svc.Comment(ctx, scanID, CommentRequest{}); !errors.Is(err, ErrCommentHashRequired) {
			t.Fatalf("err = %v", err)
		}
		if _, err := svc.Comment(ctx, scanID, CommentRequest{BodySHA256: strings.Repeat("0", 64)}); !errors.Is(err, ErrCommentBodyChanged) {
			t.Fatalf("err = %v", err)
		}
		if ff.calls != 0 || ff.creates != 0 {
			t.Fatal("refused posts reached the forge")
		}
	})
	t.Run("offline", func(t *testing.T) {
		ff := newCommentForge()
		svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		svc.SetOfflineChecker(func(context.Context) bool { return true })
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrOffline) || ff.calls != 0 {
			t.Fatalf("err = %v, forge calls %d", err, ff.calls)
		}
	})
	t.Run("stale head", func(t *testing.T) {
		ff := newCommentForge()
		ff.pr.HeadSHA = strings.Repeat("c", 40)
		svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrScanStale) || ff.creates != 0 {
			t.Fatalf("err = %v, creates %d", err, ff.creates)
		}
	})
	t.Run("stale base", func(t *testing.T) {
		ff := newCommentForge()
		ff.tip = strings.Repeat("d", 40)
		svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrScanStale) || ff.creates != 0 {
			t.Fatalf("err = %v, creates %d", err, ff.creates)
		}
	})
	t.Run("anonymous", func(t *testing.T) {
		ff := newCommentForge()
		svc, _, scanID := newCommentService(t, ff, anonResolver{})
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCredentialRequired) || ff.calls != 0 {
			t.Fatalf("err = %v, forge calls %d", err, ff.calls)
		}
	})
	t.Run("workspace origin moved to another repo", func(t *testing.T) {
		ff := newCommentForge()
		svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		svc.readOrigin = func(context.Context, string) (string, error) { return "https://github.com/other/app.git", nil }
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrMismatchedRepo) || ff.calls != 0 {
			t.Fatalf("err = %v, forge calls %d", err, ff.calls)
		}
	})
	t.Run("scan metadata disagrees with its diff key", func(t *testing.T) {
		ff := newCommentForge()
		svc, db, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		if _, err := db.SQL.ExecContext(ctx, `UPDATE scans SET pr_meta_json=? WHERE id=?`, fmt.Sprintf(`{"pr_host":"github.com","pr_repo":"acme/app","pr_number":8,"head_sha":%q,"base_tip_sha":%q}`, commentHead, commentBase), scanID); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.Comment(ctx, scanID, CommentRequest{DryRun: true}); !errors.Is(err, ErrNotPRScan) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("forbidden credential", func(t *testing.T) {
		ff := newCommentForge()
		ff.createErr = &forge.Error{StatusCode: 403, Message: "Resource not accessible by personal access token TESTSECRET"}
		svc, db, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
		_, err := previewAndPost(t, svc, scanID, false)
		if !errors.Is(err, ErrCommentForbidden) || strings.Contains(err.Error(), "TESTSECRET") {
			t.Fatalf("err = %v", err)
		}
		if _, err := db.PRComment(ctx, ScanKey(commentRepo, 7)); err == nil {
			t.Fatal("a refused POST must not leave a pending row")
		}
	})
}

func TestCommentLostResponseStillOneComment(t *testing.T) {
	ff := newCommentForge()
	ff.dropCreate = true
	svc, _, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCommentOutcomeUnknown) {
		t.Fatalf("first post err = %v, want outcome unknown", err)
	}
	result, err := previewAndPost(t, svc, scanID, false)
	if err != nil || result.Action != "updated" || result.CommentID != "1" {
		t.Fatalf("retry = %#v, %v; want the landed comment adopted", result, err)
	}
	if len(ff.comments) != 1 || ff.creates != 1 {
		t.Fatalf("comments=%d creates=%d, want exactly one comment", len(ff.comments), ff.creates)
	}
}

func TestCommentTwoInstallationsKeepTheirOwnComments(t *testing.T) {
	ff := newCommentForge()
	a, _, scanA := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	b, _, scanB := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	for round := 0; round < 2; round++ {
		if _, err := previewAndPost(t, a, scanA, false); err != nil {
			t.Fatal(err)
		}
		if _, err := previewAndPost(t, b, scanB, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(ff.comments) != 2 || ff.creates != 2 || ff.updates != 2 {
		t.Fatalf("comments=%d creates=%d updates=%d, want one comment per installation", len(ff.comments), ff.creates, ff.updates)
	}
	if ff.comments[0].Body == ff.comments[1].Body {
		t.Fatal("installations must carry distinct markers")
	}
}

func TestCommentUnverifiableIdentityNeedsConfirmation(t *testing.T) {
	ff := newCommentForge()
	ff.dropCreate = true
	ff.identityErr = &forge.Error{Err: forge.ErrNoIdentity}
	svc, db, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCommentOutcomeUnknown) {
		t.Fatalf("first err = %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCommentConfirmationRequired) {
			t.Fatalf("retry %d err = %v, want confirmation required", i, err)
		}
	}
	if len(ff.comments) != 1 || ff.updates != 0 {
		t.Fatalf("comments=%d updates=%d: an unverified comment must never be edited or duplicated", len(ff.comments), ff.updates)
	}
	result, err := previewAndPost(t, svc, scanID, true)
	if err != nil || result.Action != "created" || len(ff.comments) != 2 {
		t.Fatalf("post anyway = %#v, %v, comments %d", result, err, len(ff.comments))
	}
	row, err := db.PRComment(context.Background(), ScanKey(commentRepo, 7))
	if err != nil || row.State != "posted" || row.CommentID != result.CommentID {
		t.Fatalf("row = %#v, %v", row, err)
	}
}

func TestCommentSpoofedMarkerByAnotherAuthorIsNotAdopted(t *testing.T) {
	ff := newCommentForge()
	ff.createErr = &forge.Error{Err: context.DeadlineExceeded}
	svc, db, scanID := newCommentService(t, ff, fakeResolver{host: forge.HostGitHub})
	installID, _ := db.InstallID(context.Background())
	ff.comments = []forge.Comment{{ID: "99", Body: "spoof " + CommentMarker(installID), AuthorID: "acct-mallory"}}
	if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCommentOutcomeUnknown) {
		t.Fatalf("first err = %v", err)
	}
	ff.createErr = nil
	if _, err := previewAndPost(t, svc, scanID, false); !errors.Is(err, ErrCommentConfirmationRequired) || ff.updates != 0 {
		t.Fatalf("err = %v updates = %d; another author's marker must not be edited", err, ff.updates)
	}
}
