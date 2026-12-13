
export type IntegrationHost = 'github.com' | 'bitbucket.org';
export type IntegrationSource = 'env' | 'vault' | 'gh' | 'gcm' | 'anonymous';
export type IntegrationCredentialKind = 'anonymous' | 'github_token' | 'bitbucket_user_api_token' | 'bitbucket_access_token';
export type IntegrationIdentityState = 'available' | 'identity_less' | 'unverified' | 'anonymous' | 'error';
export type IntegrationRepoAccess = 'validated' | 'unverified' | 'anonymous' | 'error';

/** Server-reported forge connection state. Token material is never part of this shape. */
export interface IntegrationStatus {
  host: IntegrationHost;
  connected: boolean;
  source: IntegrationSource;
  credential_kind: IntegrationCredentialKind;
  identity?: { username: string; display_name?: string; id?: string };
  identity_state: IntegrationIdentityState;
  repo_access: IntegrationRepoAccess;
  message?: string;
  workspace_id?: string;
  repository?: string;
}

export interface IntegrationTokenInput {
  token?: string;
  email?: string;
  workspace_id?: string;
  intent?: 'store' | 'test';
}

export type Severity = 'critical' | 'high' | 'medium' | 'low' | 'info';

export interface Workspace {
  id: string;
  name: string;
  root_path: string;
  languages?: string[];
  /** Free-form project labels shown as chips on the workspaces page; the API omits the field until tagging ships server-side. */
  tags?: string[];
  /** Weighted risk rollup mirroring RiskProfile's grade bands; optional because no endpoint populates it yet — render defensively. */
  risk?: { grade: 'A' | 'B' | 'C' | 'D'; score: number };
  default_profile?: string;
  /** Trust decision: true lets analyzers load the scanned repo's own config files (.gitleaks.toml, trivy.yaml, .checkov.yaml, …), which can disable rules or exclude paths. */
  trust_repo_analyzer_config?: boolean;
  last_scan_at?: string | null;
  last_opened_at?: string | null;
  latest_scan?: Scan;
  /** Newest scan that actually finished; present only when latest_scan is cancelled/interrupted, so boards can grade on real data instead of dropping to "—". */
  last_completed_scan?: Scan;
  /** Analyzer outcome counts for `latest_scan` (absent when it recorded no runs) — pairs every dashboard grade with its coverage. */
  latest_scan_coverage?: ScanCoverage;
  assessment_coverage?: ScanCoverage;
  /** total_findings of the newest completed scans, oldest first (list endpoint only); failed scans are gaps, never zeros. */
  trend?: number[];
  /** True when the registered folder is gone, no longer a directory, or unreadable; scans and file views cannot run until it is restored. */
  root_missing?: boolean;
  /** Which root problem the server found: 'missing' | 'not_directory' | 'unreadable'. */
  root_problem?: string;
  /** "<host>/<owner>/<repo>" when origin parses as GitHub or Bitbucket (single-workspace GET only); gates the PR inbox. */
  pr_repository?: string;
}

/** Forge provenance of a PR diff scan. Every string came from GitHub or Bitbucket: render as inert text only. */
export interface PRScanMeta {
  pr_host?: string;
  pr_repo?: string;
  pr_number?: number;
  pr_url?: string;
  head_sha?: string;
  base_tip_sha?: string;
}

export type DiffVerdict = 'pass' | 'warn' | 'block' | 'incomplete';
export type DiffClass = 'introduced' | 'related' | 'existing' | 'fixed' | 'not_evaluated';

/** One analyzer's execution truth on one side of a diff scan. */
export interface DiffAnalyzerCoverage {
  analyzer_id: string;
  applicable: boolean;
  outcome: string;
  evaluated_paths?: string[];
  unevaluated_paths?: string[];
}

/** GET /scans/{id}/diff-summary: the durable verdict, tier counts, and per-side coverage. */
export interface DiffSummary {
  scan_id: string;
  state: string;
  verdict: DiffVerdict;
  counts: Record<DiffClass, number>;
  /** `uncovered` lists inputs the materializer skipped or rejected; only its length is shown. */
  coverage?: Partial<Record<'base' | 'head', { analyzers?: DiffAnalyzerCoverage[] | null; uncovered?: unknown[] | null }>>;
  incomplete: boolean;
  head_sha?: string;
  base_sha?: string;
  diff_source?: string;
}

/** POST /scans/{id}/pr-comment: the server-rendered summary comment and, after a post, where it went. */
export interface PRCommentResult {
  body: string;
  body_sha256: string;
  posted: boolean;
  action?: 'created' | 'updated';
  comment_id?: string;
  pr_url?: string;
}

