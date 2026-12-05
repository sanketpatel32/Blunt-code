package secrets

import (
	"sort"
	"strings"
)

// Mask replaces every secret the detector recognizes in text with ***.
// It is for diagnostics crossing a trust boundary; scan findings keep their
// narrower preview metadata instead. Longer matches are masked first so an
// overlapping structured value cannot leave a suffix behind.
func Mask(text string) string {
	if text == "" {
		return text
	}
	matches := detect([]byte(text))
	if len(matches) == 0 {
		return text
	}
	sort.SliceStable(matches, func(i, j int) bool { return len(matches[i].secret) > len(matches[j].secret) })
	out := text
	seen := map[string]bool{}
	for _, match := range matches {
		if match.secret == "" || seen[match.secret] {
			continue
		}
		seen[match.secret] = true
		out = strings.ReplaceAll(out, match.secret, "***")
	}
	return out
}
