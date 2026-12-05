package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"bluntcode/internal/process"
)

const (
	syntheticToken  = "ghp_TESTTOKEN1234567890abcdef"
	fakeGitEnvVar   = "BLUNTCODE_GITX_FAKE_GIT"
	fakeGitObjectID = "0123456789abcdef0123456789abcdef01234567"
)

func init() {
	if os.Getenv(fakeGitEnvVar) == "" {
		return
	}
	fakeGitMain()
}

func fakeGitMain() {
	command := ""
	for _, arg := range os.Args[1:] {
		if arg == "ls-tree" || arg == "cat-file" {
			command = arg
			break
		}
	}
	switch command {
	case "ls-tree":
		fmt.Printf("100644 blob %s\tsecret.txt\x00", fakeGitObjectID)
		os.Exit(0)
	case "cat-file":
		fmt.Printf("%s blob 4\nabcd\n", fakeGitObjectID)
		fmt.Fprintf(os.Stderr, "fatal: authentication failed\nAuthorization: Bearer %s\n", syntheticToken)
		os.Exit(128)
	default:
		fmt.Fprintf(os.Stderr, "unexpected fake git invocation: %v\n", os.Args[1:])
		os.Exit(2)
	}
}

func installFakeGit(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	fakePath := filepath.Join(dir, name)
	source, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.OpenFile(fakePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		_ = source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeSourceErr := source.Close()
	closeTargetErr := target.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeSourceErr != nil {
		t.Fatal(closeSourceErr)
	}
	if closeTargetErr != nil {
		t.Fatal(closeTargetErr)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(fakePath, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeGitEnvVar, "1")
}

func TestGitExitErrorRedactsProcessOutput(t *testing.T) {
	cases := []struct {
		name       string
		result     process.Result
		want       string
		omitDetail bool
	}{
		{
			name: "stderr",
			result: process.Result{
				ExitCode: 128,
				Stderr:   []byte("fatal: authentication failed for " + syntheticToken),
			},
			want: "fatal: authentication failed for ***",
		},
		{
			name: "stdout fallback",
			result: process.Result{
				ExitCode: 128,
				Stdout:   []byte("remote: Authorization: Bearer " + syntheticToken),
			},
			want: "remote: Authorization: Bearer ***",
		},
		{
			name: "truncated output omitted",
			result: process.Result{
				ExitCode:  128,
				Stderr:    []byte("fatal: authentication failed for " + syntheticToken),
				Truncated: true,
			},
			want:       "raw output omitted",
			omitDetail: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := gitExitError([]string{"rev-parse"}, tc.result)
			if err == nil {
				t.Fatal("gitExitError returned nil")
			}
			text := err.Error()
			if strings.Contains(text, syntheticToken) {
				t.Fatalf("synthetic token survived in %q", text)
			}
			if !strings.Contains(text, tc.want) {
				t.Fatalf("error = %q, want substring %q", text, tc.want)
			}
			if tc.omitDetail && strings.Contains(text, "authentication failed") {
				t.Fatalf("truncated process detail survived in %q", text)
			}
		})
	}
}

func TestMergeBaseRedactsGitPlumbingError(t *testing.T) {
	repo := initRepo(t)
	writeWorktreeFile(t, repo, "file.txt", "base\n")
	base := commitWorktree(t, repo, "base")
	_, err := MergeBase(context.Background(), repo, base, syntheticToken)
	if err == nil {
		t.Fatal("MergeBase with an invalid head returned nil error")
	}
	text := err.Error()
	if strings.Contains(text, syntheticToken) {
		t.Fatalf("synthetic token survived in plumbing error %q", text)
	}
	if !strings.Contains(text, "git merge-base") || !strings.Contains(text, "***") {
		t.Fatalf("plumbing error lost context or redaction: %q", text)
	}
}

func TestHunksRedactsUserControlledPath(t *testing.T) {
	baseDir := t.TempDir()
	headDir := t.TempDir()
	relPath := "dir/" + syntheticToken
	_, err := Hunks(context.Background(), baseDir, headDir, []FilePair{{HeadPath: relPath}})
	if err == nil {
		t.Fatal("Hunks with a missing materialized input returned nil error")
	}
	text := err.Error()
	if strings.Contains(text, syntheticToken) {
		t.Fatalf("synthetic token survived in path error %q", text)
	}
	if !strings.Contains(text, "materialized input") || !strings.Contains(text, "***") {
		t.Fatalf("path error lost context or redaction: %q", text)
	}
}

func TestDeleteRefsRedactsUserControlledRef(t *testing.T) {
	err := DeleteRefs(context.Background(), t.TempDir(), syntheticToken)
	if err == nil {
		t.Fatal("DeleteRefs with a non-refs input returned nil error")
	}
	text := err.Error()
	if strings.Contains(text, syntheticToken) {
		t.Fatalf("synthetic token survived in ref error %q", text)
	}
	if !strings.Contains(text, "must start with refs/") || !strings.Contains(text, "***") {
		t.Fatalf("ref error lost context or redaction: %q", text)
	}
}

func TestMaterializeRedactsCatFileProcessDiagnostic(t *testing.T) {
	installFakeGit(t)
	source := strings.Repeat("0", 40)
	_, err := Materialize(context.Background(), t.TempDir(), source, []string{"secret.txt"}, newDest(t), MaterializeOptions{})
	if err == nil {
		t.Fatal("Materialize with failing cat-file returned nil error")
	}
	text := err.Error()
	if strings.Contains(text, syntheticToken) {
		t.Fatalf("synthetic token survived in cat-file error %q", text)
	}
	if !strings.Contains(text, "git cat-file") || !strings.Contains(text, "Authorization: Bearer ***") {
		t.Fatalf("cat-file error lost context or redaction: %q", text)
	}
}

func TestPublicDiagnosticPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RevParse(ctx, t.TempDir(), "HEAD")
	if err == nil {
		t.Fatal("RevParse with a canceled context returned nil error")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("RevParse error = %v, want errors.Is(context.Canceled)", err)
	}
}
