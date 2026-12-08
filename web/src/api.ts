import { authHeaders } from './session';
import type { AnalyzerStatus, ScanPlan, CompareResult, DiffSummary, PRList, FindingPage, FindingsQuery, FixedFindingsResponse, GlobalStats, IntegrationHost, IntegrationStatus, IntegrationTokenInput, PathOverride, PentestProbeResult, PRCommentResult, RecentScansResponse, Report, RiskProfile, Scan, ScanPage, SearchFindingsPage, SeverityTrendPoint, SourcePreview, Suppression, Tool, TreeNode, Workspace, WorkspaceListPage } from './types';

const PREFIX = '/api/v1';

export class ApiError extends Error {
  constructor(public readonly code: string, message: string, public readonly status?: number, /** Optional machine-readable payload from the error envelope, e.g. the active scan id on 409 SCAN_ALREADY_ACTIVE. */ public readonly details?: Record<string, unknown>, /** Optional request field the server associated with a form error. */ public readonly field?: string) {
    super(message);
  }
}

/** Reads (GET) give up after this long so a wedged backend surfaces as an error instead of an endless skeleton. Mutations run unbounded: installs, scans and the native folder picker legitimately take minutes. */
export const READ_TIMEOUT_MS = 30_000;

/** Caller-supplied cancellation for reads, typically the AbortSignal useLoad hands to its loader. */
export type ReadOptions = { signal?: AbortSignal };

async function requestWithStatus<T>(path: string, init?: RequestInit): Promise<{ data: T; status: number }> {
  const method = (init?.method ?? 'GET').toUpperCase();
  const timeoutMs = method === 'GET' ? READ_TIMEOUT_MS : 0;
  const controller = new AbortController();
  const callerSignal = init?.signal ?? undefined;
  let timedOut = false;
  const onCallerAbort = () => controller.abort(callerSignal?.reason);
  if (callerSignal?.aborted) controller.abort(callerSignal.reason);
  else callerSignal?.addEventListener('abort', onCallerAbort, { once: true });
  const timer = timeoutMs > 0 ? setTimeout(() => { timedOut = true; controller.abort(); }, timeoutMs) : undefined;
  try {
    const response = await fetch(`${PREFIX}${path}`, {
      ...init,
      signal: controller.signal,
      headers: { Accept: 'application/json', ...authHeaders(), ...(init?.body ? { 'Content-Type': 'application/json' } : {}), ...init?.headers },
    });
    if (!response.ok) {
      const body = await response.json().catch(() => null) as { error?: { code?: string; message?: string; details?: Record<string, unknown>; field?: string } } | null;
      throw new ApiError(body?.error?.code ?? 'REQUEST_FAILED', body?.error?.message ?? `Request failed (${response.status})`, response.status, body?.error?.details, body?.error?.field);
    }
    if (response.status === 204) return { data: undefined as T, status: response.status };
    // An empty 200/201/202 body is "no payload", not a JSON parse crash.
    const text = await response.text();
    const data = (text.trim() ? JSON.parse(text) : null) as T;
    return { data, status: response.status };
  } catch (e) {
    // The deadline can land while headers or the body are still arriving; both surface as TIMEOUT.
    if (timedOut) throw new ApiError('TIMEOUT', `Request timed out after ${Math.round(timeoutMs / 1000)}s`);
    throw e;
  } finally {
    if (timer) clearTimeout(timer);
    callerSignal?.removeEventListener('abort', onCallerAbort);
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  return (await requestWithStatus<T>(path, init)).data;
}

/** Apply caller cancellation to a shared read without cancelling the underlying
 *  request other callers are still using. useLoad already ignores stale results;
 *  this preserves AbortSignal semantics for direct API callers. */
function withCancellation<T>(shared: Promise<T>, signal?: AbortSignal): Promise<T> {
  if (!signal) return shared;
  if (signal.aborted) return Promise.reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => reject(signal.reason ?? new DOMException('Aborted', 'AbortError'));
    signal.addEventListener('abort', onAbort, { once: true });
    shared.then(
      (value) => { if (!signal.aborted) resolve(value); },
      (error) => { if (!signal.aborted) reject(error); },
    ).finally(() => signal.removeEventListener('abort', onAbort));
  });
}

