# Third-party notices

Blunt Code itself is MIT licensed (see [LICENSE](LICENSE)). This file covers
two different kinds of third-party software:

1. **Code compiled into `bluntcode.exe`** — Go modules and the web UI's npm
   runtime packages. These *are* redistributed in every release ZIP, and their
   notices are reproduced or referenced below.
2. **Managed analyzer tools** — Ruff, Biome, Gitleaks, Semgrep, SonarQube and
   the rest. These are **not** included in the release ZIP. The ZIP built by
   `scripts/package.ps1` contains only `bluntcode.exe`, `README.md`, `LICENSE`,
   this file and `uninstall.ps1`. Each managed tool is downloaded, unmodified,
   on the user's machine directly from the upstream publisher's URL pinned in
   [`internal/tools/manifest.json`](internal/tools/manifest.json), verified
   against the SHA-256 pinned there, and installed under
   `%LOCALAPPDATA%\BluntCode\tools`. Blunt Code runs each tool as a separate
   process with command-line arguments; it does not link to, patch, or
   recompile any of them. Each tool is used under its own upstream license,
   listed below for the exact version that release pins.

The version sources are `internal/tools/manifest.json`, `go.mod` and
`web/package-lock.json`. Update the matching row here whenever a pin changes.

## 1. Managed analyzer tools (downloaded at install time, not redistributed)

