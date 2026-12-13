package biome

import (
	"bluntcode/internal/analyzers"
	"bluntcode/internal/testutil/testpath"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeFixture(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "tests", "fixtures", "biome", "diagnostics.json"))
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := New("biome.exe", "test").Normalize(context.Background(), analyzers.AnalyzerResult{Stdout: b, ExitCode: 1, Plan: analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: "."}}}})
	if err != nil || len(got) != 1 || got[0].RuleID == "" {
		t.Fatalf("got %#v, err %v", got, err)
	}
}

func TestPlanBatchesLargeWorkspaceFileLists(t *testing.T) {
	files := make([]string, 428)
	for i := range files {
		files[i] = testpath.Native(`C:\workspace\src\` + strings.Repeat("long-name-", 10) + "file.ts")
	}
	plan, err := New("biome.exe", "test").Plan(context.Background(), analyzers.ScanRequest{WorkspaceRoot: testpath.Native(`C:\workspace`), Files: files, Languages: []analyzers.Language{analyzers.LanguageTypeScript}})
	if err != nil || len(plan.Commands) < 2 {
		t.Fatalf("plan=%#v err=%v", plan, err)
	}
	for _, command := range plan.Commands {
		length := 0
		for _, arg := range command.Args {
			length += len(arg) + 3
		}
		if length > analyzers.MaxCommandArgumentCharacters {
			t.Fatalf("command is %d characters", length)
		}
	}
}

func TestNormalizeUsesRuleFallbackForEmptyMessage(t *testing.T) {
	got, _, err := New("biome.exe", "test").Normalize(context.Background(), analyzers.AnalyzerResult{Stdout: []byte(`{"diagnostics":[{"category":"lint/security/noGlobalEval","severity":"error","location":{"path":"a.ts"}}]}`), ExitCode: 1})
	if err != nil || len(got) != 1 || got[0].Message != "Biome reported noGlobalEval." {
		t.Fatalf("got %#v, err %v", got, err)
	}
}

func TestNormalizeConvertsBiomeSpanToSourcePosition(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.ts"), []byte("one\nvalue\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"diagnostics":[{"category":"lint/suspicious/noExplicitAny","severity":"warning","description":"Avoid any.","location":{"path":"src/main.ts","span":{"start":4,"end":9}}}]}`)
	got, _, err := New("biome.exe", "test").Normalize(context.Background(), analyzers.AnalyzerResult{Stdout: raw, ExitCode: 1, Plan: analyzers.AnalyzerPlan{Commands: []analyzers.ProcessSpec{{Dir: root}}}})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %#v, err %v", got, err)
	}
	if got[0].StartLine != 2 || got[0].StartColumn != 1 || got[0].EndLine != 2 || got[0].EndColumn != 6 {
		t.Fatalf("unexpected position: %#v", got[0])
	}
}

func TestNormalizeUsesBiomeLineLocation(t *testing.T) {
	raw := []byte(`{"diagnostics":[{"category":"lint/complexity/noExtraBooleanCast","severity":"info","message":"Avoid redundant Boolean call","location":{"path":"src/main.ts","start":{"line":14,"column":7},"end":{"line":14,"column":29}}}]}`)
	got, _, err := New("biome.exe", "test").Normalize(context.Background(), analyzers.AnalyzerResult{Stdout: raw, ExitCode: 1})
	if err != nil || len(got) != 1 {
		t.Fatalf("got %#v, err %v", got, err)
	}
	if got[0].Message != "Avoid redundant Boolean call" || got[0].StartLine != 14 || got[0].StartColumn != 7 || got[0].EndLine != 14 || got[0].EndColumn != 29 {
		t.Fatalf("unexpected normalized finding: %#v", got[0])
	}
}

func TestPlanFiltersToJavaScriptAndTypeScriptFiles(t *testing.T) {
	// The workspace declares a non-React manifest and the .tsx file carries
	// no React import, so react-domain detection must stay silent and the
	// command line must remain exactly the pre-detection shape.
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{"name":"plain","dependencies":{"vue":"^3.4.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "app.tsx")
	if err := os.WriteFile(app, []byte("export const x = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := New("biome.exe", "test")
	req := analyzers.ScanRequest{
		TrustRepoConfig: true, // legacy native-discovery command line
		WorkspaceRoot:   root,
		Languages:       []analyzers.Language{analyzers.LanguagePython, analyzers.LanguageTypeScript},
		Files:           []string{app, filepath.Join(root, "script.py"), filepath.Join(root, "main.py")},
	}
	plan, err := adapter.Plan(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"lint", "--reporter=json", "--no-errors-on-unmatched", app}
	if len(plan.Commands) != 1 || !reflect.DeepEqual(plan.Commands[0].Args, want) {
		t.Fatalf("commands = %#v, want single command with args %#v", plan.Commands, want)
	}
}

func TestPlanRejectsSelectionWithoutWebFiles(t *testing.T) {
	adapter := New("biome.exe", "test")
	req := analyzers.ScanRequest{
		WorkspaceRoot: testpath.Native(`C:\ws`),
		Languages:     []analyzers.Language{analyzers.LanguageTypeScript},
		Files:         []string{testpath.Native(`C:\ws\only.py`)},
	}
	if _, err := adapter.Plan(context.Background(), req); err == nil {
		t.Fatal("expected error when no JavaScript/TypeScript files are in the selection")
	}
}

func TestSourceIndexByteOffsets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "index.ts")
	if err := os.WriteFile(path, []byte("a\r\nb\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var index sourceIndex
	for _, tc := range [][3]int{{0, 1, 1}, {2, 1, 3}, {3, 2, 1}, {5, 3, 1}, {6, 0, 0}, {-1, 0, 0}} {
		if line, col := index.position(path, tc[0]); line != tc[1] || col != tc[2] {
			t.Fatalf("offset %d = %d:%d", tc[0], line, col)
		}
	}
}
