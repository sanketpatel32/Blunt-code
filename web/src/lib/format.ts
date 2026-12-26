import type { Finding, Severity } from '../types';

const SECOND_MS = 1_000;
const MINUTE_MS = 60 * SECOND_MS;
const HOUR_MS = 60 * MINUTE_MS;
const DAY_MS = 24 * HOUR_MS;
const JUST_NOW_WINDOW_MS = 45 * SECOND_MS;
// Formatter construction is expensive (~0.1-0.3ms each; tables format one timestamp
// per row), so both instances are hoisted to module level and reused for every call.
const shortDate = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
const dateTime = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const dateTimeSeconds = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' });
// Hoisted for the same reason as the date formatters: live scan panels format
// one number per severity chip and per analyzer pill per update.
const countFmt = new Intl.NumberFormat(undefined);

/** Locale-formatted integer (21,542) for metrics that previously rendered raw. */
export function count(value: number): string {
  return countFmt.format(value);
}

export function date(value?: string | null) {
  if (!value) return 'Not analyzed yet';
  const time = new Date(value).getTime();
  // Intl.format() throws RangeError on an invalid time value, so hostile timestamps are defused here.
  if (Number.isNaN(time)) return 'Not analyzed yet';
  return dateTime.format(time);
}

/** date() with seconds, for places where two scans minutes apart must not
 *  read as the same moment (comparisons, the history detail row). */
export function preciseDate(value?: string | null) {
  if (!value) return 'Not analyzed yet';
  const time = new Date(value).getTime();
  if (Number.isNaN(time)) return 'Not analyzed yet';
  return dateTimeSeconds.format(time);
}

export function relativeTime(value?: string | null, now = Date.now()): string {
  if (!value) return 'Not analyzed yet';
  const time = new Date(value).getTime();
  if (Number.isNaN(time)) return 'Not analyzed yet';
  const ago = now - time;
  if (ago < 0) return shortDate.format(time);
  if (ago < JUST_NOW_WINDOW_MS) return 'Just now';
  const minutes = Math.floor(ago / MINUTE_MS);
  if (minutes < 1) return '1 minute ago';
  if (minutes < 60) return `${minutes} minute${minutes === 1 ? '' : 's'} ago`;
  const hours = Math.floor(ago / HOUR_MS);
  if (hours < 24) return `${hours} hour${hours === 1 ? '' : 's'} ago`;
  const days = Math.floor(ago / DAY_MS);
  if (days === 1) return 'Yesterday';
  if (days < 7) return `${days} days ago`;
  return shortDate.format(time);
}

/** Compact counterpart for a stat tile, where the long words used in prose
 *  force a narrow value onto three lines. The tile keeps the precise date in
 *  its title; this string is only the glanceable summary. */
export function compactRelativeTime(value?: string | null, now = Date.now()): string {
  if (!value) return 'Not analyzed yet';
  const time = new Date(value).getTime();
  if (Number.isNaN(time)) return 'Not analyzed yet';
  const ago = now - time;
  if (ago < 0) return shortDate.format(time);
  if (ago < JUST_NOW_WINDOW_MS) return 'now';
  const minutes = Math.floor(ago / MINUTE_MS);
  if (minutes < 1) return '1m ago';
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.floor(ago / HOUR_MS);
  if (hours < 24) return `${hours}h ago`;
  const days = Math.floor(ago / DAY_MS);
  if (days < 7) return `${days}d ago`;
  return shortDate.format(time);
}

export function compactDuration(ms?: number): string {
  // `ms == null` also covers nulls from the API, which mean "unknown", not zero.
  if (ms == null || Number.isNaN(ms)) return '—';
  const total = Math.max(0, ms);
  if (total < SECOND_MS) return `${total}ms`;
  if (total < MINUTE_MS) return `${(total / SECOND_MS).toFixed(1)}s`;
  const seconds = Math.floor(total / SECOND_MS);
  if (total < HOUR_MS) return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
  return `${Math.floor(seconds / 3600)}h ${Math.floor((seconds % 3600) / 60)}m`;
}

