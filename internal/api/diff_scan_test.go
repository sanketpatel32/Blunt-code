package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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

type apiIndexCaptureAnalyzer struct {
	mu       sync.Mutex
	contents map[string]string
}

func (a *apiIndexCaptureAnalyzer) ID() string          { return "api-index-capture" }
func (a *apiIndexCaptureAnalyzer) DisplayName() string { return "API Index Capture" }
func (a *apiIndexCaptureAnalyzer) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguageText}
}
func (a *apiIndexCaptureAnalyzer) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: "test"}
}
func (a *apiIndexCaptureAnalyzer) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	return nil
}
func (a *apiIndexCaptureAnalyzer) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	for _, file := range req.Files {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		a.mu.Lock()
		if a.contents == nil {
			a.contents = map[string]string{}
		}
		a.contents[req.ScanID] += "\n-- " + filepath.ToSlash(file) + " --\n" + string(data)
		a.mu.Unlock()
	}
	return analyzers.AnalyzerPlan{AnalyzerID: a.ID(), Version: "test"}, nil
}
func (a *apiIndexCaptureAnalyzer) Run(_ context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	return analyzers.AnalyzerResult{Plan: plan}, nil
}
func (a *apiIndexCaptureAnalyzer) Normalize(context.Context, analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	return nil, nil, nil
}
func (a *apiIndexCaptureAnalyzer) content(scanID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.contents[scanID]
}

func apiDiffGitWithIndex(t *testing.T, repo, indexPath string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = repo
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(name, "GIT_INDEX_FILE") {
			env = append(env, entry)
		}
	}
	cmd.Env = append(env, "GIT_INDEX_FILE="+indexPath)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s with handoff index: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func apiIndexScanRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	apiDiffGit(t, repo, "init")
	apiDiffGit(t, repo, "config", "user.email", "diff@example.test")
	apiDiffGit(t, repo, "config", "user.name", "Diff Test")
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("print('clean')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGit(t, repo, "add", "a.txt")
	apiDiffGit(t, repo, "commit", "-m", "base")
	return repo
}

func apiLockIndexContent(t *testing.T, repo string) []byte {
	t.Helper()
	defaultIndex, err := os.ReadFile(filepath.Join(repo, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	lockIndex := filepath.Join(repo, ".git", "index.lock")
	if err := os.WriteFile(lockIndex, defaultIndex, 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGitWithIndex(t, repo, lockIndex, "add", "--", "a.txt")
	content, err := os.ReadFile(lockIndex)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func postAPIIndexScan(t *testing.T, s *Server, work core.Workspace, payload map[string]any) core.Scan {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/diff-scans", strings.NewReader(string(body)))
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("diff scan status=%d body=%s, want 202", response.Code, response.Body.String())
	}
	var scan core.Scan
	if err := json.Unmarshal(response.Body.Bytes(), &scan); err != nil {
		t.Fatal(err)
	}
	if scan.ID == "" {
		t.Fatalf("accepted diff scan response has no id: %s", response.Body.String())
	}
	return scan
}

func finishAPIIndexScan(t *testing.T, s *Server, scanID string) core.Scan {
	t.Helper()
	final := waitForC4Terminal(t, s.db, scanID)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.scans.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	return final
}

func TestStartDiffScanUsesHandedOffIndexContent(t *testing.T) {
	repo := apiIndexScanRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("print('clean')\n# BC_HIGH handed-off index secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	indexContent := apiLockIndexContent(t, repo)
	capture := &apiIndexCaptureAnalyzer{}
	s := analyzersEndpointServer(t, capture)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: repo})
	if err != nil {
		t.Fatal(err)
	}

	scan := postAPIIndexScan(t, s, work, map[string]any{
		"base":          "HEAD",
		"head":          "index",
		"merge_base":    false,
		"profile":       "standard",
		"index_content": base64.StdEncoding.EncodeToString(indexContent),
	})
	final := finishAPIIndexScan(t, s, scan.ID)
	if final.State != "completed" {
		t.Fatalf("scan state=%s error=%q, want completed", final.State, final.ErrorSummary)
	}
	content := capture.content(scan.ID)
	if !strings.Contains(content, "BC_HIGH handed-off index secret") {
		t.Fatalf("head scan input did not come from the handed-off index:\n%s", content)
	}
}

func TestStartDiffScanIndexHeadWithoutOverrideUsesDefaultIndex(t *testing.T) {
	repo := apiIndexScanRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "a.txt"), []byte("print('clean')\n# BC_HIGH default index secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGit(t, repo, "add", "a.txt")
	capture := &apiIndexCaptureAnalyzer{}
	s := analyzersEndpointServer(t, capture)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: repo})
	if err != nil {
		t.Fatal(err)
	}

	scan := postAPIIndexScan(t, s, work, map[string]any{
		"base":       "HEAD",
		"head":       "index",
		"merge_base": false,
		"profile":    "standard",
	})
	final := finishAPIIndexScan(t, s, scan.ID)
	if final.State != "completed" {
		t.Fatalf("scan state=%s error=%q, want completed", final.State, final.ErrorSummary)
	}
	if content := capture.content(scan.ID); !strings.Contains(content, "BC_HIGH default index secret") {
		t.Fatalf("plain index scan did not use the repository default index:\n%s", content)
	}
}

