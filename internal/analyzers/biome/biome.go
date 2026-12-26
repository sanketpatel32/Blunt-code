package biome

import (
	"bluntcode/internal/analyzers"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const ID = "biome"

type Adapter struct{ Executable, Version string }

func New(executable, version string) *Adapter { return &Adapter{executable, version} }
func (a *Adapter) ID() string                 { return ID }
func (a *Adapter) DisplayName() string        { return "Biome" }
func (a *Adapter) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguageJavaScript, analyzers.LanguageTypeScript}
}
func (a *Adapter) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	_, err := os.Stat(a.Executable)
	return analyzers.ToolStatus{Ready: err == nil, Version: a.Version, Detail: detail(err)}
}
func (a *Adapter) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	if a.Executable == "" {
		return fmt.Errorf("biome executable is not managed yet")
	}
	return nil
}
func (a *Adapter) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	// The orchestrator already narrows req.Files to JavaScript/TypeScript,
	// but the adapter filters again so no caller can hand biome files it
	// cannot lint: explicit non-web paths would otherwise depend on
	// --no-errors-on-unmatched to be silently ignored.
	webFiles := analyzers.FilesForLanguagesInside(req.WorkspaceRoot, req.Files, analyzers.LanguageJavaScript, analyzers.LanguageTypeScript)
	if len(webFiles) == 0 {
		return analyzers.AnalyzerPlan{}, fmt.Errorf("biome does not apply")
	}
	prefix := []string{"lint", "--reporter=json", "--no-errors-on-unmatched"}
	// React workspaces get the react domain injected via a generated biome
	// config (see react.go). No logger is wired into planning, so the
	// detection reason travels in the plan metadata instead of a log line.
	var metadata map[string]any
	d := detectReact(req.WorkspaceRoot, req.Files)
	deep := req.Profile == analyzers.ProfileDeep || req.Profile == analyzers.ProfilePentest
	if req.TrustRepoConfig && !req.Untrusted {
		// Trusted workspaces keep biome's own discovery: a workspace
		// biome.json wins over the generated React and complexity rules.
		if (d.Detected || deep) && !hasWorkspaceBiomeConfig(req.WorkspaceRoot) {
			if configPath, ok := writeInjectedConfig(lintConfig(d.Detected, deep)); ok {
				prefix = append(prefix, "--config-path="+configPath)
				if d.Detected {
					metadata = map[string]any{"react_domain": d.Reason}
				}
			}
		}
	} else {
		// biome otherwise loads biome.json/biome.jsonc from the workspace
		// (and nested ones), which can disable the linter, rules or paths.
		// An explicit --config-path replaces all of them; verified against
		// biome 2.5.6, including nested "root": false configs.
		metadata = map[string]any{"pinned_config": true}
		config := lintConfig(d.Detected, deep)
		if d.Detected {
			metadata["react_domain"] = d.Reason
		}
		// The pinned file lives in its own Blunt Code-owned directory: biome
		// treats the --config-path directory as the project root, and a
		// workspace nested under it (e.g. under the temp dir) would otherwise
		// fail with "nested root configuration".
		configPath, err := analyzers.PinnedConfigFile("bluntcode-biome", ".json", config)
		if err != nil {
			return analyzers.AnalyzerPlan{}, err
		}
		prefix = append(prefix, "--config-path="+configPath)
	}
	commands := make([]analyzers.ProcessSpec, 0)
	for _, args := range analyzers.FileArgumentBatches(prefix, webFiles) {
		commands = append(commands, analyzers.ProcessSpec{Executable: a.Executable, Args: args, Dir: req.WorkspaceRoot})
	}
	return analyzers.AnalyzerPlan{AnalyzerID: ID, Version: a.Version, Commands: commands, Metadata: metadata}, nil
}
func (a *Adapter) Run(ctx context.Context, p analyzers.AnalyzerPlan, emit analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	if len(p.Commands) <= 1 {
		return analyzers.RunDirect(ctx, p, emit)
	}
	started := time.Now()
	merged := output{}
	warnings := make([]string, 0)
	for index, command := range p.Commands {
		partPlan := p
		partPlan.Commands = []analyzers.ProcessSpec{command}
		part, err := analyzers.RunDirect(ctx, partPlan, emit)
		if err != nil || (part.ExitCode != 0 && part.ExitCode != 1) {
			return part, err
		}
		if len(part.Stdout) == 0 {
			continue
		}
		var parsed output
		if err := json.Unmarshal(part.Stdout, &parsed); err != nil {
			// Keep every other batch's findings and record the coverage hole;
			// the scan surfaces it as a warning instead of presenting a
			// full-coverage result (see AnalyzerResult.Warnings).
			warnings = append(warnings, fmt.Sprintf("batch %d/%d produced unparseable biome output; its findings are not included", index+1, len(p.Commands)))
			continue
		}
		merged.Diagnostics = append(merged.Diagnostics, parsed.Diagnostics...)
	}
	stdout, err := json.Marshal(merged)
	if err != nil {
		return analyzers.AnalyzerResult{Plan: p}, err
	}
	return analyzers.AnalyzerResult{Plan: p, Stdout: stdout, StartedAt: started, FinishedAt: time.Now(), Warnings: warnings}, nil
}

