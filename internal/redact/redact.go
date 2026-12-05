// Package redact removes credential material from text that may cross a
// trust boundary: errors, logs, diagnostics, and forge/git output.
package redact

import (
	"regexp"
	"sort"
	"strings"
)

const mask = "***"

var (
	// Host token formats that can appear in forge and git errors even when the
	// caller never passed them as known values. The prefix itself is not
	// secret; the whole token-shaped run is replaced.
	prefixedTokenRes = []*regexp.Regexp{
		regexp.MustCompile(`\b(?:ghp|gho|ghs|ghu|ghr)_[A-Za-z0-9_.=-]+`),
		regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_.=-]+`),
		regexp.MustCompile(`\b(?:ATATT|ATCTT|ATBB)[A-Za-z0-9_.=-]+`),
	}
	authorizationRe = regexp.MustCompile(`(?i)(Authorization\s*:\s*)(Basic|Bearer)\s+[^\r\n]+`)
	httpsUserinfoRe = regexp.MustCompile(`(?i)(https://)[^\s/@:]+:[^\s/@]+@`)
	// key=value and JSON-style key:value assignments are a common error
	// shape for CLIs that do not use one of the token formats above.
	credentialAssignmentRe = regexp.MustCompile(`(?i)\b([A-Za-z0-9_.-]*(?:token|password|passwd|secret|api[_-]?key)[A-Za-z0-9_.-]*)(\s*[:=]\s*)(["']?)([^\s,;&|}\]"']+)(["']?)`)
)

// Credentials returns text with credential material replaced by ***.
// known values are exact live credentials available to the caller; empty
// values are ignored. Longer values are masked first so overlapping tokens
// cannot leave a recognizable suffix behind.
func Credentials(text string, known ...string) string {
	if text == "" {
		return text
	}
	values := append([]string(nil), known...)
	sort.SliceStable(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	out := text
	for _, value := range values {
		if value == "" {
			continue
		}
		out = strings.ReplaceAll(out, value, mask)
	}
	out = authorizationRe.ReplaceAllString(out, `${1}${2} `+mask)
	out = httpsUserinfoRe.ReplaceAllString(out, `${1}`+mask+`@`)
	for _, re := range prefixedTokenRes {
		out = re.ReplaceAllString(out, mask)
	}
	out = credentialAssignmentRe.ReplaceAllString(out, `${1}${2}${3}`+mask+`${5}`)
	return out
}