/** The inbox view of a PR's newest scan; `verdict` only once it finished. */
export interface ListedPRScan {
  id: string;
  state: string;
  verdict?: DiffVerdict;
  profile?: string;
  finished_at?: string | null;
  stale: boolean;
  stale_reason?: 'head_moved' | 'base_moved' | 'unverified';
}

/** One open pull request. title/author/branches are attacker-controlled. */
export interface ListedPR {
  number: number;
  title: string;
  author: string;
  url: string;
  updated_at: string;
  base_branch: string;
  head_branch: string;
  head_sha: string;
  from_fork: boolean;
  requested_reviewers: string[] | null;
  scan?: ListedPRScan;
}

export interface PRList {
  repository: string;
  items: ListedPR[];
  omitted: number;
  identity_available?: boolean;
}

export interface Scan {
  id: string;
  workspace_id: string;
  state: string;
  profile?: string;
  kind?: string;
  diff_source?: string;
  diff_verdict?: DiffVerdict;
  pr_meta?: PRScanMeta;
  started_at?: string | null;
  finished_at?: string | null;
  total_findings?: number;
  critical_count?: number;
  high_count?: number;
  medium_count?: number;
  low_count?: number;
  info_count?: number;
  new_count?: number;
  fixed_count?: number;
  duration_ms?: number;
  error_summary?: string | null;
  analyzer_runs?: AnalyzerRun[];
  /** Discovery snapshot the server already persists per scan; present on workspace scan lists and scan detail, absent on the global feed. */
  snapshot?: ScanSnapshot;
}

/** What discovery selected and why (see core.ScanSnapshot): candidate vs selected file counts, skip reasons, exclusions, and the analyzers the scan enabled. */
export interface ScanSnapshot {
  frameworks?: string[];
  candidate_file_count?: number;
  selected_file_count?: number;
  languages?: Record<string, number>;
  exclusions?: string[];
  enabled_analyzers?: string[];
  skip_counts?: Record<string, number>;
  /** Live endpoint a pentest scan's dast-probe analyzer requested; absent on static-only scans. */
  target_url?: string;
}

export interface AnalyzerRun {
  analyzer_id: string;
  status: string;
  version?: string;
  message?: string;
  duration_ms?: number;
  warning_count?: number;
}

export interface RecentScanItem {
  id: string;
  workspace_id: string;
  workspace_name: string;
  state: string;
  profile?: string;
  started_at?: string | null;
  finished_at?: string | null;
  candidate_file_count?: number;
  selected_file_count?: number;
  total_findings?: number;
  critical_count?: number;
  high_count?: number;
  medium_count?: number;
  low_count?: number;
  info_count?: number;
}

export interface ScanSummary {
  workspaces_total: number;
  workspaces_scanned: number;
  critical_count: number;
  high_count: number;
  medium_count: number;
  low_count: number;
  info_count: number;
  total_findings: number;
  scans_total: number;
  scans_last_7d: number;
  active_scans: number;
}

export interface RecentScansResponse {
  scans: RecentScanItem[];
  total: number;
  /** Present when the request used limit with offset (paged activity feed). */
  limit?: number;
  offset?: number;
  has_more?: boolean;
  summary?: ScanSummary;
}

/** Server-paged workspace list (`GET /workspaces?page=…`). */
export interface WorkspaceListPage {
  items: Workspace[];
  total: number;
  page: number;
  page_size: number;
  has_next: boolean;
}

/** One server-paged slice of a workspace's scan history (`GET /workspaces/{id}/scans?page=…`). */
export interface ScanPage {
  items: Scan[];
  total: number;
  page: number;
  page_size: number;
  has_next: boolean;
  /** When date_from/date_to are set, total scans in the workspace ignoring the date filter. */
  total_unfiltered?: number;
  date_from?: string;
  date_to?: string;
}

/** A finding from the cross-workspace search, enriched with its origin identity so results can link back to their report. */
export type SearchedFinding = Finding & { scan_id: string; workspace_id: string };

/** One page of `GET /api/v1/findings/search`. */
export interface SearchFindingsPage {
  items: SearchedFinding[];
  total: number;
  page: number;
  page_size: number;
  has_next: boolean;
  /** Severity → total across the whole filtered result set (not just the served page); omitted by older backends. */
  severity_counts?: Partial<Record<Severity, number>>;
  /** `latest` (default): each workspace's newest completed scan only; `all`: every stored scan. Omitted by older backends. */
  scope?: 'latest' | 'all';
}

