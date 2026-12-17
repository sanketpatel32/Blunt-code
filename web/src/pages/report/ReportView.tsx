import { Download, ListFilter, Rows3 } from 'lucide-react';
import { observeElementRect, useVirtualizer } from '@tanstack/react-virtual';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '../../components/ui/dialog';
import * as React from 'react';
import { useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react';
import { api } from '../../api';
import { openSigned } from '../../session';
import type { AnalyzerRun, DiffClass, Finding, Report, Scan, Severity } from '../../types';
import type { Route } from '../../lib/router';
import type { Notice } from '../../lib/notice';
import { message } from '../../lib/notice';
import { SEVERITY_LABELS, analyzerName, compactDuration, findingLocation, friendlyFindingTitle, humanizeAnalyzerError, isMissingToolMessage, shortFindingLocation } from '../../lib/format';
import { copyToClipboard } from '../../lib/clipboard';
import { useLoad } from '../../hooks/useLoad';
import { findingCategoryLabel } from '../../lib/analyzerCatalog';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { Empty, ErrorPanel } from '../../components/ui';
import { CheckShieldIcon, MagnifierIcon } from '../../components/icons';
import { RowMenu } from '../../components/RowMenu';
import { SkeletonTable } from '../../components/skeletons';
import { SuppressFindingDialog } from '../../components/dialogs';
import { downloadJiraCsv } from '../../components/JiraExport';
import { toCsv } from '../../lib/csv';
import { SourcePane } from './SourcePane';
import { usePagedFindings } from './usePagedFindings';

/**
 * One flat filter record for the findings list. `severity`/`status` are comma lists
 * (multi-select chips); `path`/`rule` survive in the type only so old shared URLs
 * keep rendering their chips — the toolbar deliberately has no inputs for them
 * (the search box already covers message, rule, and path server-side).
 */
export type FindingFilter = { severity: string; category: string; analyzer: string; rule: string; path: string; status: string; q: string };

const SEVERITY_ORDER: Severity[] = ['critical', 'high', 'medium', 'low', 'info'];
const STATUS_OPTIONS = ['new', 'persistent', 'suppressed'] as const;
/** Chip labels for the status filter; the filter value stays the raw API status. */
const STATUS_LABELS: Record<(typeof STATUS_OPTIONS)[number], string> = { new: 'New', persistent: 'Still present', suppressed: 'Suppressed' };

/** Text filters wait briefly for typing to pause; stale requests are aborted as the sparse cache key changes. */
const TEXT_FILTER_DELAY_MS = 50;

/** Server-side fetch window for load-more: each "Show more" pulls one window of this size (API cap 200). */
const PAGE_SIZE_OPTIONS = [25, 50, 100, 200] as const;
const DEFAULT_PAGE_SIZE = 100;

/** Sortable findings columns; keys match the backend sort param (severity|path|analyzer|status). */
export type SortKey = 'severity' | 'path' | 'analyzer' | 'status';
type SortDir = 'asc' | 'desc';
export type SortState = { key: SortKey; dir: SortDir };
/**
 * Direction applied when a column becomes the active sort. The backend ranks severity
 * critical=5 … info=1, so DESC is the reading default — critical findings load on top.
 */
const SORT_DEFAULT_DIR: Record<SortKey, SortDir> = { severity: 'desc', path: 'asc', analyzer: 'asc', status: 'asc' };
const DEFAULT_SORT: SortState = { key: 'severity', dir: 'desc' };

const VALID_SORT_KEYS: SortKey[] = ['severity', 'path', 'analyzer', 'status'];

/** Scan-level severity counts pulled from the scan record. */
function severityCounts(scan: Scan): Record<Severity, number> {
  return { critical: scan.critical_count ?? 0, high: scan.high_count ?? 0, medium: scan.medium_count ?? 0, low: scan.low_count ?? 0, info: scan.info_count ?? 0 };
}

/** Read the shareable report state (filters/sort/pages/page size) from the current URL. Unknown values fall back to defaults. */
function readUrlState(): { filters: FindingFilter; sort: SortState; page: number; pageSize: number } {
  if (typeof window === 'undefined') return { filters: { severity: '', category: '', analyzer: '', rule: '', path: '', status: '', q: '' }, sort: DEFAULT_SORT, page: 1, pageSize: DEFAULT_PAGE_SIZE };
  const sp = new URLSearchParams(window.location.search);
  const filters: FindingFilter = {
    severity: sp.get('severity') ?? '',
    category: sp.get('category') ?? '',
    analyzer: sp.get('tool') ?? sp.get('analyzer') ?? '',
    rule: sp.get('rule') ?? '',
    path: sp.get('path') ?? '',
    status: sp.get('status') ?? '',
    q: sp.get('q') ?? '',
  };
  const rawSort = sp.get('sort');
  const rawOrder = sp.get('order');
  let sort = DEFAULT_SORT;
  if (rawSort && (VALID_SORT_KEYS as string[]).includes(rawSort)) {
    const key = rawSort as SortKey;
    sort = { key, dir: rawOrder === 'asc' || rawOrder === 'desc' ? rawOrder : SORT_DEFAULT_DIR[key] };
  }
  // A restored `page` above 1 is clamped to 1: the list is an append-only
  // accumulation of fetched windows, so a deep link mounting mid-stream would
  // strand windows 1..N-1 behind "Show more" (which only appends forward).
  // Shared links start the reader at the top instead. (The alternative —
  // backfilling the missing windows before first paint — costs up to N-1
  // sequential fetches; revisit if shared-page links ever need to land mid-list.
  // Over-range links like ?page=99 also land here; an empty page > 1 that slips
  // through any other path gets a dedicated "Back to first page" state.)
  const page = 1;
  let pageSize = DEFAULT_PAGE_SIZE;
  const rawPageSize = Number(sp.get('page_size'));
  if ((PAGE_SIZE_OPTIONS as readonly number[]).includes(rawPageSize)) pageSize = rawPageSize;
  return { filters, sort, page, pageSize };
}

/** Serialize the shareable state to a query string; default values are omitted so clean URLs stay clean. */
function buildUrlSearch(filters: FindingFilter, sort: SortState, page: number, pageSize: number): string {
  const sp = new URLSearchParams();
  for (const key of ['severity', 'category', 'rule', 'status'] as const) {
    if (filters[key]) sp.set(key, filters[key]);
  }
  if (filters.analyzer) sp.set('analyzer', filters.analyzer);
  if (filters.path) sp.set('path', filters.path);
  if (filters.q) sp.set('q', filters.q);
  if (sort.key !== DEFAULT_SORT.key || sort.dir !== DEFAULT_SORT.dir) {
    sp.set('sort', sort.key);
    sp.set('order', sort.dir);
  }
  if (page !== 1) sp.set('page', String(page));
  if (pageSize !== DEFAULT_PAGE_SIZE) sp.set('page_size', String(pageSize));
  return sp.toString();
}

/** Stand-in notify for report views mounted without a toast channel (tests embed ReportView directly). */
const noopNotify = (_notice: Notice) => {};

/** Multi-line plain-text summary for the clipboard; missing fields are skipped rather than emitting empty lines. */
function findingSummaryText(finding: Finding) {
  const lines = [`[${finding.severity}]${finding.rule_id ? ` ${finding.rule_id}` : ''} — ${finding.message}`];
  if (finding.relative_path) lines.push(findingLocation(finding));
  lines.push(`analyzer: ${finding.analyzer_id}`);
  if (finding.remediation) lines.push(`remediation: ${finding.remediation}`);
  return lines.join('\n');
}

/** Row classes that tint a finding row's leading edge for the severities worth
 *  scanning for at a glance; low/info rows stay clean to avoid rainbow tables. */
function severityEdgeClass(severity: string) {
  return severity === 'critical' || severity === 'high' || severity === 'medium' ? `row-${severity}` : '';
}

/** Stable per-finding key for selection, dedupe, and pane lookup. */
function findingKey(finding: Finding, index = 0) {
  return finding.id || finding.fingerprint || `idx-${index}`;
}

/**
 * The row's body text, de-duplicated. Some analyzers echo the rule id as the
 * title AND prefix it to the message ("aws-access-token: AWS Access Token"), so
 * the row used to read "aws-access-token: aws-access-token: AWS Access Token".
 * The rule-id prefix goes first; when the row title was synthesized from this
 * same message (friendlyFindingTitle), its leading clause goes too — the title
 * already says it. Returns '' when nothing would remain.
 */
function rowMessage(finding: Finding): string {
  const rule = finding.rule_id?.trim();
  let text = finding.message ?? '';
  if (rule && text.startsWith(`${rule}: `)) text = text.slice(rule.length + 2);
  // Must be rowTitleFor, not friendlyFindingTitle: the row prints rowTitleFor's
  // output, so that is the prefix the body has to be measured against. Using the
  // un-promoted title here left the body echoing a title that no longer matched
  // it, which is the duplication this function exists to prevent.
  const title = rowTitleFor(finding);
  if (title && text.startsWith(title)) text = text.slice(title.length).replace(/^[.:]?\s*/, '');
  return text;
}

/** The title a table row should print.
 *
 *  friendlyFindingTitle falls back to the message's opening clause, capped at 80
 *  chars with a literal ellipsis. When the message runs past that cap the
 *  "title" is a PREFIX of the message, not a summary of it — and because it ends
 *  in "…" where the message ends in a real character, rowMessage's
 *  startsWith de-duplication can never fire. The row then printed the same
 *  sentence twice: once bold and chopped mid-word, once in full underneath.
 *  SonarQube's cognitive-complexity findings hit this on every single row.
 *
 *  Detected here rather than patched in rowMessage so the fix loses nothing: the
 *  row prints the message ONCE and prints all of it, rather than swapping a
 *  duplicate for a truncation. */
function rowTitleFor(finding: Finding): string {
  const rule = finding.rule_id?.trim();
  const raw = finding.message ?? '';
  const message = rule && raw.startsWith(`${rule}: `) ? raw.slice(rule.length + 2) : raw;
  // Some analyzers emit title: "" rather than omitting it. friendlyFindingTitle
  // preserves that empty string, which left compact rows and row action labels
  // blank; the message/rule is the useful fallback everywhere in this table.
  const title = friendlyFindingTitle(finding).trim() || message.trim() || rule || 'Finding';
  if (title.endsWith('…') && message.startsWith(title.slice(0, -1).trimEnd())) return message;
  return title;
}

export function ReportView({ scanId, notify, runs: runsProp, go, onCountsChanged, onActiveCount, diffClass }: { onActiveCount?: (count: number | null) => void; scanId: string; notify?: (n: Notice) => void; runs?: AnalyzerRun[]; /** Navigation callback from the hosting page; present, the suppress toast gains a "View suppressions" jump to the workspace. */ go?: (r: Route) => void; /** Called after a suppress/restore changed the scan's persisted counts, so the host can refresh its header and grade. */ onCountsChanged?: () => void; /** Diff scans: show one tier only. The scan-wide severity, status, tool and type counts do not describe a tier, so chips count from the tier's own facets (severity chips go uncounted) and the status rail is hidden. */ diffClass?: DiffClass }) {
  const report = useLoad((signal) => api.reportSummary(scanId, { signal }), [scanId]);
  // Read the shareable URL state exactly once per mount so all three slices
  // stay mutually consistent even if the address changes mid-render.
  const [initialUrlState] = useState(readUrlState);
  // Findings row density: comfortable (default) vs compact, remembered per browser.
  const [dense, setDense] = useState(() => {
    try { return window.localStorage.getItem('bluntcode.findingsDensity') === 'compact'; } catch { return false; }
  });
  const toggleDensity = () => setDense((current) => {
    const next = !current;
    try { window.localStorage.setItem('bluntcode.findingsDensity', next ? 'compact' : 'comfortable'); } catch { /* private mode: session-only */ }
    return next;
  });
  const [filters, setFilters] = useState<FindingFilter>(initialUrlState.filters);
  const [pageSize, setPageSize] = useState(initialUrlState.pageSize);
  const [sort, setSort] = useState<SortState>(initialUrlState.sort);
  const [selectedKey, setSelectedKey] = useState<string | undefined>(() => new URLSearchParams(window.location.search).get('finding') ?? undefined);
  const [suppressing, setSuppressing] = useState<Finding>();
  /** Findings queued for BULK suppression: the dialog confirms the reason once
   *  (it renders a single finding), then every queued fingerprint is posted
   *  sequentially with that reason. */
  const [suppressQueue, setSuppressQueue] = useState<Finding[]>([]);
  /** Bulk progress line ("Suppressing 3 of 5 findings…") plus the up-front note that one reason covers the whole queue. */
  const [suppressStatus, setSuppressStatus] = useState('');
  /** Bumped after a bulk suppression lands so FindingsTable drops its stale checkbox selection. */
  const [selectionEpoch, setSelectionEpoch] = useState(0);
  /** Keeps the pane-following row in view when walking findings with the keyboard. */
  useEffect(() => {
    if (!selectedKey) return;
    const row = document.querySelector('tr.active');
    if (row && typeof row.scrollIntoView === 'function') row.scrollIntoView({ block: 'nearest' });
  }, [selectedKey]);
  const debouncedQ = useDebouncedValue(filters.q, filters.q ? TEXT_FILTER_DELAY_MS : 0);
  // Keep the URL in sync for shareable report links (filters/sort/page size).
  // The sparse virtual list has no shareable page number: windows load from the
  // viewport, so URLs describe the query rather than an accidental scroll depth.
  useEffect(() => {
    const urlFilters: FindingFilter = { ...filters, q: debouncedQ };
    const query = new URLSearchParams(buildUrlSearch(urlFilters, sort, 1, pageSize));
    if (selectedKey) query.set('finding', selectedKey);
    const qs = query.toString();
    const current = window.location.search.replace(/^\?/, '');
    if (qs === current) return;
    const nextUrl = qs ? `${window.location.pathname}?${qs}${window.location.hash}` : `${window.location.pathname}${window.location.hash}`;
    window.history.replaceState(null, '', nextUrl);
  }, [filters, debouncedQ, sort, pageSize, selectedKey]);
  // Restore filters/sort when the user navigates back/forward.
  useEffect(() => {
    const onPopState = () => {
      const next = readUrlState();
      setFilters(next.filters);
      setSort(next.sort);
      setPageSize(next.pageSize);
      setSelectedKey(new URLSearchParams(window.location.search).get('finding') ?? undefined);
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);
  const params = useMemo(() => ({ ...filters, q: debouncedQ, sort: sort.key, order: sort.dir, ...(diffClass ? { diff_class: diffClass } : {}) }), [filters, debouncedQ, sort, diffClass]);
  /** CSV export query: exactly the on-screen filters + sort, with no paging. */
  const csvParams = params;
  const findings = usePagedFindings(scanId, params, pageSize);
  const loadedFindings = useMemo(() => Object.entries(findings.rows).map(([index, finding]) => [Number(index), finding] as const).sort((a, b) => a[0] - b[0]).map(([, finding]) => finding), [findings.rows]);
  /** Pane next/prev can cross into a window virtualization has not needed yet;
   *  remember the target position and select it as soon as its page arrives. */
  const pendingSelectIndexRef = useRef<number | undefined>(undefined);
  useEffect(() => {
    const index = pendingSelectIndexRef.current;
    if (index === undefined) return;
    const finding = findings.rows[index];
    if (!finding) return;
    pendingSelectIndexRef.current = undefined;
    setSelectedKey(findingKey(finding, index));
  }, [findings.rows]);
  /** Refetch every loaded window (used after suppress/restore so statuses flip in place, not just in one viewport window). */
  const reloadAllPages = findings.reloadLoadedPages;
  const updateFilters = (next: FindingFilter) => { setFilters(next); };
  /** Toggles the active column's direction; switching columns applies that column's default direction. Either way the sparse cache restarts from page one. */
  const changeSort = (key: SortKey) => { setSort((current) => (current.key === key ? { key, dir: current.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: SORT_DEFAULT_DIR[key] })); };
  /** Switching the fetch window size restarts the sparse cache; the new windows rarely line up with the old rows. */
  const changePageSize = (next: number) => { setPageSize(next); };
  const removeFilter = (key: keyof FindingFilter) => updateFilters({ ...filters, [key]: '' });
  /** Severity chips are multi-select: the filter value is the comma list the server accepts. */
  const toggleSeverity = (severity: string) => {
    const active = filters.severity ? filters.severity.split(',').filter(Boolean) : [];
    const next = active.includes(severity) ? active.filter((sev) => sev !== severity) : [...active, severity];
    updateFilters({ ...filters, severity: next.join(',') });
  };
  const toggleAnalyzer = (analyzer: string) => updateFilters({ ...filters, analyzer: filters.analyzer === analyzer ? '' : analyzer });
  const toggleCategory = (category: string) => updateFilters({ ...filters, category: filters.category === category ? '' : category });
  const toggleStatus = (status: string) => updateFilters({ ...filters, status: filters.status === status ? '' : status });
  // Suppression reasons (IMP-14): a row that says only "suppressed" hides why.
  // Suppression records ride in the compact report summary, so suppression
  // reasons are available with the first paint instead of waiting for a
  // report → workspace-id → suppressions waterfall. A mutation reloads the
  // summary because the server recounts the scan in the same write.
  /** After a suppression change the server has already recounted the scan:
   *  refresh the severity chips (report), the status chips, and the host's
   *  header/grade without a loading flash. */
  const countsChanged = () => { void report.reload(); onCountsChanged?.(); };
  /* Open/closed state for the two collapsed filter rails (see RAIL_LEAD below).
   * These two hooks MUST sit above the loading/error early returns: React
   * compares hook counts between renders, so a hook added after an early
   * return makes the first resolved render throw "Rendered more hooks than
   * during the previous render" — which took out all 53 other tests in this
   * file before it took out the two rails. */
  // Only scan-wide counts can qualify a verdict. A filtered page or a suppressed
  // row must never change the result at the top of the report.
  const status = report.data?.status_counts;
  const activeCount = status?.new != null && status.persistent != null ? status.new + status.persistent : null;
  useEffect(() => {
    if (report.data || report.error) onActiveCount?.(activeCount);
  }, [activeCount, onActiveCount, report.data, report.error]);

  const filterId = React.useId();
  const [toolsOpen, setToolsOpen] = useState(false);
  const [categoriesOpen, setCategoriesOpen] = useState(false);
  // Any change to the selection closes both: a disclosure left open after the
  // filter changed shows a list that no longer matches the results.
  useEffect(() => { setToolsOpen(false); setCategoriesOpen(false); }, [filters.analyzer, filters.category]);
  if (report.loading && !report.data) return <section className="report"><SkeletonTable rows={6} cols={5} className="findings-table" /></section>;
  if (report.error && !report.data) return <ErrorPanel error={report.error} retry={report.reload} />;
  const data = report.data ?? ({} as Report);
  /** A report payload without its scan still renders: zeroed controls beat a crashed report view. */
  const dataScan = data.scan ?? ({ id: scanId, workspace_id: '', state: '' } as Scan);
  const workspaceId = dataScan.workspace_id || '';
  /** Suppression is workspace-scoped, so row actions only appear when the scan names its workspace and the finding carries a fingerprint. */
  const canManageSuppressions = Boolean(workspaceId);
  /** Recorded suppression reason per finding fingerprint — the "why" behind every suppressed row. */
  const suppressionReasons = new Map<string, string>();
  for (const suppression of data.suppressions ?? []) {
    if (suppression.reason) suppressionReasons.set(suppression.fingerprint, suppression.reason);
  }
  /** Where a landed suppression can be reviewed. With navigation the success
   *  toast gains a "View suppressions" jump; without it the toast says where
   *  to go instead of promising a button it cannot render. */
  const suppressionsRoute: Route | undefined = workspaceId ? { page: 'workspace', id: workspaceId } : undefined;
  const suppressionAction = go && suppressionsRoute ? { label: 'View suppressions', onClick: () => go(suppressionsRoute) } : undefined;
  const suppressionHint = !suppressionAction && workspaceId ? " Manage them from the workspace's Suppressions section." : '';
  /** Deleting a suppression restores the finding: the toast confirms what happened before the refresh. */
  async function restoreFinding(finding: Finding) {
    if (!finding.fingerprint || !workspaceId) return;
    try {
      await api.removeSuppression(workspaceId, finding.fingerprint);
      notify?.({ kind: 'success', text: 'Finding restored. It counts toward this scan’s totals and grade again.' });
      countsChanged();
      await reloadAllPages();
    } catch (e) {
      notify?.({ kind: 'error', text: message(e) });
    }
  }
  /** Drains the bulk suppression queue: the dialog already suppressed queue[0],
   *  so the remaining fingerprints are posted sequentially with the same reason.
   *  A failed post is counted and reported — never silently dropped. */
  async function suppressQueued(reason: string) {
    const queue = suppressQueue;
    setSuppressing(undefined);
    if (queue.length <= 1) {
      setSuppressQueue([]);
      notify?.({ kind: 'success', text: `Finding suppressed${reason ? ` (${reason})` : ''}. Counts and grade are updated, and it stays out of future scans, reports, and the CI gate.${suppressionHint}`, action: suppressionAction });
      countsChanged();
      await reloadAllPages();
      return;
    }
    let done = 1;
    let failed = 0;
    for (const finding of queue.slice(1)) {
      if (!finding.fingerprint || !workspaceId) { failed += 1; continue; }
      setSuppressStatus(`Suppressing ${done + 1} of ${queue.length} findings…`);
      try {
        await api.addSuppression(workspaceId, finding.fingerprint, reason || undefined);
        done += 1;
      } catch {
        failed += 1;
      }
    }
    setSuppressStatus('');
    setSuppressQueue([]);
    setSelectionEpoch((epoch) => epoch + 1);
    notify?.({ kind: failed ? 'error' : 'success', text: failed ? `Suppressed ${done} of ${queue.length} findings — ${failed} failed; retry the rest.` : `Suppressed ${done} findings${reason ? ` (${reason})` : ''}. Counts and grade are updated, and they stay out of future scans, reports, and the CI gate.${suppressionHint}`, action: failed ? undefined : suppressionAction });
    countsChanged();
    await reloadAllPages();
  }
  /** Bulk entry point from the selection toolbar: confirm the reason once in the dialog, then apply it to every selected finding. */
  const queueBulkSuppress = (selected: Finding[]) => {
    if (!selected.length) return;
    setSuppressQueue(selected);
    setSuppressing(selected[0]);
  };
  const activeFilterCount = Object.values(filters).filter(Boolean).length;
  const clearFilters = () => updateFilters({ severity: '', category: '', analyzer: '', rule: '', path: '', status: '', q: '' });
  const staleCounts = activeCount != null && activeCount !== dataScan.total_findings;
  const counts = { ...severityCounts(dataScan), ...(data.severity_counts ?? {}) };
  const statusCounts = findings.statusCounts ?? data.status_counts;
  const facets = findings.facets ?? data.facets;
  const selectedSeverities = filters.severity ? filters.severity.split(',').filter(Boolean) : [];
  /** Tool chips count from server facets. The compact report carries unfiltered
   *  scan facets; page one of a filtered findings query carries the filtered
   *  population. Only a legacy full-report fallback counts embedded rows. */
  const runs = runsProp ?? dataScan.analyzer_runs ?? [];
  const runById = new Map<string, AnalyzerRun | undefined>(runs.map((run) => [run.analyzer_id, run] as const));
  const countByAnalyzer = new Map<string, number>();
  const countByStatus = new Map<string, number>();
  if (facets) {
    if (diffClass) runById.clear();
    for (const [analyzer, n] of Object.entries(facets.analyzer ?? {})) {
      countByAnalyzer.set(analyzer, n);
      if (diffClass) runById.set(analyzer, runs.find((run) => run.analyzer_id === analyzer));
      else if (!runById.has(analyzer)) runById.set(analyzer, undefined);
    }
  } else for (const finding of data.findings ?? []) {
    countByAnalyzer.set(finding.analyzer_id, (countByAnalyzer.get(finding.analyzer_id) ?? 0) + 1);
    if (!runById.has(finding.analyzer_id)) runById.set(finding.analyzer_id, undefined);
  }
  if (!statusCounts) for (const finding of data.findings ?? []) {
    if (finding.status) countByStatus.set(finding.status, (countByStatus.get(finding.status) ?? 0) + 1);
  }
  // A tool that failed and reported nothing gets no chip: "Ruff 0" read as
  // "ran clean". The incomplete-analysis notice above already names it.
  const tools = [...runById.keys()].filter((tool) => runById.get(tool)?.status !== 'failed' || (countByAnalyzer.get(tool) ?? 0) > 0);
  /** Type rail: the categories actually present in this scan, most findings first. */
  const categories = (facets ? Object.entries(facets.category ?? {}) : [...(data.findings ?? []).reduce((map, finding) => { if (finding.category) map.set(finding.category, (map.get(finding.category) ?? 0) + 1); return map; }, new Map<string, number>())]).sort((a, b) => b[1] - a[1]);
  /* The tool rail collapses past its leaders.
   *
   * THE FILTER WALL. This toolbar rendered 22 chips in 3 rows above the table —
   * Severity (5) + Status (3) + Tool (9) + Type (5) — before the first finding
   * was visible, which measured 3 rows / ~150px of pure filter chrome. The
   * chips are individually good: every option is visible, no hidden <select>.
   * The problem is that a rail of N options is only scannable while N is small
   * enough to hold in one glance, and the tool list scales with however many
   * analyzers a scan ran. Nine tools in one row is already a wall of
   * `Tool | Ruff 3 | Biome 1819 | Gitleaks 835 | ...` text.
   *
   * So the two rails that can grow (Tool, Type) show their top N by finding
   * count — which is the order anyone actually filters in — and the tail moves
   * behind a disclosure that reports how many it hides. Severity and Status are
   * fixed-size by nature (5 and 3), so they stay fully visible: collapsing
   * them would buy nothing and hide the one filter that matters most.
   *
   * The full set stays reachable, so no filter becomes unreachable — this is a
   * density change, not a capability cut. A selected option outside the top N
   * is promoted into the rail rather than left stranded behind a closed
   * disclosure, which is the case that would otherwise look like the filter had
   * silently stopped applying. */
  const railLead = RAIL_LEAD;
  const visibleTools = leadingWithSelection(tools, filters.analyzer, (tool) => countByAnalyzer.get(tool) ?? 0, railLead);
  const visibleCategories = leadingWithSelection(categories.map(([name]) => name), filters.category, (name) => categories.find(([key]) => key === name)?.[1] ?? 0, railLead);
  const toolsOver = tools.length > visibleTools.length;
  const categoriesOver = categories.length > visibleCategories.length;
  const noFindingsTitle = filters.analyzer ? `${analyzerName(filters.analyzer)} reported no findings` : 'No findings match these filters';
  const noFindingsCopy = filters.analyzer ? 'This analyzer completed without reportable issues for the selected files.' : 'Try clearing one or more filters.';
  // A scan with no rows is different from a filter that hid rows.
  const emptyScan = !diffClass && !activeFilterCount && dataScan.total_findings === 0 &&
    !loadedFindings.length && findings.total === 0;
  const tierEmpty = Boolean(diffClass) && !activeFilterCount;
  const total = findings.total;
  const loadingMore = findings.loading && findings.loadedCount > 0;
  const selectedEntry = selectedKey ? Object.entries(findings.rows).find(([index, finding]) => findingKey(finding, Number(index)) === selectedKey) : undefined;
  const selectedIndex = selectedEntry ? Number(selectedEntry[0]) : -1;
  const selected = selectedEntry?.[1];
  const selectRowIndex = (index: number) => {
    const finding = findings.rows[index];
    if (finding) {
      pendingSelectIndexRef.current = undefined;
      setSelectedKey(findingKey(finding, index));
      return;
    }
    pendingSelectIndexRef.current = index;
    findings.ensureIndex(index);
  };
  const closeSourcePane = () => {
    const returnIndex = selectedIndex;
    setSelectedKey(undefined);
    window.setTimeout(() => {
      const rowAction = returnIndex >= 0 ? document.querySelector<HTMLElement>(`.findings-table tbody tr[data-index="${returnIndex}"] .finding-open`) : null;
      (rowAction ?? document.querySelector<HTMLElement>('.findings-table[role="region"]'))?.focus();
    }, 0);
  };
  const firstPageError = Object.entries(findings.pageErrors)[0];
  return <section className="report">
    {/* Loop 145 · the raw engine text is still there, on `title`, for anyone
        debugging it. What is on screen is the part a reader can act on. */}
    {data.warnings?.length ? <ReportWarnings warnings={data.warnings} go={go} /> : null}
    {!emptyScan && <>
    <div className="analysis-toolbar-shell">
      <div className="analysis-toolbar" role="search">
        <div className="toolbar-top">
          <label className="analysis-search"><MagnifierIcon aria-hidden="true" /><span className="sr-only">Search findings</span><input value={filters.q} onChange={(event) => updateFilters({ ...filters, q: event.target.value })} placeholder="Search message, rule, or file" /></label>
          <span className="toolbar-result-count" aria-live="polite"><strong>{total}</strong> {total === 1 ? 'finding' : 'findings'}</span>
          <button type="button" className="button secondary" popoverTarget={filterId} aria-controls={filterId}><ListFilter size={16}/>Filters{activeFilterCount ? ' (' + activeFilterCount + ')' : ''}</button>
          <button type="button" aria-label="Compact rows" className="button secondary density-toggle" aria-pressed={dense} title={dense ? 'Switch to comfortable row spacing' : 'Switch to compact row spacing'} onClick={toggleDensity}><Rows3 size={16}/>Compact</button>

        </div>
        <fieldset className="severity-filter" aria-label="Severity">
          {SEVERITY_ORDER.map(severity => {
            const count = counts[severity];
            const active = selectedSeverities.includes(severity);
            return <button type="button" key={severity} className={`chip sev-chip ${severity}${active ? ' pressed' : ''}`}
              aria-pressed={active} disabled={!diffClass && !staleCounts && count === 0 && !active} onClick={() => toggleSeverity(severity)}>
              <i className={`sev-dot sev-${severity}`} aria-hidden="true" />
              {SEVERITY_LABELS[severity]}
              {!diffClass && !staleCounts && <span className="chip-count">{count}</span>}
            </button>;
          })}
        </fieldset>
        <div className="toolbar-groups" id={filterId} popover="auto" aria-label="Filter findings">
          {!diffClass && <div className="filter-group">
            <span className="filter-group-label" aria-hidden="true">Status</span>
            <fieldset className="chip-group" aria-label="Status">{STATUS_OPTIONS.map((status) => <button type="button" key={status} className={`chip${filters.status === status ? ' pressed' : ''}`} aria-pressed={filters.status === status} onClick={() => toggleStatus(status)}>{STATUS_LABELS[status]}<span className="chip-count">{statusCounts?.[status] ?? countByStatus.get(status) ?? 0}</span></button>)}</fieldset>
          </div>}
          {/* Sorting for the collapsed rails happens on the whole set, so the
              order a reader sees in "+N" matches the order they saw in the rail.
              Counting `runById` here (not just findings) keeps a tool that ran
              but reported zero findings in the list at all — a "0" chip is how
              you find the analyzer that came back clean. */}
          {tools.length > 0 && <div className="filter-group filter-group-grow">
            <span className="filter-group-label" aria-hidden="true">Tool</span>
            <fieldset className="chip-group" aria-label="Tool">
              {visibleTools.map((tool) => { const run = runById.get(tool); const runTitle = run ? `${run.status ?? 'unknown'}${run.duration_ms !== undefined ? ` · ${compactDuration(run.duration_ms)}` : ''}${run.warning_count ? ` · coverage incomplete (${run.warning_count} warning${run.warning_count === 1 ? '' : 's'})` : ''}` : 'Reported findings; no run recorded on this scan'; return <button type="button" key={tool} className={`chip${filters.analyzer === tool ? ' pressed' : ''}`} aria-pressed={filters.analyzer === tool} title={runTitle} onClick={() => toggleAnalyzer(tool)}>{analyzerName(tool)}{run?.warning_count ? <span className="chip-flag" role="img" aria-label="coverage incomplete">!</span> : null}<span className="chip-count">{countByAnalyzer.get(tool) ?? 0}</span></button>; })}
              {toolsOver && <MoreTools open={toolsOpen} onToggle={() => setToolsOpen((open) => !open)} hidden={tools.filter((tool) => !visibleTools.includes(tool))} selected={filters.analyzer} onPick={toggleAnalyzer} countOf={(tool) => countByAnalyzer.get(tool) ?? 0} warnOf={(tool) => !!runById.get(tool)?.warning_count} />}
            </fieldset>
          </div>}
          {categories.length > 0 && <div className="filter-group filter-group-wide">
            <span className="filter-group-label" aria-hidden="true">Type</span>
            <fieldset className="chip-rail chip-group" aria-label="Type">
              {visibleCategories.map((category) => <button type="button" key={category} className={`chip${filters.category === category ? ' pressed' : ''}`} aria-pressed={filters.category === category} onClick={() => toggleCategory(category)}>{findingCategoryLabel(category)}<span className="chip-count">{categories.find(([key]) => key === category)?.[1] ?? 0}</span></button>)}
              {categoriesOver && <MoreCategories open={categoriesOpen} onToggle={() => setCategoriesOpen((open) => !open)} hidden={categories.filter(([name]) => !visibleCategories.includes(name))} selected={filters.category} onPick={toggleCategory} />}
            </fieldset>
          </div>}
          <div className="apply-filters">
            <button type="button" className="text-button" disabled={!activeFilterCount} onClick={clearFilters}>Clear</button>
            <button type="button" className="button primary" popoverTarget={filterId} popoverTargetAction="hide">Show results</button>
          </div>
        </div>
      </div>
    </div>
    <FilterChips filters={filters} onRemove={removeFilter} />
    </>}
    <div className="analysis-split" data-pane={selected ? 'open' : 'closed'}>
      <div className="findings-col" data-scoped={selected ? 'true' : undefined}>
        {suppressQueue.length > 1 && <p role="status" aria-live="polite">{suppressStatus || `Bulk suppression: the reason you enter applies to all ${suppressQueue.length} selected findings.`}</p>}
        <div className={`finding-list analysis-list${dense ? ' finding-dense' : ''}`}>
          {findings.initialLoading && !loadedFindings.length ? <SkeletonTable rows={5} cols={5} className="findings-table" /> : findings.initialError && !loadedFindings.length ? <ErrorPanel error={findings.initialError} retry={() => findings.retryPage(1)} /> : total > 0 ? <FindingsTable rows={findings.rows} totalCount={total} ensureIndex={findings.ensureIndex} dense={dense} sort={sort} onSort={changeSort} activeKey={selectedKey} onSelect={(_finding, index) => selectRowIndex(index)} canSuppress={canManageSuppressions} onSuppress={setSuppressing} onBulkSuppress={queueBulkSuppress} selectionReset={selectionEpoch} onRestore={restoreFinding} suppressionReasons={suppressionReasons} notify={notify ?? noopNotify} /> : emptyScan ? (
            dataScan.state !== 'completed' ? null : <div className="report-complete">
              {dataScan.profile === 'local' ? <p>Lint and dependency checks were not included.</p> :
                <span role="status" className="sr-only">No findings were reported by the checks that ran.</span>}
            </div>
          ) : tierEmpty ? <Empty title={`No ${diffClass === 'not_evaluated' ? 'unevaluated' : diffClass} findings`} icon={<CheckShieldIcon />}>{DIFF_TIER_EMPTY[diffClass!]}</Empty> : <Empty title={noFindingsTitle} icon={<MagnifierIcon />}>{noFindingsCopy}</Empty>}
        </div>
        {(total > PAGE_SIZE_OPTIONS[0] || loadingMore || firstPageError || findings.loadedCount < total) && <div className="load-more">
          <span className="load-more-status">Loaded {findings.loadedCount} of {total}</span>
          <fieldset className="segmented page-size" aria-label="Rows per fetch">{PAGE_SIZE_OPTIONS.map((size) => <button key={size} type="button" aria-pressed={pageSize === size} onClick={() => { if (size !== pageSize) changePageSize(size); }}>{size}</button>)}</fieldset>
          {firstPageError ? <span className="load-more-status" role="alert">Some findings could not load. <button type="button" className="text-button" onClick={() => findings.retryPage(Number(firstPageError[0]))}>Retry</button></span> : loadingMore ? <span className="loading-more" role="status"><i className="spinner" aria-hidden="true" />Loading rows…</span> : findings.loadedCount < total ? <span className="load-more-status">Scroll to load more</span> : <span className="load-more-status">End of list</span>}
        </div>}
      </div>
      {selected && <SourcePane scanId={scanId} scanKind={dataScan.kind} finding={selected} workspaceId={workspaceId} onClose={closeSourcePane} onPrev={() => { if (selectedIndex > 0) selectRowIndex(selectedIndex - 1); }} onNext={() => { if (selectedIndex >= 0 && selectedIndex < total - 1) selectRowIndex(selectedIndex + 1); }} hasPrev={selectedIndex > 0} hasNext={selectedIndex >= 0 && selectedIndex < total - 1} onSuppress={setSuppressing} onRestore={restoreFinding} workspaceRoot={dataScan.diff_source === 'pr' ? undefined : data.workspace?.root_path} />}
    </div>
    <footer className="report-foot">
      <ExportMenu scanId={scanId} csvParams={csvParams} findings={loadedFindings} />
    </footer>
    {suppressing && <SuppressFindingDialog workspaceId={workspaceId} finding={suppressing} onClose={() => { setSuppressing(undefined); setSuppressQueue([]); }} onSuppressed={(reason) => { void suppressQueued(reason); }} notify={notify ?? noopNotify} />}
  </section>;
}

/** Empty-tier copy for diff reports; the verdict and coverage above say whether "none" can be trusted. */
const DIFF_TIER_EMPTY: Record<DiffClass, string> = {
  introduced: 'This pull request adds no findings on the lines it changed.',
  related: 'No findings in changed files outside the touched lines.',
  existing: 'No findings were carried over from the base.',
  fixed: 'This pull request removes no base findings.',
  not_evaluated: 'Every base finding was re-checked on the head side.',
};

/** Flat export row — plain `<a download>` GET links for the Markdown/HTML/SARIF/JSON attachments, an inline "open in a new tab" view of the HTML report, plus a CSV of the currently filtered findings and a client-side Jira CSV. */
function ExportMenu({ scanId, csvParams, findings }: { scanId: string; csvParams: Record<string, string>; findings?: Finding[] }) {
  const [open, setOpen] = useState(false);
  const returnFocus = useRef<HTMLButtonElement>(null);
  const items = [
    { label: 'Markdown', ext: '.md', href: api.markdownUrl(scanId) },
    { label: 'HTML', ext: '.html', href: api.exportUrl(scanId, 'html') },
    { label: 'SARIF', ext: '.sarif', href: api.exportUrl(scanId, 'sarif') },
    { label: 'JSON', ext: '.json', href: api.exportUrl(scanId, 'json') },
  ];
  return <>
    <button ref={returnFocus} className="button secondary" onClick={() => setOpen(true)}><Download size={16}/>Export report</button>
    <Dialog open={open} onOpenChange={setOpen}><DialogContent onCloseAutoFocus={(event) => { event.preventDefault(); returnFocus.current?.focus(); }}>
      <DialogHeader><DialogTitle>Export report</DialogTitle><DialogDescription>Choose the scope to include. Exports describe this scan, not the current source files.</DialogDescription></DialogHeader>
      <section><h3>Full scan report</h3><p className="muted">Includes the whole report regardless of visible filters.</p>
        <div className="export-inline">{items.map((item) => <a key={item.label} className="export-item" href={item.href} download onClick={(event) => { event.preventDefault(); void openSigned(item.href); }}>{item.label}<small>{item.ext}</small></a>)}</div>
        <a className="export-open" href={api.exportUrl(scanId, 'html', { inline: '1' })} target="_blank" rel="noopener noreferrer" onClick={(event) => { event.preventDefault(); void openSigned(api.exportUrl(scanId, 'html', { inline: '1' }), 'tab'); }}>Open HTML report in a new tab<span aria-hidden="true"> ↗</span></a>
      </section>
      <section><h3>All findings matching current filters</h3><p className="muted">Includes matching rows beyond the loaded page.</p><a className="export-item" href={api.exportUrl(scanId, 'csv', csvParams)} download onClick={(event) => { event.preventDefault(); void openSigned(api.exportUrl(scanId, 'csv', csvParams)); }}>CSV (current filters)<small>.csv</small></a></section>
      <section><h3>Loaded findings only</h3><p className="muted">{findings?.length ?? 0} rows currently loaded. Load more findings first to include more rows.</p><button className="export-item whitespace-nowrap" disabled={!findings?.length} onClick={() => downloadJiraCsv(findings ?? [], `jira-${scanId}.csv`)}>Jira CSV<small className="whitespace-nowrap">.csv · loaded rows</small></button></section>
    </DialogContent></Dialog>
  </>;
}

/* ── The rails that collapse ──────────────────────────────────────────
 *
 * A rail of chips stays scannable only while its options fit one glance. The
 * Tool and Type rails scale with how many analyzers a scan ran and how many
 * categories they emit, so on a real workspace they reached 9 and 5 and the
 * toolbar spent three rows on filter chrome before the first finding.
 *
 * Both rails now show their top N by finding count — the order anyone filters
 * in — and put the tail behind a disclosure that says how many it is hiding.
 * A selected option outside the top N is PROMOTED into the rail rather than
 * left behind a closed disclosure, because the alternative looks like the
 * filter silently stopped applying. Selecting something from the disclosure
 * therefore re-sorts the rail around the new selection on the next render,
 * which is what makes the selection impossible to lose.
 *
 * Severity and Status are NOT collapsed: 5 and 3 options is under the limit,
 * and Severity is the filter this page exists for.
 */

/** How many chips a growing rail shows before collapsing its tail. Seven fills
 *  a row on the 1440px report toolbar with the label and count still legible;
 *  eight started wrapping the tail onto a second line. */
export const RAIL_LEAD = 7;

/** The top `limit` entries by `weight`, with `selected` promoted into the rail
 *  if it fell outside. Ties keep their existing order, so the rail does not
 *  reshuffle between renders when counts are equal. */
export function leadingWithSelection(
  entries: string[],
  selected: string | undefined,
  weight: (entry: string) => number,
  limit: number,
): string[] {
  if (entries.length <= limit) return entries;
  const ranked = [...entries].sort((a, b) => weight(b) - weight(a));
  const lead = ranked.slice(0, limit);
  // Promotion trades the last visible slot, not an appended one: a chip past
  // the limit would just recreate the wrap this is meant to remove.
  if (selected && entries.includes(selected) && !lead.includes(selected)) lead[lead.length - 1] = selected;
  return entries.filter((entry) => lead.includes(entry));
}

/** "+N more" for the tool rail. Icon-only chevron, labelled for screen
 *  readers, because the number it hides is the whole point of the control. */
function MoreTools({ open, onToggle, hidden, selected, onPick, countOf, warnOf }: { open: boolean; onToggle: () => void; hidden: string[]; selected?: string; onPick: (tool: string) => void; countOf: (tool: string) => number; warnOf: (tool: string) => boolean }) {
  return (
    <>
      <button type="button" className="chip chip-more" aria-expanded={open} aria-label={`${open ? 'Hide' : 'Show'} ${hidden.length} more tool${hidden.length === 1 ? '' : 's'}`} onClick={onToggle}>
        +{hidden.length}
        <ChevronIcon open={open} />
      </button>
      {open && (
        <span className="chip-scroller" role="group" aria-label="More tools">
          {hidden.map((tool) => <button type="button" key={tool} className={`chip${selected === tool ? ' pressed' : ''}`} aria-pressed={selected === tool} onClick={() => onPick(tool)}>{analyzerName(tool)}{warnOf(tool) ? <span className="chip-flag" role="img" aria-label="coverage incomplete">!</span> : null}<span className="chip-count">{countOf(tool)}</span></button>)}
        </span>
      )}
    </>
  );
}

/** The same disclosure for the Type rail, minus the coverage flag. */
function MoreCategories({ open, onToggle, hidden, selected, onPick }: { open: boolean; onToggle: () => void; hidden: Array<[string, number]>; selected?: string; onPick: (category: string) => void }) {
  return (
    <>
      <button type="button" className="chip chip-more" aria-expanded={open} aria-label={`${open ? 'Hide' : 'Show'} ${hidden.length} more type${hidden.length === 1 ? '' : 's'}`} onClick={onToggle}>
        +{hidden.length}
        <ChevronIcon open={open} />
      </button>
      {open && (
        <span className="chip-scroller" role="group" aria-label="More types">
          {hidden.map(([category, count]) => <button type="button" key={category} className={`chip${selected === category ? ' pressed' : ''}`} aria-pressed={selected === category} onClick={() => onPick(category)}>{findingCategoryLabel(category)}<span className="chip-count">{count}</span></button>)}
        </span>
      )}
    </>
  );
}

/** Disclosure chevron. Rotates rather than swapping glyphs so the transition
 *  can honour `prefers-reduced-motion` from the one rule in identity.css. */
function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg className="chip-more-chevron" data-open={open} viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M3 4.5 L6 7.5 L9 4.5" />
    </svg>
  );
}

/** Active-filter chips for the filters that have no other visible control —
 *  rule/path arrive from old shared URLs. Severity, type, tool, status, and the
 *  search box already show their own pressed state in the toolbar, so chips for
 *  them would only repeat the UI back at the user. */
function FilterChips({ filters, onRemove }: { filters: FindingFilter; onRemove: (key: keyof FindingFilter) => void }) {
  const chips: Array<{ key: keyof FindingFilter; text: string; removeLabel: string }> = [];
  if (filters.status) chips.push({ key: 'status', text: STATUS_LABELS[filters.status as keyof typeof STATUS_LABELS] ?? filters.status, removeLabel: 'Remove status filter' });
  if (filters.analyzer) chips.push({ key: 'analyzer', text: analyzerName(filters.analyzer), removeLabel: 'Remove tool filter' });
  if (filters.category) chips.push({ key: 'category', text: findingCategoryLabel(filters.category), removeLabel: 'Remove type filter' });
  if (filters.rule) chips.push({ key: 'rule', text: `rule: ${filters.rule}`, removeLabel: 'Remove rule filter' });
  if (filters.path) chips.push({ key: 'path', text: `file: ${filters.path}`, removeLabel: 'Remove file filter' });
  if (!chips.length) return null;
  return <ul className="filter-chips" aria-label="Active filters">{chips.map((chip) => <li className="filter-chip" key={chip.key}>{chip.text}<button type="button" className="filter-chip-remove" aria-label={chip.removeLabel} title={chip.removeLabel} onClick={() => onRemove(chip.key)}>×</button></li>)}</ul>;
}

const COL_WIDTHS_KEY = 'bluntcode.colWidths';
function useColWidthsReport() {
  const [widths, setWidths] = useState<Record<string, number>>(() => {
    try { const raw = window.localStorage.getItem(COL_WIDTHS_KEY); return raw ? JSON.parse(raw) as Record<string, number> : {}; } catch { return {}; }
  });
  const setWidth = (id: string, w: number) => {
    setWidths((prev) => {
      const next = { ...prev, [id]: Math.max(90, Math.min(600, w)) };
      try { window.localStorage.setItem(COL_WIDTHS_KEY, JSON.stringify(next)); } catch {}
      return next;
    });
  };
  return { widths, setWidth };
}

/**
 * Virtualized findings table for the split layout. `rows` is sparse and keyed by
 * absolute position in the server-filtered result set; the virtualizer owns all
 * `totalCount` positions, renders only the viewport window, and asks the parent
 * to fetch the page behind any missing row it is about to display. Row positions
 * therefore stay stable across loaded/unloaded windows while DOM size remains
 * bounded. Rows remain semantic table rows with explicit Open controls:
 * ArrowUp/ArrowDown move focus between those controls, while Enter/Space activate
 * them natively. Rows stay mouse-clickable and operable through the same RowMenu.
 */
function FindingsTable({ rows, totalCount, ensureIndex, dense, sort, onSort, activeKey, onSelect, canSuppress, onSuppress, onBulkSuppress, selectionReset = 0, onRestore, suppressionReasons, notify }: { rows: Record<number, Finding>; totalCount: number; ensureIndex: (index: number) => void; dense: boolean; sort: SortState; onSort: (key: SortKey) => void; activeKey?: string; onSelect: (finding: Finding, index: number) => void; canSuppress: boolean; onSuppress: (finding: Finding) => void; /** Present when the parent supports bulk suppression: receives every selected, suppressible finding at once. */ onBulkSuppress?: (selected: Finding[]) => void; /** Bump to clear the checkbox selection (the parent does this after a bulk action lands). */ selectionReset?: number; onRestore: (finding: Finding) => void; suppressionReasons?: Map<string, string>; notify?: (n: Notice) => void }) {
  // bulk selection (checkbox per row, additive header). Selection applies to
  // the loaded sparse windows; unloaded rows are never claimed or exported.
  const [selectedIds, setSelectedIds] = useState<Set<string>>(new Set());
  useEffect(() => { if (selectionReset > 0) setSelectedIds(new Set()); }, [selectionReset]);
  /** Clipboard write with a toast confirm — the row menu closes on select, so the
   *  old inline check-mark swap has nothing to attach to. */
  const copyFinding = async (finding: Finding) => {
    if (await copyToClipboard(findingSummaryText(finding))) notify?.({ kind: 'success', text: 'Finding details copied to the clipboard.' });
  };
  const loadedEntries = useMemo(() => Object.entries(rows).map(([index, finding]) => [Number(index), finding] as const).sort((a, b) => a[0] - b[0]), [rows]);
  const loadedIds = loadedEntries.map(([index, finding]) => findingKey(finding, index));
  const loadedSelectedEntries = loadedEntries.filter(([index, finding]) => selectedIds.has(findingKey(finding, index)));
  const allSelected = loadedIds.length > 0 && loadedIds.every((id) => selectedIds.has(id));
  const someSelected = loadedIds.some((id) => selectedIds.has(id)) && !allSelected;
  const selectedCount = loadedSelectedEntries.length;
  const selectAllRef = useRef<HTMLInputElement>(null);
  useEffect(() => { if (selectAllRef.current) selectAllRef.current.indeterminate = !!someSelected; }, [someSelected]);
  const toggleSelectAll = (checked: boolean) => {
    if (checked) setSelectedIds(new Set(loadedIds)); else setSelectedIds(new Set());
  };
  const toggleRowSelect = (id: string, checked: boolean) => {
    const next = new Set(selectedIds);
    if (checked) next.add(id); else next.delete(id);
    setSelectedIds(next);
  };

  const scrollRef = useRef<HTMLDivElement>(null);
  const estimatedRowSize = dense ? 42 : 68;
  const rowVirtualizer = useVirtualizer<HTMLDivElement, HTMLTableRowElement>({
    count: totalCount,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => estimatedRowSize,
    overscan: 8,
    getItemKey: (index) => index,
    // jsdom and early layout both measure zero; the estimate is the floor while
    // real taller card-layout rows (small screens) still grow the scrollbar.
    measureElement: (element) => Math.max(element.getBoundingClientRect().height, estimatedRowSize),
    // The container's intrinsic height depends on the virtual rows themselves,
    // so a zero measurement (jsdom always; first real layout occasionally) must
    // not deadlock windowing. Treat it as a small viewport until rows/layout
    // produce a real height.
    observeElementRect: (instance, cb) => observeElementRect(instance, (rect) => cb(rect.height === 0 ? { width: Math.max(rect.width, 1024), height: 600 } : rect)),
    initialRect: { width: 1024, height: 600 },
  });
  useEffect(() => { rowVirtualizer.measure(); }, [dense, rowVirtualizer]);
  const virtualRows = rowVirtualizer.getVirtualItems();
  // Fetch windows only because the viewport needs them. The parent hook dedupes
  // requests, so running after every render is cheap and also covers virtualizer
  // range changes that happen without a state transition in this component.
  useEffect(() => {
    for (const virtualRow of virtualRows) ensureIndex(virtualRow.index);
  });

  /** ArrowUp/ArrowDown move focus between the Open controls for row positions.
   *  If the target is outside the rendered window, scroll it in first and focus
   *  its control after the virtualizer commits its replacement rows. Enter and
   *  Space activate the focused button natively. */
  const focusRow = (index: number) => {
    rowVirtualizer.scrollToIndex(index, { align: 'auto' });
    const current = scrollRef.current?.querySelector<HTMLButtonElement>(`tbody tr[data-index="${index}"] .finding-open`);
    if (current) {
      current.focus();
      return;
    }
    window.requestAnimationFrame(() => {
      scrollRef.current?.querySelector<HTMLButtonElement>(`tbody tr[data-index="${index}"] .finding-open`)?.focus();
    });
  };
  const onRowKeyDown = (event: ReactKeyboardEvent<HTMLButtonElement>, index: number) => {
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
    event.preventDefault();
    const next = event.key === 'ArrowDown' ? Math.min(index + 1, totalCount - 1) : Math.max(index - 1, 0);
    ensureIndex(next);
    focusRow(next);
  };
  const handleBulkCopy = async () => {
    const sel = loadedSelectedEntries.map(([, finding]) => finding);
    const text = sel.map(findingSummaryText).join('\n\n');
    if (text) await copyToClipboard(text);
  };
  const handleBulkExport = () => {
    const sel = loadedSelectedEntries.map(([, finding]) => finding);
    if (!sel.length) return;
    const header = ['severity','rule_id','message','path','analyzer_id'];
    const csvRows = sel.map((f) => [f.severity, f.rule_id ?? '', f.message ?? '', f.relative_path ?? '', f.analyzer_id]);
    const blob = new Blob([toCsv(header, csvRows)], { type: 'text/csv' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a'); a.href = url; a.download = 'findings-selected.csv'; a.click(); URL.revokeObjectURL(url);
  };
  const handleBulkSuppress = () => {
    const sel = loadedSelectedEntries.map(([, finding]) => finding).filter((finding) => finding.fingerprint && canSuppress);
    if (!sel.length) return;
    // Hand the whole selection to the parent so ONE reason dialog covers every
    // finding; calling onSuppress in a loop only ever kept the last row.
    if (onBulkSuppress) onBulkSuppress(sel);
    else sel.forEach((finding) => { onSuppress(finding); });
  };
  // column resizing
  const { widths, setWidth } = useColWidthsReport();
  const resizingRef = useRef<{ id: string; startX: number; startW: number } | null>(null);
  const onResizeStart = (e: React.PointerEvent, id: string, cur: number) => {
    (e.target as HTMLElement).setPointerCapture?.(e.pointerId);
    resizingRef.current = { id, startX: e.clientX, startW: cur };
    const onMove = (ev: PointerEvent) => { if (!resizingRef.current) return; const d = ev.clientX - resizingRef.current.startX; setWidth(resizingRef.current.id, resizingRef.current.startW + d); };
    const onUp = () => { resizingRef.current = null; window.removeEventListener('pointermove', onMove); window.removeEventListener('pointerup', onUp); };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
  };
  const headerStyle = (id: string) => widths[id] ? { width: widths[id], minWidth: widths[id] } : undefined;
  const resizeHandle = (id: string) => (
    <span role="separator" aria-orientation="vertical" aria-label={'Resize '+(id === 'path' ? 'File' : id === 'analyzer' ? 'Tool' : id)+' column'} aria-valuenow={Math.round(widths[id]??160)} aria-valuemin={90} aria-valuemax={600} onPointerDown={(e)=>onResizeStart(e,id,widths[id]??160)} className="column-resize-handle" tabIndex={0} onKeyDown={(e)=>{ if(e.key==='ArrowLeft') setWidth(id,(widths[id]??160)-16); if(e.key==='ArrowRight') setWidth(id,(widths[id]??160)+16); }} />
  );

  const paddingTop = virtualRows.length ? virtualRows[0]!.start : 0;
  const paddingBottom = virtualRows.length ? rowVirtualizer.getTotalSize() - virtualRows[virtualRows.length - 1]!.end : 0;
  const colCount = 5;
  return <div className="space-y-2">
    {selectedCount>0 && <div role="toolbar" aria-label="Bulk actions" className="flex flex-wrap items-center gap-2 rounded-[var(--radius-button)] border border-[var(--color-rule)] bg-[var(--color-surface-muted)] px-3 py-2 shadow-[var(--shadow-card)]"><span className="inline-flex items-center rounded-[var(--radius-button)] bg-[var(--color-accent)] px-2 py-0.5 text-xs font-semibold text-[var(--color-accent-ink)]" aria-live="polite">{selectedCount} selected</span><button type="button" onClick={handleBulkSuppress} className="inline-flex h-7 items-center gap-1.5 rounded-[var(--radius-button)] border border-[var(--color-rule)] bg-[var(--color-surface)] px-3 text-xs font-semibold shadow-[var(--shadow-card)]">Suppress selected</button><button type="button" onClick={handleBulkExport} className="inline-flex h-7 items-center gap-1.5 rounded-[var(--radius-button)] border border-[var(--color-rule)] bg-[var(--color-surface)] px-3 text-xs font-semibold shadow-[var(--shadow-card)]">Export selected CSV</button><button type="button" onClick={handleBulkCopy} className="inline-flex h-7 items-center gap-1.5 rounded-[var(--radius-button)] border border-[var(--color-rule)] bg-[var(--color-surface)] px-3 text-xs font-semibold shadow-[var(--shadow-card)]">Copy</button></div>}
    <div ref={scrollRef} className="findings-table table-wrap" role="region" aria-label="Findings table" tabIndex={0}><table className="rtable"><caption className="sr-only">Findings matching the current filters</caption><thead><tr>
      <th scope="col" className="relative sticky left-0 z-[2] bg-[var(--color-surface-muted)] shadow-[var(--shadow-card)]" style={headerStyle('severity')} aria-sort={sort.key==='severity'?(sort.dir==='asc'?'ascending':'descending'):'none'}><div className="flex items-center gap-2"><input ref={selectAllRef} type="checkbox" role="checkbox" aria-label="Select all" checked={!!allSelected} onChange={(e)=>toggleSelectAll(e.target.checked)} /><button type="button" className={'th-sort'+(sort.key==='severity'?' active':'')} onClick={()=>onSort('severity')}>Severity<span className="sort-arrow" aria-hidden="true">{sort.key==='severity'?(sort.dir==='asc'?'▲':'▼'):''}</span>{sort.key==='severity' && <span className="sr-only"> (sorted {sort.dir==='asc'?'ascending' : 'descending'})</span>}</button></div>{resizeHandle('severity')}</th>
      <th scope="col" className="relative" style={headerStyle('finding')}>Finding{resizeHandle('finding')}</th>
      <th scope="col" className="relative" style={headerStyle('path')} aria-sort={sort.key==='path'?(sort.dir==='asc'?'ascending':'descending'):'none'}><button type="button" className={'th-sort'+(sort.key==='path'?' active':'')} onClick={()=>onSort('path')}>File<span className="sort-arrow" aria-hidden="true">{sort.key==='path'?(sort.dir==='asc'?'▲':'▼'):''}</span>{sort.key==='path' && <span className="sr-only"> (sorted {sort.dir==='asc'?'ascending':'descending'})</span>}</button>{resizeHandle('path')}</th>
      <th scope="col" className="relative" style={headerStyle('analyzer')} aria-sort={sort.key==='analyzer'?(sort.dir==='asc'?'ascending':'descending'):'none'}><button type="button" className={'th-sort'+(sort.key==='analyzer'?' active':'')} onClick={()=>onSort('analyzer')}>Tool<span className="sort-arrow" aria-hidden="true">{sort.key==='analyzer'?(sort.dir==='asc'?'▲':'▼'):''}</span>{sort.key==='analyzer' && <span className="sr-only"> (sorted {sort.dir==='asc'?'ascending':'descending'})</span>}</button>{resizeHandle('analyzer')}</th>
      <th scope="col" className="relative" style={headerStyle('status')} aria-sort={sort.key==='status'?(sort.dir==='asc'?'ascending':'descending'):'none'}><button type="button" className={'th-sort'+(sort.key==='status'?' active':'')} onClick={()=>onSort('status')}>Status<span className="sort-arrow" aria-hidden="true">{sort.key==='status'?(sort.dir==='asc'?'▲':'▼'):''}</span>{sort.key==='status' && <span className="sr-only"> (sorted {sort.dir==='asc'?'ascending':'descending'})</span>}</button>{resizeHandle('status')}</th>
    </tr></thead><tbody>
      {paddingTop > 0 && <tr className="virtual-spacer" aria-hidden="true"><td colSpan={colCount} style={{ height: paddingTop, padding: 0, border: 0 }} /></tr>}
      {virtualRows.map((virtualRow) => {
        const index = virtualRow.index;
        const finding = rows[index];
        if (!finding) {
          return (
            <tr key={virtualRow.key} ref={rowVirtualizer.measureElement} data-index={index} className="finding-placeholder" aria-label={`Loading finding ${index + 1}`} tabIndex={0}>
              <td colSpan={colCount}><span className="loading-more"><i className="spinner" aria-hidden="true" />Loading finding…</span></td>
            </tr>
          );
        }
        const rowKey = findingKey(finding, index);
        const rowTitle = rowTitleFor(finding);
        const rowBody = rowMessage(finding);
        const suppressed = finding.status === 'suppressed';
        const isSelected = selectedIds.has(rowKey);
        const isActive = activeKey === rowKey;
        const rowMenuItems = [{ label: 'Copy details', onSelect: () => { void copyFinding(finding); } }, ...(canSuppress && finding.fingerprint ? [suppressed ? { label: 'Restore', onSelect: () => onRestore(finding) } : { label: 'Suppress…', onSelect: () => onSuppress(finding) }] : [])];
        return (
          <tr key={virtualRow.key} ref={rowVirtualizer.measureElement} data-index={index} className={`${severityEdgeClass(finding.severity)}${isSelected ? ' selected' : ''}${isActive ? ' active' : ''}`} onClick={() => onSelect(finding, index)}>
            <td className="sticky left-0 z-[1] bg-[var(--color-surface)] shadow-[var(--shadow-card)]" style={headerStyle('severity')} onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
              <span className="flex items-center gap-2"><input type="checkbox" role="checkbox" aria-label={`Select ${rowTitle} at ${findingLocation(finding)}`} checked={isSelected} onChange={(e) => toggleRowSelect(rowKey, e.target.checked)} onClick={(e) => e.stopPropagation()} /><span className={'severity '+finding.severity}><i className="sev-dot" aria-hidden="true" />{SEVERITY_LABELS[finding.severity] ?? finding.severity}</span></span>
            </td>
            <td className="finding-summary" style={headerStyle('finding')} title={finding.message ?? rowTitle}>
              <button type="button" className="finding-open" aria-label={`${finding.severity} ${rowTitle}${finding.relative_path ? ` in ${finding.relative_path}` : ''} — open in the source pane`} aria-current={isActive ? 'true' : undefined} onClick={(e) => { e.stopPropagation(); onSelect(finding, index); }} onKeyDown={(e) => onRowKeyDown(e, index)}>
                <strong>{rowTitle}</strong>
              </button>
              {rowBody && <span className="finding-message">{rowBody}</span>}
            </td>
            <td data-label="File" style={headerStyle('path')}><code className="finding-path" title={findingLocation(finding)}>{shortFindingLocation(finding)}</code></td>
            <td data-label="Tool" style={headerStyle('analyzer')}><span className="tag">{analyzerName(finding.analyzer_id)}</span></td>
            <td data-label="Status" style={headerStyle('status')} onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
              <div className="finding-actions-cell">{finding.status ? <span className={'status-text'+(suppressed ? ' suppressed' : '')}>{finding.status}</span> : '—'}{suppressed && finding.fingerprint && suppressionReasons?.has(finding.fingerprint) && <span className="suppression-reason" title={`Suppressed: ${suppressionReasons.get(finding.fingerprint)}`}>{suppressionReasons.get(finding.fingerprint)}</span>}<span className="finding-row-actions"><RowMenu label={'Actions for '+rowTitle} items={rowMenuItems} /></span></div>
            </td>
          </tr>
        );
      })}
      {paddingBottom > 0 && <tr className="virtual-spacer" aria-hidden="true"><td colSpan={colCount} style={{ height: paddingBottom, padding: 0, border: 0 }} /></tr>}
    </tbody></table></div></div>;
}

/** The incomplete-analysis banner. Every "tool is not installed" warning,
 *  whatever its wording, folds into ONE line naming the tools with a single
 *  Set up tools action; other reasons keep the per-reason grouping below. */
export function ReportWarnings({ warnings, go }: { warnings: string[]; go?: (r: Route) => void }) {
  const groups = groupAnalyzerWarnings(warnings);
  const missing = groups.filter((group) => group.missing);
  const missingTools = missing.flatMap((group) => group.tools);
  const rest = groups.filter((group) => !group.missing);
  return <div className="inline-warning report-warnings" role="note">
    <strong>Incomplete analysis</strong>
    {missingTools.length > 0 && <span className="missing-tools" title={missing.flatMap((group) => group.raw).join('\n')}>
      <b>{missingTools.length === 1 ? '1 tool isn’t installed' : `${missingTools.length} tools aren’t installed`}</b>{' '}({missingTools.join(', ')}), so {missingTools.length === 1 ? 'its checks were' : 'their checks were'} skipped and this report covers fewer checks.
      {go ? <> <button type="button" className="text-button" onClick={() => go({ page: 'tools' })}>Set up tools →</button></> : <> <a href="/tools">Set up tools →</a></>}
    </span>}
    {rest.map((group) => <span key={group.key} title={group.raw.join('\n')}>{group.tools.length ? <><b>{group.tools.join(', ')}</b> — {group.reason}</> : group.reason}</span>)}
  </div>;
}

/** Seven analyzers failing for the same reason read as one line, not seven:
 *  "Ruff, Biome, Gitleaks — Not installed on this computer." */
export function groupAnalyzerWarnings(warnings: string[]) {
  const groups = new Map<string, { key: string; reason: string; tools: string[]; raw: string[]; missing: boolean }>();
  for (const warning of warnings) {
    const text = humanizeAnalyzerError(warning);
    const split = /^([^:]{1,40}): (.+)$/.exec(text);
    const tool = split && !/\s{2,}/.test(split[1]) ? split[1] : null;
    const reason = tool ? split![2] : text;
    const missing = Boolean(tool) && isMissingToolMessage(reason);
    const key = missing ? 'missing' : tool ? `t:${reason}` : `r:${text}`;
    const group = groups.get(key) ?? { key, reason, tools: [], raw: [], missing };
    if (tool && !group.tools.includes(tool)) group.tools.push(tool);
    group.raw.push(warning);
    groups.set(key, group);
  }
  return [...groups.values()];
}
