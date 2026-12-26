package correctness

import (
	"encoding/json"
	"strings"
	"testing"
)

const workflowPath = ".github/workflows/ci.yml"

func TestWorkflowChecks(t *testing.T) {
	data := []byte(`jobs:
  build:
    needs: [deploy, missing]
    steps:
      - id: pack
        run: private_command
        uses: a/b@v1
      - id: pack
        run: private_command
  deploy:
    needs: build
    uses: ./shared.yml
    steps: []
`)
	rows := Preview(workflowPath, data)
	expected := map[string]int{
		"workflow-unknown-job": 3, "workflow-mixed-step": 6, "workflow-duplicate-step-id": 8,
		"workflow-dependency-cycle": 11, "workflow-mixed-job": 13,
	}
	if len(rows) != len(expected) {
		t.Fatal(rows)
	}
	for _, r := range rows {
		if expected[r.RuleID] != r.StartLine || r.StartColumn < 1 || r.Remediation == "" {
			t.Fatal(r)
		}
		if r.RuleID == "workflow-duplicate-step-id" && r.Metadata["first_line"] != 5 {
			t.Fatal(r)
		}
		delete(expected, r.RuleID)
	}
	b, _ := json.Marshal(rows)
	if strings.Contains(string(b), "private_command") || WorkflowPlan(workflowPath, data) != nil {
		t.Fatal("source leaked or invalid plan returned")
	}
	for _, path := range []string{"ci.yml", "nested/.github/workflows/ci.yml", ".github/workflows/sub/a.yaml"} {
		if got := Preview(path, data); len(got) != 0 {
			t.Fatal(path, got)
		}
	}
}

func TestWorkflowPlan(t *testing.T) {
	data := []byte(`jobs:
  publish:
    needs: [test, lint]
    steps: [{id: one, run: do_not_copy}]
  lint:
    steps: [{id: one, uses: action@v1}]
  build:
    uses: ./shared.yml
  test:
    needs: build
    steps: [{run: do_not_copy}]
  extra:
    needs: [lint, test]
`)
	if rows := Preview(workflowPath, data); len(rows) != 0 {
		t.Fatal(rows)
	}
	jobs := WorkflowPlan(workflowPath, data)
	if len(jobs) != 5 {
		t.Fatal(jobs)
	}
	for i, id := range []string{"lint", "build", "test", "publish", "extra"} {
		if jobs[i].ID != id || jobs[i].Stage != []int{1, 1, 2, 3, 3}[i] {
			t.Fatal(jobs)
		}
	}
	if jobs[3].Line != 2 || strings.Join(jobs[3].Needs, ",") != "test,lint" {
		t.Fatal(jobs[3])
	}
	b, _ := json.Marshal(jobs)
	if strings.Contains(string(b), "do_not_copy") {
		t.Fatal("copied command")
	}
}

func TestWorkflowLimits(t *testing.T) {
	for _, input := range []string{
		"jobs: {a: {needs: a}}",
		"jobs: {a: {needs: missing}}",
		"jobs: {a: {needs: '${{ values.job }}'}}",
		"jobs: {a: &shared {steps: []}, b: *shared}",
		"jobs: {a: {}}\n---\njobs: {b: {}}",
		"jobs: {A: {}, a: {}}",
	} {
		if jobs := WorkflowPlan(workflowPath, []byte(input)); jobs != nil {
			t.Fatal(input, jobs)
		}
	}
	broken := []byte("jobs:\n  test: [private_command")
	rows := Preview(workflowPath, broken)
	if len(rows) != 1 || rows[0].RuleID != "workflow-invalid-yaml" || strings.Contains(rows[0].Message, "private_command") {
		t.Fatal(rows)
	}
	if CanVerify(workflowPath, "workflow-unknown-job", broken) || CanVerify(workflowPath, "workflow-unknown-job", []byte("name: missing")) {
		t.Fatal("invalid edit accepted")
	}
	if rows := Preview("template.yml", broken); len(rows) > 0 {
		t.Fatal(rows)
	}
	for _, data := range []string{"jobs: {a: {needs: a}}", "jobs: {a: {needs: [b]}, b: {needs: c}, c: {needs: a}}"} {
		if got := Preview(workflowPath, []byte(data)); len(got) != 1 || got[0].RuleID != "workflow-dependency-cycle" {
			t.Fatal(got)
		}
	}
}
