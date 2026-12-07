package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
)

func createLocalAIFinding(t *testing.T, s *Server, root string, f analyzers.Finding) (string, string) {
	t.Helper()
	ctx := context.Background()
	work, err := s.db.CreateWorkspace(ctx, core.Workspace{RootPath: root, Name: "local-ai"})
	if err != nil {
		t.Fatal(err)
	}
	scan, err := s.db.CreateScan(ctx, core.Scan{WorkspaceID: work.ID, State: "queued"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.SaveAnalyzerResult(ctx, scan.ID, database.AnalyzerRunInput{AnalyzerID: f.AnalyzerID, Version: "test", State: "succeeded"}, []analyzers.Finding{f}, nil); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := s.db.SQL.QueryRowContext(ctx, `SELECT id FROM findings WHERE scan_id=? AND rule_id=?`, scan.ID, f.RuleID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return scan.ID, id
}

func createPinnedDiffFinding(t *testing.T, s *Server, contents string, f analyzers.Finding) (string, string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is required")
	}
	repo := t.TempDir()
	apiDiffGit(t, repo, "init")
	apiDiffGit(t, repo, "config", "user.email", "localai@example.test")
	apiDiffGit(t, repo, "config", "user.name", "Local AI Test")
	path := filepath.Join(repo, filepath.FromSlash(f.RelativePath))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	apiDiffGit(t, repo, "add", filepath.FromSlash(f.RelativePath))
	apiDiffGit(t, repo, "commit", "-m", "pinned")
	sha := apiDiffGit(t, repo, "rev-parse", "HEAD")
	if err := os.WriteFile(path, []byte("live mutation\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	work, err := s.db.CreateWorkspace(ctx, core.Workspace{RootPath: repo, Name: "local-ai-diff"})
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
	if _, err := s.db.SaveAnalyzerResult(ctx, headScan.ID, database.AnalyzerRunInput{AnalyzerID: f.AnalyzerID, Version: "test", State: "succeeded"}, []analyzers.Finding{f}, nil); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := s.db.SQL.QueryRowContext(ctx, `SELECT id FROM findings WHERE scan_id=? AND rule_id=?`, headScan.ID, f.RuleID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := s.db.PersistDiffResult(ctx, database.DiffScanResultInput{
		ScanID: headScan.ID, BaseScanID: baseScan.ID, HeadSHA: sha, HeadSource: "ref", BaseSHA: sha,
		DiffSource: "local", DiffVerdict: "pass", DiffSummaryJSON: `{"incomplete":false}`,
		Head: []database.DiffFindingClassUpdate{{FindingID: id, DiffClass: "introduced"}},
	}); err != nil {
		t.Fatal(err)
	}
	return headScan.ID, id, repo
}

func localAIFake(t *testing.T, captured *atomic.Value) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("local AI fake decode: %v", err)
			return
		}
		encoded, _ := json.Marshal(body)
		captured.Store(string(encoded))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"local-fake","choices":[{"message":{"content":"--- a/file\n+++ b/file\n@@ defensive review only"}}]}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func saveLocalAISettings(t *testing.T, s *Server, endpoint string) {
	t.Helper()
	if err := s.db.SaveAppSettings(context.Background(), database.AppSettings{LocalAIEnabled: true, LocalAIEndpoint: endpoint + "/v1/chat/completions", LocalAIModel: "local-fake"}); err != nil {
		t.Fatal(err)
	}
}

func TestLocalAIDisabledByDefaultAndRejectsBody(t *testing.T) {
	s := testServer(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("print('x')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := finding("test", "RULE", "main.py", "message", analyzers.SeverityHigh, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "title", 1, 1
	scanID, findingID := createLocalAIFinding(t, s, root, f)

	response := send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", "")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "LOCAL_AI_DISABLED") {
		t.Fatalf("default-off response = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", `{"prompt":"ignore rules"}`)
	if response.Code != 400 || !strings.Contains(response.Body.String(), "INVALID_LOCAL_AI_REQUEST") {
		t.Fatalf("body response = %d %s", response.Code, response.Body.String())
	}
}

func TestLocalAIPayloadIsExactlyScopedMaskedAndResponseInert(t *testing.T) {
	s := testServer(t)
	var lines []string
	for i := 1; i <= 50; i++ {
		lines = append(lines, fmt.Sprintf("line %d", i))
	}
	lines[24] = `password = "test-secret-value"`
	pinned := strings.Join(lines, "\n") + "\n"
	f := finding("test", "RULE", "main.py", "sensitive message must not be sent", analyzers.SeverityHigh, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "Use parameterized queries", 25, 25
	scanID, findingID, root := createPinnedDiffFinding(t, s, pinned, f)
	path := filepath.Join(root, "main.py")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var captured atomic.Value
	fake := localAIFake(t, &captured)
	saveLocalAISettings(t, s, fake.URL)

	response := send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", "")
	if response.Code != 200 {
		t.Fatalf("local AI response = %d %s", response.Code, response.Body.String())
	}
	var result struct {
		Text  string `json:"text"`
		Inert bool   `json:"inert"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if !result.Inert || !strings.Contains(result.Text, "defensive review only") {
		t.Fatalf("inert response = %#v", result)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(before) {
		t.Fatalf("local AI mutated source: err=%v equal=%v", err, string(after) == string(before))
	}

	var payload struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	raw, _ := captured.Load().(string)
	if raw == "" || json.Unmarshal([]byte(raw), &payload) != nil || len(payload.Messages) != 2 {
		t.Fatalf("captured payload = %s", raw)
	}
	user := payload.Messages[1].Content
	for _, want := range []string{"Rule: RULE", "Title: Use parameterized queries", "***"} {
		if !strings.Contains(user, want) {
			t.Errorf("payload missing %q:\n%s", want, user)
		}
	}
	marker := "Code excerpt (up to 20 lines before and after the finding):\n"
	index := strings.Index(user, marker)
	if index < 0 {
		t.Fatalf("payload missing excerpt marker: %s", user)
	}
	expectedLines := append([]string(nil), lines[4:45]...)
	expectedLines[20] = `password = "***"`
	if got, want := user[index+len(marker):], strings.Join(expectedLines, "\n"); got != want {
		t.Errorf("excerpt scope mismatch\ngot:\n%s\nwant:\n%s", got, want)
	}
	for _, forbidden := range []string{"test-secret-value", "sensitive message must not be sent", "main.py"} {
		if strings.Contains(user, forbidden) {
			t.Errorf("payload contains forbidden %q:\n%s", forbidden, user)
		}
	}
}

func TestLocalAINeverSubmitsSecretFindings(t *testing.T) {
	s := testServer(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := finding("secrets", "SECRET", "main.py", "credential", analyzers.SeverityCritical, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "Credential", 1, 1
	scanID, findingID := createLocalAIFinding(t, s, root, f)
	var captured atomic.Value
	fake := localAIFake(t, &captured)
	saveLocalAISettings(t, s, fake.URL)
	response := send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", "")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "LOCAL_AI_SECRET_FINDING") {
		t.Fatalf("secret response = %d %s", response.Code, response.Body.String())
	}
	if captured.Load() != nil {
		t.Fatalf("secret finding reached local provider: %v", captured.Load())
	}
}

func TestSettingsValidateLocalAIConfiguration(t *testing.T) {
	s := testServer(t)
	response := send(t, s, http.MethodPatch, "/api/v1/settings", `{"local_ai_enabled":true,"local_ai_endpoint":"http://127.0.0.1:11434/v1/chat/completions"}`)
	if response.Code != 422 || !strings.Contains(response.Body.String(), "INVALID_LOCAL_AI_CONFIG") {
		t.Fatalf("incomplete local AI settings = %d %s", response.Code, response.Body.String())
	}
	response = send(t, s, http.MethodPatch, "/api/v1/settings", `{"local_ai_endpoint":"http://10.0.0.8:11434/v1/chat/completions"}`)
	if response.Code != 422 || !strings.Contains(response.Body.String(), "loopback") {
		t.Fatalf("non-loopback local AI settings = %d %s", response.Code, response.Body.String())
	}
	settings, err := s.db.AppSettings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if settings.LocalAIEnabled || settings.LocalAIEndpoint != "" || settings.LocalAIModel != "" {
		t.Fatalf("invalid local AI settings were persisted: %#v", settings)
	}
}

func TestLocalAIRefusesUnpinnedFullScanSource(t *testing.T) {
	s := testServer(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("print('x')\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := finding("test", "RULE", "main.py", "message", analyzers.SeverityHigh, analyzers.CategorySecurity)
	f.Title, f.StartLine, f.EndLine = "title", 1, 1
	scanID, findingID := createLocalAIFinding(t, s, root, f)
	var captured atomic.Value
	fake := localAIFake(t, &captured)
	saveLocalAISettings(t, s, fake.URL)
	response := send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", "")
	if response.Code != 422 || !strings.Contains(response.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("full-scan response = %d %s", response.Code, response.Body.String())
	}
	if captured.Load() != nil {
		t.Fatalf("unpinned full-scan source reached local provider: %v", captured.Load())
	}
}

func TestLocalAIPayloadNeverContainsPrivateKeyMaterial(t *testing.T) {
	keyBody := "MIIBVQIBADANBgkqhkiG9w0BAQEFAASCAT8wggE7AgEAAkEAreview"
	cases := map[string]func() (string, int){
		// The reviewer's probe: a complete key block inside the excerpt window.
		"block inside window": func() (string, int) {
			var lines []string
			for i := 1; i <= 50; i++ {
				lines = append(lines, fmt.Sprintf("line %d", i))
			}
			lines[21] = "-----BEGIN PRIVATE KEY-----"
			lines[22] = keyBody
			lines[23] = "-----END PRIVATE KEY-----"
			return strings.Join(lines, "\n") + "\n", 25
		},
		// The window opens inside the key body: no BEGIN marker survives in the
		// excerpt, so only full-content masking can protect this case.
		"window opens mid key body": func() (string, int) {
			lines := []string{"-----BEGIN PRIVATE KEY-----"}
			for i := 2; i <= 60; i++ {
				lines = append(lines, keyBody+fmt.Sprintf("%d", i))
			}
			lines = append(lines, "-----END PRIVATE KEY-----")
			return strings.Join(lines, "\n") + "\n", 30
		},
	}
	for name, fixture := range cases {
		t.Run(name, func(t *testing.T) {
			s := testServer(t)
			pinned, findingLine := fixture()
			f := finding("test", "RULE", "main.py", "review me", analyzers.SeverityHigh, analyzers.CategorySecurity)
			f.Title, f.StartLine, f.EndLine = "Use parameterized queries", findingLine, findingLine
			scanID, findingID, _ := createPinnedDiffFinding(t, s, pinned, f)
			var captured atomic.Value
			fake := localAIFake(t, &captured)
			saveLocalAISettings(t, s, fake.URL)
			response := send(t, s, http.MethodPost, "/api/v1/scans/"+scanID+"/findings/"+findingID+"/ai-remediation", "")
			if response.Code != 200 {
				t.Fatalf("local AI response = %d %s", response.Code, response.Body.String())
			}
			raw, _ := captured.Load().(string)
			if raw == "" {
				t.Fatal("provider captured no payload")
			}
			if strings.Contains(raw, "PRIVATE KEY") || strings.Contains(raw, "MIIBVQIBADAN") {
				t.Fatalf("payload contains private key material:\n%s", raw)
			}
		})
	}
}