type output struct {
	Diagnostics []diagnostic `json:"diagnostics"`
}
type diagnostic struct {
	Category, Severity, Description, Message string
	Location                                 struct {
		Path  string `json:"path"`
		Start *struct {
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"start"`
		End *struct {
			Line   int `json:"line"`
			Column int `json:"column"`
		} `json:"end"`
		Span *struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"span"`
	} `json:"location"`
	Advices []struct {
		Log string `json:"log"`
	} `json:"advices"`
}

func (a *Adapter) Normalize(_ context.Context, r analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	if r.ExitCode != 0 && r.ExitCode != 1 {
		return nil, nil, fmt.Errorf("biome exited %d: %s", r.ExitCode, strings.TrimSpace(string(r.Stderr)))
	}
	var raw output
	if len(r.Stdout) == 0 {
		return nil, nil, nil
	}
	if err := json.Unmarshal(r.Stdout, &raw); err != nil {
		return nil, nil, fmt.Errorf("parse biome JSON: %w", err)
	}
	out := make([]analyzers.Finding, 0, len(raw.Diagnostics))
	var source sourceIndex
	for _, d := range raw.Diagnostics {
		rule := d.Category
		title := rule
		if i := strings.LastIndex(rule, "/"); i >= 0 {
			title = rule[i+1:]
		}
		message := strings.TrimSpace(d.Message)
		if message == "" {
			message = strings.TrimSpace(d.Description)
		}
		if message == "" {
			message = "Biome reported " + title + "."
		}
		path := d.Location.Path
		sourcePath := path
		if !filepath.IsAbs(sourcePath) && len(r.Plan.Commands) > 0 {
			sourcePath = filepath.Join(r.Plan.Commands[0].Dir, sourcePath)
		}
		if len(r.Plan.Commands) > 0 {
			if rel, err := filepath.Rel(r.Plan.Commands[0].Dir, sourcePath); err == nil {
				path = rel
			}
		}
		remediation := ""
		if len(d.Advices) > 0 {
			remediation = d.Advices[0].Log
		}
		sev, severityMapped := mapSeverity(d.Severity)
		f := analyzers.Finding{AnalyzerID: ID, RuleID: rule, Severity: sev, Category: mapCategory(rule), Title: title, Message: message, RelativePath: filepath.ToSlash(path), Remediation: remediation, RawSeverity: d.Severity, Metadata: map[string]any{"biome_category": d.Category}}
		if !severityMapped {
			analyzers.MarkSeverityUnmapped(&f)
		}
		if d.Location.Start != nil {
			f.StartLine, f.StartColumn = d.Location.Start.Line, d.Location.Start.Column
			if d.Location.End != nil {
				f.EndLine, f.EndColumn = d.Location.End.Line, d.Location.End.Column
			}
		} else if d.Location.Span != nil {
			f.StartLine, f.StartColumn = source.position(sourcePath, d.Location.Span.Start)
			f.EndLine, f.EndColumn = source.position(sourcePath, d.Location.Span.End)
		}
		f.SetFingerprint()
		out = append(out, f)
	}
	return out, nil, nil
}

// Biome groups diagnostics by file. Index the last file only, so repeated
// spans cost one read and memory stays bounded regardless of repository size.
type sourceIndex struct {
	path   string
	size   int
	starts []int
}

func (s *sourceIndex) position(path string, offset int) (line, column int) {
	if s.path != path {
		*s = sourceIndex{path: path}
		data, ok := readBounded(path)
		if !ok {
			return 0, 0
		}
		s.size = len(data)
		s.starts = []int{0}
		for i, b := range data {
			if b == '\n' {
				s.starts = append(s.starts, i+1)
			}
		}
	}
	if len(s.starts) == 0 || offset < 0 || offset > s.size {
		return 0, 0
	}
	line = sort.SearchInts(s.starts, offset+1)
	return line, offset - s.starts[line-1] + 1
}

// mapSeverity projects biome's diagnostic level onto the normalized scale.
// The bool reports whether the raw value was recognized; unknown values fall
// back to Info and the finding is marked unmapped by the caller.
func mapSeverity(s string) (analyzers.Severity, bool) {
	switch strings.ToLower(s) {
	case "fatal":
		return analyzers.SeverityHigh, true
	case "error":
		return analyzers.SeverityMedium, true
	case "warning":
		return analyzers.SeverityLow, true
	default:
		return analyzers.SeverityInfo, false
	}
}
func mapCategory(rule string) analyzers.Category {
	switch {
	case strings.Contains(rule, "security"):
		return analyzers.CategorySecurity
	case strings.Contains(rule, "correctness"):
		return analyzers.CategoryCorrectness
	case strings.Contains(rule, "style"):
		return analyzers.CategoryStyle
	default:
		return analyzers.CategoryMaintainability
	}
}
func detail(err error) string {
	if err != nil {
		return "managed executable not found"
	}
	return ""
}
