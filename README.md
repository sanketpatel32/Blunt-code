<p align="center">
  <img src="https://github.com/sanketpatel32/Blunt-code/raw/main/web/public/bluntcode-mark.svg" alt="Blunt Code mark" width="96" />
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
  <a href="https://github.com/sanketpatel32/Blunt-code/raw/main/marketing/market-video.mp4">Video</a> ·
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#features">Features</a> ·
  <a href="#for-ai-agents">Agent skill</a> ·
  <a href="#local-coding-agents-over-mcp">MCP</a> ·
  <a href="#cli">CLI</a> ·
  <a href="#analyzers-and-profiles">Analyzers</a> ·
  <a href="#privacy">Privacy</a> ·
  <a href="docs/ci.md">CI guide</a> ·
  <a href="https://github.com/sanketpatel32/Blunt-code/blob/main/CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  <a href="https://github.com/sanketpatel32/Blunt-code/raw/main/marketing/market-video.mp4">
    <img src="https://github.com/sanketpatel32/Blunt-code/raw/main/marketing/market-video-poster.jpg" alt="Blunt Code 35-second product tour" width="720" />
  </a><br/>
  <sub><strong>Watch the 35-second tour</strong> — scan to graded risk board, all on your machine. <a href="https://github.com/sanketpatel32/Blunt-code/raw/main/marketing/market-video.mp4">Direct link</a></sub>
</p>

---

## Install

