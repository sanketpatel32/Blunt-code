# Analyzers


Local checks run inside Blunt Code. Managed linters and scanners run as child processes with separate arguments. Each analyzer reports findings in the same format.

## Project structure

Run `bluntcode agent scan . --profile local` from the project root. Use the returned ID with `bluntcode findings list <scan-id> --analyzer structure`. The analyzer reads selected files without executing your code, installing packages or contacting a registry.

| Rule | What it reports |
|---|---|
| `import-case-mismatch` | A relative JS or TS import resolves only after ignoring capitalization. Check each path segment before deploying to a case-sensitive system. |
| `self-assignment` | A Go assignment such as `x = x` writes the same variable back to itself. |
| `defer-before-error-check` | A Go call returns a resource and error, immediately followed by `defer resource.Close()` and a check of the same error against nil. Check that the resource is valid before registering cleanup. |
| `import-cycle` | A chain of relative JavaScript or TypeScript imports that leads back to an active module. The finding points to the closing import. |
| `unreachable-statement` | A statement immediately after a Go return in the same block. Labeled statements are skipped. |
| `unused-function` | An unexported Go function whose identifier has no other reference in selected files of the same package. Methods, entry points and test helpers are skipped. |
| `unused-export` | A named declaration in a module with known named importers, where none of those imports use the name. |
| `unreferenced-module` | A helper with named exports in a `lib`, `utils` or `helpers` folder with no incoming relative imports in an otherwise linked private package. |
| `unused-dependency` | A runtime dependency in a private npm package with no detected use in imports or package scripts. Peer and optional dependencies are skipped. |
| `high-fan-out` | A file with at least 25 direct imports in Go or 25 distinct module paths in JavaScript or TypeScript. |
| `long-function` | A Go function or method longer than 100 lines, including comments and blank lines. |

The three correctness checks, cycles and unreachable statements have medium severity. The other findings are low-severity review suggestions. Check build tags, generated callers, package entry points, path aliases, plugins and framework conventions before removing anything. The Go checker reads syntax without type checking. The JavaScript and TypeScript checker recognizes common literal imports, re-exports and `require` calls. Type-only imports and lazy `import()` calls count as usage without adding a runtime cycle edge.

The Go checks use syntax, skip tests and generated files, and do not prove the resource can be nil. Import casing checks use selected modules only. They skip ambiguous case matches and incomplete project graphs. Type-only re-exports do not add runtime edges. A selected JSX or TSX file counts as possible use of React because a JSX transform can insert that import.

Unused export, module and dependency suggestions require `"private": true` in the nearest selected `package.json`. Nonliteral imports can disable those suggestions. Read failures and parse errors in Go suppress unused-code suggestions. The analyzer limits reads to 2 MiB per file and 64 MiB total, bounds the file set and import graph, and caps results at 3,000 findings.

Local, Standard, Deep and Security scans include this analyzer. Incremental scans reconsider relationships after additions, edits or deletions. Diff and pull request scans omit it because the changed files alone cannot establish project-wide usage.

## Duplicate code and complexity

Full **Deep** and **Security** (`pentest`) scans use three complementary checks.

| Check | What to look for |
|---|---|
| Duplicate code (`duplicate-block`) | A medium-severity finding on the later copy names the first file and line. Extract a shared function when both blocks should change together. |
| Ruff (`C901`) | Python functions with many branches. Split independent decisions into smaller functions. |
| Biome (`noExcessiveCognitiveComplexity`) | JavaScript and TypeScript functions with complex control flow. Try guard clauses to reduce nesting. A trusted repository's own Biome config takes precedence. |

Duplicate detection compares windows of ten consecutive lines across selected Python, JavaScript and TypeScript files, including within a single file. It trims surrounding whitespace, requires six substantial lines per window and merges contiguous matches. It does not understand renamed variables or semantics. It records locations without copying source into the diagnostic. Diff and PR scans omit this workspace-wide check because their input is only the change set.

The checker skips binary and invalid UTF-8 files. A file over 2 MiB, a read failure, or reaching 500,000 indexed windows or 5,000 findings before the scan finishes produces incomplete coverage. Incremental scans reconsider the whole selection after a change.

## Upgrading from SonarQube

Version 0.60.0 removes the managed server, scanner and JDK. Earlier reports stay readable. Comparisons treat checks that no longer run as unevaluated. Sonar-specific rule IDs, hotspots and server metrics have no one-to-one replacement. Semgrep and the built-in security checks still run in the profiles that include them.

To reclaim disk space, close older versions and run this command from the new installation folder. It deletes the old managed bundle, its private server data and scratch files. It leaves your project files, system Java, Blunt Code database and reports in place.

```powershell
.\bluntcode.exe tools uninstall sonarqube
```

## Built-in source checks

Local, Standard, Deep and Security scans run the correctness analyzer on selected text files up to 2 MiB. The analyzer reads files without running project code. It reports complete Git conflict blocks, repeated keys within the same JSON object or YAML mapping, and invalid JSON syntax or non-object roots in package.json and composer.json.

