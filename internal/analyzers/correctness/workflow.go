package correctness

import (
	"bytes"
	"io"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/redact"
	"gopkg.in/yaml.v3"
)

// Only workflow files directly under the repository's workflows directory.
// Never evaluate expressions, expand aliases or load actions.
func isWorkflow(file string) bool {
	ext := strings.ToLower(filepath.Ext(file))
	return (ext == ".yml" || ext == ".yaml") && filepath.ToSlash(filepath.Dir(file)) == ".github/workflows"
}

func field(n *yaml.Node, key string) *yaml.Node {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(n.Content); i += 2 {
		k := n.Content[i]
		if k.Kind == yaml.ScalarNode && k.Value == key {
			return n.Content[i+1]
		}
	}
	return nil
}

func literalID(n *yaml.Node) string {
	if n == nil || n.Kind != yaml.ScalarNode || strings.Contains(n.Value, "${{") {
		return ""
	}
	return strings.ToLower(n.Value)
}

type workflowEdge struct {
	id string
	at *yaml.Node
}

// WorkflowJob describes one job before matrix expansion.
type WorkflowJob struct {
	ID    string   `json:"id"`
	Line  int      `json:"line"`
	Stage int      `json:"stage"`
	Needs []string `json:"needs"`
}

var jobID = regexp.MustCompile("^[a-zA-Z_][a-zA-Z0-9_-]{0,99}$")

// WorkflowPlan reports dependency depth, not runner time. No workflow expressions,
// commands, secrets, or arbitrary YAML values are copied into the plan.
func WorkflowPlan(file string, data []byte) []WorkflowJob {
	if !isWorkflow(file) {
		return nil
	}
	var doc yaml.Node
	dec := yaml.NewDecoder(bytes.NewReader(data))
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || dec.Decode(&yaml.Node{}) != io.EOF {
		return nil
	}
	_, plan := workflowChecks(file, doc.Content[0], true)
	return plan
}

func workflowChecks(file string, root *yaml.Node, planning bool) ([]analyzers.Finding, []WorkflowJob) {
	jobs := field(root, "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return nil, nil
	}
	var rows []analyzers.Finding
	add := func(node *yaml.Node, rule, title, hint string, first int) {
		if len(rows) > maxPerFile {
			return
		}
		row := analyzers.Finding{
			AnalyzerID: ID, RuleID: "workflow-" + rule, Severity: analyzers.SeverityMedium,
			Category: analyzers.CategoryCorrectness, Title: title, Message: title + ".", Remediation: hint,
			RelativePath: file, StartLine: node.Line, EndLine: node.Line, StartColumn: node.Column,
		}
		if first != 0 {
			row.Metadata = map[string]any{"first_line": first}
		}
		rows = append(rows, row)
	}
	ids := make(map[string]bool)
	var order []string
	for i := 0; i < len(jobs.Content); i += 2 {
		id := literalID(jobs.Content[i])
		// A merged or ambiguous jobs map cannot prove that a target is missing.
		if id == "" || id == "<<" || ids[id] {
			return nil, nil
		}
		if planning && (!jobID.MatchString(jobs.Content[i].Value) || redact.Credentials(jobs.Content[i].Value) != jobs.Content[i].Value) {
			return nil, nil
		}
		ids[id] = true
		order = append(order, id)
	}
	edges := make(map[string][]workflowEdge)
	for i, id := range order {
		job := jobs.Content[2*i+1]
		if planning && (job.Kind != yaml.MappingNode || field(job, "<<") != nil) {
			return nil, nil
		}
		if needs := field(job, "needs"); needs != nil {
			deps := []*yaml.Node{needs}
			if needs.Kind == yaml.SequenceNode {
				deps = needs.Content
			}
			for _, dep := range deps {
				target := literalID(dep)
				if target == "" || planning && (!jobID.MatchString(dep.Value) || redact.Credentials(dep.Value) != dep.Value) {
					if planning {
						return nil, nil
					}
					continue
				}
				if !ids[target] {
					add(dep, "unknown-job", "Dependency names a missing job", "Match the needs entry to a job ID in this workflow, not its display name.", 0)
				} else {
					edges[id] = append(edges[id], workflowEdge{target, dep})
				}
			}
		}
		steps := field(job, "steps")
		if steps == nil || steps.Kind != yaml.SequenceNode {
			continue
		}
		if field(job, "uses") != nil {
			add(steps, "mixed-job", "Job declares both uses and steps", "Call a reusable workflow in its own job or move the action into a step.", 0)
		}
		seen := map[string]int{}
		for _, step := range steps.Content {
			if run := field(step, "run"); run != nil && field(step, "uses") != nil {
				add(run, "mixed-step", "Step declares both run and uses", "Split the action and shell command into separate steps.", 0)
			}
			at := field(step, "id")
			if key := literalID(at); key != "" {
				if first := seen[key]; first != 0 {
					add(at, "duplicate-step-id", "Duplicate step ID in one job", "Give each step a unique ID and update references to its outputs.", first)
				} else {
					seen[key] = at.Line
				}
			}
		}
	}

	// A dependency back to a job still on the active path proves a cycle.
	// Iterate in source order and keep traversal space bounded by the job count.
	var plan []WorkflowJob
	stages := map[string]int{}
	if planning {
		for i, id := range order {
			k := jobs.Content[2*i]
			row := WorkflowJob{ID: k.Value, Line: k.Line, Needs: []string{}}
			for _, edge := range edges[id] {
				row.Needs = append(row.Needs, edge.at.Value)
			}
			plan = append(plan, row)
		}
	}
	const (
		active = 1
		done   = 2
	)
	state := map[string]int{}
	for _, id := range order {
		if state[id] != 0 {
			continue
		}
		stack := []string{id}
		state[id] = active
		for len(stack) > 0 {
			top := stack[len(stack)-1]
			outgoing := edges[top]
			if len(outgoing) == 0 {
				state[top] = done
				stack = stack[:len(stack)-1]
				if planning && len(stack) > 0 {
					parent := stack[len(stack)-1]
					stages[parent] = max(stages[parent], stages[top]+1)
				}
				continue
			}
			edge := outgoing[0]
			edges[top] = outgoing[1:]
			switch state[edge.id] {
			case active:
				add(edge.at, "dependency-cycle", "Circular job dependency", "Remove a needs edge or extract a shared prerequisite so jobs can start.", 0)
			case done:
				if planning {
					stages[top] = max(stages[top], stages[edge.id]+1)
				}
			case 0:
				state[edge.id] = active
				stack = append(stack, edge.id)
			}
		}
	}
	if len(rows) > 0 {
		return rows, nil
	}
	if planning {
		for i, id := range order {
			plan[i].Stage = stages[id] + 1
		}
		sort.SliceStable(plan, func(i, j int) bool { return plan[i].Stage < plan[j].Stage })
	}
	return rows, plan
}
