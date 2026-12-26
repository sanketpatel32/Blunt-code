package analyzers

// Capability is the single machine-readable description of one analyzer: what
// inputs it analyzes, how it executes, which scan tiers include it, what it
// needs from the environment, and how orchestration must treat it (install
// eligibility, artifact-finding policy, timeout class). The table below is the
// one place analyzer capability knowledge lives; orchestration, the HTTP API,
// the Tools page, and the docs should read it (directly or through the
// /api/v1/analyzers projection) instead of keeping their own ID-string
// conditionals, which had already drifted apart (11 vs 12 counts, phantom
// profile claims, hardcoded install allowlists).

// InputKind names the class of workspace inputs an analyzer consumes. Discovery
// routes files by language for source analyzers and tracks the non-source
// classes separately (see discovery.Result input lists).
type InputKind string

const (
	InputSource       InputKind = "source"
	InputDependencies InputKind = "dependencies"
	InputIaC          InputKind = "iac"
	InputLicenseFiles InputKind = "license-files"
	// InputTargetURL is a live HTTP endpoint the user names for the scan
	// (`bluntcode scan --target`, the scan API's target_url). Analyzers that
	// take it probe the running application instead of workspace files and
	// only run when a target was supplied.
	InputTargetURL InputKind = "target-url"
)

// ExecutionKind describes how an adapter runs.
type ExecutionKind string

const (
	// ExecutionExternal runs a pinned managed binary as a child process.
	ExecutionExternal ExecutionKind = "external"
	// ExecutionInProcess analyzes files inside the Blunt Code process.
	ExecutionInProcess ExecutionKind = "in-process"
	// ExecutionManagedServer starts and stops a private local server (the
	// managed SonarQube JVM) and drives it over loopback HTTP.
	ExecutionManagedServer ExecutionKind = "managed-server"
)

// NetworkUse documents the network behavior of a normal scan.
type NetworkUse string

const (
	// NetworkNone means a scan runs without any outbound network access.
	NetworkNone NetworkUse = "none"
	// NetworkOutbound means the analyzer may contact an external service or
	// download data while scanning; offline mode must fail it honestly instead
	// of letting it dial out.
	NetworkOutbound NetworkUse = "outbound"
	// NetworkLoopbackOnly means the only sockets are to a local server the
	// analyzer itself manages.
	NetworkLoopbackOnly NetworkUse = "loopback-only"
)

// TimeoutClass routes the per-analyzer deadline (see scans.analyzerTimeout):
// "fast" gets the standard budget, "sonar" the extended one.
const (
	TimeoutFast  = "fast"
	TimeoutSonar = "sonar"
)

// ReuseScope declares the granularity at which incremental reuse is sound for
// one analyzer (IMP-09). It decides what the orchestrator may copy forward
// and what must re-run when only some files changed.
type ReuseScope string

const (
	// ReuseScopeFile: findings attach to the exact files handed to the
	// analyzer, so a run over a changed subset is authoritative for exactly
	// that subset. Findings on unchanged files may be copied forward from the
	// previous scan and merged into the fresh run.
	ReuseScopeFile ReuseScope = "file"
	// ReuseScopeWorkspace: the analyzer walks the whole workspace root no
	// matter which files it was handed (directory walkers, managed-server
	// project scans, dependency scanners), so any run is authoritative for
	// the entire tree. Two consequences: a re-run's fresh output must never
	// have unchanged-file findings appended on top (they would double), and
	// any change in the workspace re-runs the analyzer, because which files
	// influence its output cannot be modeled from its routed languages alone.
	ReuseScopeWorkspace ReuseScope = "workspace"
)

