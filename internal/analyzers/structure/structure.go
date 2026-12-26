// Package structure checks relationships between selected source files.
// It never loads a project configuration, executes code or resolves packages over the network.
package structure

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
)

const (
	ID          = "structure"
	version     = "1.1.0"
	maxBytes    = 64 << 20
	maxFindings = 3000
)

type Adapter struct{}

func (Adapter) ID() string          { return ID }
func (Adapter) DisplayName() string { return "Project structure" }
func (Adapter) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguageGo, analyzers.LanguageJavaScript, analyzers.LanguageTypeScript, analyzers.LanguageJSON}
}
func (Adapter) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	return analyzers.ToolStatus{Ready: true, Version: version, Detail: "Built in, no downloads"}
}
func (Adapter) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error { return nil }

func (a Adapter) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	files := analyzers.FilesForLanguagesInside(req.WorkspaceRoot, req.Files, a.SupportedLanguages()...)
	if req.WorkspaceRoot == "" || len(files) == 0 {
		return analyzers.AnalyzerPlan{}, errors.New("no supported source files")
	}
	slices.Sort(files)
	return analyzers.AnalyzerPlan{AnalyzerID: ID, Version: version, Metadata: map[string]any{"workspace_root": req.WorkspaceRoot, "files": slices.Compact(files)}}, nil
}

type location struct {
	file string
	line int
}

type project struct {
	rows       []analyzers.Finding
	packages   map[string]*goPackage
	modules    map[string]*module
	manifests  map[string]*manifest
	incomplete bool
	truncated  bool
}

func (p *project) add(at location, rule string, severity analyzers.Severity, title, message, fix string) {
	p.report(at, rule, severity, analyzers.CategoryMaintainability, title, message, fix)
}

func (p *project) report(at location, rule string, severity analyzers.Severity, category analyzers.Category, title, message, fix string) {
	if len(p.rows) >= maxFindings {
		p.truncated = true
		return
	}
	p.rows = append(p.rows, analyzers.Finding{AnalyzerID: ID, RuleID: rule, Category: category,
		Severity: severity, Title: title, Message: message, Remediation: fix, RelativePath: at.file, StartLine: at.line, StartColumn: 1, EndLine: at.line})
}

func (Adapter) Run(ctx context.Context, plan analyzers.AnalyzerPlan, _ analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	result := analyzers.AnalyzerResult{Plan: plan, StartedAt: time.Now()}
	root, _ := plan.Metadata["workspace_root"].(string)
	files, _ := plan.Metadata["files"].([]string)
	if root == "" || len(files) == 0 {
		return result, errors.New("invalid project structure plan")
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return result, err
	}
	defer dir.Close()
	p := project{packages: map[string]*goPackage{}, modules: map[string]*module{}, manifests: map[string]*manifest{}}
	remaining := maxBytes
	for i, file := range files {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		rel := analyzers.RelativePath(root, file)
		if (strings.EqualFold(path.Ext(rel), ".json") || strings.EqualFold(path.Ext(rel), ".jsonc")) && path.Base(rel) != "package.json" {
			continue
		}
		data, err := analyzers.ReadSource(dir, rel)
		remaining -= len(data)
		if remaining < 0 || i >= 25000 || p.truncated {
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, files[i:]...)
			break
		}
		if err != nil || !utf8.Valid(data) {
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
			continue
		}
		switch {
		case path.Base(rel) == "package.json":
			var m manifest
			if json.Unmarshal(data, &m) != nil {
				p.manifests[path.Dir(rel)] = nil
				continue
			}
			if m.Private {
				m.locate(data)
			}
			p.manifests[path.Dir(rel)] = &m
		case strings.HasSuffix(strings.ToLower(rel), ".go"):
			if !p.readGo(rel, data) {
				result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
			}
		default:
			m := readModule(data)
			if m.limited {
				result.UnevaluatedPaths = append(result.UnevaluatedPaths, file)
				continue
			}
			p.modules[rel] = m
		}
	}
	p.incomplete = len(result.UnevaluatedPaths) > 0
	if !p.incomplete {
		for _, key := range slices.Sorted(maps.Keys(p.packages)) {
			p.unusedGo(p.packages[key])
		}
	}
	if err := p.analyzeModules(ctx); err != nil {
		return result, err
	}
	if p.incomplete || p.truncated {
		result.Warnings = []string{"Project structure checks incomplete. Check unreadable files, Go syntax and analysis limits."}
	}
	result.Stdout, err = json.Marshal(p.rows)
	result.FinishedAt = time.Now()
	return result, err
}

func (Adapter) Normalize(_ context.Context, result analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	var rows []analyzers.Finding
	if err := json.Unmarshal(result.Stdout, &rows); err != nil {
		return nil, nil, err
	}
	analyzers.SetFingerprints(rows)
	return rows, nil, nil
}

func (p *project) fanout(file string, count int) {
	if count >= 25 {
		p.add(location{file, 1}, "high-fan-out", analyzers.SeverityLow, "Many direct dependencies", fmt.Sprintf("This file imports %d distinct modules or packages.", count), "Review whether unrelated responsibilities can move to smaller modules.")
	}
}
