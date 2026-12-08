package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestReportSummaryIsCompactAndComplete pins the interactive-report contract:
// metadata and every aggregate the toolbar needs, but never the embedded row
// array that made /report scale with the whole scan.
func TestReportSummaryIsCompactAndComplete(t *testing.T) {
	s, scan := seedFindingsFilterAPI(t)

	get := func(path string) (*httptest.ResponseRecorder, map[string]json.RawMessage) {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil)
		response := httptest.NewRecorder()
		testHandler(s).ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, response.Code, response.Body.String())
		}
		var body map[string]json.RawMessage
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		return response, body
	}

	summaryResponse, summary := get("/api/v1/scans/" + scan.ID + "/report?view=summary")
	if _, ok := summary["findings"]; ok {
		t.Fatalf("summary must not embed finding rows: %s", summaryResponse.Body.String())
	}
	for _, key := range []string{"scan", "workspace", "metrics", "warnings", "comparison", "severity_counts", "status_counts", "facets", "suppressions"} {
		if _, ok := summary[key]; !ok {
			t.Fatalf("summary missing %s: %s", key, summaryResponse.Body.String())
		}
	}
	var statusCounts map[string]int
	if err := json.Unmarshal(summary["status_counts"], &statusCounts); err != nil {
		t.Fatal(err)
	}
	if statusCounts["new"] != 7 || statusCounts["persistent"] != 1 || statusCounts["suppressed"] != 1 {
		t.Fatalf("status counts: %#v", statusCounts)
	}
	var comparison map[string]int
	if err := json.Unmarshal(summary["comparison"], &comparison); err != nil {
		t.Fatal(err)
	}
	if comparison["new_count"] != 7 || comparison["persistent_count"] != 1 || comparison["fixed_count"] != 0 {
		t.Fatalf("comparison counts: %#v", comparison)
	}
	var facets struct {
		Analyzer map[string]int `json:"analyzer"`
		Category map[string]int `json:"category"`
	}
	if err := json.Unmarshal(summary["facets"], &facets); err != nil {
		t.Fatal(err)
	}
	if facets.Analyzer["ruff"] != 6 || facets.Analyzer["biome"] != 2 || facets.Category["correctness"] != 9 {
		t.Fatalf("facets: %#v", facets)
	}
	var suppressions []map[string]any
	if err := json.Unmarshal(summary["suppressions"], &suppressions); err != nil {
		t.Fatal(err)
	}
	if len(suppressions) != 1 || suppressions[0]["reason"] != "wontfix" {
		t.Fatalf("suppressions: %#v", suppressions)
	}

	fullResponse, full := get("/api/v1/scans/" + scan.ID + "/report")
	if _, ok := full["findings"]; !ok {
		t.Fatalf("the legacy full report must keep embedded findings: %s", fullResponse.Body.String())
	}
	if len(summaryResponse.Body.Bytes()) >= len(fullResponse.Body.Bytes()) {
		t.Fatalf("summary (%d bytes) must be smaller than the full report (%d bytes)", len(summaryResponse.Body.Bytes()), len(fullResponse.Body.Bytes()))
	}
}

func TestReportRejectsUnknownView(t *testing.T) {
	s, scan := seedFindingsFilterAPI(t)
	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/api/v1/scans/"+scan.ID+"/report?view=compact", nil)
	response := httptest.NewRecorder()
	testHandler(s).ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unknown view: %d %s", response.Code, response.Body.String())
	}
}