func TestStartDiffScanMalformedIndexContentFailsClosed(t *testing.T) {
	repo := apiIndexScanRepo(t)
	s := analyzersEndpointServer(t, &apiIndexCaptureAnalyzer{})
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: repo})
	if err != nil {
		t.Fatal(err)
	}

	scan := postAPIIndexScan(t, s, work, map[string]any{
		"base":          "HEAD",
		"head":          "index",
		"merge_base":    false,
		"profile":       "standard",
		"index_content": base64.StdEncoding.EncodeToString([]byte("not a git index")),
	})
	final := finishAPIIndexScan(t, s, scan.ID)
	if final.State != "failed" {
		t.Fatalf("malformed index scan state=%s error=%q, want failed", final.State, final.ErrorSummary)
	}
}

func TestStartDiffScanRejectsIndexContentMisuse(t *testing.T) {
	s := analyzersEndpointServer(t)
	work, err := s.db.CreateWorkspace(context.Background(), core.Workspace{Name: "repo", RootPath: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	valid := base64.StdEncoding.EncodeToString([]byte("index"))
	for _, tt := range []struct {
		name string
		body string
	}{
		{name: "worktree head", body: `{"base":"HEAD","head":"worktree","index_content":"` + valid + `"}`},
		{name: "commit head", body: `{"base":"HEAD","head":"HEAD","index_content":"` + valid + `"}`},
		{name: "invalid base64", body: `{"base":"HEAD","head":"index","merge_base":false,"index_content":"not base64!"}`},
		{name: "empty", body: `{"base":"HEAD","head":"index","merge_base":false,"index_content":""}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/diff-scans", strings.NewReader(tt.body))
			response := httptest.NewRecorder()
			testHandler(s).ServeHTTP(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s, want 400", response.Code, response.Body.String())
			}
			if !strings.Contains(response.Body.String(), "INVALID_DIFF_REQUEST") || !strings.Contains(response.Body.String(), "index_content") {
				t.Fatalf("response does not reject index_content: %s", response.Body.String())
			}
		})
	}

	request := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/v1/workspaces/"+work.ID+"/scans", strings.NewReader(`{"profile":"standard","index_content":"`+valid+`"}`))
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "INVALID_JSON") {
		t.Fatalf("full scan accepted index_content: status=%d body=%s", response.Code, response.Body.String())
	}
	var scanCount int
	if err := s.db.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM scans`).Scan(&scanCount); err != nil {
		t.Fatal(err)
	}
	if scanCount != 0 {
		t.Fatalf("rejected requests created %d scan rows", scanCount)
	}
}
