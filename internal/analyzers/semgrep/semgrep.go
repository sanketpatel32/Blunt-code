package semgrep

import (
	"bluntcode/internal/analyzers"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const ID = "semgrep"

// RulesVersion identifies the local rules pack that ships with the binary
// (see rules.go). Bumped to 2.0.0 when the pack grew from 2 to 20 rules so
// existing installations re-extract it; 3.1.1 quotes the react-dangerous-html
// patterns (unquoted "__html: " made the pack invalid YAML) and replaces its
// "<... />" pattern — invalid semgrep grammar — with a tag-metavariable form,
// either of which made semgrep reject the whole config so every scan silently
// lost all semgrep findings. Check compares it against the RULES_VERSION
// marker inside the extracted rules directory: rules extracted before v0.16.1
// carry a version whose YAML semgrep rejects, and a stale pack must read as
// not-ready so the orchestrator's install path re-extracts instead of failing
// every scan.
const RulesVersion = "3.2.0"

// fixSuggestionMetadataKey carries Semgrep's machine replacement text apart
// from the human prose in Finding.Remediation. It stays in metadata because a
// suggestion is inert guidance, not an auto-apply operation.
const fixSuggestionMetadataKey = "fix_suggestion"

type Adapter struct{ Executable, Version, RulesPath string }

func New(executable, version, rulesPath string) *Adapter {
	return &Adapter{executable, version, rulesPath}
}
func (a *Adapter) ID() string          { return ID }
func (a *Adapter) DisplayName() string { return "Semgrep" }
func (a *Adapter) SupportedLanguages() []analyzers.Language {
	return []analyzers.Language{analyzers.LanguagePython, analyzers.LanguageJavaScript, analyzers.LanguageTypeScript}
}
func (a *Adapter) Check(context.Context, analyzers.ToolEnvironment) analyzers.ToolStatus {
	_, err := os.Stat(a.Executable)
	if err != nil {
		return analyzers.ToolStatus{Version: a.Version, Detail: "managed executable not found"}
	}
	if a.RulesPath == "" {
		return analyzers.ToolStatus{Version: a.Version, Detail: "local ruleset is not configured"}
	}
	if _, err := os.Stat(a.RulesPath); err != nil {
		return analyzers.ToolStatus{Version: a.Version, Detail: "local ruleset is unavailable"}
	}
	// a.RulesPath is the extracted rules directory; its RULES_VERSION marker
	// must match the pack this binary bundles, or a pre-0.16.1 extraction is
	// about to fail every scan. Reporting not-ready here lets the
	// orchestrator's install path re-extract the current pack.
	if marker, err := os.ReadFile(filepath.Join(a.RulesPath, "RULES_VERSION")); err != nil || string(marker) != RulesVersion+"\n" {
		return analyzers.ToolStatus{Version: a.Version, Detail: "local ruleset is stale (expected " + RulesVersion + ") — reinstall to re-extract"}
	}
	return analyzers.ToolStatus{Ready: true, Version: a.Version}
}
func (a *Adapter) EnsureInstalled(context.Context, analyzers.ToolEnvironment) error {
	if a.Executable == "" {
		return fmt.Errorf("semgrep executable is not managed yet")
	}
	if a.RulesPath == "" {
		return fmt.Errorf("semgrep local ruleset is not configured")
	}
	return nil
}
func (a *Adapter) Plan(_ context.Context, req analyzers.ScanRequest) (analyzers.AnalyzerPlan, error) {
	if !analyzers.HasLanguage(req.Languages, a.SupportedLanguages()...) {
		return analyzers.AnalyzerPlan{}, fmt.Errorf("semgrep does not apply")
	}
	if a.RulesPath == "" {
		return analyzers.AnalyzerPlan{}, fmt.Errorf("semgrep local ruleset unavailable")
	}
	prefix := []string{
		"scan", "--json", "--config", a.RulesPath, "--no-rewrite-rule-ids",
		"--metrics=off", "--disable-version-check", "--oss-only",
	}
	if req.Untrusted {
		prefix = append(prefix, "--no-git-ignore", "--disable-nosem")
	}
	files := analyzers.FilesInside(req.WorkspaceRoot, req.Files)
	commands := a.commandSpecs(prefix, files, req.WorkspaceRoot)
	metadata := map[string]any{"rules_path": a.RulesPath, "rules_source": "bundled_local", "offline": true}
	if !req.Untrusted {
		metadata[planKeyIgnoreDiscovery] = true
		metadata[planKeyScanPrefix] = append([]string(nil), prefix...)
		metadata[planKeyInputFiles] = append([]string(nil), files...)
	}
	return analyzers.AnalyzerPlan{
		AnalyzerID: ID,
		Version:    a.Version,
		Commands:   commands,
		Metadata:   metadata,
	}, nil
}

func (a *Adapter) commandSpecs(prefix, files []string, root string) []analyzers.ProcessSpec {
	commands := make([]analyzers.ProcessSpec, 0)
	for _, args := range analyzers.FileArgumentBatches(prefix, files) {
		commands = append(commands, analyzers.ProcessSpec{
			Executable: a.Executable,
			Args:       args,
			Dir:        root,
			Env: map[string]string{
				"SEMGREP_APP_TOKEN":            "",
				"SEMGREP_ENABLE_VERSION_CHECK": "0",
				"SEMGREP_SEND_METRICS":         "off",
				"SEMGREP_SETTINGS_FILE":        filepath.Join(filepath.Dir(a.RulesPath), "settings.yml"),
			},
		})
	}
	return commands
}

func (a *Adapter) Run(ctx context.Context, p analyzers.AnalyzerPlan, e analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	var ignoredPaths []string
	if ignoreDiscoveryEnabled(p) {
		filtered, ignored, err := a.filterIgnoredTargets(ctx, p, e)
		if err != nil {
			return analyzers.AnalyzerResult{Plan: p, IgnoredPaths: ignored}, err
		}
		p = filtered
		ignoredPaths = ignored
		if len(p.Commands) == 0 {
			now := time.Now()
			return analyzers.AnalyzerResult{Plan: p, Stdout: []byte(`{"results":[],"errors":[]}`), ExitCode: 0, StartedAt: now, FinishedAt: now, IgnoredPaths: ignoredPaths}, nil
		}
	}
	result, err := a.runScanCommands(ctx, p, e)
	result.IgnoredPaths = append(result.IgnoredPaths, ignoredPaths...)
	return result, err
}

func (a *Adapter) runScanCommands(ctx context.Context, p analyzers.AnalyzerPlan, e analyzers.EventEmitter) (analyzers.AnalyzerResult, error) {
	if len(p.Commands) <= 1 {
		result, err := analyzers.RunDirect(ctx, p, e)
		if err == nil && (result.ExitCode == 0 || result.ExitCode == 1) && len(p.Commands) == 1 {
			warnings, paths := parseErrorCoverage(result.Stdout, p.Commands[0].Dir)
			result.Warnings = append(result.Warnings, warnings...)
			result.UnevaluatedPaths = append(result.UnevaluatedPaths, paths...)
		}
		return result, err
	}
	started := time.Now()
	merged := result{}
	warnings := make([]string, 0)
	unevaluated := make([]string, 0)
	for index, command := range p.Commands {
		partPlan := p
		partPlan.Commands = []analyzers.ProcessSpec{command}
		part, err := analyzers.RunDirect(ctx, partPlan, e)
		if err != nil || (part.ExitCode != 0 && part.ExitCode != 1) {
			return part, err
		}
		if len(part.Stdout) == 0 {
			continue
		}
		var parsed result
		if err := json.Unmarshal(part.Stdout, &parsed); err != nil {
			// Keep every other batch's findings and record the coverage hole;
			// the scan surfaces it as a warning instead of presenting a
			// full-coverage result (see AnalyzerResult.Warnings).
			warnings = append(warnings, fmt.Sprintf("batch %d/%d produced unparseable semgrep output; its findings are not included", index+1, len(p.Commands)))
			continue
		}
		merged.Results = append(merged.Results, parsed.Results...)
		merged.Errors = append(merged.Errors, parsed.Errors...)
		parseWarnings, parsePaths := parseErrors(parsed.Errors, command.Dir)
		warnings = append(warnings, parseWarnings...)
		unevaluated = append(unevaluated, parsePaths...)
	}
	stdout, err := json.Marshal(merged)
	if err != nil {
		return analyzers.AnalyzerResult{Plan: p}, err
	}
	return analyzers.AnalyzerResult{Plan: p, Stdout: stdout, StartedAt: started, FinishedAt: time.Now(), Warnings: warnings, UnevaluatedPaths: unevaluated}, nil
}

// parseErrorCoverage decodes a successful semgrep JSON envelope solely for
// per-file analysis errors. Unparseable output is left to Normalize, which
// fails the run as before.
func parseErrorCoverage(stdout []byte, root string) ([]string, []string) {
	if len(stdout) == 0 {
		return nil, nil
	}
	var parsed result
	if err := json.Unmarshal(stdout, &parsed); err != nil {
		return nil, nil
	}
	return parseErrors(parsed.Errors, root)
}

// parseErrors turns semgrep per-file analysis errors into coverage warnings
// and absolute unevaluated input paths. Semgrep continues scanning other
// files after such errors, so they are degraded coverage rather than a failed
// analyzer run.
func parseErrors(errors []struct {
	Message string `json:"message"`
	Path    string `json:"path"`
}, root string) ([]string, []string) {
	warnings := make([]string, 0, len(errors))
	paths := make([]string, 0, len(errors))
	seen := map[string]bool{}
	for _, item := range errors {
		path := strings.TrimSpace(item.Path)
		absolute := path
		if absolute != "" && !filepath.IsAbs(absolute) {
			absolute = filepath.Join(root, absolute)
		}
		message := strings.TrimSpace(item.Message)
		if message == "" {
			message = "analysis error"
		}
		if path == "" {
			warnings = append(warnings, "semgrep reported an analysis error: "+message)
			continue
		}
		warnings = append(warnings, fmt.Sprintf("semgrep could not analyze %s (%s); its findings are not included", path, message))
		if !seen[absolute] {
			seen[absolute] = true
			paths = append(paths, absolute)
		}
	}
	return warnings, paths
}

type result struct {
	Results []issue `json:"results"`
	Errors  []struct {
		Message string `json:"message"`
		Path    string `json:"path"`
	} `json:"errors"`
}
type issue struct {
	CheckID string `json:"check_id"`
	Path    string `json:"path"`
	Start   point  `json:"start"`
	End     point  `json:"end"`
	Extra   extra  `json:"extra"`
}
type point struct {
	Line int `json:"line"`
	Col  int `json:"col"`
}
type extra struct {
	Message  string         `json:"message"`
	Severity string         `json:"severity"`
	Metadata map[string]any `json:"metadata"`
	Lines    string         `json:"lines"`
	Fix      string         `json:"fix"`
}

func (a *Adapter) Normalize(_ context.Context, r analyzers.AnalyzerResult) ([]analyzers.Finding, []analyzers.Metric, error) {
	if r.ExitCode != 0 && r.ExitCode != 1 {
		// Semgrep reports configuration errors in its stdout JSON while stderr
		// stays empty; surface whichever carries the cause so a failed run is
		// diagnosable from the analyzer row instead of only from the log file.
		detail := strings.TrimSpace(string(r.Stderr))
		if detail == "" {
			detail = errorHint(r.Stdout)
		}
		return nil, nil, fmt.Errorf("semgrep exited %d: %s", r.ExitCode, detail)
	}
	var raw result
	if len(r.Stdout) == 0 {
		return nil, nil, nil
	}
	if err := json.Unmarshal(r.Stdout, &raw); err != nil {
		return nil, nil, fmt.Errorf("parse semgrep JSON: %w", err)
	}
	out := make([]analyzers.Finding, 0, len(raw.Results))
	for _, x := range raw.Results {
		path := x.Path
		if len(r.Plan.Commands) > 0 {
			if rel, err := filepath.Rel(r.Plan.Commands[0].Dir, path); err == nil {
				path = rel
			}
		}
		msg := x.Extra.Message
		cat := analyzers.CategorySecurity
		if c, ok := x.Extra.Metadata["category"].(string); ok {
			cat = category(c)
		}
		sev, severityMapped := severity(x.Extra.Severity)
		metadata := copyIssueMetadata(x.Extra.Metadata, x.Extra.Fix)
		f := analyzers.Finding{AnalyzerID: ID, RuleID: x.CheckID, Severity: sev, Category: cat, Title: x.CheckID, Message: msg, RelativePath: filepath.ToSlash(path), StartLine: x.Start.Line, StartColumn: x.Start.Col, EndLine: x.End.Line, EndColumn: x.End.Col, Remediation: metadataText(x.Extra.Metadata, "remediation"), DocumentationURL: documentationURL(x.Extra.Metadata), RawSeverity: x.Extra.Severity, Metadata: metadata}
		if !severityMapped {
			analyzers.MarkSeverityUnmapped(&f)
		}
		f.SetFingerprint()
		out = append(out, f)
	}
	return out, nil, nil
}

// copyIssueMetadata passes rule metadata through verbatim and adds the
// machine replacement text as its own key when semgrep emitted one. The input
// map is copied so the stored finding cannot be mutated through the decoded
// result afterwards. Metadata carrying malformed value types is preserved
// as-is: consumers type-assert per key and ignore what they do not understand.
func copyIssueMetadata(extra map[string]any, fix string) map[string]any {
	if len(extra) == 0 && fix == "" {
		return nil
	}
	metadata := make(map[string]any, len(extra)+1)
	for key, value := range extra {
		metadata[key] = value
	}
	if fix != "" {
		metadata[fixSuggestionMetadataKey] = fix
	}
	return metadata
}

// metadataText reads one prose string from rule metadata. Non-string or empty
// values read as absent so malformed metadata never surfaces as guidance.
func metadataText(metadata map[string]any, key string) string {
	value, ok := metadata[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

// documentationURL prefers an explicit documentation_url and falls back to
// the first references entry, matching semgrep's conventional rule metadata.
// Only well-formed strings are considered; anything else reads as absent and
// the UI applies its own scheme validation before rendering the link.
func documentationURL(metadata map[string]any) string {
	if url := metadataText(metadata, "documentation_url"); url != "" {
		return url
	}
	references, ok := metadata["references"].([]any)
	if !ok || len(references) == 0 {
		return ""
	}
	first, ok := references[0].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(first)
}

// severity projects semgrep's result severity onto the normalized scale.
// The bool reports whether the raw value was recognized; unknown values fall
// back to Low and the finding is marked unmapped by the caller.
func severity(s string) (analyzers.Severity, bool) {
	switch strings.ToLower(s) {
	case "error", "critical":
		return analyzers.SeverityHigh, true
	case "warning":
		return analyzers.SeverityMedium, true
	case "info":
		return analyzers.SeverityInfo, true
	default:
		return analyzers.SeverityLow, false
	}
}
func category(s string) analyzers.Category {
	switch strings.ToLower(s) {
	case "security":
		return analyzers.CategorySecurity
	case "vulnerability":
		return analyzers.CategoryVulnerability
	case "correctness":
		return analyzers.CategoryCorrectness
	default:
		return analyzers.CategoryMaintainability
	}
}

// errorHint extracts a human-readable cause from semgrep's JSON stdout, which
// carries configuration errors as an "error" field when stderr is empty.
func errorHint(stdout []byte) string {
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(stdout, &envelope); err == nil && len(envelope.Error) > 0 && string(envelope.Error) != "null" {
		var message string
		if err := json.Unmarshal(envelope.Error, &message); err == nil && strings.TrimSpace(message) != "" {
			return truncate(message)
		}
		var nested struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(envelope.Error, &nested); err == nil && nested.Message != "" {
			return truncate(nested.Message)
		}
		return truncate(strings.TrimSpace(string(envelope.Error)))
	}
	return truncate(strings.TrimSpace(string(stdout)))
}

func truncate(text string) string {
	runes := []rune(text)
	if len(runes) > 400 {
		return string(runes[:400]) + "…"
	}
	return text
}
