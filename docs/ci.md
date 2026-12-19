# CI guide

`bluntcode scan` runs one full scan headlessly — no browser, no server — so
the same analyzer pipeline the desktop app uses can gate a build. Progress
streams to stderr, the summary (or report document) goes to stdout, and the
exit code reflects the scan outcome.

The desktop app stays Windows-only. CI can use the Windows zip on
`windows-latest` or the Linux amd64 tarball on `ubuntu-latest`. Linux data
resolves under `$XDG_DATA_HOME/bluntcode` (or `~/.local/share/bluntcode` when
XDG is unset); Windows data resolves under `%LOCALAPPDATA%\BluntCode`. Managed
analyzer coverage differs by platform — see the platform matrix in
[analyzers.md](analyzers.md) — and a tool without a platform entry degrades
the scan honestly instead of passing silently.

## Exit codes

| Code | Meaning |
| :--- | :--- |
| `0` | Scan completed with full analyzer coverage and every gate passed |
| `1` | A `--fail-on`/`--max-findings` gate tripped on an otherwise-complete scan |
| `2` | Usage error: bad flags, an invalid `--fail-on`/`--max-findings`/`--jobs` value, a bad path argument, or an unknown `--baseline` (reported before any scan starts) |
| `3` | Operational failure or incomplete coverage: the scan failed, timed out, was interrupted, or ended `completed_with_warnings` (some analyzers failed or ran degraded). Zero findings from an incomplete scan are never a pass. |
| `4` | The scan was cancelled (single Ctrl+C) |
| `130` | Stopped with a double Ctrl+C |

When the CLI attaches to a scan already running in the app instead of starting
it, Ctrl+C detaches the client with exit `130` and leaves that scan running;
a timeout while attached also detaches the client with exit `3` rather than
cancelling a scan it does not own. Scans the CLI started itself keep the
cancellation behavior in the table above.

Incompleteness takes precedence over the gate: gates are only evaluated on a
clean, complete scan, so a build never goes green because an analyzer died
and the findings it would have reported are missing.

With `--watch`, the gate never exits the process: gate failures print per
scan on stderr and the loop keeps watching. Only Ctrl+C (exit 130) stops it.

The data directory is single-instance locked, exactly like the app. A CI step
that runs while another Blunt Code process holds the lock exits 3 with a
clear message; redirect `LOCALAPPDATA` on Windows or `XDG_DATA_HOME` on Linux
(see the workflows below) to isolate CI state completely.

## The gate: `--fail-on` and `--max-findings`

```powershell
# Fail when any unresolved finding is high or critical
.\bluntcode.exe scan "C:\Projects\my-app" --fail-on high+

# Fail when the scan reports more than 50 unresolved findings in total
.\bluntcode.exe scan "C:\Projects\my-app" --max-findings 50

# Both, with a quiet compact JSON summary
.\bluntcode.exe scan "C:\Projects\my-app" --fail-on high+ --max-findings 50 --json --quiet
```

`--fail-on` accepts a comma-separated list of severities: `critical`, `high`,
`medium`, `low`, `info` (case-insensitive, surrounding spaces ignored). A
trailing `+` means "this severity and above", so `high+` is critical and
high. The forms compose:

```text
high+              critical and high
high+,low          critical, high, and low
critical,high      exactly those two severities
```

An invalid value (unknown severity, empty set) is a usage error and exits 2
before any analyzer runs. When the gate trips, the scan exits 1 with a
one-line `fail:` explanation on stderr, for example
`fail: 12 finding(s) at or above high (gate: --fail-on high+)`.

The gate counts only unresolved findings: resolved (fixed) findings and
fingerprint-suppressed findings are excluded, and with `--baseline` only
findings whose fingerprints are new since the baseline count.

## Gate only what changed: `--diff BASE`

`--diff BASE` scans the merge-base diff between `BASE` and the checkout being
tested instead of the whole repository. By default the head is the current
worktree, so local and pre-push CI can include uncommitted edits:

```powershell
.\bluntcode.exe scan . --diff origin/main --fail-on high+
```

Pass `--head REF` to scan a committed head instead. `--head worktree` selects
the worktree explicitly; `--head index` is rejected because the ephemeral
index has no durable source preview. Diff scans use merge-base resolution by
default, materialize both sides outside the live tree, and leave normal
full-scan history untouched.

Diff results are tiered rather than mixed into one undifferentiated count:

- **Introduced** findings first appear on changed head lines.
- **Related** findings already existed nearby but are adjacent to the change.
- **Existing** findings are outside the change.
- **Fixed** findings existed at the base and are gone at the head.
- **Not evaluated** base findings cannot be decided because coverage was
  incomplete or the file changed outside the compared lines.

