// Package duplication finds repeated blocks without a server or a language runtime.
package duplication

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
)

const (
	ID          = "duplication"
	version     = "1.1.0"
	blockLines  = 10
	maxWindows  = 500_000
	maxFindings = 5000
)

type Adapter struct{}

func (Adapter) ID() string          { return ID }
func (Adapter) DisplayName() string { return "Duplicate code" }
func (Adapter) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython, analyzers.LanguageJavaScript, analyzers.LanguageTypeScript}
}
func (Adapter) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: version, Detail: "Built in, no downloads"}
}
func (Adapter) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error { return nil }

func (a Adapter) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	files := analyzers.FilesForLanguagesInside(req.WorkspaceRoot, req.Files, a.SupportedLanguages()...)
	if req.WorkspaceRoot == "" || len(files) == 0 {
		return analyzers.AnalyzerPlan{}, errors.New("duplicate checks do not apply")
	}
	// Keep the original location and the reported copy stable across discovery order.
	slices.Sort(files)
	return analyzers.AnalyzerPlan{AnalyzerID: ID, Version: version, Metadata: map[string]any{"workspace_root": req.WorkspaceRoot, "files": slices.Compact(files)}}, nil
}

type location struct{ file, line int }
type index struct {
	seen     map[[16]byte]location
	findings []analyzers.Finding
}

func (Adapter) Run(ctx context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	result := analyzers.AnalyzerResult{Plan: plan, StartedAt: time.Now()}
	root, _ := plan.Metadata["workspace_root"].(string)
	files, _ := plan.Metadata["files"].([]string)
	if root == "" || len(files) == 0 {
		return result, errors.New("invalid duplicate check plan")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return result, err
	}
	defer dir.Close()
	idx := index{seen: make(map[[16]byte]location)}
	paths := make([]string, len(files))
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		paths[i] = analyzers.RelativePath(root, file)
		data, err := analyzers.ReadSource(dir, paths[i])
		if err != nil {
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			result.IgnoredPaths = append(result.IgnoredPaths, file)
			continue
		}
		if !idx.scan(ctx, paths, i, data) {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, files[i:]...)
			break
		}
	}
	if n := len(result.UnevaluatedPaths); n > 0 {
		result.Warnings = []string{fmt.Sprintf("Duplicate checks incomplete for %d files. Check permissions, file sizes and scan limits.", n)}
	}
	result.Stdout, err = json.Marshal(idx.findings)
	result.FinishedAt = time.Now()
	return result, err
}

// Keep only fixed-size hashes and locations across files. Hash each line once
// so even a very long line costs linear time. Skip mostly empty scaffolding.
func (idx *index) scan(ctx context.Context, paths []string, file int, data []byte) bool {
	var window [blockLines * 16]byte
	var weights [blockLines]int
	var line, weight, lastEnd int
	var prior location
	for raw := range bytes.Lines(data) {
		if ctx.Err() != nil || len(idx.seen) >= maxWindows || len(idx.findings) >= maxFindings {
			return false
		}
		text := bytes.TrimSpace(raw)
		sum := sha256.Sum256(text)
		copy(window[:], window[16:])
		copy(window[len(window)-16:], sum[:16])
		slot := line % blockLines
		weight -= weights[slot]
		weights[slot] = 0
		if len(text) >= 4 && !bytes.HasPrefix(text, []byte("//")) && !bytes.HasPrefix(text, []byte("#")) && !bytes.HasPrefix(text, []byte("*")) && !bytes.HasPrefix(text, []byte("import ")) {
			weights[slot] = 1
			weight++
		}
		line++
		if line < blockLines || weight < 6 {
			continue
		}
		start := line - blockLines + 1
		digest := sha256.Sum256(window[:])
		key := [16]byte(digest[:16])
		first, ok := idx.seen[key]
		if !ok {
			idx.seen[key] = location{file, start}
			continue
		}
		if file == first.file && start-first.line < blockLines {
			continue
		}
		if lastEnd > 0 && lastEnd+1 == line && first.file == prior.file && first.line == prior.line+1 {
			idx.findings[len(idx.findings)-1].EndLine = line
		} else if start > lastEnd {
			idx.findings = append(idx.findings, analyzers.Finding{
				AnalyzerID: ID, RuleID: "duplicate-block", Category: analyzers.CategoryMaintainability, Severity: analyzers.SeverityMedium,
				Title: "Repeated code block", Message: fmt.Sprintf("This block also starts at %s:%d.", paths[first.file], first.line),
				Remediation:  "If both copies should change together, extract a shared function and test both callers.",
				Metadata:     map[string]any{"first_file": paths[first.file], "first_line": first.line},
				RelativePath: paths[file], StartLine: start, StartColumn: 1, EndLine: line,
			})
		} else {
			continue
		}
		prior, lastEnd = first, line
	}
	return true
}

func (Adapter) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	var rows []analyzers.Finding
	if err := json.Unmarshal(result.Stdout, &rows); err != nil {
		return nil, nil, err
	}
	analyzers.SetFingerprints(rows)
	return rows, nil, nil
}