type Capability struct {
	ID          string        `json:"id"`
	DisplayName string        `json:"display_name"`
	Category    string        `json:"category"`
	Execution   ExecutionKind `json:"execution"`
	// Profiles lists every scan tier that includes this analyzer, in the
	// canonical order local, quick, standard, deep, pentest.
	Profiles   []string    `json:"profiles"`
	InputKinds []InputKind `json:"input_kinds"`
	// ManagedTool is the tools-manifest id of the pinned artifacts this adapter
	// executes; empty for in-process analyzers. It is also the auto-install
	// eligibility switch: only managed tools may be installed mid-scan.
	ManagedTool string `json:"managed_tool,omitempty"`
	// Network documents network use during a normal scan (see NetworkUse).
	Network NetworkUse `json:"network"`
	// NetworkNote explains Network in one sentence for the UI and docs.
	NetworkNote string `json:"network_note,omitempty"`
	// KeepArtifactFindings keeps findings inside generated artifacts visible
	// (the secret detectors: a credential in shipped output is a real leak).
	KeepArtifactFindings bool `json:"keep_artifact_findings"`
	// TimeoutClass routes the per-analyzer deadline.
	TimeoutClass string `json:"timeout_class"`
	// Reuse declares the incremental-reuse granularity; empty means the
	// per-file default. Workspace-scope analyzers re-run on any workspace
	// change and never have unchanged findings appended after a fresh run.
	Reuse       ReuseScope `json:"reuse_scope,omitempty"`
	Description string     `json:"description"`
}

// capabilityOrder is the presentation order (registry order).
var capabilityOrder = []string{
	"ruff", "biome", "gitleaks-secrets", "osv-dependencies", "container-trivy",
	"iac-checkov", "semgrep", "sonarqube", "pentest", "secrets", "correctness", "todo", "license-scan",
	"dast-probe",
}

