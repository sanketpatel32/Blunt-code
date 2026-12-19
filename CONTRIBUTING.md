# Contributing

Use Go 1.26.3 or newer (the `go` line in `go.mod`) and Node.js 24 to match CI.
Vite also accepts Node.js 20 from 20.19.0 onward, or Node.js 22.12.0 and later
(`^20.19.0 || >=22.12.0` in `web/package-lock.json`). Run
`powershell -File scripts\verify.ps1` before submitting changes — it is the
whole local gate (gofmt, go vet, go build, go test, web typecheck, web tests,
contrast audit). CI (`.github/workflows/ci.yml`) runs the same gates on every
push and pull request, with `go test ./...` on both `windows-latest` and
`ubuntu-latest`. `-SkipWeb` skips the slow web half while iterating on
Go-only changes; never ship on a `-SkipWeb` run. Parser fixtures must be
deterministic, small, and captured from machine-readable tool output. Do not
add telemetry, cloud services, source uploads, or automatic source
modification.

## Linux and non-Windows development

Use Windows 10 or 11 to test the desktop app and managed SonarQube.
Linux AMD64 supports headless scans with the [Linux package](docs/ci.md#linux-package-ci-templates).
Check [analyzer availability](docs/analyzers.md) before comparing results across platforms.

**What you can still verify honestly on Linux (or macOS):**

- **Web UI:** `cd web && npm test -- --run` and `npm run build` — exercises the
  production bundle and API contracts against mocks.
- **Go API + database:** e.g. `go test ./internal/api/... ./internal/database/...`
  — handler and repository behavior without the analyzer/runtime graph.

**Go tests are cross-platform:** `go test ./...` passes on Linux too. Write
Windows-style fixture paths through `testpath.Native` (`internal/testutil/testpath`)
or build them with `filepath.Join(t.TempDir(), …)`, and gate genuinely
Windows-only behavior (DPAPI, `cmd.exe`/`taskkill`, the managed SonarQube
distribution) with `if runtime.GOOS != "windows" { t.Skip(...) }`.

**Authoritative local gate for shipping:** `powershell -File scripts\verify.ps1`
on a Windows machine with the supported toolchain.

## Demo / stress data (development only)

`POST /api/v1/system/seed-demo` is **disabled unless** the server sets
`BLUNTCODE_DEMO_SEED=1`. Optional `BLUNTCODE_DEMO_TOKEN` requires clients to send
matching `X-Bluntcode-Demo-Token`. `GET /api/v1/meta` exposes
`demo_seed_env_enabled` and `demo_seed_requires_token` so the UI can hide the
control when seeding is off. Do **not** enable these in production or on real
project databases — the endpoint is for isolated test data and bounded presets
only.

For multi-width screenshots with synthetic data, follow the [loopback harness guide](cmd/loopback-harness/README.md). Use a fresh data directory for each run.

Version bumps move `internal/build/version.go`, `web/package.json`,
`scripts/package.ps1`, `CHANGELOG.md` and every agent-doc copy together —
`go test ./cmd/bluntcode` fails while any of them disagree (see
`agentdocs_test.go`).
