package analyzers

import "testing"

func TestCWEDocumentationURL(t *testing.T) {
	cases := map[string]string{
		"CWE-89":    "https://cwe.mitre.org/data/definitions/89.html",
		"cwe-798":   "https://cwe.mitre.org/data/definitions/798.html",
		" CWE-22 ":  "https://cwe.mitre.org/data/definitions/22.html",
		"":          "",
		"CWE-":      "",
		"CWE-X":     "",
		"CWE-89x":   "",
		"not-a-cwe": "",
	}
	for input, want := range cases {
		if got := CWEDocumentationURL(input); got != want {
			t.Errorf("CWEDocumentationURL(%q) = %q, want %q", input, got, want)
		}
	}
}