YAML checks compare string keys within one mapping. Separate documents, nested mappings and list elements can reuse keys. The checker does not expand aliases or merge keys and skips YAML it cannot parse, including unrendered templates.

Each JSON object has its own key scope. Escaped spellings of the same key count as duplicates. The checker accepts comments and trailing commas in `.jsonc`, `tsconfig.json`, `tsconfig.*.json`, `jsconfig.json` and selected JSON files under `.vscode`. Strict package and Composer manifests still reject them. The checker preserves the source locations of keys and skips unsupported syntax in other JSON files.

The `duplicate-env-key` rule compares case-sensitive assignment names in a single `.env`, `.env.*` or `*.env` file. It handles optional `export`, comments and quoted single-line values. It skips complex or multiline files rather than interpreting shell syntax. It reports line numbers without quoting variable names or values.

The editor and CLI can [preview source checks](CLI.md#editor-diagnostics) on unsaved UTF-8 text. Duplicate keys and assignments carry the first occurrence line. Repeated code blocks also include the original file when available.

The analyzer reports at most 500 findings per file and 10,000 per run. An unreadable or oversized input or a finding limit produces a coverage warning. Binary files are skipped. Findings include source positions, without copying key names or values into reports.

## GitHub Actions workflows

Source checks apply these rules to selected `.yml` and `.yaml` files directly inside `.github/workflows` relative to the project root. Use a Local scan or [preview an editor buffer](CLI.md#editor-diagnostics). No actions, commands or expressions run.

| Rule | What to check |
|---|---|
| `workflow-invalid-yaml` | The file failed to parse. Check indentation, delimiters and quotes near the reported line. |
| `workflow-unknown-job` | A literal `needs` entry has no matching job ID. Check for renames or display names. |
| `workflow-dependency-cycle` | A job depends on itself directly or through a chain. Inspect the dependency at the reported line. |
| `workflow-duplicate-step-id` | Two steps in one job share an ID. The finding links to the first step. |
| `workflow-mixed-step` | A step specifies both `uses` and `run`. Split it into two steps. |
| `workflow-mixed-job` | A job calls a reusable workflow with `uses` and also declares `steps`. Separate the jobs. |

The syntax finding is high severity. The other five are medium. The checks inspect literal declarations and skip ambiguous references and aliases. The job planner uses dependency depth only. Conditions, matrix expansion, runner availability and execution times are outside its scope. Consult [GitHub’s workflow syntax reference](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax) for the full format.

## Secrets coverage

The built-in secrets detector examines up to 1 MiB of each source file. It keeps matches found in that prefix. Unreadable files, additional content beyond the limit, and more than 50 findings in a file or 5,000 in a run now produce an incomplete coverage warning. A file of exactly 1 MiB is within the limit. Check coverage before relying on a clean result.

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
| Built-in source checks, project structure, duplicate code, secrets, TODO, license, static pentest, and DAST probe | In-process | In-process |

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

## Network use

Analysis runs locally. See [Privacy](privacy.md) for optional AI and pull request integrations. Each analyzer's
network class also ships machine-readable from `GET /api/v1/analyzers`
(`network` + `network_note` in the capability inventory).

| Touchpoint | Class | When it talks |
| :--- | :--- | :--- |
| Tool installs (ruff, biome, gitleaks, semgrep, osv-scanner, trivy, checkov) | Outbound, explicit | Only when you press Install/Repair/Update on the Tools page, or a managed tool is missing and auto-install is allowed |
| OSV Scanner | Outbound, database download only | Deep scans match against local OSV databases (`--offline --offline-vulnerabilities`) and refresh the public per-ecosystem archives from `osv-vulnerabilities.storage.googleapis.com`; the dependency inventory is never sent to the OSV.dev API, deps.dev, or registries. Offline mode skips the download and fails readiness when the databases were never fetched |
| Trivy | Outbound, cold cache only | Downloads its vulnerability database the first time; telemetry, version checks, checks-bundle updates, and registry lookups are always disabled (`--disable-telemetry --skip-version-check --skip-check-update --offline-scan`), so warm-cache scans make no requests. Offline mode refuses cold-cache scans instead of downloading |
| Checkov | None | Runs with `--skip-download` and its PyPI update check off: no Prisma Cloud metadata or version requests (findings use default severities, no guideline links) |
| Update check | Outbound, explicit or opt-in | `GET /api/v1/update/check` reads `api.github.com/repos/.../releases/latest` only when you click **Check for updates** on the About page, run `bluntcode update check`, or enable **Settings → Check for updates automatically** (off by default; then once per UI session) |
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
  the operating system ends everything the analyzer spawned — Python
  wrappers, pipe-holding grandchildren included. Cancellation additionally
  terminates the whole tree immediately.
- **Bounded waits.** Analyzer deadlines cap both execution and
  post-processing. A cancelled or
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