export function elapsed(start?: string | null, end?: string | null) {
  if (!start) return '—';
  const ms = (end ? new Date(end) : new Date()).getTime() - new Date(start).getTime();
  return compactDuration(Math.max(0, ms));
}

/** Display labels for the languages discovery classifies (see internal/discovery). Keys mirror the Go extension table. */
export const languageNames: Record<string, string> = {
  fsharp: 'F#', ocaml: 'OCaml', 'objective-c': 'Objective-C',
  go: 'Go', golang: 'Go', mod: 'Go Module',
  javascript: 'JavaScript', jsx: 'JSX', mjs: 'JavaScript', cjs: 'JavaScript',
  typescript: 'TypeScript', tsx: 'TSX', mts: 'TypeScript', cts: 'TypeScript',
  python: 'Python', pyi: 'Python Stub',
  java: 'Java', kotlin: 'Kotlin', scala: 'Scala', groovy: 'Groovy',
  c: 'C', h: 'C Header', cpp: 'C++', cc: 'C++', cxx: 'C++', hpp: 'C++ Header', hh: 'C++ Header',
  csharp: 'C#', cs: 'C#', razor: 'Razor', fs: 'F#', vb: 'VB.NET',
  ruby: 'Ruby', php: 'PHP', perl: 'Perl', lua: 'Lua', r: 'R', swift: 'Swift',
  dart: 'Dart', rust: 'Rust', ex: 'Elixir', exs: 'Elixir Script', erl: 'Erlang',
  haskell: 'Haskell', hs: 'Haskell', clojure: 'Clojure', clj: 'Clojure',
  shell: 'Shell', bash: 'Bash', zsh: 'Zsh', ps1: 'PowerShell', psm1: 'PowerShell Module', powershell: 'PowerShell', bat: 'Batch', cmd: 'Batch Script', batch: 'Batch',
  sql: 'SQL', graphql: 'GraphQL', gql: 'GraphQL', proto: 'Protobuf',
  html: 'HTML', htm: 'HTML', vue: 'Vue', svelte: 'Svelte', astro: 'Astro',
  css: 'CSS', scss: 'SCSS', sass: 'Sass', less: 'Less',
  json: 'JSON', jsonc: 'JSONC', json5: 'JSON5', yaml: 'YAML', yml: 'YAML',
  toml: 'TOML', xml: 'XML', ini: 'INI', cfg: 'Config', conf: 'Config',
  env: 'Environment File', properties: 'Properties', tf: 'Terraform', terraform: 'Terraform', dockerfile: 'Dockerfile',
  markdown: 'Markdown', text: 'Text',
  certificate: 'Certificate',
};

/** GitHub-Linguist-style colors so language badges read at a glance; unknown
 *  languages fall back to the app accent. Values chosen to stay visible on
 *  both theme surfaces (the dot also carries a faint rule-colored ring). */
