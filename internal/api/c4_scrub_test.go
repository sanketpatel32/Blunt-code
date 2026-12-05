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
	"bluntcode/internal/analyzers/secrets"
	"bluntcode/internal/analyzers/trivy"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/events"
	"bluntcode/internal/scans"
)

const c4SyntheticNPMToken = "npm_9f8e7d6c5b4a3210fedcba9876543210abcd"
const c4FixtureSourceLine = `print("` + c4SyntheticNPMToken + `")`

const c4FakeToolTemplate = `package main

import (
	"encoding/json"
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
		runGitleaks(args, strings.Contains(base, "fail"))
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

func runGitleaks(args []string, failing bool) {
	source := argAfter(args, "--source")
	reportPath := argAfter(args, "--report-path")
	rel, line, lineNumber, found := findToken(source)
	if !found {
		fmt.Fprintf(os.Stderr, "seeded npm-shaped value not found under %s\n", source)
		os.Exit(2)
	}
	if reportPath == "" {
		fmt.Fprintln(os.Stderr, "--report-path missing")
		os.Exit(2)
	}
	startColumn := strings.Index(line, token) + 1
	item := map[string]any{
		"RuleID":      "npm-access-token",
		"Description": "Identified an npm access token",
		"StartLine":   lineNumber,
		"EndLine":     lineNumber,
		"StartColumn": startColumn,
		"EndColumn":   startColumn + len(token) - 1,
		"Match":       line,
		"Line":        line,
		"Secret":      token,
		"File":        rel,
		"Entropy":     4.1,
		"Tags":        []string{},
		"Fingerprint": fmt.Sprintf("%s:npm-access-token:%d", rel, lineNumber),
	}
	report, err := json.Marshal([]map[string]any{item})
	if err != nil {
		fmt.Fprintf(os.Stderr, "marshal report: %v\n", err)
		os.Exit(2)
	}
	if err := os.WriteFile(reportPath, report, 0o600); err != nil {
		fmt.Fprintf(os.Stderr, "write report: %v\n", err)
		os.Exit(2)
	}
	// A real successful gitleaks run writes JSON only to --report-path. Keep
	// process stdout empty so this exercises the production adapter's file to
	// AnalyzerResult.Stdout handoff instead of a shortcut around it.
	if failing {
		fmt.Fprintf(os.Stderr, "fatal report fragment {\"Secret\":%q}\n", token)
		os.Exit(1)
	}
}

func findToken(root string) (string, string, int, bool) {
	data, err := os.ReadFile(filepath.Join(root, "config.py"))
	if err != nil {
		return "", "", 0, false
	}
	for i, candidate := range strings.Split(string(data), "\n") {
		if strings.Contains(candidate, token) {
			return "config.py", strings.TrimSuffix(candidate, "\r"), i + 1, true
		}
	}
	return "", "", 0, false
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
	for _, name := range []string{"gitleaks", "gitleaks-fail", "trivy", "python"} {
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
		// The seeded value is synthetic and npm-shaped, but it sits in an
		// ordinary expression rather than a credential assignment. The built-in
		// detector has no npm rule and its generic rule requires a credential
		// key, so only the external gitleaks rule should recognize it.
		"config.py":         c4FixtureSourceLine + "\n",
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

type c4Harness struct {
	paths       config.Paths
	db          *database.DB
	bus         *events.Bus
	server      *Server
	scanService *scans.Service
	work        core.Workspace
}

func newC4Harness(t *testing.T, executables map[string]string, gitleaksExecutable string) *c4Harness {
	t.Helper()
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

	registry := analyzers.NewRegistry()
	for _, adapter := range []analyzers.Analyzer{
		gitleaks.New(gitleaksExecutable, "fake-external-v1"),
		trivy.New(executables["trivy"], "fake-external-v1"),
		checkov.New(executables["python"], "fake-external-v1"),
	} {
		if err := registry.Register(adapter); err != nil {
			t.Fatal(err)
		}
	}
	bus := events.New()
	scanService := scans.New(db, registry, bus, paths.ReportsDir, paths.ToolsDir, nil)
	return &c4Harness{
		paths:       paths,
		db:          db,
		bus:         bus,
		server:      New(db, bus, scanService, nil, paths, "test", nil),
		scanService: scanService,
		work:        work,
	}
}

func startC4DeepScan(t *testing.T, h *c4Harness) core.Scan {
	t.Helper()
	scan, err := h.scanService.DiscoverAndStart(context.Background(), h.work, "deep", nil)
	if err != nil {
		t.Fatal(err)
	}
	return waitForC4Terminal(t, h.db, scan.ID)
}

func waitForC4Terminal(t *testing.T, db *database.DB, scanID string) core.Scan {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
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

func c4APIGet(t *testing.T, server *Server, path string) string {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
	request.Header.Set("Authorization", "Bearer "+server.Token())
	response := httptest.NewRecorder()
	server.Handler().ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s: %d %s", path, response.Code, response.Body.String())
	}
	return response.Body.String()
}

func c4ReplayedEvents(t *testing.T, bus *events.Bus, scanID string) []events.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	var drained []events.Event
	for time.Now().Before(deadline) {
		drained = drainC4Events(bus, scanID)
		for _, event := range drained {
			if event.Type == "scan.completed" {
				return drained
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("scan.completed event missing: %s", c4MarshalEvents(t, drained))
	return nil
}

func drainC4Events(bus *events.Bus, scanID string) []events.Event {
	ch, unsubscribe := bus.Subscribe(scanID)
	defer unsubscribe()
	out := []events.Event{}
	for {
		select {
		case event := <-ch:
			out = append(out, event)
		default:
			return out
		}
	}
}

func c4MarshalEvents(t *testing.T, list []events.Event) string {
	t.Helper()
	var out strings.Builder
	for _, event := range list {
		data, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(data)
		out.WriteByte('\n')
	}
	return out.String()
}

func c4LogText(t *testing.T, paths config.Paths) string {
	t.Helper()
	entries, err := os.ReadDir(paths.LogsDir)
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".log") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(paths.LogsDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		logs.Write(data)
		logs.WriteByte('\n')
	}
	return logs.String()
}

func c4AnalyzerLog(t *testing.T, paths config.Paths, scanID, analyzerID string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(paths.LogsDir, scanID+"-"+analyzerID+".log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func assertNoC4RawLeak(t *testing.T, label, text string) {
	t.Helper()
	for _, raw := range []string{c4SyntheticNPMToken, c4FixtureSourceLine} {
		if strings.Contains(text, raw) {
			t.Fatalf("%s leaks raw secret-bearing output %q: %s", label, raw, text)
		}
	}
}

func assertNoC4RawReportInLog(t *testing.T, text string) {
	t.Helper()
	assertNoC4RawLeak(t, "diagnostic logs", text)
	for _, raw := range []string{`"Match"`, `"Line"`, "npm-access-token"} {
		if strings.Contains(text, raw) {
			t.Fatalf("diagnostic logs contain raw report fragment %q: %s", raw, text)
		}
	}
}

func assertC4ExternalToolsRan(t *testing.T, markers map[string]string) {
	t.Helper()
	for _, tool := range []string{"gitleaks", "trivy", "checkov"} {
		if got := c4InvocationCount(t, markers[tool]); got != 1 {
			t.Fatalf("%s external process ran %d times, want 1", tool, got)
		}
	}
}

func assertC4GitleaksScratchRemoved(t *testing.T, scanID string) {
	t.Helper()
	path := filepath.Join(os.TempDir(), "bluntcode-gitleaks-"+scanID+".json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("gitleaks scratch report still exists or cannot be checked: %s (err=%v)", path, err)
	}
}

// TestDeepScanScrubsSuccessfulAnalyzerSecretOutput is the positive C4 deep-scan
// acceptance path: production adapter Plan/Run/Normalize code reads a report
// file whose raw Match/Line/Secret values never cross API, event, or log
// boundaries. A direct detector probe proves the built-in rules do not
// recognize the npm-shaped value outside a credential assignment.
func TestDeepScanScrubsSuccessfulAnalyzerSecretOutput(t *testing.T) {
	ResetRateLimiter()
	if masked := secrets.Mask(c4FixtureSourceLine); masked != c4FixtureSourceLine {
		t.Fatalf("built-in detector recognizes the non-assignment source: %q", masked)
	}
	executables, markers := buildC4FakeTools(t)
	h := newC4Harness(t, executables, executables["gitleaks"])

	final := startC4DeepScan(t, h)
	if final.State != "completed" {
		t.Fatalf("scan state = %q, want completed (error: %s)", final.State, final.ErrorSummary)
	}
	assertC4ExternalToolsRan(t, markers)
	assertC4GitleaksScratchRemoved(t, final.ID)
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

	runs, err := h.db.AnalyzerRuns(context.Background(), final.ID)
	if err != nil {
		t.Fatal(err)
	}
	runStates := map[string]string{}
	for _, run := range runs {
		runStates[run.AnalyzerID] = run.State
	}
	for _, analyzerID := range []string{"gitleaks-secrets", "container-trivy", "iac-checkov"} {
		if runStates[analyzerID] != "succeeded" {
			t.Fatalf("%s run state = %q, want succeeded: %#v", analyzerID, runStates[analyzerID], runs)
		}
	}

	findings, err := h.db.Findings(context.Background(), final.ID)
	if err != nil {
		t.Fatal(err)
	}
	var gitleaksFindings []analyzers.Finding
	for _, finding := range findings {
		if finding.AnalyzerID == "gitleaks-secrets" {
			gitleaksFindings = append(gitleaksFindings, finding)
		}
	}
	if len(gitleaksFindings) != 1 {
		t.Fatalf("normalized gitleaks findings = %#v, want exactly one", gitleaksFindings)
	}
	finding := gitleaksFindings[0]
	if finding.RuleID != "npm-access-token" || finding.RelativePath != "config.py" || finding.StartLine != 1 || finding.EndLine != 1 {
		t.Fatalf("unexpected normalized gitleaks finding: %#v", finding)
	}
	if got := finding.Metadata["preview"]; got != "npm_…" {
		t.Fatalf("secret preview = %#v, want npm_…", got)
	}
	if got, ok := finding.Metadata["secret_length"].(float64); !ok || int(got) != len(c4SyntheticNPMToken) {
		t.Fatalf("secret length metadata = %#v, want %d", finding.Metadata["secret_length"], len(c4SyntheticNPMToken))
	}
	findingJSON, err := json.Marshal(finding)
	if err != nil {
		t.Fatal(err)
	}
	assertNoC4RawLeak(t, "normalized finding", string(findingJSON))

	scanBody := c4APIGet(t, h.server, "/api/v1/scans/"+final.ID)
	assertNoC4RawLeak(t, "API scan response", scanBody)
	findingsBody := c4APIGet(t, h.server, "/api/v1/scans/"+final.ID+"/findings")
	assertNoC4RawLeak(t, "API findings response", findingsBody)

	replayed := c4ReplayedEvents(t, h.bus, final.ID)
	assertNoC4RawLeak(t, "event history", c4MarshalEvents(t, replayed))

	logText := c4LogText(t, h.paths)
	assertNoC4RawReportInLog(t, logText)
	for _, analyzerID := range []string{"gitleaks-secrets", "container-trivy", "iac-checkov"} {
		analyzerLog := c4AnalyzerLog(t, h.paths, final.ID, analyzerID)
		if !strings.Contains(analyzerLog, "exit_code: 0") || !strings.Contains(analyzerLog, "stdout_bytes:") || strings.Contains(analyzerLog, "stdout_bytes: 0\n") {
			t.Fatalf("successful %s diagnostic does not prove report-file capture: %s", analyzerID, analyzerLog)
		}
	}
}

// TestDeepScanScrubsFailedGitleaksDiagnostics keeps the failure-path C4
// acceptance case: a nonzero gitleaks process writes scratch output and then
// fails with a secret-labeled stderr fragment. The scratch file is removed and
// the persisted/emitted diagnostic carries only the scrubbed fragment.
func TestDeepScanScrubsFailedGitleaksDiagnostics(t *testing.T) {
	ResetRateLimiter()
	executables, markers := buildC4FakeTools(t)
	h := newC4Harness(t, executables, executables["gitleaks-fail"])

	final := startC4DeepScan(t, h)
	if final.State != "completed_with_warnings" {
		t.Fatalf("scan state = %q, want completed_with_warnings (error: %s)", final.State, final.ErrorSummary)
	}
	assertC4ExternalToolsRan(t, markers)
	assertC4GitleaksScratchRemoved(t, final.ID)

	scanBody := c4APIGet(t, h.server, "/api/v1/scans/"+final.ID)
	assertNoC4RawLeak(t, "API scan response", scanBody)
	var detail struct {
		AnalyzerRuns []map[string]any `json:"analyzer_runs"`
	}
	if err := json.Unmarshal([]byte(scanBody), &detail); err != nil {
		t.Fatal(err)
	}
	var apiError string
	for _, run := range detail.AnalyzerRuns {
		if run["analyzer_id"] == "gitleaks-secrets" {
			if run["status"] != "failed" {
				t.Fatalf("gitleaks API run status = %#v, want failed: %#v", run["status"], detail.AnalyzerRuns)
			}
			apiError, _ = run["message"].(string)
		}
	}
	if !strings.Contains(apiError, "gitleaks exited 1") || !strings.Contains(apiError, `"Secret":"***"`) {
		t.Fatalf("API analyzer error is missing the scrubbed secret assignment: %q", apiError)
	}

	replayed := c4ReplayedEvents(t, h.bus, final.ID)
	eventText := c4MarshalEvents(t, replayed)
	assertNoC4RawLeak(t, "event history", eventText)
	var eventError string
	for _, event := range replayed {
		if event.Type != "analyzer.failed" {
			continue
		}
		data, _ := event.Data.(map[string]any)
		if data["analyzer_id"] == "gitleaks-secrets" {
			eventError, _ = data["error"].(string)
		}
	}
	if !strings.Contains(eventError, "gitleaks exited 1") || !strings.Contains(eventError, `"Secret":"***"`) {
		t.Fatalf("analyzer.failed event is missing the scrubbed secret assignment: %q", eventError)
	}

	logText := c4LogText(t, h.paths)
	assertNoC4RawReportInLog(t, logText)
	gitleaksLog := c4AnalyzerLog(t, h.paths, final.ID, "gitleaks-secrets")
	for _, want := range []string{"exit_code: 1", "stdout_bytes:", `"Secret":"***"`} {
		if !strings.Contains(gitleaksLog, want) {
			t.Fatalf("failed gitleaks diagnostic missing %q: %s", want, gitleaksLog)
		}
	}
}
