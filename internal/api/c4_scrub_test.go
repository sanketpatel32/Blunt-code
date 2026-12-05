package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/checkov"
	"bluntcode/internal/analyzers/gitleaks"
	"bluntcode/internal/analyzers/trivy"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/events"
	"bluntcode/internal/scans"
)

const c4SyntheticNPMToken = "npm_9f8e7d6c5b4a3210fedcba9876543210abcd"

const c4FakeToolTemplate = `package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const token = @@TOKEN@@
const gitleaksMarker = @@GITLEAKS_MARKER@@
const trivyMarker = @@TRIVY_MARKER@@
const checkovMarker = @@CHECKOV_MARKER@@

func main() {
	base := strings.ToLower(filepath.Base(os.Args[0]))
	args := os.Args[1:]
	switch {
	case strings.Contains(base, "gitleaks"):
		mark(gitleaksMarker)
		report := fmt.Sprintf("[{\"RuleID\":\"npm-access-token\",\"Description\":\"Identified an npm access token\",\"StartLine\":1,\"EndLine\":1,\"StartColumn\":14,\"EndColumn\":54,\"Match\":%q,\"Secret\":%q,\"File\":\"config.py\",\"Entropy\":4.1,\"Tags\":[],\"Fingerprint\":\"config.py:npm-access-token:1\"}]", token, token)
		if path := argAfter(args, "--report-path"); path != "" {
			_ = os.WriteFile(path, []byte(report), 0o600)
		}
		fmt.Print(report)
		fmt.Fprintf(os.Stderr, "fatal report fragment {\"Secret\":%q}\n", token)
		os.Exit(1)
	case strings.Contains(base, "trivy"):
		if path := argAfter(args, "--output"); path != "" {
			mark(trivyMarker)
			_ = os.WriteFile(path, []byte("{\"SchemaVersion\":2,\"Results\":[]}"), 0o600)
		}
	case strings.Contains(base, "python"):
		if contains(args, "--version") {
			fmt.Println("3.3.16-fake")
			return
		}
		if dir := argAfter(args, "--output-file-path"); dir != "" {
			mark(checkovMarker)
			_ = os.MkdirAll(dir, 0o700)
			_ = os.WriteFile(filepath.Join(dir, "results_json.json"), []byte("[]"), 0o600)
		}
	}
}

func argAfter(args []string, flag string) string {
	for i, arg := range args {
		if arg == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

func contains(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func mark(path string) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	fmt.Fprintln(file, strings.Join(os.Args, " "))
}
`

func buildC4FakeTools(t *testing.T) (executables, markers map[string]string) {
	t.Helper()
	toolDir := t.TempDir()
	markerDir := t.TempDir()
	markers = map[string]string{
		"gitleaks": filepath.Join(markerDir, "gitleaks.invocations"),
		"trivy":    filepath.Join(markerDir, "trivy.invocations"),
		"checkov":  filepath.Join(markerDir, "checkov.invocations"),
	}
	source := strings.NewReplacer(
		"@@TOKEN@@", strconv.Quote(c4SyntheticNPMToken),
		"@@GITLEAKS_MARKER@@", strconv.Quote(markers["gitleaks"]),
		"@@TRIVY_MARKER@@", strconv.Quote(markers["trivy"]),
		"@@CHECKOV_MARKER@@", strconv.Quote(markers["checkov"]),
	).Replace(c4FakeToolTemplate)
	sourcePath := filepath.Join(toolDir, "fake_tool.go")
	if err := os.WriteFile(sourcePath, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}
	helper := filepath.Join(toolDir, "c4-fake-tool"+exeSuffix)
	build := exec.Command("go", "build", "-o", helper, sourcePath)
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build fake external tool: %v\n%s", err, output)
	}
	payload, err := os.ReadFile(helper)
	if err != nil {
		t.Fatal(err)
	}
	executables = map[string]string{}
	for _, name := range []string{"gitleaks", "trivy", "python"} {
		path := filepath.Join(toolDir, name+exeSuffix)
		if err := os.WriteFile(path, payload, 0o700); err != nil {
			t.Fatal(err)
		}
		executables[name] = path
	}
	return executables, markers
}

func c4InvocationCount(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return 0
	}
	return len(strings.Split(text, "\n"))
}

