package tools

import (
	"strings"
	"testing"
)

func TestArtifactAcceptsRawBinaryAndTarGz(t *testing.T) {
	for _, archiveType := range []string{"binary", "tar.gz"} {
		a := Artifact{ToolID: "x", Version: "1.0.0", Platform: "linux-amd64", SourceURL: "https://example.com/x", SHA256: strings.Repeat("0", 64), ArchiveType: archiveType, Executable: "x"}
		if err := a.Validate(); err != nil {
			t.Fatalf("%s artifact validation: %v", archiveType, err)
		}
	}
}

func TestArtifactRejectsLatestAndMissingChecksum(t *testing.T) {
	a := Artifact{ToolID: "x", Version: "latest", Platform: "windows-amd64", SourceURL: "https://example.com/x", Executable: "x.exe"}
	if a.Validate() == nil {
		t.Fatal("latest manifest entry must be rejected")
	}
}

func TestDefaultManifestPinsManagedUVAndSemgrep(t *testing.T) {
	manifest, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	uv, ok := manifest.Find("uv", "windows-amd64")
	if !ok || uv.Version != "0.11.16" || uv.ArchiveType != "zip" || len(uv.SHA256) != 64 {
		t.Fatalf("unexpected uv artifact: %#v", uv)
	}
	semgrep, ok := manifest.Find("semgrep", "windows-amd64")
	if !ok || semgrep.Version != "1.172.0" || len(semgrep.SHA256) != 64 || semgrep.InstallKind != "uv_tool" || semgrep.Package != "semgrep==1.172.0" {
		t.Fatalf("unexpected Semgrep artifact: %#v", semgrep)
	}
}
