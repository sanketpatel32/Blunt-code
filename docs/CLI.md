# Blunt Code CLI Reference Manual

Use `bluntcode [path]` to open the Windows app. Launching it again brings the existing window forward. To use the installed binary from any PowerShell directory, run `$env:Path = "$env:LOCALAPPDATA\Programs\BluntCode;$env:Path"` for that session.

`bluntcode --no-browser [--port 0]` runs only the loopback server. The default port is 8787. Port 0 chooses a free port. Keep the sign-in link private and press Ctrl+C to stop the server.

When the desktop owns the database, supported scan options are forwarded to its server. Close the desktop before running a command that requires exclusive access.

---

## Command Quick Reference

| Command | Category | Description |
| :--- | :--- | :--- |
| `bluntcode scan <path>` | CI & Scans | Run automated code security & quality scans with CI exit codes |
| `bluntcode prune <path>` | CI & Scans | Retain the last N completed scans for a workspace |
| `bluntcode workspace <cmd>` | Management | Register, inspect, list, tag, or delete workspaces |
| `bluntcode findings <cmd>` | Inspection | Search across findings, list scan issues, preview source code |
| `bluntcode report <target>` | Exporters | Export audit reports in Markdown, SARIF, HTML, JSON, CSV, JSONL |
| `bluntcode history <cmd>` | Audit Trail | Trace past scans and compare two scans for regressions |
| `bluntcode suppress <cmd>` | Triage | Suppress false positives forever by fingerprint hash |
| `bluntcode rules <cmd>` | Configuration | View/set path exclusion globs and toggle analyzer rules |
| `bluntcode tools <cmd>` | Toolchain | List, install, repair, and update hermetic analyzer binaries |
| `bluntcode pentest probe` | DAST | Dynamic HTTP security header, TLS, and vulnerability probe |
| `bluntcode stats / risk` | Metrics | Calculate global/workspace statistics, weighted risk score (A–D grade), trends |
| `bluntcode doctor / update` | System | Run environment health checks, auto-repair, check updates |
| `bluntcode auth <cmd>` | Integrations | Store, inspect, or remove forge credentials without printing tokens |
| `bluntcode mcp` | Local MCP | Claim and verify project issues over stdio |
| `bluntcode agent / llm` | AI Agents | Machine-readable defaults and developer documentation for agents |
| `bluntcode cli [command]` | Built-in Docs | Built-in CLI reference manual and syntax helper |

---

## Exit Codes

All Blunt Code commands return deterministic exit codes suitable for CI/CD automation:

- `0` — The scan completed and passed the configured gates. Findings below the threshold can remain.
- `1` — **Gate Tripped**: Findings tripped `--fail-on` or `--max-findings` on an otherwise-complete scan.
- `2` — **Usage / Flag Error**: Missing required arguments, invalid flag value, an invalid path argument, or an unresolvable `--baseline`.
- `3` — **Operational Failure / Incomplete Coverage**: The scan failed, timed out, was interrupted, ended in `completed_with_warnings` (some analyzers failed or ran degraded), or could not start/persist its result. Zero findings from an incomplete scan never read as a pass.
- `4` — **Cancelled**: The user cancelled the scan (single `Ctrl+C` graceful stop).
- `130` — **Forced Interrupt**: A second `Ctrl+C` pressed while the first was still being handled.

---

## 1. Automated Scans (`bluntcode scan`)

Run static code analysis on a project directory.

```bash
bluntcode scan <path> [options]
```

