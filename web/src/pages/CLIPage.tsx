import { useMemo, useState } from 'react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import { copyToClipboard } from '../lib/clipboard';
import { buildScanCommand, validateCliCommandValue } from '../lib/cliCommand';
import { PageHeader } from '../components/PageHeader';
import { Button } from '../components/ui/button';
import { Badge } from '../components/ui/badge';
import {
  Terminal,
  Copy,
  Check,
  Search,
  Shield,
  Bot,
  Sliders,
  GitBranch,
} from 'lucide-react';

interface CLICommand {
  id: string;
  name: string;
  category: string;
  synopsis: string;
  description: string;
  badge?: string;
  flags?: { flag: string; type: string; desc: string; def?: string }[];
  examples?: { title: string; cmd: string }[];
  subcommands?: { name: string; desc: string; syntax: string }[];
}

const COMMANDS: CLICommand[] = [
  {
    id: 'scan',
    name: 'bluntcode scan',
    category: 'Scans & CI Gates',
    synopsis: 'bluntcode scan <path> [options]',
    description:
      'Runs an automated, headless quality and security scan on any folder. Exits 0 when clean and 1 when the gate trips; see Standard Exit Codes for the rest.',
    badge: 'Core / CI Gate',
    flags: [
      { flag: '--profile', type: 'string', desc: 'Profile: local, quick, standard, deep, or pentest', def: 'standard' },
      { flag: '--target', type: 'string', desc: 'Pentest profile only: URL of the running app the DAST probe requests (loopback only in offline mode)' },
      { flag: '--fail-on', type: 'severity+', desc: 'Exit 1 if findings remain at or above severity (e.g. high+, critical, medium+)' },
      { flag: '--max-findings', type: 'int', desc: 'Exit 1 if total findings exceed N' },
      { flag: '--baseline', type: 'id|sarif', desc: 'Baseline scan ID or SARIF file; only trip gate on NEW findings (CLI only — not yet in the web app)' },
      { flag: '--format', type: 'string', desc: 'Output format: text, json, github, sarif, csv, jsonl, markdown', def: 'text' },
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
      { title: 'CI gate failing on high/critical issues', cmd: 'bluntcode scan . --fail-on high+ --format github' },
      { title: 'Export OASIS SARIF for GitHub Code Scanning', cmd: 'bluntcode scan . --format sarif --output audit.sarif' },
      { title: 'Compare against baseline in pull request', cmd: 'bluntcode scan . --baseline baseline.sarif --fail-on high+' },
    ],
  },
  {
    id: 'workspace',
    name: 'bluntcode workspace',
    category: 'Workspaces',
    synopsis: 'bluntcode workspace <list|add|show|tree|tags|delete> [args]',
    description: 'Manage registered workspaces, project metadata, directory trees, and tags.',
    badge: 'Management',
    subcommands: [
      { name: 'list', desc: 'List all registered workspaces with scan metrics', syntax: 'bluntcode workspace list [--json]' },
      { name: 'add', desc: 'Register a new workspace directory', syntax: 'bluntcode workspace add <path> [--name <name>] [--profile local|quick|standard|deep|pentest] [--json]' },
      { name: 'show', desc: 'Display workspace metadata, last scan, and tags', syntax: 'bluntcode workspace show <id|path> [--json]' },
      { name: 'tree', desc: 'View file structure, sizes, and excluded paths', syntax: 'bluntcode workspace tree <id|path> [--path <subpath>] [--json]' },
      { name: 'tags', desc: 'View or set workspace tags', syntax: 'bluntcode workspace tags <id|path> [--set "tag1,tag2"] [--json]' },
      { name: 'delete', desc: 'Remove a workspace registration', syntax: 'bluntcode workspace delete <id|path> [--json]' },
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
    category: 'Findings & Code',
    synopsis: 'bluntcode findings <search|list|preview> [args]',
    description: 'Search, filter, and inspect code findings across all scans with line-level source excerpts.',
    badge: 'Code Inspection',
    subcommands: [
      { name: 'search', desc: 'Global text search across finding messages and rules', syntax: 'bluntcode findings search <query> [--workspace <id>] [--severity <sev>] [--limit N] [--json]' },
      { name: 'list', desc: 'List findings for a scan or workspace', syntax: 'bluntcode findings list <scan-id|path> [--severity <sev>] [--format text|json|jsonl|csv] [--output <file>]' },
      { name: 'preview', desc: 'Show source code excerpt with line numbers and caret', syntax: 'bluntcode findings preview <scan-id> <finding-id> [--lines N] [--json]' },
    ],
    flags: [
      { flag: '--workspace', type: 'string', desc: 'Scope search to specific workspace name or ID' },
      { flag: '--severity', type: 'string', desc: 'Filter by comma-separated severities (critical, high, medium, low, info)' },
      { flag: '--analyzer', type: 'string', desc: 'Filter by analyzer ID (e.g. semgrep, ruff, secrets)' },
      { flag: '--limit', type: 'int', desc: 'Maximum number of findings to output (default: 50)' },
      { flag: '--format', type: 'string', desc: 'Output format: text, json, jsonl, or csv (default: text)' },
      { flag: '--output', type: 'file', desc: 'Destination file path for export' },
      { flag: '--lines', type: 'int', desc: 'Context lines around preview excerpt (default: 5)' },
    ],
    examples: [
      { title: 'Search for hardcoded credentials', cmd: 'bluntcode findings search "AWS" --severity critical' },
      { title: 'List issues in current workspace as CSV', cmd: 'bluntcode findings list . --format csv --output issues.csv' },
      { title: 'Inspect source snippet for finding', cmd: 'bluntcode findings preview 99479be6... df7e5ede... --lines 8' },
    ],
  },
  {
    id: 'report',
    name: 'bluntcode report',
    category: 'Reports & Exports',
    synopsis: 'bluntcode report <scan-id|workspace-path> [options]',
    description: 'Generates and exports complete multi-tool audit reports in standard document formats.',
    badge: 'Exporters',
    flags: [
      { flag: '--format', type: 'string', desc: 'Report format: md (Markdown), sarif, html, json, csv, jsonl', def: 'md' },
      { flag: '--output', type: 'file', desc: 'Destination file path (default: stdout)' },
      { flag: '--json', type: 'bool', desc: 'Alias for --format json' },
    ],
    examples: [
      { title: 'Generate SonarQube-style Markdown report', cmd: 'bluntcode report . --format md' },
      { title: 'Generate standalone HTML audit report', cmd: 'bluntcode report . --format html --output audit.html' },
      { title: 'Export OASIS SARIF log', cmd: 'bluntcode report . --format sarif --output audit.sarif' },
      { title: 'Pipe JSON report into jq', cmd: 'bluntcode report . --format json | jq ".findings[] | select(.severity==\\"critical\\")"' },
    ],
  },
  {
    id: 'history',
    name: 'bluntcode history',
    category: 'Audit & History',
    synopsis: 'bluntcode history [workspace-id|path] [options]',
    description: 'Inspect scan history, track fix velocity, and compare two scans for regressions.',
    badge: 'Audit Trail',
    subcommands: [
      { name: 'list', desc: 'List historical scans for workspace or globally', syntax: 'bluntcode history [workspace] [--limit N] [--json]' },
      { name: 'compare', desc: 'Diff two scans to show new, fixed, and persistent findings', syntax: 'bluntcode history compare <scan-1-id> <scan-2-id> [--json]' },
      { name: 'delete', desc: 'Delete a historical scan record', syntax: 'bluntcode history delete <scan-id> [--json]' },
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
    category: 'Audit & History',
    synopsis: 'bluntcode prune <path> [--keep N]',
    description: 'Prune old scans for a workspace, keeping only the N most recent terminal scans. Running scans are never deleted.',
    badge: 'Maintenance',
    flags: [
      { flag: '--keep', type: 'int', desc: 'Number of recent terminal scans to keep (1-100)', def: '20' },
    ],
    examples: [
      { title: 'Prune old scans for current directory', cmd: 'bluntcode prune .' },
      { title: 'Keep the 50 most recent scans', cmd: 'bluntcode prune . --keep 50' },
    ],
  },
  {
    id: 'suppress',
    name: 'bluntcode suppress',
    category: 'Suppressions & Rules',
    synopsis: 'bluntcode suppress <list|add|remove|import> <workspace> [options]',
    description: 'Manage suppressed false positives permanently across scans by SHA-256 fingerprint hash.',
    badge: 'Triage',
    subcommands: [
      { name: 'list', desc: 'List active suppressions for a workspace', syntax: 'bluntcode suppress list <workspace> [--json|--csv]' },
      { name: 'add', desc: 'Suppress a finding by fingerprint hash', syntax: 'bluntcode suppress add <workspace> --fingerprint <hash> [--reason <text>]' },
      { name: 'remove', desc: 'Remove a suppression to re-enable finding', syntax: 'bluntcode suppress remove <workspace> --fingerprint <hash>' },
      { name: 'import', desc: 'Batch import suppressions from a CSV file', syntax: 'bluntcode suppress import <workspace> <csv-file>' },
    ],
    flags: [
      { flag: '--fingerprint', type: 'hash', desc: 'SHA-256 fingerprint hash of finding to suppress' },
      { flag: '--reason', type: 'string', desc: 'Audit justification reason for suppression' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON array' },
      { flag: '--csv', type: 'bool', desc: 'Output suppressions as CSV' },
    ],
    examples: [
      { title: 'List suppressions for workspace', cmd: 'bluntcode suppress list .' },
      { title: 'Suppress a false positive finding', cmd: 'bluntcode suppress add . --fingerprint b1242b... --reason "Mock secret in unit test"' },
      { title: 'Batch import suppressions from audit CSV', cmd: 'bluntcode suppress import . suppressions.csv' },
    ],
  },
  {
    id: 'rules',
    name: 'bluntcode rules',
    category: 'Suppressions & Rules',
    synopsis: 'bluntcode rules <list|disable|enable|overrides> <workspace> [options]',
    description: 'Configure workspace file exclusions, path overrides, and toggle individual rules.',
    badge: 'Configuration',
    subcommands: [
      { name: 'list', desc: 'List all rule toggles and path exclusion overrides', syntax: 'bluntcode rules list <workspace> [--json]' },
      { name: 'disable', desc: 'Disable a rule pattern from scanning', syntax: 'bluntcode rules disable <workspace> <rule-or-path>' },
      { name: 'enable', desc: 'Re-enable a rule pattern', syntax: 'bluntcode rules enable <workspace> <rule-or-path>' },
      { name: 'overrides', desc: 'View or set comma-separated path exclusions', syntax: 'bluntcode rules overrides <workspace> [--set "path1,path2"]' },
    ],
    flags: [
      { flag: '--set', type: 'string', desc: 'Comma-separated list of path exclusion globs (e.g. "dist/**,vendor/**")' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON payload' },
    ],
    examples: [
      { title: 'Inspect active workspace rules', cmd: 'bluntcode rules list .' },
      { title: 'Exclude test fixtures directory', cmd: 'bluntcode rules overrides . --set "dist/**,build/**,tests/fixtures/**"' },
      { title: 'Disable a specific analyzer rule', cmd: 'bluntcode rules disable . "todo.fixme"' },
    ],
  },
  {
    id: 'tools',
    name: 'bluntcode tools',
    category: 'Analyzer Toolchain',
    synopsis: 'bluntcode tools <list|install|uninstall|repair|update> [args]',
    description: 'Inspect status, install, repair, and update hermetic analyzer binaries (Ruff, Biome, Semgrep, SonarQube, etc.).',
    badge: 'Toolchain',
    subcommands: [
      { name: 'list', desc: 'List all managed tools, versions, and installation states', syntax: 'bluntcode tools list [--json]' },
      { name: 'install', desc: 'Download and verify a pinned analyzer binary', syntax: 'bluntcode tools install <tool-id>' },
      { name: 'uninstall', desc: 'Remove downloaded tool files and reclaim disk space', syntax: 'bluntcode tools uninstall <tool-id> [--json]' },
      { name: 'repair', desc: 'Force re-download and repair of damaged tool', syntax: 'bluntcode tools repair <tool-id>' },
      { name: 'update', desc: 'Refresh tool configuration to latest pinned version', syntax: 'bluntcode tools update <tool-id>' },
    ],
    flags: [
      { flag: '--json', type: 'bool', desc: 'Output tool states as JSON array' },
    ],
    examples: [
      { title: 'Inspect installed analyzers', cmd: 'bluntcode tools list' },
      { title: 'Install the Semgrep analyzer', cmd: 'bluntcode tools install semgrep' },
      { title: 'Repair Gitleaks binary installation', cmd: 'bluntcode tools repair gitleaks-secrets' },
    ],
  },
  {
    id: 'pentest',
    name: 'bluntcode pentest',
    category: 'Dynamic Pentest',
    synopsis: 'bluntcode pentest probe <url> [options]',
    description: 'Perform active DAST security header probing, TLS analysis, and dynamic vulnerability assessment against HTTP endpoints.',
    badge: 'DAST Probing',
    subcommands: [
      { name: 'probe', desc: 'Probe URL endpoint for security misconfigurations', syntax: 'bluntcode pentest probe <url> [--scope standard|full|spider] [--auth-mode bearer|basic|cookie] [--auth-token <token>] [--json]' },
    ],
    flags: [
      { flag: '--scope', type: 'string', desc: 'Probing scope: standard, full, or spider (default: standard)' },
      { flag: '--auth-mode', type: 'string', desc: 'Authentication scheme: bearer, basic, or cookie' },
      { flag: '--auth-token', type: 'string', desc: 'Credentials or token to authenticate probe requests' },
      { flag: '--json', type: 'bool', desc: 'Output structured JSON audit results' },
    ],
    examples: [
      { title: 'Probe local development server', cmd: 'bluntcode pentest probe http://localhost:3000' },
      { title: 'Deep authenticated API probe', cmd: 'bluntcode pentest probe https://api.staging.internal --scope full --auth-mode bearer --auth-token "eyJh..."' },
      { title: 'Export probe results as JSON', cmd: 'bluntcode pentest probe https://myapp.local --json > pentest-audit.json' },
    ],
  },
  {
    id: 'stats',
    name: 'bluntcode stats / trends / risk',
    category: 'Metrics & Trends',
    synopsis: 'bluntcode <stats|trends|risk> [workspace] [options]',
    description: 'Calculate global or workspace metrics, historical severity trends, and a weighted risk score (unbounded) with letter grades A–D (A 0–4, B 5–19, C 20–49, D 50+).',
    badge: 'Analytics',
    subcommands: [
      { name: 'stats', desc: 'Print scan count and finding totals', syntax: 'bluntcode stats [workspace] [--json]' },
      { name: 'trends', desc: 'Historical severity counts over time', syntax: 'bluntcode trends <workspace> [--limit N] [--json]' },
      { name: 'risk', desc: 'Calculate a weighted risk score (unbounded) with letter grades A–D (A 0–4, B 5–19, C 20–49, D 50+)', syntax: 'bluntcode risk <workspace> [--json]' },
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
    category: 'Diagnostics & System',
    synopsis: 'bluntcode <doctor|config|update> [options]',
    description: 'Run environment health checks, view effective directory configurations, and check for new releases.',
    badge: 'System',
    subcommands: [
      { name: 'doctor', desc: 'Diagnose runtime environment, PATH, and tool installations', syntax: 'bluntcode doctor [--fix] [--json]' },
      { name: 'config', desc: 'Print resolved directory paths and configurations', syntax: 'bluntcode config [--json]' },
      { name: 'update', desc: 'Check for newer Blunt Code releases on GitHub', syntax: 'bluntcode update check [--json]' },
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
    category: 'Diagnostics & System',
    synopsis: 'bluntcode clean [--logs] [--cache] [--vacuum] [--all] [--json]',
    description: 'Reclaim disk space by purging old scan logs, clearing Trivy vulnerability database caches (~1.3 GB), and defragmenting the SQLite database.',
    badge: 'Maintenance',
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
    category: 'Integrations',
    synopsis: 'bluntcode auth <login|status|logout> [github|bitbucket]',
    description: 'Manage GitHub and Bitbucket credentials used by pull-request integrations. Tokens are read from stdin, never command-line arguments, and status never prints them.',
    badge: 'Security',
    subcommands: [
      { name: 'login', desc: 'Store a token in the encrypted vault; Bitbucket user API tokens use --email', syntax: 'bluntcode auth login github|bitbucket [--email <email>]' },
      { name: 'status', desc: 'Show credential source and kind for one or both hosts', syntax: 'bluntcode auth status [github|bitbucket]' },
      { name: 'logout', desc: "Remove only Blunt Code's stored vault credential", syntax: 'bluntcode auth logout github|bitbucket' },
    ],
    examples: [
      { title: 'Store a GitHub token without putting it in argv', cmd: '$env:GH_PAT | bluntcode auth login github' },
      { title: 'Store a Bitbucket user API token', cmd: '$env:BB_TOKEN | bluntcode auth login bitbucket --email you@company.com' },
      { title: 'Inspect credential sources safely', cmd: 'bluntcode auth status' },
      { title: 'Remove the stored Bitbucket credential', cmd: 'bluntcode auth logout bitbucket' },
    ],
  },
  {
    id: 'agent',
    name: 'bluntcode agent / llm',
    category: 'AI Agents & Automation',
    synopsis: 'bluntcode <agent|llm> [options]',
    description: 'Commands optimized for AI coding assistants (Claude, Gemini, Cursor, Antigravity) with zero-browser JSON outputs.',
    badge: 'Agent Ready',
    subcommands: [
      { name: 'agent docs', desc: 'Print llm.txt developer guidance to stdout', syntax: 'bluntcode agent docs' },
      { name: 'agent scan', desc: 'Run scan with automatic --json and --quiet defaults', syntax: 'bluntcode agent scan <path> [scan flags]' },
      { name: 'llm', desc: "Alias for 'agent docs': print the llm.txt agent guide to stdout", syntax: 'bluntcode llm' },
    ],
    examples: [
      { title: 'Print agent instructions (llm.txt)', cmd: 'bluntcode agent docs' },
      { title: 'Agent scan with machine-readable defaults', cmd: 'bluntcode agent scan .' },
      { title: 'Print agent guide (llm.txt)', cmd: 'bluntcode llm' },
    ],
  },
];

// String.raw keeps PowerShell paths (.\install.ps1, ...\Programs\BluntCode) and
// the `\` shell line-continuations intact; a plain template literal would eat them.
const CI_WORKFLOW_GITHUB = String.raw`name: Blunt Code Security & Quality Gate

on:
  push:
    branches: [ main ]
  pull_request:
    branches: [ main ]

jobs:
  bluntcode:
    name: Local Static Analysis
    runs-on: windows-latest

    steps:
      - name: Checkout repository
        uses: actions/checkout@v4

      - name: Install Blunt Code
        run: |
          Invoke-WebRequest -Uri "https://github.com/sanketpatel32/Blunt-code/releases/latest/download/install-latest.ps1" -OutFile install.ps1
          .\install.ps1 -SkipBrowser
          echo "$env:LOCALAPPDATA\Programs\BluntCode" >> $env:GITHUB_PATH

      - name: Run Blunt Code Quality & Security Scan
        run: |
          bluntcode scan . \
            --profile standard \
            --fail-on high+ \
            --format sarif \
            --output bluntcode-results.sarif

      - name: Upload SARIF to GitHub Code Scanning
        uses: github/codeql-action/upload-sarif@v3
        if: always()
        with:
          sarif_file: bluntcode-results.sarif
`;

const CI_WORKFLOW_GITLAB = `stages:
  - test

bluntcode_audit:
  stage: test
  tags:
    - windows
  script:
    - bluntcode scan . --profile standard --fail-on high+ --format json --output report.json
  artifacts:
    when: always
    paths:
      - report.json
    reports:
      sast: report.json
`;

const PRE_COMMIT_HOOK = `#!/bin/sh
# .git/hooks/pre-commit
# Prevent committing code with Critical or High severity security vulnerabilities

echo "Running Blunt Code pre-commit quality check..."
bluntcode scan . --profile quick --fail-on high+ --quiet

if [ $? -ne 0 ]; then
  echo ""
  echo "❌ Blunt Code gate failed: Critical or High findings detected."
  echo "Run 'bluntcode scan .' or 'bluntcode' GUI to review and fix issues."
  exit 1
fi

echo "✅ Blunt Code passed."
exit 0
`;

export function CLIPage() {
  const meta = useLoad(api.meta, []);
  const [tab, setTab] = useState<'reference' | 'ci' | 'builder'>('reference');
  const [search, setSearch] = useState('');
  const [selectedId, setSelectedId] = useState<string>(COMMANDS[0].id);
  const [copiedText, setCopiedText] = useState<string | null>(null);

  // Command Builder State
  const [builderTarget, setBuilderTarget] = useState('.');
  const [builderProfile, setBuilderProfile] = useState('standard');
  const [builderFailOn, setBuilderFailOn] = useState('high+');
  const [builderFormat, setBuilderFormat] = useState('sarif');
  const [builderOutput, setBuilderOutput] = useState('audit.sarif');
  const [builderQuiet, setBuilderQuiet] = useState(false);
  const [builderIncremental, setBuilderIncremental] = useState(false);

  const filteredCommands = useMemo(() => {
    if (!search.trim()) return COMMANDS;
    const q = search.toLowerCase();
    return COMMANDS.filter((cmd) => (
      cmd.name.toLowerCase().includes(q) ||
      cmd.description.toLowerCase().includes(q) ||
      cmd.synopsis.toLowerCase().includes(q) ||
      cmd.flags?.some((f) => f.flag.toLowerCase().includes(q) || f.desc.toLowerCase().includes(q)) ||
      cmd.examples?.some((e) => e.cmd.toLowerCase().includes(q) || e.title.toLowerCase().includes(q)) ||
      cmd.subcommands?.some((s) => s.name.toLowerCase().includes(q) || s.desc.toLowerCase().includes(q))
    ));
  }, [search]);

  const navGroups = useMemo(() => {
    const groups: { category: string; commands: CLICommand[] }[] = [];
    for (const cmd of filteredCommands) {
      const group = groups.find((g) => g.category === cmd.category);
      if (group) group.commands.push(cmd);
      else groups.push({ category: cmd.category, commands: [cmd] });
    }
    return groups;
  }, [filteredCommands]);

  // Selection survives searches: if the current pick is filtered out, the
  // first match takes over rather than leaving a blank pane.
  const activeCmd = filteredCommands.find((c) => c.id === selectedId) ?? filteredCommands[0];

  const copy = async (text: string) => {
    if (await copyToClipboard(text)) {
      setCopiedText(text);
      setTimeout(() => setCopiedText(null), 2000);
    }
  };

  const builderTargetError = validateCliCommandValue(builderTarget, 'Target path', { required: true });
  const builderOutputError = validateCliCommandValue(builderOutput, 'Output file');
  const builderCommandError = builderTargetError ?? builderOutputError;

  const generatedBuilderCommand = useMemo(() => {
    if (builderCommandError) return '';
    return buildScanCommand({
      target: builderTarget,
      profile: builderProfile,
      failOn: builderFailOn,
      format: builderFormat,
      output: builderOutput,
      incremental: builderIncremental,
      quiet: builderQuiet,
    });
  }, [builderCommandError, builderTarget, builderProfile, builderFailOn, builderFormat, builderOutput, builderIncremental, builderQuiet]);

  return (
    <div className="page wide cli-page">
      <PageHeader
        title="Command-Line Interface (CLI)"
        badge={meta.data?.version ? <Badge variant="secondary" className="text-xs font-mono">v{meta.data.version}</Badge> : undefined}
      />

      {/* Hero Overview Card */}
      <section className="cli-hero">
        <div className="cli-hero-top">
          <div>
            <h2 className="cli-hero-title">
              <Terminal size={20} />
              <code>bluntcode</code> CLI {meta.data?.version && <span className="badge">v{meta.data.version}</span>}
            </h2>
            <p className="cli-hero-desc">
              Headless code security analysis, vulnerability probing, and project metrics for Windows.
            </p>
          </div>
          <div className="cli-badges">
            <span className="badge">
              <Shield size={13} /> 100% Local & Hermetic
            </span>
            <span className="badge">
              <GitBranch size={13} /> CI Exit Codes
            </span>
            <span className="badge">
              <Bot size={13} /> Agent Ready
            </span>
          </div>
        </div>

        {/* Global CLI quick facts */}
        <div className="cli-facts">
          <div className="cli-fact-tile">
            <div className="cli-fact-title">Concurrent CLI & GUI</div>
            <div className="cli-fact-desc">
              Queries run safely without blocking or needing the single-instance mutex. Run CLI commands even while the GUI is open.
            </div>
          </div>
          <div className="cli-fact-tile">
            <div className="cli-fact-title">Standard Exit Codes</div>
            <div className="cli-fact-desc">
              {/* The full table of meanings lives here, once. The scan command
                  used to repeat all six in its own summary line, so a reader
                  scrolling the page met the same enumeration twice within
                  500px. Per-command text now says only what that command
                  adds. */}
              <code>0</code> clean, <code>1</code> gate tripped, <code>2</code> usage error, <code>3</code> operational failure, <code>4</code> cancelled, <code>130</code> double Ctrl+C.
            </div>
          </div>
          <div className="cli-fact-tile">
            <div className="cli-fact-title">Built-in Manual</div>
            <div className="cli-fact-desc">
              Run <code>bluntcode cli &lt;command&gt;</code> in terminal for comprehensive in-terminal command documentation and examples.
            </div>
          </div>
        </div>
      </section>

      {/* Navigation Tabs */}
      <nav className="cli-tabs" aria-label="CLI Documentation Tabs">
        <button
          type="button"
          className={`tab cli-tab${tab === 'reference' ? ' active' : ''}`}
          onClick={() => setTab('reference')}
        >
          <Terminal size={16} /> Reference Manual
        </button>
        <button
          type="button"
          className={`tab cli-tab${tab === 'ci' ? ' active' : ''}`}
          onClick={() => setTab('ci')}
        >
          <GitBranch size={16} /> CI/CD & Automation
        </button>
        <button
          type="button"
          className={`tab cli-tab${tab === 'builder' ? ' active' : ''}`}
          onClick={() => setTab('builder')}
        >
          <Sliders size={16} /> Command Builder
        </button>
      </nav>

      {/* TAB 1: Reference Manual */}
      {tab === 'reference' && (
        <div className="cli-reference-view">
          {/* The comprehension layer. The reference below answers "what flags
              exist"; this panel answers the questions that come before that:
              which command do I even run, what does a profile mean, and what
              did that exit code just tell me. It disappears once the reader
              searches, so it never stands between them and the reference. */}
          {!search.trim() && (
            <section className="cli-start" aria-label="Start here">
              <div className="cli-start-header">
                <h3 className="cli-start-title">Start here: three commands cover most of it</h3>
                <span className="cli-start-tag">Quick Start</span>
              </div>
              <ol className="cli-start-steps">
                <li>
                  <div className="cli-start-cmd-row">
                    <code>bluntcode scan .</code>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="cli-mini-copy"
                      onClick={() => copy('bluntcode scan .')}
                      title="Copy command"
                    >
                      {copiedText === 'bluntcode scan .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                    </Button>
                  </div>
                  <span>scan the current folder; your files are only read, never changed</span>
                </li>
                <li>
                  <div className="cli-start-cmd-row">
                    <code>bluntcode findings list .</code>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="cli-mini-copy"
                      onClick={() => copy('bluntcode findings list .')}
                      title="Copy command"
                    >
                      {copiedText === 'bluntcode findings list .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                    </Button>
                  </div>
                  <span>see what it found, file by file</span>
                </li>
                <li>
                  <div className="cli-start-cmd-row">
                    <code>bluntcode report .</code>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="cli-mini-copy"
                      onClick={() => copy('bluntcode report .')}
                      title="Copy command"
                    >
                      {copiedText === 'bluntcode report .' ? <Check size={12} className="text-emerald-500" /> : <Copy size={12} />}
                    </Button>
                  </div>
                  <span>the full report of the last scan</span>
                </li>
              </ol>
              <p className="cli-start-profiles">
                <strong>Pick a depth with <code>--profile</code>:</strong>{' '}
                <code>quick</code> linters only, under a minute.{' '}
                <code>standard</code> adds secrets, security patterns and SonarQube (default).{' '}
                <code>deep</code> adds dependencies, containers and infrastructure, 10+ min.{' '}
                <code>pentest</code> is deep plus a live DAST probe of <code>--target &lt;url&gt;</code>.
              </p>
            </section>
          )}

          {/* Reference layout: a sticky command index beside one full entry.
              Rendering every entry expanded made a page so tall nothing in it
              was findable; master/detail keeps each command one click away. */}
          <div className="cli-docs-layout">
            <aside className="cli-nav" aria-label="Command index">
              <div className="cli-search-wrap">
                <Search size={16} className="cli-search-icon" aria-hidden="true" />
                <input
                  type="text"
                  placeholder="Search commands…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  className="cli-search-input"
                />
                {search && (
                  <button
                    type="button"
                    className="cli-search-clear"
                    onClick={() => setSearch('')}
                    aria-label="Clear search"
                  >
                    ✕
                  </button>
                )}
              </div>
              {navGroups.map((group) => (
                <div key={group.category} className="cli-nav-group">
                  <div className="cli-nav-group-label">{group.category}</div>
                  {group.commands.map((cmd) => (
                    <button
                      key={cmd.id}
                      type="button"
                      className={`cli-nav-item${activeCmd?.id === cmd.id ? ' active' : ''}`}
                      onClick={() => setSelectedId(cmd.id)}
                    >
                      <code>{cmd.name.replace(/^bluntcode\s+/, '')}</code>
                    </button>
                  ))}
                </div>
              ))}
              {filteredCommands.length === 0 && (
                <div className="cli-nav-empty">No commands match "{search}".</div>
              )}
            </aside>

            {activeCmd && (
              <article id={activeCmd.id} className="cli-command-card cli-detail">
                <CommandDetail cmd={activeCmd} copiedText={copiedText} copy={copy} />
              </article>
            )}
          </div>
        </div>
      )}


      {/* TAB 2: CI/CD & Automation Recipes */}
      {tab === 'ci' && (
        <div className="cli-ci-list">
          {/* GitHub Actions Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <h3 className="cli-ci-title">GitHub Actions with SARIF Code Scanning</h3>
                <p className="cli-ci-desc">
                  Runs on pull requests and pushes, trips the build on high/critical findings, and uploads OASIS SARIF alerts to GitHub Security tab.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(CI_WORKFLOW_GITHUB)}>
                {copiedText === CI_WORKFLOW_GITHUB ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === CI_WORKFLOW_GITHUB ? 'Copied' : 'Copy YAML'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{CI_WORKFLOW_GITHUB}</code>
            </pre>
          </section>

          {/* Pre-commit Hook Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <h3 className="cli-ci-title">Git Pre-Commit Hook</h3>
                <p className="cli-ci-desc">
                  Save to <code>.git/hooks/pre-commit</code> to prevent committing vulnerable code or hardcoded secrets locally.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(PRE_COMMIT_HOOK)}>
                {copiedText === PRE_COMMIT_HOOK ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === PRE_COMMIT_HOOK ? 'Copied' : 'Copy Script'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{PRE_COMMIT_HOOK}</code>
            </pre>
          </section>

          {/* GitLab CI Card */}
          <section className="cli-ci-card">
            <div className="cli-ci-head">
              <div>
                <h3 className="cli-ci-title">GitLab CI Pipeline (.gitlab-ci.yml)</h3>
                <p className="cli-ci-desc">
                  Executes automated analysis on Windows runners and saves reports as build artifacts.
                </p>
              </div>
              <Button variant="outline" size="sm" onClick={() => copy(CI_WORKFLOW_GITLAB)}>
                {copiedText === CI_WORKFLOW_GITLAB ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === CI_WORKFLOW_GITLAB ? 'Copied' : 'Copy YAML'}
              </Button>
            </div>
            <pre className="cli-code-pre">
              <code>{CI_WORKFLOW_GITLAB}</code>
            </pre>
          </section>
        </div>
      )}

      {/* TAB 3: Interactive Command Builder */}
      {tab === 'builder' && (
        <section className="cli-builder-card">
          <div className="cli-builder-head">
            <h3>Scan Command Generator</h3>
            <p>
              Customize your scan flags visually, preview the generated terminal command, and copy it straight into your terminal or pipeline.
            </p>
            <div className="cli-builder-presets">
              <span className="cli-presets-label">Workflow Presets:</span>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('standard');
                  setBuilderFailOn('high+');
                  setBuilderFormat('sarif');
                  setBuilderOutput('audit.sarif');
                  setBuilderQuiet(false);
                  setBuilderIncremental(false);
                }}
              >
                CI Gate (High+)
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('quick');
                  setBuilderFailOn('none');
                  setBuilderFormat('text');
                  setBuilderOutput('');
                  setBuilderQuiet(true);
                  setBuilderIncremental(true);
                }}
              >
                Fast Local Lint
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('deep');
                  setBuilderFailOn('high+');
                  setBuilderFormat('markdown');
                  setBuilderOutput('audit.md');
                  setBuilderQuiet(false);
                  setBuilderIncremental(false);
                }}
              >
                Deep Markdown Audit
              </button>
              <button
                type="button"
                className="cli-preset-btn"
                onClick={() => {
                  setBuilderTarget('.');
                  setBuilderProfile('pentest');
                  setBuilderFailOn('critical');
                  setBuilderFormat('json');
                  setBuilderOutput('pentest.json');
                  setBuilderQuiet(true);
                  setBuilderIncremental(false);
                }}
              >
                Pentest DAST JSON
              </button>
            </div>
          </div>

          <div className="cli-builder-grid">
            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-target">Target Path</label>
              <input
                id="builder-target"
                type="text"
                value={builderTarget}
                onChange={(e) => setBuilderTarget(e.target.value)}
                aria-invalid={builderTargetError ? true : undefined}
                aria-describedby={builderTargetError ? 'builder-target-error' : undefined}
                className="cli-builder-input"
              />
              {builderTargetError && <p id="builder-target-error" role="alert" className="cli-builder-error">{builderTargetError}</p>}
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-profile">Profile</label>
              <select
                id="builder-profile"
                value={builderProfile}
                onChange={(e) => setBuilderProfile(e.target.value)}
                className="cli-builder-select"
              >
                <option value="quick">Quick (fastest, lightweight lints)</option>
                <option value="standard">Standard (recommended, full analyzers)</option>
                <option value="deep">Deep (exhaustive static rules)</option>
                <option value="pentest">Pentest (deep + DAST probe with --target)</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-fail-on">CI Gate (--fail-on)</label>
              <select
                id="builder-fail-on"
                value={builderFailOn}
                onChange={(e) => setBuilderFailOn(e.target.value)}
                className="cli-builder-select"
              >
                <option value="none">None (don't fail on findings)</option>
                <option value="critical">critical (fail only on critical)</option>
                <option value="high+">high+ (fail on critical or high)</option>
                <option value="medium+">medium+ (fail on medium, high, critical)</option>
                <option value="low+">low+ (fail on any issue)</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-format">Format (--format)</label>
              <select
                id="builder-format"
                value={builderFormat}
                onChange={(e) => setBuilderFormat(e.target.value)}
                className="cli-builder-select"
              >
                <option value="text">text (terminal table)</option>
                <option value="sarif">sarif (OASIS SARIF 2.1.0 log)</option>
                <option value="github">github (GitHub Actions ::warning/::error)</option>
                <option value="json">json (complete report model)</option>
                <option value="csv">csv (spreadsheet)</option>
                <option value="jsonl">jsonl (newline-delimited JSON)</option>
                <option value="markdown">markdown (SonarQube-style document)</option>
              </select>
            </div>

            <div className="cli-builder-field">
              <label className="cli-builder-label" htmlFor="builder-output">Output File (--output)</label>
              <input
                id="builder-output"
                type="text"
                placeholder="leave empty for stdout"
                value={builderOutput}
                onChange={(e) => setBuilderOutput(e.target.value)}
                aria-invalid={builderOutputError ? true : undefined}
                aria-describedby={builderOutputError ? 'builder-output-error' : undefined}
                className="cli-builder-input"
              />
              {builderOutputError && <p id="builder-output-error" role="alert" className="cli-builder-error">{builderOutputError}</p>}
            </div>

            <div className="cli-builder-checkboxes">
              <label className="cli-builder-check-label">
                <input
                  type="checkbox"
                  checked={builderIncremental}
                  onChange={(e) => setBuilderIncremental(e.target.checked)}
                />
                Incremental Scan (--incremental)
              </label>
              <label className="cli-builder-check-label">
                <input
                  type="checkbox"
                  checked={builderQuiet}
                  onChange={(e) => setBuilderQuiet(e.target.checked)}
                />
                Quiet stderr progress (--quiet)
              </label>
            </div>
          </div>

          {/* Generated Command Box */}
          <div className="cli-generated-wrap">
            <div className="cli-section-label">Generated Command:</div>
            <div className="cli-generated-box">
              <code className="cli-generated-code">{generatedBuilderCommand || 'Fix the highlighted input before copying this command.'}</code>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => copy(generatedBuilderCommand)}
                disabled={!generatedBuilderCommand}
                className="shrink-0"
              >
                {copiedText === generatedBuilderCommand ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                {copiedText === generatedBuilderCommand ? 'Copied' : 'Copy'}
              </Button>
            </div>
            {/* Live Flag Explainer */}
            <div className="cli-builder-explainer">
              <div className="cli-explainer-item">
                <span className="cli-explainer-dot" />
                <span><strong>Target:</strong> <code>{builderTarget || '.'}</code></span>
              </div>
              <div className="cli-explainer-item">
                <span className="cli-explainer-dot" />
                <span>
                  <strong>Profile:</strong> <code>{builderProfile}</code> (
                  {builderProfile === 'quick' && 'Fast linters only, < 1 min'}
                  {builderProfile === 'standard' && 'Linters, secrets, security & SonarQube'}
                  {builderProfile === 'deep' && 'Exhaustive static rules & dependencies'}
                  {builderProfile === 'pentest' && 'Deep analyzers plus DAST probe of --target'}
                  )
                </span>
              </div>
              {builderFailOn !== 'none' && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Gate:</strong> Fails build (exit 1) on <code>{builderFailOn}</code> findings</span>
                </div>
              )}
              {builderFormat !== 'text' && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Format:</strong> <code>{builderFormat}</code>{builderOutput ? ` saved to ${builderOutput}` : ' to stdout'}</span>
                </div>
              )}
              {builderIncremental && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Incremental:</strong> Only scans changed files since last completed run</span>
                </div>
              )}
              {builderQuiet && (
                <div className="cli-explainer-item">
                  <span className="cli-explainer-dot" />
                  <span><strong>Quiet:</strong> Progress messages on stderr suppressed</span>
                </div>
              )}
            </div>
          </div>
        </section>
      )}
    </div>
  );
}