/** In-flight scan-detail reads keyed by scan id. ScanPage, its workspace
 *  context, and the report all ask for the same metadata during route startup;
 *  one backend response can satisfy every simultaneous consumer. */
const scanReads = new Map<string, Promise<Scan | null>>();

/** Exact-match in-flight GET dedupe for report data. React StrictMode's dev
 *  double-mount and sibling route components may request the same immutable
 *  scan document in the same tick; one network response should serve both. */
const exactReads = new Map<string, Promise<unknown>>();
function dedupedRead<T>(key: string, load: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  let shared = exactReads.get(key) as Promise<T> | undefined;
  if (!shared) {
    shared = load().finally(() => exactReads.delete(key));
    exactReads.set(key, shared);
  }
  return withCancellation(shared, signal);
}

/** List endpoints wrap their array in an envelope; a null body (or null envelope field) reads as "nothing yet". */
function list<T>(value: T[] | { items?: T[]; workspaces?: T[]; scans?: T[]; findings?: T[]; tools?: T[] } | null | undefined): T[] {
  if (Array.isArray(value)) return value;
  if (!value) return [];
  return value.items ?? value.workspaces ?? value.scans ?? value.findings ?? value.tools ?? [];
}

/** A workspace result from a create call plus `existing`: the backend answers 201
 *  for a freshly registered folder and 200 when it was already registered, so
 *  callers can greet a duplicate with "opening it" instead of "added". */
export type CreatedWorkspace = Workspace & { existing: boolean };

export type FindingNote = { id: string; text: string; createdAt: string };
/** Persisted app settings. update_check is the opt-in for the automatic release check on load. */
export type AppSettings = { offline: boolean; open_browser: boolean; update_check?: boolean; local_ai_enabled?: boolean; local_ai_endpoint?: string; local_ai_model?: string; cloud_ai_enabled?: boolean; cloud_ai_provider?: string; cloud_ai_endpoint?: string; cloud_ai_model?: string; cloud_ai_key_configured?: boolean; cloud_ai_vault_available?: boolean };
export type LocalAIResult = { text: string; inert: boolean };
export type CloudAIPreview = { provider: string; endpoint: string; model: string; scan_profile: string; payload: string; payload_sha256: string; confirmation_sha256: string; inert: boolean };
export type CloudAIResult = { text: string; model?: string; provider?: string; inert: boolean };