export const languageColors: Record<string, string> = {
  go: '#00ADD8', golang: '#00ADD8', mod: '#00ADD8',
  javascript: '#f1e05a', jsx: '#f1e05a', mjs: '#f1e05a', cjs: '#f1e05a',
  typescript: '#3178c6', tsx: '#3178c6', mts: '#3178c6', cts: '#3178c6',
  python: '#3572A5', pyi: '#3572A5',
  java: '#b07219', kotlin: '#A97BFF', scala: '#c22d40', groovy: '#4298b8',
  c: '#8a8a8a', h: '#8a8a8a', cpp: '#f34b7d', cc: '#f34b7d', cxx: '#f34b7d', hpp: '#f34b7d', hh: '#f34b7d',
  csharp: '#178600', cs: '#178600', razor: '#178600', fs: '#34750c', vb: '#945db7',
  ruby: '#701516', php: '#4F5D95', perl: '#0298c3', lua: '#3b5bdb', r: '#198CE7', swift: '#F05138',
  dart: '#00B4AB', rust: '#dea584', ex: '#6e4a7e', exs: '#6e4a7e', erl: '#a90533',
  haskell: '#5e5086', hs: '#5e5086', clojure: '#db5855', clj: '#db5855',
  shell: '#89e051', bash: '#89e051', zsh: '#89e051', ps1: '#0e7cd1', psm1: '#0e7cd1', powershell: '#0e7cd1', bat: '#C1F12E', cmd: '#C1F12E', batch: '#C1F12E',
  sql: '#e38c00', graphql: '#e10098', gql: '#e10098', proto: '#8cbf3f',
  html: '#e34c26', htm: '#e34c26', vue: '#41b883', svelte: '#ff3e00', astro: '#ff5a03',
  css: '#663399', scss: '#c6538c', sass: '#c6538c', less: '#2f5aa8',
  json: '#8a8a8a', jsonc: '#8a8a8a', json5: '#8a8a8a', yaml: '#cb171e', yml: '#cb171e',
  toml: '#9c4221', xml: '#0060ac', ini: '#a1a1aa', cfg: '#a1a1aa', conf: '#a1a1aa',
  env: '#ecd53f', properties: '#a1a1aa', tf: '#844FBA', terraform: '#844FBA', dockerfile: '#2496ED',
  markdown: '#083fa1', text: '#94a3b8',
  certificate: '#a1a1aa',
};

export function languageColor(id: string): string {
  return languageColors[id] ?? 'var(--color-accent)';
}

export type ScanStateVariant = 'success' | 'warning' | 'danger' | 'accent' | 'outline';

/** Human-capitalized severity labels so toolbar chips and verdict cards agree on casing. */
export const SEVERITY_LABELS: Record<Severity, string> = { critical: 'Critical', high: 'High', medium: 'Medium', low: 'Low', info: 'Info' };

/**
 * Human label + Badge tone for a scan lifecycle state. The raw snake_case
 * leaked onto surfaces that don't use the CSS `.state` pill system, and
 * completed_with_warnings was getting whatever tone a string-includes check
 * guessed — warnings are warnings: amber, explicitly mapped here.
 */
export function scanStateDisplay(state?: string | null): { label: string; variant: ScanStateVariant } {
  if (!state) return { label: 'Ready', variant: 'outline' };
  const label = state.charAt(0).toUpperCase() + state.slice(1).replaceAll('_', ' ');
  if (state === 'completed') return { label, variant: 'success' };
  if (state === 'completed_with_warnings') return { label, variant: 'warning' };
  if (state === 'failed' || state === 'cancelled' || state === 'interrupted') return { label, variant: 'danger' };
  if (state === 'running' || state === 'queued' || state === 'pending') return { label, variant: 'accent' };
  return { label, variant: 'outline' };
}

/** Compact display names for chips, badges, and table cells; surfaces that have
 *  room for the full brand use analyzerCatalog's displayName instead. Both the
 *  catalog ids and the bare short ids the backend sometimes reports map here,
 *  so a pill never shows a raw internal id. */
export const analyzerDisplayNames: Record<string, string> = {
  biome: 'Biome', ruff: 'Ruff', semgrep: 'Semgrep', sonarqube: 'SonarQube', duplication: 'Duplicate code', structure: 'Project structure',
  'gitleaks-secrets': 'Gitleaks', gitleaks: 'Gitleaks', 'osv-dependencies': 'OSV', osv: 'OSV',
  'container-trivy': 'Trivy', trivy: 'Trivy', 'iac-checkov': 'Checkov', checkov: 'Checkov',
  'license-scan': 'License Scanner', correctness: 'Source checks', secrets: 'Secrets', pentest: 'Pentest', todo: 'Todo Scanner',
};

export function analyzerName(id: string) {
  return analyzerDisplayNames[id] ?? id;
}

