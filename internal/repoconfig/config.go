// Package repoconfig parses and resolves the committed .bluntcode.yml schema.
package repoconfig

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/scans"

	"gopkg.in/yaml.v3"
)

// FileName is the only committed configuration file schema v1 reads.
const FileName = ".bluntcode.yml"

const (
	CommentSummary = "summary"
	CommentOff     = "off"

	OnTimeoutAllow = "allow"
	OnTimeoutFail  = "fail"
)

// Config is the validated committed configuration. Set booleans preserve the
// difference between an omitted key (the next precedence layer still applies)
// and an explicitly supplied value.
type Config struct {
	Version    int
	Profile    string
	ProfileSet bool

	Baseline    string
	BaselineSet bool

	Gate  GateSettings
	PR    PRSettings
	Hooks HookSettings
}

type GateSettings struct {
	FailOn         scans.SeveritySpec
	FailOnSet      bool
	MaxFindings    int
	MaxFindingsSet bool
}

type PRSettings struct {
	Profile    string
	ProfileSet bool
	BlockOn    scans.SeveritySpec
	BlockOnSet bool
	Comment    string
	CommentSet bool
}

type HookSettings struct {
	PreCommit HookScanSettings
	PrePush   HookScanSettings
}

type HookScanSettings struct {
	Profile      string
	ProfileSet   bool
	FailOn       scans.SeveritySpec
	FailOnSet    bool
	Timeout      time.Duration
	TimeoutSet   bool
	OnTimeout    string
	OnTimeoutSet bool
}

// Parse validates schema v1. Unknown keys are warnings, not errors; every
// known key with the wrong type or an invalid value is an error.
func Parse(data []byte) (*Config, []string, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, nil, fmt.Errorf("invalid YAML: %w", err)
	}
	if len(document.Content) == 0 {
		return nil, nil, fmt.Errorf("version is required and must be 1")
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("root must be a mapping")
	}

	cfg := &Config{}
	var warnings []string
	versionSeen := false
	entries, err := mappingEntries(root, "root")
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key, value := entry.key, entry.value
		if seen[key] {
			return nil, warnings, fmt.Errorf("duplicate key %q", key)
		}
		seen[key] = true
		switch key {
		case "version":
			versionSeen = true
			version, err := intValue(value, "version")
			if err != nil {
				return nil, warnings, err
			}
			if version != 1 {
				return nil, warnings, fmt.Errorf("version must be 1")
			}
			cfg.Version = version
		case "profile":
			profile, err := stringValue(value, "profile")
			if err != nil {
				return nil, warnings, err
			}
			if _, err := analyzers.ParseProfile(profile); err != nil {
				return nil, warnings, fmt.Errorf("profile: %w", err)
			}
			cfg.Profile, cfg.ProfileSet = profile, true
		case "baseline":
			baseline, err := stringValue(value, "baseline")
			if err != nil {
				return nil, warnings, err
			}
			cfg.Baseline, cfg.BaselineSet = baseline, true
		case "gate":
			gate, err := parseGate(value, &warnings)
			if err != nil {
				return nil, warnings, err
			}
			cfg.Gate = gate
		case "pr":
			pr, err := parsePR(value, &warnings)
			if err != nil {
				return nil, warnings, err
			}
			cfg.PR = pr
		case "hooks":
			hooks, err := parseHooks(value, &warnings)
			if err != nil {
				return nil, warnings, err
			}
			cfg.Hooks = hooks
		default:
			warnings = append(warnings, key)
		}
	}
	if !versionSeen {
		return nil, warnings, fmt.Errorf("version is required and must be 1")
	}
	return cfg, warnings, nil
}

// LoadRoot reads root/.bluntcode.yml. A missing file is not a config error;
// it returns a nil Config so resolution falls through to workspace settings.
func LoadRoot(root string) (*Config, []string, error) {
	path := filepath.Join(root, FileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	cfg, warnings, err := Parse(data)
	if err != nil {
		return nil, warnings, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, warnings, nil
}

func parseGate(node *yaml.Node, warnings *[]string) (GateSettings, error) {
	var out GateSettings
	if node.Kind != yaml.MappingNode {
		return out, fmt.Errorf("gate must be a mapping")
	}
	entries, err := mappingEntries(node, "gate")
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key, value := entry.key, entry.value
		if seen[key] {
			return out, fmt.Errorf("duplicate key %q", "gate."+key)
		}
		seen[key] = true
		switch key {
		case "fail_on":
			raw, err := stringValue(value, "gate.fail_on")
			if err != nil {
				return out, err
			}
			spec, err := scans.ParseSeveritySpec(raw)
			if err != nil {
				return out, fmt.Errorf("gate.fail_on: %w", err)
			}
			out.FailOn, out.FailOnSet = spec, true
		case "max_findings":
			max, err := intValue(value, "gate.max_findings")
			if err != nil {
				return out, err
			}
			if max <= 0 {
				return out, fmt.Errorf("gate.max_findings must be a positive integer; omit it for no limit")
			}
			out.MaxFindings, out.MaxFindingsSet = max, true
		default:
			*warnings = append(*warnings, "gate."+key)
		}
	}
	return out, nil
}

func parsePR(node *yaml.Node, warnings *[]string) (PRSettings, error) {
	var out PRSettings
	if node.Kind != yaml.MappingNode {
		return out, fmt.Errorf("pr must be a mapping")
	}
	entries, err := mappingEntries(node, "pr")
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key, value := entry.key, entry.value
		if seen[key] {
			return out, fmt.Errorf("duplicate key %q", "pr."+key)
		}
		seen[key] = true
		switch key {
		case "profile":
			profile, err := stringValue(value, "pr.profile")
			if err != nil {
				return out, err
			}
			if profile == analyzers.ProfilePentest {
				return out, fmt.Errorf("pr.profile must be quick, standard, or deep: pentest is refused for PR scans")
			}
			if _, err := analyzers.ParseProfile(profile); err != nil {
				return out, fmt.Errorf("pr.profile: %w", err)
			}
			out.Profile, out.ProfileSet = profile, true
		case "block_on":
			raw, err := stringValue(value, "pr.block_on")
			if err != nil {
				return out, err
			}
			spec, err := scans.ParseSeveritySpec(raw)
			if err != nil {
				return out, fmt.Errorf("pr.block_on: %w", err)
			}
			out.BlockOn, out.BlockOnSet = spec, true
		case "comment":
			comment, err := stringValue(value, "pr.comment")
			if err != nil {
				return out, err
			}
			if comment != CommentSummary && comment != CommentOff {
				return out, fmt.Errorf("pr.comment must be summary or off")
			}
			out.Comment, out.CommentSet = comment, true
		default:
			*warnings = append(*warnings, "pr."+key)
		}
	}
	return out, nil
}

