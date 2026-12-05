package semgrep

import (
	"bufio"
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/workspace"
)

const (
	planKeyIgnoreDiscovery = "ignore_discovery"
	planKeyScanPrefix      = "scan_prefix"
	planKeyInputFiles      = "input_files"
)

func ignoreDiscoveryEnabled(plan analyzers.AnalyzerPlan) bool {
	enabled, _ := plan.Metadata[planKeyIgnoreDiscovery].(bool)
	return enabled
}

func metadataStrings(value any) []string {
	switch values := value.(type) {
	case []string:
		return append([]string(nil), values...)
	case []any:
		out := make([]string, 0, len(values))
		for _, value := range values {
			text, ok := value.(string)
			if !ok {
				return nil
			}
			out = append(out, text)
		}
		return out
	default:
		return nil
	}
}

// filterIgnoredTargets runs Semgrep's own target discovery once and removes
// only selected inputs Semgrep explicitly attributes to .semgrepignore. All
// other discovery outcomes (default excludes, size caps, unsupported files,
// or unexpected absence from the listing) keep the pre-existing explicit
// target scope: this correction is deliberately limited to user ignore rules.
func (a *Adapter) filterIgnoredTargets(ctx context.Context, plan analyzers.AnalyzerPlan, emit analyzers.EventEmitter) (analyzers.AnalyzerPlan, []string, error) {
	inputs := metadataStrings(plan.Metadata[planKeyInputFiles])
	prefix := metadataStrings(plan.Metadata[planKeyScanPrefix])
	if len(inputs) == 0 || len(prefix) == 0 || len(plan.Commands) == 0 {
		return plan, nil, fmt.Errorf("semgrep ignore discovery metadata is incomplete")
	}
	root := plan.Commands[0].Dir
	env := plan.Commands[0].Env
	discoveryPlan := analyzers.AnalyzerPlan{
		AnalyzerID: ID,
		Version:    plan.Version,
		Commands: []analyzers.ProcessSpec{{
			Executable: a.Executable,
			Args: []string{
				"scan", "--metrics=off", "--disable-version-check", "--no-git-ignore",
				"--exclude=.git", "--x-ls-long", root,
			},
			Dir: root,
			Env: env,
		}},
	}
	listing, err := analyzers.RunDirect(ctx, discoveryPlan, emit)
	if err != nil {
		return plan, nil, fmt.Errorf("semgrep ignore discovery failed: %w", err)
	}
	if listing.ExitCode != 0 {
		detail := strings.TrimSpace(string(listing.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(listing.Stdout))
		}
		return plan, nil, fmt.Errorf("semgrep ignore discovery exited %d: %s", listing.ExitCode, truncate(detail))
	}
	ignoredTargets, err := parseIgnoredTargets(listing.Stdout, root)
	if err != nil {
		return plan, nil, fmt.Errorf("semgrep ignore discovery output was incomplete or unrecognized: %w", err)
	}
	ignoredSet := make(map[string]struct{}, len(ignoredTargets))
	for _, target := range ignoredTargets {
		ignoredSet[target] = struct{}{}
	}
	ignored := make([]string, 0)
	filtered := make([]string, 0, len(inputs))
	for _, file := range inputs {
		if targetIgnored(file, root, ignoredSet) {
			ignored = append(ignored, file)
			continue
		}
		filtered = append(filtered, file)
	}
	if len(filtered) == 0 {
		plan.Commands = nil
		return plan, ignored, nil
	}
	plan.Commands = a.commandSpecs(prefix, filtered, root)
	for i := range plan.Commands {
		plan.Commands[i].Env = env
	}
	return plan, ignored, nil
}

// parseIgnoredTargets decodes the pinned --x-ls-long shape:
//
//	selected <path>
//	ignored <path> [<reason>]
//
// Paths are unquoted and may contain spaces, brackets, and Unicode, so the
// status prefix and reason suffix are the only safe delimiters. Any other
// output line is treated as an incomplete listing rather than as a clean
// discovery result.
func parseIgnoredTargets(stdout []byte, root string) ([]string, error) {
	ignored := make([]string, 0)
	scanner := bufio.NewScanner(strings.NewReader(string(stdout)))
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "selected "); ok {
			if rest == "" {
				return nil, fmt.Errorf("empty selected target")
			}
			continue
		}
		rest, ok := strings.CutPrefix(line, "ignored ")
		if !ok {
			return nil, fmt.Errorf("unexpected target-listing line %q", truncate(line))
		}
		if strings.HasSuffix(rest, " [semgrepignored]") {
			target := strings.TrimSuffix(rest, " [semgrepignored]")
			if target == "" {
				return nil, fmt.Errorf("empty ignored target")
			}
			ignored = append(ignored, canonicalTargetPath(root, target))
			continue
		}
		// Other ignored reasons are valid listing rows, but they are not user
		// .semgrepignore exclusions and therefore never narrow Blunt Code's
		// already-selected inputs.
		if !strings.Contains(rest, " [") || !strings.HasSuffix(rest, "]") {
			return nil, fmt.Errorf("ignored target lacks a reason in %q", truncate(line))
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return ignored, nil
}

func canonicalTargetPath(root, target string) string {
	if !filepath.IsAbs(target) && !windowsAbsoluteTarget(target) {
		target = filepath.Join(root, target)
	}
	target = filepath.Clean(target)
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		target = resolved
	}
	target = workspace.ResolveJunctionPath(target)
	return workspace.CanonicalKey(target)
}

func windowsAbsoluteTarget(target string) bool {
	return len(target) >= 3 && ((target[0] >= 'a' && target[0] <= 'z') || (target[0] >= 'A' && target[0] <= 'Z')) && target[1] == ':' && (target[2] == '\\' || target[2] == '/')
}

func targetIgnored(file, root string, ignoredTargets map[string]struct{}) bool {
	// Native discovery may collapse a broad ignore to the ignored directory
	// rather than repeating every descendant. Walk the selected file's short
	// ancestry chain instead of comparing every file against every listing row.
	for current := canonicalTargetPath(root, file); ; {
		if _, ignored := ignoredTargets[current]; ignored {
			return true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return false
		}
		current = parent
	}
}