/** Weighted risk score from `GET /workspaces/{id}/risk`. Weights: critical 10, high 5, medium 2, low 1. Grade A<5, B<20, C<50, D otherwise. */
/** How much of a scan's analyzer set actually completed — the pairing that keeps a low-finding partial scan from reading as full assurance. */
export interface ScanCoverage {
  total: number;
  succeeded: number;
  failed: number;
  warned: number;
}

export interface RiskProfile {
  available: boolean;
  scan_id?: string;
  score?: number;
  grade?: 'A' | 'B' | 'C' | 'D';
  trend?: 'up' | 'down' | 'flat';
  previous_score?: number;
  previous_scan_id?: string;
  counts?: Record<string, number>;
  scan_state?: string;
  finished_at?: string;
  coverage?: ScanCoverage;
  /** True only when every analyzer run succeeded with no degraded output; a grade without it reflects partial coverage. */
  complete?: boolean;
}

/** Tool readiness pair on the global overview; the whole field is absent when no tools service is wired into the server. */
export interface StatsTools {
  total: number;
  ready: number;
}

/** Global overview from GET /api/v1/stats. Findings roll up the latest completed scan per workspace (rescanning one project never double-counts it), `tools` is omitted when unwired, and `generated_at` is the RFC3339 snapshot time. */
export interface GlobalStats {
  workspaces: number;
  /** Workspaces with at least one completed or completed_with_warnings scan (fleet-wide; not limited to one UI page). */
  scanned_workspaces?: number;
  /** Workspaces whose latest producing scan has incomplete analyzer coverage. */
  partial_assessments?: number;
  /** Newest assessment instant among latest producing scans per workspace (RFC3339). */
  last_assessment_at?: string;
  scans: { total: number; completed: number; running: number };
  findings: { severity: Record<Severity, number>; total: number };
  suppressions: number;
  tools?: StatsTools;
  /** Risk grade distribution across each workspace's latest completed scan. */
  risk_grades?: Partial<Record<'A' | 'B' | 'C' | 'D', number>>;
  /** Last seven local days of scan starts, oldest first, zero-filled. */
  scans_by_day?: Array<{ date: string; total: number; completed: number }>;
  generated_at: string;
}

/** One completed scan on the workspace severity trend chart; points arrive oldest-first and `finished_at` falls back to the start time. */
export interface SeverityTrendPoint {
  scan_id: string;
  finished_at?: string | null;
  profile?: string;
  state: string;
  severity: { critical: number; high: number; medium: number; low: number; info: number };
  total: number;
  /** Weighted risk score and A-D grade for this scan (same scale as /risk). */
  score?: number;
  grade?: 'A' | 'B' | 'C' | 'D';
}

export interface Finding {
  id: string;
  analyzer_id: string;
  rule_id?: string;
  fingerprint?: string;
  severity: Severity;
  category: string;
  title?: string;
  message: string;
  relative_path?: string;
  start_line?: number;
  start_column?: number;
  remediation?: string;
  documentation_url?: string;
  /** Analyzer-supplied extra detail (Semgrep rule metadata, CWE ids, fix
   *  suggestions). Untyped by design: consumers type-check per key and ignore
   *  whatever they do not understand, so malformed stored metadata is inert. */
  metadata?: Record<string, unknown>;
  /** Computed per scan by the backend; `suppressed` marks a fingerprint dismissed for this workspace. */
  status?: 'new' | 'persistent' | 'suppressed';
  /** Diff scans only: the finding's tier against the base. */
  diff_class?: DiffClass;
}

/** One dismissed fingerprint on a workspace; `reason` is the optional human note (≤500 chars). */
export interface Suppression {
  workspace_id?: string;
  fingerprint: string;
  reason?: string;
  created_at: string;
}

export interface FindingPage {
  items: Finding[];
  total: number;
  limit: number;
  offset: number;
  next_offset?: number;
  has_more: boolean;
  /** Present only when the request used `page`/`page_size`: the served page, its size, and whether another page follows. */
  page?: number;
  page_size?: number;
  has_next?: boolean;
  /** First page in page mode only: finding counts per comparison status under the same non-status filters, suppressed included. */
  status_counts?: Partial<Record<'new' | 'persistent' | 'suppressed', number>>;
  /** First page in page mode only: counts per category and per analyzer across the whole filtered set. */
  facets?: { category: Record<string, number>; analyzer: Record<string, number> };
}

/** Query for GET /scans/{id}/findings. `severity`/`status` accept comma lists, `analyzer`/`rule` match exactly (rule case-insensitively), `path` is a substring match and `path_prefix` anchors at the start, `page`/`page_size` (1..200) page the results (never mixed with legacy `limit`/`offset`), and `sort`/`order` pick the ordering (`sort` also accepts a `-` prefix for descending). */
export type FindingsQuery = Record<string, string> & {
  severity?: string;
  status?: string;
  analyzer?: string;
  rule?: string;
  path?: string;
  path_prefix?: string;
  page?: string;
  page_size?: string;
  sort?: string;
  order?: string;
};