function CommandDetail({
  cmd,
  copiedText,
  copy,
}: {
  cmd: CLICommand;
  copiedText: string | null;
  copy: (text: string) => void;
}) {
  return (
    <>
      <div className="cli-cmd-head">
        <div>
          <div className="cli-cmd-title-row">
            <h3 className="cli-cmd-title">{cmd.name}</h3>
            {cmd.badge && <span className="badge">{cmd.badge}</span>}
            <span className="cli-cmd-category">{cmd.category}</span>
          </div>
          <p className="cli-cmd-desc">{cmd.description}</p>
        </div>
        <div className="cli-cmd-actions">
          <Button
            variant="outline"
            size="sm"
            onClick={() => copy(cmd.synopsis)}
            title="Copy synopsis"
          >
            {copiedText === cmd.synopsis ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
            {copiedText === cmd.synopsis ? 'Copied' : 'Copy'}
          </Button>
        </div>
      </div>

      {/* Synopsis Box */}
      <div className="cli-terminal-box">
        <code className="cli-terminal-code">
          <span className="cli-prompt-symbol" aria-hidden="true">&gt;</span>
          {cmd.synopsis}
        </code>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => copy(cmd.synopsis)}
          title="Copy synopsis"
        >
          {copiedText === cmd.synopsis ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
        </Button>
      </div>

      {/* Subcommands if any */}
      {cmd.subcommands && cmd.subcommands.length > 0 && (
        <div className="cli-subcommands">
          <div className="cli-section-label">Subcommands</div>
          <div className="cli-subcmd-grid">
            {cmd.subcommands.map((sub) => (
              <div key={sub.name} className="cli-subcmd-item">
                <div>
                  <strong>{sub.name}</strong>
                  <span className="cli-subcmd-desc">{sub.desc}</span>
                  <div className="cli-subcmd-syntax">
                    <code>{sub.syntax}</code>
                  </div>
                </div>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => copy(sub.syntax)}
                  title="Copy command"
                >
                  {copiedText === sub.syntax ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                </Button>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Flag Options Table */}
      {cmd.flags && cmd.flags.length > 0 && (
        <div className="cli-flags-wrap">
          <div className="cli-section-label">Options &amp; Flags</div>
          <div className="cli-table-container">
            <table className="cli-table">
              <thead>
                <tr>
                  <th>Flag</th>
                  <th>Type</th>
                  <th>Description</th>
                  <th>Default</th>
                </tr>
              </thead>
              <tbody>
                {cmd.flags.map((f) => (
                  <tr key={f.flag}>
                    <td className="cli-flag-name"><code>{f.flag}</code></td>
                    <td className="cli-flag-type">{f.type}</td>
                    <td className="cli-flag-desc">{f.desc}</td>
                    <td className="cli-flag-def"><code>{f.def || '—'}</code></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {/* Examples */}
      {cmd.examples && cmd.examples.length > 0 && (
        <div className="cli-examples-wrap">
          <div className="cli-section-label">Practical Examples</div>
          <div className="cli-examples-grid">
            {cmd.examples.map((ex, i) => (
              <div key={i} className="cli-example-item">
                <div>
                  <div className="cli-example-title">{ex.title}</div>
                  <code className="cli-example-cmd">{ex.cmd}</code>
                </div>
                <Button variant="ghost" size="sm" onClick={() => copy(ex.cmd)} title="Copy example">
                  {copiedText === ex.cmd ? <Check size={14} className="text-emerald-500" /> : <Copy size={14} />}
                </Button>
              </div>
            ))}
          </div>
        </div>
      )}
    </>
  );
}
