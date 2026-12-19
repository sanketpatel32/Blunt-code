<p align="center">
  <img src="web/public/bluntcode-mark.svg" alt="Blunt Code mark" width="96" />
</p>

<h1 align="center">Blunt Code</h1>

<p align="center">
  <strong>Check a Windows project for secrets and security issues locally.</strong><br/>
  Start with the built-in checks, then add linters and dependency scans as needed.
</p>

<p align="center">
  <a href="https://github.com/sanketpatel32/Blunt-code/releases"><img src="https://img.shields.io/github/v/release/sanketpatel32/Blunt-code?label=version&color=1a1a1a" alt="release" /></a>
  <img src="https://img.shields.io/badge/platform-Windows%2010%2F11-0a66ff" alt="platform" />
  <img src="https://img.shields.io/badge/privacy-local%20by%20default-0a6522" alt="privacy" />
  <img src="https://img.shields.io/badge/license-MIT-8a8a8a" alt="license" />
</p>

<p align="center">
  <a href="https://sanketpatel32.github.io/Blunt-code/">Website</a> ·
  <a href="marketing/market-video.mp4">▶ Video</a> ·
  <a href="#-install">Install</a> ·
  <a href="#-quick-start">Quick start</a> ·
  <a href="#-features">Features</a> ·
  <a href="#-cli">CLI</a> ·
  <a href="#-analyzers--profiles">Analyzers</a> ·
  <a href="#-privacy">Privacy</a> ·
  <a href="docs/ci.md">CI guide</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  <a href="marketing/market-video.mp4">
    <img src="marketing/market-video-poster.jpg" alt="Blunt Code market video — the 35-second tour" width="720" />
  </a><br/>
  <sub><strong>▶ Watch the 35-second tour</strong> — scan to graded risk board, all on your machine. <a href="marketing/market-video.mp4">Direct link</a></sub>
</p>

---

## 🔍 What is this?

