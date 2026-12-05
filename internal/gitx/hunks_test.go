package gitx

import (
	"context"
	"testing"
)

func materializePair(t *testing.T, repo, base, head string, pair FilePair) (string, string) {
	t.Helper()
	baseDest := newDest(t)
	headDest := newDest(t)
	if pair.BasePath != "" {
		result, err := Materialize(context.Background(), repo, base, []string{pair.BasePath}, baseDest, MaterializeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Uncovered) != 0 {
			t.Fatalf("base materialization uncovered %+v", result.Uncovered)
		}
	}
	if pair.HeadPath != "" {
		result, err := Materialize(context.Background(), repo, head, []string{pair.HeadPath}, headDest, MaterializeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Uncovered) != 0 {
			t.Fatalf("head materialization uncovered %+v", result.Uncovered)
		}
	}
	return baseDest, headDest
}

func oneFileHunks(t *testing.T, baseDir, headDir string, pair FilePair) FileHunks {
	t.Helper()
	got, err := Hunks(context.Background(), baseDir, headDir, []FilePair{pair})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("Hunks returned %d entries, want one", len(got))
	}
	return got[0]
}

func TestHunksDeleteOnlyHunkAnchorsTouchedLine(t *testing.T) {
	repo := initRepo(t)
	pair := FilePair{BasePath: "file.txt", HeadPath: "file.txt"}
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "file.txt", Content: "one\ntwo\nthree\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "file.txt", Content: "one\nthree\n"}}, "head", base)
	baseDest, headDest := materializePair(t, repo, base, head, pair)
	got := oneFileHunks(t, baseDest, headDest, pair)
	if got.FullyTouched || len(got.Hunks) != 1 {
		t.Fatalf("hunks = %+v, want one parsed hunk", got)
	}
	hunk := got.Hunks[0]
	if hunk.BaseStart != 2 || hunk.BaseCount != 1 || hunk.HeadStart != 1 || hunk.HeadCount != 0 {
		t.Fatalf("hunk = %+v, want -2 +1,0", hunk)
	}
	if !got.Intersects(1, 1) {
		t.Fatal("delete-only hunk must anchor line max(1,1) as touched")
	}
	if got.Intersects(2, 2) {
		t.Fatal("delete-only anchor must not touch the following head line")
	}
}

func TestHunksBinaryBytesAreMaterializedExactly(t *testing.T) {
	repo := initRepo(t)
	pair := FilePair{BasePath: "binary.dat", HeadPath: "binary.dat"}
	baseBytes := "a\x00b\x00c\n"
	headBytes := "a\x00z\x00c\n"
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "binary.dat", Content: baseBytes}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "binary.dat", Content: headBytes}}, "head", base)
	baseDest, headDest := materializePair(t, repo, base, head, pair)
	if got := readDestFile(t, baseDest, "binary.dat"); got != baseBytes {
		t.Fatalf("base bytes changed: %q", got)
	}
	if got := readDestFile(t, headDest, "binary.dat"); got != headBytes {
		t.Fatalf("head bytes changed: %q", got)
	}
	got := oneFileHunks(t, baseDest, headDest, pair)
	if got.FullyTouched || len(got.Hunks) == 0 || !got.Intersects(1, 1) {
		t.Fatalf("binary hunks = %+v, want parsed touched line", got)
	}
}

func TestHunksCRLFBytesAreNotNormalized(t *testing.T) {
	repo := initRepo(t)
	pair := FilePair{BasePath: "lines.txt", HeadPath: "lines.txt"}
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "lines.txt", Content: "a\nb\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "lines.txt", Content: "a\r\nb\r\n"}}, "head", base)
	baseDest, headDest := materializePair(t, repo, base, head, pair)
	if got := readDestFile(t, headDest, "lines.txt"); got != "a\r\nb\r\n" {
		t.Fatalf("CRLF bytes were rewritten: %q", got)
	}
	got := oneFileHunks(t, baseDest, headDest, pair)
	if len(got.Hunks) == 0 || !got.Intersects(1, 2) {
		t.Fatalf("CRLF hunks = %+v, want lines 1-2 touched", got)
	}
}

func TestHunksDiffAttributeDoesNotSuppressTextDiff(t *testing.T) {
	repo := initRepo(t)
	pair := FilePair{BasePath: "data.dat", HeadPath: "data.dat"}
	baseEntries := []testIndexEntry{
		{Path: ".gitattributes", Content: "data.dat -diff\n"},
		{Path: "data.dat", Content: "before\n"},
	}
	headEntries := []testIndexEntry{
		{Path: ".gitattributes", Content: "data.dat -diff\n"},
		{Path: "data.dat", Content: "after\n"},
	}
	base := commitIndexEntries(t, repo, baseEntries, "base")
	head := commitIndexEntries(t, repo, headEntries, "head", base)
	baseDest := newDest(t)
	headDest := newDest(t)
	for _, side := range []struct {
		source string
		dest   string
	}{
		{base, baseDest},
		{head, headDest},
	} {
		result, err := Materialize(context.Background(), repo, side.source, []string{".gitattributes", "data.dat"}, side.dest, MaterializeOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Uncovered) != 0 {
			t.Fatalf("materialization uncovered %+v", result.Uncovered)
		}
	}
	got := oneFileHunks(t, baseDest, headDest, pair)
	if got.FullyTouched || len(got.Hunks) == 0 || !got.Intersects(1, 1) {
		t.Fatalf("-diff attribute suppressed hunk evidence: %+v", got)
	}
}

func TestHunksAddedAndDeletedFiles(t *testing.T) {
	repo := initRepo(t)
	base := commitIndexEntries(t, repo, []testIndexEntry{{Path: "deleted.txt", Content: "one\ntwo\n"}}, "base")
	head := commitIndexEntries(t, repo, []testIndexEntry{{Path: "added.txt", Content: "new\nlines\n"}}, "head", base)

	addedPair := FilePair{HeadPath: "added.txt"}
	baseDest, headDest := materializePair(t, repo, base, head, addedPair)
	added := oneFileHunks(t, baseDest, headDest, addedPair)
	if len(added.Hunks) == 0 || !added.Intersects(1, 2) {
		t.Fatalf("added hunks = %+v, want both lines touched", added)
	}

	deletedPair := FilePair{BasePath: "deleted.txt"}
	baseDest, headDest = materializePair(t, repo, base, head, deletedPair)
	deleted := oneFileHunks(t, baseDest, headDest, deletedPair)
	if len(deleted.Hunks) == 0 || !deleted.Intersects(1, 1) {
		t.Fatalf("deleted hunks = %+v, want deletion anchor touched", deleted)
	}
}

func TestParseHunkHeadersNoParseableHunks(t *testing.T) {
	if got := parseHunkHeaders([]byte("not a parseable diff")); len(got) != 0 {
		t.Fatalf("parseHunkHeaders = %+v, want none", got)
	}
	fully := FileHunks{FullyTouched: true}
	if !fully.Intersects(1000, 1005) {
		t.Fatal("FullyTouched must intersect every line range")
	}
}
