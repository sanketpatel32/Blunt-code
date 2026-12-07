package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bluntcode/internal/analyzers"
	"bluntcode/internal/analyzers/sonarqube"
	"bluntcode/internal/config"
	"bluntcode/internal/core"
	"bluntcode/internal/database"
	"bluntcode/internal/events"
	"bluntcode/internal/scans"
	"bluntcode/internal/tools"
)

func bootstrapManifestArtifact(id, version, platform, executable, installKind string) tools.Artifact {
	archiveType := "zip"
	packagePin := ""
	if installKind == "uv_tool" {
		archiveType = "wheel"
		packagePin = id + "==" + version
	}
	return tools.Artifact{
		ToolID:      id,
		Version:     version,
		Platform:    platform,
		SourceURL:   "https://example.test/" + id,
		SHA256:      strings.Repeat("0", 64),
		ArchiveType: archiveType,
		Executable:  executable,
		LicenseURL:  "https://example.test/license",
		InstallKind: installKind,
		Package:     packagePin,
	}
}

func analyzerStringField(t *testing.T, adapter analyzers.Analyzer, name string) string {
	t.Helper()
	value := reflect.ValueOf(adapter)
	if value.Kind() != reflect.Ptr || value.IsNil() {
		t.Fatalf("analyzer %T is not a non-nil pointer", adapter)
	}
	field := value.Elem().FieldByName(name)
	if !field.IsValid() || field.Kind() != reflect.String {
		t.Fatalf("analyzer %T has no string field %s", adapter, name)
	}
	return field.String()
}

func analyzerExecutableVersion(t *testing.T, adapter analyzers.Analyzer) (string, string) {
	t.Helper()
	return analyzerStringField(t, adapter, "Executable"), analyzerStringField(t, adapter, "Version")
}

func TestRegisterManagedToolAnalyzersUsesManifestEntries(t *testing.T) {
	platform := "test-os-arch"
	toolsRoot := t.TempDir()
	artifacts := []tools.Artifact{
		bootstrapManifestArtifact("ruff", "9.1.0", platform, "ruff.exe", ""),
		bootstrapManifestArtifact("biome", "9.2.0", platform, "biome.exe", ""),
		bootstrapManifestArtifact("gitleaks-secrets", "9.3.0", platform, "gitleaks.exe", ""),
		bootstrapManifestArtifact("osv-dependencies", "9.4.0", platform, "osv-scanner.exe", ""),
		bootstrapManifestArtifact("container-trivy", "9.5.0", platform, "trivy.exe", ""),
		bootstrapManifestArtifact("iac-checkov", "9.6.0", platform, "env/checkov/Scripts/python.exe", "uv_tool"),
		bootstrapManifestArtifact("semgrep", "9.7.0", platform, "semgrep.exe", "uv_tool"),
	}
	manifest := tools.Manifest{Artifacts: artifacts}
	registry := analyzers.NewRegistry()
	registerManagedToolAnalyzers(registry, tools.Manager{Root: toolsRoot}, manifest, platform, t.TempDir(), false)

	for _, artifact := range artifacts {
		adapter, ok := registry.Get(artifact.ToolID)
		if !ok {
			t.Errorf("%s is not registered", artifact.ToolID)
			continue
		}
		executable, version := analyzerExecutableVersion(t, adapter)
		wantExecutable := filepath.Join(toolsRoot, artifact.ToolID, artifact.Version, artifact.Executable)
		if executable != wantExecutable || version != artifact.Version {
			t.Errorf("%s = executable %q version %q, want manifest executable %q version %q", artifact.ToolID, executable, version, wantExecutable, artifact.Version)
		}
	}
	semgrepAdapter, ok := registry.Get("semgrep")
	if !ok {
		t.Fatal("semgrep is not registered")
	}
	wantRules := filepath.Join(toolsRoot, "semgrep", "9.7.0", "rules")
	if rules := analyzerStringField(t, semgrepAdapter, "RulesPath"); rules != wantRules {
		t.Fatalf("semgrep rules = %q, want %q", rules, wantRules)
	}
}

func TestLinuxManifestToolResolutionAndMissingEntries(t *testing.T) {
	const platform = "linux-amd64"
	manifest, err := tools.DefaultManifest()
	if err != nil {
		t.Fatal(err)
	}
	toolsRoot := t.TempDir()
	manager := tools.Manager{Root: toolsRoot}
	registry := analyzers.NewRegistry()
	registerManagedToolAnalyzers(registry, manager, manifest, platform, t.TempDir(), false)

	for _, id := range []string{"ruff", "biome", "gitleaks-secrets", "osv-dependencies", "semgrep"} {
		artifact, ok := manifest.Find(id, platform)
		if !ok {
			t.Fatalf("%s has no linux-amd64 manifest artifact", id)
		}
		adapter, ok := registry.Get(id)
		if !ok {
			t.Errorf("%s is not registered", id)
			continue
		}
		wantExecutable := manager.Executable(artifact)
		if artifact.InstallKind == "uv_tool" {
			wantExecutable = manager.UvToolPaths(artifact).Executable
		}
		executable, version := analyzerExecutableVersion(t, adapter)
		if executable != wantExecutable || version != artifact.Version {
			t.Errorf("%s = executable %q version %q, want linux manifest executable %q version %q", id, executable, version, wantExecutable, artifact.Version)
		}
	}

	for _, id := range []string{"container-trivy", "iac-checkov", "sonarqube"} {
		if _, ok := manifest.Find(id, platform); ok {
			t.Errorf("%s unexpectedly has a linux-amd64 manifest artifact", id)
		}
		adapter, ok := registry.Get(id)
		if !ok {
			t.Errorf("%s is not registered", id)
			continue
		}
		if status := adapter.Check(context.Background(), analyzers.ToolEnvironment{}); status.Ready {
			t.Errorf("%s Check is ready despite its missing linux-amd64 entry: %#v", id, status)
		}
	}
}

