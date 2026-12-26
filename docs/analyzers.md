# Analyzers

Ruff handles Python, Biome handles JavaScript/TypeScript, Semgrep supplies an
optional local ruleset, and SonarQube provides broader project analysis.

All are invoked as direct processes with separate arguments. Blunt Code does
not use a shell, does not modify user code, and records normalized results.

## Built-in source checks

Local, Standard, Deep and Security scans run the correctness analyzer on selected text files up to 2 MiB. The analyzer reads files without running project code. It reports complete Git conflict blocks, repeated keys within the same JSON object or YAML mapping, and invalid JSON syntax or non-object roots in package.json and composer.json.

YAML checks compare string keys within one mapping. Separate documents, nested mappings and list elements can reuse keys. The checker does not expand aliases or merge keys and skips YAML it cannot parse, including unrendered templates.

Each JSON object has its own key scope. Escaped spellings of the same key count as duplicates. Nonstandard JSON dialects with comments or trailing commas are outside the duplicate check.

The analyzer reports at most 500 findings per file and 10,000 per run. An unreadable or oversized input or a finding limit produces a coverage warning. Binary files are skipped. Findings include source positions, without copying key names or values into reports.

## Managed tool platform matrix

| Analyzer | windows-amd64 | linux-amd64 |
| :--- | :--- | :--- |
| Ruff 0.17.8 | Managed zip | Managed tar.gz |
| Biome 2.6.12 | Managed raw executable | Managed raw binary |
| Gitleaks 8.30.1 | Managed zip | Managed tar.gz |
| Semgrep 1.190.0 | Managed uv + wheel | Managed uv + wheel |
| OSV Scanner 2.8.1 | Managed raw executable | Managed raw binary |
| Trivy 0.77.0 | Managed zip | Not available yet |
| Checkov 3.4.17 | Managed uv + wheel | Not available yet |
| SonarQube 26.12.0.136340 | Managed server, scanner, and Java bundle | Not available yet |
| Built-in source checks, secrets, TODO, license, static pentest, and DAST probe | In-process | In-process |

The uv 0.14.0 support tool is managed on both Windows x64 and Linux x64 for
the private Semgrep/Checkov Python installations; it is not an analyzer. A
tool without an entry for the current platform is still registered with an
empty executable, so its readiness check fails openly and the scan degrades
to `completed_with_warnings` instead of passing silently.

## Managed Semgrep

Semgrep 1.190.0 is installed privately under the Blunt Code application data
directory. Setup first downloads the checksum-pinned official uv 0.14.0
archive for the current platform (Windows x64 zip or Linux x64 tar.gz), then
downloads the SHA-256-verified Semgrep platform wheel into that private directory. The
manifest identifies the wheel as `semgrep==1.190.0`. It runs its managed uv
executable directly with:

```text
uv tool install --managed-python <verified-local-semgrep-1.190.0.whl>
```

`UV_TOOL_DIR`, `UV_TOOL_BIN_DIR`, `UV_CACHE_DIR`, and
`UV_PYTHON_INSTALL_DIR` all point below the private
`tools/semgrep/1.190.0` directory in Blunt Code application data. No global
PATH, user uv directory, user Python, or system tool installation is used.

Setup also extracts the bundled Blunt Code local rules pack (version 1.0.0) to
the same private version directory's `rules` subdirectory. Semgrep scans use
only that directory as `--config`; they never use `auto`, a registry pack, or
a remote rules URL. A missing local rules pack can be repaired offline when
the managed executable is already present.

Every Semgrep scan passes `--metrics=off`, `--disable-version-check`, and
`--oss-only`, with `SEMGREP_SEND_METRICS=off`,
`SEMGREP_ENABLE_VERSION_CHECK=0`, an empty `SEMGREP_APP_TOKEN`, and a private
`SEMGREP_SETTINGS_FILE`. This prevents inherited account settings, metrics,
and update checks from participating in source analysis.

The first managed install needs network access for uv's managed Python and
Semgrep's transitive Python dependencies; the primary Semgrep wheel is already
verified locally before uv receives it. A release still needs a real
disconnected Windows verification after setup and a transitive package
dependency integrity review; unit tests deliberately use a fake uv process and
do not download Semgrep.

SonarQube is managed as a loopback-only child dependency. Its adapter has
explicit installer, runtime, server, and API-client interfaces. The shipping
release must pin, checksum, and compatibility-test its SonarQube, scanner, and
Java artifacts before enabling installation.

