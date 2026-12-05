package semgrep

import (
	"path/filepath"
	"testing"
)

func TestParseErrorsReportUnevaluatedPaths(t *testing.T) {
	root := t.TempDir()
	errors := []struct {
		Message string `json:"message"`
		Path    string `json:"path"`
	}{
		{Message: "Syntax error", Path: "broken.py"},
		{Message: "Syntax error", Path: "broken.py"},
	}
	warnings, paths := parseErrors(errors, root)
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v", warnings)
	}
	want := filepath.Join(root, "broken.py")
	if len(paths) != 1 || paths[0] != want {
		t.Fatalf("unevaluated paths = %v, want [%s]", paths, want)
	}
}
