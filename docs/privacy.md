# Privacy

Blunt Code analyzes source locally. It has no account, telemetry, analytics,
or Blunt Code cloud backend. Source, findings, reports, and your dependency
inventory are never uploaded to Blunt Code. The only AI providers it can contact
are the optional local endpoint and the explicitly configured bring-your-own-key
cloud endpoint described below; both are off by default. Pull request review
talks to the GitHub or Bitbucket repository you point it at, and the only thing
it ever writes there is the summary comment you preview and confirm; see
[Pull request review](#pull-request-review). Deep-profile PR scans also make
the analyzer-managed downloads listed in the outbound-requests table below.

An optional local AI remediation feature is off by default. If you explicitly
configure a loopback OpenAI-compatible endpoint, enable it, and then request
remediation on one pinned diff finding, Blunt Code sends only that rule, its
title, and a redacted excerpt of up to 20 lines before and after the finding
to that loopback endpoint. Secret findings are never sent, free-form prompts
are not accepted, redirects and proxies are refused, and responses are shown
read-only rather than applied or executed.

An optional bring-your-own-key cloud AI remediation feature is also off by
default. It supports only an HTTPS OpenAI-compatible chat-completions endpoint
or the Anthropic Messages endpoint that you explicitly configure. The provider
key is stored only in the encrypted Windows credential vault, never in settings
or source files, and it is sent only in the provider authentication header. On
operating systems without encrypted vault support the feature is unavailable.
Cloud requests use direct HTTPS with no proxy and never follow redirects; the
actual resolved IP address is checked on every connection so loopback, private,
link-local, multicast, metadata, IPv4-mapped, and other non-public destinations
are refused.

Before any cloud request is sent, Blunt Code rebuilds the payload on the server
from the selected finding and the scan's pinned source, redacts it, and shows
you the exact serialized provider request payload (authorization headers are
excluded), its payload SHA256, and a separate confirmation SHA256 that binds the
payload to the finding, scan profile, provider, endpoint, and model. Sending
requires explicit confirmation of both hashes. Changing any of those values,
enabling offline mode, or changing the payload makes the confirmation
stale. Free-form prompts and caller-supplied source excerpts are never accepted;
secret findings are never sent; generated text remains read-only and is never
applied, executed, or posted elsewhere.

### What AI excerpt masking covers

Before an excerpt is cut, the whole pinned file is masked, so an excerpt that
starts inside a key body still can't carry key material. Masking covers:

- Private-key armor blocks, replaced line by line from the `BEGIN` marker
  through its `END` marker: PKCS#1, PKCS#8 and encrypted PKCS#8
  (`RSA`, `DSA`, `EC`, `ENCRYPTED` and similar labels, including hyphenated
  ones such as `ML-DSA-65`), OpenSSH, PGP `PRIVATE KEY BLOCK` and
  `SECRET KEY BLOCK`, and ssh.com/Tectia `SSH2 ... PRIVATE KEY` armor with
  four-dash markers.
  A block with no `END` marker is masked to the end of the file.
- PuTTY `.ppk` keys, including indented ones: the counted private lines and
  the `Private-MAC` / `Private-Hash` line.
- Every other secret type the built-in secrets detector recognizes.

Limits:

- Nested or mismatched constructs, such as a second `BEGIN` inside a block or an
  `END` label that doesn't match its `BEGIN`, are structurally malformed. Masking
  stops at the first `END` marker it sees, so lines after it are not guaranteed
  to be masked.
- Only the built-in detector drives masking. A secret that only Gitleaks
  recognizes is never sent as the finding itself, but if it sits in the context
  lines around another finding, it is not masked.
- Check the preview before you confirm. It shows exactly what will be sent.

The cloud confirmation hash proves you saw that exact payload. It is not
single-use: the same two hashes can send the identical payload again (same
finding, provider, endpoint, model and content). They can't send anything else,
so a replay can't bypass consent, but it can repeat a request you already
approved.

## Pull request review

Pull request review ([pr-review.md](pr-review.md)) contacts the host of the
workspace's `origin` remote: `api.github.com` and `github.com`, or
`api.bitbucket.org` and `bitbucket.org`. Every forge API and git request is
HTTPS to those exact origins. Redirects are refused, and pagination links that
point elsewhere are rejected. Separately from this forge traffic, the analyzers
that run on the scanned diff make their own managed downloads — on a `deep`
profile, for example, OSV advisory archives — exactly as on a local scan; those
destinations are the ones already listed in the outbound-requests table below,
never the PR content.

- **When.** Only when you open the **Pull requests** tab, run `bluntcode pr`,
  add or test a token in **Settings → Integrations**, scan or post, or on each
  interval of an auto-poll you turned on. Auto-poll is off by default and runs
  only while the app is open.
- **Reads.** The PR list and details, the base branch tip, your account
  identity (for the Mine and Review filters), and on posting, the PR's comments
  to find Blunt Code's own.
- **Fetches.** A scan fetches the PR head and base branch into Blunt Code's own
  bare repository under the data folder (`git\<host>\<owner>\<repo>.git`), using
  the same credential as the REST calls. The credential is passed to git
  through its environment, never on the command line or in a URL. Your checkout
  is not touched, and your git config, hooks, credential helpers and URL
  rewrites are ignored (on Windows, only the system TLS backend and CA bundle
  settings are kept). Nothing is ever pushed.
- **Writes.** The only thing ever written to the host is the summary comment
  body, and only after you preview it and confirm. It holds the verdict, tier counts,
  up to 20 rows of severity, rule ID, analyzer and file location, the scanned
  head and base-tip commit prefixes, the Blunt Code
  version, and a random per-installation ID in a hidden marker. It never holds
  finding messages, titles or source code. Blunt Code never posts on its own and
  edits only comments it created.
- **Credentials.** Tokens never appear in command arguments, URLs, logs, API
  responses or error messages. On Windows a token you add is stored in the
  encrypted vault.
- **Offline mode** disables all of it: no listing, fetching, polling or
  commenting.

On Linux and macOS, the empty git config file and empty hooks folder that
isolate the store are created once per process in the system temp folder
(`$TMPDIR`, usually `/tmp`). The folder is private to your account, but if a
temp cleaner deletes it while Blunt Code is running, another account on a
shared machine could recreate that path. On shared machines, point `TMPDIR` at
a private folder. Windows builds use the per-user temp folder and are not
affected.

## Outbound network requests

Blunt Code does make a small number of outbound requests. All of them are
listed here; anything not on this list is a bug.

| Request | Destination | When | What it reveals |
| :--- | :--- | :--- | :--- |
| Tool install / repair / update | `github.com`, `pypi.org` / `files.pythonhosted.org`, `binaries.sonarsource.com` (pinned versions) | You press Install/Repair/Update on the Tools page, or a scan needs a managed tool that is not installed yet | Your IP address and which tool you are installing |
| Trivy vulnerability database | `mirror.gcr.io` / `ghcr.io` | First deep scan only (cold cache); later scans reuse the cached DB | Your IP address |
| OSV vulnerability databases | `osv-vulnerabilities.storage.googleapis.com` | Deep scans (not in offline mode) refresh the public per-ecosystem archives, e.g. `npm/all.zip` | Your IP address and which ecosystems (npm, PyPI, Go, ...) your project uses — never package names or versions |
| Update check | `api.github.com/repos/sanketpatel32/Blunt-code/releases/latest` | Only when you click **Check for updates** on the About page, run `bluntcode update check`, or turn on **Settings → Check for updates automatically** (off by default) | Your IP address, the `BluntCode-Updater` user agent, and when you launched the app |
| Cloud AI remediation | The explicitly configured HTTPS OpenAI-compatible or Anthropic Messages endpoint | Only after you enable cloud AI, save its vault key, preview one pinned diff finding's exact redacted payload, and explicitly confirm its SHA256 | Your IP address, provider account key in the authentication header, the rule, title, model, and redacted excerpt shown in the preview — never secret findings, free-form prompts, repository paths, or the whole repository |
| Update apply | `api.github.com`, `github.com` / `objects.githubusercontent.com` | Only when you click **Update** | Same as the update check |
| Pull request reads | `api.github.com` or `api.bitbucket.org` | When you open the **Pull requests** tab, run `bluntcode pr list` or `pr scan`, add or test a token in **Settings → Integrations**, post a summary, or on each interval of an auto-poll you enabled | Your IP address, the credential in the authorization header, and which repository and PRs you are looking at |
| Pull request fetch | `https://github.com/<owner>/<repo>.git` or `https://bitbucket.org/<ws>/<repo>.git` (and the PR's source fork on Bitbucket) | When a PR scan starts | Your IP address, the credential, and which refs you fetch. Nothing is pushed |
| Summary comment | `api.github.com` or `api.bitbucket.org` | Only when you preview the body and then confirm **Post summary** (or `pr scan --post`) | The comment body you previewed, posted under your account |

Bundled analyzers run with their own phone-home features switched off:

- **Trivy** — `--disable-telemetry --skip-version-check --skip-check-update
  --offline-scan`: no usage data to Aqua, no version/announcement check, no
  checks-bundle download (the misconfiguration checks embedded in the pinned
  Trivy binary are used), and no package-registry lookups. The only remaining
  request is the cold-cache database download above.
- **Checkov** — `--skip-download`, `BC_SKIP_MAPPING=TRUE`,
  `CKV_SKIP_PACKAGE_UPDATE_CHECK=true`, Prisma Cloud credentials cleared: no
  Prisma Cloud metadata download and no PyPI version check. Checkov findings
  therefore carry Blunt Code's default severities and no guideline link.
- **OSV Scanner** — `--offline --offline-vulnerabilities`: matching happens
  against the local databases, so the dependency inventory is never sent to
  the OSV.dev query API, deps.dev, or package registries (transitive
  resolution of manifests without a lockfile is off).
- **Semgrep** — bundled local rules, metrics off. **SonarQube** — loopback
  only, telemetry and update center off. **Ruff, Biome, Gitleaks** and the
  built-in analyzers make no network requests.

## Offline mode

**Settings → Offline mode** blocks every request in the table above: no tool
installs, no database downloads, no update checks, no cloud AI requests, and no
pull request listing, fetching, polling or commenting.
Deep scans then need the
Trivy and OSV databases from an earlier online deep scan and report "not
ready" instead of dialing out. See [configuration.md](configuration.md#offline-mode).
