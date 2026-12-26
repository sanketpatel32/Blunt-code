# Architecture

Blunt Code is a loopback-only Go application with a React UI hosted in WebView2 on Windows. The Go
process owns workspace paths, direct child-process execution, SQLite persistence
and report generation. The UI receives normalized API data; it never launches
an analyzer or accesses arbitrary folders itself.

`internal/analyzers` is the boundary between scan orchestration and tool
details. Each adapter detects applicability, checks readiness, constructs direct
process arguments, runs locally, and normalizes its own structured output.
`internal/reports` consumes only normalized findings, metrics, and run records;
it renders the Markdown, standalone HTML, and SARIF exports from that one
normalized model.

The Windows executable contains the UI, local server and CLI. Its [console policy](https://learn.microsoft.com/en-us/windows/console/console-allocation-policy) lets Explorer open the window directly on Windows 11 24H2 and newer. On older versions, the process releases a console it owns at startup. Background tool launches use `CREATE_NO_WINDOW`. Server-only mode retains the sign-in link for manual use.

[Local checks](analyzers.md) need no network. [Privacy](privacy.md) covers tool installation, database refreshes, live probes and optional integrations.

On Windows, a per-user-session named mutex derived from the local data directory
prevents two backends from opening the same SQLite database. `bluntcode doctor`
does not acquire that server lock, so it can inspect a running installation
without starting tools or making network requests. `bluntcode scan` forwards supported commands to a running instance or takes
the lock and reuses the same scan pipeline and services as the server — minus
the HTTP server and UI — streaming progress to stderr and exiting with a
CI-friendly status code.

For a comprehensive deep dive into system architecture, subsystems, analyzers,
and full feature capabilities, see [ARCHITECTURE_AND_FEATURES.md](ARCHITECTURE_AND_FEATURES.md).