func parseHooks(node *yaml.Node, warnings *[]string) (HookSettings, error) {
	var out HookSettings
	if node.Kind != yaml.MappingNode {
		return out, fmt.Errorf("hooks must be a mapping")
	}
	entries, err := mappingEntries(node, "hooks")
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key, value := entry.key, entry.value
		if seen[key] {
			return out, fmt.Errorf("duplicate key %q", "hooks."+key)
		}
		seen[key] = true
		switch key {
		case "pre_commit":
			hook, err := parseHookScan(value, "hooks.pre_commit", warnings)
			if err != nil {
				return out, err
			}
			out.PreCommit = hook
		case "pre_push":
			hook, err := parseHookScan(value, "hooks.pre_push", warnings)
			if err != nil {
				return out, err
			}
			out.PrePush = hook
		default:
			*warnings = append(*warnings, "hooks."+key)
		}
	}
	return out, nil
}

func parseHookScan(node *yaml.Node, prefix string, warnings *[]string) (HookScanSettings, error) {
	var out HookScanSettings
	if node.Kind != yaml.MappingNode {
		return out, fmt.Errorf("%s must be a mapping", prefix)
	}
	entries, err := mappingEntries(node, prefix)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		key, value := entry.key, entry.value
		if seen[key] {
			return out, fmt.Errorf("duplicate key %q", prefix+"."+key)
		}
		seen[key] = true
		path := prefix + "." + key
		switch key {
		case "profile":
			profile, err := stringValue(value, path)
			if err != nil {
				return out, err
			}
			if _, err := analyzers.ParseProfile(profile); err != nil {
				return out, fmt.Errorf("%s: %w", path, err)
			}
			out.Profile, out.ProfileSet = profile, true
		case "fail_on":
			raw, err := stringValue(value, path)
			if err != nil {
				return out, err
			}
			spec, err := scans.ParseSeveritySpec(raw)
			if err != nil {
				return out, fmt.Errorf("%s: %w", path, err)
			}
			out.FailOn, out.FailOnSet = spec, true
		case "timeout":
			raw, err := stringValue(value, path)
			if err != nil {
				return out, err
			}
			timeout, err := time.ParseDuration(raw)
			if err != nil || timeout <= 0 {
				return out, fmt.Errorf("%s must be a positive duration such as 60s", path)
			}
			out.Timeout, out.TimeoutSet = timeout, true
		case "on_timeout":
			behavior, err := stringValue(value, path)
			if err != nil {
				return out, err
			}
			if behavior != OnTimeoutAllow && behavior != OnTimeoutFail {
				return out, fmt.Errorf("%s must be allow or fail", path)
			}
			out.OnTimeout, out.OnTimeoutSet = behavior, true
		default:
			*warnings = append(*warnings, path)
		}
	}
	return out, nil
}

func stringValue(node *yaml.Node, path string) (string, error) {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!str" || strings.TrimSpace(node.Value) == "" {
		return "", fmt.Errorf("%s must be a non-empty string", path)
	}
	return node.Value, nil
}

func intValue(node *yaml.Node, path string) (int, error) {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!int" {
		return 0, fmt.Errorf("%s must be an integer", path)
	}
	value, err := strconv.Atoi(node.Value)
	if err != nil {
		return 0, fmt.Errorf("%s must be an integer", path)
	}
	return value, nil
}

type mappingEntry struct {
	key   string
	value *yaml.Node
}

func mappingEntries(node *yaml.Node, name string) ([]mappingEntry, error) {
	entries := make([]mappingEntry, 0, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key := node.Content[i]
		if key.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("%s contains a non-scalar key", name)
		}
		entries = append(entries, mappingEntry{key: key.Value, value: node.Content[i+1]})
	}
	return entries, nil
}
