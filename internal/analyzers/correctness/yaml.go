package correctness

import (
	"bytes"
	"io"

	"bluntcode/internal/analyzers"
	"gopkg.in/yaml.v3"
)

// Walk the syntax tree, never dereferencing aliases or expanding merge keys.
// Reuse across documents, list elements and nested mappings is legitimate.
func duplicateYAMLKeys(path string, data []byte) []analyzers.Finding {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var rows []analyzers.Finding
	for {
		var doc yaml.Node
		if err := dec.Decode(&doc); err != nil {
			if err == io.EOF {
				return rows
			}
			// Templated YAML may not parse until the project renders it.
			return nil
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