/** Loop 145 · turn an analyzer's raw failure text into one readable sentence.
 *
 *  Third-party engines report failures in their own vocabulary, and the report
 *  page was rendering it verbatim. A real SonarQube failure reached the UI as:
 *
 *    sonarqube: SonarQube compute task FAILED: Fail to process issues of
 *    component 'bluntcode:e02dcf05-e6c9-3a0b-aec0-09bd5c6c0831:web/src/lib/
 *    hackingTests.ts' (Visit of Component {key=bluntcode:e02dcf05-…:web/src/lib/
 *    hackingTests.ts,type=FILE} failed)
 *
 *  Two internal UUIDs, a Java object dump and a duplicated file path, wrapping
 *  the only two facts a reader can act on: *which analyzer* and *which file*.
 *  Nobody debugging this needs the component key — it is not in their repo, it is
 *  in ours — and it pushed the actual message across four lines of noise.
 *
 *  Returns a short sentence; the untouched text stays available to the caller
 *  for a title attribute, so nothing is actually hidden. */
/** Analyzer errors that mean "this tool is not on this computer": the current
 *  server wording plus the older managed-artifact phrasings stored in past scans. */
const MISSING_TOOL_RE = /not installed on this computer|no pinned managed artifact|pinned managed artifact is not installed|isn['’]t installed|is not installed/i;
export function isMissingToolMessage(text?: string | null): boolean {
  return Boolean(text && MISSING_TOOL_RE.test(text));
}

export function humanizeAnalyzerError(raw: string): string {
  let text = raw.trim();

  // "sonarqube: " / "gitleaks-secrets: " prefix -> use the display name.
  const prefix = /^([a-z][a-z0-9-]*):\s*/i.exec(text);
  if (prefix && analyzerDisplayNames[prefix[1]]) {
    text = text.slice(prefix[0].length);
    // The backend can repeat the id ("ruff: ruff: No pinned…"); drop the echo.
    if (text.toLowerCase().startsWith(`${prefix[1].toLowerCase()}:`)) text = text.slice(prefix[1].length + 1).trimStart();
    text = `${analyzerDisplayNames[prefix[1]]}: ${text}`;
  }

  // Drop Java/JS object dumps entirely — "(Visit of Component {key=…,type=FILE} failed)".
  text = text.replace(/\s*\((?:Visit|Run|Process)\s+of\s+Component\s*\{[^)]*\}[^)]*\)/gi, '');

  // SonarQube component keys: "bluntcode:<uuid>:<path>" -> "<path>".
  text = text.replace(/\b[\w.-]+:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}:/gi, '');

  // Whatever survives, one sentence, no trailing period stacking.
  text = text.replace(/\s+/g, ' ').trim();
  text = text.replace(/[.;:\s]+$/, '');
  return text ? `${text}.` : raw.trim();
}

export function findingLocation(finding: Finding) {
  return `${finding.relative_path ?? 'Project-level finding'}${finding.start_line ? `:${finding.start_line}${finding.start_column ? `:${finding.start_column}` : ''}` : ''}`;
}

/** Table-friendly location: the same string as findingLocation, but deep paths
 *  collapse to their last two segments so the FILE column stays one tidy line
 *  and the filename — the useful end — stays visible. The full value belongs
 *  in the cell's title attribute. */
export function shortFindingLocation(finding: Finding): string {
  const location = findingLocation(finding);
  if (!finding.relative_path) return location;
  return shortPath(finding.relative_path) + location.slice(finding.relative_path.length);
}

/**
 * The tail of a filesystem path for tight UI: once a path runs deeper than
 * volume + two segments, only its last two segments remain, behind an
 * ellipsis. Anything shallower stays whole — an ellipsis must not cost more
 * length than it saves. The full value lives in the title attribute and the
 * copy button next to it.
 */
export function shortPath(path: string): string {
  const separator = path.includes('\\') ? '\\' : '/';
  const parts = path.split(/[\\/]/).filter(Boolean);
  if (parts.length <= 3) return path;
  return `…${separator}${parts.slice(-2).join(separator)}`;
}

/**
 * The best documentation link for a finding: the analyzer's own URL when the
 * backend recorded one, otherwise a synthesized rule-docs URL for the analyzers
 * whose rule ids map cleanly onto public docs (SonarQube RSPEC, Biome, Semgrep).
 * Undefined when nothing reliable can be guessed — a wrong link is worse than none.
 */
