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
	if !ok || uv.Version != "0.14.0" || uv.ArchiveType != "zip" || len(uv.SHA256) != 64 {
		t.Fatalf("unexpected uv artifact: %#v", uv)
	}
	semgrep, ok := manifest.Find("semgrep", "windows-amd64")
	if !ok || semgrep.Version != "1.190.0" || len(semgrep.SHA256) != 64 || semgrep.InstallKind != "uv_tool" || semgrep.Package != "semgrep==1.190.0" {
		t.Fatalf("unexpected Semgrep artifact: %#v", semgrep)
	}
}

func TestDefaultManifestLinuxToolCoverage(t *testing.T) {
	manifest, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]struct {
		version     string
		archiveType string
		executable  string
	}{
		"ruff":             {"0.17.8", "tar.gz", "ruff-x86_64-unknown-linux-gnu/ruff"},
		"biome":            {"2.6.12", "binary", "biome"},
		"gitleaks-secrets": {"8.30.1", "tar.gz", "gitleaks"},
		"osv-dependencies": {"2.8.1", "binary", "osv-scanner"},
		"uv":               {"0.14.0", "tar.gz", "uv-x86_64-unknown-linux-gnu/uv"},
		"semgrep":          {"1.190.0", "wheel", "semgrep"},
	}
	for id, want := range expected {
		artifact, ok := manifest.Find(id, "linux-amd64")
		if !ok {
			t.Errorf("%s has no linux-amd64 artifact", id)
			continue
		}
		if artifact.Version != want.version || artifact.ArchiveType != want.archiveType || artifact.Executable != want.executable || len(artifact.SHA256) != 64 {
			t.Errorf("%s linux artifact = %#v, want version %s type %s executable %s with pinned sha256", id, artifact, want.version, want.archiveType, want.executable)
		}
	}
	for _, id := range []string{"container-trivy", "iac-checkov", "sonarqube-server", "sonar-scanner", "java"} {
		if artifact, ok := manifest.Find(id, "linux-amd64"); ok {
			t.Errorf("%s unexpectedly has linux-amd64 artifact %#v", id, artifact)
		}
	}
}

func TestRetiredServerNotAvailable(t *testing.T) {
	manifest, err := DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"sonarqube", "sonarqube-server", "sonar-scanner", "java"} {
		if manifest.Knows(id) {
			t.Fatalf("unexpected managed artifact %q", id)
		}
	}
	service := NewService(t.TempDir(), manifest, true)
	for _, s := range service.All() {
		if s.ID == "sonarqube" {
			t.Fatal("retired server listed")
		}
	}
	if err := service.Ensure(t.Context(), "sonarqube"); err == nil {
		t.Fatal("retired server install accepted")
	}
}
