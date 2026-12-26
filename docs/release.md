# Release checklist

On main pushes, CI retains the Windows executable, smoke-tested Linux archive and editor VSIX for one day. For a low-load release, verify the successful run SHA against the peeled tag and check artifact digests before use. Use the Windows executable with `package.ps1 -SkipBuild` in that checkout. Generate and sign the Linux archive checksum locally with the release key. Verify both signatures against the pinned public key. Never publish CI test signatures.

- Keep `editors/vscode/package.json` at the application version. From the tagged checkout copy `LICENSE` into `editors/vscode` temporarily, then run `npx --yes @vscode/vsce@4.1.1 package --no-dependencies --out ../../dist/bluntcode.vsix` there. Attach `bluntcode.vsix` to the same release. Test a Local scan and a clean rescan with the packaged CLI.

- From the tagged checkout, run `git archive --format=zip --output=bluntcode-skill.zip HEAD:skills bluntcode`. Publish this separate asset alongside the app packages so the README download works. Check that extracting it yields `bluntcode/SKILL.md` and `bluntcode/agents/openai.yaml`. Confirm `bluntcode agent docs` from the package matches the tagged `llm.txt`.

- If `internal/build/version.go` or the logo (`web/public/bluntcode-mark.svg`) changed, refresh the
  embedded Windows resources with `scripts\embed-windows-resources.ps1` (add `-ReuseIcon` for version-only changes) and rebuild, so the exe's
  icon and its Properties-sheet version stamp stay current.
- Verify each Windows artifact URL, SHA-256, version, license, and notice.
  Update the matching row in `THIRD_PARTY_NOTICES.md` whenever a manifest pin changes.
- Re-test Ruff, Biome, Semgrep local rules, duplicate blocks and complexity rules together.
- For Semgrep, verify the official uv 0.14.0 archive SHA-256, the exact
  `semgrep==1.190.0` dependency resolution, private uv directories, a
  disconnected local-rules scan, and no telemetry/version-check request.
- Do not publish a manifest containing `latest` or an unverified checksum.
- Verify loopback binding, installer signature/checksum, offline analysis, and report path redaction.
- Package Windows with `scripts\package.ps1 -SigningKeyFile` and publish
  `BluntCode-X.Y.Z-windows-amd64.zip.sha256.sig` next to the zip and `.sha256`. The in-app updater
  (`internal/selfupdate`) downloads only from the exact release tag, verifies that signature against
  `ReleaseSigningKey` when one is pinned, then the SHA-256, and never runs a downloaded script.
- Publish the generated `install-latest.ps1`, `install.cmd` and `bluntcode-verify.exe` together. The generated script pins the tag and digest of the verifier built by the packaging script. Keep previous verifier assets available for saved installers. Check the public release with `install-latest.ps1 -VerifyOnly`.
- Package Linux with `scripts/package-linux.sh --signing-key-file` and publish
  `BluntCode-X.Y.Z-linux-amd64.tar.gz` with its `.sha256` and `.sha256.sig`. Verify the signature,
  checksum, extraction, static binary, and a packaged `scan --diff` smoke on Ubuntu (CI automates
  this with a disposable key and fixture). Keep the private key off the repository and the build
  worktree.

## Windows desktop smoke test

Run `python scripts/smoke-desktop.py <path-to-bluntcode.exe>` on an interactive Windows desktop with WebView2. It uses an isolated profile and checks both a normal start and a hidden installer start. For a manual check, follow these steps.

1. Launch the packaged executable from Explorer with a fresh profile. Check that one app window stays open, with no terminal or printed link. Minimize it and launch again to verify the same window returns.
2. Close it and verify that `server.port` and `server.token` disappear. Run `scripts\smoke.ps1 -ExePath <path>` for the separate server-only flow.
3. Run a full Deep scan over duplicated Python files and a complex TypeScript function. Check the duplicate locations and the Ruff and Biome rule IDs. Confirm the tool list has no server, scanner or Java bundle.
