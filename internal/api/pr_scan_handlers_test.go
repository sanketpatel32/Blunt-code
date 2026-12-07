package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"bluntcode/internal/core"
	"bluntcode/internal/forge"
	"bluntcode/internal/prscan"
)

func TestPRScanRequestValidation(t *testing.T) {
	s := testServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		body string
		want int
		code string
	}{
		{"missing pr", `{}`, 400, "INVALID_PR_REQUEST"},
		{"pentest", `{"pr":"7","profile":"pentest"}`, 422, "INVALID_PROFILE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/pr-scans", strings.NewReader(tc.body))
			res := httptest.NewRecorder()
			testHandler(s).ServeHTTP(res, req)
			if res.Code != tc.want || !strings.Contains(res.Body.String(), tc.code) {
				t.Fatalf("status=%d body=%s, want %d/%s", res.Code, res.Body.String(), tc.want, tc.code)
			}
		})
	}
}

type fakePRLister struct {
	prScanRequestBuilder
	list   prscan.PRList
	err    error
	filter string
}

func (f *fakePRLister) ListOpen(_ context.Context, _ core.Workspace, filter string) (prscan.PRList, error) {
	f.filter = filter
	return f.list, f.err
}

func TestListPullRequestsMapsOutcomes(t *testing.T) {
	s := testServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		query string
		err   error
		want  int
		code  string
	}{
		{"ok", "?filter=review", nil, 200, `"repository":"github.com/acme/app","items":[{"number":7`},
		{"omitted count", "", nil, 200, `"omitted":1,`},
		{"bad filter", "?filter=all", nil, 400, "INVALID_FILTER"},
		{"offline", "", prscan.ErrOffline, 409, `"OFFLINE"`},
		{"no identity", "?filter=mine", &forge.Error{Err: forge.ErrNoIdentity}, 422, "IDENTITY_UNAVAILABLE"},
		{"not found", "", &forge.Error{Err: forge.ErrNotFound}, 422, "INTEGRATION_REPOSITORY_INACCESSIBLE"},
		{"unsupported remote", "", prscan.ErrInvalidInput, 422, "WORKSPACE_REMOTE_UNSUPPORTED"},
		{"forge down", "", errors.New("boom"), 502, "FORGE_REQUEST_FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakePRLister{list: prscan.PRList{Repository: "github.com/acme/app", Items: []prscan.ListedPR{{Number: 7}}, Omitted: 1}, err: tc.err}
			s.prScans = fake
			req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/pull-requests"+tc.query, nil)
			res := httptest.NewRecorder()
			testHandler(s).ServeHTTP(res, req)
			if res.Code != tc.want || !strings.Contains(res.Body.String(), tc.code) {
				t.Fatalf("status=%d body=%s, want %d/%s", res.Code, res.Body.String(), tc.want, tc.code)
			}
			if tc.name == "ok" && fake.filter != "review" {
				t.Fatalf("filter = %q, want review", fake.filter)
			}
		})
	}
}

// TestWorkspaceReportsPRRepositoryOnlyForForgeRemotes: the inbox tab keys
// off pr_repository, which appears only when origin parses.
func TestWorkspaceReportsPRRepositoryOnlyForForgeRemotes(t *testing.T) {
	s := testServer(t)
	for _, tc := range []struct {
		origin string
		want   string
	}{
		{"https://github.com/Acme/App.git", `"pr_repository":"github.com/Acme/App"`},
		{"https://gitlab.com/acme/app.git", ""},
	} {
		root := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", tc.origin}} {
			if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: root, GitRepository: true})
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		testHandler(s).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/workspaces/"+work.ID, nil))
		body := res.Body.String()
		if res.Code != 200 || (tc.want != "" && !strings.Contains(body, tc.want)) || (tc.want == "" && strings.Contains(body, "pr_repository")) {
			t.Fatalf("origin %s: status=%d body=%s", tc.origin, res.Code, body)
		}
	}
}

type fakePRCommenter struct {
	prScanRequestBuilder
	err   error
	got   prscan.CommentRequest
	calls int
}

func (f *fakePRCommenter) Comment(_ context.Context, _ string, req prscan.CommentRequest) (prscan.CommentResult, error) {
	f.calls++
	f.got = req
	return prscan.CommentResult{Body: "b", BodySHA256: "h", Posted: !req.DryRun}, f.err
}

