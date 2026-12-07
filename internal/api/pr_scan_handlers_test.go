package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"bluntcode/internal/core"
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
