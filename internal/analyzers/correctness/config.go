package correctness

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"bluntcode/internal/analyzers"
)

func allowsComments(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if base == "package.json" || base == "composer.json" {
		return false
	}
	return strings.HasSuffix(base, ".jsonc") || base == "jsconfig.json" || base == "tsconfig.json" ||
		strings.HasPrefix(base, "tsconfig.") && strings.HasSuffix(base, ".json") ||
		strings.Contains("/"+filepath.ToSlash(path), "/.vscode/") && strings.HasSuffix(base, ".json")
}

// Mask comments and trailing commas outside strings. Retain line breaks and
// byte offsets so the existing JSON tokenizer still points at the key.
func jsonInput(path string, data []byte) []byte {
	if !allowsComments(path) || json.Valid(data) {
		return data
	}
	out := bytes.Clone(data)
	previous := -1
	for i := 0; i < len(out); i++ {
		switch out[i] {
		case '\n', '\r', ' ', '\t':
			continue
		case '"':
			for i++; i < len(out); i++ {
				if out[i] == '\\' {
					i++
					continue
				}
				if out[i] == '"' {
					break
				}
			}
		case '/':
			if i+1 >= len(out) {
				return nil
			}
			end := i + 2
			switch out[i+1] {
			case '/':
				for end < len(out) && out[end] != '\n' && out[end] != '\r' {
					end++
				}
			case '*':
				n := bytes.Index(out[end:], []byte("*/"))
				if n < 0 {
					return nil
				}
				end += n + 2
			default:
				return nil
			}
			for j := i; j < end; j++ {
				if out[j] != '\r' && out[j] != '\n' {
					out[j] = ' '
				}
			}
			i = end - 1
			continue
		case '}', ']':
			if previous >= 0 && out[previous] == ',' {
				// Reject empty entries such as [,] and [1,,].
				prior := bytes.TrimRight(out[:previous], " \r\n\t")
				if len(prior) == 0 || bytes.ContainsAny(prior[len(prior)-1:], "[,{") {
					return nil
				}
				out[previous] = ' '
			}
		}
		previous = i
	}
	return out
}

func envFile(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.HasSuffix(name, ".env") || strings.HasPrefix(name, ".env.")
}

// Only accept simple dotenv assignments. Do not treat the body of a
// multiline value, a shell script or an unresolved template as assignments.
func envKeys(path string, data []byte) ([]analyzers.Finding, bool) {
	seen := map[string]int{}
	var rows []analyzers.Finding
	line := 0
	for raw := range bytes.SplitSeq(data, []byte{'\n'}) {
		line++
		s := strings.TrimSpace(string(raw))
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if strings.HasPrefix(s, "export ") || strings.HasPrefix(s, "export\t") {
			s = strings.TrimSpace(s[6:])
		}
		key, value, ok := strings.Cut(s, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, false
		}
		for i, c := range key {
			if !(c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || i > 0 && '0' <= c && c <= '9') {
				return nil, false
			}
		}
		value = strings.TrimSpace(value)
		if len(value) > 0 && (value[0] == '"' || value[0] == '\'' || value[0] == 96) {
			i := 1
			for ; i < len(value) && value[i] != value[0]; i++ {
				if value[i] == '\\' {
					i++
				}
			}
			if i >= len(value) {
				return nil, false
			}
			if tail := strings.TrimSpace(value[i+1:]); tail != "" && tail[0] != '#' {
				return nil, false
			}
		} else if strings.HasSuffix(value, "\\") {
			return nil, false
		}
		if first, ok := seen[key]; ok {
			rows = append(rows, analyzers.Finding{
				AnalyzerID: ID, RuleID: "duplicate-env-key", Severity: analyzers.SeverityMedium, Category: analyzers.CategoryCorrectness,
				Title: "Repeated environment variable", Message: "The same variable is assigned more than once in this file. Loaders can select different values.",
				Remediation:  "Keep a single assignment or separate environment-specific overrides into different files.",
				RelativePath: path, StartLine: line, EndLine: line, StartColumn: utf8.RuneCount(raw[:bytes.Index(raw, []byte(s))]) + 1,
				Metadata: map[string]any{"first_line": first},
			})
			if len(rows) > maxPerFile {
				return rows, false
			}
		} else {
			seen[key] = line
		}
	}
	return rows, len(seen) > 0
}
