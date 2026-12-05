package scans

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/core"
)

// AnalyzerCoverage is the execution truth executePolicy returns for one
// analyzer. Applicable means the analyzer had routed inputs (or a target);
// Outcome is succeeded, failed, warned, or skipped. EvaluatedPaths are
// workspace-relative paths the analyzer actually evaluated successfully.
type AnalyzerCoverage struct {
	AnalyzerID     string   `json:"analyzer_id"`
	Applicable     bool     `json:"applicable"`
	Outcome        string   `json:"outcome"`
	EvaluatedPaths []string `json:"evaluated_paths,omitempty"`
}

var batchWarningRE = regexp.MustCompile(`^batch ([0-9]+)/[0-9]+ produced unparseable `)

// batchParseFailureFiles maps the batch index carried by ruff/biome/semgrep
// degraded-output warnings back to the trailing file arguments of that
// batch's planned command. File arguments are appended after every flag by
// analyzers.FileArgumentBatches, so the trailing absolute arguments are the
// batch input.
func batchParseFailureFiles(plan analyzers.AnalyzerPlan, warnings []string) []string {
	var out []string
	for _, warning := range warnings {
		match := batchWarningRE.FindStringSubmatch(warning)
		if len(match) != 2 {
			continue
		}
		index, err := strconv.Atoi(match[1])
		if err != nil || index < 1 || index > len(plan.Commands) {
			continue
		}
		args := plan.Commands[index-1].Args
		start := len(args)
		for start > 0 && pathLooksAbsolute(args[start-1]) {
			start--
		}
		out = append(out, args[start:]...)
	}
	return out
}

func pathLooksAbsolute(path string) bool {
	if filepath.IsAbs(path) {
		return true
	}
	// Coverage calculation can read plans created on either OS in tests.
	return len(path) >= 3 && ((path[0] >= 'a' && path[0] <= 'z') || (path[0] >= 'A' && path[0] <= 'Z')) && path[1] == ':' && (path[2] == 92 || path[2] == '/')
}
func workspaceTreeFiles(root string) []string {
	var files []string
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !entry.Type().IsRegular() || entry.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files
}

// candidateEvaluatedPaths reproduces the routing input classes instead of
// treating every selected file as every analyzer's coverage: language
// analyzers use their language-routed files, dependency analyzers use the
// discovery dependency inputs, and workspace walkers cover the tree they
// traverse. Target analyzers evaluate a URL rather than paths.
func candidateEvaluatedPaths(adapter analyzers.Analyzer, scan core.Scan, work core.Workspace, routing scanRouting, adapterFiles []string) []string {
	if analyzers.RequiresTarget(adapter.ID()) {
		return nil
	}
	dependencies := scanDependencyInputs(scan)
	if analyzers.TakesDependencyInputs(adapter.ID()) && len(dependencies) > 0 {
		out := make([]string, 0, len(dependencies))
		for _, rel := range dependencies {
			out = append(out, filepath.Join(work.RootPath, filepath.FromSlash(rel)))
		}
		return out
	}
	if analyzers.ReusesWorkspaceScope(adapter.ID()) {
		return workspaceTreeFiles(work.RootPath)
	}
	return append([]string(nil), adapterFiles...)
}

func analyzerReadCap(analyzerID string) int64 {
	switch analyzerID {
	case "secrets", "todo":
		return 1 << 20
	case "pentest":
		return 2 << 20
	default:
		return 0
	}
}

func removePathSet(paths []string, remove map[string]bool) []string {
	if len(remove) == 0 {
		return paths
	}
	kept := make([]string, 0, len(paths))
	for _, path := range paths {
		if !remove[filepath.Clean(path)] {
			kept = append(kept, path)
		}
	}
	return kept
}

func refineEvaluatedPaths(analyzerID string, paths []string, unevaluated []string) []string {
	remove := map[string]bool{}
	for _, path := range unevaluated {
		remove[filepath.Clean(path)] = true
	}
	if capBytes := analyzerReadCap(analyzerID); capBytes > 0 {
		for _, path := range paths {
			if info, err := os.Stat(path); err != nil || info.Size() > capBytes {
				remove[filepath.Clean(path)] = true
			}
		}
	}
	paths = removePathSet(paths, remove)
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func relativeEvaluatedPaths(root string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		out = append(out, analyzers.RelativePath(root, path))
	}
	return out
}

func isWindowsAbsForTest(path string) bool {
	return strings.Contains(path, ":\\") || strings.HasPrefix(path, `\`)
}