Only unresolved Introduced findings participate in `--fail-on` and
`--max-findings`. Related findings can produce the diff verdict `warn`, but
they do not trip the blocking gate. Suppressing a fingerprint affects only
Existing rows in diff scans: suppressed Introduced rows still count because
they are new risk introduced by the change. The usual exit contract is
preserved: `0` pass/warn, `1` blocking Introduced findings, `2` invalid
usage, and `3` incomplete coverage or an operational failure. An incomplete
diff verdict therefore never reports success merely because no blocking
finding was found.

When the desktop app already holds the single-instance data lock, the same
command is proxied through its loopback API with the same exit-code mapping.
The API equivalent is:

```http
POST /api/v1/workspaces/{workspace}/diff-scans
{"base":"origin/main","merge_base":true,"profile":"standard","fail_on":"high+"}
```

Diff scan detail exposes `diff_verdict`, `diff_summary`, `base_scan_id`,
`head_sha`, and `base_sha`. `GET /api/v1/scans/{head-scan}/diff-summary`
returns the compact decision/counts/coverage object, while
`GET /api/v1/scans/{head-scan}/findings?diff_class=fixed` reaches Fixed and
NotEvaluated rows stored on the paired base scan through the public head scan
ID. JSON, JSONL, CSV, SARIF, and Markdown exports include the diff class; the
diff Markdown report is generated on demand and groups Introduced, Related,
Fixed, Existing, and NotEvaluated findings separately. Source preview reads
the pinned base/head commit for committed scans, uses the fixed base row as a
fallback, and reports index or unavailable PR content as unavailable instead
of reading arbitrary paths.

## Linux package CI templates

The Linux release artifact is `BluntCode-X.Y.Z-linux-amd64.tar.gz`, with a
`.sha256` sidecar and a `.sha256.sig` sidecar when the checksum is signed.
The package contains a static linux/amd64 `bluntcode` executable plus the
README, license, and third-party notices; it does not need Go, Node, Python,
or another system runtime. Replace `X.Y.Z` with the release version, verify
the checksum before extracting, and set `XDG_DATA_HOME` to a workspace-local
directory so the scan database and managed tools stay disposable.