func TestManagedSonarArtifactsPresentRequiresEveryCompositeEntry(t *testing.T) {
	platform := "test-os-arch"
	ids := []string{"sonarqube-server", "sonar-scanner", "java"}
	artifacts := make([]tools.Artifact, 0, len(ids))
	for _, id := range ids {
		artifacts = append(artifacts, bootstrapManifestArtifact(id, "1.0.0", platform, id+".exe", ""))
	}
	if !managedSonarArtifactsPresent(tools.Manifest{Artifacts: artifacts}, platform) {
		t.Fatal("complete managed SonarQube artifact set reported missing")
	}
	for _, missing := range ids {
		partial := make([]tools.Artifact, 0, len(artifacts)-1)
		for _, artifact := range artifacts {
			if artifact.ToolID != missing {
				partial = append(partial, artifact)
			}
		}
		if managedSonarArtifactsPresent(tools.Manifest{Artifacts: partial}, platform) {
			t.Errorf("managed SonarQube artifact set reported complete without %s", missing)
		}
	}
}

func TestMissingManifestEntriesRegisterNotReadyAdapters(t *testing.T) {
	platform := "missing-os-arch"
	registry := analyzers.NewRegistry()
	registerManagedToolAnalyzers(registry, tools.Manager{Root: t.TempDir()}, tools.Manifest{}, platform, t.TempDir(), false)

	for _, id := range []string{"ruff", "biome", "gitleaks-secrets", "osv-dependencies", "container-trivy", "iac-checkov", "semgrep", "sonarqube"} {
		adapter, ok := registry.Get(id)
		if !ok {
			t.Errorf("%s is not registered", id)
			continue
		}
		if status := adapter.Check(context.Background(), analyzers.ToolEnvironment{}); status.Ready {
			t.Errorf("%s Check is ready despite its missing manifest entry: %#v", id, status)
		}
	}
	ruffAdapter, ok := registry.Get("ruff")
	if !ok {
		t.Fatal("ruff is not registered")
	}
	if executable, version := analyzerExecutableVersion(t, ruffAdapter); executable != "" || version != "" {
		t.Fatalf("missing ruff entry = executable %q version %q, want both empty", executable, version)
	}
	sonarAnalyzer, ok := registry.Get("sonarqube")
	if !ok {
		t.Fatal("sonarqube is not registered")
	}
	sonarAdapter, ok := sonarAnalyzer.(*sonarqube.Adapter)
	if !ok {
		t.Fatalf("sonarqube adapter = %T, want *sonarqube.Adapter", sonarAnalyzer)
	}
	if executable := sonarAdapter.Installer.ServerExecutable(); executable != "" {
		t.Fatalf("missing SonarQube server executable = %q, want empty", executable)
	}
	if executable := sonarAdapter.Installer.ScannerExecutable(); executable != "" {
		t.Fatalf("missing SonarQube scanner executable = %q, want empty", executable)
	}
}

func TestMissingManifestEntryWarnsScan(t *testing.T) {
	root := t.TempDir()
	source := []byte("print('ok')\n")
	if err := os.WriteFile(filepath.Join(root, "main.py"), source, 0o600); err != nil {
		t.Fatal(err)
	}
	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(context.Background(), paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	work, err := db.CreateWorkspace(context.Background(), core.Workspace{Name: "Missing tools", RootPath: root})
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	platform := "missing-os-arch"
	manifest := tools.Manifest{}
	registry := analyzers.NewRegistry()
	registerManagedToolAnalyzers(registry, tools.Manager{Root: paths.ToolsDir, DataDir: paths.DataDir, Manifest: manifest}, manifest, platform, paths.DataDir, false)
	registerBuiltinAnalyzers(registry, func() bool { return false })
	toolService := tools.NewService(paths.ToolsDir, manifest, false)
	toolService.SetDataDir(paths.DataDir)
	service := scans.New(db, registry, events.New(), paths.ReportsDir, paths.ToolsDir, toolService)
	t.Cleanup(func() {
		_ = service.Shutdown(context.Background())
		_ = db.Close()
	})

	scan, err := service.Start(context.Background(), work, "standard", []core.FileEntry{{RelativePath: "main.py", Language: string(analyzers.LanguagePython), SizeBytes: int64(len(source)), Selected: true}})
	if err != nil {
		t.Fatal(err)
	}
	var final core.Scan
	waitUntil(t, "missing-tool scan to finish", func() bool {
		current, scanErr := db.Scan(context.Background(), scan.ID)
		if scanErr != nil {
			return false
		}
		final = current
		return terminalScanState(current.State)
	})
	if final.State != "completed_with_warnings" {
		t.Fatalf("scan state = %q, want completed_with_warnings (error: %s)", final.State, final.ErrorSummary)
	}
	runs, err := db.AnalyzerRuns(context.Background(), scan.ID)
	if err != nil {
		t.Fatal(err)
	}
	foundRuff := false
	for _, run := range runs {
		if run.AnalyzerID != "ruff" {
			continue
		}
		foundRuff = true
		if run.State != "failed" {
			t.Fatalf("ruff run state = %q, want failed", run.State)
		}
		if run.ErrorSummary != scans.NotInstalledDetail {
			t.Fatalf("ruff error = %q, want %q", run.ErrorSummary, scans.NotInstalledDetail)
		}
	}
	if !foundRuff {
		t.Fatal("missing ruff manifest entry produced no analyzer run warning")
	}
}
