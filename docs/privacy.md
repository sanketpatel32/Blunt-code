# Privacy

Blunt Code analyzes source locally. It has no account, telemetry, analytics,
or Blunt Code cloud backend. Source, findings, reports, and your dependency
inventory are never uploaded to Blunt Code. The only AI providers it can contact
are the optional local endpoint and the explicitly configured bring-your-own-key
cloud endpoint described below; both are off by default.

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
installs, no database downloads, no update checks, and no cloud AI requests.
Deep scans then need the
Trivy and OSV databases from an earlier online deep scan and report "not
ready" instead of dialing out. See [configuration.md](configuration.md#offline-mode).
