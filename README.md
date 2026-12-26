<p align="center">
  <img src="web/public/bluntcode-mark.svg" alt="Blunt Code mark" width="96" />
</p>

<h1 align="center">Blunt Code</h1>

<p align="center">
  <strong>Review code, configuration mistakes and security findings locally.</strong><br/>
  Start offline with built-in checks, then add linters, dependency scans, and PR review as needed.
</p>

<p align="center">
  <a href="https://github.com/sanketpatel32/Blunt-code/releases"><img src="https://img.shields.io/github/v/release/sanketpatel32/Blunt-code?label=version&color=1a1a1a" alt="release" /></a>
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11%20%7C%20Linux%20CLI-0a66ff" alt="platform" />
  <img src="https://img.shields.io/badge/privacy-local%20by%20default-0a6522" alt="privacy" />
  <img src="https://img.shields.io/badge/license-MIT-8a8a8a" alt="license" />
</p>

<p align="center">
  <a href="https://sanketpatel32.github.io/Blunt-code/">Website</a> ·
  <a href="marketing/market-video.mp4">Video</a> ·
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="#cli">CLI</a> ·
  <a href="#analyzers-and-profiles">Analyzers</a> ·
  <a href="#privacy">Privacy</a> ·
  <a href="docs/ci.md">CI guide</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  <a href="marketing/market-video.mp4">
    <img src="marketing/market-video-poster.jpg" alt="Blunt Code 35-second product tour" width="720" />
  </a><br/>
  <sub><strong>Watch the 35-second tour</strong> — scan to graded risk board, all on your machine. <a href="marketing/market-video.mp4">Direct link</a></sub>
</p>

---

## What is this?