- **Start offline.** Choose **Check project** or run `bluntcode scan . --profile local`. The built-in checks need no account or tool downloads.
- **Choose additional checks.** [Advanced profiles](#-analyzers--profiles) add tools such as Ruff, Biome, Semgrep and SonarQube. Review the [network requests](docs/privacy.md) before enabling integrations.
- **Use the results.** Inspect findings in the desktop app, compare against a baseline, export SARIF or gate CI with `--fail-on high+`.

```mermaid
flowchart LR
    A["Your folder"] --> B["bluntcode.exe<br>loopback 127.0.0.1"]
    B --> C["Analyzers"]
    C --> D1["Ruff"]
    C --> D2["Biome"]
    C --> D3["Semgrep"]
    C --> D4["SonarQube"]
    C --> D5["Gitleaks"]
    C --> D6["Secrets"]
    C --> D7["OSV Scanner"]
    C --> D8["Trivy"]
    C --> D9["Checkov"]
    C --> D10["License"]
    C --> D11["TODO"]
    C --> D12["Pentest Suite"]
    D1 --> E["Dedup + fingerprint"]
    D2 --> E
    D3 --> E
    D4 --> E
    D5 --> E
    D6 --> E
    D7 --> E
    D8 --> E
    D9 --> E
    D10 --> E
    D11 --> E
    D12 --> E
    E --> F[("SQLite<br>local db")]
    F --> G["Reports<br>MD · HTML · SARIF · CSV · JSON"]
    F --> H["CI gate<br>exit 0 · 1 · 2 · 3 · 4 · 130"]
```

---

## 🚀 Install

**One-line installer (recommended)**

PowerShell (`Win+R` → `powershell`):
```powershell
irm https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install-latest.ps1 | iex
```
Cmd (`Win+R` → `cmd`):
```bat
curl -fsSL -o "%TEMP%\install-bluntcode.cmd" https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install.cmd && "%TEMP%\install-bluntcode.cmd"
```
Installs to `%LOCALAPPDATA%\Programs\BluntCode`, verifies SHA-256, creates Start Menu shortcut, launches app. No admin.

To preview the installation, download `install-latest.ps1` from the [latest release](https://github.com/sanketpatel32/Blunt-code/releases/latest), review it, then run `.\install-latest.ps1 -WhatIf` from its folder. If your PowerShell policy blocks downloaded scripts, use the portable ZIP below.

**Portable ZIP**

1. From the [latest release](https://github.com/sanketpatel32/Blunt-code/releases/latest), save the Windows AMD64 ZIP and its matching `.zip.sha256` file in a new folder.
2. Open PowerShell in that folder. This checks the download against the published checksum, extracts it and starts the app.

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

**From source** — Use Go 1.26.3 or newer and Node.js 24 (the version used in CI). See [build requirements](CONTRIBUTING.md) for other supported Node.js versions.
```powershell
git clone https://github.com/sanketpatel32/Blunt-code.git
Set-Location Blunt-code
.\scripts\build.ps1
.\bluntcode.exe
```

---

## ⚡ Quick start

1. **Launch** from Start Menu or `bluntcode.exe` → opens your projects in a Windows desktop window using the system WebView2 runtime. Use `--no-browser` for server-only mode.
2. **Add workspace** → pick a project folder
3. **Files & paths** (optional) → exclude `dist/`, `vendor/`, or add `.bluntcodeignore` to commit excludes
4. **Check project** runs built-in secret and static security checks without tool downloads. Choose **Advanced scan** for linting and deeper analysis. Review any downloads before starting.
5. **Inspect** → click a finding → source preview with highlight, **Copy location/fingerprint**
6. **Export** → Markdown / HTML / SARIF / CSV (filters honoured) / JSON — or `Scan history → Prune history --keep 20`

Keyboard: `g h/w/t/s/a` navigate · `n` add workspace · `/` search · `?` help · `Ctrl+K` command palette.

---

## ✨ Features

| | |
|---|---|
| **Private by design** | Loopback server, zero telemetry (bundled analyzers' telemetry off too), update check opt-in, SQLite at `%LOCALAPPDATA%\BluntCode\bluntcode.db` |
| **Batteries included** | Ruff (Python), Biome (JS/TS + React auto-domain), Gitleaks (directory-wide secrets), Semgrep (25-rule security pack), SonarQube (polyglot), OSV Scanner (dependency CVEs, deep), Trivy (CVEs + secrets + Dockerfile/IaC misconfigs, deep), Checkov (Terraform/K8s/CloudFormation policies, deep), in-binary **secrets** (AWS, GitHub, Slack, JWT, Stripe, OpenAI, Anthropic, Azure) + **TODO/FIXME** trackers across 40+ file types + **license** detector (copyleft, conflicts, undeclared) |
| **Dashboard that helps** | Overview cards, activity feed with severity dots, risk grades `A–D` (critical×10/high×5/med×2/low×1) with trend, severity bars, stacked history, suppressions panel |
| **Workspaces that scale** | Tag chips with `+N` overflow, debounced tag filter, sort by Name / Last scan / Findings, 51→2 queries at 50 workspaces |
| **Reports you can use** | Sticky filter toolbar, severity-tinted row edges, removable chips, `page`/`page_size` toggles (25/50/100/200 rows), hostile-corpus HTML-escaped |
| **CI-grade CLI** | Profiles, gates, baselines, watch mode — see [CLI](#-cli) |
| **Tested** | 1,100+ automated tests (Go + web) |

<details><summary><strong>How Blunt Code tracks scan coverage and protects exports</strong></summary>

- **Auditable scan provenance (IMP-07..16 hardening theme)** — scan snapshots record content digests, effective configuration, analyzer/rule/parser versions, and dirty-tree state, so a stored result can be tied to the exact bytes that produced it.
- **Coverage-aware baselines** — versioned fingerprints separate logical-issue from occurrence identity, and prior-scan comparisons mark findings `not_evaluated` instead of `Fixed` when the analyzer that would have caught them was disabled, failed, or excluded; incremental cache reuse keys on input digests and tool versions, never mtime alone.
- **Hardened exports & updates** — every exported artifact (HTML, CSV, SARIF, JSON, markdown, baselines) is written atomically with CSV formula-injection neutralization and escaped GitHub workflow commands; managed-tool installs extract to a staged directory, reject zip-slip paths, and swap atomically with rollback.
- **Evidence-grade risk & accessibility** — risk grades pair with scan coverage and a `complete` flag so partial scans can't present an unqualified grade; `docs/release-evidence.md` and `docs/accessibility.md` state exactly what is verified, narrowing the WCAG claim to tested evidence.

> Earlier releases shipped coverage-aware gates, the headless CLI, live scan progress, workspace tags, suppression workflows, CSV/SARIF/JSONL exports, and the shadcn/Tailwind UI. See [CHANGELOG.md](CHANGELOG.md).
</details>

---

## 💻 CLI

Run scans, inspect results and export reports from a terminal or CI runner. The examples below assume `bluntcode` is on your PATH. In the extracted Windows folder, use `.\bluntcode.exe` instead.

For exhaustive documentation, see the [CLI Reference Manual](docs/CLI.md) or visit `/cli` in the web application.

```powershell
# Scans & CI Gates
bluntcode scan "C:\my-app" --profile standard --fail-on high+ --format sarif --output audit.sarif
bluntcode scan "C:\my-app" --format github --fail-on high+ # GitHub Actions annotations
bluntcode scan "C:\my-app" --incremental --watch          # Continuous local scanning
bluntcode prune "C:\my-app" --keep 20                     # Prune historical scans

# Workspace Management
bluntcode workspace list [--json]
bluntcode workspace add . --name my-service
bluntcode workspace show my-service
bluntcode workspace tags my-service --set "backend,security"
bluntcode workspace tree my-service --path src

# Findings Search & Inspection
bluntcode findings search "AWS" --severity critical
bluntcode findings list . --format csv --output findings.csv
bluntcode findings preview <scan-id> <finding-id> --lines 5

# Comprehensive Reports
bluntcode report . --format md                          # SonarQube-style Markdown
bluntcode report . --format html --output report.html   # Self-contained HTML report
bluntcode report . --format sarif --output audit.sarif  # OASIS SARIF log

# History & Scans Compare
bluntcode history . --limit 10
bluntcode history compare <baseline-scan-id> <current-scan-id>

# Suppressions (False Positives)
bluntcode suppress list .
bluntcode suppress add . --fingerprint <hash> --reason "Mock secret in tests"
bluntcode suppress remove . --fingerprint <hash>

# Rules & Path Overrides
bluntcode rules list .
bluntcode rules overrides . --set "dist/**,build/**,vendor/**"
bluntcode rules disable . "tests/**"

# Managed Analyzers Toolchain
bluntcode tools list [--json]
bluntcode tools install semgrep
bluntcode tools repair gitleaks

# Dynamic Pentest & DAST Probing
bluntcode pentest probe http://localhost:3000
bluntcode pentest probe https://api.staging.internal --scope full --json

# Statistics, Trends & Risk Scores
bluntcode stats                      # Global statistics
bluntcode stats .                    # Workspace summary
bluntcode trends . --limit 15        # Historical severity trendline
bluntcode risk .                     # Risk score (0-100) and grade (A-D)

# Forge Authentication (tokens enter through stdin, never argv)
$env:GH_PAT | bluntcode auth login github
$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com
bluntcode auth status
bluntcode auth logout bitbucket

# Pull Request Review & Git Hooks (see docs/pr-review.md)
bluntcode pr list --review
bluntcode pr scan 123 --comment-preview
bluntcode hook install --pre-commit --pre-push

# Diagnostics, Updates & Built-in Manual
bluntcode doctor [--fix]             # Environment diagnostics & auto-repair
bluntcode update check [--json]      # Check for newer releases
bluntcode cli [command]              # Interactive built-in command documentation
```

**Exit codes** · `0` completed with full coverage · `1` `--fail-on`/`--max-findings` gate tripped · `2` usage error · `3` operational failure or incomplete coverage (failed/timed out/interrupted/degraded analyzers) · `4` cancelled · `130` double Ctrl+C

### In CI — GitHub Actions

The [Windows workflow](docs/ci.md#a-complete-github-actions-workflow) builds the scanner from this repository, isolates its data and uploads the report even when the gate fails. For a packaged Linux binary, see the [Linux CI templates](docs/ci.md#linux-package-ci-templates).

### For AI agents

Blunt Code ships `llm.txt` / `llms.txt` ([llmstxt.org](https://llmstxt.org)), `bluntcode agent docs`, and `bluntcode agent scan` for zero-overhead, machine-readable JSON integration without opening a browser.

```powershell
bluntcode llm                  # cat llm.txt (same as llms.txt)
bluntcode agent docs           # same — agent guide to stdout
bluntcode agent scan "C:\my-app" --profile quick --fail-on high+  # forces --json --quiet, progress on stderr
```

`llm.txt` lives at the repo root and at `http://127.0.0.1:<port>/llm.txt` when the UI is running, plus embedded in the binary. See `llm.txt:1` for full JSON schemas, API endpoints, exit codes, and PowerShell examples.

---

## 🧪 Analyzers & profiles

| Analyzer | Languages | Checks |
|---|---|---|
| **Ruff** | Python | Lint, style, bugbear, `SIM/C4/RET/ARG/PLR` in Deep |
| **Biome** 2.5.6 | JS/TS, React auto-domain | Format, correctness, React hooks |
| **Semgrep** | Python, JS/TS | 25-rule security pack (injection, deserialization, secrets, `postMessage`) |
| **Gitleaks** 8.30.1 | All file types, directory-wide | External secrets scan; honors workspace `.gitleaks.toml` / `.gitleaksignore` |
| **OSV Scanner** 2.5.1 | npm/PyPI/Go/Maven/NuGet/Composer/RubyGems/cargo lockfiles | Known CVEs per pinned dependency (deep profile) |
| **Trivy** 0.74.0 | Dockerfile, YAML, JSON, TOML | Dependency CVEs + secrets + misconfigurations (deep; first run downloads its vuln DB) |
| **Checkov** 3.3.16 | Terraform, Dockerfile, K8s, CloudFormation | IaC misconfigurations against 1000+ built-in policies (deep) |
| **SonarQube** | Polyglot project-wide | Code smells, hotspots, metrics (cold boot ≤10 min, `BLUNTCODE_SONAR_STARTUP_TIMEOUT`) |
| **Secrets** (built-in) | 40+ types inc. `.env`/Dockerfile/YAML | AWS, GitHub, Slack, JWT, Stripe, OpenAI, Anthropic, Azure |
| **TODO** (built-in) | Code, configuration and Markdown outside fenced examples | `TODO/FIXME/HACK/XXX/BUG` with owner `TODO(jane):` |
| **License Scanner** (built-in) | LICENSE/COPYING + package.json/pyproject/Cargo/composer | Copyleft (AGPL high, GPL medium), file-vs-manifest conflicts, undeclared workspaces |
| **Pentest Suite** (built-in) | Source and configuration files, excluding Markdown and plain text | Static OWASP Top 10 pattern pass (injection sinks, weak crypto, debug endpoints); dynamic probing runs in pentest scans given `--target <url>` (`dast-probe`) or via `bluntcode pentest probe` |

**Profiles** · Local `bluntcode scan . --profile local` (built-in security and secrets only) · Quick `Ruff+Biome` · Standard `+Gitleaks+Semgrep+SonarQube+Pentest` · Deep `+OSV+Trivy+Checkov+Ruff extended` · Pentest `Deep + live DAST probe of --target <url>` (static-only without a target)

The task tracker skips single-line quoted labels and Markdown code fences. It still reports markers in common placeholder errors such as `panic("TODO: implement")`. Static HTML findings ask you to check where a value came from. A match alone cannot establish that the value is unsafe.

Ignore at source: `// bluntcode:ignore` or `// bluntcode:ignore secrets.aws-access-key-id reason: test key` · or suppress by fingerprint with reason (500 chars) · or `.bluntcodeignore` patterns (`dir/**`, `**/name`, basename, `#` comments, 1000/64 KiB cap).

---

## 🔒 Privacy

```text
┌─────────────┐    ┌────────────────────┐    ┌──────────────┐
│  your disk  │◀──▶│ bluntcode.exe      │◀──▶│ app window   │
└─────────────┘    │ loopback 127.0.0.1 │    └──────────────┘
                   └─────────┬──────────┘
                             Optional cloud AI and pull request integrations
```

```
%LOCALAPPDATA%\BluntCode
├── bluntcode.db      # workspaces, scans, findings (SQLite, PRAGMA quick_check in doctor)
├── reports\          # Markdown reports
├── logs\             # redacted diagnostics
└── tools\            # ruff, biome, semgrep, sonarqube (manifest-hashed)
```

Loopback only (`127.0.0.1`), no account, no telemetry. The only outbound requests are tool installs, the Trivy/OSV vulnerability-database downloads on deep scans, update checks you ask for (automatic checks are opt-in), opt-in AI remediation, and pull request review calls to your repo's GitHub or Bitbucket host (it posts nothing until you preview and confirm a summary comment) — every one is listed in [docs/privacy.md](docs/privacy.md), and **Settings → Offline mode** blocks them all. Open folders from **Settings → Data folders**. Full layout: [docs/configuration.md](docs/configuration.md) · policy: [docs/privacy.md](docs/privacy.md).

---

## 📋 Requirements

| | |
|---|---|
| **OS** | Windows 10 / 11 64-bit (amd64) |
| **Rights** | Standard user — no admin |
| **Network** | Built-in local checks work offline. Tool downloads, vulnerability database updates and online integrations need network access. |
| **Dependencies** | The desktop window uses Microsoft Edge WebView2. Use `--no-browser` for server-only mode. No global Python, Java or Node.js installation is required for the packaged app. |

The desktop app and full verification script target Windows. For headless scans, the [CI guide](docs/ci.md) covers the Linux AMD64 package and [analyzer availability](docs/analyzers.md).

---

## 📚 Documentation

- [Pull request review & git hooks](docs/pr-review.md) · [CI](docs/ci.md) · [Ignoring findings](docs/ignoring-findings.md) · [Configuration](docs/configuration.md) · [Architecture](docs/architecture.md) · [Analyzers](docs/analyzers.md) · [Privacy](docs/privacy.md) · [Release](docs/release.md)

---

## 🛠 Troubleshooting

<details><summary>PowerShell blocks a saved script</summary>

`irm | iex` doesn't save a file → no policy check. For `uninstall.ps1`: `powershell -ExecutionPolicy Bypass -File .\uninstall.ps1`.
</details>
<details><summary>First scan slow</summary>Downloads sandboxed tools & warms SonarQube. Next scans use local cache and `--incremental` (hash `SHA-256` per file, persisted, invalidated on analyzer/profile/version change).</details>
<details><summary>Offline mode</summary>Settings → Offline mode ON after first scan. Local-only analyzers (built-ins, installed tools) keep running; network-dependent ones are disabled (OSV/Trivy need local DBs, DAST probes loopback only).</details>
<details><summary>"Only one process can use the data directory"</summary>SQLite lock. Close other instance or `bluntcode doctor` to inspect.</details>
<details><summary>Where are reports?</summary>Settings → Data folders → Reports/Logs/Tools/DB, or `bluntcode config`.</details>

---

## 🗑️ Uninstall

```powershell
cd "$env:LOCALAPPDATA\Programs\BluntCode"
.\uninstall.ps1              # keep DB & reports
.\uninstall.ps1 -RemoveData  # full wipe
```
Installer auto-cleans Start Menu shortcut and refuses while app is running.

---

## 🤝 Contributing

```powershell
.\scripts\verify.ps1          # gofmt + vet + build + tests + web gates
```

Maintainers can follow the [release checklist](docs/release.md) to build and sign packages.

See the [contributor guide](CONTRIBUTING.md) and [architecture notes](docs/architecture.md). The desktop [workbench](web/src/workbench) defines its colors and spacing in [app.css](web/src/workbench/app.css).

---

## 📄 License

MIT — see [LICENSE](LICENSE). Third-party analyzers keep their licenses — see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

---

<p align="center"><sub>Built for Windows. Audited for hostile corpora, tabular-nums, sticky glass headers, and 0 horizontal scroll at 320px.</sub></p>
