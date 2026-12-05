package analyzers

import "strings"

// CWEDocumentationURL maps a CWE identifier such as "CWE-89" onto the
// canonical MITRE entry, the primary source for the weakness class. Anything
// that does not have the CWE-<digits> shape yields no link rather than a
// guessed URL.
func CWEDocumentationURL(cwe string) string {
	id, ok := strings.CutPrefix(strings.ToUpper(strings.TrimSpace(cwe)), "CWE-")
	if !ok || id == "" {
		return ""
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return ""
		}
	}
	return "https://cwe.mitre.org/data/definitions/" + id + ".html"
}