**Windows 10 or 11, 64-bit.** Open [the latest release](https://github.com/sanketpatel32/Blunt-code/releases/latest) and download [install.cmd](https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install.cmd). Run it once, then open **Blunt Code** from Start. A terminal opens during setup. The app opens its own window and closes its local server when you close that window.

Prefer a portable copy? [Verify and extract the ZIP](#portable-zip-windows), then double-click `bluntcode.exe`. For Linux, use the [headless CLI](#linux-amd64-headless-cli).

### Install from a terminal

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
Start-Process ".\BluntCode\$($pkg.BaseName)\bluntcode.exe"
```

### Linux AMD64 (headless CLI)

Published releases also include `BluntCode-X.Y.Z-linux-amd64.tar.gz` with checksum sidecars for headless CI scans. See [Linux package CI templates](docs/ci.md#linux-package-ci-templates) and [platform availability](#analyzers-and-profiles).

### From source

Use Go 1.27.5 or newer and Node.js 26 (the version used in CI). See [build requirements](https://github.com/sanketpatel32/Blunt-code/blob/main/CONTRIBUTING.md).

```powershell
git clone https://github.com/sanketpatel32/Blunt-code.git
Set-Location Blunt-code
.\scripts\build.ps1
.\bluntcode.exe
```

---

## Quick start

1. Choose **Add project** and select a folder. Blunt Code reads your files and stores its results outside the project.
2. Choose **Scan project → Local** for a first pass without downloads. Review **Files** to adjust the selection and **Tools** to see which checks will run.
3. Open **Review issues** to inspect the source line and suggested fix. Queue decisions stay in that tab. They do not edit source files or suppress future findings.
4. Choose **Deep** to find duplicate blocks, complex functions, vulnerable dependencies and infrastructure mistakes. Check the download estimate before starting. See [all profiles](#profiles).

**Upgrading from SonarQube?** Deep and Security now use built-in duplicate detection, Ruff and Biome. No Java server starts. [See what changed and how to free old disk space](docs/analyzers.md#upgrading-from-sonarqube).

**Keyboard shortcuts:** `Ctrl+K` search or pick a project · `Ctrl+,` Settings · in the review queue: `J`/`K` next or previous issue · `R` fix · `N` clear · `S` skip · `E` open in editor.

---

## VS Code and Cursor

[Download the Blunt Code extension](https://github.com/sanketpatel32/Blunt-code/releases/latest/download/bluntcode.vsix). Choose **Extensions: Install from VSIX…** in the Command Palette, then open a trusted local project. The extension uses the installed Blunt Code CLI.

Run **Blunt Code: Scan Folder** for one check or **Blunt Code: Start Scanning on Save** for continuous checks. Select a finding in **Problems** to jump to the line. **Copy Findings for Agent** puts the scan ID and visible finding references on your clipboard.

**Before saving**, run **Blunt Code: Check Current File Without Saving** to preview merge conflicts, duplicate configuration entries and JSON manifest errors. Choose a result to jump to the line. The preview stays local and does not create a scan record. For project-wide checks such as import capitalization and Go cleanup mistakes, run a Local scan.

**Check GitHub Actions locally.** Open a workflow in a trusted project and run **Blunt Code: Show Workflow Job Order**. Pick a job to jump to its definition. **Check Current File Without Saving** catches missing dependencies, cycles and [other workflow mistakes](docs/analyzers.md#github-actions-workflows) without running the workflow.

**Clean up duplicate settings.** Run **Blunt Code: Remove an Identical Config Entry**. Choose a proposed line removal or press Esc to cancel. Blunt Code rechecks the proposed text and leaves conflicting values alone.

**Review without rescanning.** Run **Blunt Code: Open Last Scan Without Scanning** or `bluntcode findings diagnostics .`. Check the saved timestamp before relying on a location. **Find and Open Issue** searches by file, title, analyzer or rule. **Toggle New Findings Since This Scan** hides existing findings until you toggle it off. **Pause Scanning on Save** keeps markers visible.

**Compare two saved scans.** Use **Choose a Saved Scan** to open an older result. Run **Toggle New Findings Since This Scan** and choose a newer scan from the same folder and profile. **Filter Findings by File** narrows Problems to one file. Use **Copy Selected Findings for Agent** to share only the references you pick.

For a short terminal review, `bluntcode findings diagnostics . --severity medium+ --limit 10` reads the saved result without starting any analyzers.

For other editors, run `bluntcode scan . --profile local --incremental --watch --format diagnostics`. [Editor setup and output format](docs/CLI.md#editor-diagnostics)

---

## Features

| Area | What you get |
|---|---|
| **Private by design** | Loopback-only server (`127.0.0.1`), per-launch bearer auth, zero telemetry (bundled analyzers' telemetry off too), opt-in update check, local SQLite at `%LOCALAPPDATA%\BluntCode\bluntcode.db` |
| **15 analyzers, 5 profiles** | Built-in source checks, project structure, secrets, static pentest, TODO/FIXME, and license scanners, plus managed Ruff, Biome, Gitleaks, Semgrep, OSV Scanner, Trivy, Checkov, built-in duplicate detection, and live DAST probing |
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

> Full release history is in [CHANGELOG.md](https://github.com/sanketpatel32/Blunt-code/blob/main/CHANGELOG.md).
</details>

---

## For AI agents

Use the [Blunt Code skill](https://github.com/sanketpatel32/Blunt-code/tree/main/skills/bluntcode) to run checks from a terminal and verify fixes. It works without MCP. Use [MCP](#local-coding-agents-over-mcp) when several agents need to reserve different issues.

[Install Blunt Code](#install) and open a terminal in your project. See [CLI setup](#cli) if the command isn't on your PATH. Choose `codex` or `antigravity` and preview the changes first.

```sh
bluntcode agent status
bluntcode agent setup --client codex --dry-run
bluntcode agent setup --client codex
```

Setup installs the embedded skill offline. Add `--workspace .` to register a local MCP server for this project in the client's user settings. Add `--path` to put the standard Windows installation on your user PATH or create a Linux link in `~/.local/bin`. See [setup and removal](docs/CLI.md#agent-setup) for details.

For manual installation, [download the skill ZIP](https://github.com/sanketpatel32/Blunt-code/releases/latest/download/bluntcode-skill.zip) and extract the whole `bluntcode` folder to the location below. Start a fresh agent session after either installation method.

| Client | Installed skill file |
|---|---|
| Codex | `~/.agents/skills/bluntcode/SKILL.md` |
| Antigravity CLI (Helium) | `~/.gemini/antigravity-cli/skills/bluntcode/SKILL.md` |

Try a read-only review first.

> Use $bluntcode to scan this project offline. Report the checks that ran and list findings by file and line. Leave my files unchanged.

For a targeted fix, specify the issue and the intended behavior. Ask the agent to run the relevant tests and repeat the same scan. The [terminal walkthrough](docs/CLI.md#agent-cli) shows how to check the results yourself.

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

Try asking your agent to “Claim one source issue in this project, fix it and preview the edit with check_fix. Run the relevant tests, then verify the fix. Release the file if you can’t finish.”

Agents sharing a Blunt Code data directory reserve different files. Use `list_claims` to see which files are busy and `list_issues` with `claimable_only: true` to find available work. The reservation coordinates participating agents. You can still edit the file yourself.

`check_fix` previews an edit without starting a project scan. `verify_fix` can reuse unchanged files on Local and Quick scans. It requires a fresh check of the edited file and flags increases in findings there before releasing the claim.

The default `local` profile runs source, project structure, secrets and static security checks offline. Append `"--profile", "quick"` for Ruff and Biome, or choose `standard` or `deep` for broader checks. These profiles may download tools or contact external services. Each server is limited to one directory and one profile. The agent uses its own permissions to edit files and run tests.

Use `list_findings` for every unsuppressed occurrence, including work another agent has claimed. Use `list_issues` for the grouped queue. Only issues marked `claimable` support automatic verification. See the [tool reference](docs/CLI.md#local-mcp-tools) for filters, coverage and privacy.

## CLI

The same executable handles desktop launches, CLI scans and MCP. The Windows installer leaves `PATH` unchanged. To use the examples in the current PowerShell session, run this once.

```powershell
$env:Path = "$env:LOCALAPPDATA\Programs\BluntCode;$env:Path"
bluntcode --version
bluntcode agent scan . --profile local
```

For a portable copy, use `.\bluntcode.exe` from its folder. While the app is open, `bluntcode scan` forwards supported options to the running instance.

For future Windows sessions, use [agent setup](#for-ai-agents) with `--path` or add the installed folder to your user PATH manually.

| Task | Command |
|---|---|
| Review unused code and dependencies after a Local scan | `bluntcode findings list <scan-id> --analyzer structure` |
| Print the built-in agent guide | `bluntcode agent docs` |
| Get a JSON summary without opening a window | `bluntcode agent scan . --profile local --fail-on high+` |
| Read findings from that scan | `bluntcode findings list <scan-id> --json` |
| Check a project for duplicate blocks and complex functions | `bluntcode scan . --profile deep` |
| Gate changes against the main branch | `bluntcode scan . --diff origin/main --fail-on high+` |
| Export the latest report | `bluntcode report . --format html --output report.html` |
| Inspect tools and data folders | `bluntcode config` |
| Run the local server without a window | `bluntcode --no-browser` |
| Read the built-in manual | `bluntcode cli` |

The [CLI reference](docs/CLI.md) covers flags, baselines, hooks and report formats. Server-only mode prints a private sign-in link. Keep it out of screenshots and logs. Close and restart Blunt Code to invalidate it.

**Exit codes** · `0` completed with full coverage · `1` `--fail-on`/`--max-findings` gate tripped · `2` usage error · `3` operational failure or incomplete coverage (failed, timed out, interrupted, or degraded analyzers) · `4` cancelled · `130` double Ctrl+C

**Risk score** · Weighted `critical×10 + high×5 + medium×2 + low×1` (`info` = 0), graded **A** `< 5`, **B** `< 20`, **C** `< 50`, **D** `≥ 50` (always paired with analyzer coverage; see [docs/metrics.md](docs/metrics.md)).

### In CI

- [Windows GitHub Actions workflow](docs/ci.md#a-complete-github-actions-workflow) — builds from source, isolates `LOCALAPPDATA`, and uploads reports even when the gate fails.
- [Linux package CI templates](docs/ci.md#linux-package-ci-templates) — GitHub Actions and Bitbucket Pipelines diff-gate examples using the published `linux-amd64` archive.

---

## Analyzers and profiles

Pinned versions come from [internal/tools/manifest.json](https://github.com/sanketpatel32/Blunt-code/blob/main/internal/tools/manifest.json).

| Analyzer | Type / OS | Languages & inputs | Checks |
|---|---|---|---|
| **Source checks** | Built-in (Win, Linux) | Selected text files up to 2 MiB | GitHub Actions workflow mistakes, complete Git conflict blocks, duplicate JSON, JSONC, YAML and dotenv entries, invalid syntax and non-object roots in `package.json` and `composer.json` |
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
| **Project structure** | Built-in (Win, Linux) | Go, JS/TS, private npm packages | [Go correctness, dead code, dependency usage, import casing and cycles](docs/analyzers.md#project-structure) |
| **Duplicate code** | Built-in (Win, Linux) | Python, JS/TS | [Repeated blocks of 10 or more lines](docs/analyzers.md#duplicate-code-and-complexity), with both locations |
| **DAST Probe** | Built-in (Win, Linux) | `--target <url>` | Live HTTP probe (security headers, CSP, CORS reflection, banners, exposed paths); loopback-only in offline mode |

### Profiles

| Profile | Analyzers included | Notes |
|---|---|---|
| `local` | Source checks, Project structure, Secrets, Pentest Suite | Offline, no downloads, no overall A–D grade |
| `quick` | Ruff, Biome | Fast lint pass |
| `standard` *(default)* | Ruff, Biome, Gitleaks, Semgrep, Pentest Suite, Source checks, Project structure, Secrets, TODO, License Scanner | Balanced daily scan |
| `deep` | `standard` + OSV Scanner, Trivy, Checkov, duplicate code and Ruff/Biome complexity rules | Full static/SCA/IaC pass; first run downloads tools and vuln DBs |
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

Loopback only (`127.0.0.1`), no account, no telemetry. Outbound requests are limited to tool installs, OSV/Trivy vulnerability-database downloads on deep scans, update checks (manual or opt-in), opt-in cloud AI remediation, and GitHub/Bitbucket PR review calls (nothing is posted until you preview and confirm). A live probe also contacts the target you specify. [Privacy and offline mode](docs/privacy.md) explains which requests are blocked and when loopback requests are allowed.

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

The release includes the guides below in the `docs` folder beside the executable.

| Guide | What it covers |
|---|---|
| [CLI Reference](docs/CLI.md) | Every command, flag, exit code, and output format |
| [CI Guide](docs/ci.md) | Gates, `--diff BASE`, baselines, Windows & Linux templates |
| [PR Review & Git Hooks](docs/pr-review.md) | GitHub/Bitbucket setup, auth tokens, auto-poll, `pre-commit`/`pre-push` |
| [Analyzers](docs/analyzers.md) | Platform matrix, duplicate code and complexity checks, process supervision |
| [Ignoring Findings](docs/ignoring-findings.md) | Inline ignores, suppressions, `.bluntcodeignore`, path overrides |
| [Configuration](docs/configuration.md) | Data layout, `bluntcode config`, offline mode and profiles |
| [Metrics & Risk Ledger](docs/metrics.md) | Severity mappings, counts, coverage pairing, A–D grade weights |
| [Privacy](docs/privacy.md) | Every outbound request, AI excerpt masking, PR fetch isolation, offline mode |
| [Architecture](docs/architecture.md) | System boundaries and scan lifecycle |
| [Accessibility](docs/accessibility.md) · [Release Evidence](docs/release-evidence.md) | Tested evidence and current verification scope |
| [Release Checklist](docs/release.md) | Building, signing, and publishing releases |

---

## Troubleshooting

**A terminal stays open.** Launch Blunt Code from Start after upgrading. On older Windows versions a console can briefly appear during startup. A terminal you opened yourself stays open. Use `--no-browser` only when you want a server without the app window.

**The desktop window does not open.** Check that Microsoft Edge WebView2 Runtime is installed. Run `bluntcode doctor` from PowerShell for diagnostics. If another program uses port 8787, start with `bluntcode --port 0`.


<details><summary>PowerShell blocks a saved script</summary>

`irm | iex` runs in memory without a file policy check. For `uninstall.ps1`, run `powershell -ExecutionPolicy Bypass -File .\uninstall.ps1`.
</details>
<details><summary>First scan is slow</summary>

`local` scans run immediately with no downloads. `standard`, `deep`, and `pentest` download missing managed tools on first run, and `deep`/`pentest` can also download vulnerability databases. Subsequent scans reuse cached tools and `--incremental` hashes (SHA-256 per file, invalidated on analyzer/profile/version change).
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

Close Blunt Code before uninstalling. The uninstaller removes the Start Menu shortcut and can terminate running instances.

---

## Contributing

```powershell
.\scripts\verify.ps1          # gofmt + vet + build + tests + web gates
```

Maintainers can follow the [release checklist](docs/release.md) to build and sign packages.

See the [contributor guide](https://github.com/sanketpatel32/Blunt-code/blob/main/CONTRIBUTING.md) and [architecture notes](docs/architecture.md).

---

## License

MIT — see [LICENSE](LICENSE). Third-party analyzers keep their licenses — see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

---

<p align="center"><sub>MIT licensed · Local by default · Windows 10/11 desktop app and headless Linux AMD64 CLI.</sub></p>
