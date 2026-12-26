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
	"bluntcode/internal/analyzers/correctness"
	"bluntcode/internal/core"
	"bluntcode/internal/discovery"
)

// AnalyzerCoverage is the execution truth executePolicy returns for one
// analyzer. Applicable means the analyzer had routed inputs (or a target);
// Outcome is succeeded, failed, warned, or skipped. EvaluatedPaths are
// workspace-relative paths the analyzer actually evaluated successfully.
// UnevaluatedPaths are routed workspace-relative inputs known not to have
// been evaluated in full, whether a read cap truncated them or the analyzer
// reported their output as parse/evaluation loss.
type AnalyzerCoverage struct {
	AnalyzerID       string   `json:"analyzer_id"`
	Applicable       bool     `json:"applicable"`
	Outcome          string   `json:"outcome"`
	Excluded         bool     `json:"excluded,omitempty"`
	Detail           string   `json:"detail,omitempty"`
	EvaluatedPaths   []string `json:"evaluated_paths,omitempty"`
	UnevaluatedPaths []string `json:"unevaluated_paths,omitempty"`
	// IgnoredPaths lists routed paths deliberately excluded by user-controlled
	// analyzer ignore rules. They are neither evaluated nor coverage loss.
	IgnoredPaths []string `json:"ignored_paths,omitempty"`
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
// analyzers use their language-routed files, pure dependency analyzers use
// the discovery dependency inputs, and workspace walkers cover the tree they
// traverse. Target analyzers evaluate a URL rather than paths.
func candidateEvaluatedPaths(adapter analyzers.Analyzer, scan core.Scan, work core.Workspace, routing scanRouting, adapterFiles []string) []string {
	return candidateEvaluatedPathsWithInventory(adapter, scan, work, routing, adapterFiles, &coverageInputInventory{root: work.RootPath})
}

type coverageInputInventory struct {
	root       string
	treeLoaded bool
	tree       []string
}

func (i *coverageInputInventory) treeFiles() []string {
	if !i.treeLoaded {
		i.tree = workspaceTreeFiles(i.root)
		i.treeLoaded = true
	}
	return i.tree
}

func candidateEvaluatedPathsWithInventory(adapter analyzers.Analyzer, scan core.Scan, work core.Workspace, routing scanRouting, adapterFiles []string, inventory *coverageInputInventory) []string {
	if analyzers.RequiresTarget(adapter.ID()) {
		return nil
	}
	dependencies := scanDependencyInputs(scan)
	if onlyDependencyInputs(adapter.ID()) && len(dependencies) > 0 {
		return dependencyInputPaths(work.RootPath, dependencies)
	}
	if adapter.ID() == "license-scan" {
		return licenseInputPaths(work.RootPath, adapterFiles)
	}
	if walksWorkspaceTree(adapter.ID()) {
		return append([]string(nil), inventory.treeFiles()...)
	}
	// A mixed-input analyzer that was eligible only because dependency inputs
	// exist (the executor's explicit fallback) evaluated those inputs even
	// when no language-routed file was available.
	if len(adapterFiles) == 0 && analyzers.TakesDependencyInputs(adapter.ID()) && len(dependencies) > 0 {
		return dependencyInputPaths(work.RootPath, dependencies)
	}
	return append([]string(nil), adapterFiles...)
}

func walksWorkspaceTree(analyzerID string) bool {
	// These adapters pass the workspace root itself to a filesystem scanner.
	// ReuseScopeWorkspace is intentionally not used as a proxy here: it is an
	// incremental-invalidation property, and workspace-scoped duplicate detection still
	// evaluates only its language-routed inputs rather than every file.
	switch analyzerID {
	case "gitleaks-secrets", "container-trivy", "iac-checkov":
		return true
	default:
		return false
	}
}

func onlyDependencyInputs(analyzerID string) bool {
	capability, ok := analyzers.CapabilityFor(analyzerID)
	if !ok || len(capability.InputKinds) == 0 {
		return false
	}
	for _, kind := range capability.InputKinds {
		if kind != analyzers.InputDependencies {
			return false
		}
	}
	return true
}

func dependencyInputPaths(root string, dependencies []string) []string {
	out := make([]string, 0, len(dependencies))
	for _, rel := range dependencies {
		out = append(out, filepath.Join(root, filepath.FromSlash(rel)))
	}
	return out
}

var licenseManifestNames = map[string]bool{
	"package.json": true, "pyproject.toml": true, "cargo.toml": true, "composer.json": true,
}

// licenseRootProbeNames mirrors the adapter's root-only probe list. Other
// license-like root files (NOTICE, for example) still count when they are in
// the routed selection, but they are not probed after exclusion.
var licenseRootProbeNames = map[string]bool{
	"license": true, "license.md": true, "license.txt": true, "license.rst": true,
	"licence": true, "licence.md": true, "licence.txt": true,
	"copying": true, "copying.md": true, "copying.txt": true, "copying.lesser": true,
	"license-mit": true, "license.apache-2.0": true, "license.gpl-2.0": true, "license.gpl-3.0": true,
}

// licenseInputPaths mirrors the license adapter's real inputs: exact
// license probes at the workspace root (read even when discovery did not
// select them) plus license-like files and dependency manifests from the
// routed selection. Lockfile dependency inputs are not license-scan inputs.
func licenseInputPaths(root string, routed []string) []string {
	var out []string
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !entry.Type().IsRegular() {
				continue
			}
			if licenseRootProbeNames[strings.ToLower(entry.Name())] {
				out = append(out, filepath.Join(root, entry.Name()))
			}
		}
	}
	for _, path := range routed {
		base := strings.ToLower(filepath.Base(filepath.ToSlash(path)))
		if licenseManifestNames[base] || discovery.IsLicenseFileName(base) {
			out = append(out, path)
		}
	}
	return out
}

