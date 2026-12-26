package correctness

import (
	"bytes"
	"fmt"
	"io"

	"bluntcode/internal/analyzers"
	"gopkg.in/yaml.v3"
)

// Walk the syntax tree, never dereferencing aliases or expanding merge keys.
// Reuse across documents, list elements and nested mappings is legitimate.
func checkYAML(path string, data []byte) []analyzers.Finding {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var rows []analyzers.Finding
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); err != nil {
			if err == io.EOF {
				return rows
			}
			if isWorkflow(path) {
				// Parser messages can contain source. Retain only the line.
				line := 1
				_, _ = fmt.Sscanf(err.Error(), "yaml: line %d:", &line)
				return []analyzers.Finding{{
					AnalyzerID: ID, RuleID: "workflow-invalid-yaml", Severity: analyzers.SeverityHigh, Category: analyzers.CategoryCorrectness,
					Title: "Invalid workflow YAML", Message: "The workflow cannot be parsed as YAML.",
					Remediation:  "Check indentation, quotes and collection delimiters near this line.",
					RelativePath: path, StartLine: max(1, line), EndLine: max(1, line), StartColumn: 1,
				}}
			}
			// Templated YAML may not parse until the project renders it.
			return nil
		}
		if isWorkflow(path) && len(doc.Content) > 0 {
			workflowRows, _ := workflowChecks(path, doc.Content[0], false)
			rows = append(rows, workflowRows...)
			if len(rows) > maxPerFile {
				return rows[:maxPerFile+1]
			}
		}
		stack := []*yaml.Node{&doc}
		for len(stack) > 0 {
			node := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			stack = append(stack, node.Content...)
			if node.Kind != yaml.MappingNode {
				continue
			}
			seen := make(map[string]int)
			for i := 0; i < len(node.Content); i += 2 {
				key := node.Content[i]
				if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
					continue
				}
				first, found := seen[key.Value]
				if !found {
					seen[key.Value] = key.Line
					continue
				}
				rows = append(rows, analyzers.Finding{
					AnalyzerID: ID, RuleID: "duplicate-yaml-key",
					Severity: analyzers.SeverityMedium, Category: analyzers.CategoryCorrectness,
					Title:        "Duplicate YAML key",
					Message:      "The same key appears twice in one mapping. A loader may reject the file or discard one value.",
					Remediation:  "Keep one entry for this key or move the values into a list if the schema allows it.",
					RelativePath: path, StartLine: key.Line, EndLine: key.Line, StartColumn: key.Column,
					Metadata: map[string]any{"first_line": first},
				})
				if len(rows) > maxPerFile {
					return rows
				}
			}
		}
	}
}