### Flags
- `--profile local|quick|standard|deep|pentest`: Analyzer depth (default: `standard`).
  - `local` includes [project structure](analyzers.md#project-structure), source, secret and static checks offline.
  - `quick`: Fast lint pass only (Ruff, Biome).
  - `standard`: Adds Semgrep, Gitleaks, source checks, project structure, the static pentest pattern pass, license-scan, and the built-in secrets/todo scans.
  - `deep`: The full catalog — everything in standard plus OSV (dependency CVEs), Trivy (containers), Checkov (IaC), [duplicate blocks and complexity checks](analyzers.md#duplicate-code-and-complexity).
  - `pentest`: Everything in deep, plus the `dast-probe` analyzer: a live HTTP probe (security headers, CSP, CORS origin reflection, banner leaks, exposed sensitive paths) of the URL given with `--target`. Without `--target` the probe is skipped and the scan is static-only.
- `--target <url>`: Pentest profile only. The running app the DAST probe requests; only that host is contacted (cross-host redirects are refused), and offline mode accepts loopback targets only.
- `--fail-on <severity+>`: Trips exit code 1 if findings remain at or above severity (e.g. `critical`, `high+`, `medium+`, `low+`).
- `--max-findings N`: Trips exit code 1 if total non-suppressed findings exceed N.
- `--baseline <id-or-sarif>`: Compares findings against a baseline scan ID or SARIF file; only trips gate on **new** findings.
- `--format text|json|github|sarif|csv|jsonl|markdown|diagnostics`: Output document format (default: `text`).
- `--output <file>`: Write document to destination file instead of stdout.
- `--incremental`: Reuses previous scan findings for files whose content hashes have not changed.
- `--jobs N`: Run up to N analyzers concurrently (default: `3`).
- `--watch`: Rescan on changes to selected files and discovered dependency inputs, including lockfiles. Close the desktop app before starting a terminal watcher. Use `--watch-poll 500ms --watch-quiet 750ms` for faster feedback on small projects. Defaults are 2s and 1.5s.
- `--format diagnostics`: Write one JSON snapshot per scan to stdout. Incompatible with `--json` and `--output` (see [editor diagnostics](#editor-diagnostics)).
- `--quiet`: Suppress analyzer progress lines on stderr.
- `--json`: Print compact JSON summary block.

### Editor diagnostics

Install Blunt Code 0.69 or newer and [download bluntcode.vsix](https://github.com/sanketpatel32/Blunt-code/releases/latest/download/bluntcode.vsix). In VS Code or Cursor run **Extensions: Install from VSIX…** and select that file. Open a trusted local folder. For a portable CLI set `bluntcode.executable` in user settings to the full executable path.

- **Blunt Code: Check Current File for Secrets** lists possible credentials in the current editor, including unsaved changes. Select a result to jump to its location. Values stay out of the list.
- **Blunt Code: Copy Selection with Secrets Masked** checks the whole file and copies one selection. Each selected part of a sensitive line becomes `***`, including selections inside private key blocks. If nothing matches, confirm before copying the selection unchanged. A failed check or a change to the selection or document cancels the copy. Review the result before sharing. Detection can miss secrets.
- **Blunt Code: Show Workflow Job Order** groups jobs in the active GitHub Actions buffer by dependency stage. Search job IDs or prerequisites, then select a job to jump to its source. Open the repository root as the workspace folder.
- **Blunt Code: Remove an Identical Config Entry** offers adjacent, identically spelled scalar entries in JSON, JSONC, YAML and dotenv. Choose one pair to remove the earlier line. The editor checks the proposed buffer first and cancels if the document changes, validation fails or the expected rule counts do not match. It does not call Save. Normal editor auto-save settings still apply. Use Undo to reverse the edit.
- **Blunt Code: Check Current File Without Saving** previews the current file in a trusted local folder, including unsaved edits. Pick an issue to jump to its line. The preview runs only on request and leaves the Problems list and project history intact. Results expire if the editor text changes.
- **Blunt Code: Choose a Saved Scan** lists successful full scans from the last 50 finished full scans, newest first. Search by date, profile or ID. Opening a result pauses automatic scanning. Cancelling leaves the current view unchanged. To compare saved scans, open the older one, pin it with **Toggle New Findings Since This Scan**, then open a newer one from the same folder and profile.
- **Blunt Code: Filter Findings by File** lists files by matching count. Pick one to narrow Problems, search and copying. Choose **All files** to reset the filter. It stays active across scans of the same folder until you reset it or stop.
- **Blunt Code: Copy Selected Findings for Agent** lets you select individual visible findings. Confirm to copy references with the scan ID and selected count. Cancelling or receiving a newer scan while you choose leaves the clipboard unchanged.
- **Blunt Code: Open Last Scan Without Scanning** pauses automatic scans and reads the latest full scan from local history. The status bar labels it saved. Hover to check the profile and time. The source may have changed since then.
- **Blunt Code: Pause Scanning on Save** cancels queued automatic scans and keeps markers. A running scan can finish. Use **Start Scanning on Save** to resume. Editor scans run one analyzer at a time by default. Adjust `bluntcode.maxJobs` from 1 to 3.
- **Blunt Code: Toggle New Findings Since This Scan** pins the current fingerprints for this session. Only findings absent from the pinned set appear in Problems, search and copied results. The first view is usually empty. Use the command again to show everything. Switching folder or profile, stopping or reloading clears the baseline.
- **Blunt Code: Find and Open Issue** lists visible findings by severity. Type a file name, rule, analyzer or title and press Enter to jump to the location.
- **Blunt Code: Scan Folder** runs one offline incremental scan. In multi-root workspaces pick one folder. Open Problems with Ctrl+Shift+M. The status bar shows visible and total findings. Hover for duration and, when available, new and fixed counts.
- **Blunt Code: Start Scanning on Save** scans immediately and again after editor saves, creates, renames and deletes. It groups rapid changes. Set `bluntcode.saveDelay` in milliseconds (default 750) and `bluntcode.minimumSeverity` from `info` to `critical`. Filters affect the editor only.
- **Blunt Code: Copy Findings for Agent** copies the last successful scan ID and visible paths, positions, severities, analyzer/rule IDs and fingerprints. Review names before sharing. No clipboard data is sent automatically.
- **Blunt Code: Stop Scanning and Clear Problems** stops scheduling checks and clears markers. A running scan can finish in local history. Scanning on save lasts for this session. Unsaved edits are not scanned. If a scan fails, the status shows incomplete and previous markers remain until a successful scan or a stop.

To preview a buffer from a terminal, pipe UTF-8 text to `bluntcode findings check-buffer <relative-path>`. For example, in PowerShell or Bash:

```sh
echo '{"port":3000,"port":4000}' | bluntcode findings check-buffer settings.json
```

For secrets only, pipe the entire file through stdin. In Bash, run `bluntcode findings check-buffer config.js --secrets < config.js`. The command works on unfinished files and includes matches with inline ignores. It reads up to 1 MiB of UTF-8 and accepts up to 50 detector matches. Incomplete checks exit 3 with no result.

The JSON has state `secret_preview`. Each entry in `diagnostics` gives a rule, title, severity and one-based line and Unicode column. The `masked_lines` array lists one-based lines to hide when copying. It can include more lines than the diagnostics, such as key bodies, repeated values and authorization headers. Neither source text nor value prefixes are returned. No scan is saved.

To preview a [GitHub Actions workflow](analyzers.md#github-actions-workflows) in PowerShell, run the following from the repository root.

```powershell
Get-Content -Raw .github/workflows/ci.yml | bluntcode findings check-buffer .github/workflows/ci.yml --workflow-plan
```

In Bash, use `bluntcode findings check-buffer .github/workflows/ci.yml --workflow-plan < .github/workflows/ci.yml`. The JSON result has state `workflow_plan` and a `jobs` array. Each job includes `id`, `line`, `stage` and `needs`. Stage 1 has no dependencies. Later jobs follow their deepest prerequisite. The plan omits command text and environment values. It requires a single workflow with ordinary literal job IDs and dependencies. Exit 3 means no plan was produced. Omit `--workflow-plan` to see individual diagnostics.

The path selects the dialect. The command reads stdin only, with a 2 MiB limit. In the default preview mode it checks GitHub Actions workflows, conflicts, JSON manifests and duplicate JSON, JSONC, YAML or dotenv entries. It never loads project history or runs external tools. A successful preview returns exit 0 even with findings, `state: "preview"` and an empty scan ID. Exit 2 indicates incorrect usage and exit 3 indicates an incomplete preview. This is a subset of Local checks. Run a project scan to verify a fix.

Diagnostics from built-in source, structure and duplication checks may include a `hint`. Duplicate entries and blocks can also include `first_file` and `first_line`, which the editor links under the issue in Problems.

To read saved diagnostics without a fresh scan, use `bluntcode findings diagnostics .` or `bluntcode findings diagnostics . --scan <id>`. Both require the exact workspace folder and a completed full scan. The command returns the same diagnostic JSON with `finished_at` and current suppressions. It refuses an incomplete latest full scan, a diff scan or a different project’s ID. It never verifies edits made after the scan.

For example, list recent IDs, show the ten most severe matches and inspect one rule in a file.

```bash
bluntcode trends . --limit 10 --json
bluntcode findings diagnostics . --severity medium+ --limit 10
bluntcode findings diagnostics . --file "app config.yaml" --analyzer correctness --rule duplicate-yaml-key
```

Combine filters with `--scan <id>`. File paths are relative to the project root. File, analyzer and rule matches are exact. Severity accepts a comma-separated list or a threshold such as `high+`. A positive `--limit` sorts matches by severity, then file and line. `matched_diagnostics` counts usable locations after filtering and before the limit. `truncated` tells you whether the limit omitted any. `total_findings`, analyzer states and comparison counts still describe the full scan.

The extension runs a short CLI process per scan and can use a running desktop app. For changes outside the editor, run a terminal watcher separately with the app closed.

```bash
bluntcode scan . --profile local --incremental --watch --format diagnostics
```

Read stdout line by line. Keep stderr separate. Each snapshot has `scan_id`, `state`, `timed_out`, `profile`, `duration_ms`, `analyzers` (ID to state), `comparison`, `total_findings` and `diagnostics`. Replace prior markers on a completed scan, including when `diagnostics` is empty. Each row has a relative `file`, one-based `line` and `column` (default 1), `severity`, `analyzer`, `rule`, `title` and `fingerprint`. Raw messages and metadata are omitted. Findings without a usable file path still count toward the total and gates. Use `bluntcode findings list <scan-id> --json` for the full list. Check coverage before treating an empty list as clean. Ctrl+C stops the watcher.

### Examples
```bash
# Standard local scan
bluntcode scan .

# CI gate for GitHub Actions failing on high/critical findings
bluntcode scan . --fail-on high+ --format github

# Export SARIF for GitHub Code Scanning
bluntcode scan . --format sarif --output audit.sarif

# Watch mode during local development
bluntcode scan . --watch --profile quick
```

---

## 2. Workspace Management (`bluntcode workspace`)

Manage registered projects, metadata, directories, and tags.

```bash
bluntcode workspace list [--json]
bluntcode workspace add <path> [--name <name>] [--profile local|quick|standard|deep|pentest] [--trust-repo-config] [--json]
bluntcode workspace show <id|path> [--json]
bluntcode workspace tree <id|path> [--path <subpath>] [--json]
bluntcode workspace tags <id|path> [--set "tag1,tag2"] [--json]
bluntcode workspace delete <id|path> [--json]
bluntcode workspace trust-config <id|path> on|off [--json]
```

`trust-config` (and `add --trust-repo-config`) is a **trust decision**, off by default.
Off, every external analyzer runs with Blunt Code-owned configuration and ignores the
config files the scanned repository ships (`.gitleaks.toml`, `.gitleaksignore`, `trivy.yaml`,
`.trivyignore`, `trivy-secret.yaml`, `.checkov.yaml`, `osv-scanner.toml`, `ruff.toml` /
`pyproject.toml`, `biome.json`). On, those files are honored and can disable rules or exclude
paths from the audit, so only enable it for repositories whose config you control.

### Examples
```bash
# Register a workspace
bluntcode workspace add . --name my-service

# Assign tags
bluntcode workspace tags my-service --set "backend,security,go"

# Inspect file tree and exclusions
bluntcode workspace tree my-service --path src
```

---

## 3. Findings & Code Inspection (`bluntcode findings`)

Search, list, and preview source snippets for any finding.

```bash
# Search across all workspaces or a specific workspace
bluntcode findings search <query> [--workspace <id|path>] [--severity <sev>] [--limit N] [--json]

# List findings for a scan or workspace
bluntcode findings list <scan-id|path> [--severity <sev>] [--format text|json|jsonl|csv] [--output <file>]

# Preview source snippet around a finding
bluntcode findings preview <scan-id> <finding-id> [--lines N] [--json]
```

### Examples
```bash
# Search for hardcoded secrets
bluntcode findings search "AWS" --severity critical

# Export findings to CSV
bluntcode findings list . --format csv --output findings.csv

# Preview code snippet with line numbers
bluntcode findings preview 99479be6... df7e5ede... --lines 5
```

---

## 4. Report Exporter (`bluntcode report`)

Exports a full audit report for any scan in standard formats.

```bash
bluntcode report <scan-id|workspace-path> [--format md|sarif|html|json|csv|jsonl] [--output <file>]
```

### Supported Formats
- `md` / `markdown`: Human-readable Markdown report (default).
- `sarif`: OASIS SARIF 2.1.0 log for GitHub Code Scanning and IDEs.
- `html`: Self-contained interactive HTML executive audit report.
- `json`: Complete structured report payload.
- `csv`: Comma-separated spreadsheet with UTF-8 BOM.
- `jsonl`: Newline-delimited JSON stream for log pipelines and `jq`.

---

## 5. Scan History & Diff (`bluntcode history`)

Trace historical runs and compare scans for regressions.

```bash
# List historical scans
bluntcode history [workspace-id|path] [--limit N] [--json]

# Compare two scans (new, fixed, persistent)
bluntcode history compare <scan-1-id> <scan-2-id> [--json]

# Delete a scan record
bluntcode history delete <scan-id> [--json]
```

---

## 6. Suppressions (`bluntcode suppress`)

Suppress false positives forever by SHA-256 fingerprint hash.

```bash
# List suppressions
bluntcode suppress list <workspace> [--json|--csv]

# Suppress a finding
bluntcode suppress add <workspace> --fingerprint <hash> [--reason <text>]

# Remove a suppression
bluntcode suppress remove <workspace> --fingerprint <hash>

# Batch import suppressions from CSV
bluntcode suppress import <workspace> <csv-file>
```

---

## 7. Rules & Overrides (`bluntcode rules`)

Configure path exclusion overrides and toggle individual analyzer rules.

```bash
# List rules and overrides
bluntcode rules list <workspace> [--json]

# Disable / enable rule pattern
bluntcode rules disable <workspace> "test/**"
bluntcode rules enable <workspace> "test/**"

# Set path exclusion overrides
bluntcode rules overrides <workspace> --set "dist/**,build/**,node_modules/**"
```

---

## 8. Managed Analyzer Toolchain (`bluntcode tools`)

Inspect and manage hermetic analyzer binaries.

```bash
bluntcode tools list [--json]
bluntcode tools install <tool-id>
bluntcode tools repair <tool-id>
bluntcode tools update <tool-id>
```

---

## 9. Dynamic Pentest Probing (`bluntcode pentest`)

Perform dynamic DAST probing against HTTP endpoints.

```bash
bluntcode pentest probe <url> [options]
```

### Flags
- `--scope standard|full|spider`: Probe depth (default: `standard`).
- `--auth-mode bearer|basic|cookie`: Authentication mode.
- `--auth-token <credentials>`: Token, credentials, or cookie string. Only sent to `https://` targets; combining it with an `http://` target is refused.
- `--insecure`: Skip TLS certificate verification for this probe (self-signed local or staging targets you control). Verification is on by default; a failed verification is reported as `dast.tls.untrusted-certificate` before any request or credential is sent.
- `--allow-private`: Allow private-network and link-local targets (see below).
- `--json`: Output complete structured JSON audit results.

### Target policy
The probe checks the address of every connection it opens (after DNS resolution, including same-host redirects), not just the URL text:

| Destination | Default | Opt-in |
| --- | --- | --- |
| Public addresses | Allowed | - |
| Loopback (`127.0.0.0/8`, `::1`, `localhost`) | Allowed | - |
| Private and link-local (`10/8`, `172.16/12`, `192.168/16`, `100.64/10`, `169.254/16`, `fc00::/7`, `fe80::/10`) | Refused | `--allow-private` on the CLI; `BLUNTCODE_PENTEST_ALLOW_PRIVATE=1` in the environment of `bluntcode` for the web UI / API |
| Cloud metadata (`169.254.169.254`, `169.254.170.2`, `169.254.170.23`, `100.100.100.200`, `fd00:ec2::254`, `metadata.google.internal`), unspecified, multicast, broadcast, reserved | Always refused | - |

The API opt-in is read only from the server's environment; the request body cannot enable it. Environment HTTP proxies are not used by the probe.

---

## 10. Metrics, Trends & Risk (`bluntcode stats`)

Calculate aggregate figures, weighted risk scores (unbounded with letter grades A–D: A 0–4, B 5–19, C 20–49, D 50+), and historical trendlines.

```bash
# Global statistics across all workspaces
bluntcode stats [--json]

# Workspace-specific summary
bluntcode stats <workspace> [--json]

# Severity trendline over time
bluntcode trends <workspace> [--limit N] [--json]

# Weighted risk assessment and risk grade (A-D)
bluntcode risk <workspace> [--json]
```

---

## 11. Diagnostics & Updates

```bash
# Diagnose system environment and tool installations
bluntcode doctor [--fix] [--json]

# Print resolved directory paths and configurations
bluntcode config [--json]

# Check for latest Blunt Code release
bluntcode update check [--json]
```

---

## 12. Forge Authentication (`bluntcode auth`)

Forge credentials are used by pull-request integrations. Tokens are read from stdin only,
never from command-line arguments, and `status` prints only source and credential kind.

```powershell
# GitHub token
$env:GH_PAT | bluntcode auth login github

# Bitbucket user API token (REST Basic uses the account email)
$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com

# Bitbucket repository/workspace access token (no user identity)
$env:BB_ACCESS_TOKEN | bluntcode auth login bitbucket

# Inspect or remove Blunt Code's stored vault credential
bluntcode auth status [github|bitbucket]
bluntcode auth logout github
```

Resolution order is environment -> encrypted vault -> `gh` (GitHub only) -> Git Credential
Manager -> anonymous. Environment variables are `GH_TOKEN` then `GITHUB_TOKEN`;
for Bitbucket either `BITBUCKET_EMAIL` + `BITBUCKET_API_TOKEN` or `BITBUCKET_ACCESS_TOKEN`.
The vault is Windows-only and is skipped elsewhere. Bitbucket GCM is repo-aware: because the
helper does not label OAuth and Basic credential shapes, a candidate is used only after a
read-only check of the linked repository and one bounded pull-request page. Without a linked
repository, `auth status` does not claim it; see `docs/auth-bitbucket-gcm.md`.

Credential validation starts with a repository request against the linked repository; ambiguous
Bitbucket GCM candidates also require the bounded pull-request read described above. Identity is a
separate optional capability; Bitbucket repository/workspace access tokens have no user identity,
so Mine/Review filters are hidden when identity is unavailable.

For `bluntcode pr list | scan`, the summary comment, and `bluntcode hook`, see
[pr-review.md](pr-review.md).

---

## 13. AI Agent Integration (`bluntcode agent`)

### Agent setup

`bluntcode agent status` checks the current PATH, client executables and installed skill files. A current skill matches the embedded copy. Start a new session to refresh the client's catalog.

```sh
bluntcode agent setup --client antigravity --workspace . --dry-run
bluntcode agent setup --client antigravity --workspace .
agy mcp list
```

- Use `--client codex` for Codex and check `codex mcp list`. Without `--workspace`, setup installs only the [skill files](../README.md#for-ai-agents). It preserves matching files and stops if they differ. Move a customized folder to a safe location before updating.
- With `--workspace`, setup calls the selected client's CLI to add or update a user-level server named `bluntcode-<project hash>`. The server uses this executable, one absolute project directory and the offline local profile. It may be visible from other projects in that client. Repeat setup if the executable moves. T3 Code users can instead register the [stdio configuration](../README.md#local-coding-agents-over-mcp) at project scope.
- Optional `--path` adds the standard Windows install directory to the user PATH. Sign out and back in if a new terminal still has the old environment. On Linux it creates `~/.local/bin/bluntcode`. Include that directory in your shell PATH.
- To disconnect, run `codex mcp remove <name>` or `agy mcp remove <name>` with the exact name from the client list. To uninstall the skill, remove only its installed folder after saving any changes. Remove the PATH entry or Linux link separately if setup added it.

### Local MCP tools

`bluntcode mcp --workspace <directory> [--profile local|quick|standard|deep]` speaks MCP over standard input and output. Use a separate connection per agent and allow up to five minutes per scan. Only `local` guarantees built-in offline checks. See the [client configuration](../README.md#local-coding-agents-over-mcp).

| Tool | When to use it |
| --- | --- |
| `scan` | Save a scan and return coverage, the total finding count and up to 20 grouped issues. Set `incremental: true` to reuse compatible results. Check `reused_files` in the response. |
| `list_findings` | Page through each unsuppressed occurrence, including active claims. |
| `list_issues` | Group by fingerprint and hide reserved files. Set `claimable_only: true` to focus on issues eligible for verification. |
| `list_claims` | Show active file reservations across profiles, their fingerprints, expiry times and whether each belongs to this connection (`mine`). |
| `claim_issue` | Reserve an issue and its file for 30 minutes. Pass a fingerprint or filter by `file`, `analyzer` or `severity`. Pass `scan_id` to reject a stale queue. Repeat to renew. |
| `check_fix` | Preview the claimed file by fingerprint and renew its lease. No report is saved. Source checks return `ready` or `still_present`. Changed linter files return `needs_scan`. Other possible results are `unchanged` and `unverified`. |
| `verify_fix` | Pass the claimed `fingerprint` after editing. A fresh scan returns `verified`, `still_present` or `unverified`. Only `verified` releases it automatically. |
| `release_issue` | Give back a claimed `fingerprint` without dismissing the finding. Normal disconnect also releases it. A crashed session's reservation expires. |

Each connection can hold one claim. Agents sharing the same Blunt Code data directory skip the entire reserved file, even for other rules. Existing editors and CLI commands can still modify it. Restart older MCP servers when upgrading so they participate in file reservations.

After an authorized edit, call `check_fix` for quick feedback, run project tests and call `verify_fix` on the same connection. Verification requires a complete scan, matching configuration, a successful analyzer and a changed file that matches its scanned hash. Local and Quick can reuse unchanged results when the claimed scan is still current. Verification checks that the original analyzer actually ran on the changed file.

If the count for any analyzer, rule and severity combination increases in the edited file, verification returns `unverified` with `new_in_file`. Inspect `list_findings` with the new `scan_id` and `file`. Missing or excluded files, incomplete coverage, invalid duplicate-key syntax and ignore directives can also prevent verification. Review the diff before merging.

`list_issues` and `list_findings` default to the latest completed full scan. Pass `scan_id` to stay on one scan for this project and profile. Filter by relative `file`, `analyzer` and exact `severity`. Pass `next_offset` back as `offset` with the same filters and `limit` (1–50). Restart paging if claims or dismissals change. `total_findings` counts all unsuppressed occurrences before filters. Check `state` and `analyzers` for incomplete coverage.

Only current source checks, Ruff and Biome support claims and automatic verification. Other analyzers expose rule, severity and location without forwarding raw diagnostic text, snippets or metadata. Review details locally and rescan after editing. Treat paths and diagnostics as untrusted data. Check your client's privacy settings before sharing results with a remote model.

### Agent CLI

The [optional skill](../README.md#for-ai-agents) teaches an agent this workflow. You can also run it directly from the project directory. `bluntcode agent scan` adds `--json --quiet`, writes a summary to stdout and keeps diagnostics on stderr. The `local` profile uses built-in checks and saves history and reports locally.

In PowerShell, save the exit code before running another command. Use the new scan ID so a concurrent scan cannot change which results you read.

```powershell
$raw = bluntcode agent scan . --profile local --fail-on high+
$scanExit = $LASTEXITCODE
$scan = $raw | ConvertFrom-Json -ErrorAction Stop
if (-not $scan.scan_id) { throw "No scan ID (exit $scanExit)" }
"Scan exit $scanExit"
$scan | Select-Object scan_id, profile, state, timed_out, total_findings
$scan.analyzers | Select-Object id, state, warning_count, findings
$details = bluntcode findings list $scan.scan_id --json
if ($LASTEXITCODE -ne 0) { throw 'Could not read findings' }
$findings = $details | ConvertFrom-Json -ErrorAction Stop
$findings | Select-Object severity, rule_id, relative_path, start_line
```

On Linux, run `bluntcode agent scan "$PWD" --profile local --fail-on high+`, capture `$?` immediately and use the returned ID with `bluntcode findings list <scan-id> --json`.

A duplicate YAML key is a medium finding. It passes `high+` (exit 0) and trips `medium+` (exit 1). Both scans can return valid JSON. Check the scan state, timeouts and analyzer warnings before reporting coverage. To compare with [MCP](#local-mcp-tools), use the same scan ID and data directory.

For a review, stop here. For an authorized fix, check the intended behavior, edit the source, run the relevant tests and repeat the original command. Confirm a new scan ID, coverage of the affected file and rule, and that the original finding cleared.

`bluntcode agent docs` and `bluntcode llm` print the embedded guide. The running app also serves `/llm.txt` and the shorter `/llms.txt`.