export const api = {
  findingNotes: async (id: string, fingerprint: string, opts?: ReadOptions) => list<FindingNote>(await request<{ items: FindingNote[] }>(`/workspaces/${encodeURIComponent(id)}/notes/${encodeURIComponent(fingerprint)}`, opts)),
  addFindingNote: (id: string, fingerprint: string, text: string, importKey?: string) => request<FindingNote>(`/workspaces/${encodeURIComponent(id)}/notes/${encodeURIComponent(fingerprint)}`, { method: 'POST', body: JSON.stringify({ text, import_key: importKey }) }),
  deleteFindingNote: (id: string, fingerprint: string, note: string) => request<void>(`/workspaces/${encodeURIComponent(id)}/notes/${encodeURIComponent(fingerprint)}/${encodeURIComponent(note)}`, { method: 'DELETE' }),
  scanPlan: (id: string, profile: string, opts?: ReadOptions) => request<ScanPlan>(`/workspaces/${encodeURIComponent(id)}/scan-plan?profile=${encodeURIComponent(profile)}`, opts),
  health: () => request<{ status?: string }>('/health'),
  meta: () => request<{
    version: string;
    api_version: string;
    os: string;
    architecture: string;
    data_directory: string;
    demo_seed_env_enabled?: boolean;
    demo_seed_requires_token?: boolean;
  }>('/meta'),
  settings: () => request<AppSettings>('/settings'),
  saveSettings: (input: Partial<AppSettings>) => request<AppSettings>('/settings', { method: 'PATCH', body: JSON.stringify(input) }),
  saveCloudAICredential: (provider: string, key: string) => request<{ configured: boolean }>(`/cloud-ai/credentials/${encodeURIComponent(provider)}`, { method: 'PUT', body: JSON.stringify({ key }) }),
  deleteCloudAICredential: (provider: string) => request<void>(`/cloud-ai/credentials/${encodeURIComponent(provider)}`, { method: 'DELETE' }),
  workspaces: async () => list<Workspace>(await request<Workspace[] | { workspaces?: Workspace[] }>('/workspaces')),
  integrations: async (workspaceId?: string, opts?: ReadOptions) => {
    const query = workspaceId ? `?workspace_id=${encodeURIComponent(workspaceId)}` : '';
    return list<IntegrationStatus>(await request<{ items?: IntegrationStatus[] }>(`/integrations${query}`, opts));
  },
  saveIntegrationToken: (host: IntegrationHost, input: IntegrationTokenInput) => request<IntegrationStatus>(`/integrations/${encodeURIComponent(host)}/token`, { method: 'PUT', body: JSON.stringify({ ...input, intent: 'store' }) }),
  testIntegrationToken: (host: IntegrationHost, workspaceId?: string) => request<IntegrationStatus>(`/integrations/${encodeURIComponent(host)}/token`, { method: 'PUT', body: JSON.stringify({ intent: 'test', ...(workspaceId ? { workspace_id: workspaceId } : {}) }) }),
  deleteIntegrationToken: (host: IntegrationHost) => request<void>(`/integrations/${encodeURIComponent(host)}/token`, { method: 'DELETE' }),
  /** Server-paged workspace list; sort key: name | last_opened | last_scan | findings */
  workspacesPage: (params: { page: number; page_size?: number; sort?: string; order?: 'asc' | 'desc'; search?: string; tag?: string }, opts?: ReadOptions) => {
    const q = new URLSearchParams();
    q.set('page', String(params.page));
    if (params.page_size) q.set('page_size', String(params.page_size));
    if (params.sort) q.set('sort', params.sort);
    if (params.order) q.set('order', params.order);
    if (params.search) q.set('search', params.search);
    if (params.tag) q.set('tag', params.tag);
    return request<WorkspaceListPage>(`/workspaces?${q}`, opts);
  },
  workspace: (id: string, opts?: ReadOptions) => request<Workspace>(`/workspaces/${encodeURIComponent(id)}`, opts),
  /** Open PRs of the workspace's origin, each with its newest scan and stale flag. `mine`/`review` need a credential identity. */
  pullRequests: (id: string, filter?: 'mine' | 'review', opts?: ReadOptions) => request<PRList>(`/workspaces/${encodeURIComponent(id)}/pull-requests${filter ? `?filter=${filter}` : ''}`, opts),
  /** Queue a PR scan from a number or canonical PR URL; an omitted profile lets the base commit's config decide. */
  startPRScan: (id: string, pr: string, profile?: string) => request<Scan>(`/workspaces/${encodeURIComponent(id)}/pr-scans`, { method: 'POST', body: JSON.stringify({ pr, ...(profile ? { profile } : {}) }) }),
  selectFolder: () => request<{ cancelled: boolean; path?: string }>('/system/select-folder', { method: 'POST' }),
  createWorkspace: async (input: { root_path: string; name?: string }): Promise<CreatedWorkspace> => {
    const { data, status } = await requestWithStatus<Workspace>('/workspaces', { method: 'POST', body: JSON.stringify(input) });
    return { ...data, existing: status === 200 };
  },
  deleteWorkspace: (id: string) => request<void>(`/workspaces/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  /** Rename a workspace and/or change its default scan profile (PATCH). */
  updateWorkspace: (id: string, patch: { name?: string; default_profile?: string; trust_repo_analyzer_config?: boolean }) => request<Workspace>(`/workspaces/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  discover: (id: string) => request<Workspace>(`/workspaces/${encodeURIComponent(id)}/discover`, { method: 'POST' }),
  tree: async (id: string, path?: string) => {
    const query = path ? `?path=${encodeURIComponent(path)}` : '';
    const value = await request<TreeNode[] | { items?: TreeNode[]; children?: TreeNode[] } | null>(`/workspaces/${encodeURIComponent(id)}/tree${query}`);
    return Array.isArray(value) ? value : value?.items ?? value?.children ?? [];
  },
  pathOverrides: async (id: string, opts?: ReadOptions) => list<PathOverride>(await request<PathOverride[] | { items?: PathOverride[] }>(`/workspaces/${encodeURIComponent(id)}/path-overrides`, opts)),
  /** Fingerprints dismissed for this workspace; suppressed findings stay stored but drop out of future scan totals, reports, and the CI gate. */
  suppressions: async (id: string, opts?: ReadOptions) => list<Suppression>(await request<Suppression[] | { items?: Suppression[] }>(`/workspaces/${encodeURIComponent(id)}/suppressions`, opts)),
  addSuppression: (id: string, fingerprint: string, reason?: string) => request<Suppression>(`/workspaces/${encodeURIComponent(id)}/suppressions`, { method: 'POST', body: JSON.stringify({ fingerprint, reason: reason ?? '' }) }),
  removeSuppression: (id: string, fingerprint: string) => request<void>(`/workspaces/${encodeURIComponent(id)}/suppressions/${encodeURIComponent(fingerprint)}`, { method: 'DELETE' }),
  savePathOverrides: (id: string, overrides: PathOverride[]) => request<{ items: PathOverride[] }>(`/workspaces/${encodeURIComponent(id)}/path-overrides`, { method: 'PUT', body: JSON.stringify({ overrides }) }),
  rules: async (id: string, opts?: ReadOptions) => {
    const value = await request<{ items?: unknown[]; rules?: unknown[] } | null>(`/workspaces/${encodeURIComponent(id)}/rules`, opts);
    return { rules: value?.rules ?? value?.items ?? [] };
  },
  saveRules: (id: string, rules: unknown) => request(`/workspaces/${encodeURIComponent(id)}/rules`, { method: 'PUT', body: JSON.stringify({ rules }) }),
  scans: async (id: string, opts?: ReadOptions) => list<Scan>(await request<Scan[] | { scans?: Scan[] }>(`/workspaces/${encodeURIComponent(id)}/scans`, opts)),
  /** Server-paged scan history for one workspace; `page` is 1-based and capped at page_size 100 by the API. */
  scansPage: (id: string, page: number, pageSize: number, opts?: { date_from?: string; date_to?: string; signal?: AbortSignal }) => {
    const q = new URLSearchParams();
    q.set('page', String(page));
    q.set('page_size', String(pageSize));
    if (opts?.date_from) q.set('date_from', opts.date_from);
    if (opts?.date_to) q.set('date_to', opts.date_to);
    return request<ScanPage>(`/workspaces/${encodeURIComponent(id)}/scans?${q}`, { signal: opts?.signal });
  },
  /** Cross-workspace findings search; empty param values are dropped exactly like the per-scan findings query. */
  searchFindings: (params: FindingsQuery, opts?: ReadOptions) => {
    const query = new URLSearchParams(Object.entries(params).filter(([, v]) => v));
    return request<SearchFindingsPage>(`/findings/search?${query}`, opts);
  },
  /** Weighted risk profile for one workspace from its latest completed scans. */
  risk: (id: string, opts?: ReadOptions) => request<RiskProfile>(`/workspaces/${encodeURIComponent(id)}/risk`, opts),
  /** Delete every terminal scan beyond the newest `keep` (1..100). Running scans are never touched. */
  pruneScans: (id: string, keep: number) => request<{ deleted: number; kept: number }>(`/workspaces/${encodeURIComponent(id)}/scans?keep=${keep}`, { method: 'DELETE' }),
  /** Severity trend over completed scan history, oldest first; limit defaults to 20 on the server. */
  trends: async (id: string, limit?: number, opts?: ReadOptions) => {
    const query = limit ? `?limit=${limit}` : '';
    return list<SeverityTrendPoint>(await request<SeverityTrendPoint[] | { items?: SeverityTrendPoint[] }>(`/workspaces/${encodeURIComponent(id)}/trends${query}`, opts));
  },
  recentScans: (params?: { limit?: number; offset?: number; state?: string; workspace_id?: string }, opts?: ReadOptions) => {
    if (!params) return request<RecentScansResponse>('/scans', opts);
    const q = new URLSearchParams();
    if (params.limit != null) q.set('limit', String(params.limit));
    if (params.offset != null) q.set('offset', String(params.offset));
    if (params.state) q.set('state', params.state);
    if (params.workspace_id) q.set('workspace_id', params.workspace_id);
    const s = q.toString();
    return request<RecentScansResponse>(`/scans${s ? `?${s}` : ''}`, opts);
  },
  /** Cross-workspace overview for the dashboard: counters plus the latest-completed-per-workspace severity rollup. */
  stats: () => request<GlobalStats>('/stats'),
  /** `targetUrl` (pentest profile only) is the running app the dast-probe analyzer requests; omitted keeps the scan static-only. */
  startScan: (id: string, profile?: string, targetUrl?: string, opts?: { jobs?: number; incremental?: boolean }) => request<Scan>(`/workspaces/${encodeURIComponent(id)}/scans`, { method: 'POST', body: JSON.stringify({ ...(profile ? { profile } : {}), ...(targetUrl ? { target_url: targetUrl } : {}), ...(opts?.jobs ? { jobs: opts.jobs } : {}), ...(opts?.incremental ? { incremental: true } : {}) }) }),
  scan: (id: string, opts?: ReadOptions) => {
    let shared = scanReads.get(id);
    if (!shared) {
      shared = (async () => {
        // The underlying read intentionally has no per-caller signal: aborting
        // one consumer must not cancel the response another consumer is awaiting.
        const response = await request<Scan | { scan: Scan; analyzer_runs?: Scan['analyzer_runs'] } | null>(`/scans/${encodeURIComponent(id)}`);
        return response && typeof response === 'object' && 'scan' in response ? { ...response.scan, analyzer_runs: response.analyzer_runs ?? [] } : response;
      })().finally(() => scanReads.delete(id));
      scanReads.set(id, shared);
    }
    return withCancellation(shared, opts?.signal);
  },
  cancelScan: (id: string) => request<Scan>(`/scans/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),
  /** Filtered/sorted/paged findings for a scan; empty values are dropped from the query (see FindingsQuery for the param contract). */
  findings: (id: string, params: FindingsQuery, opts?: ReadOptions) => {
    const query = new URLSearchParams(Object.entries(params).filter(([, v]) => v));
    const path = `/scans/${encodeURIComponent(id)}/findings?${query}`;
    return dedupedRead(`findings:${path}`, () => request<FindingPage>(path), opts?.signal);
  },
  findingPreview: (scanId: string, findingId: string, opts?: ReadOptions) => request<SourcePreview>(`/scans/${encodeURIComponent(scanId)}/findings/${encodeURIComponent(findingId)}/preview`, opts),
  findingLocalAI: (scanId: string, findingId: string) => request<LocalAIResult>(`/scans/${encodeURIComponent(scanId)}/findings/${encodeURIComponent(findingId)}/ai-remediation`, { method: 'POST' }),
  cloudAIPreview: (scanId: string, findingId: string) => request<CloudAIPreview>(`/scans/${encodeURIComponent(scanId)}/findings/${encodeURIComponent(findingId)}/cloud-ai/preview`, { method: 'POST' }),
  cloudAISend: (scanId: string, findingId: string, payloadSHA256: string, confirmationSHA256: string) => request<CloudAIResult>(`/scans/${encodeURIComponent(scanId)}/findings/${encodeURIComponent(findingId)}/cloud-ai/send`, { method: 'POST', body: JSON.stringify({ payload_sha256: payloadSHA256, confirmation_sha256: confirmationSHA256 }) }),
  report: (id: string, opts?: ReadOptions) => request<Report>(`/scans/${encodeURIComponent(id)}/report`, opts),
  /** Compact interactive-report document: metadata, warnings, comparison, and
   *  aggregates without the multi-megabyte embedded findings array. */
  reportSummary: (id: string, opts?: ReadOptions) => {
    const path = `/scans/${encodeURIComponent(id)}/report?view=summary`;
    return dedupedRead(`report:${path}`, () => request<Report>(path), opts?.signal);
  },
  diffSummary: (id: string, opts?: ReadOptions) => request<DiffSummary>(`/scans/${encodeURIComponent(id)}/diff-summary`, opts),
  /** Preview ({dry_run:true}) or post the PR summary comment; a post echoes the preview's body_sha256. */
  prComment: (id: string, input: { dry_run?: boolean; body_sha256?: string; confirm_new?: boolean }) => request<PRCommentResult>(`/scans/${encodeURIComponent(id)}/pr-comment`, { method: 'POST', body: JSON.stringify(input) }),
  fixedFindings: (scanId: string, opts?: ReadOptions) => request<FixedFindingsResponse>(`/scans/${encodeURIComponent(scanId)}/fixed`, opts),
  /** Diff one scan against another; pass (newer, older) so "new"/"fixed" read correctly. `available:false` means no diff could be computed. */
  compareScans: (id: string, withId: string) => request<CompareResult>(`/scans/${encodeURIComponent(id)}/compare?with=${encodeURIComponent(withId)}`),
  tools: async () => list<Tool>(await request<Tool[] | { tools?: Tool[] }>('/tools')),
  /** Backend capability inventory: every analyzer with category, profiles, network use, and readiness. */
  analyzers: async () => list<AnalyzerStatus>(await request<AnalyzerStatus[] | { items?: AnalyzerStatus[] }>('/analyzers')),
  toolAction: (id: string, action: 'install' | 'repair' | 'update') => request<Tool>(`/tools/${encodeURIComponent(id)}/${encodeURIComponent(action)}`, { method: 'POST' }),
  uninstallTool: (id: string) => request<Tool>(`/tools/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  cleanSystem: (options?: { logs?: boolean; cache?: boolean; vacuum?: boolean; all?: boolean }) =>
    request<{ reclaimed_bytes: number; logs_removed: number; cache_cleared: boolean; db_vacuumed: boolean; details?: string[]; errors?: string[] }>(
      '/system/clean',
      { method: 'POST', body: JSON.stringify(options ?? {}) }
    ),
  /** Opt-in synthetic demo data for UI / harness testing; server returns 403 unless BLUNTCODE_DEMO_SEED=1 (and optional token header). */
  seedDemo: (preset: 'small' | 'large' | 'stress', opts?: { demoToken?: string }) =>
    request<{ preset: string; workspaces?: number; workspace_ids?: string[]; label?: string; approx_findings?: number; findings_cap?: number; data_directory?: string }>(
      '/system/seed-demo',
      {
        method: 'POST',
        body: JSON.stringify({ preset }),
        headers: opts?.demoToken ? { 'X-Bluntcode-Demo-Token': opts.demoToken } : undefined,
      }
    ),
  stopServer: () => request<{ state: string }>('/system/stop', { method: 'POST' }),
  /** In-app updater: check GitHub releases, then hand off to the staged installer. */
  checkUpdate: () => request<{ current: string; latest: string; available: boolean; release_url: string; release_notes: string }>('/update/check'),
  applyUpdate: () => request<{ started: boolean; staged_at: string }>('/update/apply', { method: 'POST' }),
  openFolder: (kind: 'data' | 'reports' | 'logs' | 'tools') => request<void>('/system/open-folder', { method: 'POST', body: JSON.stringify({ kind }) }),
  pentestProbe: (workspaceId: string, input: { target_url: string; auth_mode?: string; auth_token?: string; scope?: string; insecure_skip_tls_verify?: boolean }) => request<PentestProbeResult>(`/workspaces/${encodeURIComponent(workspaceId)}/pentest/probe`, { method: 'POST', body: JSON.stringify(input) }),
  probeTarget: (input: { target_url: string; auth_mode?: string; auth_token?: string; scope?: string; insecure_skip_tls_verify?: boolean }) => request<PentestProbeResult>('/pentest/probe', { method: 'POST', body: JSON.stringify(input) }),
  markdownUrl: (scanId: string) => `${PREFIX}/scans/${encodeURIComponent(scanId)}/report.md`,
  /** URL for the attachment exports (plain GET navigations, not JSON requests; follow them with `openSigned`, which fetches them with the bearer header). CSV accepts the same filter/sort params as findings — minus limit/offset — so the file matches the on-screen list. findings.json is the versioned full-report document. */
  exportUrl: (scanId: string, format: 'html' | 'sarif' | 'csv' | 'json', params?: Record<string, string>) => {
    const base = `${PREFIX}/scans/${encodeURIComponent(scanId)}/${format === 'csv' ? 'findings.csv' : format === 'json' ? 'findings.json' : `report.${format}`}`;
    if (!params) return base;
    const query = new URLSearchParams(Object.entries(params).filter(([, value]) => value)).toString();
    return query ? `${base}?${query}` : base;
  },
};
