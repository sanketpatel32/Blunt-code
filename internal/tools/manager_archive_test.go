package tools

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestZIPInstallPreservesPinnedArchiveLayout(t *testing.T) {
	payload := archiveBytes(t, map[string]string{
		"sonarqube-26/bin/windows-x86-64/StartSonar.bat": "start",
		"sonarqube-26/lib/app.jar":                       "jar",
	})
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	artifact := Artifact{ToolID: "sonarqube-server", Version: "26", Platform: platform(), SourceURL: server.URL, SHA256: hex.EncodeToString(sum[:]), ArchiveType: "zip", Executable: "sonarqube-26/bin/windows-x86-64/StartSonar.bat"}
	manager := Manager{Root: t.TempDir()}
	if err := manager.InstallExecutable(context.Background(), artifact); err != nil {
		t.Fatal(err)
	}
	if !manager.IsReady(artifact) {
		t.Fatal("expected pinned nested executable after archive install")
	}
	if _, err := os.Stat(filepath.Join(manager.Root, artifact.ToolID, artifact.Version, "sonarqube-26", "lib", "app.jar")); err != nil {
		t.Fatalf("expected complete server archive extraction: %v", err)
	}
}

func TestZIPInstallRejectsTraversalBeforeWriting(t *testing.T) {
	payload := archiveBytes(t, map[string]string{"../outside.txt": "bad", "tool.exe": "tool"})
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	root := t.TempDir()
	artifact := Artifact{ToolID: "tool", Version: "1", Platform: platform(), SourceURL: server.URL, SHA256: hex.EncodeToString(sum[:]), ArchiveType: "zip", Executable: "tool.exe"}
	err := (Manager{Root: root}).InstallExecutable(context.Background(), artifact)
	if err == nil || !strings.Contains(err.Error(), "unsafe archive path") {
		t.Fatalf("expected traversal rejection, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "outside.txt")); !os.IsNotExist(err) {
		t.Fatal("archive traversal wrote outside its private staging directory")
	}
}

func TestTarGzInstallPreservesPinnedLayoutBytesAndModes(t *testing.T) {
	payload := tarGzBytes(t, []tarFixtureEntry{
		{name: "tool-1/bin/tool", body: "tool-bytes", mode: 0o755},
		{name: "tool-1/share/readme.txt", body: "readme", mode: 0o644},
	})
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	artifact := Artifact{ToolID: "tool", Version: "1", Platform: platform(), SourceURL: server.URL, SHA256: hex.EncodeToString(sum[:]), ArchiveType: "tar.gz", Executable: "tool-1/bin/tool"}
	manager := Manager{Root: t.TempDir()}
	if err := manager.InstallExecutable(context.Background(), artifact); err != nil {
		t.Fatal(err)
	}
	executable := manager.Executable(artifact)
	got, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "tool-bytes" {
		t.Fatalf("executable bytes = %q, want exact archive bytes", got)
	}
	dataPath := filepath.Join(manager.Root, artifact.ToolID, artifact.Version, "tool-1", "share", "readme.txt")
	data, err := os.ReadFile(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "readme" {
		t.Fatalf("data bytes = %q, want exact archive bytes", data)
	}
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{executable: 0o755, dataPath: 0o644} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Fatalf("%s mode = %o, want %o", path, got, want)
			}
		}
	}
}

func TestTarGzInstallRejectsUnsafeEntriesBeforeWriting(t *testing.T) {
	tests := []struct {
		name  string
		entry tarFixtureEntry
	}{
		{name: "traversal", entry: tarFixtureEntry{name: "../outside.txt", body: "bad", mode: 0o644}},
		{name: "absolute", entry: tarFixtureEntry{name: "/tmp/outside.txt", body: "bad", mode: 0o644}},
		{name: "symlink", entry: tarFixtureEntry{name: "linked", typeflag: tar.TypeSymlink, linkname: "target", mode: 0o777}},
		{name: "hardlink", entry: tarFixtureEntry{name: "hard", typeflag: tar.TypeLink, linkname: "target", mode: 0o777}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			payload := tarGzBytes(t, []tarFixtureEntry{tc.entry})
			sum := sha256.Sum256(payload)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
			defer server.Close()
			root := t.TempDir()
			artifact := Artifact{ToolID: "tool", Version: "1", Platform: platform(), SourceURL: server.URL, SHA256: hex.EncodeToString(sum[:]), ArchiveType: "tar.gz", Executable: "tool"}
			err := (Manager{Root: root}).InstallExecutable(context.Background(), artifact)
			if err == nil || !strings.Contains(err.Error(), "unsafe archive") {
				t.Fatalf("expected unsafe archive rejection, got %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "outside.txt")); !os.IsNotExist(err) {
				t.Fatal("archive entry wrote outside its private staging directory")
			}
		})
	}
}

func TestRawBinaryInstallWritesExactBytesWithOwnerExecutableMode(t *testing.T) {
	payload := []byte("ELF raw tool bytes")
	sum := sha256.Sum256(payload)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(payload) }))
	defer server.Close()
	artifact := Artifact{ToolID: "raw-tool", Version: "1", Platform: platform(), SourceURL: server.URL, SHA256: hex.EncodeToString(sum[:]), ArchiveType: "binary", Executable: "raw-tool"}
	manager := Manager{Root: t.TempDir()}
	if err := manager.InstallExecutable(context.Background(), artifact); err != nil {
		t.Fatal(err)
	}
	executable := manager.Executable(artifact)
	got, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("raw executable bytes differ: got %x want %x", got, payload)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(executable)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != 0o700 {
			t.Fatalf("raw executable mode = %o, want 700", got)
		}
	}
}

func TestCopyReaderStopsAtExtractionLimit(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "payload")
	n, err := copyReader(dest, bytes.NewReader(bytes.Repeat([]byte("x"), 32)), 0o600, 5)
	if !errors.Is(err, errArchiveExtractionLimit) {
		t.Fatalf("copyReader error = %v, want extraction limit", err)
	}
	if n != 5 {
		t.Fatalf("copyReader wrote %d bytes, want limit", n)
	}
	info, statErr := os.Stat(dest)
	if statErr != nil {
		t.Fatal(statErr)
	}
	if info.Size() != 5 {
		t.Fatalf("copyReader left %d bytes, want limit", info.Size())
	}
}

type tarFixtureEntry struct {
	name     string
	body     string
	mode     int64
	typeflag byte
	linkname string
}

func tarGzBytes(t *testing.T, entries []tarFixtureEntry) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	for _, entry := range entries {
		typeflag := entry.typeflag
		if typeflag == 0 {
			typeflag = tar.TypeReg
		}
		size := int64(len(entry.body))
		if typeflag != tar.TypeReg && typeflag != tar.TypeRegA {
			size = 0
		}
		if err := tw.WriteHeader(&tar.Header{Name: entry.name, Mode: entry.mode, Typeflag: typeflag, Linkname: entry.linkname, Size: size}); err != nil {
			t.Fatal(err)
		}
		if size > 0 {
			if _, err := tw.Write([]byte(entry.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func archiveBytes(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for name, body := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
