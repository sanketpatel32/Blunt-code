package discovery

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"bluntcode/internal/core"
	"bluntcode/internal/testutil/perfguard"
)

func TestDiscoverSkipsDefaultsAndDetectsLanguages(t *testing.T) {
	root := t.TempDir()
	for path := range map[string]string{"main.py": "x", "ui/app.tsx": "x", "node_modules/no.js": "x", "dist/out.js": "x", "a.min.js": "x"} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Discover(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 || got.Languages["python"] != 1 || got.Languages["typescript"] != 1 {
		t.Fatalf("unexpected discovery: %+v", got)
	}
}

// TestDiscoverSkipsWindowsReservedNames reproduces the sonar-scanner crash:
// a file literally named "nul" (creatable via \\?\ paths or shell redirect
// quirks) breaks every analyzer that tries to open it — discovery must skip
// it instead of handing it downstream.
func TestDiscoverSkipsWindowsReservedNames(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("reserved device names are only unusable on Windows")
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "ok.go"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	nulPath := `\\?\` + filepath.Join(root, "nul")
	if err := os.WriteFile(nulPath, []byte("x"), 0o644); err != nil {
		t.Skipf("cannot create reserved-name file: %v", err)
	}
	got, err := Discover(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.SkipCounts[SkipReservedName] != 1 {
		t.Fatalf("unexpected discovery: files=%v skips=%v", got.Files, got.SkipCounts)
	}
}

func TestIsReservedDeviceName(t *testing.T) {
	for _, yes := range []string{"nul", "NUL", "con", "aux", "COM1", "lpt9", "nul.txt", "con.log"} {
		if !isReservedDeviceName(yes) {
			t.Errorf("expected reserved: %q", yes)
		}
	}
	for _, no := range []string{"null", "console", "com10", "auxiliary", "nular"} {
		if isReservedDeviceName(no) {
			t.Errorf("unexpected reserved: %q", no)
		}
	}
}

func TestLanguage(t *testing.T) {
	if Language("A.TS") != "typescript" || Language("a.bin") != "" {
		t.Fatal("language detection wrong")
	}
}

// TestLanguageClassificationTable pins the full extension map: the original
// python/javascript/typescript names are asserted exactly (they are load-
// bearing for routing and fingerprints), every broadened extension maps to
// its language case-insensitively, and unknown extensions stay "" so those
// files remain non-candidates exactly as before the broadening.
func TestLanguageClassificationTable(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		// Original trio, unchanged.
		{"main.py", "python"}, {"stub.pyi", "python"},
		{"app.ts", "typescript"}, {"ui.tsx", "typescript"}, {"mod.mts", "typescript"}, {"mod.cts", "typescript"},
		{"index.js", "javascript"}, {"comp.jsx", "javascript"}, {"lib.mjs", "javascript"}, {"lib.cjs", "javascript"},
		// Code.
		{"main.go", "go"}, {"App.java", "java"}, {"Main.kt", "kotlin"}, {"build.gradle.kts", "kotlin"},
		{"Program.cs", "csharp"}, {"main.c", "c"}, {"header.h", "c"},
		{"impl.cpp", "cpp"}, {"header.hpp", "cpp"}, {"source.cc", "cpp"},
		{"app.rb", "ruby"}, {"index.php", "php"}, {"main.rs", "rust"},
		{"View.swift", "swift"}, {"Job.scala", "scala"},
		{"AppDelegate.m", "objective-c"}, {"Bridge.mm", "objective-c"},
		{"App.vue", "vue"}, {"Widget.svelte", "svelte"},
		// Web and data.
		{"style.css", "css"}, {"style.scss", "scss"}, {"style.less", "less"},
		{"page.html", "html"}, {"page.htm", "html"},
		{"data.json", "json"}, {"tsconfig.jsonc", "json"},
		{"ci.yaml", "yaml"}, {"cfg.yml", "yaml"},
		{"pyproject.toml", "toml"}, {"pom.xml", "xml"}, {"query.sql", "sql"}, {"schema.graphql", "graphql"},
		// Shell and scripts.
		{"run.sh", "shell"}, {"run.bash", "shell"}, {"run.zsh", "shell"},
		{"task.ps1", "powershell"}, {"build.bat", "batch"}, {"win.cmd", "batch"},
		// Config, docs, credentials.
		{"README.md", "markdown"}, {"NOTES.markdown", "markdown"}, {"notes.txt", "text"},
		{"app.ini", "ini"}, {"app.cfg", "ini"}, {"app.conf", "ini"}, {"app.properties", "properties"},
		{"config.env", "env"}, {"server.pem", "certificate"}, {"id_rsa.key", "certificate"}, {"id_rsa.pub", "certificate"},
		// Case-insensitive matching, old and new alike.
		{"A.TS", "typescript"}, {"MAIN.GO", "go"}, {"STYLE.SCSS", "scss"}, {"TASK.PS1", "powershell"},
		// Unknown extensions and basenames stay unclassified.
		{"photo.png", ""}, {"PHOTO.PNG", ""}, {"archive.zip", ""}, {"binary.exe", ""}, {"data.bin", ""},
		{"Makefile", ""}, {"app.dockerfile", ""}, {"mydockerfile", ""}, {".envrc", ""},
	}
	for _, tc := range cases {
		if got := Language(tc.path); got != tc.want {
			t.Errorf("Language(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestLanguageDotfilesAndDockerfile pins the basename rules: dotfile env
// variants and extension-less Dockerfiles are candidates, extension matching
// keeps precedence over basename matching (dockerfile.go is Go source), and
// look-alike names stay out.
func TestLanguageDotfilesAndDockerfile(t *testing.T) {
	cases := []struct {
		path string
		want string
	}{
		{".env", "env"},
		{".env.local", "env"},
		{".env.production", "env"},
		{".ENV", "env"},
		{".Env.Production", "env"},
		{"nested/.env", "env"},
		{"Dockerfile", "dockerfile"},
		{"Dockerfile.dev", "dockerfile"},
		{"dockerfile", "dockerfile"},
		{"DOCKERFILE", "dockerfile"},
		{"ci/Dockerfile.prod", "dockerfile"},
		{"dockerfile.go", "go"},    // extension wins over basename
		{"compose.dockerfile", ""}, // basename not anchored at "dockerfile"
		{".envrc", ""},             // ".env." prefix does not swallow .envrc
		{"env", ""},                // bare name is not a dotfile form
	}
	for _, tc := range cases {
		if got := Language(tc.path); got != tc.want {
			t.Errorf("Language(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// TestDiscoverClassifiesConfigAndCredentialCandidates proves the broadened
// classifier changes candidacy end to end: .env dotfiles, certificates,
// Dockerfiles, shell scripts, and markdown become scan candidates, while
// binaries, assets, and the pre-existing suffix exclusions stay out.
func TestDiscoverClassifiesConfigAndCredentialCandidates(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"main.py":         "x",
		".env":            "x",
		".env.local":      "x",
		"server.pem":      "x",
		"Dockerfile":      "x",
		"deploy/build.sh": "x",
		"README.md":       "x",
		"logo.png":        "x",
		"photo.jpg":       "x",
		"app.min.js":      "x",
		"bundle.map":      "x",
		"module.pyc":      "x",
	}
	for path, content := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Discover(context.Background(), root, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, file := range got.Files {
		paths[file.RelativePath] = true
	}
	want := map[string]bool{
		"main.py": true, ".env": true, ".env.local": true, "server.pem": true,
		"Dockerfile": true, "deploy/build.sh": true, "README.md": true,
	}
	if len(paths) != len(want) {
		t.Fatalf("discovered %v, want exactly %v", paths, want)
	}
	for path := range want {
		if !paths[path] {
			t.Fatalf("%s missing from discovery: %v", path, paths)
		}
	}
	for _, lang := range []string{"python", "env", "certificate", "dockerfile", "shell", "markdown"} {
		if got.Languages[lang] == 0 {
			t.Fatalf("language %s missing from counts: %v", lang, got.Languages)
		}
	}
	if got.Languages["python"] != 1 || got.Languages["env"] != 2 {
		t.Fatalf("language counts wrong: %v", got.Languages)
	}
}

// TestDiscoverExcludesStillApplyToNewFileTypes pins that the exclusion
// machinery (DB user excludes and the committed .bluntcodeignore) filters
// the newly classified file types exactly like it always filtered source
// files.
func TestDiscoverExcludesStillApplyToNewFileTypes(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"main.go":           "x",
		"cert.pem":          "x",
		"keys/local.key":    "x",
		".env":              "x",
		".env.local":        "x",
		"deploy/Dockerfile": "x",
		"notes.md":          "x",
	}
	for path, content := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, IgnoreFileName), []byte("notes.md\nkeys/**\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Discover(context.Background(), root, []string{"*.pem", ".env"})
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, file := range got.Files {
		paths[file.RelativePath] = true
	}
	for _, excluded := range []string{"cert.pem", ".env", "keys/local.key", "notes.md"} {
		if paths[excluded] {
			t.Fatalf("%s should be excluded (user pattern or ignore file), got %v", excluded, paths)
		}
	}
	// The user's ".env" pattern is a basename match: it hides the dotfile
	// itself but not the .env.local variant or the config.env extension form.
	for _, included := range []string{"main.go", ".env.local", "deploy/Dockerfile"} {
		if !paths[included] {
			t.Fatalf("%s missing from discovery: %v", included, paths)
		}
	}
	if len(paths) != 3 {
		t.Fatalf("discovered %v, want exactly the three surviving files", paths)
	}
}

func TestTreeReturnsOnlyImmediateSafeChildren(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "nested.py"), []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "main.py"), []byte("x=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "node_modules"), 0o700); err != nil {
		t.Fatal(err)
	}
	items, err := Tree(context.Background(), root, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].RelativePath != "main.py" || items[0].IsDir || items[1].RelativePath != "src" || !items[1].IsDir {
		t.Fatalf("unexpected root tree: %#v", items)
	}
	items, err = Tree(context.Background(), root, "src", nil)
	if err != nil || len(items) != 1 || items[0].RelativePath != "src/nested.py" {
		t.Fatalf("unexpected child tree: %#v (%v)", items, err)
	}
}

// ---------------------------------------------------------------------------
// Large-volume responsiveness guards. Realistic filesystem shapes (a wide
// directory for the tree endpoint, a deep nesting chain for discovery),
// asserted relative to a plain stdlib walk of the same tree (see package
// perfguard: stable under runner load, still fails on a 2x algorithmic
// regression). Ceilings are 10x the original absolute budgets and only catch
// gross regressions. Seeds are skipped under -short.
// ---------------------------------------------------------------------------

// TestTreeLargeDirectoryResponsiveness guards the workspace tree endpoint's
// data path: one directory holding 2,000 child entries (mixed files and
// folders) must list immediate children without walking anything deeper.
func TestTreeLargeDirectoryResponsiveness(t *testing.T) {
	if testing.Short() {
		t.Skip("large-volume seed skipped in -short mode")
	}
	root := t.TempDir()
	wide := filepath.Join(root, "wide")
	if err := os.MkdirAll(wide, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2000; i++ {
		name := fmt.Sprintf("file%04d.ts", i)
		if i%10 == 0 {
			name = fmt.Sprintf("dir%04d", i)
			if err := os.Mkdir(filepath.Join(wide, name), 0o700); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(filepath.Join(wide, name), []byte("export const x = 1;\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var items []core.FileEntry
	// Reference: list the same directory and stat every entry, the floor any
	// child listing pays. Observed ratio 1.3-1.8 on Linux, 3.9-6.9 on Windows;
	// the guard exists to catch walking deeper than one level (orders of
	// magnitude), so one limit covers both.
	sample := perfguard.Measure(t, 10, func() error {
		var err error
		items, err = Tree(context.Background(), root, "wide", nil)
		return err
	}, func() error {
		entries, err := os.ReadDir(wide)
		for _, entry := range entries {
			if _, err := entry.Info(); err != nil {
				return err
			}
		}
		return err
	})
	// 1,800 files + 200 directories survive filtering; the skipped entries are
	// only the non-source file extensions (Language returns "" for them).
	if len(items) == 0 {
		t.Fatal("tree returned no children")
	}
	if len(items) != 1800+200 {
		t.Fatalf("tree children=%d want 2000 (files+dirs)", len(items))
	}
	perfguard.Assert(t, "Tree/2000 child entries", sample, 9, 1500*time.Millisecond)
}

// TestDiscoverDeepTreeResponsiveness guards the discovery walk on a depth-15
// nesting chain with several files per level plus skipped heavy directories,
// approximating a hostile monorepo layout.
func TestDiscoverDeepTreeResponsiveness(t *testing.T) {
	if testing.Short() {
		t.Skip("large-volume seed skipped in -short mode")
	}
	root := t.TempDir()
	depth := 15
	dir := root
	for level := 0; level < depth; level++ {
		dir = filepath.Join(dir, fmt.Sprintf("level%02d", level))
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for file := 0; file < 12; file++ {
			ext := ".py"
			if file%2 == 0 {
				ext = ".ts"
			}
			if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("mod%02d%s", file, ext)), []byte("x = 1\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if level%5 == 0 {
			// Skipped-by-default directories that must not be entered.
			if err := os.MkdirAll(filepath.Join(dir, "node_modules", "pkg", "deep"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "node_modules", "pkg", "deep", "bundled.js"), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	var result Result
	// Reference: walk the same tree and resolve every regular file once, the
	// per-file floor of a containment-checked walk. Observed ratio 0.87-1.29.
	sample := perfguard.Measure(t, 10, func() error {
		var err error
		result, err = Discover(context.Background(), root, nil)
		return err
	}, func() error {
		return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && entry.Type().IsRegular() {
				_, err = filepath.EvalSymlinks(path)
			}
			return err
		})
	})
	if len(result.Files) != depth*12 {
		t.Fatalf("discovered files=%d want %d", len(result.Files), depth*12)
	}
	if result.Languages["python"] != depth*6 || result.Languages["typescript"] != depth*6 {
		t.Fatalf("language counts wrong: %#v", result.Languages)
	}
	perfguard.Assert(t, "Discover/depth-15 tree", sample, 1.7, 3*time.Second)
}

// TestDiscoverWithOptionsNonNilIgnoreRulesReplaceRootFiles pins the scan-
// policy contract: once a policy supplies its own rule slice, neither root
// ignore file is read at all, even when that slice is empty.
func TestDiscoverWithOptionsNonNilIgnoreRulesReplaceRootFiles(t *testing.T) {
	root := t.TempDir()
	for _, path := range []string{"git.py", "blunt.py", "custom.py", "keep.py"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("x=1"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("git.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, IgnoreFileName), []byte("blunt.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := DiscoverWithOptions(context.Background(), root, nil, DiscoverOptions{IgnoreRules: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, file := range got.Files {
		paths[file.RelativePath] = true
	}
	for _, path := range []string{"git.py", "blunt.py", "custom.py", "keep.py"} {
		if !paths[path] {
			t.Fatalf("%s missing with an explicit empty policy rule set: %v", path, paths)
		}
	}

	got, err = DiscoverWithOptions(context.Background(), root, nil, DiscoverOptions{IgnoreRules: []string{"custom.py"}})
	if err != nil {
		t.Fatal(err)
	}
	paths = map[string]bool{}
	for _, file := range got.Files {
		paths[file.RelativePath] = true
	}
	if paths["custom.py"] {
		t.Fatalf("custom.py should be excluded by the explicit policy rules: %v", paths)
	}
	for _, path := range []string{"git.py", "blunt.py", "keep.py"} {
		if !paths[path] {
			t.Fatalf("%s missing; root ignore files must not apply under non-nil policy rules: %v", path, paths)
		}
	}
}