- **Start offline.** Choose **Scan project → Local** or run `bluntcode scan . --profile local`. Built-in source, secret and static security checks need no account or tool downloads.
- **Scale up as needed.** Five [scan profiles](#analyzers-and-profiles) combine 14 analyzers — built-in detectors plus managed Ruff, Biome, Gitleaks, Semgrep, OSV Scanner, Trivy, Checkov, SonarQube, and live DAST probing. Review [network requests](docs/privacy.md) before enabling downloads or online integrations.
- **Gate changes and PRs.** Run `--diff BASE` against a merge-base, install `pre-commit`/`pre-push` hooks, or scan GitHub and Bitbucket pull requests with tiered verdicts (`introduced`, `related`, `existing`, `fixed`, `not_evaluated`).
- **Act on the results.** Triage findings in the desktop workbench, compare against a baseline, export SARIF/HTML/Markdown/CSV/JSON/JSONL, or gate CI with `--fail-on high+`.

```mermaid
flowchart LR
    A["Your folder<br>or PR diff"] --> B["bluntcode.exe<br>loopback 127.0.0.1"]
    B --> C1["Built-in (offline)<br>Source checks · Secrets · Pentest · TODO · License"]
    B --> C2["External linters & security<br>Ruff · Biome · Gitleaks · Semgrep"]
    B --> C3["Deep & dynamic<br>OSV · Trivy · Checkov · SonarQube · DAST"]
    C1 --> E["Normalize + fingerprint"]
    C2 --> E
    C3 --> E
    E --> F[("SQLite<br>local db")]
    F --> G["Reports<br>MD · HTML · SARIF · CSV · JSON · JSONL"]
    F --> H["CI gate<br>exit 0 · 1 · 2 · 3 · 4 · 130"]
```

---

## Install

### One-line installer (Windows, recommended)

PowerShell (`Win+R` → `powershell`):
```powershell
irm https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install-latest.ps1 | iex
```

Command Prompt (`Win+R` → `cmd`):
```bat
curl -fsSL -o "%TEMP%\install-bluntcode.cmd" https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install.cmd && "%TEMP%\install-bluntcode.cmd"
```

Installs to `%LOCALAPPDATA%\Programs\BluntCode`, checks the Ed25519 signature and SHA-256 digest, creates a Start Menu shortcut, and launches the app. No admin rights required.

The installer is the initial trust point. It pins the verifier by SHA-256, then verifies the signed checksum for the exact Windows ZIP. To authenticate a download without installing, run `.\install-latest.ps1 -VerifyOnly` from a trusted copy of the script.

To preview the installation, download `install-latest.ps1` from the [latest release](https://github.com/sanketpatel32/Blunt-code/releases/latest), review it, then run `.\install-latest.ps1 -WhatIf` from its folder. If your PowerShell policy blocks downloaded scripts, use the portable ZIP below.

### Portable ZIP (Windows)

1. From the [latest release](https://github.com/sanketpatel32/Blunt-code/releases/latest), save the Windows AMD64 ZIP and its matching `.zip.sha256` file in a new folder.
2. Open PowerShell in that folder to verify the checksum, extract, and launch the app:

```powershell
$zip = @(Get-ChildItem -File -Filter 'BluntCode-*-windows-amd64.zip')
if ($zip.Count -ne 1) { throw 'Expected one Blunt Code Windows ZIP in this folder.' }
$pkg = $zip[0]
$expected = (Get-Content -LiteralPath "$($pkg.FullName).sha256" -Raw -ErrorAction Stop).Split(' ')[0]
if ((Get-FileHash -LiteralPath $pkg.FullName -Algorithm SHA256 -ErrorAction Stop).Hash -ne $expected) {
    throw 'Checksum mismatch. Download both files again from the same release.'
}
Expand-Archive -LiteralPath $pkg.FullName -DestinationPath .\BluntCode -ErrorAction Stop
& ".\BluntCode\$($pkg.BaseName)\bluntcode.exe"
```

### Linux AMD64 (headless CLI)

Published releases also include `BluntCode-X.Y.Z-linux-amd64.tar.gz` with checksum sidecars for headless CI scans. See [Linux package CI templates](docs/ci.md#linux-package-ci-templates) and [platform availability](#analyzers-and-profiles).

### From source

Use Go 1.27.5 or newer and Node.js 26 (the version used in CI). See [build requirements](CONTRIBUTING.md).

```powershell
git clone https://github.com/sanketpatel32/Blunt-code.git
Set-Location Blunt-code
.\scripts\build.ps1
.\bluntcode.exe
```

---

## Quick start

1. **Launch** from the Start Menu or `bluntcode.exe`. Pass a project folder to jump straight to it, or use `--no-browser` for server-only mode.
2. **Open a folder** to add a project to the library.
3. **Exclude paths** (optional) under **Scan project → Files**, or commit a `.bluntcodeignore` file (`.gitignore` is honored automatically).
4. **Scan project → Local** runs built-in source, secret and static security checks offline with no downloads. Choose an advanced profile when you want linting, dependency CVEs, IaC checks, or SonarQube, and review any planned downloads first.
5. **Review issues** opens the review queue. Inspect the highlighted line, mark an issue for a fix, clear it or skip it. Undo reverses your last decision. These decisions stay in this tab and never modify files or dismiss future findings.
6. **Export or prune** — export Markdown, HTML, SARIF, CSV, JSON, or JSONL, or prune old runs via history / `bluntcode prune --keep 20`.

**Keyboard shortcuts:** `Ctrl+K` search or pick a project · `Ctrl+,` Settings · in the review queue: `J`/`K` next or previous issue · `R` fix · `N` clear · `S` skip · `E` open in editor.

---

## Features

| Area | What you get |
|---|---|
| **Private by design** | Loopback-only server (`127.0.0.1`), per-launch bearer auth, zero telemetry (bundled analyzers' telemetry off too), opt-in update check, local SQLite at `%LOCALAPPDATA%\BluntCode\bluntcode.db` |
| **14 analyzers, 5 profiles** | Built-in source checks, secrets, static pentest, TODO/FIXME, and license scanners, plus managed Ruff, Biome, Gitleaks, Semgrep, OSV Scanner, Trivy, Checkov, SonarQube, and live DAST probing |
| **Diff & PR review** | Merge-base `--diff BASE` scans, `pre-commit`/`pre-push` git hooks, GitHub & Bitbucket PR inbox with isolated git fetches, opt-in auto-poll, and preview-before-post summary comments |
| **Scan comparison** | Inspect new, persistent and fixed findings by file and line. Search the entire comparison and copy matching locations. |
| **Review filters** | Narrow issues by tool, category, rule, file path, priority and status. Save named filters locally per project. Undo or redo up to 50 decisions on a page. |
| **Project library** | Pin projects, filter by latest result, search paths and switch between light and dark themes |
| **Triage & exports** | Grouped issues, keyboard review queue, source preview, suppressions, and atomic Markdown, HTML, SARIF, CSV, JSON, and JSONL exports |
| **Optional AI remediation** | Deterministic offline guidance by default; opt-in loopback OpenAI-compatible or BYOK cloud HTTPS endpoints with private-key redaction and SHA-256 preview-and-confirm before sending |
| **CI-grade CLI** | Profiles, severity/count gates, SARIF baselines, incremental scans, watch mode, and bounded analyzer parallelism (`--jobs`, default `3`) |
| **Tested** | 1,900+ automated tests across Go and web |

<details><summary><strong>How Blunt Code tracks coverage, protects exports, and verifies updates</strong></summary>

- **Auditable scan provenance** — scan snapshots record content digests, effective configuration, analyzer/rule/parser versions, and dirty-tree state, tying stored results to the exact bytes scanned.
- **Coverage-aware baselines** — versioned fingerprints separate logical issues from occurrences, and comparisons mark findings `not_evaluated` instead of `fixed` when the analyzer that would have caught them was disabled, failed, or excluded. Incremental reuse keys on input digests and tool versions, never mtime alone.
- **Untrusted repo defaults** — scanned repositories cannot override analyzer configs (`.gitleaks.toml`, `ruff.toml`, `biome.json`, etc.) unless you explicitly enable `bluntcode workspace trust-config`. In untrusted diff/PR scans, Trivy is excluded because it cannot disable remote Terraform module downloads.
- **Hardened exports & updates** — exports are written atomically with CSV formula-injection neutralization and escaped GitHub workflow commands. Release checksums carry Ed25519 signatures verified by the installer and in-app updater; managed-tool installs stage, reject zip-slip paths, and swap atomically with rollback.
- **Evidence-backed claims** — risk grades pair with coverage and a `complete` flag so partial scans never look clean, and local-only scans omit an overall project grade. See [release-evidence.md](docs/release-evidence.md), [accessibility.md](docs/accessibility.md), and [metrics.md](docs/metrics.md).

> Full release history is in [CHANGELOG.md](CHANGELOG.md).
</details>

---

## Local coding agents over MCP

Point your agent's stdio MCP configuration at the installed binary and one project. Replace both paths below. On Linux use absolute paths such as `/usr/local/bin/bluntcode` and `/home/me/project`.

```json
{
  "mcpServers": {
    "bluntcode": {
      "command": "C:/Tools/BluntCode/bluntcode.exe",
      "args": ["mcp", "--workspace", "C:/src/my-app"]
    }
  }
}
```

Try asking your agent to “Scan this project, claim the highest-priority issue, fix it, run the relevant tests and verify the fix. Release the issue if you can’t finish.”

The default `local` profile exposes built-in source checks such as unresolved conflicts and duplicate manifest keys. Append `"--profile", "quick"` for Ruff and Biome instead. Quick may download managed tools. Each server is limited to one directory and one profile. It writes scan history and claims to Blunt Code's local database. The agent uses its own permissions to edit files and run tests.

See the [tool reference](docs/CLI.md#local-mcp-tools) for verification limits and privacy details.

## CLI

Run scans, inspect results, and export reports from a terminal or CI runner. Examples assume `bluntcode` is on `PATH`; in the extracted Windows folder, use `.\bluntcode.exe`. While the desktop app is running, `bluntcode scan` proxies supported flags through it automatically.

For exhaustive documentation, see the [CLI Reference Manual](docs/CLI.md) or open `/cli` in the app.

```powershell
# Scans, diffs & CI gates
bluntcode scan . --profile local                          # Offline built-in checks only
bluntcode scan "C:\my-app" --profile standard --fail-on high+ --format sarif --output audit.sarif
bluntcode scan . --diff origin/main --fail-on high+       # Gate only what changed
bluntcode scan "C:\my-app" --format github --fail-on high+ # GitHub Actions annotations
bluntcode scan "C:\my-app" --save-baseline baseline.sarif # Capture a SARIF baseline
bluntcode scan "C:\my-app" --baseline baseline.sarif --fail-on high+
bluntcode scan "C:\my-app" --incremental --watch          # Continuous local scanning
bluntcode prune "C:\my-app" --keep 20                     # Prune historical scans

# Workspaces
bluntcode workspace list [--json]
bluntcode workspace add . --name my-service
bluntcode workspace show my-service
bluntcode workspace tags my-service --set "backend,security"
bluntcode workspace tree my-service --path src
bluntcode workspace trust-config my-service on            # Opt in to repo-owned analyzer configs

# Findings & reports
bluntcode findings search "AWS" --severity critical
bluntcode findings list . --format csv --output findings.csv
bluntcode findings preview <scan-id> <finding-id> --lines 5
bluntcode report . --format md                            # Markdown summary report
bluntcode report . --format html --output report.html     # Self-contained HTML report
bluntcode report . --format sarif --output audit.sarif    # OASIS SARIF log

# History, suppressions & path overrides
bluntcode history . --limit 10
bluntcode history compare <baseline-scan-id> <current-scan-id>
bluntcode suppress list .
bluntcode suppress add . --fingerprint <hash> --reason "Mock secret in tests"
bluntcode suppress remove . --fingerprint <hash>
bluntcode rules list .
bluntcode rules overrides . --set "dist/**,build/**,vendor/**"
bluntcode rules disable . "tests/**"

# Managed analyzers & DAST probing
bluntcode tools list [--json]
bluntcode tools install semgrep
bluntcode tools repair gitleaks
bluntcode pentest probe http://localhost:3000
bluntcode pentest probe https://api.staging.internal --scope full --json

# Statistics, trends & risk ledger
bluntcode stats                                           # Global statistics
bluntcode stats .                                         # Workspace summary
bluntcode trends . --limit 15                             # Historical severity trendline
bluntcode risk .                                          # Weighted risk score and grade (A–D)

# Forge auth, pull requests & git hooks (tokens enter via stdin, never argv)
$env:GH_PAT | bluntcode auth login github
$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com
bluntcode auth status
bluntcode pr list --review
bluntcode pr scan 123 --comment-preview
bluntcode hook install --pre-commit --pre-push

# Diagnostics, updates & built-in manual
bluntcode doctor [--fix]                                  # Environment diagnostics & auto-repair
bluntcode update check [--json]                           # Check for newer releases
bluntcode cli [command]                                   # Interactive built-in command docs
```

**Exit codes** · `0` completed with full coverage · `1` `--fail-on`/`--max-findings` gate tripped · `2` usage error · `3` operational failure or incomplete coverage (failed, timed out, interrupted, or degraded analyzers) · `4` cancelled · `130` double Ctrl+C

**Risk score** · Weighted `critical×10 + high×5 + medium×2 + low×1` (`info` = 0), graded **A** `< 5`, **B** `< 20`, **C** `< 50`, **D** `≥ 50` (always paired with analyzer coverage; see [docs/metrics.md](docs/metrics.md)).

### In CI

- [Windows GitHub Actions workflow](docs/ci.md#a-complete-github-actions-workflow) — builds from source, isolates `LOCALAPPDATA`, and uploads reports even when the gate fails.
- [Linux package CI templates](docs/ci.md#linux-package-ci-templates) — GitHub Actions and Bitbucket Pipelines diff-gate examples using the published `linux-amd64` archive.

### For AI agents

Blunt Code ships `llm.txt` / `llms.txt` ([llmstxt.org](https://llmstxt.org)), `bluntcode agent docs`, and `bluntcode agent scan` for zero-overhead JSON integration without opening a window.

```powershell
bluntcode llm                                             # Print llm.txt (same as llms.txt)
bluntcode agent docs                                      # Same — agent guide to stdout
bluntcode agent scan "C:\my-app" --profile quick --fail-on high+  # Forces --json --quiet, progress on stderr
```

[llm.txt](llm.txt) lives at the repo root, is embedded in the binary, and is served at `http://127.0.0.1:<port>/llm.txt` while the app is running. It documents JSON schemas, API endpoints, exit codes, and PowerShell examples.

---

## Analyzers and profiles

Pinned versions come from [internal/tools/manifest.json](internal/tools/manifest.json).

| Analyzer | Type / OS | Languages & inputs | Checks |
|---|---|---|---|
| **Source checks** | Built-in (Win, Linux) | Selected text files up to 2 MiB | Complete Git conflict blocks, duplicate keys in JSON objects or YAML mappings, invalid syntax and non-object roots in `package.json` and `composer.json` |
| **Secrets** | Built-in (Win, Linux) | 40+ file types incl. `.env`, Dockerfile, YAML | AWS, GitHub, Slack, JWT, Stripe, OpenAI, Anthropic, Azure credentials with entropy & placeholder filtering |
| **Pentest Suite** | Built-in (Win, Linux) | All source files | Static OWASP Top 10 pattern pass (injection sinks, weak crypto, debug endpoints) |
| **TODO** | Built-in (Win, Linux) | Code & config comments | `TODO`/`FIXME`/`HACK`/`XXX`/`BUG` debt with owner attribution |
| **License Scanner** | Built-in (Win, Linux) | `LICENSE`/`COPYING`, `package.json`, `pyproject.toml`, `Cargo.toml`, `composer.json` | Copyleft flags, file-vs-manifest conflicts, undeclared workspaces |
| **Ruff** `0.17.8` | Managed (Win, Linux) | Python | Lint, style, bugbear; extended rule selection in `deep`/`pentest` |
| **Biome** `2.6.12` | Managed (Win, Linux) | JS/TS, React | Correctness and React rules (injected when the repo has no Biome config) |
| **Gitleaks** `8.30.1` | Managed (Win, Linux) | All file types, workspace-wide | Credential scan (`--no-git`); repo config honored only with `trust-config` |
| **Semgrep** `1.190.0` | Managed (Win, Linux) | Python, JS/TS | Bundled local security rule pack (no downloads, metrics off) |
| **OSV Scanner** `2.8.1` | Managed (Win, Linux) | Lockfiles & manifests | Known CVEs matched against local per-ecosystem OSV databases |
| **Trivy** `0.77.0` | Managed (Win) | Dependencies, Dockerfile, YAML, JSON, TOML | CVEs, secrets, and misconfigs; excluded in untrusted diff/PR scans |
| **Checkov** `3.4.17` | Managed (Win) | Terraform, Dockerfile, K8s, CloudFormation | IaC policy checks (`--skip-download`, Prisma/update checks off) |
| **SonarQube** `26.12.0.136340` | Managed server (Win) | Python, JS/TS | Code smells, hotspots, and metrics (local loopback server, scanner `8.5.0.16571`, JDK `21.0.13.1+2`, cold boot ≤10 min via `BLUNTCODE_SONAR_STARTUP_TIMEOUT`) |
| **DAST Probe** | Built-in (Win, Linux) | `--target <url>` | Live HTTP probe (security headers, CSP, CORS reflection, banners, exposed paths); loopback-only in offline mode |

### Profiles

| Profile | Analyzers included | Notes |
|---|---|---|
| `local` | Source checks, Secrets, Pentest Suite | Offline, no downloads, no overall A–D grade |
| `quick` | Ruff, Biome | Fast lint pass |
| `standard` *(default)* | Ruff, Biome, Gitleaks, Semgrep, Pentest Suite, Source checks, Secrets, TODO, License Scanner | Balanced daily scan |
| `deep` | `standard` + OSV Scanner, Trivy, Checkov, SonarQube, Ruff extended rules | Full static/SCA/IaC pass; first run downloads tools and vuln DBs |
| `pentest` | `deep` + DAST Probe | Static-only unless `--target <url>` is passed |

Ignore at source with `// bluntcode:ignore` (or `// bluntcode:ignore secrets.aws-access-key-id reason: test key`), suppress by fingerprint with a reason (up to 500 chars), or add `.bluntcodeignore` patterns. See [docs/ignoring-findings.md](docs/ignoring-findings.md).

---

## Privacy

```text
┌─────────────┐    ┌────────────────────┐    ┌──────────────┐
│  your disk  │◀──▶│ bluntcode.exe      │◀──▶│ app window   │
└─────────────┘    │ loopback 127.0.0.1 │    └──────────────┘
                   └─────────┬──────────┘
                             Optional downloads, AI remediation, and PR review
```

```text
%LOCALAPPDATA%\BluntCode
├── bluntcode.db      # workspaces, scans, findings, settings (SQLite)
├── reports\          # Markdown reports
├── logs\             # redacted diagnostics
├── temp\             # scan-time scratch space
├── git\              # isolated bare repos for PR scans
└── tools\            # version-pinned managed analyzers
```

Loopback only (`127.0.0.1`), no account, no telemetry. Outbound requests are limited to tool installs, OSV/Trivy vulnerability-database downloads on deep scans, update checks (manual or opt-in), opt-in cloud AI remediation, and GitHub/Bitbucket PR review calls (nothing is posted until you preview and confirm). Every request is listed in [docs/privacy.md](docs/privacy.md), and **Settings → Offline mode** blocks them all.

---

## Requirements

| | |
|---|---|
| **OS** | Windows 10 / 11 64-bit (amd64) for the desktop app; Linux amd64 package available for headless CLI scans |
| **Rights** | Standard user — no admin |
| **Network** | Built-in `local` checks work offline; tool installs, vulnerability database downloads, PR review, and cloud AI need network access |
| **Dependencies** | Desktop window uses Microsoft Edge WebView2 (`--no-browser` for server-only mode). No global Python, Java, or Node.js is required for packaged releases |

See [docs/ci.md](docs/ci.md) for Linux CI usage and [docs/analyzers.md](docs/analyzers.md) for per-platform tool notes.

---

## Documentation

| Guide | What it covers |
|---|---|
| [CLI Reference](docs/CLI.md) | Every command, flag, exit code, and output format |
| [CI Guide](docs/ci.md) | Gates, `--diff BASE`, baselines, Windows & Linux templates |
| [PR Review & Git Hooks](docs/pr-review.md) | GitHub/Bitbucket setup, auth tokens, auto-poll, `pre-commit`/`pre-push` |
| [Analyzers](docs/analyzers.md) | Platform matrix, Semgrep/SonarQube runtime, process supervision |
| [Ignoring Findings](docs/ignoring-findings.md) | Inline ignores, suppressions, `.bluntcodeignore`, path overrides |
| [Configuration](docs/configuration.md) | Data directory layout, `bluntcode config`, environment variables |
| [Metrics & Risk Ledger](docs/metrics.md) | Severity mappings, counts, coverage pairing, A–D grade weights |
| [Privacy](docs/privacy.md) | Every outbound request, AI excerpt masking, PR fetch isolation, offline mode |
| [Architecture](docs/architecture.md) | System boundaries and scan lifecycle |
| [Accessibility](docs/accessibility.md) · [Release Evidence](docs/release-evidence.md) | Tested evidence and current verification scope |
| [Release Checklist](docs/release.md) | Building, signing, and publishing releases |

---

## Troubleshooting

<details><summary>PowerShell blocks a saved script</summary>

`irm | iex` runs in memory without a file policy check. For `uninstall.ps1`, run `powershell -ExecutionPolicy Bypass -File .\uninstall.ps1`.
</details>
<details><summary>First scan is slow</summary>

`local` scans run immediately with no downloads. `standard`, `deep`, and `pentest` download missing managed tools on first run, and `deep`/`pentest` also warm SonarQube. Subsequent scans reuse cached tools and `--incremental` hashes (SHA-256 per file, invalidated on analyzer/profile/version change).
</details>
<details><summary>Offline mode</summary>

Turn on **Settings → Offline mode** after downloading any tools and vulnerability databases you need. Built-in and already-installed local analyzers keep running; network downloads, update checks, cloud AI, and PR review are blocked, and DAST probes accept loopback targets only.
</details>
<details><summary>"Only one process can use the data directory"</summary>

SQLite single-instance lock. Close the other instance or run `bluntcode doctor` to inspect.
</details>
<details><summary>Where are reports and logs?</summary>

Open them from **Settings → Data folders**, or run `bluntcode config` to print every resolved path.
</details>

---

## Uninstall

```powershell
cd "$env:LOCALAPPDATA\Programs\BluntCode"
.\uninstall.ps1              # keep DB & reports
.\uninstall.ps1 -RemoveData  # full wipe
```

The uninstaller cleans up the Start Menu shortcut and refuses to run while the app is open.

---

## Contributing

```powershell
.\scripts\verify.ps1          # gofmt + vet + build + tests + web gates
```

Maintainers can follow the [release checklist](docs/release.md) to build and sign packages.

See the [contributor guide](CONTRIBUTING.md) and [architecture notes](docs/architecture.md). The desktop [workbench](web/src/workbench) defines its colors and spacing in [app.css](web/src/workbench/app.css).

---

## License

MIT — see [LICENSE](LICENSE). Third-party analyzers keep their licenses — see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

---

<p align="center"><sub>MIT licensed · Local by default · Windows 10/11 desktop app and headless Linux AMD64 CLI.</sub></p>
