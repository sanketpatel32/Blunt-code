# Blunt Code

See local code quality findings in Problems while you work. Requires the [Blunt Code CLI](https://github.com/sanketpatel32/Blunt-code#install) 0.69 or newer on Windows or Linux. The extension uses no runtime npm packages.

1. Open a trusted local folder. If the CLI is portable, set `bluntcode.executable` to its absolute path in user settings.
2. Run **Blunt Code: Scan Folder** or **Blunt Code: Start Scanning on Save**. Choose one folder if the workspace has several.
3. Click the status bar count to open Problems. Select a finding to jump to the source. Set `bluntcode.minimumSeverity` to filter results and `bluntcode.saveDelay` to adjust how long to wait after edits.
4. Use **Blunt Code: Stop Scanning and Clear Problems** to end the session. Scanning on save is off again after reloading the window.

## Before saving

**Check Current File for Secrets** lists possible credentials without displaying their values. Pick one to jump to the line. The check includes unsaved changes and lines with ignore directives.

**Copy Selection with Secrets Masked** is also available by right-clicking selected code. It checks the whole buffer, including private key blocks, and replaces selected parts of sensitive lines with `***` on the clipboard. If nothing needs masking, you can cancel or copy unchanged. Review the result before sharing because detection can miss secrets.

Both commands run locally on up to 1 MiB of UTF-8 with at most 50 detector matches. They leave your file, Problems and scan history unchanged.

**Show Workflow Job Order** reads a GitHub Actions file in the current editor. Search job IDs or dependencies and select a job to jump there. Jobs in the same stage have the same dependency depth. Conditions and runner schedules can still change when jobs run. Use **Check Current File Without Saving** for workflow diagnostics.

**Remove an Identical Config Entry** checks for adjacent matching simple values in JSON, JSONC, YAML or dotenv. Choose one proposed removal to recheck the edited text before applying it, or cancel with Esc. Different values, comments and complex entries are left for review. Undo reverses the edit. Normal auto-save settings still apply.

Run **Blunt Code: Check Current File Without Saving** in a trusted local folder. It checks up to 2 MiB of editor text for unresolved conflicts, duplicate configuration entries and JSON manifest errors. Pick an issue to jump to the line. The CLI reads the text through stdin without writing it to disk or adding to scan history. Project-wide checks require a saved scan.

In Problems, built-in diagnostics can include a fix hint. Expand a duplicate key, assignment or repeated code finding to open the first occurrence when available.

## Review a scan

- **Choose a Saved Scan** shows successful scans from the last 50 finished full scans. Search by time, profile or ID. Open an older scan, toggle the new findings filter, then open a newer scan from the same folder and profile to compare them without rescanning.
- **Filter Findings by File** shows matching files ranked by issue count. Choose **All files** to reset the filter.
- **Copy Selected Findings for Agent** lets you pick individual issues and copies only their references. Cancel to leave the clipboard unchanged.
- **Open Last Scan Without Scanning** pauses automatic scans and loads saved results. Hover over the status bar count to check the time and profile.
- **Toggle New Findings Since This Scan** hides issues already present. Scan after your edits to see what changed. Toggle again to see all findings. Switching folder or profile clears this filter.
- **Find and Open Issue** searches by title, file, analyzer or rule, with the most severe results first.
- **Pause Scanning on Save** keeps existing markers. Use **Start Scanning on Save** to resume. Editor scans run one analyzer at a time by default. Set `bluntcode.maxJobs` to 2 or 3 to allow more.

**Blunt Code: Copy Findings for Agent** copies the scan ID, relative paths, positions, rule IDs, severities and fingerprints for visible findings. Review the clipboard before sharing it. The extension never contacts an agent.

Scans use the offline Local profile and save results in Blunt Code history. Only saved files are checked. Changes outside the editor may require a manual scan. If a scan is incomplete, the prior results stay visible with a warning in the status bar.

[CLI and troubleshooting guide](https://github.com/sanketpatel32/Blunt-code/blob/main/docs/CLI.md#editor-diagnostics)
