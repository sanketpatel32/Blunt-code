package duplication

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
)

func TestDuplicateLocationsAndCoverage(t *testing.T) {
	root := t.TempDir()
	var block string
	for i := range 16 {
		block += fmt.Sprintf("record(private_value_%d)\n", i)
	}
	save := func(name, text string) string {
		path := filepath.Join(root, name)
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := save("first.ts", block)
	b := save("second.ts", "// header\n  "+strings.ReplaceAll(block, "\n", "\r\n  "))
	ignored := save("ignore.txt", block)
	binary := save("binary.js", "\x00"+block)
	missing := filepath.Join(root, "gone.ts")
	adapter := Adapter{}
	plan, err := adapter.Plan(t.Context(), analyzers.ScanRequest{WorkspaceRoot: root, Files: []string{b, a, b, ignored, binary, missing}})
	if err != nil || len(plan.Commands) != 0 {
		t.Fatalf("plan %v: %v", plan, err)
	}
	result, err := adapter.Run(t.Context(), plan, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.IgnoredPaths) != 1 || result.IgnoredPaths[0] != binary || len(result.UnevaluatedPaths) != 1 || result.UnevaluatedPaths[0] != missing || len(result.Warnings) == 0 {
		t.Fatal("incorrect file coverage")
	}
	if strings.Contains(string(result.Stdout), "private_value") {
		t.Fatal("source in diagnostic")
	}
	rows, _, err := adapter.Normalize(t.Context(), result)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	row := rows[0]
	if row.Metadata["first_file"] != "first.ts" || row.Metadata["first_line"] != float64(1) || row.RelativePath != "second.ts" || row.StartLine != 2 || row.EndLine != 17 || !strings.Contains(row.Message, "first.ts:1") {
		t.Fatalf("copy: %+v", row)
	}
	if err := analyzers.ValidateFinding(row); err != nil || row.Fingerprint == "" {
		t.Fatalf("%+v: %v", row, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := adapter.Run(ctx, plan, nil); err != context.Canceled {
		t.Fatalf("cancel: %v", err)
	}
}

func TestSameFileAndNoise(t *testing.T) {
	var block string
	for i := range blockLines {
		block += fmt.Sprintf("total += price%d\n", i)
	}
	for _, tc := range []struct {
		text string
		want int
	}{
		{block + block, 1},
		{block + strings.Replace(block, "price4", "price40", 1), 0},
		{strings.Repeat("// short comment\n", 30), 0},
		{strings.Repeat("count++\n", 15), 0},
	} {
		idx := index{seen: make(map[[16]byte]location)}
		if !idx.scan(t.Context(), []string{"a.js"}, 0, []byte(tc.text)) || len(idx.findings) != tc.want {
			t.Fatalf("got %v, want %d findings", idx.findings, tc.want)
		}
	}
}