export function ruleDocsUrl(finding: Pick<Finding, 'analyzer_id' | 'rule_id' | 'documentation_url'>): string | undefined {
  if (safeHttpUrl(finding.documentation_url)) return finding.documentation_url;
  const rule = finding.rule_id?.trim();
  if (!rule) return undefined;
  if (finding.analyzer_id === 'sonarqube') {
    // Sonar rules arrive language-prefixed ("typescript:S3776"); the trailing
    // RSPEC number deep-links the rule, otherwise the rules index is all we know.
    const match = rule.match(/^(typescript|javascript|python|java|go|css|html):(.+)$/);
    if (!match) return undefined;
    const num = match[2]!.match(/(\d+)$/)?.[1];
    return num ? `https://rules.sonarsource.com/${match[1]}/RSPEC-${num}/` : 'https://rules.sonarsource.com/';
  }
  if (finding.analyzer_id === 'biome') return `https://biomejs.dev/linter/rules/${rule.toLowerCase()}/`;
  if (finding.analyzer_id === 'semgrep') return `https://semgrep.dev/r?q=${encodeURIComponent(rule)}`;
  return undefined;
}

/**
 * True when a stored documentation URL is safe to hand to an anchor: it must
 * parse as a URL and use the http or https scheme. Rule metadata is analyzer
 * output, not trusted input — a javascript: or data: URL in stored metadata
 * must never become a clickable link, so the caller falls back to a
 * synthesized link or no link instead. Credentials are rejected too: a docs
 * link never needs userinfo, and `https://user@host` exists to obscure hosts.
 */
export function safeHttpUrl(raw: string | undefined): boolean {
  if (!raw) return false;
  let url: URL;
  try {
    url = new URL(raw);
  } catch {
    return false;
  }
  if (url.protocol !== 'https:' && url.protocol !== 'http:') return false;
  if (url.username || url.password) return false;
  return true;
}

/**
 * The analyzer's machine replacement suggestion, carried in finding metadata
 * under `fix_suggestion` (Semgrep emits it as `fix` apart from the prose
 * remediation). Returned verbatim — it is code, so interior whitespace is
 * meaningful — but anything that is not a non-empty string reads as absent so
 * malformed stored metadata renders as no suggestion rather than breaking the
 * pane. React escapes the text when the pane renders it; it is inert guidance,
 * never applied.
 */
export function findingFixSuggestion(finding: Pick<Finding, 'metadata'>): string | undefined {
  const value = finding.metadata?.['fix_suggestion'];
  if (typeof value !== 'string' || value.trim() === '') return undefined;
  return value;
}

/** First sentence/clause of a message (cut at the first "." or ":"), capped near 80 chars — heading material. */
function firstMessageClause(text: string): string {
  // A clause ends at "." or ":" followed by whitespace or the end — not at
  // the dot inside "package.json" or "v1.2", which split titles into
  // "package" / "json declares GPL-3.0".
  const cut = text.search(/[.:](?=\s|$)/);
  const clause = (cut > 0 ? text.slice(0, cut) : text).trim();
  if (clause.length > 80) return `${clause.slice(0, 79).trimEnd()}…`;
  return clause;
}

/**
 * The heading a finding deserves: when the backend could only echo the rule id
 * back as the title, synthesize a readable one from the message's first clause
 * so a pane heading is never an opaque rule id.
 */
export function friendlyFindingTitle(finding: Partial<Pick<Finding, 'title' | 'rule_id' | 'message'>>): string {
  const title = finding.title ?? finding.rule_id;
  if (!title || title !== finding.rule_id) return title ?? 'Finding';
  return firstMessageClause(finding.message ?? '') || title;
}

/** Format a byte count into a human-friendly string (e.g. "1.3 GB", "42.5 MB", "512 B"). */
export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let val = bytes / 1024;
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i++;
  }
  return `${val.toFixed(1)} ${units[i]}`;
}
