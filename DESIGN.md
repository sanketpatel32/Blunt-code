# Blunt Code for Windows

The workbench starts with the projects on this PC. Each row shows the project, latest result, available trend and next action. Pins and the light or dark theme are stored in the current browser profile. The first visit follows the system theme.

## Project workflow

| Screen | Primary action | Meaning |
|---|---|---|
| Projects | Open a folder or choose a result | Search names and paths. Filter completed scans with issues separately from missing, partial and interrupted checks. |
| Scan project | Choose a profile and check the plan | Review selected files, downloads and external access before starting. |
| Scan PR | Confirm a pull request | The remote fetch requires network access even when the selected checks run locally. |
| Overview | Review issues | Priorities, top rules and categories open the corresponding issues. Use the entire result for counts. |
| Issues | Browse by category, then rule | Load paged locations only for the selection. PRs start with introduced findings. |
| Review queue | Inspect and decide | The current row and the number of reviewed issues have distinct labels. Pages hold up to 50 findings. |
| Tools | Inspect coverage | Keep partial, missing and failed checks visible. Missing totals never imply zero. |
| History | Choose a saved result or compare two checks | Keep previous outcomes separate from the latest run. |

## Review behavior

Use Ctrl+K to find or switch projects and Ctrl+, to open Settings. In the queue, J and K move between findings, R marks a fix, N clears an issue, S skips and E opens the editor when available. Ignore single-key shortcuts while editing or using a dialog. Keep Undo available after a decision. Review choices contain only IDs and decisions in tab storage. Permanent dismissal and sending a cloud request require their own confirmation.

Automatic source previews request masking. Sensitive findings start with the line hidden. Reveal is deliberate and expires after 30 seconds, on blur or on navigation. A full scan previews current working files. A Git comparison previews pinned revisions.

## Visual system

Use the local Geist and Geist Mono fonts, the Blunt Code mark and Lucide icons. Violet marks selections and primary actions. Severity colors always accompany labels. The project rail becomes a menu at smaller widths. On narrow screens, switch between the queue and a single issue with Back to queue. Keep long paths readable and decisions reachable. Honor reduced motion and forced colors.

Check empty, clean, partial and interrupted results, missing folders, long paths, keyboard navigation, both themes, narrow layouts and queues with more than 50 issues.