Choose a [release](https://github.com/sanketpatel32/Blunt-code/releases)
that includes the Linux AMD64 archive and its matching checksum, such as
[v0.54.0](https://github.com/sanketpatel32/Blunt-code/releases/tag/v0.54.0).
Use the numeric version without the leading `v` in `BC_VERSION`.

### GitHub Actions pull-request diff gate

```yaml
name: Blunt Code diff gate

on:
  pull_request:

permissions:
  contents: read

jobs:
  scan:
    runs-on: ubuntu-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v4
        with:
          fetch-depth: 0

      - name: Install Blunt Code
        shell: bash
        env:
          BC_VERSION: "X.Y.Z"
        run: |
          set -euo pipefail
          asset="BluntCode-${BC_VERSION}-linux-amd64.tar.gz"
          base="https://github.com/sanketpatel32/Blunt-code/releases/download/v${BC_VERSION}"
          curl -fsSLO "$base/$asset"
          curl -fsSLO "$base/$asset.sha256"
          sha256sum -c "$asset.sha256"
          tar -xzf "$asset"
          echo "BLUNT_BIN=$PWD/${asset%.tar.gz}/bluntcode" >> "$GITHUB_ENV"

      - name: Scan the pull request diff
        shell: bash
        env:
          XDG_DATA_HOME: ${{ github.workspace }}/.blunt-ci-data
        run: |
          "$BLUNT_BIN" scan . --diff "${{ github.event.pull_request.base.sha }}" --head "$GITHUB_SHA" --profile standard --fail-on high+ --quiet
```

`fetch-depth: 0` keeps the base commit and merge ancestry available. The scan
uses the pinned merge commit GitHub checks out for the pull request. Add
`--format github` if inline annotations are wanted.

### Bitbucket Pipelines pull-request diff gate

`bitbucket-pipelines.yml`:

```yaml
image: debian:bookworm-slim

pipelines:
  pull-requests:
    '**':
      - step:
          name: Blunt Code diff gate
          clone:
            depth: full
          script:
            - apt-get update -qq
            - apt-get install -y -qq ca-certificates curl git coreutils gzip tar
            - |
              set -e
              BC_VERSION="X.Y.Z"
              asset="BluntCode-${BC_VERSION}-linux-amd64.tar.gz"
              base="https://github.com/sanketpatel32/Blunt-code/releases/download/v${BC_VERSION}"
              curl -fsSLO "$base/$asset"
              curl -fsSLO "$base/$asset.sha256"
              sha256sum -c "$asset.sha256"
              tar -xzf "$asset"
              XDG_DATA_HOME="$BITBUCKET_CLONE_DIR/.blunt-ci-data" "./${asset%.tar.gz}/bluntcode" scan . --diff "$BITBUCKET_PR_DESTINATION_COMMIT" --profile standard --fail-on high+ --quiet
```

Bitbucket's `pull-requests` trigger merges the destination branch into the
checkout before the step runs, so omitting `--head` scans that checkout as the
head. `BITBUCKET_PR_DESTINATION_COMMIT` pins the destination tip the pipeline
reported; `clone: depth: full` keeps that commit and the merge ancestry
available because Bitbucket's default clone is shallow. Atlassian does not
trigger pull-request pipelines for pull requests from forked repositories.

## Baselines: adopt the gate without drowning in old debt

`--baseline` takes either the ID of a previous scan of the same workspace or
the path of a SARIF 2.1.0 file:

```powershell
# Reference a previous scan by ID
.\bluntcode.exe scan "C:\Projects\my-app" --fail-on high+ --baseline 0192f0c1-...

# Reference an exported SARIF file (committable, machine-independent)
.\bluntcode.exe scan "C:\Projects\my-app" --fail-on high+ --baseline .\baseline.sarif
```

The usual workflow is the SARIF round-trip, because it needs no database and
survives across machines:

```powershell
# 1. Capture today's findings as the accepted baseline
.\bluntcode.exe scan "C:\Projects\my-app" --format sarif > baseline.sarif

# 2. Commit baseline.sarif, then gate only on new findings
.\bluntcode.exe scan "C:\Projects\my-app" --fail-on high+ --baseline .\baseline.sarif
```

Every scan in baseline mode prints a one-line stderr summary —
`baseline: N known finding(s) excluded from gate, M new finding(s)` — even
without gate flags. Refresh the committed file whenever the team decides to
accept the new level of findings.

Redirection encoding note: the SARIF reader expects UTF-8. Plain `>` works in
PowerShell 7+ and in bash (`./bluntcode.exe scan . --format sarif >
baseline.sarif`). Windows PowerShell 5.1 writes UTF-16 with `>`, which will
not load — redirect through cmd instead:

```powershell
cmd /c ".\bluntcode.exe scan C:\Projects\my-app --format sarif > baseline.sarif"
```

Blunt Code's own SARIF embeds each finding's fingerprint, so its exports
round-trip exactly. Foreign SARIF logs also load as baselines when their
results carry fingerprints; results without any fingerprint are skipped
because they cannot be matched. An unknown scan ID, or an unreadable or
invalid SARIF path, is a usage error (exit 2) before the scan starts — and a
baseline scan ID from a different workspace is rejected the same way.

## Output formats

`--format` selects what lands on stdout; progress and gate/baseline
summaries always stay on stderr, so every format composes with the gate
flags.

| Format | What it prints |
| :--- | :--- |
| `text` (default) | The human summary: severity counts, new/fixed/persistent versus the previous scan, the most serious findings, per-analyzer results, report path |
| `json` | The full versioned JSON report document (`bluntcode/scan-report`, schema version 1) — the same bytes `GET /api/v1/scans/{id}/findings.json` serves |
| `sarif` | The SARIF 2.1.0 log — byte-for-byte the serialization `GET /api/v1/scans/{id}/report.sarif` serves; feeds GitHub code scanning and the baseline round-trip |
| `csv` | The findings spreadsheet — UTF-8 BOM, same columns and formula-neutralization as `GET /api/v1/scans/{id}/findings.csv` |
| markdown | The full rendered Markdown report (the same bytes the workspace reports folder receives) |
| jsonl | Newline-delimited JSON findings — one object per line in export order, ready for log pipelines and jq |
| github | GitHub Actions workflow-command annotations (see below) |

`--json` (without `--format`) is a different, compact machine summary and
cannot be combined with `--format json`, `github`, or `sarif`.

**Writing documents to files:** `--output FILE` redirects any document format
(`json`, `github`, `sarif`, `csv`) to a file while progress stays on stderr,
and `--save-baseline FILE` writes the SARIF baseline after any completed scan —
`--save-baseline baseline.sarif` is exactly `--format sarif > baseline.sarif`
without the shell redirect.

**Scoped gates:** `--gate-analyzer semgrep,secrets` and/or
`--gate-category security` count only matching findings toward
`--fail-on`/`--max-findings`. The scope is reported on stderr together with
the gate result so a tripped build explains what it counted.

In `--watch` mode, the `json` and `sarif` formats emit one complete,
newline-separated document per rescan; `--format github` is rejected in
watch mode because annotations make no sense in a loop.

### `--format github`: inline PR annotations

Inside a GitHub Actions step, workflow commands on stdout become inline
annotations on files and pull requests. Severity maps to annotation level:
critical and high become `error`, medium `warning`, low and info `notice`.
GitHub's runner displays at most 10 annotations of each type per step, so
the format truncates overflowing types severity-first and closes with one
`notice` carrying the full counts.

```yaml
- name: Scan with PR annotations and a gate
  shell: pwsh
  run: .\bin\bluntcode.exe scan src --profile standard --format github --fail-on high+
```

## `--jobs`: bounded analyzer parallelism

`--jobs N` (positive integer; anything else is a usage error, exit 2) runs at
most N analyzer pipelines concurrently. The default stays fully sequential;
`--jobs 2` overlaps tool runtimes, which helps most when SonarQube's long
compute-engine waits serialize behind the other analyzers.

## `--incremental`: rescan only what changed

`--incremental` re-runs analyzers only on files that changed since the
workspace's last completed scan (content-hashed with SHA-256 at scan time)
and copies findings for unchanged files into the new scan with their
fingerprints intact, so suppression and the new/fixed/persistent comparison
keep working. Reuse is invalidated automatically whenever the analyzer set,
an analyzer version, the profile, or the Blunt Code version changes, and any
failure to read hashes silently degrades to a full scan. A scan note records
what happened: `incremental: reused findings for N unchanged file(s), ran
analyzers on M file(s)`.

```powershell
.\bluntcode.exe scan "C:\Projects\my-app" --incremental --fail-on high+
```

`--watch` turns incremental on by itself from its second scan onward, so the
flag matters for one-shot CI runs over a warm workspace.

## A complete GitHub Actions workflow

A complete, ready-to-use pipeline: build from source, cache the managed
tools, isolate CI state by redirecting `LOCALAPPDATA` to a workspace-local
directory, scan with a gate, and upload the generated Markdown report when
the gate trips.

```yaml
name: CI

on:
  push:
    branches: [main]
  pull_request:

permissions:
  contents: read

jobs:
  scan:
    name: Blunt Code scan (Windows)
    runs-on: windows-latest
    timeout-minutes: 20
    steps:
      - uses: actions/checkout@v6

      - uses: actions/setup-go@v6
        with:
          go-version-file: go.mod
          cache: true
          cache-dependency-path: go.sum

      - name: Build scanner executable
        shell: pwsh
        run: go build -o bin/bluntcode.exe ./cmd/bluntcode

      # Missing managed tools download into <LOCALAPPDATA>\BluntCode\tools on
      # first use; cache that directory keyed on the pinned tool versions so
      # later runs skip the download.
      - name: Cache managed analyzer tools
        uses: actions/cache@v5
        with:
          path: .blunt-ci-appdata/BluntCode/tools
          key: blunt-managed-tools-${{ runner.os }}-${{ hashFiles('internal/tools/manifest.json') }}

      # Redirecting LOCALAPPDATA keeps the scan's database, logs, and tools in
      # a throwaway workspace-local directory: CI state never leaks into a
      # real profile and never collides with another step.
      - name: Scan with a severity gate
        shell: pwsh
        env:
          LOCALAPPDATA: '${{ github.workspace }}\.blunt-ci-appdata'
        run: .\bin\bluntcode.exe scan src --profile quick --fail-on high+ --quiet

      # Every scan writes one Markdown report to
      # <LOCALAPPDATA>\BluntCode\reports\blunt-code-<workspace>-<timestamp>.md.
      # !cancelled() keeps the upload when the gate trips — exactly when
      # someone needs the report.
      - name: Upload scan report
        if: ${{ !cancelled() }}
        uses: actions/upload-artifact@v6
        with:
          name: blunt-code-scan-report
          path: .blunt-ci-appdata/BluntCode/reports/blunt-code-*.md
          retention-days: 7
          if-no-files-found: error
```

To gate on new findings only, add the baseline round-trip before the scan
step, commit `baseline.sarif` at the repository root, and pass
`--baseline baseline.sarif`. To emit PR annotations, add `--format github`
to the scan step. To upload a SARIF for GitHub code scanning instead, run a
second step capturing stdout and feed it to `github/codeql-action/upload-sarif`.

Related pages: [ignoring-findings.md](ignoring-findings.md) for suppression
and ignore files, [configuration.md](configuration.md) for data layout,
profiles, and environment variables.
