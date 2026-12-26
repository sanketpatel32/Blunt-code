package structure

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
)

func inspect(t *testing.T, sources map[string]string) []analyzers.Finding {
	t.Helper()
	root := t.TempDir()
	req := analyzers.ScanRequest{WorkspaceRoot: root}
	for file, body := range sources {
		name := filepath.Join(root, file)
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		req.Files = append(req.Files, name)
	}
	a := Adapter{}
	plan, err := a.Plan(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	result, err := a.Run(t.Context(), plan, nil)
	if err != nil || len(result.Warnings) != 0 {
		t.Fatal(err, result.Warnings)
	}
	rows, _, err := a.Normalize(t.Context(), result)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Fingerprint == "" || r.StartLine < 1 || sources[r.RelativePath] == "" || r.AnalyzerID != ID {
			t.Fatal(r)
		}
	}
	return rows
}

func TestGoPackage(t *testing.T) {
	rows := inspect(t, map[string]string{
		"app/a.go":      "package app\nfunc used(){}\nfunc unused(){}\nfunc init(){}\nfunc Exported(){}\ntype S int\nfunc(s S) method(){}\nfunc publicCall(){return; println(1)}",
		"app/b_test.go": "package app\nfunc helper(){used();publicCall()}",
		"other/x.go":    "package other\nfunc Example(){unused()}",
	})
	if len(rows) != 2 || rows[0].RuleID != "unreachable-statement" || rows[0].StartLine != 8 || rows[1].RuleID != "unused-function" || rows[1].StartLine != 3 {
		t.Fatal(rows)
	}
}

func TestModules(t *testing.T) {
	rows := inspect(t, map[string]string{
		"package.json": `{"private":true,"dependencies":{"@org/ui":"1","used":"2","stale":"3","runner":"4","plugin":"5"},"scripts":{"build":"runner build"},"optionalDependencies":{"plugin":"5"}}`,
		"a.ts": `import {
			one as renamed
		} from './b.js'
		import '@org/ui/icon'
		require('used/subpath')
		// import 'stale'
		const text = "import 'stale'"
		`,
		"b.ts":         "export const one=1;\nexport function two(){}\nexport * from './sub'",
		"sub/index.ts": "import '../a'",
	})
	if len(rows) != 3 || rows[0].RuleID != "import-cycle" || !strings.Contains(rows[0].Message, "a.ts -> b.ts -> sub/index.ts -> a.ts") || rows[1].RuleID != "unused-export" || rows[1].StartLine != 2 || rows[2].RuleID != "unused-dependency" || !strings.Contains(rows[2].Message, "stale") {
		t.Fatal(rows)
	}
}

func TestConservativeRouting(t *testing.T) {
	rows := inspect(t, map[string]string{
		"package.json":        `{"private":true,"dependencies":{"lazy":"1","used":"2"}}`,
		"src/a.ts":            `import type {T} from './b'; import('lazy'); import * as stuff from './z'; require("used")`,
		"src/b.ts":            `import './a'; export type T = string`,
		"src/z.ts":            `export function available(){}; import('./a')`,
		"nested/package.json": `{"private":true,"dependencies":{"dynamic":"2"}}`,
		"nested/index.ts":     "require(pluginName)",
		"public/package.json": `{"dependencies":{"peer":"1"}}`,
		"public/entry.js":     "import {a} from './api'",
		"public/api.js":       "export const b=3",
	})
	if len(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestThresholds(t *testing.T) {
	var imports strings.Builder
	for i := range 25 {
		fmt.Fprintf(&imports, "import 'p%d';\n", i)
	}
	rows := inspect(t, map[string]string{"large.go": "package large\nfunc Big(){\n" + strings.Repeat("println()\n", 100) + "}", "large.ts": imports.String()})
	if len(rows) != 2 || rows[0].RuleID != "long-function" || rows[1].RuleID != "high-fan-out" {
		t.Fatal(rows)
	}
}

func TestPrivateHelperAndDependencyLocations(t *testing.T) {
	files := map[string]string{
		"package.json":       "{\n\"private\":true,\n\"dependencies\":{\n\"leftover\":\"1\"\n}}",
		"src/main.ts":        "import {type T} from './lib/value'\nexport {T}\nimport './next'",
		"src/lib/value.ts":   "import '../main'\nexport type T = number",
		"src/next.ts":        "export const x=1",
		"src/helpers/old.ts": "export const obsolete=1",
	}
	rows := inspect(t, files)
	if len(rows) != 2 || rows[0].RuleID != "unreferenced-module" || rows[0].RelativePath != "src/helpers/old.ts" || rows[1].StartLine != 4 {
		t.Fatal(rows)
	}
	files["src/main.ts"] += "\nimport.meta.glob('./helpers/*.ts')"
	if rows := inspect(t, files); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestCaseAndJSX(t *testing.T) {
	files := map[string]string{
		"package.json":  "{\"private\":true,\"dependencies\":{\"react\":\"1\"}}",
		"app.tsx":       "import { Button } from './ui/button.js'\nexport const view = <Button/>",
		"ui/Button.tsx": "export const Button = () => null",
	}
	rows := inspect(t, files)
	if len(rows) != 1 || rows[0].RuleID != "import-case-mismatch" || rows[0].StartLine != 1 || !strings.Contains(rows[0].Message, "ui/Button.tsx") {
		t.Fatal(rows)
	}
	files["app.tsx"] = "import { Button } from './ui/Button.js'\nexport const view = <Button/>"
	if rows := inspect(t, files); len(rows) != 0 {
		t.Fatal(rows)
	}
}

func TestTypeOnlyReexportsAndMixedImports(t *testing.T) {
	files := map[string]string{"a.ts": "export {type User} from './b'", "b.ts": "import './a';export type User = string; export const value=1"}
	if rows := inspect(t, files); len(rows) != 0 {
		t.Fatal(rows)
	}
	files["a.ts"] = "export {type User, value} from './b'"
	if rows := inspect(t, files); len(rows) != 1 || rows[0].RuleID != "import-cycle" {
		t.Fatal(rows)
	}
}

func TestGoBugPatterns(t *testing.T) {
	rows := inspect(t, map[string]string{"resource.go": "package app\nfunc Work(x int){\nx=x\nf,err:=Open()\ndefer f.Close()\nif err!=nil{return}\n}"})
	if len(rows) != 2 || rows[0].RuleID != "defer-before-error-check" || rows[0].StartLine != 5 || rows[1].RuleID != "self-assignment" || rows[1].StartLine != 3 {
		t.Fatal(rows)
	}
	good := "package app\nfunc Work(x int){\nx=x+1\nf,err:=Open()\nif err!=nil{return}\ndefer f.Close()\ng,e:=Open()\ndefer f.Close()\nif e!=nil{return}\n_=g\n}"
	if rows := inspect(t, map[string]string{"ok.go": good, "gen.go": "// Code generated by tool. DO NOT EDIT.\npackage app\nfunc F(x int){x=x}"}); len(rows) != 0 {
		t.Fatal(rows)
	}
}
