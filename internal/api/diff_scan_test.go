package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
)

func apiDiffGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestStartDiffScanAcceptsRepositoryRootWorkspace(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	apiDiffGit(t, repo, "init")
	apiDiffGit(t, repo, "config", "user.email", "diff@example.test")
	apiDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("print('base')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGit(t, repo, "add", "main.py")
	apiDiffGit(t, repo, "commit", "-m", "base")
	sha := apiDiffGit(t, repo, "rev-parse", "HEAD")

	s := analyzersEndpointServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: repo})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/diff-scans", strings.NewReader(`{"base":"`+sha+`"}`))
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("repository-root diff status=%d body=%s, want 202", response.Code, response.Body.String())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.scans.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestStartDiffScanRejectsWorkspaceBelowRepositoryRoot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	apiDiffGit(t, repo, "init")
	nested := filepath.Join(repo, "nested")
	if err := os.Mkdir(nested, 0o700); err != nil {
		t.Fatal(err)
	}
	s := analyzersEndpointServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "nested", RootPath: nested})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/diff-scans", strings.NewReader(`{"base":"HEAD"}`))
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("nested workspace diff status=%d body=%s, want 400", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "INVALID_DIFF_REQUEST") || !strings.Contains(response.Body.String(), "diff scans require the workspace root to be the repository root") {
		t.Fatalf("repository-root rejection missing from response: %s", response.Body.String())
	}
	var scanCount int
	if err := s.db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM scans`).Scan(&scanCount); err != nil {
		t.Fatal(err)
	}
	if scanCount != 0 {
		t.Fatalf("rejected diff created %d scan rows", scanCount)
	}
}

func TestDiffFixedRowsAndPinnedPreviewUseHeadScanID(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	apiDiffGit(t, repo, "init")
	apiDiffGit(t, repo, "config", "user.email", "diff@example.test")
	apiDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("pinned source\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGit(t, repo, "add", "main.py")
	apiDiffGit(t, repo, "commit", "-m", "pinned")
	sha := apiDiffGit(t, repo, "rev-parse", "HEAD")
	// Mutate the live tree after the pinned commit; preview must not follow it.
	if err := os.WriteFile(filepath.Join(repo, "main.py"), []byte("live mutation\nsecond\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	s := testServer(t)
	ctx := context.Background()
	work, err := s.db.CreateWorkspace(ctx, core.Workspace{Name: "diff", RootPath: repo})
	if err != nil {
		t.Fatal(err)
	}
	headScan, err := s.db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiff, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	baseScan, err := s.db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, Kind: core.ScanKindDiffBase, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	headFinding := finding("test", "HEADRULE", "main.py", "head issue", analyzers.SeverityHigh, analyzers.CategorySecurity)
	headFinding.StartLine, headFinding.EndLine = 1, 1
	if _, err := s.db.SaveAnalyzerResult(ctx, headScan.ID, database.AnalyzerRunInput{AnalyzerID: "test", Version: "test", State: "succeeded"}, []analyzers.Finding{headFinding}, nil); err != nil {
		t.Fatal(err)
	}
	fixedFinding := finding("test", "FIXEDRULE", "main.py", "fixed issue", analyzers.SeverityMedium, analyzers.CategorySecurity)
	fixedFinding.StartLine, fixedFinding.EndLine = 1, 1
	if _, err := s.db.SaveAnalyzerResult(ctx, baseScan.ID, database.AnalyzerRunInput{AnalyzerID: "test", Version: "test", State: "succeeded"}, []analyzers.Finding{fixedFinding}, nil); err != nil {
		t.Fatal(err)
	}
	var headFindingID, fixedFindingID string
	if err := s.db.SQL.QueryRowContext(ctx, `SELECT id FROM findings WHERE scan_id=? AND rule_id='HEADRULE'`, headScan.ID).Scan(&headFindingID); err != nil {
		t.Fatal(err)
	}
	if err := s.db.SQL.QueryRowContext(ctx, `SELECT id FROM findings WHERE scan_id=? AND rule_id='FIXEDRULE'`, baseScan.ID).Scan(&fixedFindingID); err != nil {
		t.Fatal(err)
	}
	if err := s.db.PersistDiffResult(ctx, database.DiffScanResultInput{
		ScanID: headScan.ID, BaseScanID: baseScan.ID, HeadSHA: sha, HeadSource: "ref", BaseSHA: sha,
		DiffSource: "local", DiffVerdict: "pass", DiffSummaryJSON: `{"incomplete":false}`,
		Head: []database.DiffFindingClassUpdate{{FindingID: headFindingID, DiffClass: "introduced"}},
		Base: []database.DiffFindingClassUpdate{{FindingID: fixedFindingID, DiffClass: "fixed"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.db.CompleteScan(ctx, headScan.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.db.CompleteScan(ctx, baseScan.ID, "completed", ""); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/scans/"+headScan.ID+"/findings?diff_class=fixed", nil)
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("fixed findings status=%d body=%s", response.Code, response.Body.String())
	}
	var page struct {
		Items []struct {
			ID        string `json:"id"`
			RuleID    string `json:"rule_id"`
			DiffClass string `json:"diff_class"`
		}
		Total int `json:"total"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || len(page.Items) != 1 || page.Items[0].ID != fixedFindingID || page.Items[0].DiffClass != "fixed" {
		t.Fatalf("fixed row not visible through head scan id: %#v", page)
	}

	request = httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/scans/"+headScan.ID+"/findings/"+fixedFindingID+"/preview", nil)
	response = httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("fixed preview status=%d body=%s", response.Code, response.Body.String())
	}
	body := response.Body.String()
	if !strings.Contains(body, "pinned source") || strings.Contains(body, "live mutation") {
		t.Fatalf("preview did not come from the pinned SHA after live mutation: %s", body)
	}

	var captured atomic.Value
	fake := localAIFake(t, &captured)
	saveLocalAISettings(t, s, fake.URL)
	request = httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/scans/"+headScan.ID+"/findings/"+fixedFindingID+"/ai-remediation", nil)
	response = httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("local AI fixed-row status=%d body=%s", response.Code, response.Body.String())
	}
	payload, _ := captured.Load().(string)
	if !strings.Contains(payload, "pinned source") || strings.Contains(payload, "live mutation") {
		t.Fatalf("local AI payload did not come from the pinned SHA after live mutation: %s", payload)
	}
}
