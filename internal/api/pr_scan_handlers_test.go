package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
		{"omitted count", "", nil, 200, `"omitted":1}`},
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
