# Changelog

All notable changes to Blunt Code are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Releases are published as git tags `vX.Y.Z` and
[GitHub releases](https://github.com/sanketpatel32/Blunt-code/releases); the
current release is the one `internal/build/version.go` names. Where the three
records differ for older versions:

- **0.2.0, 0.2.1, 0.38.0, 0.39.0** have entries here but were never tagged or
  released. Their changes first shipped in the next tagged release (0.3.0 for
  0.2.x, 0.39.1 for 0.38.0 and 0.39.0).
- **0.16.19 and 0.16.20** were tagged and released with their own entries,
  which were later merged into the 0.16.21 entry. **0.21.1** was tagged and
  released; its entry was later relabeled, so its changes are listed under
  0.21.2.
- **0.3.0, 0.4.0** are tagged but have no GitHub release page.

## [0.69.1] - 2026-12-27

### Fixed
- The README now links directly to the Windows installer, portable packages and editor extension. The download links stay readable when the external badge service is unavailable.

## [0.69.0] - 2026-12-27

### Added
- Check unsaved files for possible secrets in VS Code and Cursor. Jump to a match without displaying its value in the picker or adding a scan to history. The CLI offers the same preview with `findings check-buffer --secrets`.
- **Copy Selection with Secrets Masked** checks the entire file before replacing sensitive lines in the selected snippet. It asks before copying unchanged text.

### Changed
- The README opens with *The Key Job*, an 18-second film with English captions, and a shorter guide to common editor tasks.

## [0.68.0] - 2026-12-27

### Added
- Six offline [GitHub Actions checks](docs/analyzers.md#github-actions-workflows) flag invalid YAML, missing job references, dependency cycles, duplicate step IDs and two conflicting uses of `uses`.
- **Show Workflow Job Order** groups jobs by dependency stage and jumps to their definitions. The CLI offers the same plan through `findings check-buffer --workflow-plan`.
- **Remove an Identical Config Entry** offers a single undoable editor edit for matching adjacent scalar entries in JSON, JSONC, YAML and dotenv files. The extension checks the proposed result before applying the selected change.

## [0.67.0] - 2026-12-27

### Added
- Preview conflicts and configuration issues in the current editor buffer without saving, starting a project scan or changing history. The CLI accepts the same input via `findings check-buffer`.
- Catch repeated dotenv assignments, duplicate keys in JSON with comments, import capitalization mismatches, Go self-assignments and cleanup deferred before checking the acquisition error.
- Editor diagnostics now include built-in fix guidance and links to the original key, assignment or repeated code block when available.

### Fixed
- Type-only re-exports no longer create runtime import cycles. JSX and TSX projects keep React as a possible runtime dependency.
- The secrets detector reports incomplete coverage for unreadable or truncated files and finding limits instead of silently treating those checks as complete.

## [0.66.0] - 2026-12-27

### Added
- Choose a saved scan by date, profile or ID in VS Code and Cursor. Narrow Problems to one file and copy just the issues you select for an agent.
- Filter saved CLI diagnostics by file, analyzer, rule and severity. Use `--limit` to return the most severe matches. Results include the matching count and whether the list was shortened.

### Fixed
- The stats, trends and risk commands now honor flags after the workspace argument. Absolute folder paths cannot fall back to a similarly named workspace.

## [0.65.0] - 2026-12-27

### Added
- [Open the last scan](docs/CLI.md#editor-diagnostics) in VS Code or Cursor without running analyzers. The CLI equivalent is `bluntcode findings diagnostics .`. Add `--scan <id>` to open a specific completed full scan for this project.
- Pin a scan to see only new findings, search visible issues by file or rule, and jump to a source line. Pause scan-on-save while keeping markers visible.

### Changed
- Editor scans now run one analyzer at a time by default. Adjust `bluntcode.maxJobs` to allow up to three.

## [0.64.0] - 2026-12-27

### Added
- The optional [VS Code and Cursor extension](docs/CLI.md#editor-diagnostics) shows findings in Problems. Scan on demand or on save, filter by severity, and copy finding references for an agent.
- The diagnostics format prints one compact JSON snapshot per scan, including analyzer states, locations, fingerprints and comparison counts.

### Changed
- Watch mode reuses discovery metadata instead of querying every selected file twice.

### Fixed
- Watch mode notices dependency manifests and lockfiles even when excluded from source analysis.

## [0.63.0] - 2026-12-27

### Added
- Eight [Project structure checks](docs/analyzers.md#project-structure) run offline. Find circular JavaScript and TypeScript imports, unused export and module candidates, and potentially unused npm dependencies in private packages. Go checks cover unused private functions, unreachable statements and long functions. Both ecosystems report files with many imports.

### Fixed
- Incremental scans refresh workspace-wide checks when a file disappears, even if the remaining files are unchanged.

## [0.62.0] - 2026-12-27

### Added
- Preview an edit with `check_fix` before spending time on a project scan. Use `list_claims` to see which files other agents are working on.
- Filter available work by file, analyzer, severity or eligibility for verification. Claims can be pinned to a scan ID and now reserve the file across profiles.

### Changed
- Local and Quick verification reuse compatible unchanged results and report how many files were reused. Agents can request incremental rescans explicitly.

### Fixed
- Reject claims on changed files. Keep fixes unverified when an edit hides duplicate keys behind invalid syntax or increases findings for another rule or severity in the same file.

## [0.61.0] - 2026-12-26

### Added
- Install the embedded skill with `bluntcode agent setup` for Codex or Antigravity CLI. Preview changes, optionally register a project MCP server and configure the CLI, then check discovery with `bluntcode agent status`. A [manual ZIP](https://github.com/sanketpatel32/Blunt-code/releases/download/v0.61.0/bluntcode-skill.zip) is also available.
- MCP now reports coverage and findings across all analyzers in the selected profile. `list_findings` pages through individual occurrences and supports scan ID, analyzer and severity filters.

### Changed
- The CLI help and agent guides show how to read findings by scan ID, interpret severity thresholds and use MCP to share work.
- MCP supports standard and deep scans by explicit server configuration. The grouped queue marks which issues support automatic verification.

### Fixed
- The short agent guide no longer lists SonarQube as a current analyzer.

## [0.60.0] - 2026-12-26

### Added
- Deep and Security scans find repeated Python, JavaScript and TypeScript blocks in process. Ruff checks Python function complexity and Biome checks cognitive complexity in JavaScript and TypeScript.
- The release packages include offline user guides.

### Changed
- Removed the SonarQube server, scanner and managed JDK from the tool catalog and scan lifecycle. Existing findings remain readable. Run `bluntcode tools uninstall sonarqube` to remove old managed files.
- The config report keeps an empty `environment` object after retiring the SonarQube timeout.

### Fixed
- Windows desktop launches keep sign-in links out of the terminal, avoid an extra console and bring an existing window forward. CLI and server-only launches keep their output.

## [0.59.0] - 2026-12-26

### Added
- Local coding agents can use `bluntcode mcp --workspace <directory>` to scan a project, pick an available quality issue and verify an edit against a fresh scan.
- Shared 30-minute claims prevent duplicate work across agents. An agent can release unfinished work without dismissing the finding.

### Changed
- The CLI reference and agent guides include MCP setup, tool inputs and verification limits.

## [0.58.0] - 2026-12-26

### Added
- Run `npm run bench` in the web directory to time rule groups, the first review page and report summaries against 9,600 local findings.

### Changed
- The workbench requests only the data each view needs. Completed comparisons are reused across project cards, scan details and reports.
- Project sorting and settings use native controls. The app no longer needs the Base UI package.

### Fixed
- Isolated non-component exports and simplified cancellation in data-loading hooks. The lint check now fails on any warning.
- Kept the most recent completed scan as a comparison baseline when Windows records crash recovery at the same timestamp.

## [0.57.0] - 2026-12-26

### Added
- Offline source checks now find duplicate YAML string keys and package.json or composer.json manifests with a list or scalar at the root.
- Compare checks by file, line and tool. Search across pages, inspect fixed issues from the previous check, and copy matching locations without source code or analyzer messages.
- Save named filters for each project. Combine file path, tool, category and rule with priority and status. Pull request filters stay separate.
- Undo and redo up to 50 review decisions on the current page with the buttons or Ctrl+Z and Ctrl+Shift+Z. A bulk action counts as one step.

### Changed
- Report comparisons identify tools excluded from fix counts and warn when scan profiles differ.

### Fixed
- Historical results use the preceding completed scan, so opening an older report no longer compares it against a later run.
- Refining a category or rule in the filter dialog keeps the existing selection.

## [0.56.0] - 2026-12-26

### Added
- The Windows installer checks the release signature before extracting the ZIP. Use `-VerifyOnly` to verify a download without installing it.
- CI runs an isolated Chromium scan, keyboard and accessibility tests, dependency audits, and installer tamper tests. Dependabot checks Go, npm and workflow updates weekly.

### Changed
- Updated Ruff to 0.17.8, Biome to 2.6.12, Semgrep to 1.190.0, Checkov to 3.4.17, OSV-Scanner to 2.8.1 and uv to 0.14.0.
- Updated Go to 1.27.5, SQLite and the web dependencies. Builds use Node.js 26 LTS. CI actions are pinned to reviewed commits.

### Fixed
- Project sorting now announces the visible sort order to assistive technology.
- The installer reads installed version information without running the old executable and leaves unrelated instances of Blunt Code running.

## [0.55.0] - 2026-12-26

### Added
- Pin projects, filter by scan outcome and switch between light and dark themes.
- Review issues across categories in one queue, with keyboard navigation, highlighted source, per-page progress and Undo. Narrow windows open details one issue at a time.
- Built-in source checks find unresolved Git conflicts, duplicate JSON keys and malformed package.json and composer.json files. They work offline and participate in Git comparisons and CI gates.

### Changed
- The overview links each priority, category and top rule to the issues behind it. Incomplete checks stay visible across report tabs.
- Scan setup shows planned downloads and network access. PR setup distinguishes remote code fetches from local analysis.

### Fixed
- The desktop binary now ships the current workbench. Automatic source previews mask detected credentials, and secret findings require an explicit reveal.
- The Windows portable install guide now checks the downloaded ZIP and launches the matching executable. The source build guide lists the Go and Node.js versions used by the project.
- The quick start explains offline checks and the WebView2 requirement. The CI and contributor guides now point to published Linux packages and document how to capture the web app with the loopback harness.

## [0.54.0] - 2026-12-13

### Added
- Windows now opens a desktop window using Microsoft Edge WebView2. Start with a project path to go straight to its overview, or use `--no-browser` for server-only mode.
- **Check project** and `bluntcode scan . --profile local` run built-in secret and static security checks without downloading tools. Choose an advanced scan for lint or dependency analysis.
- Project checks identify frameworks including TanStack Start, Router and Query from selected manifests. File discovery now recognizes Dart, Elixir, Zig, Julia, Astro and other source types.
- Windows and Linux release checksums now carry Ed25519 signatures. The in-app updater in this version verifies signed checksums for future updates.

### Changed
- Project pages put the next action and findings first. Advanced checks, trends and suppression details load on demand.
- Scans collect Git metadata in one call and reuse a line index for repeated Biome findings in the same file.

### Fixed
- Local checks compare with other local checks. Their results describe the coverage without assigning an overall project grade.
- The desktop theme loads correctly on first paint.

## [0.53.1] - 2026-12-08

### Changed
- **Scan report re-architected for scale** — the report now loads a compact summary (aggregates, facets, counts) up front and pages finding rows sparsely into a virtualized table instead of downloading every finding twice (#206). On an 8,000-finding scan: initial report payload drops from 3.18 MB to ~1.3 KB summary plus ~40 KB first page, initial route transfer from 4.88 MB to ~44 KB, rendered DOM from tens of thousands of nodes to under a thousand, and search input-to-result from ~640 ms to ~270 ms — regardless of finding count.
- **File tree windowing** — large workspace trees render a windowed slice with full WAI-ARIA treeview semantics preserved across window boundaries: 1,171 rendered rows collapse to ~22, tree DOM nodes drop 97.8%, expand+paint roughly 6× faster (#205).
- **Compressed immutable static assets** — the embedded UI ships gzip-encoded with correct content negotiation and year-long immutable caching for hashed assets: initial shell transfer down ~73.5% (#202).

### Fixed
- **Accessibility shell** — route changes move focus to the destination view, the scan-report source pane receives focus on open and returns it to the originating row on close, interactive table rows are honest links/buttons instead of pseudo-interactive rows, charts no longer trap keyboard focus, and placeholder contrast meets WCAG 2.2 AA (#204).
- **Adversarial-audit follow-ups** — the pentest form sends the trimmed URL it validated, consecutive-backslash paths are refused rather than emitting corrupt shell commands, mobile home tiles keep compact visual summaries, and full occurrence paths are reachable via keyboard tooltips (#203).

## [0.53.0] - 2026-12-07

### Added
- **Pull request review, end to end** — scan any open GitHub or Bitbucket pull request head-to-base with the same analyzer pipeline, review a tiered verdict (introduced / related / existing / fixed / not evaluated) in the app's new **Pull requests** inbox or from the CLI, and post one previewed summary comment per installation back to the PR (#171–#183). Scan fetches land in an isolated per-host bare store under the data folder — never your checkout, never your git config, hooks or credential helpers (on Windows only the system TLS settings carry over) — and offline mode disables listing, scanning, polling and posting. See [docs/pr-review.md](docs/pr-review.md).
- **`bluntcode pr list` and `bluntcode pr scan`** — list open PRs with `--mine` / `--review` filters and scan them with CI-friendly exit codes; credentials resolve in a documented order (vault, environment, `gh`, Git Credential Manager) via `bluntcode auth` (#172, #175, #181).
- **Auto-poll** — opt-in per-workspace watching (5–1440 minute intervals) that rescans only PRs whose head or base moved, one scan at a time, pausing offline and backing off on forge errors with ETag revalidation on GitHub (#185).
- **pre-commit and pre-push git hooks** — `bluntcode hook install` gates your own commits and pushes through the same diff engine: staged changes pre-commit, pushed tip-to-tip ranges pre-push, with first pushes scanning against the empty tree and push-by-URL refused (#176, #180).
- **Linux runtime** — the headless CLI runs on linux-amd64 (`scan`, `pr`, `hook`, `auth`, `config`, `doctor`), with managed-tool installs for Ruff, Biome, Gitleaks, Semgrep and OSV Scanner, a CI Linux-package smoke gate, and documented platform gaps (#168, #174, #177).
- **AI remediation guidance, local and cloud** — deterministic offline remediation text by default; optional loopback OpenAI-compatible endpoints (G2) and bring-your-own-key cloud providers (G3) with per-request preview-and-confirm, strict egress refusal, and secret redaction covering 14 private-key formats before anything leaves the machine (#164, #173, #178).
- **Diff scanning engine** — scans compare any two git states: changed-file enumeration with merge-base resolution, scan-scoped object materialization, per-scan isolation, untrusted-input policy that drops head-controlled analyzer configs and excludes analyzers that can't be sandboxed, and base/head classification of every finding (#159–#171).

### Changed
- **UI/UX overhaul from a rendered end-to-end audit** — 56 verified findings fixed across the scan report, workspaces, home, PR inbox, files, search and settings (#194, #196–#198, #200): the sticky report toolbar is now opaque and correctly anchored, compact-mode rows no longer blank their Finding column, unknown workspace routes 404 instead of silently rendering the overview, search keeps your results while refining, the mobile filter drawer is a true modal, the files tree is a full WAI-ARIA treeview with arrow-key navigation, and dozens of validation, focus, empty-state and tap-target fixes throughout.

### Fixed
- **Dashboard queries are 2.3–3× faster** — scan-kind indexes plus EXPLAIN-plan guards that fail the build if the planner stops using them; timing tests reworked to resist load noise while still catching regressions (#184).
- **Migration runner refuses duplicate versions** — two migrations sharing a version integer used to silently skip whichever sorted second; the database now fails loudly at open (#187, #188).

### Security
- Cloud AI requests mask private keys before preview or send — PKCS#8, encrypted PKCS#8, DSA, OpenPGP armor, PuTTY ppk v1–v3, ssh.com/Tectia SSH2 and hyphenated/dotted labels — verified end-to-end that no key material reaches the provider (#178).
- Pre-commit scans hand git's index to the server as bounded base64 written exclusively inside the scan-owned temp root, so `git commit -a` and pathspec commits scan exactly what will be committed (#176).
- Terminal output strips bidi/zero-width spoofing and credentials never appear in errors; Bitbucket identity matching uses account IDs rather than spoofable display names (#181).
- Summary comments are rebuilt server-side and refused if the preview hash, PR head or base tip moved; every field is escaped against Markdown/link/mention injection (#183).


## [0.52.0] - 2026-11-22

### Changed
- **`internal/api/server.go` and `internal/database/repository.go` split by domain** — the two ~2000+ line files now read as per-domain handler/repository files; no behavior change (#146).
- **Session tickets removed.** The API token no longer travels in URLs or cookies (`/session/tickets` deleted): every request carries `Authorization: Bearer`, live progress streams over a fetch `ReadableStream`, and downloads/exports arrive as bearer-fetched blobs — so no credential can leak to a rogue localhost service or a log line (#113, #151). Inline HTML reports open inside a re-sandboxed iframe and keep their `Content-Disposition` filenames.

### Fixed
- **Scan history loads are bounded** — per-workspace scan lists page instead of buffering every scan (#111); the report model compares the previous scan via finding identities rather than both scans' full findings (#109).
- **Scans queue instead of 503** — a full slot set queues starts FIFO (`MaxScanQueue`) and drains into freed slots, including cancels racing dispatch (#114).
- **Unsigned self-updates warn loudly** — checksum-only installs now return `signed: false` with a warning instead of looking identical to a signed release (#127); heavy export/report routes set per-request write deadlines (#122); transactions can no longer leak — one `rollbackOnError` helper replaces 29 hand-rolled `tx.Rollback` defers (#147).
- **UI sweep #129–#142** — real layout/behavior fixes across the app: command-palette clipping, signed-out landing, notifications popover anchoring, About page styling, activity-row truncation, severity filter chips, tools-ready ring, and more.

## [0.51.0] - 2026-11-22

### Fixed
- **CLI flag order.** `bluntcode <path> --no-browser --port N` now works as documented: the default command accepts flags before, after, or interleaved with the workspace path instead of rejecting them as extra arguments (#49).
- **`workspaces.git_repository`** is actually populated — via a migration, detection at workspace add/discover, and a startup refresh — so the API no longer reports `false` for real git working trees (#50).
- **`workspaces.last_scan_at`** is stamped on every terminal scan state (completed, warnings, failed, cancelled, interrupted), so the workspace list stops showing `-` for scanned workspaces and last-scanned sorting works (#51).
- **Flaky tool installs.** The post-install smoke probe retries once after a short backoff, so a virus scanner or rename-visibility lag no longer fails a freshly installed analyzer mid-scan (#52).
- **Scan while the app is open.** `bluntcode scan` drives the running app's scan API instead of refusing: same progress output, summary, document formats, gate, and exit codes. Flags the API cannot express (`--watch`, `--incremental`, `--jobs`, `--baseline`, `--format github`) still refuse, naming what cannot be proxied (#53).
- **`--format` stdout corruption.** `scan --format json|sarif|csv|jsonl|markdown` no longer appends the human summary after the document on stdout; with `--output` the summary still prints (#56).
- **Windows build.** `web/src/lib/hackingTests.ts` embedded a literal PHP web-shell string that Windows Defender quarantines as `Backdoor:PHP/Perhetshell.B!dha`, deleting the file mid-build and making the repo unbuildable on stock Windows; the pentest card's description no longer carries the live shell source (#60).
- **Settings two-column bento.** A leftover Tailwind `space-y-4` margin utility fought the grid's own `gap`, so section cards never shared a row at ≥1280px; a stray `<Separator>` between the first two sections also consumed a grid cell.
- **Accessibility.** The scrollable scan-event list is keyboard-focusable (`scrollable-region-focusable`), and nine `aria-label`s on generic elements (paragraph/div/span) gained the roles (`group`/`img`) those attributes require (`aria-prohibited-attr`).
- **Stale workspace scans tell the truth.** Starting or planning a scan on a workspace whose folder was deleted or moved now returns `404 WORKSPACE_ROOT_MISSING` naming the path, instead of a misleading `500 DATABASE_ERROR "Could not create scan"`; the CLI reports the same cause.
- **E2E smoke suite.** Scan polling waits up to 300s (SonarQube alone can exceed 90s even warm) and asserts a terminal state before checking results; cleanup cancels the workspace's in-flight scans so deletion no longer hits `409 SCAN_IN_PROGRESS`.

### Added
- **Parallel analyzers by default.** Scans now run up to 3 analyzers concurrently instead of strictly one-after-another, roughly halving wall-clock on multi-analyzer profiles while managed-tool installs stay serialized. `scan --jobs N` overrides; `--jobs 1` restores sequential. The API accepts `jobs` and `incremental` on scan start, so `bluntcode scan --jobs/--incremental` now works while the app is open instead of refusing.
- **Incremental scans from the UI.** The scan review dialog offers "re-scan only files changed since the last completed scan" (silently a full scan on first run) — the biggest re-scan speedup on large workspaces.
- **`.gitignore` is honored.** Discovery merges the workspace's root `.gitignore` into excludes (same forms as `.bluntcodeignore`; `!` negations are logged and skipped), so tool-output dirs, local env files, and other deliberately-untracked paths no longer produce findings. `.playwright-cli`, `.scannerwork`, `htmlcov`, and `.stryker-tmp` also joined the built-in excluded directories.

### Changed
- **SonarQube is deep/pentest-only.** Its ~1.1 GB download, ~1 GB JVM, and minute-plus runs only bought code-smell coverage that overlaps the fast analyzers, and it never produced a verified finding in dogfooding — so `standard` and `quick` no longer pay its cost. It stays on the heaviest profiles where thoroughness beats speed.
- **Install progress names the download.** The "Preparing X" scan stage now reads "Preparing X (downloading ~N MB, first run only)" from per-artifact manifest sizes, so a first pentest/deep run installing ~1.5 GB of tools no longer looks hung (#54).

### Fixed
- **Gitleaks finding paths are workspace-relative again.** When repo config is untrusted gitleaks runs from an isolated working directory and reports paths like `../../../../OneDrive/...`; findings now resolve those back to clean workspace-relative paths.
- **Bare exclude patterns now match at any depth.** `.bluntcodeignore` and workspace exclude rules like `*.tmp` or `coverage` previously only matched at the workspace root despite documented basename semantics; they now match like gitignore everywhere (and `/name` stays root-anchored).
- **Windows device-name files no longer kill scans.** Discovery skips `nul`/`con`/`aux`/`comN`/`lptN` (with or without extension) — junk files creatable only via `\\?\` tricks or shell redirects that crash analyzers they reach; a stray `nul` in the repo root was failing every sonar-scanner run.
- **Analyzer status grid is always visible.** The workspace overview's per-analyzer breakdown sat behind a `<details>` disclosure while every neighboring section rendered inline; the grid now shows directly like the rest.
- **Rail search is a row, not two fake controls.** The rail foot's search affordance rendered as a bordered input-like box carrying a `Ctrl K` keycap badge — a fake field containing a fake key. It is now a ghost row matching Settings and About, with the shortcut in its tooltip.
- **Dogfood UI sweep (#68–#92).** Twenty-five paper-cuts fixed in one pass: the dead app footer strip is gone; long workspace names ellipsis in the rail instead of squeezing the nav; the scan-review question no longer wraps a truncated workspace name into a dangling "-?"; "Last scan" and feed rows wrap or dash instead of truncating mid-word; failed latest scans grade as `—` rather than the contradictory "Never scanned"; findings search's grouped rows are real table cells with the path printed once; severity meters only render when they discriminate; analyzer coverage, filter placeholders, empty states, and the `0/0` readiness ring all read truthfully; the command palette title-cases "Go to Findings" and scroll-pads its last item; notifications pop to the side of the rail instead of over the page; the signed-out page shows the mark and recovery steps; the giant verdict letter shrunk; zero-check OWASP tiles look inert; the query builder accepts custom analyzer/rule values; workspaces' actions column is sticky-right; and the source-preview copy no longer claims "no file location" under a visible path.

### Changed
- **CLI Docs is a reference, not a wall.** The page rendered all fourteen command entries fully expanded — synopsis, subcommands, flag tables and examples each — a ~12,000px scroll in which nothing was findable. It is now master/detail: a sticky command index grouped by category beside the selected command's complete entry, with search narrowing the index (12,103px → ~1,900px for the default entry).

### Added
- **Demo data can be removed.** `POST /api/v1/system/unseed-demo` bulk-deletes every workspace tagged `demo-ui` (both seed presets tag their synthetic workspaces), so demo corpus no longer shares the database — or decays into "folder missing" rows once its temp dirs are cleaned — with real workspaces. Same `BLUNTCODE_DEMO_SEED`/`BLUNTCODE_DEMO_TOKEN` opt-in as seeding (#126).
- **Workspace file tree is cached for 30s.** Every tree click re-walked the workspace and cross-multiplied path overrides per entry; the endpoint now memoizes per workspace+path (#117).

### Fixed
- **Root probing is bounded and honest.** A stat on a disconnected network share can hang for minutes; root checks now run concurrently under a timeout, and a root the probe could not resolve reports `probe_timeout` — shown in the UI as "Folder unreachable" — instead of falsely claiming "Folder missing" or stalling the workspace list. A timed-out root also no longer blocks the scan button (#99).
- **Sensitive roots are refused.** Adding a workspace rooted at a drive root, the Windows directory, the user profile root, or secrets/config directories (`.ssh`, `.aws`, `.gnupg`, `.config`, `AppData`, `etc`, `Program Files`…) is rejected up front instead of letting a scan crawl private material or the whole disk. The `C:\Windows` guard no longer depends on env vars (#103, #123).
- **Scan start is atomic per workspace.** The active-scan check and the insert now hold a per-workspace lock, so two POSTs can no longer both observe "no active scan" and double-start; the `409` carries the conflicting `scan_id` (#108, #111). The start event reports the true state instead of a stale `queued` after the worker is already running (#118).
- **One panicking analyzer can't poison the scan.** Per-analyzer panics are contained in their worker, recorded with the analyzer id, and fail the scan with a real message instead of silently dropping all but the last crash (#105).
- **Rate limiter is per-route.** A burst on one endpoint (suppression imports, tag edits) used to drain the single global budget and starve unrelated mutations; each route template now holds its own bucket and reset is synchronized (#100).
- **Update checks stop polluting the console.** An unreachable GitHub returns `200 {unreachable: true}` instead of a 5xx that shows as a network error in devtools; fetches run under the request context so a hung connection can't pin the handler; the comparison understands prerelease tags (#115, #123).
- **Managed SonarQube no longer aborts startup.** If the bundled runtime can't start, the app warns and continues — deep/pentest scans mark the analyzer unavailable rather than the whole app refusing to boot (#94).
- **Tool manager hardening.** `IsReady` verifies size and executable bit instead of existence alone, so a half-written or quarantined binary no longer counts as installed; path removal uses Windows-appropriate handling with real retry backoff instead of posix `chmod` + `RemoveAll` on every platform (#97, #106, #121).
- **Notes validate.** POST rejects empty/oversized text, oversized `import_key`, malformed fingerprints, and fingerprints that belong to no finding in the workspace; a per-finding cap stops an unbounded notes table (#119, #125).
- **Pentest input validation** rejects malformed targets and options before a probe starts (#122).
- **Self-update verifies before replacing.** The signed checksum is fetched and verified before the archive is staged, so a bad signature can't leave a half-applied update (#127).
- **Repository hardening.** `NewID` no longer depends on crypto-randomness (a primary key needs uniqueness, not secrecy), so a degraded RNG can't crash the process; malformed `settings_json`/metadata unmarshal failures are logged instead of silently producing zero values; update paths check `RowsAffected`; the SQLite pool no longer serializes concurrent readers (#101, #104, #107, #112, #116).

## [0.50.0] - 2026-11-22

### Added
- **Per-launch API token.** The loopback API now requires a bearer token minted per launch plus exact same-origin checks and one-time GET tickets, so another local process or a browser tab can no longer drive the app (#41).
- **Real DAST profile.** The pentest profile runs an actual web prober against loopback-only targets with resolved-address SSRF guards, TLS verification by default, and no credentials over cleartext HTTP (#43, #37).
- **Signature-verified self-update.** Update downloads the tag-pinned release zip, verifies its signed checksum, and swaps it in after exit — no remote PowerShell (#34).
- **GitHub Actions CI.** Windows + Ubuntu Go builds/tests and web lint/test on every push; the Go suite is now portable across platforms (#33).
- **Desktop design system.** Shared list chrome — filter bars, tables, pagination — plus the spec it implements (#10, #11).

### Changed
- **Analyzer config pinning.** Scanned repositories can no longer steer the audit via their own ruff/gitleaks/checkov/trivy config unless the workspace explicitly opts in (#45).
- **Offline-safe builtins.** Local analyzers (secrets, todo, etc.) still run in offline mode; only network-dependent tools are blocked, and a blocked tool warns instead of failing the scan (#43).
- **Privacy.** Update checking is opt-in and bundled analyzers no longer phone home (#42).
- **Web dialogs** use native `showModal()` semantics with proper focus, Escape, backdrop and busy handling (#44).
- **API layer** split out of `server.go`; dead Semgrep YAML parser removed; ESLint added (#35).

### Fixed
- Incremental scans that drop reused findings no longer report a clean completion (#32).
- Scan failure paths, shutdown cancellation, suppression import atomicity and event-history eviction are real (#38).
- `useLoad` stale data/abort races, API timeouts, path encoding, and Home/Search/History page restore (#36).
- Workspace search dropped matches the server found (client re-filtered by language) and "Last scan" sorted by last-opened instead of scan time (#46, #47 via #48).
- Stale version claims in docs; THIRD_PARTY_NOTICES completed (#39).

## [0.49.1] - 2026-11-06

### Fixed
- **Overview ledger paging.** The board now renders every row in the current server page (25) so footer ranges and Next/Previous stay consistent; IDs are exposed as `data-workspace-id` for verification.

### Changed
- **Synthetic board harness.** Playwright `synthetic-board-verify.mjs` scopes ledger footer and paging buttons to `section.board-ledger` so strict mode does not collide with the activity feed’s Previous/Next.

## [0.49.0] - 2026-11-01

### Added
- **Desktop bento layouts.** At 1440px and wider the page canvas grows to 1640px (1760px at 1920). Settings is a two-column grid of section cards with icons. Files gives the tree the wide column and keeps the include/exclude panel sticky, with a language composition bar.
- **Workspaces summary strip.** Tiles show tracked and graded workspaces, open findings with a severity bar, and critical + high counts.
- **Pentest checks in columns.** The 22 checks are grouped by OWASP category. Each group can be collapsed and shows a row of severity dots. Groups are laid out in two balanced columns on desktop and three at 1700px and wider.
- **Analyzer tiles.** On a workspace's Latest scan, analyzers are grouped by category into small tiles instead of one long column.
- Smoke tests now also cover 1920×1080, including a check that the canvas fills the width and Settings shows two columns. Axe also runs at 1440 and 1920.

### Changed
- Language coverage marks uncovered cells with a faint dot instead of the word "none". The analyzer column stays pinned while you scroll sideways, and the duplicate family legend is gone.
- A summary card whose history never changes shows "steady · N scans" instead of a flat sparkline.
- The active sidebar item has an accent marker on desktop.
- The Overview tools footer lists up to three missing tools and puts the full list in a tooltip. Removed the suppressions glossary line and the long Pentest intro.

### Fixed
- The "Reset all filters" button in the Search empty state no longer renders in the middle of the sentence.

## [0.48.0] - 2026-11-01

### Added
- **Charts instead of paragraphs.** Overview, Workspace, Scan, History, Tools and Pentest now lead with stat tiles, rings, sparklines and a severity donut. Workspace trends are a stacked area chart, and the Scan page has category and tool bars you can click to filter. Charts use Recharts and only load on pages that draw one.
- **OWASP Top 10 grid on Pentest.** Ten tiles show the findings mapped to each risk and how many built-in checks target it. The four text cards are now a stat-tile row (grade, critical + high, checks, DAST).
- **Failed scans say so.** A failed or cancelled scan shows "Nothing was graded" with a Re-run button, not a green tick.
- **API:** `/workspaces/{id}/trends` returns score and grade, the workspace list has a `trend` sparkline, `/stats` has `scans_by_day`, and findings pages return `facets` (counts by category and tool).
- **Motion, used lightly.** Pages fade in, numbers count up and rings fill. All of it respects "reduce motion", and the animation code loads after first paint.

### Changed
- **Works on tablets and phones.** From 701 to 1023px the sidebar becomes an icon rail. On phones the top bar has the notifications bell and 40px tap targets, dialogs scroll inside the window, tab strips scroll sideways, compare rows wrap, and Tools turns into compact rows.
- **Titles only.** Page eyebrows and subtitle paragraphs are gone across the app. The explanations now live in tooltips and screen-reader text.
- **Smaller first load.** The JavaScript loaded at startup is about 3% smaller than in 0.47.0 (825 KB raw, 245 KB gzip) even with the new charts, because the pages, the chart library and the animation features now load only when needed.
- **Skeleton loaders** on Tools, Scan facets, the charts and the scan page.

### Fixed
- **The trend chart no longer counts failed scans as 0.** Trends and sparklines use completed scans only.
- **The risk card's severity bar** was empty because the API's `critical`/`high` keys were read under the wrong names.
- **Plural fixes** ("1 file"), the phone brand link now has an accessible name, and the History compare rows no longer overflow on phones.
- **The e2e smoke suite** now checks 4 viewports by element right edges (`overflow-x: clip` hid the old scrollWidth check), the tablet icon rail and phone tap targets.

## [0.47.0] - 2026-10-31

### Added
- **Finding details open in a drawer.** On desktop a finding opens in a side drawer, and on a phone it opens in a sheet, so it no longer appears far below the list. The problem is shown first, with an Open in editor link.
- **Better exports.** The Markdown export opens with a verdict summary. The HTML report carries the grade tile and a coverage line, and "Open HTML report in a new tab" uses `?inline=1` under a sandboxed CSP. JSON is now in the export menu, and `report.json` works as an alias of `findings.json`.
- **"Compare latest two scans" in History**, plus a Close button and timestamps with seconds. Notifications name the workspace instead of a scan ID.
- **One feature-flag file (`web/src/lib/features.ts`)** for parts of the UI that aren't finished yet (see Changed).

### Changed
- **Unfinished features are hidden.** The ZAP, Nuclei and Burp template tabs, the pentest "Execute Check" runner, the Rules page and the workspace Dependencies tab are gone from the UI, the navigation, the command palette and the docs. `/rules` now shows the not-found page. The backend code is unchanged, and each feature returns with a one-line flag change once it works end to end. The `bluntcode rules` CLI command for path overrides is unaffected.
- **Search shows each workspace's latest scan by default.** `scope=all` keeps the old behaviour.
- **The grade explains itself.** You get one analyzer-coverage count, a plain-language reason for the grade, and a "provisional" flag when analyzers didn't run.
- **Clearer scan state.** A live scan's headline, badge and pills tell one story ("Running analyzers · X of Y finished"). Missing tools appear as one grouped notice with Set up tools.
- **"Files & rules" is now "Files & paths"** (Include / exclude paths).
- **Faster pages.** The workspace list never walks folders, analyzer runs are batched, and scan comparisons are cached.
- **staticcheck is clean** on Linux and Windows. The e2e smoke suite also covers the regressions fixed in this release and checks that the hidden features stay hidden.

### Fixed
- **Add workspace shows plain-language path errors** inline in the dialog instead of raw Go `stat`/`getwd` text.
- **Suppressing a finding updates the counts, the grade and the status chips.** The UI asks for a reason.
- **OWASP matrix:** TODO markers no longer go under A09, A07/A10 matching is tighter, and percentages are of security-relevant findings.
- **Report:** failed tools no longer show "0" chips, and titles no longer break inside file names.
- **Error states:** a missing item shows "Nothing here anymore" with ways back instead of Try again. When workspaces fail to load, Home shows "grade unavailable" instead of fake zero stats. The Search Columns panel and the CLI tabs no longer overflow on phones.

## [0.46.0] - 2026-10-31

### Added
- **"Playful instrument" UI on Kokonut UI.** The redesign from the `ui/playful-redesign` branch ships: Kokonut UI parts (the animated sun/moon theme switch and split-flap grade letters) over the existing token layer, with a 13/14/16 px type floor, friendlier severity fills for bars and meters, and the earlier UI polish fixes (`ui/polish-safe-fixes`) merged in.
- **Phone layouts for Search and scan findings.** On narrow screens, Search results and the scan findings table turn into cards with labelled File, Tool, Status, Location and Severity lines, so you no longer scroll sideways. The workspace profile picker keeps quick, standard, deep and pentest on one row.
- **Playwright smoke suite (`npm run smoke`).** It runs end to end against a live app: add a workspace, scan, filter, history, tools, rules, settings, theme, axe in dark mode, the command palette, pentest, 404, every route at 1280 px and 390 px, the phone card layouts and the profile picker, and zero console errors.

### Changed
- **One stylesheet.** The old base sheet plus fourteen override and page sheets are now one `styles.css` that reads `tokens.css`. In the process we removed 101 dead rules, 41 dead selectors, 124 declarations that a later rule always overrode, 84 unused custom properties, and an unused keyframe set. Colour literals now live only in `tokens.css`. Rendering stayed pixel-identical across 60 reference screenshots (15 routes, desktop and phone, light and dark).
- **Dead front-end code removed.** We deleted the unused `DataTable`, `StatsOverview`, `TableToolbar`, `MiniSparkline`, `Calendar`, `useStagger` and `filterPresets` modules, the mock chart data and notification helpers, and imports nothing read.
- **The workspace list loads faster.** `GET /api/v1/workspaces` reads the latest and latest-completed scan for each workspace in one query, and scan comparisons load only finding identities, not full rows. With 20 workspaces of 2,000 findings each, the list went from about 650 ms to about 250 ms.

### Fixed
- **The theme applies at first paint again.** Since 0.44.0 the Content-Security-Policy pinned the hash of an older inline theme script, so browsers blocked it and logged a CSP violation on every page load. The hash now matches, and a new test fails whenever the inline script and the pinned hash drift apart.
- **An analyzer that hits its time limit now fails its run.** Previously a killed analyzer could exit cleanly with partial output, which was then treated as a complete result. The run now records "timed out after … and was stopped" and drops the partial findings.
- **`bluntcode tools uninstall` accepts any tool in the manifest**, even one with no artifact for the current platform.
- **Report and fingerprint paths always use forward slashes** in JSON, HTML, Markdown and SARIF output, and in ignore patterns, whichever OS produced the scan.
- **Update apply checks offline mode first:** it returns 409 when offline, before the "not supported on this OS" check.
- **Dark-mode Low severity reads as one colour.** The Low bar fill now matches the Low text tone, and the Low pill border no longer drifts blue.

## [0.45.1] - 2026-10-26

### Fixed
- **The README's video embed renders as a clickable poster.** GitHub's markdown sanitizer strips the inline `<video>` element, so the 0.45.0 README shipped the caption and links with no player; the embed is now a poster frame from the film linking to `marketing/market-video.mp4`, which renders everywhere GitHub renders images.

## [0.45.0] - 2026-10-26

### Added
- **Market video, embedded in the README.** A 35-second product tour (1920×1080, 30 fps, muted autoplay) rendered in the shipping Coral look — the README hook, a `bluntcode scan` terminal run with all twelve analyzer chips lighting up and severity counts ticking up, the Risk Board grade tile and ledger building live, the four headline capabilities, and the one-line install command held for reading. The film ships in-repo at `marketing/market-video.mp4` (playable straight from the README, with a "▶ Video" link in the header row); the HyperFrames project that renders it is kept outside the repository.

## [0.44.0] - 2026-10-23

### Changed
- **Full UI re-theme — "Coral", replacing 0.43.0's Blueprint.** One pass over the same token layer, the opposite direction: warm paper ground with cotton letterpress cards (lit top edge, soft cast, 8px radii) instead of prussian keyline drafting; General Sans (bundled locally, no webfont fetch) for text with Geist Mono reserved for figures, paths, and code; deep coral as the single accent voice in both themes, and a warm ink board for dark mode rather than a cyanotype sheet. Content and wiring untouched: all links, fields, handlers, and test hooks kept (49/49, 40/40, 429/429), 561 web tests green.
- **Fields are ruled, not whispered.** Every input, select, textarea, and code editor now draws its edge in one `--color-field-edge` ink (3:1 minimum), replacing the near-invisible hairlines Blueprint used on controls; skip-link and warning callouts follow the same rule.
- **The active rail marker is part of its pill.** The current-page indicator in the side rail was a detached coral tick floating in the gutter (and it disappeared entirely under `prefers-reduced-motion`); it is now an inset accent edge on the pill itself, present in every motion preference.
- **Dark-theme legibility for warning and severity text.** Amber warning text was raised to AA contrast against the warm board, and the "low" severity segment of the mini severity bar carries enough chroma to read against its track.

### Fixed
- **Light-theme card separation.** Cards sat at ~2% lightness above the ground with 90%-lightness dividers, so panels and the activity feed barely separated from the page and the verdict card's stat row had no visible divider; cards are now cotton stock a clear step off the paper, and rule tokens were deepened so hairlines draw.
- **Ground hue drift.** The light theme's paper leaned pink at hue 55–60; the desk and stock were re-anchored to hue 70–78 (neutral warm grey).
- **Rule editor field contrast.** The code editor's frame (Monaco container and textarea fallback) drew a 1.6:1 edge; both now use the field-edge ink.

## [0.43.0] - 2026-10-23

### Changed
- **Full UI redesign — "Blueprint".** Every page was re-themed in one pass (Hallmark redesign, content and wiring untouched: all links, fields, handlers, and test hooks kept; 561 web tests green). Dark mode is now a cyanotype blueprint sheet — deep prussian ground, white line ink; light mode is its whiteprint negative, near-white paper with prussian ink. Both themes live in one rewritten token sheet, so severity colors, category colors, charts, and states move together between themes.
- **Structure is drawn, not boxed.** Cards, rounded corners, and drop shadows are gone from the design system: surfaces separate with hairline keylines, every corner is square, and elevation is expressed as concentric keyline rings instead of shadow. Headings are set in a drawn display face (Chakra Petch, bundled locally, no webfont fetch) with body text in IBM Plex Sans; monospace is reserved for what is actually code, paths, or measurement. The design-system CSS no longer ships its own duplicate color block — tokens resolve from one place.
- **Motion is down to what carries information.** The scan-complete confetti burst, the live-board pulse, and animated bar widths are removed; the progress bar now scales on `transform`, focus states are drawn as outlines rather than border swaps, and glass/blur effects are gone. `prefers-reduced-motion` still silences the rest.
- **Labels read as sentences.** Tracked uppercase and monospace-styled labels across tables, nav, badges, and panels are set in the body face in sentence case; eyebrow captions are quiet meta lines instead of spaced-caps banners. Prose separators follow one rule: mid-dots and em-dashes in explanatory copy became commas or "to" ("Showing 1 to 6 of 7 scans", "↓ 4 fixed, ↑ 1 new").
- **The dashboard ledger shows a readable window.** It renders the first 12 rows with a "Showing 12 of N" note instead of scrolling inside a capped box while the feed beside it lists ten.

### Fixed
- **Phone-width overflow (375px) across pages.** Search-result location paths, the workspace detail path, copy-path code blocks, and ledger language lists laid out at full intrinsic width under their neighbors or clipped off-viewport; all now wrap (`overflow-wrap: anywhere`) instead of truncating or overflowing. Sticky bars that stacked on each other (app rail vs table heads, doubled table heads) no longer fight — one of each pair is offset.
- **Dark-theme contrast for state text.** Scan-state badge text and danger text now use dedicated text tokens; dark-mode danger text was raised to meet AA contrast.

## [0.42.0] - 2026-10-10

### Changed
- **The dashboard's verdict is on the page, not behind a click.** The board's headline — risk grade, weighted score, total findings, severity distribution, coverage caveat — sat inside a collapsed `<details>` labelled "Current assessment details and severity distribution", so the landing screen showed four counter cards and a table with no answer to "how bad is it". The panel now opens the page, and because it already carries every one of those numbers, the four counter cards below it were removed rather than restated: they duplicated the verdict's own figures, including one pair that disagreed ("Incomplete assessments 7" against the caveat's "6 of 17 scanned workspaces ran with partial analyzer coverage").
- **Search results name the file and the line.** The Location column was a single ellipsised path pill in a 21% column, which clipped at about twenty characters — a row read `…/pentest/pentest_te…`, so the only thing that identifies a finding was the part cut off. The cell now renders `basename:line:col`, which never truncates, followed by the parent directory as the portion that absorbs the truncation. The full path stays on the cell's title.
- **Scan history stops printing each date twice.** A row older than a week rendered `16 Sept 2026 · 16 Sept 2026, 00:29:26`; the disambiguating stamp is now the clock alone.
- **Insight cards carry their count, not their chart type.** The uppercase caption pills — "sparklines per workspace", "donut", "files per language" — described their own box back at the reader. They are replaced with the number each card does not already state ("8 scans", "3 of 5 bands", "9 languages").
- **The dashboard's two columns balance.** The activity feed is capped at ten most-recent rows while the ledger lists every workspace, so the shared surface ended with roughly 1,100px of empty card in one half. Both columns now end on the same line; the analyzer-readiness strip moved from a full-width bar at the page bottom into the short column; the feed reports its window ("Showing 10 of 86 scans") instead of looking arbitrarily truncated; and the ledger list scrolls within a readable window rather than stretching the pair to match the longer half.
- **Mobile chrome is one bar, not two.** A phone viewport stacked the app bar and a breadcrumb/search bar about 110px tall, printed the app name twice, and crushed its own search label to "Search comman…". Below 700px the breadcrumb bar is gone and its command-search control moved into the bar that remains.

### Fixed
- **Workspace "Fix these first" showed three visually identical rows.** Three findings sharing a rule and a file differed only by line number, and that line number lived in an ellipsised `relative_path` column at the row's far end. The location now leads the message as `auth-flows.spec.ts:189:17`, so the rows are distinguishable, and it is short enough to stay visible on a phone, where hiding it left nothing to tell the three apart.
- **Summary-card sparklines read as stray marks.** They were hard-coded 64×20 and stranded at the right edge of a ~350px card. They now fill the width the label and number leave them, using the same trend data already supplied.
- **Saved searches shipped two competing features.** The search sidebar listed a text-only "Saved Searches" panel and then, 400px below it, a floating `Saved` button storing full filter presets on a different localStorage key. They are merged into the single named-preset list inside the section that already carried the heading, with the save-current action in that section's header and disabled when there is nothing to save.
- Two ledger chips that were clipped off the viewport at 320px now wrap instead of disappearing.

## [0.41.0] - 2026-10-07

### Changed
- **CLI Documentation Overhaul**:
  - Added sticky Quick Jump Bar with command pills, smooth scroll offsets, and live matching command counts to eliminate vertical navigation fatigue.
  - Added 4 one-click workflow presets (`CI Gate (High+)`, `Fast Local Lint`, `Deep Markdown Audit`, `Pentest DAST JSON`) to the Command Builder with a live Flag Explainer breaking down each option in plain English.
  - Enhanced Start Here guide with inline 1-click copy buttons for primary commands and visual profile ladder chips.
  - Added instant search clear button (`✕`) and back-to-top (`↑ Top`) links on every command card.
  - Corrected `docs/CLI.md` risk score documentation to accurately reflect the unbounded weighted score with A–D letter grade bands.

## [0.40.0] - 2026-10-07

### Added
- Shared page design with light/dark tokens, responsive navigation drawer, breadcrumbs, assessment metrics, consistent cards and tables.
- Scan review endpoint and dialog using the same discovery and file overrides as execution, with profile routing, tool readiness and analyzer network details.
- Workspace-scoped finding notes in the local database, with browser-note import and confirmed deletion.
- Explicit full-report, filtered-findings and loaded-row export scopes; direct finding links from workspace priority findings.

### Changed
- Workspace profiles initialize from the saved default. Source previews show the current-source caveat visibly.
- Dependency graph and custom-rule execution show honest unavailable states instead of generated findings or connections.
- OWASP classification shows loaded evidence and exact finding links rather than compliance pass/fail claims.

### Fixed
- Dashboard assessment coverage is paired with the completed scan that supplies its counts.
- Missing risk data displays unavailable rather than zero. Missing analyzer status is never counted as ready.
- Async page loads ignore responses after dependency changes or unmount; scan-history pruning requires confirmation.
- Non-Windows compilation includes the platform helper referenced by the shared managed analyzer lifecycle.
- **Scans now work on every repository type, not just Python/JS/TS.** A
  battery of synthetic repos (Go-only, Terraform-only, Dockerfile/Kubernetes,
  lockfile-only, Python-only, mixed) exposed three cross-type failures, all
  verified live against real scans:
  - Trivy refused to plan on workspaces whose selected files carry no
    yaml/json/toml/dockerfile/terraform file, even when discovery tracked
    dependency manifests (go.mod, requirements.txt, Gemfile). The refusal was
    recorded as a FAILED analyzer run, so plain Go and Python repos finished
    every deep scan as `completed_with_warnings` (exit 3) with zero trivy
    coverage. Dependency inputs now count as applicability (the osv
    convention); a python-only deep scan runs all 10 analyzers to completion,
    exit 0.
  - A quick scan of a Go/Terraform/infra-only workspace landed state `failed`
    because zero quick-profile analyzers applied — nothing had actually
    failed. `successful == 0` now distinguishes the two cases: analyzer
    failures still fail the scan; "nothing applies at this tier" completes
    with a scan note ("no analyzer in the quick profile covers this
    workspace's file types… try the standard or deep profile") so these repos'
    CI stops breaking on a healthy no-op scan.
  - A workspace whose only signal is a lockfile (package-lock.json,
    Cargo.lock) aborted at the empty-selection gate with "No supported source
    files were selected" even though osv, trivy, and license-scan analyze
    dependency inputs discovery tracks. The gate now requires neither source
    files nor dependency inputs to fail; a lockfile-only standard scan
    completes with the license finding.
- Scan notes (drift, incremental reuse, zero-coverage) were written to the
  database but never shown by the CLI summary; the human output now prints
  them as a `Note:` line on completed scans.

### Changed
- **Risk board decluttered.** Each workspace row carried the same risk fact
  three ways (grade tile, risk-level text, "N risk" chip at the far edge)
  plus a full "Run scan" split-button on every row. The grade tile and its
  score are now one object (letter + number beneath), the duplicate chip is
  gone, row scan controls are quiet icon buttons (accessible names intact,
  the header keeps the page's single primary), and the tools footer is one
  sentence that names any not-installed tools instead of a wall of analyzer
  id chips.
- **CLI docs lead with meaning instead of flags.** `bluntcode cli` opens with
  "START HERE" (scan / findings list / report) and a 30-second version
  (what a scan does, the four profiles, the exit-code contract); `bluntcode
  cli scan` gains WHAT IT DOES, a PROFILES guide (what runs, how long, when
  to use each tier), the full EXIT CODES table, and goal-oriented RECIPES.
  The web `/cli` page gets the same "Start here" panel above the reference,
  which hides itself while searching.

## [0.39.2] - 2026-10-03

### Changed
- **A 12px reading floor for UI text.** The type scale shipped with an
  11px step (`--text-2xs`), a global `code { .82em }`, bare `<small>` at the
  browser's 0.8em, and 55 hand-written `text-[9|10|11px]`/`text-[0.65rem]`
  utilities on top — measured live, the app rendered **103 elements below 12px
  on Home, 252 on the CLI page, 113 on Pentest, 62 on Tools, 51 on Search**
  (10px truncated paths, 10.7px line numbers, 9.1px sort arrows). The floor is
  now enforced at the sources: `--text-2xs` is 12px, `code`/`small` use
  `max(.85em, 12px)`, every sub-12 utility is gone, and the summary-card /
  pill-count labels moved onto the token. After: **zero** sub-12px text on
  every route at 1440 and 390 widths, no wrapping or truncation introduced
  (before/after plates in `.playwright-cli/compare/`), all 16 rendered-loop
  claims still PASS, 553/553 vitest, contrast audit PASS.
- Hit targets under 24px fixed where people click most: the Pentest suite's
  per-test enable checkboxes were 16px (now 20px inside a padded label), the
  search column-picker checkboxes were 14px, the view-mode toggle 22px, and
  the per-line occurrence links 23px.

### Fixed
- The generated `sonar-project.properties` carried only the user's excludes,
  so SonarQube (`sonar.sources=.`) walked the entire workspace and read every
  binary it found as UTF-8 — measured at ~50 "Invalid character encountered"
  warnings and 80s of preprocessing on a real workspace that ships images. The
  properties now also exclude binaries no language sensor can inspect
  (images, fonts, archives, media, executables); user excludes are untouched.

## [0.39.1] - 2026-10-03

### Fixed
- Navigating between two running scans (a "View scan" toast, a workspace link)
  carried the first scan's live events into the second scan's "Results so far"
  totals, progress bar, and stage list until the new stream replayed — the live
  state now resets the moment the scan id changes.
- "Is anything running" checks (the close-app warning, the Home activity feed's
  Running filter) matched a hand-picked subset of scan states and went quiet
  through `preparing`/`discovering`/`normalizing`/`generating_report` — exactly
  the minutes a big scan spends mid-flight. Both now treat every non-terminal
  state as active (`isActiveScanState`).
- The Suppressions panel's Export CSV stayed an enabled link pointing at a
  revoked blob URL after the last suppression was restored; with nothing left
  to export it is a disabled button again.
- The report's bulk "Export selected CSV" quoted only the message column, so a
  path or rule id containing a comma shifted every later column. It now builds
  the file through the shared `toCsv` helper, which quotes any field that needs
  it (and adds the BOM Excel needs).
- Removing a workspace while one of its scans was mid-flight cascaded the scan
  row out from under the running engine — its writes then landed against
  deleted rows and the scan page polled a vanished scan. The delete is now a
  409 `SCAN_IN_PROGRESS` until the scan is terminal, the same contract
  `DELETE /scans/{id}` already had.
- `PATCH /workspaces/{id}` accepted and stored any `default_profile` string,
  which then failed every later one-click default scan with `INVALID_PROFILE`.
  The boundary now validates the four profiles and resets an empty value to
  `standard`, the same default `CreateWorkspace` applies.
- The search page's analyzer facet was a hardcoded twelve-id list; chips now
  derive from the analyzers actually present in the served results, and the
  advanced query builder merges the backend's live analyzer inventory, so a
  new analyzer becomes filterable the moment it returns a hit.
- `DataTable` printed "Showing 1–0 of 0" above dead pager buttons for a
  zero-total page; the pager now renders only when there is something to page.

## [0.39.0] - 2026-10-03

_Not tagged or released; these changes first shipped in 0.39.1._

The UI had a good palette and a good type ramp and still read as flat, because
**every object on every page was painted with the same recipe**. The measure
pass (`scripts/ui-loops/measure.mjs`, a new gate) found **2 distinct
border+radius+shadow treatments across every bordered panel** in the running
app: the risk verdict, the workspace ledger, the activity feed and an analyzer
status footer strip were all the same box, so a page had no way to rank its own
content. Everything below is either that fix or a defect the pass exposed on the
way to it.

### Added
- **`scripts/ui-loops/measure.mjs`** — eight rendered-geometry gates that re-derive
  every claim in this release against a live server and a real corpus, in both
  themes. jsdom loads no CSS and cannot see a track that is 7px short, so these
  have to run in a browser; every number quoted below comes from it rather than
  from reading the cascade.
- **Three named surface tiers** (`web/src/css/hierarchy.css`, tokens in
  `tokens.css`): `sunken` for recesses inside a panel (table heads, code wells,
  tree interiors), `base` for a panel on the canvas (the default, ~80% of boxes,
  so the ones that don't stay quiet), and `raised` for **one object per page**.
  The rule that makes it work is that a page gets exactly one raised surface —
  spending it on a footer strip as readily as on the verdict is what had made
  everything rank equal. `data-focus="hero"` is the opt-in hook, so "one per
  page" is enforceable by reading the markup.
- **`--text-page-title`** — one title size for every route's `<h1>`.
- **Collapsed filter rails** on the report toolbar (`leadingWithSelection`): the
  Tool and Type rails show their top 7 by finding count and hide the tail behind
  a `+N` disclosure. A selected option outside the top 7 is *promoted* into the
  rail rather than left behind a closed disclosure, which is the case that would
  otherwise look like the filter had silently stopped applying. Nothing becomes
  unreachable.

### Changed
- The severity ribbon, the ledger, the feed, the verdict, cards, tables and the
  empty/error states all read from the three elevation tiers instead of
  restating a border/radius/shadow triple. Dark mode shifts `raised` 19% → 23%
  and `sunken` to 17%; light mode cannot shift `raised`'s fill (white is already
  the top of the ramp) so its extra step is an edge and a shadow, which is how
  elevation reads on a real surface anyway.

### Fixed
- **The home hero rendered as `5740findings across the latest completed scans of 10
  workspaces.`** `.verdict-hero` was a flex row with `align-items: baseline`
  holding three things: the 72px count, the word "findings", and 16px prose.
  Baseline alignment is only meaningful between type of comparable size — it
  lines 72px type up with 16px type by *dropping the small type to the big type's
  baseline*, which is precisely what jammed the largest number in the app against
  a paragraph with no space between them. The count and its unit are now one
  figure and the scope sentence is a caption beneath it.
- **The hero's accessible name was three fragments with no word boundaries.**
  Putting the figure and its caption on separate lines means the whitespace
  between them collapses (a flex container ignores whitespace-only text), so the
  name went from one sentence to `"21"` / `"findings"` / `"across the latest…"`.
  One `aria-label` on the parent with the children `aria-hidden` restores a
  single clean sentence.
- **Two `<AppFooter>` in the DOM.** `App.tsx` rendered it inside `.app-content`
  *and* again at the frame root.
- **Two `<h1>` sizes across the app** (40px on most routes, 28px on the report
  page). Two independent causes, both real: the report title was a
  **65-character sentence** (`Critical risk — 2,899 findings, 50 critical —
  coverage incomplete`) carrying verdict + counts + caveat at once, and it had its
  own `clamp()` in `analysis.css`; separately, `identity.css` is imported *after*
  `styles.css`, so the 40px title rule there silently beat any token rule written
  in `styles.css`. The title now carries the verdict alone (`Critical risk`) with
  the counts and the caveat in their own line, and both sheets read one token.
- **The scan page could have lost its honesty in that split, and did on the first
  attempt.** Two states need two different qualifications — `completed_with_warnings`
  needs "coverage incomplete", `interrupted` needs "partial results below" — and
  both were welded onto the end of the title. Moving them out is exactly the
  regression the existing "partial results below" assertion exists to catch: an
  interrupted scan that reads identical to a finished one invites treating half a
  scan as the whole thing. The caveat is now derived from the state, so neither
  can reach a rendered page unqualified.
- **The report toolbar wrapped onto extra rows.** Nine tool chips in a single row
  is a wall of `Tool | Ruff 3 | Biome 1819 | Gitleaks 835 | …` text; the rails now
  fit one row with a disclosure for the tail.
- **The files page spent 821px of tree beside a 302px rules panel**, in a
  1.2fr/0.8fr split chosen for a layout that no longer existed, and clipped its
  own list. Rows are 44px → 32px, the tree's inner scroll is gone, and the panels
  are 1:1 — the rules panel is where the editable glob pattern lives, so it is the
  one that wanted the width.
- **The eyebrow tell on all 13 routes.** Every page rendered an uppercase label
  above a title that already said the same thing: `DASHBOARD` over "Risk board",
  `WORKSPACE` over "Blunt-code", `FINDINGS SEARCH` over "Search findings", `FILE
  SELECTION` over "Blunt-code — Files". Nine labels, zero information. It is now a
  quiet metadata line *under* the title. The scan hero's label survived, because
  what it carries (`Scan · standard profile` + the state badge) is the scan's
  identity and its outcome, neither of which the new shorter title states — but its
  volume was wrong, so it lost the uppercase and the mono.
- **The rail withheld 17.2% of a 1440px viewport**, with a fake search box parked
  ~500px above the list's midpoint and "Switch to dark theme" — a twice-a-session
  preference — given a full row beside Settings. Now 15.0% (216px, verified zero
  labels truncated), the search box sits with the other utilities below every
  destination, and the theme toggle is an icon button in the utility cluster
  rather than a nav destination.

### Fixed (build)
- **The gofmt gate was reporting failures that did not exist.** `verify.ps1` compares each flagged file against `gofmt`'s output, but it captured that output through PowerShell's native-command pipeline, which decodes stdout with `[Console]::OutputEncoding` — still **ibm850** on a stock Windows console. `gofmt` writes UTF-8, so every non-ASCII character in its output decoded to mojibake and failed the comparison against the UTF-8 file on disk. Measured here: **83 correctly-formatted files reported as drift**, and zero after pinning the encoding to UTF-8.

  The nastier half is the direction it fails in. It only ever produced *false* drift, never missed real drift, so a genuine formatting regression would have been buried under 83 lines of noise — or, on a machine whose console happened to be UTF-8, the gate would simply have agreed with everything. Which is why it read `ok gofmt` earlier in this same session and `FAIL gofmt` later: something in between changed the console code page. A gate whose verdict depends on the code page of whoever ran it is not a gate. The encoding is now pinned for the whole script and restored on exit.

### Removed
- **Five stale markdown files and a duplicated asset**, all superseded and all git-committed, so `git show HEAD~1:<path>` still recovers any of them:

  | Deleted | Why it was dead |
  |---|---|
  | `blunt-code-build-spec.md` (89 KB) | The V1 planning spec. Describes a product with "CI/CD integrations in V1: None", three analyzers and no CLI. The app now ships twelve analyzers, a full headless CLI, and GitHub Actions. |
  | `IMPLEMENTATION_STATUS.md` (18 KB) | Stopped at milestone 12 / release 0.6.0. The build is at 0.39.0 and `CHANGELOG.md` is the record. |
  | `UI_POLISH_100_LOOPS.md`, `UI_POLISH_140_LOOPS.md`, `UI_POLISH_153_LOOPS.md` | Loop-by-loop UI history, superseded by `CHANGELOG.md` at 177 KB. Nothing referenced them. |
  | `logo-showcase.html` | A fourth copy. `web/public/` is the source, `web/dist/` and `cmd/bluntcode/static/` are generated. Four copies of one HTML file is how they drift apart. |

- **Build and tool detritus, 800 MB → 395 MB**: the `bluntcode.exe~` editor backup, release zips 0.24.0–0.36.0 (0.37.0 kept), the `.playwright-cli` capture sweep and prior-session audit scripts, and the `.delta` / `.ruff_cache` / `.workbuddy-ai` / `.mimosa` / `.scannerwork` scratch directories. Nothing here is tracked or regenerable-only-with-effort.

## [0.38.0] - 2026-10-03

_Not tagged or released; these changes first shipped in 0.39.1._

Thirteen loops, all found by measuring the rendered app in a real browser against
a real corpus (10 workspaces, 2,899 findings, 13 scans) rather than by reading the
source. Full write-up, with before/after numbers and a reproduction script, in
[`UI_POLISH_153_LOOPS.md`](https://github.com/sanketpatel32/Blunt-code/blob/240c367eecf5a78104c3abdc3411ece6af763523/UI_POLISH_153_LOOPS.md).

### Fixed
- **The severity ramp existed, and three surfaces refused to use it.** `--color-sev-*` has been the app's ordered severity ramp since v0.19, but the Insights donut and the search facet each carried their own hand-rolled map, and each was wrong differently. The donut painted `critical` **and `high`** the same colour — the two worst bands indistinguishable, which is the one distinction a severity ramp exists to draw — painted `info` with `--color-success` (green is this app's *good*, so 608 informational findings read as "fine"), and painted `low` with the interactive accent blue. The search facet had the mirror bug: `low` **and** `info` were both faint ink, so the two mildest bands were indistinguishable in the one panel whose job is choosing between them. One `SEVERITY_COLOR` map in `lib/chartData.ts` now serves every surface, and a test asserts five distinct values with no severity wearing the accent or a success hue.

- **Five severity bars were drawn on five different scales.** The search facet computes widths as percentages of one shared scale — and the comment says so proudly — but each meter was a bare flex item in a `justify-between` row, so it inherited whatever width was left after the label and the count badge. Measured on the live corpus: tracks of **118.3 / 114.1 / 93.2 / 124.0 / 129.9px**. Medium's declared 26.8% rendered as 25px and low's 18.3% as 22.7px — a 2px gap for a 2.15× difference in findings, purely because medium's track was the shortest. The numbers were right and the chart was still lying, because the eye compares pixels, not percentages. Fixed-width label and count slots make the meter the only elastic thing on the row: **all five tracks now measure 80.0px.**

- **Five scans, five identical labels.** The history table's date column degraded to a bare date past a week, and the absolute stamp beside it was gated to `age < 7 days` — so every older row got exactly one label. Five consecutive scans all rendered `24 Aug 2026`, on five rows whose entire purpose is to be told apart; two had different finding counts and no visible way to say which was which. The clock is now added precisely when the relative label stops carrying order. Minute precision proved not to be enough — the first attempt still produced two identical labels, because scans seconds apart are routine for `--watch` and CI reruns — so the disambiguating stamp carries seconds. Recent rows keep minute precision, where "3 minutes ago" already orders them.

- **A raw Java exception was rendering in the report.** Analyzer failures were shown verbatim, so a real SonarQube failure reached the screen with two internal component UUIDs, a Java object dump, and the file path stated twice, pushing the one actionable sentence across four lines. `humanizeAnalyzerError` strips the keys and the dump, promotes a raw analyzer id to its display name, and falls back to the untouched text if stripping would leave nothing — so it can never render a blank chip. The original stays on `title`.

- **A sparkline was orphaned onto its own flex line, then thrown 900px from its label.** The workspace verdict strip always wraps its third card, and `min-width: 12rem` could not hold icon + number + label + a 64px sparkline — so the chart wrapped onto a line by itself and `margin-left: auto` parked it at the far right of an empty region, reading as a broken render. Once inline, the stretched card then threw it to the far right edge anyway. The label is now the shrinkable element, the sparkline can no longer wrap or squash, and the cards are width-capped. **Measured gap: ~900px → 8px.**

- **The default state was the loudest thing on the files page.** `.tree-row` tinted *checked* rows, so a freshly opened workspace — where every path is included, which is the default and carries no information — painted all 27 rows the same pale accent. The two rows you had actually excluded looked exactly like the 25 you had not. A background wash is only good for marking the exception, so the selector is inverted: default rows go quiet, anything not fully included is washed, and indeterminate directories match too.

- **The data directory was printed twice, and every setting's value floated 900px from its label.** Settings showed `C:\Users\...\BluntCode` as a read-only row under Privacy *and* again 40px below under Data folders, so the page opened with the same 34-character string twice and read as two directories. `.setting` was also `space-between` across 1140px, putting "Default scan profile" at x=270 and "Workspace managed" at x=1170 with nothing joining them. One mention now, and a bounded value column: **worst label→value gap ~900px → 128px.**

### Changed
- **Nine accent-blue "Open" links down one column.** This was the *third* parallel class for the repeated per-row link — v0.32 caught `.row-action`, v0.36 caught `.text-button`, this one was `.search-row-open` — which is why the same defect survived two sweeps that each fixed one of the others. Nine links, all full accent, stacked down a 25-row result set. An action repeated once per row cannot also be the page's emphasis, because by the ninth row it is furniture.

- **The grade tile became a gauge.** The board sorted six workspaces by score — 6489, 4682, 1195, 950, 869, 14 — then printed the same `D` on all six, because D means "50 or more" and D is open-ended: six identical dark-red tiles ranking nothing, beside a sort order that had just done the ranking. Each tile now carries a 3px depth gauge on its bottom edge, painted in `--grade-ink` so it reads bright on grade D's solid fill and dark on the soft fills of A/B/C — legible on all four, with no existing background/ink pairing disturbed. Depth is per-band and resets at a boundary, so a C at the top of its band still fills more than a D at the bottom of its. **10 rows, 10 distinct depths.**

- **"2 findings fixed" stopped being the loudest block on the report page.** The What-changed card was a full-bleed success-soft panel with a saturated rail and a 24px green numeral — ~200px of bright green reporting two fixed findings, under a red hero saying 2,899 findings and above an amber coverage warning. Three saturated banners in a row, and the smallest fact was the brightest. Loudness is a budget: the semantic now lives in the rail and the ink, matching how severity rows already encode themselves.

- **The board's severity ribbon gained boundaries and an order.** A 20px, full-saturation, five-hue bar across the full card width — the loudest object on the landing page, encoding the least actionable thing there. Segments are now separated by a 2px inset rule, so each band reads as a discrete quantity rather than blending, and `--color-sev-low` / `--color-sev-info` (two blues of nearly equal lightness that read as one ambiguous slab) step down in chroma so the ribbon reads hot-left, cooling-right.

- **The history date filter lost its duplicate calendar icon.** Every field carried the app's own calendar SVG *and* the browser's picker indicator — four icons for two controls, and genuinely ambiguous which opened the picker. The native indicator is styled into the design system and is now the only affordance, keeping native date entry, keyboard support and locale formatting. Both fields also start empty, and `dd-mm-yyyy` gave no hint that "empty" means "no bound", so an inactive filter read as a broken control; unset fields are now dashed and faded until a date lands.

### Notes
- Three of these were found by the measurement script rather than by eye, and one of those three exposed a fix that had not worked at all: the grade-tile wash used `--grade-edge`, which is `transparent` for grade D by design, so it silently did nothing on exactly the rows that needed it. The screenshot looked unchanged and the tempting conclusion — "the CSS must be wrong" — was the wrong one.
- Two of the new tests failed on first run and were right to: `humanizeAnalyzerError` returned an empty string for empty input, and the depth gauge was asserted monotonic across a band boundary, which it is not and should not be. Both were the tests being wrong about the intent, and both are now asserted explicitly.
- Tests that asserted the old *presentation* were rewritten to assert the new intent, not deleted: the same-day collision test now requires that no two rows render the same label, and the settings test counts path occurrences instead of matching a string.
- The evidence is reproducible. `scripts/ui-loops/` carries the three scripts that produced every number above — a full light/dark capture sweep, a PASS/FAIL verifier, and a side-by-side plate generator — with a README on why these defects are invisible to jsdom and therefore cannot be unit-tested.
- 529 web tests passing, up from 506. Contrast audit unchanged and green.

## [0.37.0] - 2026-09-28

### Fixed
- **The agent docs quote the version they ship with again.** The agent guide rides in seven copies (repo-root canon, the go:embed copy behind `bluntcode llm`, the static-embed pair behind `/llm.txt` and `/llms.txt`, and the Vite sources they are rebuilt from) and they had drifted to three different versions — an agent asking the binary for its own docs read `0.23.0` on a `0.37.0` build, with a release-ZIP name to match. All copies now say 0.37.0, and `cmd/bluntcode/agentdocs_test.go` holds the whole set to the canon: any version bump that misses a copy, CHANGELOG or `web/package.json` now fails `go test` instead of shipping.
- **A disabled button now reads as disabled.** The design-system `Button` had `disabled:opacity-50` in its base classes, which is right for every variant with a transparent or neutral background — halving the opacity of a ghost button just greys its text, which is exactly what "off" should look like. It was wrong for the two **filled** variants, because there the fill *is* the identity: halving a saturated accent does not yield a greyer accent, it yields a **lavender** one — a different hue that still reads as filled, prominent and clickable.

  On the files page this made a disabled **"Save selection" look like the most important control on screen**, sitting beside a perfectly healthy "Reset" that read as the secondary. The filled variants (`default`, `destructive`) now shed their fill when disabled and opt back into full opacity, so they land as a neutral outlined button. Nothing about a disabled primary should still be shouting. Ghost, outline, secondary and link are untouched, because for those the fade is correct.

- **The files page stopped printing the same number twice.** The tree panel head carried a `35 top-level` badge while `35 paths loaded` sat 340px below it. These are *different* numbers — entries in the root listing versus paths currently expanded into the tree — which coincide on first load and then diverge the moment you open a folder. Seeing the same figure twice in two different treatments read as a rendering bug rather than a design. The loaded count is the one that changes, and therefore the one worth watching, so it is the only one that stayed.

### Notes
- The disabled-button fix had to land in **two** places: the design-system `Button` (cva variants) and the legacy `.button.primary` in `styles.css`. The first attempt only touched the latter and the screenshot did not change at all — the files page uses the shadcn component, not `.button`. Worth remembering that this app has two parallel button systems.
- A test now asserts the class contract on `buttonVariants`, because jsdom loads no CSS and computed styles cannot prove it. It also asserts `ghost` is *not* given the treatment, so the fix cannot spread to variants where fading is the right answer.
- 506 tests passing.

## [0.36.0] - 2026-09-28

### Fixed
- **Six identical blue "Open report" links stopped shouting.** The history table repeated one action down an entire column, and every instance wore the accent. An action repeated once per row cannot also be the page's emphasis — by the sixth row it is furniture, and accent spent on furniture is accent spent on nothing. The links are quiet ink by default and lift to accent on hover, which is the same treatment the workspaces table got in v0.32.0.

  Worth recording *why* it survived two versions: that pass caught `.row-action` and the history table uses `.text-button` for the same job. The fix was right, the sweep was incomplete. The new rule is scoped to `.table-actions` on purpose — a text-button that appears **once**, like the cancel in a comparison prompt, is a real one-off call to action and keeps its accent. Only the repeated column goes quiet.
- **The history count told you the size but not your position.** `17 scans` sat at the top right while six rows were on screen and the footer said `Page 1 of 3` — two true numbers that never reconciled, leaving the reader to do the subtraction. The count now reads `17 scans · 1–6`, the same information the workspaces table already showed for the same reason. The range appears only when there is more than one page: on a single page `1–6 of 6` is arithmetic with no payoff, and the footer already says `Page 1 of 1`.

### Notes
- Both fixes were found by reading the rendered page top to bottom, not from the source. Neither would be visible in a diff.
- The net effect on that page is that the data now carries the colour. `61 high · 214 medium · 217 low` was always the most useful thing in the row, and until the action links went quiet the eye had to get past six blue links to reach it.
- Two new tests: the range appears when paginated, and is correctly absent when not. 505 tests passing.

## [0.35.0] - 2026-09-28

### Changed
- **The rules page stopped saying the same thing three times.** The header carried "Local scratchpad — not sent to the backend", the description said "save locally", and the editor's own description said "Saved to localStorage". Three statements of one fact inside 400px reads as anxiety, not reassurance — as if the page were not sure you had understood. The privacy claim is real and worth making, so it is now made **once, where the user is about to do the thing**: on the editor itself, next to the storage key. The header keeps the count and the `Ctrl+S` shortcut, which are different facts.
- **The CLI page stopped enumerating the exit codes twice.** A "Standard Exit Codes" card listed all six, and the `bluntcode scan` description repeated all six in a run-on sentence roughly 400px below. A reader scrolling the page met the same enumeration twice. The full table of meanings now lives in exactly one place; per-command text says only what that command adds — that it exits 0 when clean and 1 when the gate trips, and points at the card for the rest.
- **The exit-code legend is more scannable.** The card read `0 = Clean / success, 1 = Gate tripped or issues found, …` with a repeated `= <adjective>` between every pair, which made a six-item list read as a sentence. It is now `0 clean, 1 gate tripped, 2 usage error, …` — same information, set as a list instead of prose.

### Notes
- Found by reading the rendered pages rather than the source. Both were invisible in a diff: the repetition was spread across three sibling elements, and each instance was individually reasonable.
- The CLI page was also showing a **stale v0.31.0** while the footer read v0.34.0. That was a leftover dev process holding port 8787 from three versions back, not a product bug — the version comes from `/api/v1` and was correct once the stale process was killed. Worth knowing if a version ever looks wrong here: check for an orphaned `bluntcode.exe` first.
- 503 tests passing.

## [0.34.0] - 2026-09-28

### Fixed
- **A table cell was not a table cell.** `.table-actions` sets `display: flex`, and the tools table put that class on the `<td>` itself. A `<td>` with `display: flex` drops out of the row's layout entirely: `vertical-align` stops centring it and it paints its own `border-bottom`. The visible result was the tools table showing **two sets of row hairlines offset by half a row**, running the full height of the Actions column — a seam that reads as a rendering glitch rather than a design choice. The flex box now lives on a `<div>` inside the cell, which is what the other two call sites (`HistoryPage`, `WorkspacesPage`) already did. Guarded by a test that asserts the structural invariant, and documented at the rule.
- **One saturated blue pill in the product.** The language-family filter painted its selected state with a hand-rolled `bg-[var(--color-accent)]` fill — the only control in the app spending a full accent fill on a *filter state*, and it directly contradicted the status filter a few inches above it, which shows the same concept in quiet grey. Both now use the shared `.chip` treatment: accent border, soft fill, strong text. One page, one way to say "this filter is on".

### Changed
- **The readiness stat became an action, or disappeared.** `12 analyzers · 8 of 8 optional tools ready` was three problems at once. A fraction whose numerator equals its denominator carries no information. Green put an accent on a fact you cannot act on, which is the one thing this app's colour system reserves that accent against. And it glued two populations together that do not reconcile — 12 analyzers, but only 8 of them are the optional kind — so a reader could not make the numbers add up. Every row already states its own status, so **when everything is installed the summary now says nothing; the absence is the information.** When something is genuinely missing it becomes the next action: `1 tool needs setup`, in the warning tone, as a button that pre-filters the table to the rows that need attention. This is the only place on the page that spends an accent, and it is spending it on something clickable.

### Removed
- **`.findings-cell`** — defined in `styles.css` and referenced by nothing. A dead class that sets `display: flex` is precisely how the `.table-actions` bug above gets reintroduced, so it is gone rather than left as a trap.

### Notes
- Found by reading the rendered page rather than the stylesheet. The seam was invisible in a diff, and both `getBoundingClientRect` and `elementFromPoint` came back clean — only a 3x zoom of the hairline region showed the two misaligned border sets, which is what pointed at the cell losing table-cell layout.
- Tests asserting the old presentation were rewritten to assert the new intent (no fraction, no green counter, an action that filters), not deleted. 503 tests passing.

## [0.33.0] - 2026-09-28

### Changed
- **The scan report stops shouting.** It was the most conventional-looking page left in the app and carried every remaining holdout at once — ten uppercase-monospace labels on one screen: the state badge ("COMPLETED WITH WARNINGS"), "FINDINGS BY SEVERITY", the five verdict stats (RISK SCORE / NEW / FIXED / PERSISTENT / ANALYZERS), the SEVERITY / STATUS / TOOL / TYPE filter labels, and the table headers. The eyebrows ("SCAN · STANDARD PROFILE", "FINDINGS BY SEVERITY") *keep* their caps, because an eyebrow is exactly the one thing that should be punctuation — one per section, above the content it labels. Everything else is a label and reads as one.
- **The findings table's severity rows stopped flooding.** The table sorts by severity, so a block of consecutive same-severity rows is the *normal* case — and at 55% the high tint turned six ordinary rows into a pink block that fought the text. Severity was already encoded twice on each row (the left edge and the pill in the severity column), so the fill only ever had to be perceptible as a band, not legible as colour. Now a whisper, with the edges carrying the signal and a 3px critical edge.
- **A sticky-cell seam is gone.** The severity column is sticky so it stays put when the table scrolls sideways, which needs an opaque background — and it was pinned to a fixed `--color-surface`, which became visible as a lighter vertical band running the length of the table the moment the row fills got fainter. It now inherits the row's own (already opaque) background, so the cell stays pinned and the band disappears.

### Notes
- `.findings-table` sits outside `.table-wrap`, which is why the shared table-header rule added in v0.32.0 never reached it. It is now covered explicitly.
- 500 tests passing, contrast audit 17/17.

## [0.32.0] - 2026-09-28

### Changed
- **The board's two panels are one surface, not two.** "Where the risk is" and "What happened lately" were separate bordered cards with a gap, which read as two widgets parked side by side. They answer two halves of one question, so they are now one surface split by a hairline — quieter than two frames, and the pair reads as a composed module. The divider becomes a horizontal rule when the columns stack.
- **Table headers are readable.** Column headers were 11px monospace in caps at `ink-faint` — the last strong template tell, and functionally weak, because a header you cannot read is a table you have to decode. Body face at 12px in soft ink, with the sorted column promoted to full ink so the eye lands where the sort is. This is the shared primitive, so it fixes workspaces, tools, history and the findings report at once.
- **Repeated row actions are quiet.** Ten identical filled "Scan" buttons down the workspaces table made the action column the heaviest thing on the page and pushed the data right. Rows keep their one control; it stops shouting until reached for. The data is now the loudest thing in each row, which is the correct order.
- **Overlays finish the identity pass.** The palette, dialogs and menus carried all three remaining tells: the active command was a solid **black pill** — the heaviest object in the app, at the exact moment the user is only browsing; group headings were uppercase monospace; and the list cut a row in half at the scroll edge, reading as a broken panel rather than "more below". Selection is now a soft accent tint with a left accent bar, matching how the rail marks the current page, so one idea is expressed once. The scroll edge fades and the backdrop blur is softened.
- **A motion layer**, which changes how the app feels in the hand rather than how it looks. The rules it encodes: motion confirms a cause and effect and never decorates. The rail's current-page marker scales in once, overlays settle downward from the top because they are anchored there, rows respond to hover as touch rather than repaint, and controls acknowledge a press by a single pixel instead of recoiling. Everything collapses to instant under `prefers-reduced-motion`, and the stagger is capped so a 30-row list does not spend a second making its last item appear.
- **The ledger's findings column** was reserving 15rem for a bar that is mostly empty, squeezing the path into `..\Clai…` and `Certifica…`. Now 8.5rem, and the paths are readable.

### Notes
- 500 tests passing, contrast audit 17/17.
- **Test flakiness worth knowing about:** the `ReportView` load-more pagination tests time out at 20s when the Vite dev server and a browser are also running, and their accumulated rows then leak into a later assertion. Observed 36 → 5 → 3 failures across three runs with only a stylesheet changed (which jsdom never loads), and 500/500 in 55s with nothing else running. Not caused by any change here, but it will keep producing false failures — raising those timeouts would be worth doing separately.

## [0.31.0] - 2026-09-28

### Changed
- **The app shell is rebuilt: a left rail replaces the top bar.** This is the structural overhaul. A horizontal nav over full-width content is the most recognisable shape of a generic SaaS dashboard; every previous pass re-dressed that shell, and none of them could make it feel designed, because the shell *was* the template. A vertical rail is also what serious developer tools use, and it fixes two functional problems at the same time:
  - **All eight top-level pages are now visible.** The old bar showed four and hid Rules, CLI docs, Settings and About behind a "More" menu, so half the app was invisible unless you happened to know it existed.
  - **A workspace's own pages moved into the rail**, under its name. Overview / Pentest / Files / History previously occupied a *second* horizontal bar with a monospace "IN THIS WORKSPACE" label on top of every one of those pages — so those screens had two stacked navigation elements. There is now exactly one nav on screen at any time, and `WorkspaceContextSidebar` is removed from all four pages.
- **The rail is grouped by frequency, not alphabetically**: the pages you live in at the top, reference material (Rules, CLI) in the middle, Settings/About and app utilities closing the rail.
- **The "Ctrl K" shortcut badge is replaced by a real search affordance** that says what it does and still shows the shortcut. A keyboard hint worn as chrome is a template tell.
- **Below 64rem the rail is hidden and a compact top bar takes over** — not a drawer, because a drawer you must open before you can see what the app contains is worse than a bar you can see.
- **The severity facet shows the shape of the result set.** It was five rows of a dot, a word and a number with no relationship between them — 250px of list that told you nothing. Each band now carries a proportion meter on one shared sqrt scale with a 1.5% floor, so High reads as dominant, Medium and Low follow, and **40 criticals stay visible instead of vanishing next to 55k highs**. The exact count is still on the right.
- **The board's two columns rebalance to 1.85/1.** The rail took 248px, leaving the activity panel at ~445px where its own title wrapped onto two lines.
- **Error states are no longer full-width saturated pink slabs.** A recoverable "could not load" is now the same composed, capped panel as every empty state, with danger carried by the icon and a hairline instead of a flood of colour that buried the retry button.
- `"score 7948"` and `"band D · 50+"` left monospace — they are words, not identifiers. "Columns" left uppercase monospace for the same reason.

### Notes
- Nav tests rewritten to assert the new guarantee rather than the old arrangement: the desktop rail hides nothing, and the page body carries no second nav.
- The mobile bar keeps a "More" menu, because below 64rem the rail is gone and Settings/About have to fit a scrollable strip.
- 500 tests passing. Contrast audit 17/17. Verified at 1440, 820 and 700, both themes.

## [0.30.0] - 2026-09-28

### Changed
- **Risk is now the protagonist of the board.** Every earlier pass was subtractive — remove noise, fix defects, tighten type. That makes something *less bad*; it does not make it interesting, and "boring" is the honest complaint. The diagnosis is that the page had no focal point and no voice: the risk grade, the single most important fact in a security tool, was a **44px square in one corner of a 1398px row of grey text** — about 3% of the width. That is furniture, not a headline.
- The verdict is now a full-width band that owns the top of the page. The grade is a 96px statement and the first thing on screen; the finding count is the largest number in the app (36px, now up to 72px); and the severity distribution is a **20px meter that reads as a shape** instead of an 8px hairline that read as texture. The band carries no top border, so it reads as continuous with the page header rather than as one more widget in a card wall.

### Fixed
- **Ledger rows overlapped below 60rem.** The score cell was parked in the `identity` grid area, stacking "4682 risk" on top of the workspace name. It never showed at desktop widths, which is exactly why it survived — the same blind spot as the icon overlap found by measurement in v0.28.0. The score now gets its own row and lays out inline with the status.

### Notes
- The grade steps down to 60px below 48rem so it does not crowd the count on a phone.
- 499 tests passing. Verified at 1440, 820 and 760 in both themes.

## [0.29.0] - 2026-09-28

### Changed
- **The UI stops looking like a generated admin template.** Three releases of correctness fixes had left the app reading as a scaffolded dashboard, and the cause was measurable: **107 rules set `var(--font-mono)` and 30 set `text-transform: uppercase`**, and almost none of them were printing code. Monospaced uppercase micro-labels on every card, counter, axis and legend is the loudest single signal of a generated UI — and it flattens the type system, because when every label is the same size in the same face, nothing has hierarchy and the page reads as one grey mass.
- **New `css/identity.css`, loaded last.** Kept as a single removable layer rather than 30 scattered edits, so the system can be reworked as a unit. The rules it encodes: mono is for code (paths, commands, fingerprints, line numbers, versions, hashes) and never a label; labels are labels, with weight and colour carrying the hierarchy that size and letter-spacing were faking; uppercase is punctuation used at most once per view; colour means severity or state, and the single accent is reserved for "you can act here"; structure comes from hairlines and space, and shadows only for things that genuinely float.
- **The nav's active item is an accent underline** instead of a filled black pill that was the loudest element on the page and outranked the page's own primary action. The bar is a little shorter and its border is a true hairline.
- **Page titles are genuinely the largest thing on a page.** They sat at 26px in a field of 14px; the clamp now runs to 40px, tight-tracked. Section headers are led by weight and colour instead of competing on size.
- **Repeated chrome is quieter.** Eight full "Run scan" split buttons were ~167px of bordered chrome per ledger row, which made the action column the heaviest thing in the panel; they are now row-height with a quiet border that fills on hover.
- **"PARTIAL" is a caveat, not an alarm.** A bordered uppercase chip in warning amber, repeated on four of eight rows, describing a condition already stated once in the caveat above the card. Now a quiet lowercase marker, with the precise analyzer breakdown still in its tooltip.
- **The activity feed uses the same short status word** the ledger already used, so three rows say "Warnings" instead of "Completed with warnings" and the column aligns.

### Added
- **The board's one outbound action now names the next step.** It said "Explore findings", which told the user where the button was. It now reads "Fix the 15 critical" — or "Review", "Triage", "Skim", "Read" depending on the worst band actually present — and lands on a search **pre-filtered to exactly the band it promised**. Walking the bands in severity order means a clean codebase gets a truthful prompt and a low-only board never shouts about high.

### Notes
- The full status label lives in the `title` only. An earlier draft also carried an `sr-only` copy beside the visible short word, which made a screen reader announce the doubled "Warnings Completed with warnings" — worse than either alone, since the short word is already an accurate name for the state.
- Verified on home, workspaces, search and findings report; both themes. 499 tests passing, contrast audit 17/17.

## [0.28.0] - 2026-09-28

### Fixed
- **The file-tree search icon sat on top of its own placeholder.** Measured clearance was **-10px**. The shared input rule is `.search input` (one class plus an element) and the file search's own rule was a single class, so the shared rule won the `padding-left` that was supposed to clear the absolutely-positioned magnifier. The selector is now `.file-search .file-search-input`. This was invisible in a scaled screenshot and only appeared when zoomed to 4x and measured.
- **The findings table printed the same sentence twice.** Every SonarQube cognitive-complexity row showed a bold title chopped at 80 chars with a literal `…`, then the full sentence again underneath. `friendlyFindingTitle` falls back to the message's opening clause capped at 80 chars; past that cap the title is a *prefix* of the message ending in `…` where the message ends in a real character, so the de-duplication check could never fire. Fixed by promoting the full message to the row title, so it prints once and prints whole — deliberately not by hiding the body, which would have traded a duplicate for a truncation.
- **The workspace path was printed twice and looked editable.** The files page rendered the raw path *and* `PathCopy` beside it, and the raw copy carried a border plus a filled background — a read-only path that looked exactly like a text input you could type into. The pentest header had the same duplication.
- **"Fix these first" showed two byte-identical rows.** Not a data duplicate: semgrep flagged a hardcoded secret at `auth-flows.ts:13:8` and the secrets detector the same rule family at `:13:33`, and both carry the same message. Locations rendered `file:line` with no column, so the list claimed three problems where there were two. Locations now include the column.
- **The version appeared four times on the About page** — page title, "Local by default" card, "v0.26.0 installed" on the Updates card, and the footer. The card badge is gone; the title one line above carries it.
- **The risk card printed the grade letter twice** — a large `D` tile and then "Risk D" beneath it, which read as two different facts. Now labels the number "Risk score".

### Changed
- **Severity chips no longer render in monospace.** `.badge, .severity, .state` shared one rule; mono suits an id or a version, but "high" set in IBM Plex Mono reads as a package name. `.severity` now uses the body face — the chip already carries a colour dot. `.badge` and `.state` keep mono.
- **`Excluded: your rules` is quiet metadata again.** It was a filled amber pill on every excluded tree row; in a real tree most rows *are* excluded (`.git`, `.mimosa`, `.scannerwork`), so a column of identical warning-toned badges was the loudest thing in the panel while describing the expected state.
- Empty states and the About at-a-glance list are width-capped, so short values stop stretching across the full content width.

### Notes
- Added two automated audits that run against the live app across all 13 routes: an **icon-overlap sweep** (which found the -10px file-search bug and now reports zero overlaps) and a **duplication sweep** (which covers the path, the twin pentest CTAs, and the doubled finding message; now clean). Three of the bugs in this release were found by measurement rather than by looking.
- Suite: 498 tests passing. Contrast audit: 17 checks, 0 failures.

## [0.27.0] - 2026-09-27

### Fixed
- **Loading a page no longer means staring at one word.** `<Loading/>` rendered the single string "Loading…" and nothing else, so the workspace, scan-report and pentest pages replaced their *entire* layout with a bare sentence while the request was in flight. On a cold start that is several seconds of a near-empty page, which reads as broken rather than busy — and the workspace overview is the second-most-visited screen in the app. It now paints the shape of the view that is coming (header, metric strip, table) so the page has structure while it waits and the content lands into a frame that already exists. Dialogs keep the one-line treatment through an explicit `inline` prop.
- **The settings page no longer inverts its own hierarchy.** Section headings measured 38px against a 34px page title, so "General" and "Privacy" outranked "Settings". Sections are now a clear step below the title.
- **Read-only settings stopped looking clickable.** Every value in the right-hand column was accent-blue and monospaced, so "Workspace managed", "Loading…" and "Disabled" all read as links and none of them were. Values are muted; a genuinely actionable value opts back in explicitly, and paths keep their mono via an explicit flag.
- **Empty states read as deliberate.** The shared `Empty` panel stretched the full 1400px content width, so a three-line message sat inside a box the width of the screen and looked like a page that failed to load. It is now capped at 34rem and centred. This is the 404, and also every no-workspaces, no-results and no-tools state in the app.
- **The pentest page runs one pentest.** The same operation was offered by two buttons in two colours with two different names — "Run Pentest Scan" in danger red in the page header and "Run Workspace Pentest" in accent blue in the suite section. The header keeps it as the view's single primary action; Target Config stays, because configuring is not the same thing as running. The now-dead `onRunPentest` prop is removed rather than left as a second way in.
- **The workspace path is shown once.** The pentest header printed the raw path *and* `PathCopy` beside it, so the same folder appeared twice in two forms, both truncated — `PathCopy` already renders the path and its copy button.

### Changed
- **Settings stops stretching.** The list is capped at 64rem instead of pushing a label and its toggle 1200px apart with nothing between them.
- Removed a duplicate `.loading` rule from `styles.css` while consolidating the loading styles.

### Notes
- Verified across both themes and at 700px / 820px / 1440px viewports.
- Keyboard focus audited: every focusable paints a visible ring (2px, 3px on inputs); the skip link, nav, toolbar, and facet chips are all reachable in order.
- Contrast audit: 17 checks, 0 failures. Web suite: 497 tests passing.

## [0.26.0] - 2026-09-27

### Changed
- **The board reads as a workbench, not a landing page**: the design tokens were rebuilt around density. The upper spacing steps came in ~25% (`xl` 30px → 22px, `2xl` 48px → 36px), the radius ramp was pulled down a notch (16px cards → 10px), and the page background moved from 98.6% to 97.2% lightness so cards sit a real ~3% step above it instead of dissolving into it at 1.4%.
- **The verdict strip is half its height and reads left-to-right**: a three-column grid reserved a 90px bordered column for the grade alone and rendered ~350px tall for eight numbers. It is now a head line (grade, hero count, the single outbound action), the severity tally, and a hairline-separated stat strip — with the four stats as inline label/value pairs so each count stays attached to the label it belongs to instead of being pinned to the far corners of a 1400px card.
- **Ledger rows are one line, not a five-line staircase**: the old two-row grid had a three-line identity cell with centre-aligned mid/meta cells, so every workspace rendered as a ragged ~190px block. Rows are now single rows of 2-line cells on a shared baseline — **six workspaces fit where three did**.
- **Search results stopped spending rows on line numbers**: every occurrence of a grouped finding was its own full-width table row containing nothing but "Line 34", so a 4-occurrence group cost five rows. Occurrences are now one indented row of individually-clickable line links — **eleven findings visible where five were**.
- **Page chrome tightened globally**: the shared page header cost 116px before any content on every route (three stacked lines at 8px gaps inside 28px of padding); board panel heads cost 73px each. Both are meaningfully shorter with the hierarchy intact.
- **Scan report verdict**: severity bars capped at 44rem so they read as meters instead of 1200px ribbons, each count moved beside the label that names it (it sat ~1200px away at the far end of the row), and the five verdict stats run as one column so they pair with the five bars — which also stops "Analyzers 8/8" orphaning onto a row of its own.
- **Detected languages are quiet text, not a wall of chips**: the ledger showed three bordered language chips plus an overflow chip in a column of their own — ~400px, the widest element in the row, which squeezed the workspace name into ellipsis. They are now plain text on the path line, capped at two, with the full set on hover.
- **Scan states are dots, not repeated filled pills**: "Completed with warnings" was the widest string in the ledger and was printed in full down every row as an amber pill. Rows now show a coloured dot plus a short word; the full label stays in the tooltip and the screen-reader text.
- **Feed status words left the monospace font**: they were set in IBM Plex Mono, which made a status word read like a line of terminal output next to the body's type.

### Fixed
- **Severity bars no longer hide criticals**: at 15 critical / 860 high / 1380 medium / 738 low, a proportional bar draws critical as half a percent of the ribbon — an invisible sliver beside solid amber — so a codebase *with criticals in it* rendered as "mostly fine". Board and ledger bars are now sqrt-scaled (the curve the trend chart already used) with a min-width floor. `aria-label` and `title` always carry the true counts, so the geometry is never the data. This was the single worst correctness problem in the UI: the rows a user opens the board to find were the ones that looked fine.
- **Search facet says "analyzer"**: it still read "Engine · this page" and "All engines" while Home and the scan report both assert the word "analyzer". It was the last surface on the old terminology.
- **Ledger row no longer loses its anchor**: with language chips in an `auto` column and the identity cell on `minmax(0, 1fr)`, the workspace name silently collapsed to zero width on some widths — the row degraded with nothing visibly broken. The identity column now has a real floor.
- **"Explore findings" no longer strands itself**: an auto margin pushed the button alone against the right edge on its own wrapped line between roughly 60rem and 78rem. It is now positioned by flex distribution, so it stays inline at every width.

### Notes
- Contrast audit passes unchanged in both themes; the ink ramp still clears AA-normal on the new page colour (`ink-faint` 4.66:1 light, 5.91:1 dark).
- Web suite: 497 tests passing. Three tests that asserted the old chip/pill presentation now assert the new intent; one search test now counts occurrence *links* rather than occurrence *rows*.

## [0.25.0] - 2026-09-20

### Added
- **Tool Uninstaller & Disk Usage Visibility**: `bluntcode tools uninstall <tool>` CLI command, `DELETE /api/v1/tools/{id}` endpoint, and web UI Tools page uninstall action with confirmation dialog. Uninstalls optional analyzers and deletes their runtime/data directory (e.g. SonarQube data + binary), reclaiming gigabytes of disk space. Disk usage is tracked and reported per tool.
- **Storage Cleaner**: `bluntcode clean [--logs] [--cache] [--database] [--all]` command and `POST /api/v1/system/clean` API endpoint. Prunes logs older than 7 days, empties Trivy vulnerability cache, and runs SQLite `VACUUM` on `bluntcode.db`. Exposed in web Settings page with itemized breakdown and one-click cleanup.
- **Automatic Scan History Retention**: Automatically limits scans per workspace (capped at 20 scans by default) after scan completion, pruning aged findings and artifacts to prevent unbounded database growth.
- **Packaging Binary Budget Guard**: Built-in <= 18 MB binary budget check in `scripts/package.ps1` to prevent bloated release binaries.

### Changed
- **Binary Size Stripping**: Stripped Go binaries with `-ldflags="-s -w"` in release builds, reducing the `bluntcode.exe` executable footprint from 23.5 MB to 15.9 MB (~32% reduction).
- **Frontend & CSS Diet**: Cleaned unused CSS across `styles.css`, `nav-clarity.css`, and `animations.css`; removed unused Vite manual chunk configurations; disabled eager preloading of non-critical route chunks.
- **One design contract across every page**: each view exposes one primary action; table rows carry at most one visible control with the rest in a row overflow menu (destructive actions last, behind a confirmation); color is signal only — success dots no longer decorate every healthy row.
- **Workspaces RISK column is alive**: grades (A–D) are computed client-side from each workspace's latest finished scan with the same weighting as the dashboard risk board, instead of waiting on a server field that no endpoint ever populated.
- **Dense tables over card walls**: the workspaces list, history, tools, and search pages were rebuilt on shared table/toolbar primitives (new `RowMenu` component, one `.toolbar-row` pattern), with a single header per view.

### Fixed
- **Repository & Workspace Hygiene**: Hardened `.gitignore` to prevent editor backups (`*~`, `*.bak`), dumps (`*.dmp`), Playwright artifacts, vitest cache, and ruff cache from polluting git tracking.
- **Unfinished scans no longer claim a clean sheet**: home feed and history rows show no findings count (or an em dash) for cancelled/failed runs — "0 findings" now appears only on scans that actually finished.
- **Tools page**: the pinned Actions column that split the table with a white seam is gone; long versions truncate with an ellipsis and full version in a tooltip instead of clipping mid-digit; "Ready" rows are quiet text, not a wall of green dots.
- **Scan report**: a finished report no longer glows green — "Saved report" used the live-stream skin; the risk score carries its band inline ("950 band 50+").
- **Search**: engine chips with zero on-page results are omitted instead of dimmed to near-invisibility, and the active engine stays visible.

## [0.24.0] - 2026-09-16

### Added
- **Scan comparison in the web app**: the history page can compare any two finished scans — pick a base row, pick "with this", and a panel shows "since \<date\>: N new · M fixed · P still present" with collapsible top-10 lists; `?compare=&with=` URLs are shareable, cancelled scans join only after a "partial scan" acceptance, and the CLI's `history compare` finally has a web equivalent.
- **`last_completed_scan` on workspace payloads**: the API pairs `latest_scan` with the most recent scan that actually finished whenever the newest run was cancelled or interrupted, so dashboards can grade on real data instead of blanking.
- **Per-finding comparison status in the report payload**: `GET /scans/{id}/report` now stamps every finding `new`/`persistent` with the same rule the findings list and CSV use, so the report's status chips count real values.
- **Command palette discoverability**: a Ctrl K pill in the header opens the palette without knowing the shortcut; nav links carry one-line tooltips.
- **Rule-docs fallback links**: when a finding has no `documentation_url`, the source pane synthesizes one — Sonar rules (`lang:S####` → RSPEC page), Biome rule pages, Semgrep registry search.
- **Workspace tags API wired up**: the finished GET/PUT `/api/v1/workspaces/{id}/tags` handlers are now routed, so the workspaces tag filter can finally see real data.
- **Richer scan payloads**: the per-workspace scan list honors `page`/`page_size` and returns the `{items,total,page,page_size,has_next}` envelope; all scans serialize `duration_ms`; single-scan and workspace latest-scan responses carry `new_count`/`fixed_count` and `analyzer_runs`; global search returns whole-result `severity_counts`; file-tree nodes carry `language` and `excluded_reason`.
- **API resilience**: a workspace whose root folder vanished returns 422 `WORKSPACE_ROOT_MISSING` instead of a 500; uppercase UUIDs are accepted; LIKE wildcards in `path`/`q` filters are escaped; control bytes in search queries are rejected with 400; every response carries `Cache-Control: no-store`.
- **Analyzer inventory speed**: `/api/v1/analyzers` probes tools concurrently with a 30s TTL cache instead of ~4s of sequential process spawns per request.
- **Deliberate tool actions**: Tools-page Install/Repair/Update now confirm through a dialog before starting the long POST; the dead, never-wired dropdown component is gone.
- **Per-page document titles** and fuzzy (subsequence) matching in the Ctrl+K command palette.

### Changed
- **Terminology unified on "analyzers"**: "engines" is retired across the UI (scan verdict, live strip, pre-scan summary, Tools, CLI docs); the "N of N ready" readiness strip is qualified as *optional tools* because the 8 managed installs are not the 12-analyzer total; analyzer pills show display names ("Gitleaks", not `gitleaks-secrets`).
- **Risk scores explain themselves**: grade tiles and the scan verdict carry the weighting (critical ×10, high ×5, medium ×2, low ×1; bands A 0–4 / B 5–19 / C 20–49 / D 50+) as tooltips, workspace trend glyphs became words ("improved 4 pts since last scan"), and the CLI docs' false "(0–100)" score claim is replaced with the real unbounded A–D scale (pinned by a test).
- **Safe starts look safe**: run-scan confirmations use the accent button instead of destructive red; profile menu hints set expectations in plain words with durations ("Quick — lint and secret check · usually under a minute") and expand jargon (DAST, OWASP); the suppress dialog states its scope (all future scans, reports, and the CI gate for this workspace) and that it is reversible.
- **Friendlier filters and empty states**: Search's workspace filter is a name dropdown instead of raw UUIDs and its cold start routes to add-workspace; Files explains "run a scan to populate the tree" versus search-tuning copy and translates skip reasons to plain words ("your rules", "default rules", "generated file").
- **Workspace headers quantify honesty**: "Latest analysis" is "Latest scan", the quick-scan button names its target workspace, and the shortcuts dialog points first-run users at add-workspace → run scan.

### Fixed
- **A cancelled re-scan no longer erases good results**: home and workspace boards grade on `last_completed_scan` when the newest run was cancelled (with an honest "showing \<date\> results" note and the cancelled state badge kept); workspaces with no completed scan read "no scan yet" instead of all-zero cards that looked like "all clear".
- **"What changed" stays honest**: the panel only claims fixes on completed scans — a cancelled run with fewer findings says so ("some analyzers never ran; these may reappear") instead of crediting them as fixed; the fixed-findings endpoint also applies the file-coverage rule so findings from deselected files are not counted as fixed.
- **Scan report clarity**: the verdict gained a Persistent stat with New/Fixed/Persistent tooltips; the STATUS chips counted every finding as 0 (the report payload carried no per-finding status — now stamped); severity labels are capitalized consistently; "95050+" run-together score rendering fixed.
- **Update check soft-fails offline**: an unreachable GitHub no longer errors the About-page update card — it reports "couldn't reach the update service" and leaves the version alone.
- **Nav stability**: the nav oscillated at 1140–1230px and the Close-app control was unreachable at several widths (both fixed across 560–1250px); pentest suite rows fit 390px screens.
- **History page**: the date filter now spans all pages (it filtered only the loaded page), dead columns were removed, and the current page survives in the URL.
- **Files page**: Reset restores the saved selection (it cleared to nothing) and Save is disabled until something actually changed.
- **Rule Studio**: regex patterns are validated before save (invalid patterns errored at scan time), pasted YAML is escaped in test output, and deletes confirm first.
- **Contrast and labels**: dark-theme warning text/badges on soft fills, light-theme badge contrast, "Batch"/"PowerShell" language labels, and duplicate rule-id titles in the source pane (deduped; headings synthesized from the message when the title just echoes the rule id).
- **Workspace coverage honesty**: partially-covered latest scans no longer merge stale snapshot languages from an older scan into the workspace card.

### Fixed
- **Partial-coverage honesty feature lit up**: `latest_scan_coverage` serialized PascalCase while the UI read lowercase, so the "N of M workspaces ran with partial analyzer coverage" caveat and per-row partial badges never rendered for any workspace.
- **Scan history page**: "undefined scans"/bare badge and dead pager (missing paging envelope), Title-Case state badges, 0%-width severity bar segments, UTC day-boundary date filters, and missing empty states for filtered-to-zero ranges.
- **Scan report**: searching after "Show more" showed 200 stale unfiltered rows; deep links to `?page=N` started mid-stream; out-of-range pages showed a misleading filter empty state; bulk "Suppress selected" only suppressed the last finding; Esc closed the source pane underneath an open dialog; scan-not-found pages reconnected forever; raw `SOURCE_NOT_A_FILE`/`FINDING_NOT_FOUND` codes leaked into the pane.
- **Fabricated data removed**: the workspace language donut invented file counts/percentages from name weights (and silently dropped the largest language); summary-card sparklines drew fake trends from single numbers; both now use real scan snapshot/trend data or nothing.
- **Donut drill-through**: clicking a language segment lost the `?lang=` filter (double pushState) and polluted history; the Files page now honors, clears, and restores the param, builds its language rail from real node/extension data (it was permanently empty), pluralizes its summary bar, and stops stacking error surfaces for bad workspace ids.
- **App shell**: the nav collapsed/expanded in an infinite loop at ~950-1110px and ~430-530px (thousands of DOM toggles per second); `g c` (Go to CLI) was dead; `/` didn't focus the Search page input; the palette showed commands under "Recent searches" plus leftover demo text and had no fuzzy fallback; theme/language/bell controls had no visible keyboard focus ring; overlays stayed open after shortcut navigation; theme toggle announced its state instead of its action; nav "More" panel clipped off-screen below 480px.
- **Search page**: `?page=` reset to 1 on every load (deep links/reload lost pagination) with unbounded OFFSET queries; facet counts showed page-local numbers against whole-result totals; rows/drawer were mouse-only; loading claimed "0 findings matched"; inconsistent number formatting.
- **Rule Studio**: the YAML validator rejected valid YAML (apostrophes reported as unclosed quotes; block scalars and sequences failed with "missing ':'"); Tab/Shift+Tab trapped focus in the editor; stale errors survived Reset; line numbers desynced on wrapped lines; the "N active" badge over-counted and overstated where rules apply; `severity: ERROR` coerced silently; Test snippet destroyed typed content.
- **Tools page**: action buttons clipped off-table at common widths (sticky Actions column, trimmed Details); "0 engines" badge during load; category column and coverage matrix drifted from the backend inventory (`certificate`, `terraform` label); loading skeleton had the wrong shape.
- **Settings/Pentest**: failed settings/meta loads silently presented hardcoded defaults as stored config (switches now render no assumed state, errors surface); the pentest page showed — and would scan — the wrong workspace after in-page switch + Back, and unknown workspace ids silently rendered the first workspace; tabs no longer force page-wide horizontal overflow; misleading DAST/config copy corrected.
- **Routing**: percent-encoded path segments were double-encoded into API calls; routes gained a `q` query channel for deep-linkable filters; every page sets a real document title.
- **Static server**: missing `/assets/*` returned 200 + index.html (now 404); no cache headers anywhere (hashed assets now `immutable`, shell `no-cache`); the CSP blocked the app's own inline theme bootstrap (console error + light-theme flash on every load) and Radix inline styles — script is hash-pinned and `style-src 'self' 'unsafe-inline'` added.
- **Responsive overflow** (hidden by `overflow-x: clip`, so clipped = unreachable): findings-table wrap, search columns panel (opened off-screen at every width ≥900px), workspace card footers/filter bar, home hero CTA row, history pagination, CLI tab strip, About family chips, mid-label chip wraps.
- **Light-theme contrast**: warning/success/danger text on soft fills measured 2.4-4.1:1 (now dedicated text-grade tokens ≥4.9:1), `--color-ink-faint` dipped to 4.48:1 on muted surfaces, and the footer legal line used a decorative 3.1:1 token.
- **Docs that shipped wrong**: the served `llms.txt`/`llm.txt` and the embedded `bluntcode llm` guide (stuck at 0.16.21) documented a pre-0.22 exit-code contract; the CLI page's GitHub Actions recipe lost its backslashes (unrunnable as copied) and omitted `prune`, exit codes 3/4/130, the `pentest` profile and `jsonl` format; README version refs, test count, and mermaid duplicate node id refreshed.
- **Interrupted scans** now appear in the dashboard Warnings feed with a danger badge and show "—" instead of a fake "0 findings"; the feed's trend chart uses sqrt scaling, follows the selected tab, and never charts unfinished scans.
- Shell i18n dead keys wired (nav CLI/Rules, footer), and singular/plural "1 findings" fixes across compliance, charts, dependency graph, and scan aria labels.

## [0.23.0] - 2026-09-07

### Added
- **Auditable scan provenance (IMP-07)**: scan snapshots record what was actually analyzed — content digests for selected inputs, effective configuration, analyzer/rule/parser versions, platform details, and dirty-tree state — so a stored result can be tied to the bytes that produced it; a drift test pins that editing a file mid-analysis cannot silently pass as reproducible for different bytes.
- **Versioned finding identity with coverage-aware baselines (IMP-08)**: fingerprints carry a schema version, separate logical-issue from occurrence identity (repeated identical lines no longer collapse), and prior-scan comparisons mark findings `not_evaluated` instead of `Fixed` when the analyzer that would have caught them was disabled, failed, or had its inputs excluded; SARIF and prior-scan baselines classify identically where their evidence is equivalent, and suppressions never silently broaden when fingerprint logic changes.
- **Correctness-first incremental reuse (IMP-09)**: cache eligibility keys on input digests, analyzer/rule/parser versions, and effective configuration rather than mtime alone; deletions, renames, ignore/profile changes, dependency changes, and tool/rule/data updates invalidate reuse; interrupted or unparseable output is never reused as a complete result, and scan metadata tracks reused vs freshly evaluated findings with gate semantics identical to a full scan.
- **Crash-safe update and install pipeline (IMP-10)**: managed-tool archives extract to a staged directory, reject zip-slip paths before any write, verify content hashes, and swap atomically with rollback on failure.
- **Crash recovery and retention transparency (IMP-11)**: scans interrupted by an application crash are relabeled `interrupted` at startup with their saved partial results visible; database ownership is coordinated so a stale process cannot interleave writes; pruning reports exactly which scans it deleted (the API returns the deleted ids) and refuses to prune scans still referenced as baselines.
- **Hardened export guarantees (IMP-12)**: every exported artifact (HTML, CSV, GitHub annotations, JSON, JSONL, SARIF, markdown, saved baselines) is written atomically — temp file, sync, rename — so a crash can never leave a truncated report; SARIF `helpUri` values are restricted to http(s); CSV neutralizes formula injection (`=`, `+`, `-`, `@`, tab/CR prefixes); GitHub workflow-command output escapes `%`, newlines, and `::`; control characters are scrubbed. A hostile-corpus acceptance test pushes one malicious fixture through every exporter.
- **Coverage-paired risk and evidence-grade metrics (IMP-13)**: the risk endpoint and workspace cards pair every grade with the scan's state, finish time, analyzer coverage, and a `complete` flag — a partial scan can no longer present an unqualified grade; severity mappings from raw analyzer values are versioned (`SeverityMappingVersion`), with unmapped values marked (`severity_unmapped` metadata, raw severity preserved) instead of silently defaulted; `docs/metrics.md` documents the counting semantics (active vs suppressed, new/persistent/fixed/not_evaluated, duplicates vs corroboration, risk ledger weights and bands).
- **Understandable progress and coverage in the UI (IMP-14)**: the scan page shows a literal state badge and the failure reason for scans that never got healthy (no eligible inputs, offline analyzers); the cancel button guards against double-fire; starting a scan while another is active surfaces the API's `SCAN_ALREADY_ACTIVE` with a "View scan" action instead of a generic error; a pre-scan summary card on the workspace page predicts which engines will run before you commit; history rows expose what discovery selected and skipped (with human reasons); suppressed findings show their suppression reason inline.
- **Release evidence map (IMP-15)**: `docs/release-evidence.md` maps every P0 acceptance case to the automated test that verifies it or a reproducible manual procedure, inventories the fake-analyzer scenario matrix and golden parser fixtures, records the packaging smoke procedure against release zips, and lists the honestly-open items (benchmarks, performance budgets, environmental matrix).
- **Accessibility evidence and narrowed conformance claim (IMP-16)**: `docs/accessibility.md` states exactly what is verified — automated contrast auditing, jsdom-tested keyboard/dialog/focus/live-region behavior, a keyboard journey test through the core flow (workspace → scan → incomplete result → finding → back out, no focus trap), router edge tests (popstate back/forward, unknown ids, hostile URL parameters), and i18n fallback tests — and scopes the WCAG statement to that evidence instead of claiming full 2.2 AA conformance.

### Changed
- **CLI manual and usage now contract-tested against the parser (IMP-16)**: every flag the scan command accepts must appear in both the usage line and the interactive manual — this found and fixed eight undocumented flags (`--save-baseline`, `--gate-analyzer`, `--gate-category`, `--watch-poll`, `--watch-quiet`, `--github-cap`, `--json`, `--timeout`) and the missing `pentest` profile in the manual.
- **Dates and scan states stay honest across locales**: no translation key may shadow internal severity or scan-state identifiers (pinned by test); switching UI language updates `<html lang>` and persists.

### Fixed
- **Command palette "Go to findings" landed on the 404 page (IMP-16)**: `href()` builds `/search` for the search route but the router never parsed `/search` back — only the `/findings` alias worked. `/search` is now canonical.
- **Stale agent docs in the web app**: `web/public/llms.txt` / `llm.txt` still advertised 0.16.21; they now match the shipped 0.22.0.

## [0.22.0] - 2026-09-06

### Added
- **Single capability inventory for all analyzers**: one machine-readable table of what each analyzer is (execution kind, input kinds, profiles, network class, timeout class, managed tooling), served from `GET /api/v1/analyzers`; orchestration, discovery, and the Tools page consult it instead of scattering per-analyzer conditionals.
- **Honest scan outcomes**: a precise CLI exit-code contract (0 clean, 1 gate failure only, 2 usage, 3 operational failure or incomplete coverage, 4 user cancel, 130 double Ctrl+C), quality gates evaluated only on complete scans, analyzer runs carrying a persisted `warning_count`, and scans whose analyzers ran degraded completing as `completed_with_warnings` — with the scan page headline ("No findings — but coverage was incomplete") and report tool chips marking the gap instead of claiming all-clear.
- **Analyzer-aware discovery**: Terraform files (`.tf`, `.tfvars`, `.hcl`) route to checkov and trivy; license files (`LICENSE*`, `COPYING*`, `NOTICE*`) feed the license analyzer even without manifests; dependency manifests and lockfiles are tracked as scan inputs (osv now applies to lockfile-only workspaces and says "does not apply" only when there is truly nothing to scan); snapshots record `skip_counts` by reason so exclusions are auditable.
- **Offline network policy**: with offline mode set, osv and trivy refuse cold-cache scans with actionable errors instead of silently dialing out, and the UI ships zero third-party requests (Google Fonts removed).
- **Pentest redirect containment**: the probe refuses redirects to any host other than the one you entered and reports the attempt as a CWE-601 finding.
- **Process supervision**: every external analyzer process joins a kill-on-close Windows job object (8 GiB commit cap per run) so analyzer trees end with their run — and with a Blunt Code crash; analyzer output, installer output, and post-run normalization (SonarQube's compute wait) are all bounded; at most three scans run concurrently and further starts return HTTP 503 `SCAN_CAPACITY` / CLI exit 3.
- **Workspace integrity regression test**: every workspace file is hashed before and after a completed scan, pinning the read-only source contract.

### Changed
- **Loopback-only UI serving**: the embedded web app now sits behind the API's security middleware — foreign `Host` headers get 421 and every response carries the baseline security headers; single-instance handoff verifies `/api/v1/meta` identity before handing the browser to a port's owner, so an impostor server can't capture the launch.
- **Junction-safe containment**: `ValidateRelativePath` and every file-consuming analyzer adapter resolve NTFS junctions before the containment check, so a junction inside the workspace pointing outward can no longer leak out-of-workspace files — while junctions that stay inside the workspace keep validating.

### Fixed
- **Tools page hostile-input hardening**: missing analyzer display fields fall back to the analyzer id instead of rendering `undefined`, and a missing `profiles` array no longer crashes the page.

## [0.21.2] - 2026-09-06

### Changed
- **Navigation language switcher**: converted the horizontal row of language buttons in the navigation utility cluster into a clean dropdown menu with locale codes, native names, and active checkmarks.
- **Workspaces filter toolbar**: keep workspace search and tag filters on a single horizontal row alongside the sort controls without wrapping or stacking.
- **Tools table unification**: removed the category accordion boxes in favor of a single unified tools table, and removed the redundant languages column across managed and built-in analyzer tables.

## [0.21.0] - 2026-09-04

### Added
- **Smart skip for generated files**: discovery no longer reads files nobody hand-edits. New defaults exclude build and dependency directories across ecosystems (`target`, `vendor`, `obj`, `Pods`, `.svelte-kit`, `.output`, `.turbo`, `site-packages`, `.terraform`, `playwright-report`, `log`/`logs`, and ~30 more), minified and bundled output wherever it sits (`*.min.css`, `*.chunk.js`, `*.bundle.js`, `vendor.js`, numeric webpack chunks, and hash-suffixed bundler output like `index-CKc0XBc7.js` — Vite/esbuild/webpack shapes, matched without touching hand-written names like `service2.js`), dependency lockfiles (`package-lock.json`, `pnpm-lock.yaml`, `yarn.lock`, …) whose multi-megabyte JSON only produced analyzer grind and sha512 false positives, generated code (`*.pb.go`, `*_pb2.py`, `*.generated.ts`, `*.designer.cs`), `*.tsbuildinfo`, files over 10 MiB, and any large text file whose head contains a 500+-character line — the signature of a minified bundle hiding under a source-looking name (found while dogfooding: scans of this very repository were reading their own compiled web bundle, `cmd/bluntcode/static/assets/index-*.js`).
- **Findings inside generated output are dropped at the pipeline**: directory-walking analyzers (sonarqube, semgrep-style walkers, trivy, checkov) traverse build output no matter what discovery selected, so code-smell findings on `dist/` bundles flooded the findings table. Findings on artifact paths are now filtered before persistence. Two deliberate exceptions: secret detectors (secrets, gitleaks) keep artifact findings — a credential baked into a shipped bundle or vendored dependency is exactly the leak a scan must surface — and lockfile paths are never treated as artifacts, so osv/trivy dependency findings on `package-lock.json` and friends survive.

### Fixed
- **SonarQube findings pointed at a workspace UUID instead of a file**: Blunt Code's SonarQube project key is `bluntcode:<workspace-id>`, and the adapter trimmed issue components at the first colon — which only removed `bluntcode:`, storing every path as `<workspace-uuid>:src/...`. The report's FILE column showed a truncated hash, same-rule rows looked byte-identical, and the source pane had no real file to open. The adapter now trims the whole project key, and a one-time repair on database open rewrites stored paths, recomputes their fingerprints (suppressions move with them), and heals existing scans without a rescan.

### Changed
- **Notifications bell joined the nav's utility cluster**: it was a bordered box outside the group with two overlapping red indicators (a corner badge plus a decorative dot) that read as a smear — it now styles like its ghost siblings and carries a single, legible unread-count badge.
- **Findings table readability**: the FILE column shows the path tail plus line number (full path on hover) and clicking it opens the source pane like the rest of the row; the Tool cell shows one display-name badge (SonarQube, Gitleaks, Trivy, …) instead of a raw id plus a duplicate of the rule id; Type chips read human labels (Code smell, not code_smell); the floating active-filter chip row no longer repeats filters whose pressed state the toolbar chips already show.

## [0.20.3] - 2026-09-03

### Fixed
- **Live scan panel double-counted every finding**: the event stream replays the scan's full history to every new subscriber, and the scan page re-subscribed as soon as the scan record loaded — appending a second copy of the replay. "Results so far" showed exactly 2× the real total (a 10,771-finding scan read as 21,542) and every analysis-flow entry appeared twice. Each connection now replaces the list from the server's authoritative replay instead of appending to it, and results-so-far totals are summed per analyzer (last completion wins), so they cannot double-count across reconnects. Verified live mid-scan: the metric, flow list, and per-analyzer counts all matched the persisted findings exactly.

### Changed
- **Real severity totals while a scan is still running**: `analyzer.completed` events now carry per-severity counts, so the "Results so far" panel shows live critical/high/medium/low chips (previously all zeros until the scan finalized) and each succeeded analyzer pill shows its own findings count. Severity chips read as muted "pending" until the first analyzer reports. Large numbers are locale-grouped (10,771) on the live metric, flow entries, verdict bars, and headline.

## [0.20.2] - 2026-09-03

### Fixed
- **Scans now honor the configured files**: directory-walking analyzers (gitleaks, checkov, sonarqube, trivy, osv) traverse the whole workspace root no matter which files they are handed, so their reports could name files the workspace configuration excludes. The scan pipeline now drops any finding inside an excluded override path (longest match wins) or an enabled user exclude rule before persisting it — project-level findings without a file attribution are always kept. Verified live: excluding one cache directory cut a scan's gitleaks findings from 10,768 to 2 with zero findings under the excluded path.
- **Stable loopback port**: the app bound a random free port on every launch, so bookmarks and tabs broke on restart and repeat launches stacked servers on new ports. The default bind is now port 8787 (`--port 0` still picks a free port, explicit `--port N` is honored), the running server records its port, and a second launch hands off to the existing instance ("Blunt Code already running on …") instead of starting another server.

## [0.20.1] - 2026-09-03

### Fixed
- **Files page (`/workspaces/:id/files`) could never save**: `api.saveRules` sent the rules as a bare array while `PUT /workspaces/:id/rules` requires the `{"rules": [...]}` envelope, so every "Save selection" click failed with `400 INVALID_JSON` — reproduced against the live server and covered by a regression test asserting the envelope. Unfinished rule drafts (empty pattern rows) are now filtered client-side instead of tripping the server's `INVALID_RULE` rejection.
- **Bulk file selection**: new toolbar above the source tree with Select all / Exclude all / Invert plus a live "N of M shown selected" count. Unfiltered it targets top-level folders (one prefix override covers the whole subtree, loaded or not); while searching it hits exactly the matches; under a language filter it hits the loaded files of that language. Redundant child overrides are pruned, and folder checkboxes now show honest tri-state (mixed loaded subtree reads as partial; an explicit choice clears it).
- **Files page visual refresh**: roomier rows, bordered expander squares, larger checkboxes, accent-tinted included rows, excluded-reason pills, and a language filter rail that only offers languages present in the loaded tree.

## [0.20.0] - 2026-09-03

### Changed
- **Scan result page redesign (`/scans/:id`)**:
  - New `scan-hero` header card: grade tile, verdict headline, and a single meta line (profile · started · duration · engines) with the live/saved status and Cancel/Workspace actions — the duplicate grade badge is gone.
  - Verdict strip rebuilt as a distribution card: per-severity bars with counts for all five severities (zero rows dimmed) plus Risk score with band range, New, Fixed, and Engines stats.
  - Findings toolbar restructured into a two-row filter card: search with live result count, density toggle, and Clear on top; labelled Severity (with color dots and counts), Status, Tool, and Type groups below instead of one undifferentiated chip wall.
  - Findings table rows breathe again: two-line message clamp, stronger titles, file paths in muted code chips, `→`-prefixed remediation lines, hover tooltips on truncated cells, severity pills with dots, and a card-style load-more footer.
  - Source pane polish: remediation rendered as an accent callout, tighter header, plus restyled export chips in the report footer.

## [0.19.1] - 2026-09-03

### Fixed
- **Dark Mode and Light Mode Theming on CLI App Page (`/cli`)**:
  - Replaced inline styles and ad-hoc fallback values with dedicated, design-token-driven CSS classes in `web/src/css/cli.css`.
  - All surfaces, cards, hero sections, interactive tabs, search inputs, category pills, terminal synopsis boxes, option tables, and recipe code blocks now adapt seamlessly between dark mode (`:root[data-theme='dark']`) and light mode (`:root`).
  - Inputs and select elements in the visual Command Generator use proper theme surfaces and borders (`--color-surface`, `--color-rule-strong`, `--color-ink`), preventing white-on-white or dark-on-dark contrast issues in dark mode.
  - Verified 100% WCAG AA contrast compliance across all text/background token pairings.
  - Added theme-compliance test asserting no hardcoded `#fff` or `#1e1e1e` backgrounds in `CLIPage.test.tsx`.
- **PageHeader and Workspace Tree Consistency**:
  - Maintained `.workspace-root` class on file tree path breadcrumb in `FilesPage.tsx`.
  - Configured Vitest test timeout (`testTimeout: 15000`) in `web/vite.config.ts` to prevent parallel test runner timeouts on Windows.

## [0.19.0] - 2026-09-03

### Added
- **Full Headless CLI Support for Every Feature**:
  - Implemented complete CLI subcommand suite in `cmd/bluntcode/`:
    - `bluntcode workspace <list|add|show|tree|tags|delete>`: Full project registration, metadata inspection, directory trees, and tag management.
    - `bluntcode findings <search|list|preview>`: Cross-workspace query search, findings listing in text/json/jsonl/csv formats, and source code snippet preview with context lines.
    - `bluntcode report <scan|path>`: Full audit report exports in Markdown, SARIF 2.1.0, HTML, JSON, CSV, and JSONL formats.
    - `bluntcode history [path]`, `history compare <id1> <id2>`, `history delete <id>`: Scan history inspection and comparative diffing showing new, fixed, and persistent findings.
    - `bluntcode suppress <list|add|remove|import>`: Permanent false positive suppression by fingerprint hash and CSV batch import.
    - `bluntcode rules <list|disable|enable|overrides>`: Workspace path exclusion globs and rule toggling.
    - `bluntcode tools <list|install|repair|update>`: Hermetic analyzer binary management.
    - `bluntcode pentest probe <url>`: Dynamic DAST endpoint probing for security headers, CORS, TLS, and vulnerabilities.
    - `bluntcode stats [path]`, `trends <path>`, `risk <path>`: Global/workspace summaries, severity trendlines, weighted risk scores (0–100), and risk grades (A–D).
    - `bluntcode update check`: In-terminal update checking against GitHub releases.
    - `bluntcode cli [command]`: Comprehensive in-terminal reference manuals and recipes.
  - CLI database queries run with shared SQLite concurrency (`busy_timeout(5000)`), executing without single-instance mutex contention so commands can run while the GUI is open.
  - Interspersed flag parsing across all commands (`parseFlagsInterspersed`), allowing positional arguments and flags in any order.
- **Dedicated Interactive CLI Documentation Page in Web App (`/cli`)**:
  - `web/src/pages/CLIPage.tsx`: Rich interactive documentation page with Reference Manual, category filters, click-to-copy synopsis buttons, option tables, and examples.
  - CI/CD & Automation recipes for GitHub Actions (with SARIF code scanning tab upload), Git Pre-commit hook, and GitLab CI.
  - Visual Command Builder generating tailored `bluntcode scan` commands with live copy.
  - Routed at `/cli` and `/docs`, with header navigation link, `g c` keyboard shortcut sequence, and Command Palette entry.
- **Comprehensive Documentation**:
  - Added `docs/CLI.md` containing full CLI reference manual, exit codes, and pipeline integrations.
  - Updated `README.md` and `llm.txt` for AI assistant integration.

## [0.18.0] - 2026-09-02

### Added
- **Docked source viewer on the analysis page**: clicking a finding now opens its code in a pane beside the list instead of a blocking centered modal — the highlight covers the finding's start–end lines, prev/next buttons (and ↑/↓ or j/k) walk rows with live preview, Esc closes, and copy-location plus the comments sheet live in the pane. Below 72rem the pane falls back to the modal layout.

### Changed
- **Analysis page rebuilt as a verdict-led workbench**: the header now leads with the risk grade tile and a canonical verdict sentence ("Critical risk — 474 findings"), with a severity tally strip (New/Fixed stats included) replacing four summary cards and the duplicate distribution chart. Filters collapsed from a hidden panel with three overlapping text inputs and analyzers listed three ways into one always-visible toolbar: search (matches message/rule/path), multi-select severity chips with live counts, status chips, tool chips merged from the scan's own analyzer runs, and a Type rail. The findings table got a sticky header, load-more pagination that appends rows without a skeleton flash, a fixed column layout that keeps Tool and Status on-screen at 1440px, and severity edge tints per row. Severity sort now defaults to descending — critical findings previously loaded at the bottom, contradicting the app's own sort-direction constant. Naming collapsed from "Analysis story / Report" to "Analysis", and exports moved to header actions.
- **Search page sends the params the server actually reads**: the workspace filter now sends `workspace_id` (the old `workspace` name was silently ignored), and the dead status/path facet inputs were dropped.

### Removed
- **The fabricated "AI Fix" feature is gone**: it picked from nine hardcoded templates by finding hash and presented the mock output as analysis — no backend endpoint ever existed. Real remediation text from the actual analyzers stays on each row. Dead components deleted with it: `AutoFixPanel`, `QuickFilters`, `FilterDrawer`, `SavedViews`, `VirtualizedList`.

### Fixed
- **Managed SonarQube can no longer leak JVMs that break every later scan**: if Blunt Code ever exited without reaping the managed SonarQube tree (crash, force kill), its Java children survived as orphans, kept Windows file locks over the shared runtime's deployed plugin jars and embedded database, and made every subsequent scan fail with "managed SonarQube stopped during startup" — exactly what happened after the 2026-08-31 session. Three guarantees now close every leak path: the server process joins a Windows kill-on-close job object, so the operating system itself ends the whole Java tree the moment Blunt Code dies, however abruptly; every server startup first sweeps stray JVMs from previous sessions (matched by the pinned managed `java.exe` image path and spared when they belong to the app's own live tree, so an in-flight scanner is never touched); and `Shutdown` runs the same sweep as a backstop instead of silently returning when the server process had already died on its own.

## [0.17.0] - 2026-09-02

### Added
- **Updates reopen Blunt Code automatically**: the staged updater now chains a relaunch of the freshly installed exe after the installer finishes, so "Update now" ends with the new version running in a new tab instead of a silently closed app. If the install fails, the updater console stays open with the error and the relaunch is skipped. The installer script is pinned to the release tag being installed (`main` stays the fallback), and the updater console starts minimized instead of flashing a window over the dying app.
- **Update-available toast on launch**: each app session runs one silent update check; a newer release surfaces as a toast with a "Review update" action that jumps straight to the About page updater. Offline mode keeps full control — the check never runs while it is enabled.
- **Close-app farewell screen**: after the app stops itself, the tab shows a "Blunt Code has stopped" card instead of the dead, still-clickable UI, with a best-effort "Close this tab" button (plus guidance when the browser refuses) and a reminder that data stays local and how to relaunch. The update handoff gets its own variant with an install-progress stepper.

### Changed
- **Dashboard redesigned from scratch as a Risk Board**: the dashboard now answers three questions in reading order — *how risky is my code right now?* (grade tile, A/B/C/D band ruler, stacked severity tally, live stats rail), *where is the risk?* (a ranked ledger of workspaces, worst first, each with its own grade, severity bar, and weighted score), and *what happened lately?* (real severity trend plus a scannable feed with state filters). The grade language now matches the backend risk profile exactly (critical ×10, high ×5, medium ×2, low ×1; bands A <5, B <20, C <50, D 50+) via a shared `web/src/lib/risk.ts`, replacing the dashboard's old invented formula, and every number on the page comes from real scan data — the fake seed-based sparklines and synthetic language charts are gone (only ever-rendered bars from actual scan totals remain). Ledger rows are compact two-line rows with language chips capped at four plus an overflow count, onboarding for the first workspace is unchanged, and the engines strip reports real tool readiness.
- **Close confirmation names live scans**: the "Close Blunt Code?" dialog now calls out which workspace still has a running scan before you cancel it.
- Close is resilient to shutdown races: a failed stop request is told apart from the server dying mid-response (one health probe), so closing never gets stuck reporting an error for an app that already exited.

## [0.16.23] - 2026-09-02

### Added
- **Ultra-Compact Single-Row Page Headers Across All Views**:
  - Completely redesigned `PageHeader` into a tight single-row layout (~36px–40px total height) with uppercase monospace eyebrow tags, crisp typography, responsive live count badges, inline concise descriptions, and right-aligned actions.
  - Eliminated the massive top margins and giant descriptive banners across `Findings Search`, `Workspaces`, `Analysis Tools`, `Scan History`, `Rule Studio`, `Workspace Files`, `Settings`, `About`, and `Pentest`.
  - Reduced `--page-gutter` and `.page` top padding so search inputs, facets, tool tables, and workspace cards are immediately visible without vertical scrolling.

### Changed
- **Workspace-Only Pentest Navigation**:
  - Removed `Pentest` from the global top navigation bar in `AppShell` and from top-level standalone tools.
  - Pentest is now exclusively scoped inside individual workspaces (`/workspaces/:id/pentest`, workspace context sidebar, detail tabs, and scan action dropdowns).
- **Search Page UI Optimization**:
  - Tightened omnisearch bar height and filter presets for immediate above-the-fold result inspection.

## [0.16.22] - 2026-09-02

### Added
- **Complete Application-Wide Page Header Redesign**:
  - Replaced high-profile vertical page headers with a compact, modern, and unified `PageHeader` component across every view (`Workspaces`, `Findings Search`, `Pentest Suite`, `Tools`, `Scan History`, `Rule Studio`, `Workspace Files`, `Settings`, `About`, and `404`).
  - Streamlined vertical spacing and margins by ~65%, ensuring key data, controls, and tables sit comfortably above the fold.
  - Standardized visual layout with monospace eyebrow tags, crisp typography, responsive badges, and aligned action bars.
- **Global Findings Search Redesign**:
  - Full Omnisearch bar with instant debounced filtering, keyboard shortcut hints, and quick-filter presets (`Critical & High`, `Pentest & OWASP`, `Secrets & Keys`, `New in Last Scan`).
  - Multi-facet search sidebar with severity, workspace, tool engine, finding status, and path filters.
  - Dual view toggle (Dense Table view with column customization vs Rich Card List view).
  - Slide-over finding detail inspection sheet for instant drilldown into diagnostics and code snippets without leaving search.

### Fixed
- **Cleaned up redundant action buttons on workspace cards** and polished focus outlines on split scan dropdown triggers.

## [0.16.21] - 2026-09-02

### Added
- **Complete Cyber Command Dashboard Redesign**:
  - **Live Command & Telemetry Bar**: Real-time status indicator showing active scan jobs and local engine readiness, plus quick 1-click workspace scanning.
  - **Security Health Index & Posture Meter**: Dynamic radial gauge calculating weighted risk score (0-100) and Letter Grade (A+, A, B, C, D) across all scanned repositories.
  - **Executive Posture & KPI Summary Grid**: Elevated metric cards tracking active scans with animated live pulse dot, critical/high exposure, total findings, scan velocity, and scanned repository coverage.
  - **Global Severity Breakdown**: High-definition proportional severity stack with direct 1-click finding exploration routing into cross-workspace search.
  - **Two-Column Workstation Layout**: Real-time scan pipeline stream with status filter tabs (`All`, `Running`, `Completed`, `Warnings`) alongside an interactive Project Hub.
  - **Project Hub Search & Dual View Modes**: Real-time search filter and instant toggle between dense Table view and interactive Card Grid view with sparklines, language badges, and quick actions.
  - **Analyzer Readiness Hub**: Visual analyzer status indicators with 1-click tool management.
  - **Native Folder Selector Integration**: One-click folder browser dialog in onboarding and dashboard views via `api.selectFolder()`.
- **Workspace-Integrated Pentest & Security Engine**:
  - **In-Process Pentest Analyzer**: Built-in AST and pattern scanner detecting OWASP Top 10 vulnerabilities (SQLi, DOM XSS, RCE, SSRF, JWT weak secrets, hardcoded secrets, weak cryptographic hashes, path traversal, unsafe deserialization, disabled TLS verification, CORS wildcard reflection, and debug exposure).
  - **Live DAST Target Prober**: Integrated endpoint security auditor probing target URLs for missing security headers (`CSP`, `HSTS`, `X-Frame-Options`, `X-Content-Type-Options`), server banner disclosures, CORS reflection with credentials, and sensitive path exposures (`.env`, `.git/HEAD`, `/actuator/health`, `/swagger.json`).
  - **Workspace Pentest Route & Navigation**: Added `/workspaces/:id/pentest` route and sidebar entry under "In this workspace", keeping pentesting focused on specific repositories.
  - **Scan Action Dropdown**: Added versatile scan launcher menu (`Quick Scan`, `Standard Scan`, `Deep Scan`, `Run Pentest Scan`, `Open Pentest Suite`) to Workspace Cards, Workspace Tables, and the Workspace Detail action rail.
  - **Workspace Detail Pentest Insights**: Added dedicated "Pentest & OWASP" insights tab and security posture breakdown for individual workspaces.
  - **Interactive Hacking Suite**: 22 interactive exploit checks with live workspace finding matching, pass/fail evaluation, and remediation guidance.

### Fixed
- **The Start-menu and taskbar shortcuts show the Blunt Code logo instead of the generic app tile.** The Windows executable never carried an icon resource: the installer points every shortcut at `bluntcode.exe,0`, and with nothing embedded Windows fell back to its default app thumbnail. The logo is now rendered from `web/public/bluntcode-mark.svg` into a 10-size `.ico` (16–256 px) and embedded with a VERSIONINFO resource (`cmd/bluntcode/rsrc_windows_amd64.syso`), so the Start menu, taskbar, Explorer, and the exe's Properties sheet ("Blunt Code 0.16.20") all brand correctly. Regenerate with `scripts/embed-windows-resources.ps1`.

## [0.16.18] - 2026-09-01

### Fixed
- **Scan summaries show their severity split again.** Every scan-shaped API surface — the scan detail page, the workspace scan history, the dashboard's recent-scans feed, and the workspace list's latest-analysis cards — returned `critical_count` through `info_count` as zero (or missing) even when the scan had hundreds of severity-bearing findings, because the scan-row readers never selected the five severity columns that completion persists. The counts were always correct in the database and in the dashboard/trend rollups; only the per-scan payloads were hollow. Scan detail, history, feed, and latest-scan responses now carry the persisted split (suppressed findings excluded, in-flight scans zero until completion).

## [0.16.17] - 2026-09-01

### Added
- **License Scanner is the eleventh analyzer — built-in, in-process, no download.** It reconciles the workspace's license file (LICENSE, COPYING, and common variants, classified by canonical-text probes onto SPDX ids) with the license declared in package.json, pyproject.toml, Cargo.toml, or composer.json, and flags what matters: strong copyleft (AGPL/SSPL high, GPL medium), weak copyleft (LGPL/MPL), file-vs-manifest conflicts, UNLICENSED/Proprietary markers, and workspaces that declare no license at all. Permissive and consistent workspaces stay green.

## [0.16.16] - 2026-09-01

### Added
- **Checkov 3.3.16 is the tenth analyzer — infrastructure-as-code policy scanning on deep scans.** Checkov evaluates Terraform, Dockerfile, Kubernetes, and CloudFormation files against its 1000+ built-in policies (public S3 ACLs, wide-open security groups, privileged containers, root users, missing encryption, ...). It installs through the same managed-uv pipeline as semgrep (pinned wheel, SHA256-verified, venv under the app's tools dir) and runs hermetically via the venv interpreter — `python -m checkov.main` — because uv's Windows shim resolves python from PATH. Standard scans skip it as deep-only, like OSV Scanner and Trivy.

## [0.16.15] - 2026-09-01

### Added
- **Trivy 0.74.0 is the ninth analyzer — CVEs, secrets, and misconfigurations in one filesystem sweep, on deep scans.** Trivy walks the workspace for dependency manifests, exposed credentials, and Dockerfile/IaC misconfigurations (`--scanners vuln,secret,misconfig`) and normalizes all three into findings with CVSS-backed severities. The binary is a pinned, SHA256-verified managed download; its ~1.3 GB decompressed vulnerability DB is cached inside the app data dir (`trivy-cache`), and after the first download scans run with `--skip-db-update` for a 3-4x faster pass. Standard scans skip it as deep-only, like OSV Scanner.

## [0.16.14] - 2026-09-01

### Added
- **OSV Scanner 2.5.1 is the eighth analyzer — dependency CVEs, for real.** Deep scans now walk the workspace for dependency manifests and lockfiles (npm, PyPI/poetry/uv, Go modules, Maven, NuGet, Composer, RubyGems, cargo) and report every known OSV advisory against each pinned version, linked back to osv.dev. The scanner is a pinned, SHA256-verified managed download that auto-installs on first deep scan; advisories keep their GHSA/CVE/PYSEC id as the rule id and map labeled severities through CVSS scores when the label is missing.
- **Deep-only analyzers are now recorded as skipped on standard scans** instead of silently half-running: the Tools catalog marks OSV as deep-profile, and a standard scan emits a skip event with the reason "Deep-only analyzer: runs on deep scans." and records no analyzer run for it

## [0.16.13] - 2026-09-01

### Added
- **Gitleaks 8.30.1 joins the managed pipeline.** The Tools page's Gitleaks row is real now: a pinned, SHA256-verified gitleaks download ships behind the same installer as Ruff and Biome, auto-installs on first standard/deep scan, and runs a directory-wide secrets sweep (`--no-git`) over the whole workspace — not just discovery-selected files — honoring the workspace's own `.gitleaks.toml` and `.gitleaksignore`. Findings land with the same shape as every analyzer (rotate-and-move-to-a-manager remediation, severity by credential class: AWS keys and private keys critical, everything else high), secret values stay redacted to a 4-character preview + length + entropy, and the scratch report holding full values is deleted as soon as it is parsed.

## [0.16.12] - 2026-09-01

### Fixed
- **Scan reports no longer mislabel the app version.** A second version constant inside the scan pipeline had drifted to 0.16.7 while the app shipped 0.16.11 — every scan report and API snapshot claimed `bluntcode_version 0.16.7`, and incremental scan reuse wrongly survived version upgrades that should have invalidated it. The version now lives in one place (`internal/build`) that the CLI, API, and scan pipeline all read; bumping `cmd/bluntcode/main.go` alone can never drift again.
- **Semgrep now self-heals stale rules.** Machines that installed before v0.16.1 carry a rules pack whose invalid YAML semgrep rejects, so every scan failed with no automatic recovery. The readiness check now compares the extracted pack's `RULES_VERSION` marker against the bundled one; a stale pack reads as not-ready and the scan's install path re-extracts the current 25-rule pack automatically — no manual `doctor --fix` needed.
- **Semgrep failures now say why.** Configuration errors surface from semgrep's JSON output instead of an empty `semgrep exited 7:`.
- **CLI usage line lists flags before the path** — `bluntcode <path> --no-browser` exited 2 because Go's flag parser stops at the first positional; the usage text now shows the working order (`bluntcode [--no-browser] [--port N] [path]`).

## [0.16.11] - 2026-09-01

### Fixed
- **Agent docs and catalog match reality.** llm.txt/llms.txt claimed a 20-rule semgrep pack (the bundled pack has 25 rules), and the analyzer catalog listed SonarQube as deep-only when the backend runs it on standard scans too. Both corrected.

## [0.16.10] - 2026-09-01

### Fixed
- **The pentest page no longer fabricates results.** Every template carried hardcoded fake run history (e.g. Log4Shell showing "fail · 2 findings · 890ms" as if it had executed) — all of it is stripped; every template now truthfully reads "not run". Hacking-test buttons are relabeled **Preview** (they never executed anything), and the page copy no longer claims ZAP/Nuclei/Burp analyzers run on deep scans — the three pentest preview rows are gone from the analyzer catalog, so the Tools page "Coming soon" section is gone too. The catalog now lists exactly the six analyzers that really run.
- **"Run pentest" became "Run deep scan" with a workspace picker.** It previously fired a deep scan at the first workspace it found with no way to choose and no navigation; now you pick the workspace in the header, the scan you started opens when it launches, and the status message says plainly that static analyzers run today and DAST is planned.

## [0.16.9] - 2026-09-01

### Removed
- **Dead tool manifest entries and phantom catalog rows are gone.** The download manifest carried six pinned-but-unreachable entries (Gitleaks, OWASP ZAP, Nuclei, OSV Scanner, Trivy, Checkov) — real URLs and checksums, but no analyzer adapter exists, the install API 404s on them, and no code path ever references them. The analyzer catalog likewise advertised seven analyzers that never run under any profile (Snyk, Dependabot, Gitleaks, OSV, Trivy, Checkov, License Scan); the Tools page "Coming soon" section, language coverage matrix, and workspace templates no longer present them. Workspace templates that pre-filled phantom analyzers now pre-fill real ones (Ruff, Biome, Semgrep, SonarQube, Secrets, TODO). The three pentest preview entries remain pending the pentest page rework.

## [0.16.8] - 2026-09-01

### Fixed
- **The Tools page no longer buries the built-in Secrets and TODO/FIXME analyzers in "Coming soon".** Both already run on every standard and deep scan, but because they're bundled in-process (nothing to install) the tools API never listed them, so the page showed them as "Not installed" placeholders with disabled install buttons. They now sit in their own "Built-in analyzers" section with a permanent Built-in status and no install actions. The Secrets catalog entry also no longer claims to run on quick scans — quick runs Ruff and Biome only.

## [0.16.7] - 2026-09-01

### Changed
- **Every page now spans the full viewport width** — the boxed content cap and centering are gone, and on wide desktops (≥90rem) the dashboard becomes a multi-column grid: Recent activity and Recent projects side by side under the full-width metric row, with trends and tool readiness in their own band below.
- **No hidden controls left: every option is visible on screen at once.** Scan profile (quick/standard/deep), the severity-trend range, search analyzer/status facets, the report's Tool/Status filters and rows-per-page window, the filter drawer's analyzer/status, and the UI language switcher (nav + Settings) are now segmented pill bars or chip groups instead of `<select>` menus. The Files & rules language filter is a scrollable chip rail keeping per-language file counts.
- **Dropdown menus became flat rows:** workspace cards show Open details / Run scan / Remove as an always-visible action row; the workspace page's "More" menu is inline ghost buttons; the report's Export popover is a flat link row.
- **Dashboard disclosures removed:** the severity breakdown card and the trends/language-coverage section render open instead of hiding behind a collapsed summary.

## [0.16.6] - 2026-09-01

### Changed
- **Workspace section nav is a horizontal bar above the content:** the left rail spent 13rem+ of every workspace page's width on three links. Overview and Files & rules now get the full content width, with the section links as pills in a slim bar at the top.
- **Latest analysis and Scan history stack on the workspace page** instead of sitting side by side — the analysis card was mostly empty and cramped the history table beside it.
- **Scan report page decluttered:** the page title no longer renders the raw state string (it reads "Completed with warnings", not "completed with warnings"); the analyzer list appears once instead of twice (failed analyzers show their error message inline under the category chip); and the flow panel says "How the analysis ran" once a scan is finished instead of "What is happening now".
- **Workspaces filters and sort share one toolbar row** — search/tag inputs on the left, sort controls on the right, wrapping intact on narrow widths.
- **The search column picker is a compact dropdown:** as a full-width bar it stretched to the findings table's own width (~1860px), wider than the page.
- **Language coverage matrix lost its duplicate count row:** the per-language analyzer count was shown under each column header *and* as a bottom "Analyzers" row with identical numbers; the header count stays.

### Removed
- The Files & rules explainer paragraph ("Choose source paths to analyze…") — static instructions that pushed the tree down.

## [0.16.5] - 2026-09-01

### Removed
- **The Workspaces page heading block:** an eyebrow reading "Workspaces" above an h1 reading "Your local projects" — directly under a nav item already called Workspaces — plus a paragraph about file rules nobody reads on a list page. The page now opens straight onto the filter and sort bar; adding a workspace still lives in the nav's + button (and the empty state's templates). An sr-only h1 keeps the accessible heading order intact.

## [0.16.4] - 2026-09-01

### Added
- **Selectable rows-per-page on the findings pagination:** the report's fixed 50-row window becomes a Per page selector (25/50/100/200 — 200 is the API's maximum page size). Switching refetches at the new window and restarts on page 1, and the choice persists in the shareable report URL as `page_size` through back/forward navigation.

### Changed
- **Scan status badges get explicit, honest tones:** the dashboard table's status badge rendered raw state text ("completed with warnings") in a neutral gray, and the workspace cards' badge mis-toned the same state as green via a string-includes guess. A shared `scanStateDisplay` mapping now drives both: completed renders green, **completed-with-warnings renders amber**, failed/cancelled red, running/queued/pending accent, unknown states a neutral outline — each with a sentence-case label ("Completed with warnings", not "completed_with_warnings") kept on one line. The activity feed and history views already toned correctly and are unchanged.
- **Per-finding "Jira ↗" link removed:** it was a non-functional stub pointing at a hardcoded example.atlassian.net URL on every finding row. The real Jira CSV export in the export menu is unaffected.

## [0.16.3] - 2026-09-01

### Changed
- **Language badges carry a per-language color dot:** the pills in the dashboard's Languages column (and everywhere else `LanguageBadges` renders) now lead with a GitHub-Linguist-style colored dot — Python blue, Docker blue, Markdown's deep blue and so on — so a workspace's language mix reads at a glance instead of as a wall of same-looking text. Unknown languages fall back to the app accent, and every dot keeps a faint rule-colored ring so it stays visible on both theme surfaces. The workspace cards' language dots switch from positional accent/success/warning colors to the same per-language colors, raw `markdown`/`text` ids get proper "Markdown"/"Text" labels, and the badges are now real `<li>` elements (the old `<Badge/>` children rendered `<div>`s inside the `<ul>`).

## [0.16.2] - 2026-09-01

### Fixed
- **Dashboard and workspace-card paths rendered the full Windows path:** a deep project path (`C:\Users\…\src\Suremed_agent\complete_prod`) consumed the whole workspace cell and pushed real content out of view. Both surfaces now show the path's last two segments behind an ellipsis (`…\Suremed_agent\complete_prod`) — paths shallow enough that an ellipsis would save nothing stay whole — with the full path still available in the hover tooltip and via a new copy button beside it that puts the complete path on the clipboard (inline check confirmation, legacy fallback for plain-http loopback). Also cleans up three a11y lint errors the 0.16.1 clarity pass shipped in the workspaces sort bar: a semantic `fieldset` instead of `role="group"`, no `aria-sort` on buttons (the `aria-pressed` + sr-only text already carry the state), and no `aria-label` on a plain `div`.

## [0.16.1] - 2026-08-31

### Changed
- **Navigation reduced to three primary destinations plus a "More" menu:** Home, Workspaces and Search stay as direct links; Tools, Pentest, Rules, Settings and About move into a "More" disclosure that also carries Close app (which styles.css used to hide below 63rem entirely). Eight equal-weight links made every navigation a scan-and-choose, and half of them are set-once destinations. The menu closes on outside click, Escape, and after picking a link, and its label ships localized in all six UI languages.
- **Dashboard rebuilt around one metric row and the activity feed:** the separate StatsOverview block is gone (it repeated numbers the summary row already shows), a severity breakdown folds behind a disclosure, and the per-card inline animation styles moved to reduced-motion-aware CSS.
- **Workspace page hero split into identify / act zones:** the hero card is now title-and-status only, the scan profile + "Run scan" pair becomes the single primary action with every other action grouped beside it, the lower sections switch from accordion to tabs, and the completion confetti is skipped for reduced-motion users.
- **Search column picker collapsed by default:** hiding columns is a taste call most people never make, so the picker is now a "Columns" disclosure showing how many are hidden, with human labels instead of internal state keys.
- **Workspaces filter bar simplified:** the dead "Filters" button and the tag dropdown that duplicated the tag text box are gone, and the result count appears only while a filter is active.

### Fixed
- **Scan page right panel pushed off-screen after a scan completed:** `.scan-page` is a grid with no explicit columns, so its single implicit `auto` track sized itself to the widest child's content — once the terminal report (with its wide findings table) rendered, the whole page grew ~450px past the container, and `overflow-x: clip` on html/body cut the right side off with no scrollbar. The "Results so far" panel was unreadable without zooming out. The page track is now `minmax(0, 1fr)` so it never exceeds the container; the findings table keeps scrolling inside its own `.table-wrap`.
- **Semgrep returned zero findings on every scan:** the bundled local rulepack was invalid twice over — unquoted `__html: ` scalars made the YAML unparsable, and the `react-dangerous-html` / `javascript-url-href` rules used `<... X ... />`, which is not valid semgrep pattern grammar. Either failure makes semgrep reject the whole config file, silently disabling all 25 rules. Patterns rewritten to valid grammar (verified with `semgrep --validate` and behavior-tested against live JSX), pack version bumped to 3.1.2, `doctor --fix` re-extracts it, and the rulepack tests now reject both the `": "` plain-scalar YAML class and the `<... ... />` grammar class so this cannot ship silently again. Also deduplicated a repeated `postMessage` pattern.
- **Incremental scans never invalidated across Blunt Code upgrades:** `internal/scans` carried its own hardcoded version constant stuck at `0.5.0` while releases reached 0.16.x, so the incremental-identity cache key never changed between builds and reports mislabeled the version. Now kept in lockstep with the `cmd/bluntcode/main.go` version const (with a comment saying so).
- **SonarQube findings dropped with "compute task timed out" on first analysis:** the compute-engine wait had a hardcoded 5-minute deadline, which a first analysis after server boot (fresh DB, plugin init, ES indexing) regularly exceeds on thousand-file workspaces. Raised to 20 minutes; the scan's `--timeout` context still bounds the overall wait.

## [0.16.0] - 2026-08-29

### Added
- **`npm run audit:contrast`** — WCAG AA regression guard (`web/scripts/contrast-audit.mjs`). Converts `oklch` to linear sRGB and computes contrast ratios for every pairing that actually ships, naming the CSS rule that creates each one, and exits non-zero on any result below 4.5:1 so it can run in CI. All 10 shipped pairings pass.
- **Layout + semantic tokens:** `--nav-h`, `--page-gutter` (with responsive overrides at 68/56/38rem), `--tap-min`, `--color-on-accent`, `--color-sev-critical|high|medium|low|info`, `--color-success-ink|warning-ink|danger-ink`, `--color-success-strong`, `--color-skeleton`, `--color-skeleton-sheen`, `--color-scrollbar-thumb|track`, `--shadow-inset-critical|high|medium`, and `--color-cat-9..13` so the 11 analyzer categories never share a hue.
- **Settings → General language row** — a full-width select so the language switcher stays reachable below 768px, where the nav control is width-gated.

### Changed
- **Severity ramp consolidated (loop 120):** 15 duplicated rules collapsed into one ordered `--sev` scale shared by `.severity-bar`, `.severity-legend`, `.severity-stack`, `.trend-chart` and `.severity-dots`; row severity edges now use `--shadow-inset-*` tokens.
- **Chrome offsets unified (loop 102):** three disagreeing nav-height magic numbers (`3.5rem`/`3.75rem`/`5rem`) replaced by a single `--nav-h`, consumed by `.app-nav`, `.workspace-context`, `.findings-section .section-head` and `.search-sidebar`.
- **Sticky footer (loop 131):** `.app-frame` is now a `100dvh` flex column with `.main { flex: 1 1 auto }`, replacing a `calc(100vh - 5rem)` guess that floated the footer mid-screen on short pages.
- **Scroll affordance without JS (loop 133):** `.table-wrap` uses four background layers — two `background-attachment: local` masks over two `scroll` radial shadows — so an edge shadow appears only when there is real overflow.
- **Stylesheet hygiene (loops 113–119):** removed a duplicate toast block that shadowed `@keyframes toast-in`, merged a dead duplicate `.tree-toolbar`, deleted an empty `:hover` rule, dropped `backdrop-filter` from `.filters`, and stripped `will-change` from 7 static elements.
- **Typography & layout (loops 129–134):** `text-wrap: pretty/balance` on prose and headings, `tabular-nums` on metric lists, `[id] { scroll-margin-top }` so anchors clear the sticky nav, `hyphens: auto` + `overflow-wrap: anywhere` for long paths, and print rules with `@page { margin: 14mm }`.
- **Accessibility (loops 123–128):** 44px hit pads under `(pointer: coarse)`, a `prefers-contrast: more` block that promotes hairlines to full rules — restated inside `:root[data-theme='dark']` so higher specificity cannot bypass it — and custom `:focus-visible` rings for row-like controls.
- `--color-*-strong` tokens now invert direction per theme: light goes darker, dark goes brighter, because "strong" means maximum contrast against that theme's ink.

### Fixed
- **Four WCAG AA failures found by measurement (loop 141):** scan-flow checkmark on a filled success circle 4.22:1 → **5.27:1**; dark 10px unread-count badge 3.23:1 → **5.77:1**; light `--color-ink-faint` on paper 4.47:1 → **4.66:1** (was failing by 0.03); dark `--color-ink-ghost` 3.93:1 → **4.64:1**.
- **Undefined `--color-danger-ink`** — referenced by `ui/button.tsx` but never defined, so destructive button labels silently fell back to inherited ink. Added the three semantic ink tokens.
- **Dark mode was unreachable below 640px** — the only theme toggle in the app carried `hidden sm:`. Now always visible.
- **Footer showed `v0.7` while the app shipped 0.15.0** — version is injected at build time from `package.json` via Vite `define` (`__APP_VERSION__`).
- **Invalid `aria-expanded` on `<tr>`** — unsupported by `role="row"`; replaced with an `aria-label` on the row plus screen-reader-only expanded-state text.
- **`.skeleton-chart` clipped ~18rem of grid content** — fixed `height: 9.5rem` changed to `min-height`.
- **`THEME_COLORS` and the `theme-color` meta used warm hexes** (`#fbf9f7`/`#1a1c20`) that never matched the cool oklch tokens; recomputed to `#ffffff`/`#11141a`.
- Toast live region had no accessible name, so screen readers announced bare text with no context.
- 17 hardcoded `white` foregrounds on coloured fills and 11 raw hex values in `analyzerCatalog.ts` replaced with tokens.

## [0.15.0] - 2026-08-28

### Changed
- **Workspace Overview premium:** hero bento `radius-card shadow-card` radial dot `::before` opacity .04 + `::after` gradient 2px, h1 2.5rem -0.05em 700 + copy button, LanguageBadges dots, Next step 20rem `shadow-accent` Sparkles Run + View report ghost, toolbar `workspace-toolbar` Files/History ghost + Export + More dropdown, summary 2x3 grid PremiumSummaryCard 6 with ShieldAlert/BarChart3 spark minis + stagger 40ms, donut 180 + pill legend, `workspace-section-card` `will-change`.
- **Files & rules editorial:** header hero eyebrow + `workspace-root` chip + toolbar bento Reset/Save, layout `1.2fr 0.8fr gap lg` cards `radius-card shadow-card`, tree-panel header Source tree + count badge tabular-nums, search `file-search-wrap` Search icon + kbd `/` + `file-lang-select`, toolbar Collapse + `tree-summary-bar`, tree-row hover 4% accent stagger 20ms + `tree-hit` pill + children border + `tree-item` animation, rule-editor `Overrides` eyebrow + dashed empty + segmented Include/Exclude + `rule-add` dashed Plus.
- **Scan history timeline:** filter bar bento mono 0.68rem uppercase Calendar inputs `radius-button` glow + Clear ghost, table outer `history-table-wrap` `radius-card overflow-hidden` sticky header widest 0.08em, rows hover 5% accent is-expanded, timeline vertical line `tbody::before` + dot `history-date::before` accent when expanded, band header sticky count pill `::after`, severity bar 14px pill `padding 2px gap 2px`, detail bento `radius-md p-4` 2-col meta + pills left 3px accent, pagination bento `Previous<svg>Next` (no space, textContent exact) tabular-nums.

### Fixed
- History pagination `textContent === \"Next\"` — removed space before SVG (`>Previous` / `Next<svg`) for strict equality, `FilesPage` Save button icon removed to keep `textContent === \"Save selection\"`, 259 tests green.


## [0.14.0] - 2026-08-28

### Changed
- **Workspace Files premium:** bento `radius-card shadow-card` `file-layout 1fr 20rem gap lg`, tree-panel elevated `Source tree` eyebrow + count badge tabular-nums, search `file-search-wrap` Search icon + kbd `/` focus ring, language select `file-lang-select`, toolbar gap xs `Collapse all` ghost, `tree-row` 2.6rem hover 5% accent, toggle 1.5rem chevron, `tree-lang-badge` 10px muted, `tree-hit` pill accent-soft, children left border faint + `height 200ms` `will-change` (reduced-motion disables), `tree-item` stagger 20ms + `tree-hit` pill, RuleEditor card `rule-editor-head` eyebrow + empty dashed + `rule-add` dashed ghost Plus.
- **Workspace History premium:** filter bar bento `history-filter-bar` mono 0.68rem uppercase + Calendar date inputs `radius-button` focus glow + Clear ghost, table outer `history-table-wrap` `radius-card overflow-hidden` sticky header mono widest 0.08em, rows hover 5% accent `is-expanded` 50%, band header `::after` pill count (keeps textContent for tests) + `history.css` spring rotate 90deg, `FindingsCell` bar 4px pill tabular-nums, detail bento `radius-md p-4` 2-col meta + pills `border-left 3px accent`, pagination `tabular-nums` + `Page X of Y` mono.


## [0.13.0] - 2026-08-28

### Changed
- **Analysis story premium — shape + dynamism:** hero bento `radius-card shadow-card` gradient top `var(--color-accent-gradient)` 2px, h1 tight -0.04em 700, subtitle mono 0.75rem faint `tabular-nums` elapsed, `scan-progress-card` 4px bento shimmer `linear-gradient 90deg transparent/var(--color-accent)/transparent` sweep 1.6s spring `ease-spring will-change width`, terminal done `success`/`failed` danger, `ConfettiStub` 12 dots burst stagger 35ms `520ms ease-out-quart`, `LiveAnalyzerStrip` grouped per `analyzerMeta` category `borderLeftColor categoryColor` 3px + label, pills stagger 40ms `scan-fadeInUp` `will-change`, `ScanStageList` `stage-enter` stagger 40ms `flow-now` spinner `flow-marker-spring` current pulse shadow `done ✓ white on success` `failed danger`, `scan-side` elevated card `scan-side-head accent-soft` metric `2xl tabular-nums`, `progress-layout` gap lg bento, `live-category` colored left border per category, `will-change` + `prefers-reduced-motion` disables.


## [0.12.0] - 2026-08-28

### Changed
- **Workspace cards premium:** top accent bar 3px `var(--color-accent)`, shield icon `ShieldCheck` `accent-soft`, name 18px 700 -0.02em, path mono 12px faint, languages as colored dots `ws-lang-dots` + `LanguageBadges` sr-only, analysis metric 28px tabular 700 -0.03em, footer single primary `Run scan` accent `shadow-accent` + ghost `Open details`, dropdown `Remove`, grid `24rem` gap lg, card `rule-faint` `radius-card` `shadow-card` hover tint.
- **Workspace detail hero:** eyebrow Workspace h1 tight -0.04em, path mono + `LanguageBadges`, right `workspace-next` 18rem accent top 2px, profile select + `Run scan →` large `shadow-accent`, toolbar single line Files/History ghost + Export Markdown outline + `More` dropdown Settings/Prune/Remove, summary-grid 5 bento `clamp 1.75-2.25rem`, tabs Overview/Analysis/History `workspace-tab-panel`, analyzer-group cards `categoryColor` left border.

### Fixed
- Workspace page density: action-row soup 6 secondary → single toolbar, sidebar active `surface-muted` not ink, summary hover `accent 14%`, no lift translateY.


## [0.11.1] - 2026-08-28

### Fixed
- **Vendor chunk circular** `vendor-3pAXeipQ.js:9 useLayoutEffect` — `vite.config.ts:17` manualChunks now single `vendor` (was split `vendor-react/radix/icons/ui` causing circular `vendor→vendor-react`), main `213.97 kB` + `vendor 367.46 kB` split `chunk-charts/pentest/editor/autofix/compliance` clean, no error.

### Added
- **Logo v2 Shield Chevron:** `web/public/bluntcode-mark.svg:1` + `cmd/bluntcode/static/bluntcode-mark.svg:1` redesigned from chevron `>` + line to shield outline (`M16 5.2 L23.6 9 … C23.6 21 20.2 24.5 16 26.8`) + check `M11.8 15.9 L15.2 19.1 L20.6 12.1` + dot `r1.7 #3B82F6`, `rx 8` + subtle depth, works at 16px favicon → 512px store, `AppShell.tsx:24` inline SVG tokenized `fill var(--color-brand-mark)` + `stroke var(--color-paper) 0.14/0.96` + `fill var(--color-brand-accent)` dot for dark/light paper contrast, `public/logo-showcase.html:1` 6 variants (Shield/Chisel/Brackets/B/Flow/Line) + recommendation.

### Changed
- **Logo availability:** `web/index.html:6` favicon `href /bluntcode-mark.svg` now serves new shield from `public/` + `cmd/bluntcode/static` Go embed, both kept in sync.


## [0.11.0] - 2026-08-28

### Added
- **Advanced Data Grid:** column pinning (sticky left + shadow), column resizing (drag + keyboard Arrow, persisted `bluntcode.colWidths` 80-600), row height var `--row-height`, row expansion (`aria-expanded`, remediation + related findings), bulk bar (Suppress/Export CSV/Copy) + toolbar selectedCount/badge/column-visibility (`DataTable.tsx`, `table-toolbar.tsx`, `ReportView.tsx`).
- **Hacking Suite expansion:** 22 templates SQLi/XSS/SSRF/XXE/IDOR/auth bypass/traversal/CMDi/open redirect/CSRF/upload/JWT/GraphQL/pollution/SSTI with owasp A01-A10 cwe payload remediation (`hackingTests.ts`), 4th tab “Hacking Suite” grouped by OWASP search severity toggle sheet, stats card (`PentestSuite.tsx`, `PentestPage.tsx`, `analyzerCatalog.ts` hacking `#be123c`).
- **Languages 42 + Compliance:** 8 more `Haskell/Clojure/Erlang/F#/Lua/Zig/OCaml/Perl` + Functional family, `secrets/todo` cover all 42, semgrep expanded, `ComplianceMatrix.tsx` OWASP Top10 + CWE Top25 table progress click filters report, `LanguageCoverage.tsx` 42 + `FilesPage.tsx` languageIcon + `LanguageDistributionDonut` drill.
- **Animations v2 + Filters v2:** `animations.css` slideInLeft/Right scaleIn spring fadeInUp stagger skeleton toast dialog tab bar, `QueryBuilder.tsx` grouping parentheses drag GripVertical duplicate clear a11y, `SavedViews.tsx` rename duplicate export/import pin star, `NotificationsCenter.tsx` tabs All/Unread/Scans groupByDay markRead per item clear sound toggle, `FilterDrawer.tsx` backdrop blur slideInRight 200ms.

### Changed
- Data grid bulk/tool bar polish, hacking suite categorized, compliance matrix integrated below DependencyGraph.


## [0.10.0] - 2026-08-28

### Added
- **Loop continue — Monaco + Pentest + Languages + Perf + Query Builder:** `CodeEditor.tsx` (line numbers, syntax highlight overlay, Tab 2-spaces, Ctrl+S, error wavy, Monaco dynamic import) for `RuleStudioPage.tsx` (language select, Snippets, validateYaml), `PentestSuite.tsx` (ZAP/Nuclei/Burp tabs, combobox search, severity filter, enable toggle, sheet drawer target/auth/scope) + `pentestTemplates.ts` 12+8+4, `PentestPage.tsx` stats + Run pentest deep, expanded `analyzerCatalog.ts` 34 languages (C/C++/C#/Ruby/PHP/Rust/Swift/Kotlin/Scala/Dart/Elixir) + `LanguageCoverage.tsx` 20+ grouped + CSV export + File `languageIcon` + `LanguageDistributionDonut` drill to `FilesPage?lang=`, `VirtualizedList.tsx` windowed + `vite.config.ts` manualChunks (`vendor-react/radix/icons/ui`, `chunk-charts/pentest/editor/autofix`, main 202k) + lazy `PentestPage/RuleStudioPage` + `AnalyticsCharts` etc + memo `SeverityDistribution/AnalyzerResults` primitive deps, `QueryBuilder.tsx`/`SavedViews.tsx`/`queryBuilder.ts` advanced filter builder AND/OR + URL ↔ `FindingFilter` + `ReportView.tsx`/`SearchPage.tsx` Advanced sheet 420px.

### Changed
- Perf code-split: circular chunk warning fixed via manualChunks, Go `go vet/test` clean.


## [0.9.0] - 2026-08-27

### Added
- **AI Auto-Fix Panel:** per-finding AI fix suggestions (Before/Fix diff, copy, regenerate, confidence badge, disclaimer) in ReportView sheet drawer (`web/src/components/AutoFixPanel.tsx`, `lib/aiFix.ts`, `Sparkles` icon).
- **Analytics Charts:** 3 hand-rolled SVG charts (findings over time line-area, severity donut, language coverage bars) + `MiniSparkline` sparkline in workspace table + `chartData` helpers (`AnalyticsCharts.tsx`, `HomePage.tsx`, `WorkspaceDetailPage.tsx`).
- **Comments & Notifications:** per-finding comment thread (localStorage `bluntcode.comments.*`, avatar, relativeTime, ⌘+Enter) + bell `NotificationsCenter` dropdown with unread badge (`AppShell.tsx`, `CommentsPanel.tsx`, `notifications.ts`, push on `scan.completed`).
- **Rule Studio + Templates:** custom rule YAML editor (live preview, localStorage `bluntcode.customRules`, enable toggle) + 6 workspace templates (Python FastAPI, TS React, Go CLI, Java Spring, Pentest Lab, Full Hack Suite) with languages/analyzers chips, `Rules` route/nav, template prefill (`RuleStudioPage.tsx`, `WorkspaceTemplates.tsx`, `router.ts`).
- **Dependency Graph + Jira Export:** SVG force graph (zoom/pan/drag, tooltip, reduced-motion) below trends (`DependencyGraph.tsx`), Jira CSV export + per-finding “Jira ↗” link in ReportView ExportMenu + FindingsTable (`JiraExport.tsx`, `lib/csv.ts`).

### Changed
- Chunk 574 kB (code-split warning) — additive features, no breaking routes, all 259 tests green.


## [0.8.0] - 2026-08-27

### Added
- **50-loop major UI overhaul via subagents (Luna + Claude CLI):** shadCN primitives `select/tabs/dropdown-menu/popover/tooltip/sheet/accordion/calendar/combobox` (`web/src/components/ui/*`), `DataTable` generic (sort/facet/column-toggle/density/pagination/bulk) + `table-toolbar`, filter drawer 380px + quick filters + saved presets (`filterPresets` ↔ URL ↔ localStorage), command palette grouped navigation/filters/workspaces + recent, file-tree language filter + highlight, i18n provider 6 locales `en/es/fr/de/ja/hi` + `AppShell` language select, central `animations.css` (GPU, stagger 40ms, reduced-motion), skeletons/toasts spring, `useStagger/useReducedMotion`, scan live strip category grouping, dashboard accent-gradient bar, `analyzerCatalog` 16 types (snyk/zap/nuclei/gitleaks/osv/trivy/checkov), `LanguageCoverage` matrix, `PentestPage` + Tools pentest section, manifest stubs 6 tools, route `pentest`, i18n keys.

### Changed
- **Tables premium:** sticky header 5% hover, tabular-nums, `content-visibility`, row stagger, severity edge tint only high/critical, column toggle, dropdown actions.
- **Filters make life easy:** toolbar + chips (removable) + severity soft `accent-soft`, drawer per page remembers `bluntcode.filters.*`, URL shareable + back/forward, search debounce 200/250ms preserved for tests.
- **History/Search/Workspaces polished:** date filter hook, facet sidebar accordion sticky→sheet mobile, saved searches.

### Fixed
- Locked test regressions from overhaul: `CommandPalette` hooks order, `i18n` fallback, `HistoryPage` band headers `Today` plain, `LanguageBadges` restore `Python`, `ToolsPage` tool-table vs coming-soon split, `FilesPage/SearchPage/WorkspacesPage` debounce + native input preservation — 259 tests green.


## [0.7.2] - 2026-08-27

### Added
- **Premium UI v2 — substantial redesign:** Vibrant cobalt `56% 0.22` + visible `shadow-card` depth, soft-rect radii (`10px` button / `16px` card, pill only badges), minimal nav (no glass, hairline `faint`, active `muted 600`), breathing page `4.5rem/2xl` + bento `4-col` metrics `clamp 1.75-2.25rem`, clean tables `faint border + card shadow`, solid empty states, soft severity `accent-soft` pills, `text-wrap balance` hero `-.05` tracking, `isolation isolate` + `contain layout` perf.

### Changed
- **Design system tokens:** `tokens.css` — paper `98.6% cool`, `accent-glow 0.16`, `radius-button/card` split, `shadow-card/hover/accent` lifted, `space 3xl 4.5rem`.
- **Components:** `AppShell` tokenized brand mark + `rounded-button` + `shadow-accent` Add, `Button` `accent` primary both themes (was black), `HomePage` dashboard eyebrow + bento polish.
- **Styles:** `styles.css` — Hallmark `P5 H5 E5 S5 R5 V5` 100-loop v2, no lift `translateY`, no pill fatigue, `content-max 86rem` centered.

### Fixed
- Locked tokens: removed `#0f172a`/`#3b82f6` hex slop via `var(--color-brand-mark/accent)` — Hallmark gate 48.
- Button/shadow regression: `rounded-full` → `radius-button`, `translateY` removed per audit.


## [0.7.1] - 2026-08-27

### Added

- **Versioning ship rule:** `AGENTS.md` now mandates **bump version on every shipment** — `cmd/bluntcode/main.go` `const version`, `web/package.json` (+ `web/package-lock.json`), `scripts/package.ps1` `$Version`, `CHANGELOG.md` promotion, commit + `git tag -a vX.Y.Z` + `git push origin main` + `git push origin vX.Y.Z` + `gh release create` via `scripts/package.ps1 -Version X.Y.Z`.

### Changed

- Packaging default version bumped to 0.7.1.
- Project `AGENTS.md` created at repo root with graphify + versioning rules (global `C:\Users\sanpa\AGENTS.md` updated).

## [0.7.0] - 2026-08-26

### Added

- **shadcn clean UI — 10-loop iterative rebuild:** Tailwind 3.4 + `clsx`/`tailwind-merge`/`cva` foundation (`web/tailwind.config.js`, `postcss.config.js`, `src/lib/utils.ts:1` `cn()`), new primitives `Button`/`Card`/`Badge`/`Input`/`Table`/`Dialog`/`Skeleton`/`Separator` under `src/components/ui/*` (Radix Dialog/Slot + lucide-react) — app shell glass nav, card lift, badge tokens (`oklch` mix), table hover tint `color-mix(in oklch, var(--color-accent) 4%)`, dialogs with `Input`+`Button outline/destructive`, toasts spring + lifetime bar, skeletons shimmer `220%` — build `1869 modules`, tests `31 suites 259 pass`.
- **In-app updates:** the About page gains an **Updates** card — see the installed version, check GitHub releases for a newer one, and update without leaving the app (`GET /api/v1/update/check`, `POST /api/v1/update/apply`). Applying stages the official installer detached and stops the app so the installer can swap the binary; offline mode blocks both endpoints with `UPDATE_OFFLINE`.
- **Installer v2:** `install-latest.ps1` supports `-Version x.y.z` pins, `-Silent`, `-DesktopShortcut`, `-WhatIf` dry-run plans, 64-bit/disk pre-flight checks, honest upgrade/reinstall/downgrade labels (asks the installed exe), automatic rollback if the install swap fails, and `-WaitForCloseSeconds` for the in-app updater handoff.
- **Scan comparison endpoint:** `GET /api/v1/scans/{id}/compare?with=<scan-id>` diffs two scans with the same coverage-aware new/fixed/persistent semantics as reports (implicit previous-completed resolution when `with` is omitted, suppressed fingerprints filtered from both sides).
- **JSONL everywhere:** `--format jsonl` on headless scans and a matching `GET /api/v1/scans/{id}/findings.jsonl` download render findings as newline-delimited JSON (export ordering, derived status per row) for log pipelines and `jq`.
- **Markdown CLI format:** `--format markdown` prints the full rendered report to stdout or `--output`.
- **Suppression round-trip:** `GET /workspaces/{id}/suppressions.csv` exports dismissed fingerprints (BOM, formula-neutralized) and `POST .../suppressions/import` re-ingests that CSV with per-row accounting (`imported` / `skipped_invalid` / `duplicate`).
- **API mutation rate limiting:** state-changing requests pass a token bucket (30 capacity, 30/min refill); exhausted callers get `429 RATE_LIMITED` with `Retry-After`.
- **Doctor database self-check:** `bluntcode doctor` runs SQLite `PRAGMA quick_check` and surfaces ok/warn status (absent database is an informational skip).
- **Risk-grade distribution:** `GET /api/v1/stats` now includes `risk_grades` counting A/B/C/D across every workspace's latest completed scan.
- **Report duration chips:** analyzer runs render as success/failed chips with durations in the report header.
- **Workspace tags surface:** cards show up to three tag chips (+N overflow) and the page gains a case-insensitive *Filter by tag* input.
- **Risk badges:** workspace cards display each workspace's A–D grade when the API provides one.
- **Suppressions CSV export:** the suppressions panel downloads its rows as a BOM'd, RFC-4180-safe spreadsheet.
- **Palette indexing note:** the command palette footer reports how many workspaces its dynamic entries cover.
- **Table accessibility:** every data table gained an sr-only caption describing its contents.
- **Installer console experience:** the one-line installer now prints stepped progress (`[1/5]` … `[5/5]`: release info, download, checksum verify, install, shortcut) with a live single-line download meter (`4.2 / 11.3 MB (37%)`) that redraws in place when attached to a console and degrades to one coarse line every few MB in redirected/CI logs, plus a version-aware summary ("Installed Blunt Code 0.5.0 to …"). Output stays plain ASCII so piped `irm | iex` sessions on Windows PowerShell 5.1 decode it cleanly.
- **`g a` goes to About:** every destination in the top navigation is now reachable from the keyboard — the shortcuts help gains the `g` `a` row, and the command palette's "Go to About" entry shows the `g a` hint like its siblings.

### Changed

- **UI interaction layer:** 10-loop shadcn rebuild + prior 15 polish loops — button press/busy feel, table-row hover tint, card lift, sliding nav underline, copy-pop confirmation, toast entrance, breathing critical counts, floating empty states, command-palette active step, unified focus rings, tabular numerals, sticky glass filter heads, gliding progress fills, staggered dialog entrances, native-feeling dark elevation, shadcn glass nav + pill badges.
- Packaging default version bumped to 0.7.0.

### Removed

- **GitHub Actions workflow:** `.github/workflows/ci.yml` deleted — CI gated locally via `go vet`/`go test`/`npm test` + self-scan dogfood; no remote runner required. `.github/` removed from repo.
- **Legacy standalone installer script:** `scripts/install.ps1` (the download-and-run-a-local-copy installer superseded by `install-latest.ps1`) is gone — the `irm … | iex` release-asset one-liner is the single supported PowerShell install path. The README's execution-policy notes no longer walk users through saving and running an installer `.ps1`; they explain that the piped one-liner never touches Execution Policy at all.

### Fixed

- `.gitattributes` now forces LF for the bundled semgrep rulepack so checkouts never corrupt it (test previously failed with "must keep LF line endings").
- **Header pill no longer overflows:** at common desktop widths the *Add workspace* button spilled past the nav pill's rounded border, because the pill was hard-capped at 52rem while its contents (brand, six nav links, four action buttons) need ~65rem. The pill now hugs its content (`fit-content`, still viewport-capped with a 52rem floor), a measured slimming ladder sheds the theme label, *Close app*, and the shortcuts button as the viewport narrows, and the nav links scroll as a last-resort safety net instead of pushing buttons out of the pill.
- **Add-workspace placeholder shows real Windows paths:** the folder-path field suggested `C:\\Projects\\my-app` with doubled backslashes, because JSX attribute strings are raw text where backslashes are not escapes. It reads `C:\Projects\my-app` now.
- **Network failures explain themselves:** when a request never reaches the local server (usually because the app window was closed while a tab stayed open), toasts now say the server is unreachable and how to restart it instead of surfacing the browser's raw "Failed to fetch". A repeat of the currently visible toast refreshes it in place rather than stacking identical copies.
- **Uninstaller cleans up its shortcut:** the one-line installer creates a Start-menu `Blunt Code.lnk`, but the uninstaller left it behind as a dangling link after removing the app (the README already promised shortcut removal). It now deletes the shortcut and refuses to run while Blunt Code is open, mirroring the installer's guard. Shipped as a clobber-refresh of the v0.5.0 ZIP and installer assets.
- **Installer output survives `irm | iex` on Windows PowerShell 5.1:** GitHub serves the installer script as `application/octet-stream`, so the ellipsis in "Downloading Blunt Code…" decoded as mojibake; the message is ASCII-only now, and `package.ps1` prints the real installer filename (`install-latest.ps1`) instead of a name that never existed.
- **README execution-policy fallback** points at `install-latest.ps1` (the actual release asset) instead of an `Install-BluntCode.ps1` file that was never shipped anywhere.

## [0.6.0] - 2026-08-26

### Added

- **Global findings search:** `GET /api/v1/findings/search` queries every stored scan at once (text across message/rule/path, severity lists, analyzer, workspace scoping, suppression-aware) and a new **Search** page renders ranked results with links back to each originating report.
- **Workspace risk score:** `GET /workspaces/{id}/risk` weighs the latest completed scan (critical ×10, high ×5, medium ×2, low ×1) into an A–D grade with a trend delta against the previous scan; the workspace dashboard shows it as a card.
- **Scan deletion & retention:** `DELETE /scans/{id}` removes one terminal scan with full cascade (409 while still running), `DELETE /workspaces/{id}/scans?keep=N` prunes beyond the newest N, and a **Prune history** control on the workspace page drives it.
- **Workspace tags:** freeform lowercase labels per workspace (`GET/PUT /workspaces/{id}/tags`, migration 006) embedded in workspace JSON.
- **CLI output files:** `--format csv` (UTF-8 BOM, formula-neutralizing, identical to the API export), `--output FILE` for any document format, and `--save-baseline FILE` to capture the SARIF baseline in one step.
- **Scoped CI gates:** `--gate-analyzer semgrep,secrets` and `--gate-category security` narrow which findings feed `--fail-on`/`--max-findings`, with a stderr scope report.
- **Watch tuning:** `--watch-poll` (250ms–1m) and `--watch-quiet` (100ms–2m) override the watch loop timing with sanity checks.
- **`bluntcode help`:** stdout usage for every subcommand.
- **GitHub annotation cap:** `--github-cap 1..50` overrides how many annotations show per severity before the truncation notice (default stays 10).
- **Richer secret detection:** six new detectors — Stripe live keys, OpenAI project and classic keys, Anthropic keys, Slack app-level tokens, Azure storage account keys — with placeholder rejection and entropy floors.
- **TODO attribution:** `TODO(jane):` and `FIXME(APPS-123)` markers now count as debt and carry the owner/ticket through the finding message.

### Changed

- **Semgrep rulepack v3.0.0** grows to 25 bundled rules: `os.popen`, `tempfile.mktemp` races, `random` used for secrets, `new Function` execution, and `postMessage("*")` origin leaks. The version bump invalidates incremental-reuse caches exactly like an analyzer upgrade.
- **Shareable report URLs:** the report view syncs filters/sort/page to the address bar and hydrates from it on load plus back/forward navigation.
- **Server-paged history:** `GET /workspaces/{id}/scans?page&page_size` returns bounded windows with totals; the history page pages server-side instead of loading every scan.
- **Resilient UI plumbing:** `useLoad` ignores stale responses after dependency changes; live scan streams reconnect with exponential backoff (1s→15s) and surface the retry count.

### Fixed

- Workspace sort controls expose `aria-sort`/`aria-pressed` state, matching the report table's accessibility.
- The finding preview dialog gains a **Copy fingerprint** action for suppression tooling and bug reports.

## [0.5.0] - 2026-08-25

### Added

- **Workspace context sidebar:** the workspace detail page gains a sticky left rail (Overview / Files & rules / Scan history) with `aria-current` section tracking, collapsing under the content on small screens. The same rail now also appears on the Files and Scan history pages so workspace sub-navigation stays persistent across all three views.
- **First-run dashboard hero:** with zero workspaces and zero scan history the dashboard swaps its stats/activity sections for a single onboarding panel pointing at "Add your first workspace"; any saved workspace or past scan keeps the full dashboard.
- **Command palette (Ctrl/Cmd+K):** a type-to-filter launcher for navigation and actions — go to Home/Workspaces/Tools/Settings/About, add a workspace, toggle theme, open shortcuts help. Works from anywhere, including inside text fields and over other dialogs; combobox/listbox semantics with arrow navigation, Enter to run, Escape to close; ranked matching puts label prefixes first. Documented in the shortcuts dialog. The palette mounts only while open, so keyboard focus moves into its input on open and restores to the trigger on close.
- **Live scan progress:** running scans show a determinate progress bar once the analyzer count is known (finished ÷ total) with an indeterminate sweep before that and success/danger tone on completion; the elapsed clock ticks every second while a scan runs; live per-analyzer pills in the results panel flip from stream events without waiting for a reload.
- **Findings scannability:** the findings toolbar sticks beneath the app nav while scrolling long reports, and critical/high/medium finding rows get severity-tinted leading edges (low/info rows stay clean).
- **Toast actions and lifetime bar:** notices can carry an inline action button ("View scan"-style) that runs its callback and dismisses; a thin bar mirrors each toast's remaining auto-dismiss time and pauses with it on hover/focus.
- **History date bands and expandable rows:** scan history groups rows under Today / Yesterday / This week / Earlier band headers (missing or invalid timestamps land in Earlier), and every row has an `aria-expanded` disclosure revealing absolute start/finish times, profile, any error summary as a warning block, and per-analyzer status pills. Row disclosure buttons carry distinct accessible names including the scan's relative time. Bands are computed per page of server-paginated results, so a band header can repeat on the next page when one day spans pages.
- **Sortable workspaces grid:** Name / Last scan / Findings sort client-side via sortable-header buttons with direction arrows; never-scanned workspaces always sink to the end.
- **Tools readiness strip:** a "X of Y ready" counter with a chip per not-ready tool sits above the tools table; chips show spinner plus operation copy ("installing…", "repairing…", "updating…") for whichever action is in flight, and rows gained version badges.
- **About page at-a-glance card:** identity, inline version badge, privacy bullets with line icons, server details, and a Copy version info button with transient inline confirmation.
- **Contextual 404:** unknown paths shaped like `/workspaces/<id>` or `/scans/<id>` explain that the content may have been removed alongside the usual Home/Workspaces links.
- **Trend chart tooltips and axes:** severity trend bars are keyboard-focusable and reveal a tooltip (date, total, severity breakdown) on focus and hover, sit on a labeled baseline with first/last date ticks, and the chart carries a trend-direction summary for screen readers. Native SVG titles were removed so hover shows exactly one tooltip.
- **Suppressions search:** the workspace suppressions panel filters by reason or fingerprint fragment with debounced input, a live result count, and a no-match state distinct from the nothing-suppressed state.
- **Files page helpers:** the workspace root path renders as a breadcrumb chip under the heading, a loaded-path counter reflects what search actually covers, and Collapse-all folds every open folder without discarding already-fetched children.

### Changed

- **Settings toggles are real switches:** the two general settings use `role="switch"` controls with visible On/Off state instead of text buttons whose labels doubled as state.
- **Motion polish:** page changes fade-and-rise via a remount-scoped animation, dialogs scale in from 97% with the backdrop fading, and the nav underline lands with spring easing; everything is disabled under `prefers-reduced-motion`.
- **Stacked-dialog Escape ownership:** when one dialog is opened over another (e.g. the command palette over shortcuts help), Escape closes only the top layer — the ownership rule matches the existing focus-trap behavior.
- **Quieter assistive tech:** the files tree loaded-count no longer announces through a live region on every folder expansion (search-match counts keep theirs); stats overview numbers render in tabular numerals with screen-reader-only card descriptions and a stable skeleton-swap height.

## [0.4.0] - 2026-08-24

### Added

- **Inline `bluntcode:ignore` comments for the built-in analyzers:** false positives from the secrets and TODO trackers can now be dismissed at the source, reviewable in git. A line comment containing the case-sensitive token `bluntcode:ignore` (any comment leader — `#`, `//`, `<!-- -->`, `/* */`, `--`, `;`) suppresses same-line findings or findings on the immediately following line; it can target a single rule (`bluntcode:ignore secrets.aws-access-key-id`) or act bare, and trailing free text after `reason:` is allowed for annotation. Parsing is fail-safe — a typo'd rule id matches nothing, keeping the finding visible rather than silently suppressed — and the JSON envelope carries parsed directives rather than raw line text so secrets never leak through their own ignore comments. External tools keep their own mechanisms (`# noqa`, `// biome-ignore`, `# nosemgrep`), and the directive never affects another analyzer's findings.
- **User documentation for the 0.3.x wave:** three new guides under docs/, cross-linked from the README's new Documentation section. `docs/ci.md` covers the headless CI contract — exit codes, the `--fail-on` grammar, baselines with the SARIF round-trip (including a PowerShell 5.1 UTF-16 redirection caveat), every output format including GitHub annotation behavior and caps, `--jobs`, `--incremental`, and a complete GitHub Actions workflow mirroring the repo's own ci.yml. `docs/ignoring-findings.md` explains when to use each of the three ignore mechanisms (inline directive, workspace suppressions with restore, external-tool pragmas) plus `.bluntcodeignore` pattern forms versus per-machine exclude rules. `docs/configuration.md` documents the LOCALAPPDATA data layout, reading `bluntcode config`, the SonarQube startup timeout variable, offline-mode semantics (including that the built-in analyzers are held back offline), and what each profile runs.
- **Broad language coverage for the built-in analyzers:** discovery now classifies forty-plus file types across code (Go, Java, Kotlin, C#, C/C++, Ruby, PHP, Rust, Swift, Scala, Objective-C, Vue, Svelte), web/data (CSS, SCSS, HTML, JSON, YAML, TOML, XML, SQL, GraphQL), shell (sh, PowerShell, batch), and config/credential files (Markdown, INI, properties, `.env` including `.env.local`-style variants, Dockerfile, PEM/key blobs). The secrets detector receives every classified language — its findings finally cover `.env` files, Dockerfiles, and YAML, the places credentials actually live — and the TODO tracker covers the code and config languages where comments exist, with documented exclusions (JSON has no comments; PEM/`.env` are secrets territory). External tools are untouched: ruff, Biome, and semgrep still receive exactly their own languages, so existing fingerprints and findings stay stable. `ScanRequest.Languages` now enumerates every classified language instead of the original hard-coded trio.
- **Incremental rescans:** `bluntcode scan --incremental` — and watch mode automatically, from its second scan onward — re-runs analyzers only on files that changed since the workspace's last completed scan. Selected files are content-hashed (SHA-256) at scan time and hashes are persisted per scan (migration 005), with reuse invalidated whenever the analyzer set, an analyzer version, the profile, or the Blunt Code version changes. Findings for unchanged files are copied into the new scan with their fingerprints intact, so suppression and the new/fixed/persistent comparison keep working, and a scan note records what happened (`incremental: reused findings for N unchanged file(s), ran analyzers on M file(s)`). An equivalence test pins the core invariant: an incremental scan over an unchanged workspace produces the same fingerprints and totals as a full scan. Any failure to read hashes silently degrades to a full scan.
- **Analyzer and rule filters with real pagination in the findings UI:** the scan report view now offers a rule `<select>` populated from the report's own data (scoped to the selected analyzer, with an "All rules" default and a removable chip) that filters server-side via the `rule=` param, and the findings table switched from the legacy limit/offset window to proper `page`/`page_size` paging at a fixed 50-row window — Previous/Next with boundary disables, a "Showing X–Y of Z / Page N of M" status announced politely, `has_next` treated as authoritative, and any filter or sort change resetting to page 1. The CSV export mirrors the active filters without being clipped to the visible page.
- **`bluntcode config`:** a read-only effective-configuration report for troubleshooting — version, every resolved path (data dir, database, tools, reports, logs, temp) with exists/missing markers, the `BLUNTCODE_SONAR_STARTUP_TIMEOUT` override in effect (with an invalid-value note matching the adapter's acceptance rules), persisted app settings when the database is readable (or a clear "app is running" note when it isn't — the command never takes the data-dir lock and never creates anything), and the installed version per managed tool. `--json` emits a stable fixed-key shape; unknown arguments are usage errors (exit 2).
- **SARIF export from the CLI:** `bluntcode scan --format sarif` writes the exact SARIF 2.1.0 document the API's report download serves, straight to stdout — byte-for-byte the same serialization (pinned by a test against the route's encoder invocation). This unlocks the CI baseline round-trip without a server (`bluntcode scan --format sarif > baseline.sarif`, then `--baseline baseline.sarif` on later runs) and feeds GitHub code-scanning uploads directly. In `--watch` mode each rescan emits one complete newline-separated SARIF document, mirroring `--format json`.
- **Dashboard overview cards:** the home page now leads with a global overview fed by `/api/v1/stats` — Workspaces, Scans (with completed/running split and a live pulse when scans are in flight), Findings with a severity mini-bar and counted legend (latest-completed-per-workspace semantics, so the number matches what the dashboard shows), Suppressions, and Tools readiness (omitted when unwired). Loads with the standard skeleton, degrades to a quiet inline retry on error without blocking the rest of the dashboard, and renders zeros on a fresh install.
- **GitHub Actions CI:** the repository now runs `.github/workflows/ci.yml` on pushes to main and pull requests — `go vet`, `go build`, the full Go test suite, the web test suite and build, then a self-scan dogfood gate: the freshly built exe scans `web/` with the quick profile under `--fail-on high+`, using a workspace-isolated `LOCALAPPDATA` so CI state never leaks, with the managed analyzer tools cached by manifest hash and the generated markdown report uploaded as an artifact when the gate trips.

### Changed

- **Dogfood self-scan cleanup:** pointing the broadened built-in analyzers at this repository's own source surfaced 305 findings (34 high) — all intentional (detector fixtures, prose mentions of the tracked markers, documentation examples). Fixture files and feature-documentation prose are now excluded via a committed `.bluntcodeignore`; the remaining self-referential lines carry inline `bluntcode:ignore` directives (including invisible HTML comments in the markdown docs). Self-scan reports 0 high findings (158 low-baseline), the CI gate (`--fail-on high+`) passes, and an incremental rescan of the unchanged workspace completes in 92 ms.

## [0.3.0] - 2026-08-24

### Added

- **Watch mode:** `bluntcode scan --watch` keeps the command alive — it scans once immediately, then polls the workspace every 2 seconds and rescans automatically once changes settle (a 1.5-second quiet window debounces save bursts; a change during a running scan coalesces into exactly one queued rescan). Each rescan prints a short `rescan: N file(s) changed` header on stderr, so `--format json` stdout stays pure newline-separated documents; scan failures and gate failures print per scan but never stop the loop, and Ctrl+C keeps its existing graceful/forced (exit 130) semantics. `--watch` composes with the gate, baseline, and jobs flags and is rejected with `--format github` (annotations make no sense in a loop).
- **Built-in TODO/FIXME comment tracker:** a new `todo` analyzer joins the built-in set (no tool to download; standard and deep profiles). It flags whole-word, case-sensitive `TODO`, `FIXME`, `HACK`, `XXX`, and `BUG` markers (`FIXME`/`BUG` at medium severity, the rest low, category maintainability) with the trailing comment text as the message — rune-safe truncation at 200 characters, control bytes scrubbed. Word-boundary and follower heuristics keep `TODOS`, `BUGFIX`, `TODO_LIST`, and lowercase prose from firing, and it shares the built-in hygiene guards (1 MiB/file read cap, binary skip, per-file and per-run finding caps with truncation notes).
- **Global stats endpoint:** `GET /api/v1/stats` gives dashboards a one-call overview — workspace count, scan totals split completed/running, a findings severity rollup computed with the dashboard's own semantics (latest completed scan per workspace, not an all-history sum), suppression count, managed-tool readiness, and an RFC3339 timestamp. It is two aggregate SQL queries with no N+1, severity counts are a fixed struct (never a map), and an empty database returns all zeros rather than nulls.
- **GitHub Actions annotations export:** `bluntcode scan --format github` emits the workflow-command protocol on stdout, so scans running inside GitHub Actions produce inline annotations on files and PRs. Severity maps to annotation level (critical/high → `error`, medium → `warning`, low/info → `notice`), escaping follows the actions/toolkit rules (percent-encoding for `,`/`:`/`%` and newlines in properties, control bytes scrubbed before encoding, forward-slash paths), and the stream respects GitHub's 10-annotations-per-type-per-step cap — overflowing types are truncated severity-first with a final notice carrying the full counts. Annotations go to stdout while gate/baseline summaries stay on stderr, so the format composes cleanly with `--fail-on` in CI.
- **`bluntcode doctor --fix`:** doctor can now repair the mechanical problems it finds instead of just reporting them: stale or missing semgrep local rules are re-extracted from the bundled pack (with version verification identical to the tools service's), interrupted-install leftovers are cleaned up (`.new` staging files, partial downloads, abandoned SonarQube scanner scratch dirs, stale `.previous` backups only when the final version exists), and missing data-directory subdirectories are recreated with correct permissions. Two new report-only checks list orphaned tool version directories (manual cleanup — deleting is unsafe without an install journal) and summarize applied repairs. Repairs are idempotent, and the fix pass acquires the same data-dir lock as the app — if Blunt Code is running, every repair is skipped with a loud notice instead of corrupting state. Plain `doctor` and `doctor --json` output is byte-identical to before; `--fix --json` adds per-check repair fields.
- **Richer findings filtering, sorting, and pagination on the API:** `GET /api/v1/scans/{id}/findings` gains `rule` (exact, case-insensitive), `path_prefix` (anchored, slash/case-normalized, LIKE-wildcard-safe), comma-list values for the existing `severity` and `status` params, an extended sort whitelist (`path|line|severity|rule|analyzer|status` with a `-` prefix for descending and severity sorted in domain order, not alphabetical), and `page`/`page_size` pagination (1..200) with `page`/`page_size`/`has_next` metadata. The findings.csv export accepts the same filters. With none of the new params, requests compile to the same SQL and return a byte-equivalent envelope to before — the existing UI contract is pinned by a regression test.
- **Built-in committed-secrets detector:** a new `secrets` analyzer joins ruff/biome/semgrep/sonarqube that runs entirely in-process — nothing to download, so it participates in every standard or deep scan (the quick profile stays ruff+biome). It detects AWS access key ids, GitHub/Slack/Google tokens, private-key blocks, JWTs, and credential-bearing connection URIs (severity high, category security), plus generic high-entropy assignments to `password`/`secret`/`token`/`api_key`-style keys (severity medium) with placeholder and entropy filtering to stay precise. Messages never echo the secret (first 4 characters plus length only). Hygiene guards: at most 1 MiB read per file, binary files skipped, 50 findings per file and 5,000 per scan with explicit truncation notes. It receives every language the discovery layer classifies today (Python, JS/TS family).
- **Interactive standalone HTML report:** the one-file HTML export now groups findings into collapsible per-file sections and adds a client-side filter toolbar — severity chips with live counts, an analyzer dropdown built from the runs in the report, a debounced search over rule/message/path, a "showing X of Y" counter, and clear-filters. The whole thing stays self-contained (≈4 KB inline vanilla JS, zero external resources, works offline), printing shows all findings with the filter UI hidden, output remains byte-stable for identical input, and every dynamic string is HTML-escaped by the Go renderer before embedding — hostile-corpus tests prove `<script>`/quote/control-byte payloads in finding text cannot execute.
- **Suppression management in the web UI:** the fingerprint-based suppression workflow (API routes shipped earlier) is now fully usable from the browser. Findings rows offer "Suppress…" behind an accessible dialog (optional reason with a 500-character limit and live counter, focus trap, Esc to close, helper copy explaining that suppression hides the finding from future scans, reports, and the CI gate), suppressed findings offer "Restore", and the status filter gained a "Suppressed" option. The workspace detail page gains a Suppressions panel listing every dismissal with its reason, date, and a Restore action — with skeleton loading, empty state, and quiet inline errors that never block the page. Thirteen new frontend tests (165 total, all passing).
- **Severity trends over scan history (API + UI):** `GET /api/v1/workspaces/{id}/trends?limit=N` (default 20, max 100, validated like the other limit params) returns the workspace's completed scans oldest→newest, each point carrying the persisted per-severity counts (critical…info), total, profile, state, and `finished_at` (falling back to `started_at`). The workspace detail page renders these as a dependency-free, hand-rolled SVG stacked bar chart — fixed severity stacking order, native tooltips per bar with date and per-severity counts, a screen-reader figure description plus summarizing `aria-label`, zero-finding scans kept visible as baseline markers, and colors derived from the existing severity tokens so light and dark themes both work. Loading uses the existing skeleton pattern, errors are quiet inline messages that never block the page, and the section stays hidden until the first completed scan exists.
- **Bounded analyzer parallelism (`--jobs`):** `bluntcode scan --jobs <N>` (positive integer; invalid values are usage errors, exit 2) runs at most N analyzer pipelines concurrently via a semaphore. Analyzers previously executed strictly sequentially in registry order; the default remains exactly that sequential model (event ordering, cancellation checkpoints, and panic handling preserved verbatim), while `--jobs 2` on a four-analyzer setup overlaps tool runtimes — meaningful because SonarQube's long compute-engine waits currently serialize behind ruff/biome/semgrep. Under a bound, queued analyzers abort promptly on scan cancellation, in-flight runs keep their per-analyzer timeout contexts, and a panicking worker fails the scan instead of crashing it; tests verify the concurrency cap, identical persisted runs/findings versus the default path, and cancellation while queued.
- **Fingerprint-based finding suppression ("ignore this finding forever"):** findings can be dismissed as acknowledged/wontfix by fingerprint, per workspace, via three new API routes — `POST /api/v1/workspaces/{id}/suppressions` (body `{"fingerprint","reason"}`; fingerprint is the finding's 64-character sha256 hex, reason optional up to 500 characters), `DELETE /api/v1/workspaces/{id}/suppressions/{fingerprint}` (404 when the fingerprint was never suppressed), and `GET /api/v1/workspaces/{id}/suppressions` for the UI. Suppressions are keyed by workspace + finding fingerprint (the same identity scans compare across runs) in a new `suppressed_findings` table and apply from the next scan — suppressing mid-scan is safe. Future scans still store matching findings, but they are excluded from the scan record's `total_findings` and severity counts, from every report and export (Markdown, HTML, SARIF, CSV, JSON — filtered at model-build time so all renderers inherit it), from the new/fixed/persistent comparison (a dismissed fingerprint is never falsely reported as fixed), and from the `--fail-on`/`--max-findings` CI gate. The findings list keeps suppressed rows visible with a new `suppressed` status (selectable via `?status=suppressed`), and removing a suppression restores normal counting on the next scan.
- **Per-project `.bluntcodeignore` file:** workspaces can commit a `.bluntcodeignore` at their root and every scan (CLI or web UI) plus the file-tree browser honors it — no re-entering excludes in the UI on each machine. The format is gitignore-inspired and deliberately small: one pattern per line, `#` comments and blank lines ignored, LF or CRLF accepted, backslashes normalized to `/`, capped at 1,000 patterns / 64 KiB, and `!` negation lines are skipped (counted for a log line). Patterns merge additively with the workspace's saved exclude rules using the exact same matcher (basename, `dir/**` prefix, `**/name` suffix, case-insensitive), the merged list is recorded in the scan snapshot's exclusions, and a broken or oversized ignore file logs-and-continues — it can never fail a scan.
- **JSON report export:** a machine-readable, versioned report document (`"schema": "bluntcode/scan-report"`, schemaVersion 1) joins Markdown/HTML/SARIF/CSV. It carries workspace and scan metadata (id, profile, state, timestamps), file counts (candidate/selected/skipped), severity totals, per-analyzer run summaries (state, findings, duration, error), the full findings array (every exported field including fingerprint and comparison-derived new/persistent status), analyzer metrics, and the new/fixed/persistent comparison. Output is byte-stable for identical input (findings sorted by path/line/rule, struct-based severity counts, lists never `null`), 2-space indented with LF endings, and scrubbed of control bytes like the other formats. Surfaces as `bluntcode scan --format json` (full document on stdout; the existing `--json` summary flag is unchanged) and as a `GET /api/v1/scans/{id}/findings.json` download that mirrors the findings.csv route.
- **React auto-domain for Biome:** React workspaces now get Biome's React domain rules without any setup. Detection runs at plan time: `react`/`react-dom` in the root (or `packages/*` / `apps/*`) package.json dependencies; failing that, an import scan of the first 50 selected `.jsx`/`.tsx` files for `react`/`react-dom`/`next`; failing that, `.jsx`/`.tsx` presence when no package.json exists at all. When detected (and the workspace does not ship its own `biome.json`/`biome.jsonc`), the adapter injects a config enabling `linter.domains.react: "recommended"` for the pinned Biome 2.5.6, written once to a content-hashed stable path. Non-React workspaces produce byte-identical command lines as before, and any config-write failure degrades to the previous config-less run. Verified end-to-end: `useHookAtTopLevel` and `useExhaustiveDependencies` now fire on React code that previously passed silently (this repo's own `web/` included).
- **Baseline diff mode for CI gates:** `bluntcode scan --baseline <scan-id-or-path>` accepts either a previous scan ID from the same workspace or a path to a SARIF 2.1.0 file and loads its finding fingerprints as the baseline. With gate flags active (`--fail-on`, `--max-findings`), only findings whose fingerprints are **not** in the baseline count toward the gate, so teams can adopt the CI gate without drowning in pre-existing debt; a one-line stderr summary reports how many known findings were excluded and how many are new. The SARIF export now embeds each finding's fingerprint as a `partialFingerprints` entry (`bluntcode/v1` key) and a new reader makes Blunt Code SARIF files round-trip as baselines; foreign SARIF logs without fingerprints still load via deterministic sorted-key fallbacks. Unknown scan IDs and unreadable or invalid SARIF paths are usage errors (exit 2) before the scan starts.
- **Expanded bundled semgrep rulepack (2 → 20 rules):** the local rulepack maintained beside the semgrep adapter now covers Python and JS/TS security: command injection (`subprocess` with `shell=True`, `os.system`, `child_process.exec` on dynamic input, `process.env` fed to exec), unsafe deserialization (`pickle.loads`, `yaml.load` without a safe loader), SQL built by f-string/format/`%`/concatenation/template literals, hardcoded secrets, weak hashes (MD5/SHA-1), disabled TLS verification (`verify=False`), Flask `debug=True`, unfiltered `tarfile.extractall`, dynamic `eval`/`exec`/`new Function`, React `dangerouslySetInnerHTML` with dynamic HTML, and `javascript:` URLs. Injection rules require non-literal involvement to stay precise, all rule ids are namespaced and stable (fingerprints depend on them), and tests validate the pack's schema, uniqueness, LF endings, and a minimum rule count so it cannot silently shrink. The tools installer now extracts this adapter-maintained pack as the single source of truth (rules version bumped to 2.0.0 so existing installations refresh).
- **Configurable, adaptive SonarQube startup wait:** the `BLUNTCODE_SONAR_STARTUP_TIMEOUT` environment variable (a Go duration like `45s` or `5m`; unparseable, zero, or negative values warn and fall back) now overrides the default 10-minute budget for waiting on the managed SonarQube server. The health poll starts immediately (a server that is already UP returns on the first check), polls every second, and logs progress on status transitions and every ~20 seconds with elapsed time, remaining budget, and the last observed status, so a cold boot no longer looks like a hang. Context cancellation aborts the wait promptly instead of burning the remaining budget.
- **CI severity gate for headless scans:** `bluntcode scan` gained `--fail-on <severities>` (comma-separated, case-insensitive, with `high+`-style "and above" shorthand) and `--max-findings <N>` flags that turn a completed scan into a build gate. When either flag is given, the scan exits 1 — with a one-line `fail:` explanation on stderr — if any unresolved finding sits at or above the fail-on threshold or the total exceeds the maximum; otherwise it exits 0. Gate counts exclude resolved (fixed) findings, scans that fail, cancel, or time out keep their existing exit codes (1, or 130 after Ctrl+C), and invalid gate values are usage errors (exit 2) before any scan starts. Without the flags the exit-code contract is unchanged.

### Fixed

- **Hardening batch from the 2026-08-24 QA review:** graceful scan shutdown on Ctrl+C (running analyzers are cancelled instead of being abandoned mid-write), event-bus history pruning so long-lived servers no longer grow per-scan history without bound, Biome source-position lookup capped at 2 MB files, ruff exit codes derived from merged findings instead of always reporting failure, a nil-scan-started guard in report writing, verified-download temp files cleaned up on checksum mismatch, and a fingerprint edge case for root-relative paths.
- **API validation and security headers:** workspace-rule patterns now reject directory traversal, absolute paths, and drive letters; duplicate workspace creation returns the existing workspace instead of a 500; CSV export surfaces write errors; scans list and previous-scan lookups order deterministically (`finished_at, id`) so pagination no longer shuffles; the API sends `X-Content-Type-Options`, `X-Frame-Options: DENY`, `Referrer-Policy`, and a `Content-Security-Policy`; the file-tree endpoint refuses symlinked directories that resolve outside the workspace; SARIF artifact URIs drop parent-traversal paths; user exclude patterns match case-insensitively and support the `**/name` basename form.
- **Per-language file routing for analyzers:** scan orchestration now hands every analyzer only the selected files whose language it actually supports (ruff receives `.py`/`.pyi`, Biome receives `.js`/`.jsx`/`.mjs`/`.cjs`/`.ts`/`.tsx`/`.mts`/`.cts`). Previously a mixed-language workspace passed the entire file list to every analyzer, which dogfooding on this repository exposed dramatically: ruff parsed a committed minified JavaScript bundle as Python and failed the scan after generating 8 MB of syntax-error JSON. The ruff and Biome adapters additionally filter defensively, so no caller can hand them files they cannot lint, and an empty post-filter selection skips the analyzer instead of invoking a bare `ruff check` that would scan its working directory.
- **SonarQube findings were silently dropped:** the compute-engine task id was parsed only from a debug-only `ceTaskUrl=` scanner line, so the normal INFO output matched nothing, the wait-for-processing step was skipped, and issues were fetched before the server had processed the report — every scan reported zero SonarQube findings. The parser now also reads the default scanner output (verified end-to-end: 440 findings on a 692-file project that previously showed 0). Related repairs: the managed-server startup window grew from 3 to 10 minutes because cold boots on consumer hardware legitimately exceed 3 minutes, the issues query now walks all result pages instead of silently capping at 500, and component paths are stripped of their `<project-key>:` prefix so reports show clean workspace-relative paths.
- **Ruff file batching for large workspaces:** scanning a 692-file Python project failed with `fork/exec ... The filename or extension is too long` because the ruff adapter passed every file in a single process invocation, overflowing Windows' 32,767-character command-line limit. Ruff now splits file arguments into batches (like Biome and semgrep always did) and merges the per-batch JSON outputs into one result.
- **Frontend lint debt cleared by dogfooding:** a self-scan surfaced 79 findings in non-test UI source, all fixed: explicit `type` on every action button (43), honest `useEffect`/`useCallback` dependency lists in the scan stream, theme, file-tree, and history hooks (7, including a restructured OS-theme listener and a page-reset trigger keyed to the newest scan), stable React list keys that no longer derive from array indices (skeleton placeholders, file-rule rows, scan event stream), and accessibility repairs (labelled SVG toast icons, a semantic list for language badges, a real `fieldset` for severity filters, list-based filter chips, `aria-hidden` removed from the focusable `/` search hint, non-null assertions replaced with real guards in App routing and the workspace detail view).

## [0.2.1] - 2026-08-22

_Not tagged or released; these changes first shipped in 0.3.0._

A batch of 10 QA loops: fuzzing, hostile-payload round-trips, a live-browser
audit, a security pass, lifecycle/concurrency stress tests, and scale
benchmarks. Every fix below ships with a regression test.

### Security

- **CSV formula injection (High):** findings text is untrusted (it derives from scanned code). Cells starting with `=`, `+`, `-`, `@`, tab, or CR are now prefixed with `'` in `findings.csv`, neutralizing spreadsheet formula execution on export-open.
- **SARIF control-byte leak:** DEL (0x7f) was written raw and terminal escape sequences could smuggle into rule ids, messages, and help URIs; all analyzer-derived SARIF strings now pass the same control scrubber as the other formats.
- **Markdown and terminal hardening:** C0/DEL control characters are stripped from report tables and from CLI stdout/stderr output (ANSI poisoning, forged log lines).

### Fixed

- Eight list endpoints returned `null` instead of `[]` when empty (scans, findings, rules, path-overrides, fixed, report findings/metrics/warnings) — fixed at the repository source.
- Frontend crashes on hostile data: invalid date strings crashed every date-rendering page (RangeError); dashboard summaries rendered `NaN`; findings pagination showed "0–NaN of undefined"; `null` tool/tree/rules bodies threw; report payloads without a `scan` object crashed the report view.
- Scan lifecycle: an analyzer panic killed the whole app instead of failing the scan; a database failure during completion left the workspace permanently 409-locked; cancelling during the final analyzer reported `completed` instead of `cancelled`; orphaned Windows process trees could hang a scan forever (now killed with `taskkill /T` plus a wait deadline); concurrent tool installs raced on file locks; cancelling one scan killed the shared SonarQube server out from under another.
- CLI: flags now parse in any position relative to the path argument; the second Ctrl+C always exits with cleanup; NTFS junction and case-variant paths no longer create duplicate workspace rows (fixed at the normalization root for both the CLI and the API); the instance-lock failure path no longer leaks the log-file handle.
- Live-browser audit: wide tables no longer pan the whole page sideways on mobile; the skip-to-content link now actually moves focus; four color tokens were below WCAG AA contrast and were adjusted in both themes.

### Performance

- New `findings(scan_id, fingerprint)` index: the findings page at 50k findings went from 215ms to 2ms; the CSV export of 52k rows went from an effective hang to 868ms; the fixed-findings listing at 20k rows went from 9.1s to 125ms.
- Workspace lists no longer run a full-history query per workspace (51 queries → 2 at 50 workspaces).
- Frontend: `Intl.DateTimeFormat` instances hoisted to module level (~45× faster date rendering); hostile finding messages and long paths are line-clamped instead of stretching the table.

## [0.2.0] - 2026-08-22

_Not tagged or released; these changes first shipped in 0.3.0._

A batch of 25 improvement loops focused on automation, exports, and UI polish.

### Added

- **Headless CLI scans:** `bluntcode scan <path>` runs one full scan without the browser or server, with `--profile quick|standard|deep`, `--json` (machine-readable summary for CI), `--timeout`, and `--quiet` flags. Progress streams to stderr and the summary prints to stdout. Exit codes are CI-friendly: `0` when the scan completes (warnings included), `1` when it fails, is cancelled, or times out, `2` for usage errors, and `130` after Ctrl+C.
- **SARIF export:** `GET /api/v1/scans/{id}/report.sarif` serves a SARIF 2.1.0 log with deduplicated rules, severity-to-level mapping, and workspace-relative artifact locations — compatible with VS Code SARIF viewers and GitHub code scanning.
- **HTML report export:** `GET /api/v1/scans/{id}/report.html` serves a standalone, self-contained HTML document (summary strip, analyzer and findings tables, print styles, no external assets).
- **CSV export:** `GET /api/v1/scans/{id}/findings.csv` exports findings honoring the current filters (category, path, query, severity, status), with a UTF-8 BOM so Excel renders it correctly.
- **Global scans feed:** `GET /api/v1/scans` returns recent scans across all workspaces plus a dashboard summary (per-workspace severity totals from each workspace's latest completed scan, scan counts, and active scan count).
- **Fixed-findings listing:** `GET /api/v1/scans/{id}/fixed` lists findings fixed since the previous completed scan, coverage-aware (only analyzers that succeeded in both scans are compared).
- **Open-folder endpoint:** `POST /api/v1/system/open-folder` opens Blunt Code's own `data`/`reports`/`logs`/`tools` folders in Windows Explorer. The request carries a fixed enum — never a caller-supplied path — and the server launches `explorer.exe` directly with no shell.
- **Dark mode:** theme toggle with OS-preference sync, explicit choice locking, and a no-flash bootstrap script (persisted in `localStorage` under `bluntcode-theme`).
- **Home dashboard:** activity summary cards (active scans, critical+high findings, totals, weekly scans), a recent-scans feed with state/profile/severity dots, and a quick-scan action.
- **Report visualizations:** stacked severity distribution bar with legend and per-analyzer severity mini-bars sorted by count; print styles hide app chrome, keep severity colors, and pin the light palette when printing from dark mode.
- **"What changed" panel:** lists findings fixed since the previous scan (top 10 with severity, rule, and location) once a scan reaches a terminal state.
- **Export menu:** Markdown / HTML / SARIF / CSV from the report view, with CSV honoring the active filters and sort.
- **Scan history upgrades:** per-scan severity mini-bars with tooltip breakdown, profile badges, warning/danger hints on the newest row, and per-scan Markdown export.
- **Keyboard shortcuts:** `g` then `h`/`w`/`t`/`s` navigation sequences, `n` for add workspace, `/` to focus search, `?` for a help dialog; suppressed while typing or when a dialog is open.
- **File tree search:** recursive search across loaded folders with auto-expansion, match counts, substring highlighting, per-node loading spinners, retryable load failures, and `/` to focus.
- **Toast notifications:** stacked toasts (bottom-right, max 4, auto-dismiss with pause on hover/focus, error codes as badges) replacing the single-slot notice banner.
- **Loading skeletons:** layout-aware table/cards/lines skeletons with screen-reader labels, plus Installing/Repairing/Updating busy feedback on tool rows.
- **Empty states & all-clear:** icon medallions on every empty state and a celebratory all-clear panel for completed zero-finding scans.
- **UI robustness & accessibility:** error boundary with crash details and route-keyed recovery, a real 404 page, About page in nav, skip-to-content link, dialog focus traps with `aria-modal` and backdrop close, relative timestamps with absolute tooltips, copy finding/location to clipboard, arrow-key row navigation, and `scope=col` table headers.
- **Settings:** buttons to open Blunt Code's data, reports, logs, and tools folders in Explorer.

### Changed

- **Deeper deep profile:** the deep scan profile now runs Ruff with an extended rule selection (`--select=E,W,F,B,SIM,C4,RET,ARG,PLR`), covering style, bugbear, simplification, comprehension, return, argument, and refactor rules. Quick and standard profiles are unchanged. Diagnostic logs now record the executed analyzer command line.
- **Shared findings filter pipeline:** the JSON and CSV findings endpoints are served by one query builder, so filters behave identically across both.
- **Frontend modularized:** the `App.tsx` monolith was split into `pages/`, `components/`, `hooks/`, and `lib/` modules; the web test suite grew from 16 to 124 cases.
- **Findings table:** columns (severity, file, tool, status) are now sortable server-side with `aria-sort`, severity pills are clickable filters, text filters debounce (300 ms) with removable filter chips.

### Fixed

- Unknown URLs now render a friendly 404 page instead of silently showing Home.
- Printing a report from dark mode no longer produces a dark-themed printout; the light palette is pinned for print.
- Theme no longer flashes on load: an inline bootstrap script applies the stored theme before first paint.
