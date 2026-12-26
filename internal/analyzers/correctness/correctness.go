// Package correctness finds source mistakes without running project code.
package correctness

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
	"gopkg.in/yaml.v3"
)

const (
	ID         = "correctness"
	version    = "1.3.0"
	MaxBytes   = analyzers.MaxSourceBytes
	maxPerFile = 500
	maxPerScan = 10000
)

type Adapter struct{}

func (Adapter) ID() string                               { return ID }
func (Adapter) DisplayName() string                      { return "Source checks" }
func (Adapter) SupportedLanguages() []analyzers.Language { return analyzers.AllLanguages() }
func (Adapter) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: version, Detail: "Built in, no downloads"}
}
func (Adapter) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error { return nil }
func (a Adapter) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	files := analyzers.FilesForLanguagesInside(req.WorkspaceRoot, req.Files, a.SupportedLanguages()...)
	if req.WorkspaceRoot == "" || len(files) == 0 {
		return analyzers.AnalyzerPlan{}, errors.New("source checks do not apply")
	}
	return analyzers.AnalyzerPlan{
		AnalyzerID: ID, Version: version,
		Metadata: map[string]any{"files": files, "workspace_root": req.WorkspaceRoot, "untrusted": req.Untrusted},
	}, nil
}

func (Adapter) Run(ctx context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	result := analyzers.AnalyzerResult{Plan: plan, StartedAt: time.Now()}
	root, _ := plan.Metadata["workspace_root"].(string)
	files, _ := plan.Metadata["files"].([]string)
	untrusted, _ := plan.Metadata["untrusted"].(bool)
	if root == "" || len(files) == 0 {
		return result, errors.New("invalid source check plan")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return result, err
	}
	defer dir.Close()
	var findings []analyzers.Finding
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if len(findings) >= maxPerScan {
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, files[index:]...)
			break
		}
		rel := analyzers.RelativePath(root, file)
		data, err := analyzers.ReadSource(dir, rel)
		if err != nil {
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 {
			result.IgnoredPaths = append(result.IgnoredPaths, file)
			continue
		}
		rows := checkFile(rel, data, untrusted)
		limit := min(maxPerFile, maxPerScan-len(findings))
		if len(rows) > limit {
			rows = rows[:limit]
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
		}
		findings = append(findings, rows...)
	}
	if n := len(result.UnevaluatedPaths); n != 0 {
		result.Warnings = []string{fmt.Sprintf("Source checks could not fully read or evaluate %d files. Check permissions, file size and finding limits.", n)}
	}
	result.Stdout, err = json.Marshal(findings)
	result.FinishedAt = time.Now()
	return result, err
}

func (Adapter) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	var findings []analyzers.Finding
	if err := json.Unmarshal(result.Stdout, &findings); err != nil {
		return nil, nil, err
	}
	analyzers.SetFingerprints(findings)
	return findings, nil, nil
}

// Preview checks one in-memory edit without honoring ignore directives.
// It does not replace a scan with workspace selection and coverage checks.
func Preview(path string, data []byte) []analyzers.Finding {
	return checkFile(path, bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), true)
}

// CanVerify prevents a parse failure from looking like a fixed duplicate.
// Match the same dialect as the original check.
func CanVerify(path, rule string, data []byte) bool {
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if strings.HasPrefix(rule, "workflow-") {
		var doc yaml.Node
		if yaml.Unmarshal(data, &doc) != nil || len(doc.Content) != 1 {
			return false
		}
		jobs := field(doc.Content[0], "jobs")
		return jobs != nil && jobs.Kind == yaml.MappingNode && len(jobs.Content) > 0
	}
	switch rule {
	case "duplicate-json-key":
		return json.Valid(jsonInput(path, data))
	case "duplicate-env-key":
		_, valid := envKeys(path, data)
		return valid
	case "duplicate-yaml-key":
		d := yaml.NewDecoder(bytes.NewReader(data))
		for count := 0; ; count++ {
			var node yaml.Node
			if err := d.Decode(&node); err != nil {
				return err == io.EOF && count > 0
			}
		}
	default:
		return true
	}
}

// A manual preview can distinguish an unsupported config from a clean one.
// A complete conflict block takes precedence over parsing its broken syntax.
func CheckBuffer(path string, data []byte) ([]analyzers.Finding, bool) {
	rows := Preview(path, data)
	if len(rows) > 0 {
		return rows, len(rows) <= maxPerFile
	}
	switch {
	case envFile(path):
		return nil, CanVerify(path, "duplicate-env-key", data)
	case strings.HasSuffix(strings.ToLower(path), ".json") || allowsComments(path):
		return nil, CanVerify(path, "duplicate-json-key", data)
	case strings.HasSuffix(strings.ToLower(path), ".yaml") || strings.HasSuffix(strings.ToLower(path), ".yml"):
		return nil, CanVerify(path, "duplicate-yaml-key", data)
	}
	return nil, true
}