The current implementation creates scanner properties only under Blunt Code
application data and deletes them after the scanner exits. It fails with a
specific readiness error until the release-owned SonarQube artifacts and a
securely bootstrapped token are present; it does not substitute global PATH,
the user's Java installation, or placeholder credentials.

## Network use

Blunt Code is local-first: analysis runs on your machine, findings never
leave it, and every network touchpoint is enumerated here. Each analyzer's
network class also ships machine-readable from `GET /api/v1/analyzers`
(`network` + `network_note` in the capability inventory).

| Touchpoint | Class | When it talks |
| :--- | :--- | :--- |
| Tool installs (ruff, biome, gitleaks, semgrep, osv-scanner, trivy, checkov, SonarQube) | Outbound, explicit | Only when you press Install/Repair/Update on the Tools page, or a managed tool is missing and auto-install is allowed |
| OSV Scanner | Outbound, database download only | Deep scans match against local OSV databases (`--offline --offline-vulnerabilities`) and refresh the public per-ecosystem archives from `osv-vulnerabilities.storage.googleapis.com`; the dependency inventory is never sent to the OSV.dev API, deps.dev, or registries. Offline mode skips the download and fails readiness when the databases were never fetched |
| Trivy | Outbound, cold cache only | Downloads its vulnerability database the first time; telemetry, version checks, checks-bundle updates, and registry lookups are always disabled (`--disable-telemetry --skip-version-check --skip-check-update --offline-scan`), so warm-cache scans make no requests. Offline mode refuses cold-cache scans instead of downloading |
| Checkov | None | Runs with `--skip-download` and its PyPI update check off: no Prisma Cloud metadata or version requests (findings use default severities, no guideline links) |
| Update check | Outbound, explicit or opt-in | `GET /api/v1/update/check` reads `api.github.com/repos/.../releases/latest` only when you click **Check for updates** on the About page, run `bluntcode update check`, or enable **Settings → Check for updates automatically** (off by default; then once per UI session) |
| SonarQube | Loopback only | Talks to the managed server it starts on a dynamic loopback port; never an external host |
| Pentest probe / `dast-probe` | Explicit target only | Probes exactly the URL you enter (`bluntcode pentest probe <url>`, or a pentest-profile scan's `--target` / `target_url`). Redirects to any other host are refused and reported as a finding (CWE-601), so the probe cannot be pivoted to third parties or internal endpoints you did not name |

Offline mode (Settings) closes the outbound column: tool installs, analyzer
database downloads, and the update check are refused, osv/trivy fail
readiness without their local databases, the DAST probe is limited to
loopback targets, and the UI ships no webfont or other third-party asset
requests. The built-in in-process analyzers (secrets, TODO, license, static
pentest patterns) never use the network, so they keep running offline.

## Process supervision and source protection

Every external analyzer process Blunt Code starts is supervised for its whole
lifetime, not just launched:

- **Tree-wide lifetime.** Each run joins a Windows job object with
  kill-on-close semantics: when the run finishes (or Blunt Code itself dies),
  the operating system ends everything the analyzer spawned — JVMs, Python
  wrappers, pipe-holding grandchildren included. Cancellation additionally
  terminates the whole tree immediately.
- **Bounded waits.** Analyzer deadlines cap both execution and
  post-processing (including SonarQube's compute-engine wait), a cancelled or
  pipe-blocked child cannot stall the wait past a fixed grace period, and at
  most three scans run at once; further starts are refused with a capacity
  error until one finishes.
- **Bounded capture.** Analyzer output and installer output are capped in
  memory; a flooding tool truncates its log instead of growing without bound.
- **Bounded memory.** Each analyzer run's process tree carries an 8 GiB
  commit-charge limit, so a runaway child cannot page the machine.

**Read-only contract, honestly scoped.** Scans are designed to leave source
trees untouched: analyzers receive read-only scan arguments, caches and
temporary directories point outside the workspace, and a regression test
hashes every workspace file before and after a scan. This is an application
contract, not an OS-enforced sandbox — Blunt Code does not restrict analyzer
filesystem access at the operating-system level, and repository
configuration an analyzer honors (for example a `.editorconfig`) is read, not
executed. Repository hooks and build scripts are never run by a scan.
