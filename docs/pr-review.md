# Pull request review

Blunt Code can scan an open pull request on **github.com** or **bitbucket.org**
and report only what the change introduced. The PR is fetched into Blunt Code's
own git store, never into your checkout. Its code is treated as untrusted, and
the results are split into tiers so old debt doesn't drown out new risk. You can
then preview and post one summary comment.

The same diff engine powers the local git hooks described in
[Git hooks](#git-hooks). For CI pipelines that scan a checkout, see
[ci.md](ci.md#gate-only-what-changed---diff-base). For what leaves your machine,
see [privacy.md](privacy.md#pull-request-review).

## Requirements

- The workspace must be a git repository whose `origin` remote points at
  `github.com/<owner>/<repo>` or `bitbucket.org/<workspace>/<repo>` (HTTPS,
  SSH or scp form). GitHub Enterprise, Bitbucket Server/Data Center, GitLab
  and other hosts are not supported. Without a supported `origin`, the
  **Pull requests** tab is hidden and `bluntcode pr` refuses the workspace.
- `git` on `PATH`.
- Network access. Offline mode refuses every PR command before any forge call.

## Setup: tokens

Public repositories work without a token (GitHub allows 60 anonymous requests
per hour). Private repositories, the summary comment, and the **Mine** and
**Review requested** filters need a credential.

| Host | Credential | Read PRs and code | Summary comment | Mine / Review filters |
| :--- | :--- | :--- | :--- | :--- |
| GitHub.com | Fine-grained PAT limited to selected repos | Contents: Read, Pull requests: Read | Pull requests: Read and write | Yes |
| GitHub.com | Already signed in to `gh` or Git Credential Manager | Used automatically | If the token allows it | Yes |
| Bitbucket Cloud | Atlassian API token with scopes (email + token) | `read:repository:bitbucket`, `read:pullrequest:bitbucket` | `read:pullrequest:bitbucket` | Add `read:user:bitbucket` |
| Bitbucket Cloud | Repository or workspace access token | Repositories: Read, Pull requests: Read | Pull requests: Write | Not available (no user identity) |

The two Bitbucket rows genuinely differ: Atlassian documents commenting under
the user API token's `read:pullrequest:bitbucket` scope, but assigns it to
**Pull requests: Write** for repository and workspace access tokens. The scopes
come from the hosts' documentation and have not been checked
against the live APIs. A host that refuses the write returns
`COMMENT_PERMISSION_DENIED`; widen the token and retry. Bitbucket app passwords
reached end of life on 2026-07-28 and are not supported.

Add a token from the CLI. Tokens are read from stdin only, never from arguments:

```powershell
$env:GH_PAT | bluntcode auth login github
$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com   # Atlassian API token
$env:BB_ACCESS_TOKEN | bluntcode auth login bitbucket                    # repository/workspace access token
bluntcode auth status
```

Or in the app: **Settings → Integrations → Add**. The card shows the credential
source, identity and repository access, and never displays the token.

Credentials are resolved in this order, and the first one found is used for
both REST calls and git fetches:

1. Environment: `GH_TOKEN`, then `GITHUB_TOKEN`; for Bitbucket,
   `BITBUCKET_EMAIL` + `BITBUCKET_API_TOKEN`, or `BITBUCKET_ACCESS_TOKEN`.
2. Blunt Code's encrypted vault (Windows only; skipped elsewhere).
3. `gh auth token` (GitHub only).
4. Git Credential Manager (`git credential fill`). For Bitbucket, a GCM
   credential is used only after it passes a read-only check against the
   linked repository.
5. Anonymous.

See [CLI.md](CLI.md#12-forge-authentication-bluntcode-auth) for `auth status`
and `auth logout`.

## Scanning a pull request

In the app, open a workspace and choose **Pull requests**. The table lists open
PRs with their latest verdict. Choose **Scan**, or paste a PR number or URL into
the box. The filters **Mine** and **Review requested** appear only when the
credential exposes a user identity.

From the CLI:

```powershell
bluntcode pr list                      # open PRs of this repo's origin
bluntcode pr list --review             # PRs that request your review
bluntcode pr scan 123                  # scan PR 123
bluntcode pr scan https://bitbucket.org/acme/api/pull-requests/45 --profile deep
bluntcode pr scan 123 --fail-on critical --format json
```

When the app is open, both commands go through its API, so the scan appears in
the app too. `pr scan` exits like `scan`:

| Code | Meaning |
| :--- | :--- |
| `0` | Verdict `pass` or `warn` |
| `1` | Verdict `block`: Introduced findings met the blocking rule |
| `2` | Usage error, including the refused `pentest` profile |
| `3` | Verdict `incomplete`, an operational failure, offline mode, or a credential problem |
| `4` | Cancelled |

### What happens during a scan

1. Blunt Code asks the host for the PR: branches and head commit.
2. It fetches the PR head and the live base branch into its own bare
   repository at `<data>/git/<host>/<owner>/<repo>.git` (on Windows,
   `%LOCALAPPDATA%\BluntCode\git\...`). Your checkout gains no refs or
   objects. The fetch runs with an isolated git configuration: your global and
   system git config, hooks, URL rewrites, credential helpers, redirects,
   submodules and non-HTTPS protocols have no effect, and TLS is always
   verified. On Windows, only the system `http.sslBackend` and
   `http.sslCAInfo` settings are kept, because Git for Windows needs them for
   HTTPS. Standard proxy variables (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`)
   are honored.
3. It checks that the fetched head matches what the API reported, computes the
   merge-base against the base tip it just fetched, and lists the changed files.
4. It writes the changed files from both sides into a temporary folder (no
   checkout, no git filters) and runs the profile's analyzers on each side.
5. It classifies every finding into a tier, stores the result, and removes the
   temporary folder. The fetched refs stay in the store for the source preview
   and are deleted when the scan is pruned or deleted.

### Profile and blocking rule

The configuration comes from the **base** commit, never from the PR's head, so
a PR cannot loosen its own gate. Precedence, highest first:

- Profile: `--profile` or the app's profile choice, then `pr.profile`, then
  `profile` in the base commit's `.bluntcode.yml`, then the workspace default,
  then `standard`.
- Blocking rule: `--fail-on`, then `pr.block_on`, then `gate.fail_on`, then
  `high+`.

```yaml
# .bluntcode.yml at the merge-base commit
version: 1
pr:
  profile: standard
  block_on: high+
```

`quick` has no secret detection, so prefer `standard` or `deep`. Dependency CVEs
are checked only on `deep`; otherwise the report says "Dependency CVEs not
checked" and offers **Rescan with deep**. `pentest` is refused for PR scans.

## What a PR scan covers

| Coverage | Rule |
| :--- | :--- |
| Inputs | Changed files on both sides. On `deep`, also the unchanged dependency inputs next to changed manifests |
| Analyzers | The profile's analyzers minus `license-scan`, `sonarqube` and `dast-probe`, and minus `container-trivy` because PR scans run untrusted (Trivy can't disable remote Terraform module downloads, so IaC is not checked rather than partially checked). The static `pentest` analyzer stays on |
| Dependency CVEs | `deep` only (OSV downloads advisory databases); otherwise "not checked" |
| Repo-controlled behavior | Head-side control files (analyzer configs, ignore files) are left out. Inline suppressions are disabled where the tool allows it, or reported as `inline-suppression-added` where it doesn't. Ignore rules and config come from the base commit |

Only changed files are scanned. A problem that needs unchanged files for
context (for example, a call into an unchanged vulnerable helper) can be
missed.

## Tiers and verdict

| Tier | Meaning |
| :--- | :--- |
| **Introduced** | New on a changed line, in an added file, or a file-level finding in a changed file or dependency input |
| **Related** | New, but not on a changed line of a changed file |
| **Existing** | Also present at the base. Hidden unless you turn on **Show existing** |
| **Fixed** | Present at the base and gone at the head — either the file was deleted, or the same analyzer evaluated it at the head and no longer reports it |
| **Not evaluated** | Present at the base, but the head side couldn't confirm it was fixed |

The verdict is the first row that applies:

| Verdict | When |
| :--- | :--- |
| **Incomplete** | An analyzer applicable to either side failed, ran degraded or didn't run, or a changed file was skipped. Never read this as a pass |
| **Block** | The blocking rule trips on unsuppressed Introduced findings |
| **Warn** | Introduced or Related findings remain |
| **Pass** | Otherwise |

Suppressions apply only to Existing findings. Introduced and Related findings
are never suppressed, and there is no per-PR dismiss: a team that accepts a
finding merges the PR, after which it is Existing.

A stored verdict is marked **stale** when the PR head moved, the base branch tip
moved, or the base tip couldn't be checked. Rescan to refresh it.

## Summary comment

Blunt Code never posts on its own. To post:

1. In the PR report, choose **Preview summary comment**, check the exact body,
   then choose **Post summary**.
2. From the CLI, either preview and post that exact body:

   ```powershell
   bluntcode pr scan 123 --comment-preview          # prints the body and its body_sha256
   bluntcode pr scan 123 --post --preview-sha <body_sha256>
   ```

   or use plain `--post` on an interactive terminal, which shows the body and
   asks first. Without a terminal, plain `--post` exits 2.

The body contains the verdict, counts per tier, up to 20 Introduced rows
(severity, rule ID, analyzer and a `path:line` link pinned to the scanned head
commit), the Fixed count, the scanned head and base-tip commit prefixes, and
the Blunt Code version. It never contains finding
messages, titles or code snippets. Every field is escaped, so file names can't
inject Markdown, links or mentions.

Before posting, the server rebuilds the body and refuses if it no longer matches
the previewed hash, or if the PR head or base tip moved since the scan
(`PR_SCAN_STALE`). Posting needs a non-anonymous credential.

Each installation keeps **one comment per PR** and edits it in place on later
posts. Two teammates who both post get two comments. If an earlier post timed
out, Blunt Code searches the PR for its own marker and adopts the comment only
when the author matches your account. When it can't confirm (several matches,
or a credential with no identity, such as a Bitbucket access token), the app
shows "Couldn't confirm the earlier post — check the PR" with **Post anyway**
(`--confirm-new` in the CLI), which creates a new comment and never edits an
unverified one.

## Auto-poll

Auto-poll is off by default and has no UI yet. Enable it per workspace through
the app's loopback API while the app is running:

```http
PUT /api/v1/workspaces/{id}/pr-watch
{"enabled": true, "interval_minutes": 15}
```

`interval_minutes` must be 5 to 1440. Each interval, Blunt Code lists the open
PRs and queues a scan, one at a time, only for PRs never scanned or whose head
or base tip moved since their last scan. It runs only while the app is open,
pauses in offline mode, backs off after forge errors (honoring `Retry-After`),
and never posts a comment. A scan that fails before recording its result is
not retried at the same head until the app restarts or the head moves. GitHub list requests are revalidated with ETags;
Bitbucket list requests are not cached, so each poll re-reads every page.

## Git hooks

The same diff engine can gate your own commits and pushes locally:

```powershell
bluntcode hook install                       # pre-commit
bluntcode hook install --pre-push
bluntcode hook install --pre-commit --pre-push --force
bluntcode hook uninstall --pre-commit --pre-push
```

Install resolves the hooks folder with git, so `core.hooksPath` is honored. It
refuses to overwrite a hook it didn't write and prints a one-line snippet to
chain Blunt Code into the existing hook instead; `--force` overwrites.
`uninstall` removes only hooks Blunt Code wrote.

- **Pre-commit** scans the staged content (the index) against `HEAD`, or
  against an empty tree for the first commit.
- **Pre-push** scans each pushed ref. When the remote tip is known locally, it
  diffs the pushed tip against that remote tip. Otherwise it uses the
  merge-base with `<remote>/HEAD`, `<remote>/main` or `<remote>/master`. If
  none of those exist, every file at the pushed tip counts as new. Deletions
  and refs already up to date are skipped. The exit code is the worst result
  across refs.

Configure both in `.bluntcode.yml`:

```yaml
version: 1
hooks:
  pre_commit:
    profile: standard   # default: the repo or workspace profile, else standard
    fail_on: high+      # default: gate.fail_on, else high+
    timeout: 60s        # default: 1 minute
    on_timeout: fail    # fail (default) blocks; allow lets the commit through
  pre_push:
    profile: standard
    fail_on: high+
    timeout: 5m
    on_timeout: fail
```

`git commit --no-verify` and `git push --no-verify` skip the hooks. Use them
deliberately; nothing is scanned.

### Hook limits

- **Pre-push compares tip to tip.** It scans the difference between the remote
  tip and the pushed tip, not each commit. A secret added in one commit and
  removed in a later commit of the same push is not caught, even though it
  stays in the pushed history. The same applies to force pushes. Use a
  history scanner such as Gitleaks in CI if you need commit-by-commit
  coverage.
- **First pushes can scan the whole tree.** With no remote-tracking branch to
  compare against (for example, the first push to an empty remote), every file
  is new. A repository with roughly 2,500 or more files can exceed the default
  1-minute timeout, and `on_timeout: fail` then blocks the push. Raise
  `hooks.pre_push.timeout`, set `on_timeout: allow`, or push once with
  `git push --no-verify` and rely on CI for that push.
- **Push to a named remote.** The pre-push hook refuses `git push <url>`,
  because it needs a remote name to find the remote's branches. Most path
  spellings are rejected too, but a path that is spelled exactly like a valid
  remote name (for example `mirror` or `backup/repo`) can't be told apart from
  one. The push is then treated as if that were the remote name: when git
  reports a remote tip that is present locally, the branch still scans
  tip-to-tip; otherwise it falls back to a whole-tree first-push scan. Add a
  remote
  (`git remote add backup <url>`) and push to it.
- Hook scans use the analyzers installed on this machine. A missing or failing
  analyzer makes the result incomplete, which blocks (exit 3).

## Linux

The headless `bluntcode` CLI runs on Linux amd64: `scan`, `pr`, `hook`, `auth`,
`config` and `doctor` work; the desktop app, browser launch and `update` are
Windows-only. Data lives under `$XDG_DATA_HOME/bluntcode`, else
`~/.local/share/bluntcode`.

- The encrypted vault is Windows-only, so `auth login` can't store a token.
  Use the environment variables, `gh`, or Git Credential Manager.
- Blunt Code can't install Trivy, Checkov or SonarQube on Linux yet (see
  [analyzers.md](analyzers.md#managed-tool-platform-matrix)). For PR scans this
  only affects Checkov: Trivy is excluded from untrusted PR scans and
  SonarQube from every diff scan on all platforms (see
  [What a PR scan covers](#what-a-pr-scan-covers)), so their absence changes
  nothing. When Checkov applies to the changed files and is missing, the
  verdict is Incomplete rather than a silent pass; the same applies to any
  other eligible analyzer that can't run.
- Release downloads don't include a Linux package yet: the published releases
  ship only the Windows zip, so the `linux-amd64.tar.gz` URLs in
  [ci.md](ci.md#linux-package-ci-templates) return 404 until a release
  includes it. Build it from source with `scripts/package-linux.sh`.
- On Linux and macOS, the empty git config file and empty hooks folder that
  isolate the PR store are created in the system temp folder (`$TMPDIR`,
  usually `/tmp`). See [privacy.md](privacy.md#pull-request-review) for the
  shared-machine caveat. Windows builds use the per-user temp folder and are
  not affected.

## Limits

- **Bitbucket identity.** Repository and workspace access tokens have no user
  identity, so **Mine** and **Review requested** are hidden and a lost comment
  post always needs **Post anyway**. Atlassian API tokens need
  `read:user:bitbucket` for identity.
- **Review requested** matches by account ID. On GitHub it lists PRs where you
  are a pending requested reviewer (GitHub drops you from that list after you
  review, and team requests are not matched). On Bitbucket it lists PRs where
  you are a reviewer, whether or not you have reviewed.
- **Pagination.** PR lists read every page; large Bitbucket repositories cost
  one request per page on every list or poll. Comment lookups stop after 50
  pages (5,000 comments) and fail rather than search further.
- **Unreadable PRs** (for example, from a deleted fork) are left out of the
  list and counted as "N pull requests omitted". A destination-scoped
  Bitbucket access token may not be able to read a private fork; the error
  says so.
- **Renames** give findings new IDs, so suppressions don't follow a renamed
  file.
- **Markers that can't be disabled** (`biome-ignore`, `checkov:skip=`,
  `trivy:ignore:`) still hide findings. Newly added ones surface as
  `inline-suppression-added`; an unchanged range- or file-scope directive
  covering new code doesn't.
- **Disk.** The store keeps a full bare clone per repository.
