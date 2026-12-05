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
	"time"

	"bluntcode/internal/process"
)

const (
	syntheticToken      = "ghp_TESTTOKEN1234567890abcdef"
	fakeGitEnvVar       = "BLUNTCODE_GITX_FAKE_GIT"
	fakeGitModeEnvVar   = "BLUNTCODE_GITX_FAKE_GIT_MODE"
	fakeGitMarkerEnvVar = "BLUNTCODE_GITX_FAKE_GIT_MARKER"
	fakeGitObjectID     = "0123456789abcdef0123456789abcdef01234567"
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
		switch os.Getenv(fakeGitModeEnvVar) {
		case "success":
			fmt.Printf("%s blob 4\nabcd\n", fakeGitObjectID)
			os.Exit(0)
		case "malformed-header":
			fmt.Print("not-a-cat-file-header\n")
			os.Exit(0)
		case "truncated-blob":
			fmt.Printf("%s blob 4\nab", fakeGitObjectID)
			os.Exit(0)
		case "early-auth-failure":
			fmt.Fprintf(os.Stderr, "fatal: authentication failed\nAuthorization: Bearer %s\n", syntheticToken)
			os.Exit(128)
		case "hang":
			if marker := os.Getenv(fakeGitMarkerEnvVar); marker != "" {
				_ = os.WriteFile(marker, []byte("started\n"), 0o600)
			}
			time.Sleep(time.Minute)
			os.Exit(0)
		default:
			fmt.Printf("%s blob 4\nabcd\n", fakeGitObjectID)
			fmt.Fprintf(os.Stderr, "fatal: authentication failed\nAuthorization: Bearer %s\n", syntheticToken)
			os.Exit(128)
		}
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

func fakeCatFileMaterializeError(t *testing.T) error {
	t.Helper()
	source := strings.Repeat("0", 40)
	_, err := Materialize(context.Background(), t.TempDir(), source, []string{"secret.txt"}, newDest(t), MaterializeOptions{})
	if err == nil {
		t.Fatal("Materialize with fake cat-file failure returned nil error")
	}
	return err
}

func assertNotCallerCancellation(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, context.Canceled) {
		t.Fatalf("error was misclassified as caller cancellation: %v", err)
	}
}

func waitForFakeGitMarker(t *testing.T, marker string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("fake cat-file did not write start marker %s", marker)
}

func TestCatFileFailureClassification(t *testing.T) {
	installFakeGit(t)

	t.Run("malformed stream keeps protocol error", func(t *testing.T) {
		t.Setenv(fakeGitModeEnvVar, "malformed-header")
		err := fakeCatFileMaterializeError(t)
		assertNotCallerCancellation(t, err)
		if !strings.Contains(err.Error(), "unexpected cat-file header") {
			t.Fatalf("error = %q, want malformed cat-file protocol detail", err)
		}
	})

	t.Run("truncated blob keeps stream error", func(t *testing.T) {
		t.Setenv(fakeGitModeEnvVar, "truncated-blob")
		err := fakeCatFileMaterializeError(t)
		assertNotCallerCancellation(t, err)
		if !strings.Contains(err.Error(), "write secret.txt") {
			t.Fatalf("error = %q, want truncated blob write detail", err)
		}
	})

	t.Run("output write failure keeps filesystem error", func(t *testing.T) {
		t.Setenv(fakeGitModeEnvVar, "success")
		dest := t.TempDir()
		if err := os.WriteFile(filepath.Join(dest, "secret.txt"), []byte("already here\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var result MaterializeResult
		err := writeCatFileBatch(context.Background(), t.TempDir(), dest, []listedEntry{{Mode: "100644", OID: fakeGitObjectID, Path: "secret.txt"}}, &result)
		if err == nil {
			t.Fatal("writeCatFileBatch with an existing output returned nil error")
		}
		assertNotCallerCancellation(t, err)
		if !strings.Contains(err.Error(), "create secret.txt") {
			t.Fatalf("error = %q, want filesystem create detail", err)
		}
	})

	t.Run("early process failure uses scrubbed stderr", func(t *testing.T) {
		t.Setenv(fakeGitModeEnvVar, "early-auth-failure")
		err := fakeCatFileMaterializeError(t)
		assertNotCallerCancellation(t, err)
		text := err.Error()
		if strings.Contains(text, syntheticToken) {
			t.Fatalf("synthetic token survived in early cat-file error %q", text)
		}
		if strings.Contains(text, "read cat-file header") {
			t.Fatalf("early process failure was reported as a stream symptom: %q", text)
		}
		if !strings.Contains(text, "fatal: authentication failed") || !strings.Contains(text, "Authorization: Bearer ***") {
			t.Fatalf("early process error lost actionable scrubbed stderr: %q", text)
		}
	})

	t.Run("caller cancellation wins", func(t *testing.T) {
		t.Setenv(fakeGitModeEnvVar, "hang")
		marker := filepath.Join(t.TempDir(), "cat-file-started")
		t.Setenv(fakeGitMarkerEnvVar, marker)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		repo := t.TempDir()
		dest := newDest(t)
		errCh := make(chan error, 1)
		go func() {
			source := strings.Repeat("0", 40)
			_, err := Materialize(ctx, repo, source, []string{"secret.txt"}, dest, MaterializeOptions{})
			errCh <- err
		}()
		waitForFakeGitMarker(t, marker)
		cancel()
		select {
		case err := <-errCh:
			if err == nil {
				t.Fatal("Materialize with a canceled context returned nil error")
			}
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want errors.Is(context.Canceled)", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("canceled cat-file did not finish promptly")
		}
	})
}

func TestCatFileProcessErrorOmitsTruncatedDiagnostic(t *testing.T) {
	stderr := process.NewCappedBuffer(4)
	_, _ = stderr.Write([]byte("fatal" + syntheticToken))
	err := catFileProcessError(errors.New("exit status 128"), stderr)
	text := err.Error()
	if strings.Contains(text, syntheticToken) || strings.Contains(text, "fatal") {
		t.Fatalf("truncated diagnostic leaked raw output: %q", text)
	}
	if !strings.Contains(text, "raw output omitted") {
		t.Fatalf("truncated diagnostic omission notice missing: %q", text)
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
