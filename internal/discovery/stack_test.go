package discovery

import (
	"bluntcode/internal/core"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFrameworks(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "app"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app", "package.json"), []byte(`{"name":"next","dependencies":{"@tanstack/react-start":"1","react":"19"},"devDependencies":{"vite":"6","react":"19"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	files := []core.FileEntry{{RelativePath: "app/package.json", Selected: true}, {RelativePath: "angular.json", Selected: false}, {RelativePath: "../package.json", Selected: true}}
	if got := Frameworks(t.Context(), dir, files); !slices.Equal(got, []string{"React", "TanStack Start", "Vite"}) {
		t.Fatal(got)
	}
}