func checkFile(path string, data []byte, untrusted bool) []analyzers.Finding {
	var rows []analyzers.Finding
	if bytes.Contains(data, []byte("<<<<<<< ")) {
		// Require all three Git markers in sequence. Prose and Markdown rules
		// alone are not evidence of an unresolved merge.
		start, line := 0, 0
		var separator bool
		var prev []byte
		for raw := range bytes.SplitSeq(data, []byte{'\n'}) {
			line++
			raw = bytes.TrimSuffix(raw, []byte{'\r'})
			switch {
			case bytes.HasPrefix(raw, []byte("<<<<<<< ")):
				start, separator = line, false
				if !untrusted && analyzers.IgnoreSuppressed("merge-conflict", string(raw), string(prev)) {
					start = 0
				}
			case start > 0 && bytes.Equal(raw, []byte("=======")):
				separator = true
			case start > 0 && bytes.HasPrefix(raw, []byte(">>>>>>> ")):
				if separator {
					rows = append(rows, analyzers.Finding{
						AnalyzerID:   ID,
						RuleID:       "merge-conflict",
						Category:     analyzers.CategoryCorrectness,
						Severity:     analyzers.SeverityHigh,
						Title:        "Unresolved merge conflict",
						Message:      "Both sides of a Git conflict are still in this file.",
						Remediation:  "Reconcile the two versions, remove the conflict markers and run the affected tests.",
						RelativePath: path,
						StartLine:    start,
						EndLine:      line,
						StartColumn:  1,
					})
					if len(rows) > maxPerFile {
						return rows
					}
				}
				start = 0
			}
			prev = raw
		}
	}
	if len(rows) > 0 || !utf8.Valid(data) {
		return rows
	}
	if envFile(path) {
		findings, _ := envKeys(path, data)
		return findings
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return checkYAML(path, data)
	case ".json", ".jsonc":
	default:
		return nil
	}
	// Some projects intentionally store JSON with comments in .json files.
	// Only diagnose malformed syntax in manifests that require strict JSON.
	original := data
	data = jsonInput(path, data)
	if !json.Valid(data) {
		switch filepath.Base(path) {
		case "package.json", "composer.json":
			var raw json.RawMessage
			var syntax *json.SyntaxError
			if err := json.Unmarshal(data, &raw); errors.As(err, &syntax) {
				at := max(0, int(syntax.Offset)-1)
				line := 1 + bytes.Count(data[:at], []byte{'\n'})
				rows = append(rows, analyzers.Finding{
					AnalyzerID:   ID,
					RuleID:       "invalid-manifest",
					Severity:     analyzers.SeverityHigh,
					Category:     analyzers.CategoryCorrectness,
					Title:        "Invalid JSON manifest",
					Message:      "This manifest cannot be parsed as JSON.",
					RelativePath: path,
					StartLine:    line,
					EndLine:      line,
					Remediation:  "Check the quotes, commas and closing brackets near this line.",
				})
			}
		}
		return rows
	}
	switch filepath.Base(path) {
	case "package.json", "composer.json":
		body := bytes.TrimLeft(data, " \t\r\n")
		if body[0] != '{' {
			line := 1 + bytes.Count(data[:len(data)-len(body)], []byte{'\n'})
			return []analyzers.Finding{{
				AnalyzerID: ID, RuleID: "manifest-not-object",
				Severity: analyzers.SeverityHigh, Category: analyzers.CategoryCorrectness,
				Title:        "Manifest must be a JSON object",
				Message:      "This file contains valid JSON, but the package manager expects an object at the top level.",
				Remediation:  "Use a top-level object with named fields instead of a list or a single value.",
				RelativePath: path, StartLine: line, EndLine: line,
			}}
		}
	}
	return duplicateKeys(path, data, original)
}

// Token offsets identify quoted keys without retaining names or values in reports.
// A separate map for each object lets array elements reuse field names.
func duplicateKeys(path string, data, original []byte) []analyzers.Finding {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var scopes []map[string]int
	var rows []analyzers.Finding
	line, offset, lineStart := 1, 0, 0
	for {
		token, err := dec.Token()
		if err != nil {
			break
		}
		end := int(dec.InputOffset())
		chunk := data[offset:end]
		// JSON strings never contain unescaped newlines.
		line += bytes.Count(chunk, []byte{'\n'})
		if nl := bytes.LastIndexByte(chunk, '\n'); nl >= 0 {
			lineStart = offset + nl + 1
		}
		switch v := token.(type) {
		case json.Delim:
			if v == '{' {
				scopes = append(scopes, map[string]int{})
			}
			if v == '}' {
				scopes = scopes[:len(scopes)-1]
			}
		case string:
			if len(scopes) == 0 || !bytes.HasPrefix(bytes.TrimLeft(data[end:], " \t\n\r"), []byte(":")) {
				break
			}
			keyStart := offset + bytes.IndexByte(chunk, '"')
			scope := scopes[len(scopes)-1]
			if first, ok := scope[v]; ok {
				rows = append(rows, analyzers.Finding{
					AnalyzerID:   ID,
					RuleID:       "duplicate-json-key",
					Category:     analyzers.CategoryCorrectness,
					Severity:     analyzers.SeverityMedium,
					Title:        "Duplicate JSON key",
					Message:      "The same key appears twice in one object. Parsers may ignore one value.",
					Remediation:  "Keep one value for this key or give the entries distinct names.",
					RelativePath: path,
					StartLine:    line,
					StartColumn:  utf8.RuneCount(original[lineStart:keyStart]) + 1,
					EndLine:      line,
					Metadata:     map[string]any{"first_line": first},
				})
			} else {
				scope[v] = line
			}
		}
		if len(rows) > maxPerFile {
			break
		}
		offset = end
	}
	return rows
}