/** Findings fixed versus the previous completed scan; `fixed` is severity-ordered and capped at 100 while `total_fixed` is exact. */
export interface FixedFindingsResponse {
  fixed: Finding[];
  total_fixed: number;
  comparison_available: boolean;
  previous_scan_id: string | null;
}

/** Diff of one scan against another (GET /scans/{id}/compare?with={id}).
 *  When `available` is false the rest of the envelope is absent except
 *  `reason` ("no previous completed scan"). Finding arrays are null (not
 *  missing) when a side has none, and `not_evaluated` lists analyzer IDs that
 *  did not finish in the newer scan, so their findings are excluded from the
 *  diff. `summary` repeats the exact array lengths for cheap headline counts. */
export interface CompareResult {
  available: boolean;
  reason?: string;
  current_scan_id?: string;
  previous_scan_id?: string | null;
  summary?: { new: number; fixed: number; persistent: number };
  new?: Finding[] | null;
  fixed?: Finding[] | null;
  persistent?: Finding[] | null;
  not_evaluated?: string[] | null;
}

export interface SourcePreview {
  path: string;
  lines: Array<{ number: number; text: string }>;
  highlight_start_line?: number;
  highlight_end_line?: number;
  note?: string;
}

export interface TreeNode {
  path: string;
  name: string;
  type: 'file' | 'directory';
  language?: string;
  included?: boolean;
  excluded_reason?: string;
  partial?: boolean;
  has_children?: boolean;
  children?: TreeNode[];
}

export interface PathOverride {
  workspace_id?: string;
  relative_path: string;
  mode: 'include' | 'exclude';
}

export interface Tool {
  id: string;
  name?: string;
  version?: string;
  ready: boolean;
  can_install?: boolean;
  description?: string;
  detail?: string;
}

/** One analyzer from the backend capability inventory (GET /api/v1/analyzers):
 *  the single source for analyzer count, categories, profiles, network use, and
 *  readiness — the Tools page renders this instead of a hand-maintained list. */
export interface AnalyzerStatus {
  id: string;
  display_name: string;
  category: string;
  execution: 'external' | 'in-process' | 'managed-server';
  profiles: string[];
  input_kinds: string[];
  managed_tool?: string;
  network: 'none' | 'outbound' | 'loopback-only';
  network_note?: string;
  keep_artifact_findings: boolean;
  timeout_class: string;
  description: string;
  languages: string[];
  version?: string;
  ready: boolean;
  detail?: string;
  registered: boolean;
  disk_bytes?: number;
}

export interface Report {
  scan: Scan;
  workspace?: Workspace;
  /** Present only in the legacy/full report document. The interactive UI asks for view=summary and pages rows through /findings instead. */
  findings?: Finding[];
  metrics?: Array<{ label: string; value_text?: string; value_number?: number; unit?: string }>;
  warnings?: string[];
  comparison?: { new_count?: number; fixed_count?: number; persistent_count?: number };
  /** Compact summary aggregates (view=summary): scan-wide counts plus unfiltered status/tool/type facets. */
  severity_counts?: Partial<Record<Severity, number>>;
  status_counts?: FindingPage['status_counts'];
  facets?: FindingPage['facets'];
  /** Workspace dismissal records, included in the summary so row reasons do not wait on a second waterfall request. */
  suppressions?: Suppression[];
}

export interface PentestFindingItem {
  id: string;
  title: string;
  severity: 'critical' | 'high' | 'medium' | 'low' | 'info';
  category: string;
  owasp?: string;
  cwe?: string;
  message: string;
  remediation: string;
  evidence?: string;
}

export interface PentestProbeResult {
  target_url: string;
  status_code: number;
  response_time_ms: number;
  server?: string;
  powered_by?: string;
  grade: string;
  risk_score: number;
  headers_found: string[];
  headers_missing: string[];
  findings: PentestFindingItem[];
  probed_at: string;
}


/** Backend discovery and routing before a scan starts. */
export type ScanPlan = {
  frameworks?: string[];
  profile: string; candidate_files: number; selected_files: number;
  dependency_inputs: string[]; exclusions: string[]; skip_counts: Record<string, number>;
  analyzers: Array<AnalyzerStatus & { planned: boolean; reason: string }>;
  setup?: { tools: number; download_bytes: number; estimated: boolean };
};