| Tool | Pinned version | License (SPDX) | Upstream source | License text |
| :--- | :--- | :--- | :--- | :--- |
| Ruff | 0.17.8 | MIT | [astral-sh/ruff](https://github.com/astral-sh/ruff/releases/tag/0.17.8) | [LICENSE](https://github.com/astral-sh/ruff/blob/0.17.8/LICENSE) |
| Biome | 2.6.12 | MIT OR Apache-2.0 | [biomejs/biome](https://github.com/biomejs/biome/releases/tag/%40biomejs%2Fbiome%402.6.12) | [LICENSE-MIT](https://github.com/biomejs/biome/blob/%40biomejs/biome%402.6.12/LICENSE-MIT), [LICENSE-APACHE](https://github.com/biomejs/biome/blob/%40biomejs/biome%402.6.12/LICENSE-APACHE) |
| Gitleaks | 8.30.1 | MIT | [gitleaks/gitleaks](https://github.com/gitleaks/gitleaks/releases/tag/v8.30.1) | [LICENSE](https://github.com/gitleaks/gitleaks/blob/v8.30.1/LICENSE) |
| OSV-Scanner | 2.8.1 | Apache-2.0 | [google/osv-scanner](https://github.com/google/osv-scanner/releases/tag/v2.8.1) | [LICENSE](https://github.com/google/osv-scanner/blob/v2.8.1/LICENSE) |
| Trivy | 0.77.0 | Apache-2.0 | [aquasecurity/trivy](https://github.com/aquasecurity/trivy/releases/tag/v0.77.0) | [LICENSE](https://github.com/aquasecurity/trivy/blob/v0.77.0/LICENSE) |
| Checkov | 3.4.17 | Apache-2.0 | [PyPI `checkov==3.4.17`](https://pypi.org/project/checkov/3.4.17/) | [LICENSE](https://github.com/bridgecrewio/checkov/blob/3.4.17/LICENSE) |
| uv | 0.14.0 | MIT OR Apache-2.0 | [astral-sh/uv](https://github.com/astral-sh/uv/releases/tag/0.14.0) | [LICENSE-MIT](https://github.com/astral-sh/uv/blob/0.14.0/LICENSE-MIT), [LICENSE-APACHE](https://github.com/astral-sh/uv/blob/0.14.0/LICENSE-APACHE) |
| Semgrep (CE) | 1.190.0 | LGPL-2.1-or-later | [PyPI `semgrep==1.190.0`](https://pypi.org/project/semgrep/1.190.0/) (Windows wheel) | [LICENSE](https://github.com/semgrep/semgrep/blob/v1.190.0/LICENSE) |
| SonarQube Community Build | 26.12.0.136340 | LGPL-3.0 platform; bundled analyzers SSALv1 or LGPL-3.0 (see below); embedded Elasticsearch under Elastic-2.0 | [binaries.sonarsource.com](https://binaries.sonarsource.com/Distribution/sonarqube/sonarqube-26.12.0.136340.zip) | [LICENSE.txt](https://github.com/SonarSource/sonarqube/blob/26.12.0.136340/LICENSE.txt), [SSALv1](https://www.sonarsource.com/license/ssal/) |
| SonarScanner CLI | 8.5.0.16571 | LGPL-3.0; its bundled JRE is GPL-2.0 WITH Classpath-exception-2.0 | [binaries.sonarsource.com](https://binaries.sonarsource.com/Distribution/sonar-scanner-cli/sonar-scanner-cli-8.5.0.16571-windows-x64.zip) | [LICENSE.txt](https://github.com/SonarSource/sonar-scanner-cli/blob/8.5.0.16571/LICENSE.txt) |
| Eclipse Temurin JDK | 21.0.13.1+2 | GPL-2.0 WITH Classpath-exception-2.0 | [adoptium/temurin21-binaries](https://github.com/adoptium/temurin21-binaries/releases/tag/jdk-21.0.13.1%2B2) | [OpenJDK LICENSE](https://github.com/openjdk/jdk21u/blob/jdk-21.0.13.1%2B2/LICENSE); full notices ship in the JDK's `legal/` directory |

### Semgrep (LGPL-2.1-or-later)

- What is installed: the official, unmodified `semgrep==1.190.0` Windows wheel
  from PyPI (SHA-256 pinned in the manifest), which contains the Python CLI and
  the compiled `semgrep-core.exe`. It is installed by uv into a private
  directory and run only as a separate process.
- License text: the wheel itself carries the full LGPL-2.1 text at
  `semgrep-1.190.0.dist-info/licenses/LICENSE`, which stays in place after
  install. Blunt Code does not remove or edit it.
- Source: the corresponding source for this exact version is
  [semgrep/semgrep at tag `v1.190.0`](https://github.com/semgrep/semgrep/tree/v1.190.0).
  Blunt Code makes no modifications to Semgrep, so the upstream source is the
  complete corresponding source.
- Blunt Code is not a derivative work of Semgrep and does not link to it; it
  passes arguments to the executable and reads its JSON output. Replacing the
  installed Semgrep with another build (the user's LGPL right) needs no change
  to Blunt Code.
- Semgrep's transitive Python dependencies (listed in the wheel's `METADATA`
  `Requires-Dist`, e.g. `click`, `requests`, `rich`, `ruamel.yaml`,
  `opentelemetry-*`, `pywin32`) are resolved and downloaded by uv from PyPI at
  install time. Each is installed unmodified with its own license files under
  its `*.dist-info` directory.
- The bundled `blunt-code-local.yaml` Semgrep rules are Blunt Code source and
  are covered by this repository's MIT license. The SonarSource, Semgrep and
  Checkov rule sets that ship inside those tools stay under their own licenses.

### SonarQube Community Build 26.12.0.136340

See the upstream ZIP's `COPYING` and each bundled plugin's manifest in
`lib/extensions/` for its license and exact version. The platform is LGPL-3.0
and bundled analyzers include both SSALv1 and LGPL-3.0 components.

The embedded Elasticsearch under `elasticsearch/` is distributed under the
Elastic License 2.0 (`elasticsearch/LICENSE.txt` in the ZIP). Third-party Java
libraries inside SonarQube are listed with their licenses in
`licenses/dependency-license.json` in the ZIP.

**Redistribution:** Blunt Code does not redistribute SonarQube, SonarScanner or
Java. The user's machine downloads them directly from SonarSource and Adoptium,
so they reach the user under the publishers' own terms, with every upstream
notice intact. Anyone who repackages a Blunt Code install with the tools
already in it (an offline mirror, a pre-provisioned image) *is* redistributing
them and must follow each license: for SSALv1, section 3 requires a statement
that the source is available under SSALv1, information on how to get it, and
no removal of notices.

**Use restriction to be aware of:** SSALv1 grants its rights only for a
"Non-competitive Purpose", as defined in section 1 of the license. That
definition excludes offering a product with the same or substantially similar
functionality as SonarQube, and using AI technology that is not part of the
Program to ingest or analyze the data the Program produces. Blunt Code runs
SonarQube as one of several local analyzers on the user's own machine. Users
who are unsure whether their use (for example, feeding SonarQube-derived
findings to an AI agent) fits that definition should read the
[SSALv1 text](https://www.sonarsource.com/license/ssal/) or turn off the
SonarQube analyzer. SonarQube is a trademark of SonarSource SA. Blunt Code is
not affiliated with or endorsed by SonarSource.

### Python runtime used by Semgrep and Checkov

uv installs a managed CPython build from
[astral-sh/python-build-standalone](https://github.com/astral-sh/python-build-standalone)
into Blunt Code's private tools directory. CPython is under the PSF-2.0
license. The libraries it is built with (OpenSSL, SQLite, zlib and others) keep
their own licenses, which ship with the build. Checkov's transitive PyPI
dependencies are resolved and installed by uv the same way as Semgrep's.

## 2. Code compiled into `bluntcode.exe` (redistributed in the release ZIP)

### Go modules (from `go.mod`)

| Module | Version | License (SPDX) |
| :--- | :--- | :--- |
| github.com/jchv/go-webview2 | 56598839c808 | MIT, WebView2Loader BSD-3-Clause |
| github.com/jchv/go-winloader | c1995be93bd1 | ISC |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause |
| gopkg.in/yaml.v3 | v3.0.1 | MIT AND Apache-2.0 |
| modernc.org/sqlite | v1.64.0 | BSD-3-Clause (contains SQLite, which is public domain) |
| modernc.org/libc | v1.83.5 | BSD-3-Clause (third-party components listed in its `LICENSE-3RD-PARTY.md`) |
| modernc.org/mathutil | v1.7.1 | BSD-3-Clause |
| modernc.org/memory | v1.13.2 | BSD-3-Clause |
| github.com/dustin/go-humanize | v1.1.0 | MIT |
| github.com/google/uuid | v1.6.0 | BSD-3-Clause |
| github.com/mattn/go-isatty | v0.0.24 | MIT |
| github.com/ncruces/go-strftime | v1.2.2 | MIT |
| github.com/remyoudompheng/bigfft | v0.0.0-20230129092748-24d4a6f8daec | BSD-3-Clause |

The Go standard library and runtime linked into the binary are BSD-3-Clause
([go.dev/LICENSE](https://go.dev/LICENSE)).

### Web UI runtime packages (from `web/package-lock.json`)

The web UI lockfile includes 102 runtime packages: the direct `dependencies` in
`web/package.json` and their transitive runtime dependencies. Dev-only tooling
(Vite, Vitest, TypeScript, Tailwind, Playwright and others) is not shipped.
Licenses, taken from the lockfile:

| License (SPDX) | Packages |
| :--- | :--- |
| MIT | 85 packages, including `react`, `react-dom`, `@radix-ui/*`, `recharts`, `motion`, `clsx`, `tailwind-merge` |
| ISC | `lucide-react`, `d3-array`, `d3-color`, `d3-format`, `d3-interpolate`, `d3-path`, `d3-scale`, `d3-shape`, `d3-time`, `d3-time-format`, `d3-timer`, `internmap` |
| Apache-2.0 | `class-variance-authority` |
| BSD-3-Clause | `d3-ease` |
| OFL-1.1 | `@fontsource-variable/geist` (full license below) |
| 0BSD | `tslib` |
| MIT AND ISC AND BSD-3-Clause | `victory-vendor` |

To list every package with its exact version and license, run from `web/`:
`npm ls --omit=dev --all --long`, or read the `license` fields of the
non-`dev` entries in `package-lock.json`.

## Maintaining this file

- A change to any `version`, `source_url` or `license_url` in
  `internal/tools/manifest.json`, to `go.mod`, or to the runtime
  `dependencies` in `web/package.json` must update this file in the same
  commit. Check the upstream license at the new tag, not at `main`.
- Do not add a managed tool to the release ZIP without first adding its full
  license text and notices to the ZIP and updating section 1 above.

### go-webview2 / LICENSE

```text
MIT License

Copyright (c) 2020 John Chadwick
Some portions Copyright (c) 2017 Serge Zaitsev

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

### go-webview2 / webviewloader/sdk/LICENSE.txt

```text
Copyright (C) Microsoft Corporation. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * The name of Microsoft Corporation, or the names of its contributors
may not be used to endorse or promote products derived from this
software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### go-winloader / LICENSE.md

```text
# ISC License

Copyright © 2021, John Chadwick <john@jchw.io>

Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
```

## Geist and Geist Mono

The desktop app bundles Geist and Geist Mono by The Geist Project Authors under the SIL Open Font License 1.1. The [license](web/public/geist-license.txt) ships with the app. No font server is contacted.

## Geist font license

Copyright 2024 The Geist Project Authors (https://github.com/vercel/geist-font.git)

This Font Software is licensed under the SIL Open Font License, Version 1.1.
This license is copied below, and is also available with a FAQ at:
https://openfontlicense.org


-----------------------------------------------------------
SIL OPEN FONT LICENSE Version 1.1 - 26 February 2007
-----------------------------------------------------------

PREAMBLE
The goals of the Open Font License (OFL) are to stimulate worldwide
development of collaborative font projects, to support the font creation
efforts of academic and linguistic communities, and to provide a free and
open framework in which fonts may be shared and improved in partnership
with others.

The OFL allows the licensed fonts to be used, studied, modified and
redistributed freely as long as they are not sold by themselves. The
fonts, including any derivative works, can be bundled, embedded,
redistributed and/or sold with any software provided that any reserved
names are not used by derivative works. The fonts and derivatives,
however, cannot be released under any other type of license. The
requirement for fonts to remain under this license does not apply
to any document created using the fonts or their derivatives.

DEFINITIONS
"Font Software" refers to the set of files released by the Copyright
Holder(s) under this license and clearly marked as such. This may
include source files, build scripts and documentation.

"Reserved Font Name" refers to any names specified as such after the
copyright statement(s).

"Original Version" refers to the collection of Font Software components as
distributed by the Copyright Holder(s).

"Modified Version" refers to any derivative made by adding to, deleting,
or substituting -- in part or in whole -- any of the components of the
Original Version, by changing formats or by porting the Font Software to a
new environment.

"Author" refers to any designer, engineer, programmer, technical
writer or other person who contributed to the Font Software.

PERMISSION & CONDITIONS
Permission is hereby granted, free of charge, to any person obtaining
a copy of the Font Software, to use, study, copy, merge, embed, modify,
redistribute, and sell modified and unmodified copies of the Font
Software, subject to the following conditions:

1) Neither the Font Software nor any of its individual components,
in Original or Modified Versions, may be sold by itself.

2) Original or Modified Versions of the Font Software may be bundled,
redistributed and/or sold with any software, provided that each copy
contains the above copyright notice and this license. These can be
included either as stand-alone text files, human-readable headers or
in the appropriate machine-readable metadata fields within text or
binary files as long as those fields can be easily viewed by the user.

3) No Modified Version of the Font Software may use the Reserved Font
Name(s) unless explicit written permission is granted by the corresponding
Copyright Holder. This restriction only applies to the primary font name as
presented to the users.

4) The name(s) of the Copyright Holder(s) or the Author(s) of the Font
Software shall not be used to promote, endorse or advertise any
Modified Version, except to acknowledge the contribution(s) of the
Copyright Holder(s) and the Author(s) or with their explicit written
permission.

5) The Font Software, modified or unmodified, in part or in whole,
must be distributed entirely under this license, and must not be
distributed under any other license. The requirement for fonts to
remain under this license does not apply to any document created
using the Font Software.

TERMINATION
This license becomes null and void if any of the above conditions are
not met.

DISCLAIMER
THE FONT SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND,
EXPRESS OR IMPLIED, INCLUDING BUT NOT LIMITED TO ANY WARRANTIES OF
MERCHANTABILITY, FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT
OF COPYRIGHT, PATENT, TRADEMARK, OR OTHER RIGHT. IN NO EVENT SHALL THE
COPYRIGHT HOLDER BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER LIABILITY,
INCLUDING ANY GENERAL, SPECIAL, INDIRECT, INCIDENTAL, OR CONSEQUENTIAL
DAMAGES, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING
FROM, OUT OF THE USE OR INABILITY TO USE THE FONT SOFTWARE OR FROM
OTHER DEALINGS IN THE FONT SOFTWARE.
