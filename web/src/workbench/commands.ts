interface CLICommand {
  id: string;
  name: string;
  synopsis: string;
  description: string;
  flags?: { flag: string; type: string; desc: string; def?: string }[];
  examples?: { title: string; cmd: string }[];
  subcommands?: { name: string; desc: string; syntax: string }[];
}

export const COMMANDS: CLICommand[] = [
  {
    id: 'scan',
    name: 'bluntcode scan',
    synopsis: 'bluntcode scan <path> [options]',
    description:
      'Check a folder for code quality and security issues. Exits with 0 when the check passes and 1 when findings reach the configured threshold.',
    flags: [
      {
        flag: '--profile',
        type: 'string',
        desc: 'Profile: local, quick, standard, deep, or pentest',
        def: 'standard',
      },
      {
        flag: '--target',
        type: 'string',
        desc: 'Pentest profile only: URL of the running app the DAST probe requests (loopback only in offline mode)',
      },
      {
        flag: '--fail-on',
        type: 'severity+',
        desc: 'Exit 1 if findings remain at or above severity (e.g. high+, critical, medium+)',
      },
      { flag: '--max-findings', type: 'int', desc: 'Exit 1 if total findings exceed N' },
      {
        flag: '--baseline',
        type: 'id|sarif',
        desc: 'Baseline scan ID or SARIF file; only trip gate on NEW findings (CLI only — not yet in the web app)',
      },
      {
        flag: '--format',
        type: 'string',
        desc: 'Output format: text, json, github, sarif, csv, jsonl, markdown',
        def: 'text',
      },
      { flag: '--output', type: 'file', desc: 'Write document format to file instead of stdout' },
      { flag: '--incremental', type: 'bool', desc: 'Only scan files changed since previous completed scan' },
      { flag: '--jobs', type: 'int', desc: 'Run up to N analyzers concurrently', def: '1 (serial)' },
      { flag: '--watch', type: 'bool', desc: 'Watch folder and automatically rescan when files change' },
      { flag: '--quiet', type: 'bool', desc: 'Suppress analyzer progress lines on stderr' },
      { flag: '--json', type: 'bool', desc: 'Print compact JSON summary block' },
    ],
    examples: [
      { title: 'Standard local scan', cmd: 'bluntcode scan .' },
      { title: 'Quick scan with JSON output', cmd: 'bluntcode scan . --profile quick --json' },
      {
        title: 'CI gate failing on high/critical issues',
        cmd: 'bluntcode scan . --fail-on high+ --format github',
      },
      {
        title: 'Export OASIS SARIF for GitHub Code Scanning',
        cmd: 'bluntcode scan . --format sarif --output audit.sarif',
      },
      {
        title: 'Compare against baseline in pull request',
        cmd: 'bluntcode scan . --baseline baseline.sarif --fail-on high+',
      },
    ],
  },
  {
    id: 'workspace',
    name: 'bluntcode workspace',
    synopsis: 'bluntcode workspace <list|add|show|tree|tags|delete> [args]',
    description: 'Manage registered workspaces, project metadata, directory trees, and tags.',
    subcommands: [
      {
        name: 'list',
        desc: 'List all registered workspaces with scan metrics',
        syntax: 'bluntcode workspace list [--json]',
      },
      {
        name: 'add',
        desc: 'Register a new workspace directory',
        syntax:
          'bluntcode workspace add <path> [--name <name>] [--profile local|quick|standard|deep|pentest] [--json]',
      },
      {
        name: 'show',
        desc: 'Display workspace metadata, last scan, and tags',
        syntax: 'bluntcode workspace show <id|path> [--json]',
      },
      {
        name: 'tree',
        desc: 'View file structure, sizes, and excluded paths',
        syntax: 'bluntcode workspace tree <id|path> [--path <subpath>] [--json]',
      },
      {
        name: 'tags',
        desc: 'View or set workspace tags',
        syntax: 'bluntcode workspace tags <id|path> [--set "tag1,tag2"] [--json]',
      },
      {
        name: 'delete',
        desc: 'Remove a workspace registration',
        syntax: 'bluntcode workspace delete <id|path> [--json]',
      },
    ],
    flags: [
      { flag: '--json', type: 'bool', desc: 'Output structured JSON payload' },
      { flag: '--name', type: 'string', desc: 'Custom display name for workspace' },
      { flag: '--profile', type: 'string', desc: 'Default scan profile (local, quick, standard, deep, pentest)' },
      { flag: '--set', type: 'string', desc: 'Comma-separated tags to assign' },
      { flag: '--path', type: 'string', desc: 'Subpath within workspace for tree inspection' },
    ],
    examples: [
      { title: 'Register current directory', cmd: 'bluntcode workspace add . --name my-api' },
      { title: 'List all workspaces as JSON', cmd: 'bluntcode workspace list --json' },
      { title: 'Inspect workspace details', cmd: 'bluntcode workspace show my-api' },
      { title: 'Assign tags', cmd: 'bluntcode workspace tags my-api --set "backend,security,go"' },
      { title: 'Inspect source tree', cmd: 'bluntcode workspace tree my-api --path src' },
    ],
  },
  {
    id: 'findings',
    name: 'bluntcode findings',
    synopsis: 'bluntcode findings <search|list|preview> [args]',
    description: 'Search, filter, and inspect code findings across all scans with line-level source excerpts.',
    subcommands: [
      {
        name: 'search',
        desc: 'Global text search across finding messages and rules',
        syntax: 'bluntcode findings search <query> [--workspace <id>] [--severity <sev>] [--limit N] [--json]',
      },
      {
        name: 'list',
        desc: 'List findings for a scan or workspace',
        syntax:
          'bluntcode findings list <scan-id|path> [--severity <sev>] [--format text|json|jsonl|csv] [--output <file>]',
      },
      {
        name: 'preview',
        desc: 'Show source code excerpt with line numbers and caret',
        syntax: 'bluntcode findings preview <scan-id> <finding-id> [--lines N] [--json]',
      },
    ],
    flags: [
      { flag: '--workspace', type: 'string', desc: 'Scope search to specific workspace name or ID' },
      {
        flag: '--severity',
        type: 'string',
        desc: 'Filter by comma-separated severities (critical, high, medium, low, info)',
      },
      { flag: '--analyzer', type: 'string', desc: 'Filter by analyzer ID (e.g. semgrep, ruff, secrets)' },
      { flag: '--limit', type: 'int', desc: 'Maximum number of findings to output (default: 50)' },
      { flag: '--format', type: 'string', desc: 'Output format: text, json, jsonl, or csv (default: text)' },
      { flag: '--output', type: 'file', desc: 'Destination file path for export' },
      { flag: '--lines', type: 'int', desc: 'Context lines around preview excerpt (default: 5)' },
    ],
    examples: [
      { title: 'Search for hardcoded credentials', cmd: 'bluntcode findings search "AWS" --severity critical' },
      {
        title: 'List issues in current workspace as CSV',
        cmd: 'bluntcode findings list . --format csv --output issues.csv',
      },
      {
        title: 'Inspect source snippet for finding',
        cmd: 'bluntcode findings preview 99479be6... df7e5ede... --lines 8',
      },
    ],
  },
  {
    id: 'report',
    name: 'bluntcode report',
    synopsis: 'bluntcode report <scan-id|workspace-path> [options]',
    description: 'Generates and exports complete multi-tool audit reports in standard document formats.',
    flags: [
      {
        flag: '--format',
        type: 'string',
        desc: 'Report format: md (Markdown), sarif, html, json, csv, jsonl',
        def: 'md',
      },
      { flag: '--output', type: 'file', desc: 'Destination file path (default: stdout)' },
      { flag: '--json', type: 'bool', desc: 'Alias for --format json' },
    ],
    examples: [
      { title: 'Generate SonarQube-style Markdown report', cmd: 'bluntcode report . --format md' },
      {
        title: 'Generate standalone HTML audit report',
        cmd: 'bluntcode report . --format html --output audit.html',
      },
      { title: 'Export OASIS SARIF log', cmd: 'bluntcode report . --format sarif --output audit.sarif' },
      {
        title: 'Pipe JSON report into jq',
        cmd: 'bluntcode report . --format json | jq ".findings[] | select(.severity==\\"critical\\")"',
      },
    ],
  },
  {
    id: 'history',
    name: 'bluntcode history',
    synopsis: 'bluntcode history [workspace-id|path] [options]',
    description: 'Inspect scan history, track fix velocity, and compare two scans for regressions.',
    subcommands: [
      {
        name: 'list',
        desc: 'List historical scans for workspace or globally',
        syntax: 'bluntcode history [workspace] [--limit N] [--json]',
      },
      {
        name: 'compare',
        desc: 'Diff two scans to show new, fixed, and persistent findings',
        syntax: 'bluntcode history compare <scan-1-id> <scan-2-id> [--json]',
      },
      {
        name: 'delete',
        desc: 'Delete a historical scan record',
        syntax: 'bluntcode history delete <scan-id> [--json]',
      },
    ],
    flags: [
      { flag: '--limit', type: 'int', desc: 'Maximum number of scans to display (default: 20)' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON payload' },
    ],
    examples: [
      { title: 'List recent scans in workspace', cmd: 'bluntcode history . --limit 10' },
      { title: 'Compare baseline and current scan', cmd: 'bluntcode history compare b71d4a... 99479b...' },
      { title: 'Delete an obsolete scan', cmd: 'bluntcode history delete 0c5cc632...' },
    ],
  },
  {
    id: 'prune',
    name: 'bluntcode prune',
    synopsis: 'bluntcode prune <path> [--keep N]',
    description:
      'Prune old scans for a workspace, keeping only the N most recent terminal scans. Running scans are never deleted.',
    flags: [{ flag: '--keep', type: 'int', desc: 'Number of recent terminal scans to keep (1-100)', def: '20' }],
    examples: [
      { title: 'Prune old scans for current directory', cmd: 'bluntcode prune .' },
      { title: 'Keep the 50 most recent scans', cmd: 'bluntcode prune . --keep 50' },
    ],
  },
  {
    id: 'suppress',
    name: 'bluntcode suppress',
    synopsis: 'bluntcode suppress <list|add|remove|import> <workspace> [options]',
    description: 'Manage suppressed false positives permanently across scans by SHA-256 fingerprint hash.',
    subcommands: [
      {
        name: 'list',
        desc: 'List active suppressions for a workspace',
        syntax: 'bluntcode suppress list <workspace> [--json|--csv]',
      },
      {
        name: 'add',
        desc: 'Suppress a finding by fingerprint hash',
        syntax: 'bluntcode suppress add <workspace> --fingerprint <hash> [--reason <text>]',
      },
      {
        name: 'remove',
        desc: 'Remove a suppression to re-enable finding',
        syntax: 'bluntcode suppress remove <workspace> --fingerprint <hash>',
      },
      {
        name: 'import',
        desc: 'Batch import suppressions from a CSV file',
        syntax: 'bluntcode suppress import <workspace> <csv-file>',
      },
    ],
    flags: [
      { flag: '--fingerprint', type: 'hash', desc: 'SHA-256 fingerprint hash of finding to suppress' },
      { flag: '--reason', type: 'string', desc: 'Audit justification reason for suppression' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON array' },
      { flag: '--csv', type: 'bool', desc: 'Output suppressions as CSV' },
    ],
    examples: [
      { title: 'List suppressions for workspace', cmd: 'bluntcode suppress list .' },
      {
        title: 'Suppress a false positive finding',
        cmd: 'bluntcode suppress add . --fingerprint b1242b... --reason "Mock secret in unit test"',
      },
      { title: 'Batch import suppressions from audit CSV', cmd: 'bluntcode suppress import . suppressions.csv' },
    ],
  },
  {
    id: 'rules',
    name: 'bluntcode rules',
    synopsis: 'bluntcode rules <list|disable|enable|overrides> <workspace> [options]',
    description: 'Configure workspace file exclusions, path overrides, and toggle individual rules.',
    subcommands: [
      {
        name: 'list',
        desc: 'List all rule toggles and path exclusion overrides',
        syntax: 'bluntcode rules list <workspace> [--json]',
      },
      {
        name: 'disable',
        desc: 'Disable a rule pattern from scanning',
        syntax: 'bluntcode rules disable <workspace> <rule-or-path>',
      },
      {
        name: 'enable',
        desc: 'Re-enable a rule pattern',
        syntax: 'bluntcode rules enable <workspace> <rule-or-path>',
      },
      {
        name: 'overrides',
        desc: 'View or set comma-separated path exclusions',
        syntax: 'bluntcode rules overrides <workspace> [--set "path1,path2"]',
      },
    ],
    flags: [
      {
        flag: '--set',
        type: 'string',
        desc: 'Comma-separated list of path exclusion globs (e.g. "dist/**,vendor/**")',
      },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON payload' },
    ],
    examples: [
      { title: 'Inspect active workspace rules', cmd: 'bluntcode rules list .' },
      {
        title: 'Exclude test fixtures directory',
        cmd: 'bluntcode rules overrides . --set "dist/**,build/**,tests/fixtures/**"',
      },
      { title: 'Disable a specific analyzer rule', cmd: 'bluntcode rules disable . "todo.fixme"' },
    ],
  },
  {
    id: 'tools',
    name: 'bluntcode tools',
    synopsis: 'bluntcode tools <list|install|uninstall|repair|update> [args]',
    description:
      'Inspect status, install, repair, and update hermetic analyzer binaries (Ruff, Biome, Semgrep, SonarQube, etc.).',
    subcommands: [
      {
        name: 'list',
        desc: 'List all managed tools, versions, and installation states',
        syntax: 'bluntcode tools list [--json]',
      },
      {
        name: 'install',
        desc: 'Download and verify a pinned analyzer binary',
        syntax: 'bluntcode tools install <tool-id>',
      },
      {
        name: 'uninstall',
        desc: 'Remove downloaded tool files and reclaim disk space',
        syntax: 'bluntcode tools uninstall <tool-id> [--json]',
      },
      {
        name: 'repair',
        desc: 'Force re-download and repair of damaged tool',
        syntax: 'bluntcode tools repair <tool-id>',
      },
      {
        name: 'update',
        desc: 'Refresh tool configuration to latest pinned version',
        syntax: 'bluntcode tools update <tool-id>',
      },
    ],
    flags: [{ flag: '--json', type: 'bool', desc: 'Output tool states as JSON array' }],
    examples: [
      { title: 'Inspect installed analyzers', cmd: 'bluntcode tools list' },
      { title: 'Install the Semgrep analyzer', cmd: 'bluntcode tools install semgrep' },
      { title: 'Repair Gitleaks binary installation', cmd: 'bluntcode tools repair gitleaks-secrets' },
    ],
  },
  {
    id: 'pentest',
    name: 'bluntcode pentest',
    synopsis: 'bluntcode pentest probe <url> [options]',
    description:
      'Perform active DAST security header probing, TLS analysis, and dynamic vulnerability assessment against HTTP endpoints.',
    subcommands: [
      {
        name: 'probe',
        desc: 'Probe URL endpoint for security misconfigurations',
        syntax:
          'bluntcode pentest probe <url> [--scope standard|full|spider] [--auth-mode bearer|basic|cookie] [--auth-token <token>] [--json]',
      },
    ],
    flags: [
      { flag: '--scope', type: 'string', desc: 'Probing scope: standard, full, or spider (default: standard)' },
      { flag: '--auth-mode', type: 'string', desc: 'Authentication scheme: bearer, basic, or cookie' },
      { flag: '--auth-token', type: 'string', desc: 'Credentials or token to authenticate probe requests' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON audit results' },
    ],
    examples: [
      { title: 'Probe local development server', cmd: 'bluntcode pentest probe http://localhost:3000' },
      {
        title: 'Deep authenticated API probe',
        cmd: 'bluntcode pentest probe https://api.staging.internal --scope full --auth-mode bearer --auth-token "eyJh..."',
      },
      {
        title: 'Export probe results as JSON',
        cmd: 'bluntcode pentest probe https://myapp.local --json > pentest-audit.json',
      },
    ],
  },
  {
    id: 'stats',
    name: 'bluntcode stats / trends / risk',
    synopsis: 'bluntcode <stats|trends|risk> [workspace] [options]',
    description:
      'Calculate global or workspace metrics, historical severity trends, and a weighted risk score (unbounded) with letter grades A–D (A 0–4, B 5–19, C 20–49, D 50+).',
    subcommands: [
      {
        name: 'stats',
        desc: 'Print scan count and finding totals',
        syntax: 'bluntcode stats [workspace] [--json]',
      },
      {
        name: 'trends',
        desc: 'Historical severity counts over time',
        syntax: 'bluntcode trends <workspace> [--limit N] [--json]',
      },
      {
        name: 'risk',
        desc: 'Calculate a weighted risk score (unbounded) with letter grades A–D (A 0–4, B 5–19, C 20–49, D 50+)',
        syntax: 'bluntcode risk <workspace> [--json]',
      },
    ],
    flags: [
      { flag: '--limit', type: 'int', desc: 'Number of past scans to include in trendline (default: 10)' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON payload' },
    ],
    examples: [
      { title: 'View global statistics', cmd: 'bluntcode stats' },
      { title: 'View workspace risk score and grade', cmd: 'bluntcode risk .' },
      { title: 'Inspect severity trendline table', cmd: 'bluntcode trends . --limit 15' },
    ],
  },
  {
    id: 'diagnostics',
    name: 'bluntcode doctor / config / update',
    synopsis: 'bluntcode <doctor|config|update> [options]',
    description:
      'Run environment health checks, view effective directory configurations, and check for new releases.',
    subcommands: [
      {
        name: 'doctor',
        desc: 'Diagnose runtime environment, PATH, and tool installations',
        syntax: 'bluntcode doctor [--fix] [--json]',
      },
      {
        name: 'config',
        desc: 'Print resolved directory paths and configurations',
        syntax: 'bluntcode config [--json]',
      },
      {
        name: 'update',
        desc: 'Check for newer Blunt Code releases on GitHub',
        syntax: 'bluntcode update check [--json]',
      },
    ],
    flags: [
      { flag: '--fix', type: 'bool', desc: 'Automatically repair detected issues' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON diagnostic payload' },
    ],
    examples: [
      { title: 'Check system health', cmd: 'bluntcode doctor' },
      { title: 'Self-heal environment issues', cmd: 'bluntcode doctor --fix' },
      { title: 'Check for software updates', cmd: 'bluntcode update check' },
    ],
  },
  {
    id: 'clean',
    name: 'bluntcode clean',
    synopsis: 'bluntcode clean [--logs] [--cache] [--vacuum] [--all] [--json]',
    description:
      'Reclaim disk space by purging old scan logs, clearing Trivy vulnerability database caches (~1.3 GB), and defragmenting the SQLite database.',
    flags: [
      { flag: '--logs', type: 'bool', desc: 'Prune scan logs older than 7 days' },
      { flag: '--cache', type: 'bool', desc: 'Clear Trivy vulnerability database cache' },
      { flag: '--vacuum', type: 'bool', desc: 'Compact SQLite database (VACUUM)' },
      { flag: '--all', type: 'bool', desc: 'Perform all cleanup operations (default if no flags given)' },
      { flag: '--json', type: 'bool', desc: 'Output cleanup summary in JSON format' },
    ],
    examples: [
      { title: 'Clean all caches and prune old logs', cmd: 'bluntcode clean' },
      { title: 'Prune only scan logs older than 7 days', cmd: 'bluntcode clean --logs' },
      { title: 'Clear Trivy vulnerability database cache as JSON', cmd: 'bluntcode clean --cache --json' },
    ],
  },
  {
    id: 'auth',
    name: 'bluntcode auth',
    synopsis: 'bluntcode auth <login|status|logout> [github|bitbucket]',
    description:
      'Manage GitHub and Bitbucket credentials used by pull-request integrations. Tokens are read from stdin, never command-line arguments, and status never prints them.',
    subcommands: [
      {
        name: 'login',
        desc: 'Store a token in the encrypted vault; Bitbucket user API tokens use --email',
        syntax: 'bluntcode auth login github|bitbucket [--email <email>]',
      },
      {
        name: 'status',
        desc: 'Show credential source and kind for one or both hosts',
        syntax: 'bluntcode auth status [github|bitbucket]',
      },
      {
        name: 'logout',
        desc: "Remove only Blunt Code's stored vault credential",
        syntax: 'bluntcode auth logout github|bitbucket',
      },
    ],
    examples: [
      {
        title: 'Store a GitHub token without putting it in argv',
        cmd: '$env:GH_PAT | bluntcode auth login github',
      },
      {
        title: 'Store a Bitbucket user API token',
        cmd: '$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com',
      },
      { title: 'Inspect credential sources safely', cmd: 'bluntcode auth status' },
      { title: 'Remove the stored Bitbucket credential', cmd: 'bluntcode auth logout bitbucket' },
    ],
  },
  {
    id: 'agent',
    name: 'bluntcode agent / llm / mcp',
    synopsis: 'bluntcode <agent|llm|mcp> [options]',
    description:
      'Commands optimized for AI coding assistants (Claude, Gemini, Cursor, Antigravity) with zero-browser JSON outputs.',
    subcommands: [
      {
        name: 'mcp',
        desc: 'Let a local coding agent claim issues and verify edits with a fresh scan over stdio.',
        syntax: 'bluntcode mcp --workspace <directory> [--profile local|quick]',
      },
      { name: 'agent docs', desc: 'Print llm.txt developer guidance to stdout', syntax: 'bluntcode agent docs' },
      {
        name: 'agent scan',
        desc: 'Run scan with automatic --json and --quiet defaults',
        syntax: 'bluntcode agent scan <path> [scan flags]',
      },
      {
        name: 'llm',
        desc: "Alias for 'agent docs': print the llm.txt agent guide to stdout",
        syntax: 'bluntcode llm',
      },
    ],
    examples: [
      { title: 'Print agent instructions (llm.txt)', cmd: 'bluntcode agent docs' },
      { title: 'Agent scan with machine-readable defaults', cmd: 'bluntcode agent scan .' },
      { title: 'Start an MCP server for this folder', cmd: 'bluntcode mcp --workspace .' },
      { title: 'Print agent guide (llm.txt)', cmd: 'bluntcode llm' },
    ],
  },
];
