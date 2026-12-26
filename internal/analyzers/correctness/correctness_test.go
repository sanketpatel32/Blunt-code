package correctness

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
)

func TestJSONScopes(t *testing.T) {
	input := []byte(`{
  "key": [
    {"key": 1e9999},
    {"key": "key"}
  ],
  "k\u0065y" : 3
}`)
	rows := checkFile("config.json", input, false)
	if len(rows) != 1 || rows[0].StartLine != 6 || rows[0].StartColumn != 3 || rows[0].Metadata["first_line"] != 2 {
		t.Fatalf("wrong duplicate location: %+v", rows)
	}
	for _, data := range []string{`[{"a":0},{"a":1}]`, `{"a":1,"A":2}`, `{"a":{"a":"a"}}`, `{"a":1,"a":2,}`, `{"x":"\\\"","x:y":2}`} {
		if got := checkFile("tsconfig.json", []byte(data), false); len(got) != 0 {
			t.Errorf("false positive for %q: %+v", data, got)
		}
	}
	for _, name := range []string{"package.json", "composer.json"} {
		got := checkFile(name, []byte("{\n  \"broken\":,\n}"), false)
		if len(got) != 1 || got[0].RuleID != "invalid-manifest" || got[0].StartLine != 2 {
			t.Errorf("invalid %s: %+v", name, got)
		}
	}
}

func TestYAMLMappingScopes(t *testing.T) {
	input := []byte("jobs:\n  - sample: hidden\n    'sample': second\n  - sample: yes\n---\nsample: value\n")
	rows := checkFile("ci.YML", input, false)
	if len(rows) != 1 || rows[0].RuleID != "duplicate-yaml-key" || rows[0].StartLine != 3 ||
		rows[0].StartColumn != 5 || rows[0].Metadata["first_line"] != 2 {
		t.Fatalf("wrong duplicate location: %+v", rows)
	}
	if strings.Contains(rows[0].Message, "sample") || strings.Contains(rows[0].Message, "hidden") {
		t.Fatal("reported a key or value")
	}
	for _, src := range []string{
		"defaults: &d {color: blue}\nuser: {<<: *d, color: red}",
		"first: &a [*a]\nnext: *a",
		"first: {key: x}\nsecond: {key: y}",
		"one: 1\n---\none: 2",
		"1: number\n'1': string",
		"{{ if .Values.x }}\nkey: x\nkey: y",
	} {
		if got := checkFile("app.yaml", []byte(src), false); len(got) > 0 {
			t.Errorf("false positive for %q", src)
		}
	}
	if len(checkFile("x.yaml", []byte(strings.Repeat("key: a\n", maxPerFile+4)), false)) != maxPerFile+1 {
		t.Fatal("should bound findings and signal incomplete coverage")
	}
}

func TestManifestShape(t *testing.T) {
	for _, name := range []string{"package.json", "composer.json"} {
		for _, body := range []string{"[]", "null", "false", "\"value\"", "1"} {
			got := checkFile(name, []byte("\r\n  "+body), false)
			if len(got) != 1 || got[0].RuleID != "manifest-not-object" || got[0].StartLine != 2 {
				t.Errorf("missed %s root in %s", body, name)
			}
		}
	}
	if len(checkFile("data.json", []byte("[]"), false)) != 0 || len(checkFile("package.json", []byte(" {}"), false)) != 0 {
		t.Error("unexpected manifest shape finding")
	}
}

func TestConflictNeedsCompleteBlock(t *testing.T) {
	const block = "<<<<<<< HEAD\r\nours\r\n||||||| base\r\nold\r\n=======\r\ntheirs\r\n>>>>>>> branch\r\n"
	rows := checkFile("app.go", []byte(block+block), false)
	if len(rows) != 2 || rows[0].StartLine != 1 || rows[0].EndLine != 7 || rows[1].StartLine != 8 {
		t.Fatalf("locations: %+v", rows)
	}
	for _, data := range []string{"=======\n>>>>>>> x", "<<<<<<< start\n=======", "<<<<<<< a\n>>>>>>> b", "x <<<<<<< HEAD\n=======\n>>>>>>> x"} {
		if len(checkFile("notes.txt", []byte(data), false)) != 0 {
			t.Errorf("false positive for %q", data)
		}
	}
	data := []byte("// bluntcode:ignore merge-conflict\n" + block)
	if len(checkFile("file.js", data, false)) != 0 || len(checkFile("file.js", data, true)) != 1 {
		t.Error("unexpected inline suppression behavior")
	}
}

func TestAdapterSelectionAndLimits(t *testing.T) {
	root := t.TempDir()
	save := func(dir, name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	const sample = `{"private-name":"private-value","private-name":2}`
	files := []string{save(root, "settings.json", sample), save(t.TempDir(), "outside.json", sample), save(root, "big.js", strings.Repeat("x", MaxBytes+1)), save(root, "binary.py", "\x00")}
	a := Adapter{}
	ctx := t.Context()
	plan, err := a.Plan(ctx, analyzers.ScanRequest{WorkspaceRoot: root, Files: files})
	if err != nil {
		t.Fatal(err)
	}
	result, err := a.Run(ctx, plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.UnevaluatedPaths) != 1 || len(result.Warnings) != 1 || len(result.IgnoredPaths) != 1 || bytes.Contains(result.Stdout, []byte("private-")) {
		t.Fatalf("incorrect coverage or disclosure: %s", result.Stdout)
	}
	rows, _, err := a.Normalize(ctx, result)
	if err != nil || len(rows) != 1 || rows[0].RelativePath != "settings.json" || rows[0].Fingerprint == "" {
		t.Fatalf("rows: %+v, err: %v", rows, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := a.Run(cancelled, plan, nil); err != context.Canceled {
		t.Errorf("want cancellation, got %v", err)
	}
}