var capabilityTable = map[string]Capability{
	"ruff": {
		ID: "ruff", DisplayName: "Ruff", Category: "code-quality",
		Execution: ExecutionExternal, Profiles: []string{ProfileQuick, ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, ManagedTool: "ruff",
		Network: NetworkNone, TimeoutClass: TimeoutFast,
		Description: "Python linter and fast static analysis; deep scans widen its rule selection.",
	},
	"biome": {
		ID: "biome", DisplayName: "Biome", Category: "code-quality",
		Execution: ExecutionExternal, Profiles: []string{ProfileQuick, ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, ManagedTool: "biome",
		Network: NetworkNone, TimeoutClass: TimeoutFast,
		Description: "JavaScript and TypeScript linter with an injected React domain when the workspace has no own config.",
	},
	"gitleaks-secrets": {
		ID: "gitleaks-secrets", DisplayName: "Gitleaks", Category: "secrets",
		Execution: ExecutionExternal, Profiles: []string{ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, ManagedTool: "gitleaks-secrets",
		Network: NetworkNone, KeepArtifactFindings: true, TimeoutClass: TimeoutFast, Reuse: ReuseScopeWorkspace,
		Description: "Committed-credential detector that walks the whole workspace on disk (no git history; --no-git).",
	},
	"osv-dependencies": {
		ID: "osv-dependencies", DisplayName: "OSV Scanner", Category: "dependencies",
		Execution: ExecutionExternal, Profiles: []string{ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputDependencies}, ManagedTool: "osv-dependencies",
		Network:      NetworkOutbound,
		NetworkNote:  "Never sends the dependency inventory anywhere: matches against local OSV databases, downloading the public per-ecosystem archives from osv-vulnerabilities.storage.googleapis.com on online scans (offline mode skips the download and fails readiness when they were never fetched).",
		TimeoutClass: TimeoutFast, Reuse: ReuseScopeWorkspace,
		Description: "Dependency vulnerability scanner over lockfiles and manifests; deep and pentest scans only.",
	},
	"container-trivy": {
		ID: "container-trivy", DisplayName: "Trivy", Category: "dependencies",
		Execution: ExecutionExternal, Profiles: []string{ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputDependencies, InputIaC}, ManagedTool: "container-trivy",
		Network:      NetworkOutbound,
		NetworkNote:  "Downloads its vulnerability database (mirror.gcr.io / ghcr.io) on a cold cache only; telemetry, version checks, checks-bundle updates, and registry lookups are disabled, so warm-cache and offline scans make no network calls (offline mode refuses a cold cache).",
		TimeoutClass: TimeoutFast, Reuse: ReuseScopeWorkspace,
		Description: "Filesystem scanner for dependency vulnerabilities, secrets, and misconfigurations; deep and pentest scans only.",
	},
	"iac-checkov": {
		ID: "iac-checkov", DisplayName: "Checkov", Category: "infrastructure",
		Execution: ExecutionExternal, Profiles: []string{ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputIaC}, ManagedTool: "iac-checkov",
		Network: NetworkNone, NetworkNote: "Runs with --skip-download and the PyPI update check off: no Prisma Cloud metadata or version requests (checks report default severities and no guideline links).",
		TimeoutClass: TimeoutFast, Reuse: ReuseScopeWorkspace,
		Description: "Infrastructure-as-code policy checks (Terraform, Dockerfile, Kubernetes, CloudFormation); deep and pentest scans only.",
	},
	"semgrep": {
		ID: "semgrep", DisplayName: "Semgrep", Category: "security",
		Execution: ExecutionExternal, Profiles: []string{ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, ManagedTool: "semgrep",
		Network: NetworkNone, TimeoutClass: TimeoutFast,
		Description: "Pattern-based security scanner running the bundled local rulepack; no rule downloads, metrics off.",
	},
	"sonarqube": {
		ID: "sonarqube", DisplayName: "SonarQube", Category: "code-quality",
		Execution: ExecutionManagedServer, Profiles: []string{ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, ManagedTool: "sonarqube",
		Network:      NetworkLoopbackOnly,
		NetworkNote:  "Talks to the locally managed SonarQube server it starts on a dynamic loopback port; never an external host.",
		TimeoutClass: TimeoutSonar, Reuse: ReuseScopeWorkspace,
		Description: "Managed SonarQube Community Build with a private scanner over Python, JavaScript, and TypeScript.",
	},
	"pentest": {
		ID: "pentest", DisplayName: "Pentest & Vulnerability Suite", Category: "security",
		Execution: ExecutionInProcess, Profiles: []string{ProfileLocal, ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource},
		Network:    NetworkNone, TimeoutClass: TimeoutFast,
		Description: "Static pass for exploitable patterns (injection sinks, weak crypto, debug endpoints). Dynamic probing is the separate dast-probe analyzer.",
	},
	"secrets": {
		ID: "secrets", DisplayName: "Secrets Detector", Category: "secrets",
		Execution: ExecutionInProcess, Profiles: []string{ProfileLocal, ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource},
		Network:    NetworkNone, KeepArtifactFindings: true, TimeoutClass: TimeoutFast,
		Description: "Built-in credential detector over the selected files (40+ languages) with entropy floors and placeholder rejection.",
	},
	"correctness": {
		ID: "correctness", DisplayName: "Source checks", Category: "correctness",
		Execution: ExecutionInProcess, Profiles: []string{ProfileLocal, ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource}, Network: NetworkNone, TimeoutClass: TimeoutFast,
		Description: "Finds unresolved merge conflicts, duplicate JSON or YAML keys and invalid JSON manifests.",
	},
	"todo": {
		ID: "todo", DisplayName: "TODO Comment Tracker", Category: "maintainability",
		Execution: ExecutionInProcess, Profiles: []string{ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputSource},
		Network:    NetworkNone, TimeoutClass: TimeoutFast,
		Description: "Counts TODO/FIXME debt with owner and ticket attribution from comments.",
	},
	"license-scan": {
		ID: "license-scan", DisplayName: "License Scanner", Category: "compliance",
		Execution: ExecutionInProcess, Profiles: []string{ProfileStandard, ProfileDeep, ProfilePentest},
		InputKinds: []InputKind{InputLicenseFiles, InputDependencies},
		Network:    NetworkNone, TimeoutClass: TimeoutFast,
		Description: "License identification from license files and package manifests (SPDX normalization, policy flags).",
	},
	"dast-probe": {
		ID: "dast-probe", DisplayName: "DAST Probe", Category: "security",
		Execution: ExecutionInProcess, Profiles: []string{ProfilePentest},
		InputKinds:   []InputKind{InputTargetURL},
		Network:      NetworkOutbound,
		NetworkNote:  "Sends HTTP requests to the target URL named for the scan, and only that host (redirects elsewhere are refused); offline mode limits it to loopback targets.",
		TimeoutClass: TimeoutFast,
		Description:  "Dynamic probe of a running app: security headers, CSP, CORS origin reflection, banner leaks, and exposed sensitive paths. Pentest scans only, and only when a target URL is given.",
	},
}

// CapabilityFor returns the inventory entry for an analyzer id.
func CapabilityFor(id string) (Capability, bool) {
	cap, ok := capabilityTable[id]
	return cap, ok
}

// Capabilities returns the full inventory in presentation order.
func Capabilities() []Capability {
	out := make([]Capability, 0, len(capabilityOrder))
	for _, id := range capabilityOrder {
		out = append(out, capabilityTable[id])
	}
	return out
}

// ProfileAllows reports whether a scan tier includes an analyzer. It is the
// single source for profile gating; the empty profile behaves like standard.
// Local and quick have explicit allowlists. Other tiers retain the historical
// default for unregistered adapters.
func ProfileAllows(profile, analyzerID string) bool {
	if profile == "" {
		profile = ProfileStandard
	}
	if cap, ok := capabilityTable[analyzerID]; ok {
		for _, p := range cap.Profiles {
			if p == profile {
				return true
			}
		}
		return false
	}
	return profile != ProfileLocal && profile != ProfileQuick
}

// InstallableTool reports whether a missing analyzer may be installed mid-scan
// from the pinned manifest. Only managed external tools qualify.
func InstallableTool(analyzerID string) bool {
	cap, ok := capabilityTable[analyzerID]
	return ok && cap.ManagedTool != ""
}

// KeepsArtifactFindings reports whether an analyzer's findings inside
// generated artifacts stay visible (secret detectors only).
func KeepsArtifactFindings(analyzerID string) bool {
	if cap, ok := capabilityTable[analyzerID]; ok {
		return cap.KeepArtifactFindings
	}
	return false
}

// TakesDependencyInputs reports whether the analyzer consumes dependency
// manifests/lockfiles as an input class. The scan orchestrator uses it to
// keep such adapters eligible for workspaces whose only dependency signal
// is a lockfile (smart-skipped out of the per-file selection, so no source
// language route exists).
func TakesDependencyInputs(analyzerID string) bool {
	if cap, ok := capabilityTable[analyzerID]; ok {
		for _, kind := range cap.InputKinds {
			if kind == InputDependencies {
				return true
			}
		}
	}
	return false
}

// RequiresTarget reports whether the analyzer probes a live target URL
// instead of workspace files. Such analyzers run only when the scan names a
// target; without one they are skipped and not expected for coverage.
func RequiresTarget(analyzerID string) bool {
	if cap, ok := capabilityTable[analyzerID]; ok {
		for _, kind := range cap.InputKinds {
			if kind == InputTargetURL {
				return true
			}
		}
	}
	return false
}

// AllowedOffline reports whether offline mode may register the analyzer
// unconditionally: anything whose normal scan opens no outbound connection.
// Outbound analyzers must carry their own offline gate (local databases for
// osv/trivy, loopback-only targets for dast-probe) and fail honestly when
// that gate refuses.
func AllowedOffline(analyzerID string) bool {
	cap, ok := capabilityTable[analyzerID]
	return ok && cap.Network != NetworkOutbound
}

// TimeoutClassFor routes the per-analyzer deadline budget.
func TimeoutClassFor(analyzerID string) string {
	if cap, ok := capabilityTable[analyzerID]; ok && cap.TimeoutClass != "" {
		return cap.TimeoutClass
	}
	return TimeoutFast
}

// ReuseScopeFor reports the incremental-reuse granularity of an analyzer.
// Unknown ids and undeclared adapters keep the per-file default, which is both
// the historical behavior and the safe default for test fixtures.
func ReuseScopeFor(analyzerID string) ReuseScope {
	if cap, ok := capabilityTable[analyzerID]; ok && cap.Reuse != "" {
		return cap.Reuse
	}
	return ReuseScopeFile
}

// ReusesWorkspaceScope reports whether an analyzer walks the whole workspace
// regardless of the file list it was handed.
func ReusesWorkspaceScope(analyzerID string) bool {
	return ReuseScopeFor(analyzerID) == ReuseScopeWorkspace
}

const UntrustedTrivyNotChecked = "IaC not checked in untrusted mode: Trivy cannot disable remote Terraform module downloads, so container-trivy is excluded rather than merely suppressing downloaded-module findings."

func UntrustedExclusion(analyzerID string) (string, bool) {
	if analyzerID == "container-trivy" {
		return UntrustedTrivyNotChecked, true
	}
	return "", false
}