func writeC4Fixture(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		// The seeded value is synthetic and shaped like an npm token: gitleaks
		// knows that format, while the built-in detector has no npm rule.
		"config.py":         "NPM_TOKEN = \"" + c4SyntheticNPMToken + "\"\n",
		"package.json":      `{"name":"c4-fixture"}` + "\n",
		"package-lock.json": `{"lockfileVersion":3,"packages":{}}` + "\n",
		"main.tf":           `resource "aws_s3_bucket" "fixture" {}` + "\n",
	}
	for rel, content := range files {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func waitForC4Terminal(t *testing.T, db *database.DB, scanID string) core.Scan {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		scan, err := db.Scan(context.Background(), scanID)
		if err != nil {
			t.Fatal(err)
		}
		if terminalScanState(scan.State) {
			return scan
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("scan did not reach a terminal state")
	return core.Scan{}
}

// TestDeepScanScrubsAnalyzerSecretOutput is the C4 acceptance test: a deep
// scan routes the three external deep-scan tools, while a synthetic secret in
// deterministic gitleaks-shaped raw output never reaches diagnostic logs,
// events, or the API-exposed analyzer error.
func TestDeepScanScrubsAnalyzerSecretOutput(t *testing.T) {
	ResetRateLimiter()
	root := t.TempDir()
	writeC4Fixture(t, root)

	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	work, err := db.CreateWorkspace(context.Background(), core.Workspace{Name: "C4", RootPath: root})
	if err != nil {
		t.Fatal(err)
	}

	executables, markers := buildC4FakeTools(t)
	gitleaksAdapter := gitleaks.New(executables["gitleaks"], "fake-external-v1")
	trivyAdapter := trivy.New(executables["trivy"], "fake-external-v1")
	checkovAdapter := checkov.New(executables["python"], "fake-external-v1")
	registry := analyzers.NewRegistry()
	for _, adapter := range []analyzers.Analyzer{gitleaksAdapter, trivyAdapter, checkovAdapter} {
		if err := registry.Register(adapter); err != nil {
			t.Fatal(err)
		}
	}
	bus := events.New()
	reportsDir := filepath.Join(paths.DataDir, "reports")
	scanService := scans.New(db, registry, bus, reportsDir, paths.ToolsDir, nil)
	server := New(db, bus, scanService, nil, paths, "test", nil)

	scan, err := scanService.DiscoverAndStart(context.Background(), work, "deep", nil)
	if err != nil {
		t.Fatal(err)
	}
	final := waitForC4Terminal(t, db, scan.ID)
	if final.State != "completed_with_warnings" {
		t.Fatalf("scan state = %q, want completed_with_warnings (error: %s)", final.State, final.ErrorSummary)
	}

	for _, tool := range []string{"gitleaks", "trivy", "checkov"} {
		if got := c4InvocationCount(t, markers[tool]); got != 1 {
			t.Fatalf("%s external process ran %d times, want 1", tool, got)
		}
	}
	if final.Snapshot == nil {
		t.Fatal("snapshot missing")
	}
	var sawLockfile bool
	for _, input := range final.Snapshot.DependencyInputs {
		if input == "package-lock.json" {
			sawLockfile = true
		}
	}
	if !sawLockfile {
		t.Fatalf("dependency inputs = %v, want package-lock.json", final.Snapshot.DependencyInputs)
	}

	// API-exposed analyzer errors are scrubbed before persistence.
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/scans/"+scan.ID, nil)
	request.Header.Set("Authorization", "Bearer "+server.Token())
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET scan: %d %s", response.Code, response.Body.String())
	}
	apiBody := response.Body.String()
	if strings.Contains(apiBody, c4SyntheticNPMToken) {
		t.Fatalf("API scan response leaks the synthetic secret: %s", apiBody)
	}
	var detail struct {
		AnalyzerRuns []map[string]any `json:"analyzer_runs"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	var sawScrubbedAPIError bool
	for _, run := range detail.AnalyzerRuns {
		if run["analyzer_id"] == "gitleaks-secrets" {
			message, _ := run["message"].(string)
			sawScrubbedAPIError = strings.Contains(message, `"Secret":"***"`)
		}
	}
	if !sawScrubbedAPIError {
		t.Fatalf("API analyzer error is missing the scrubbed secret assignment: %#v", detail.AnalyzerRuns)
	}

	// Event history is replayed to late subscribers; every stored event must
	// already have been scrubbed at publication time.
	ch, unsubscribe := bus.Subscribe(scan.ID)
	defer unsubscribe()
	var eventText strings.Builder
	for {
		select {
		case event := <-ch:
			data, _ := json.Marshal(event)
			eventText.Write(data)
		default:
			goto eventsDrained
		}
	}
eventsDrained:
	if got := eventText.String(); strings.Contains(got, c4SyntheticNPMToken) {
		t.Fatalf("event history leaks the synthetic secret: %s", got)
	} else if !strings.Contains(got, `\"Secret\":\"***\"`) {
		t.Fatalf("event history is missing scrubbed secret evidence: %s", got)
	}

	// Diagnostic logs keep only scrubbed argv/stderr plus exit code and the
	// stdout byte count. Raw stdout (the gitleaks JSON report) is never written.
	logDir := filepath.Join(paths.DataDir, "logs")
	entries, err := os.ReadDir(logDir)
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(logDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		logs.Write(data)
		logs.WriteByte('\n')
	}
	logText := logs.String()
	if strings.Contains(logText, c4SyntheticNPMToken) || strings.Contains(logText, "npm-access-token") {
		t.Fatalf("diagnostic logs leak raw gitleaks output: %s", logText)
	}
	for _, want := range []string{"stdout_bytes:", "exit_code: 1", `{"Secret":"***"}`} {
		if !strings.Contains(logText, want) {
			t.Fatalf("diagnostic logs missing %q: %s", want, logText)
		}
	}
}