func analyzerReadCap(analyzerID string) int64 {
	switch analyzerID {
	case "secrets", "todo":
		return 1 << 20
	case correctness.ID:
		return correctness.MaxBytes
	case "pentest":
		return 2 << 20
	case "license-scan":
		return 64 << 10
	default:
		return 0
	}
}

func partitionPathSet(paths []string, remove map[string]bool) (kept, removed []string) {
	kept = make([]string, 0, len(paths))
	for _, path := range paths {
		if remove[filepath.Clean(path)] {
			removed = append(removed, path)
			continue
		}
		kept = append(kept, path)
	}
	return kept, removed
}

func sortedUniquePaths(paths []string) []string {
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

// refineCoveragePaths applies every known full-read exclusion once and returns
// the two coverage sides of the same routed input set: fully evaluated paths
// and routed paths known to be partially read or unevaluated. Reporter evidence
// outside the routed input set stays out of both sides.
func refineCoveragePaths(analyzerID string, paths []string, unevaluated []string) (evaluated, partiallyRead []string) {
	evaluated, partiallyRead, _ = refineCoveragePathsWithIgnored(analyzerID, paths, unevaluated, nil)
	return evaluated, partiallyRead
}

func refineCoveragePathsWithIgnored(analyzerID string, paths []string, unevaluated, ignored []string) (evaluated, partiallyRead, ignoredOut []string) {
	remove := map[string]bool{}
	for _, path := range unevaluated {
		remove[filepath.Clean(path)] = true
	}
	if capBytes := analyzerReadCap(analyzerID); capBytes > 0 {
		for _, path := range paths {
			// The license scanner fully reads dependency manifests, but its
			// license-text classifier uses only the first 64 KiB of license
			// files; the generic caps apply to every routed source file.
			if analyzerID == "license-scan" && !discovery.IsLicenseFileName(strings.ToLower(filepath.Base(path))) {
				continue
			}
			if info, err := os.Stat(path); err != nil || info.Size() > capBytes {
				remove[filepath.Clean(path)] = true
			}
		}
	}
	evaluatedPaths, partialPaths := partitionPathSet(paths, remove)
	ignoredSet := map[string]bool{}
	for _, path := range ignored {
		ignoredSet[filepath.Clean(path)] = true
	}
	evaluatedPaths, ignoredPaths := partitionPathSet(evaluatedPaths, ignoredSet)
	return sortedUniquePaths(evaluatedPaths), sortedUniquePaths(partialPaths), sortedUniquePaths(ignoredPaths)
}

func refineEvaluatedPaths(analyzerID string, paths []string, unevaluated []string) []string {
	evaluated, _ := refineCoveragePaths(analyzerID, paths, unevaluated)
	return evaluated
}

func relativeEvaluatedPaths(root string, paths []string) []string {
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		out = append(out, analyzers.RelativePath(root, path))
	}
	return out
}

func relativeSortedUniquePaths(root string, paths []string) []string {
	out := make([]string, 0, len(paths))
	seen := map[string]bool{}
	for _, path := range paths {
		rel := analyzers.RelativePath(root, path)
		if seen[rel] {
			continue
		}
		seen[rel] = true
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}