func TestPRCommentMapsOutcomes(t *testing.T) {
	s := testServer(t)
	scanPath := "http://127.0.0.1/api/v1/scans/00000000-0000-4000-8000-000000000001/pr-comment"
	for _, tc := range []struct {
		name string
		body string
		err  error
		want int
		code string
	}{
		{"preview", `{"dry_run":true}`, nil, 200, `"body_sha256":"h"`},
		{"post", `{"body_sha256":"h","confirm_new":true}`, nil, 200, `"posted":true`},
		{"body text is not accepted", `{"body":"evil"}`, nil, 400, "INVALID_JSON"},
		{"target is not accepted", `{"dry_run":true,"pr_number":9}`, nil, 400, "INVALID_JSON"},
		{"hash required", `{}`, prscan.ErrCommentHashRequired, 400, "BODY_SHA256_REQUIRED"},
		{"body changed", `{"body_sha256":"x"}`, prscan.ErrCommentBodyChanged, 409, "COMMENT_BODY_CHANGED"},
		{"stale", `{"body_sha256":"h"}`, prscan.ErrScanStale, 409, "PR_SCAN_STALE"},
		{"confirm", `{"body_sha256":"h"}`, prscan.ErrCommentConfirmationRequired, 409, "COMMENT_CONFIRMATION_REQUIRED"},
		{"not pr scan", `{"dry_run":true}`, prscan.ErrNotPRScan, 422, "NOT_A_PR_SCAN"},
		{"anonymous", `{"body_sha256":"h"}`, prscan.ErrCredentialRequired, 422, "INTEGRATION_CREDENTIAL_REQUIRED"},
		{"forbidden", `{"body_sha256":"h"}`, prscan.ErrCommentForbidden, 422, "COMMENT_PERMISSION_DENIED"},
		{"unknown outcome", `{"body_sha256":"h"}`, prscan.ErrCommentOutcomeUnknown, 502, "COMMENT_OUTCOME_UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakePRCommenter{err: tc.err}
			s.prScans = fake
			res := httptest.NewRecorder()
			testHandler(s).ServeHTTP(res, httptest.NewRequest(http.MethodPost, scanPath, strings.NewReader(tc.body)))
			if res.Code != tc.want || !strings.Contains(res.Body.String(), tc.code) {
				t.Fatalf("status=%d body=%s, want %d/%s", res.Code, res.Body.String(), tc.want, tc.code)
			}
			if tc.name == "post" && (fake.got.BodySHA256 != "h" || !fake.got.ConfirmNew || fake.got.DryRun) {
				t.Fatalf("request = %#v", fake.got)
			}
		})
	}

	settings, _ := s.db.AppSettings(context.Background())
	settings.Offline = true
	if err := s.db.SaveAppSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	fake := &fakePRCommenter{}
	s.prScans = fake
	res := httptest.NewRecorder()
	testHandler(s).ServeHTTP(res, httptest.NewRequest(http.MethodPost, scanPath, strings.NewReader(`{"body_sha256":"h"}`)))
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), `"OFFLINE"`) || fake.calls != 0 {
		t.Fatalf("offline post status=%d body=%s calls=%d", res.Code, res.Body.String(), fake.calls)
	}
}

func TestPRScanRejectsInvalidFailOn(t *testing.T) {
	s := testServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/pr-scans", strings.NewReader(`{"pr":"7","fail_on":"severe"}`))
	res := httptest.NewRecorder()
	testHandler(s).ServeHTTP(res, req)
	if res.Code != 400 || !strings.Contains(res.Body.String(), `"fail_on"`) {
		t.Fatalf("status=%d body=%s, want 400 on fail_on", res.Code, res.Body.String())
	}
}

func TestPRScanOfflineConflictUsesOfflineCode(t *testing.T) {
	s := testServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: t.TempDir(), GitRepository: true})
	if err != nil {
		t.Fatal(err)
	}
	settings, err := s.db.AppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.Offline = true
	if err := s.db.SaveAppSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/pr-scans", strings.NewReader(`{"pr":"7"}`))
	res := httptest.NewRecorder()
	testHandler(s).ServeHTTP(res, req)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), `"OFFLINE"`) {
		t.Fatalf("offline status=%d body=%s, want 409/OFFLINE", res.Code, res.Body.String())
	}
}
