import { Fragment, useCallback, useEffect, useRef, useState } from 'react';
import { api } from '../api';
import { openSigned } from '../session';
import type { Scan } from '../types';
import type { Route } from '../lib/router';
import { isTerminalScanState } from '../lib/scanEvents';
import { analyzerName, compactDuration, count, date, preciseDate, relativeTime, scanStateDisplay } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { Empty, ErrorPanel } from '../components/ui';
import { ScanIcon } from '../components/icons';
import { SkeletonTable } from '../components/skeletons';
import { ComparePanel } from '../components/ComparePanel';
import { PageHeader, TitleName } from '../components/PageHeader';
import { RowMenu, type RowMenuItem } from '../components/RowMenu';
import { Badge } from '../components/ui/badge';
import { Activity, Gauge, History as HistoryIcon } from 'lucide-react';
import { StatTile } from '../components/viz/StatTile';
import { Sparkline } from '../components/viz/Sparkline';
import { ListFooter } from '../components/ListFooter';
import { FilterBar } from '../components/FilterBar';
import { DataTableShell } from '../components/DataTableShell';

function useDateFilter() {
  const [from, setFrom] = useState('');
  const [to, setTo] = useState('');
  return { from, to, setFrom, setTo, hasFilter: !!from || !!to };
}

/** Reads the initial page from `?page=N` so a deep link or reload restores the user's place. */
function initialPageFromUrl(): number {
  const requested = Number(new URLSearchParams(window.location.search).get('page'));
  return Number.isInteger(requested) && requested > 1 ? requested : 1;
}

/** Mirrors the current page into `?page=N` (keeping any other params) without adding a history entry; page 1 removes the param. */
function syncPageParam(next: number) {
  const params = new URLSearchParams(window.location.search);
  if (next > 1) params.set('page', String(next));
  else params.delete('page');
  const query = params.toString();
  window.history.replaceState(null, '', `${window.location.pathname}${query ? `?${query}` : ''}`);
}

/** Reads an in-progress or completed comparison from `?compare={a}&with={b}` so a deep link or reload restores it. Comparing a scan with itself is treated as a plain selection. */
function initialCompareFromUrl(): { a?: string; b?: string } {
  const params = new URLSearchParams(window.location.search);
  const a = params.get('compare') ?? undefined;
  const b = params.get('with') ?? undefined;
  if (!a) return {};
  return { a, b: b && b !== a ? b : undefined };
}

/** Mirrors the compare selection into `?compare=&with=` (keeping other params) without adding a history entry; a full cancel removes both. */
function syncCompareParams(a?: string, b?: string) {
  const params = new URLSearchParams(window.location.search);
  if (a) params.set('compare', a); else params.delete('compare');
  if (b) params.set('with', b); else params.delete('with');
  const query = params.toString();
  window.history.replaceState(null, '', `${window.location.pathname}${query ? `?${query}` : ''}`);
}

/** Scans that can take part in a comparison: finished cleanly or with warnings, plus cancelled scans — those are partial, so picking one asks for an explicit "compare anyway". */
export function isComparableScan(scan: Scan): boolean {
  return scan.state === 'completed' || scan.state === 'completed_with_warnings' || scan.state === 'cancelled';
}

export function HistoryPage({ workspaceId, go }: { workspaceId: string; go: (r: Route) => void }) {
  const [page, setPage] = useState(initialPageFromUrl);
  const dateFilter = useDateFilter();
  // Two-phase compare selection: `a` is the scan the user started from, `b` the
  // "with this" pick. Both set → the panel above the table shows the diff. A
  // cancelled (partial) scan waits in `pendingPartial` for an explicit accept.
  const [pair, setPair] = useState(initialCompareFromUrl);
  const [pendingPartial, setPendingPartial] = useState<Scan>();
  const workspace = useLoad((signal) => api.workspace(workspaceId, { signal }), [workspaceId]);
  const dateOpts = dateFilter.hasFilter ? { date_from: dateFilter.from || undefined, date_to: dateFilter.to || undefined } : undefined;
  const state = useLoad((signal) => api.scansPage(workspaceId, page, historyPageSize, { ...dateOpts, signal }), [workspaceId, page, dateFilter.from, dateFilter.to]);
  const filtering = dateFilter.hasFilter;
  const view = state;
  // The toolbar count is the ONE place this screen reports "how many scans":
  // with a filter active it reports the filtered total vs workspace scan count ("3 of 8 scans").
  const fullTotal = filtering ? (state.data?.total_unfiltered ?? state.data?.total ?? 0) : (state.data?.total ?? state.data?.items?.length ?? 0);
  const filteredTotal = state.data?.total ?? state.data?.items?.length ?? 0;
  /* "17 scans" told the user the size of the history but nothing about where
     they were standing in it — with six rows on screen and "Page 1 of 3" in the
     footer, the two facts never reconciled, and the reader had to do the
     subtraction. The position now rides along with the total, which is the same
     information the workspaces table already showed and the same reason.

     The range only appears when there is more than one page. On a single page
     "1-6 of 6" is arithmetic with no payoff, and the footer already says
     "Page 1 of 1". */
  const pageCount = Math.max(1, Math.ceil(filteredTotal / historyPageSize));
  const rangeLine = !view.data || pageCount < 2 ? '' : ` · ${count((page - 1) * historyPageSize + 1)}–${count(Math.min(page * historyPageSize, filteredTotal))}`;
  const countLine = !view.data
    ? ''
    : (filtering && fullTotal !== filteredTotal
      ? `${count(filteredTotal)} of ${count(fullTotal)} scans`
      : `${count(filteredTotal)} ${filteredTotal === 1 ? 'scan' : 'scans'}`) + rangeLine;
  const gotoPage = (next: number) => { setPage(next); syncPageParam(next); };
  useEffect(() => {
    if (state.data && state.data.items.length === 0 && state.data.total > 0 && page > 1) { setPage(1); syncPageParam(1); }
  }, [state.data, page]);

  // Compare selection flow. The diff itself is requested by ComparePanel as
  // (newer, older) — the page only tracks the picked ids in click order.
  const cancelCompare = useCallback(() => {
    setPair({});
    setPendingPartial(undefined);
    syncCompareParams();
  }, []);
  const startCompare = (scan: Scan) => {
    if (scan.state === 'cancelled') { setPendingPartial(scan); return; }
    setPendingPartial(undefined);
    setPair({ a: scan.id });
    syncCompareParams(scan.id);
  };
  const chooseSecond = (scan: Scan) => {
    if (!pair.a || scan.id === pair.a) return;
    if (scan.state === 'cancelled') { setPendingPartial(scan); return; }
    setPendingPartial(undefined);
    setPair({ a: pair.a, b: scan.id });
    syncCompareParams(pair.a, scan.id);
  };
  const acceptPartial = () => {
    const scan = pendingPartial;
    if (!scan) return;
    setPendingPartial(undefined);
    if (pair.a && scan.id !== pair.a) { setPair({ a: pair.a, b: scan.id }); syncCompareParams(pair.a, scan.id); }
    else { setPair({ a: scan.id }); syncCompareParams(scan.id); }
  };
  const onComparePick = (scan: Scan) => {
    // With a comparison already open the rows keep their compare menus so the
    // pair can be CHANGED without closing the panel first: a fresh pick here
    // restarts the selection with this scan as the new base.
    if (pair.a && pair.b) { startCompare(scan); return; }
    return pair.a ? chooseSecond(scan) : startCompare(scan);
  };
  // Escape is the keyboard way out of any compare state — mid-selection or a shown panel.
  useEffect(() => {
    if (!pair.a && !pendingPartial) return;
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') cancelCompare(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [pair.a, pendingPartial, cancelCompare]);
  // Scans already in hand (either table source) feed the strip's copy; the strip
  // fetches on its own only when the base scan lives on another server page.
  const knownScans = new Map<string, Scan>();
  for (const scan of state.data?.items ?? []) knownScans.set(scan.id, scan);
  const compareSelecting = !!pair.a && !pair.b;
  // The visible way into compare (it used to live only in each row's overflow
  // menu): the two newest comparable scans on this page.
  const comparable = state.data?.items?.filter((scan) => scan.state === 'completed' || scan.state === 'completed_with_warnings') ?? [];
  const latestPair = comparable.length >= 2 ? { a: comparable[0].id, b: comparable[1].id } : undefined;
  const stripBaseId = pendingPartial?.id ?? pair.a;
  const stripBaseScan = pendingPartial ?? (pair.a ? knownScans.get(pair.a) : undefined);
  // Rows always offer "Compare with…" in the row menu — even while a finished
  // comparison is on screen, so changing the pair never requires closing the
  // panel first. Once a base is picked the rows swap to "Compare with this".
  const tableCompareProps = pair.a && !pair.b ? { compareBaseId: pair.a, onComparePick } : { onComparePick };
  const compareLatestPair = () => {
    if (!latestPair) return;
    setPair(latestPair);
    syncCompareParams(latestPair.a, latestPair.b);
  };
  // The header action is present while scans load too (disabled), so the
  // toolbar does not jump down when the first page resolves.
  const compareAction = pair.b
    ? <button type="button" className="button secondary" onClick={cancelCompare}>Hide comparison</button>
    : pair.a
      ? undefined
      : <button type="button" className="button secondary" disabled={!latestPair} title={!latestPair ? 'At least two completed scans are required' : undefined} onClick={compareLatestPair}>Compare latest two scans</button>;
  const clearDateFilters = () => { dateFilter.setFrom(''); dateFilter.setTo(''); setPage(1); syncPageParam(1); };
  const showDateControls = !view.error || !!view.data;
  // ISO dates compare correctly as strings. An inverted range can never match a
  // scan, so without a hint the user reads the resulting empty table as missing
  // data rather than as a typo.
  const datesInverted = !!dateFilter.from && !!dateFilter.to && dateFilter.from > dateFilter.to;
  return (
    <div className="page workspace-page">
      {/* No workspace sub-nav: the app rail lists this workspace's pages while
          you are inside it. */}
      <div className="workspace-page-body">
        <PageHeader title={workspace.data?.name ? <><TitleName>{workspace.data.name}</TitleName> — History</> : 'Scan history'} actions={compareAction} />
        <HistoryTiles workspaceId={workspaceId} total={filtering ? (state.data?.total_unfiltered ?? state.data?.total) : state.data?.total} />
        {showDateControls && <FilterBar
          className="history-toolbar"
          liveRange
          meta={<span className="history-count">{countLine}</span>}
          onClear={dateFilter.hasFilter ? clearDateFilters : undefined}
          clearLabel="Clear"
          filters={(
            <>
            {/* Loop 150 · the hand-drawn calendar SVG is gone.
                Every one of these fields carried TWO calendar glyphs — the app's
                own on the left, the browser's `::-webkit-calendar-picker-indicator`
                on the right — so the toolbar showed four calendar icons for two
                controls, and it was genuinely ambiguous which one opened the
                picker. The native indicator is styled into the design system
                instead and becomes the only affordance; the input keeps native
                date entry, keyboard support and locale formatting.

                Both fields also start empty (no bound applied) and `dd-mm-yyyy`
                gave no hint of that, so the controls read as broken rather than
                inactive — hence `data-empty`, which fades and dashes the field.
                The "leave empty" explanation rides on `title`, NOT on the
                accessible name: the label stays short and stable. */}
            <label className="history-filter-field"><span className="history-filter-label">From</span><span className="history-filter-input-wrap"><input type="date" value={dateFilter.from} onChange={(e)=>{dateFilter.setFrom(e.target.value); setPage(1); syncPageParam(1);}} className="history-filter-input" data-empty={dateFilter.from ? undefined : ''} aria-label="Filter from date" aria-invalid={datesInverted || undefined} title="Leave empty for no lower bound" /></span></label>
            <label className="history-filter-field"><span className="history-filter-label">To</span><span className="history-filter-input-wrap"><input type="date" value={dateFilter.to} onChange={(e)=>{dateFilter.setTo(e.target.value); setPage(1); syncPageParam(1);}} className="history-filter-input" data-empty={dateFilter.to ? undefined : ''} aria-label="Filter to date" aria-invalid={datesInverted || undefined} title="Leave empty for no upper bound" /></span></label>
            </>
          )}
        />}
        {showDateControls && datesInverted && <p className="history-filter-warning" role="status">The From date is after the To date, so no scan can match. Swap or clear the dates.</p>}
        {(pendingPartial || compareSelecting) && stripBaseId && <CompareStrip baseId={stripBaseId} baseScan={stripBaseScan} pendingScan={pendingPartial} onCancel={cancelCompare} onAccept={acceptPartial} />}
        {pair.a && pair.b && <ComparePanel aId={pair.a} bId={pair.b} onClose={cancelCompare} go={go} />}
        {view.loading ? <SkeletonTable rows={6} cols={5} /> : view.error ? <ErrorPanel error={view.error} retry={view.reload} actions={view.error.includes('NOT_FOUND') && <button type="button" className="button secondary" onClick={() => go({ page: 'workspaces' })}>Back to Workspaces</button>} /> : <HistoryTable scans={state.data?.items ?? []} go={go} paging={{ page, pageSize: historyPageSize, total: state.data?.total ?? 0, hasNext: state.data?.has_next ?? false, onPage: gotoPage }} serverFiltered={filtering} dateFrom={dateFilter.from} dateTo={dateFilter.to} onClearDates={dateFilter.hasFilter ? clearDateFilters : undefined} unfilteredTotal={filtering ? (state.data?.total_unfiltered ?? state.data?.total) : undefined} {...tableCompareProps} />}
      </div>
    </div>
  );
}

/** Sticky instruction strip for compare selection mode. Names the base scan and points at the row menus; when a cancelled (partial) scan was picked, it swaps to an explicit "compare anyway" acceptance. The base scan is usually already in the table rows; if the selection came from a deep link pointing at another server page, it is fetched here. */
function CompareStrip({ baseId, baseScan, pendingScan, onCancel, onAccept }: { baseId: string; baseScan?: Scan; pendingScan?: Scan; onCancel: () => void; onAccept: () => void }) {
  const loaded = useLoad(async (signal): Promise<Scan | undefined> => baseScan ?? ((await api.scan(baseId, { signal })) ?? undefined), [baseId, baseScan?.id]);
  const accepting = !!pendingScan;
  const subject = pendingScan ?? loaded.data;
  return (
    <div className={accepting ? 'compare-strip compare-strip--warning' : 'compare-strip'} role="region" aria-label="Scan comparison selection" aria-busy={!subject}>
      {accepting
        ? <p>The <strong>{date(pendingScan!.finished_at ?? pendingScan!.started_at)}</strong> scan is a partial scan (cancelled before every analyzer finished). Compare anyway?</p>
        : subject
          ? <p>Comparing the <strong>{date(subject.finished_at ?? subject.started_at)}</strong> scan (<strong className="tabular-nums">{subject.total_findings ?? 0}</strong> findings) with… — pick a second scan from a row's actions menu</p>
          : <p>Loading scan details…</p>}
      <div className="compare-strip-actions">
        {accepting && <button type="button" className="button secondary" onClick={onAccept}>Compare anyway</button>}
        <button type="button" className="text-button" onClick={onCancel}>{accepting ? 'Cancel' : 'Cancel compare'}</button>
      </div>
    </div>
  );
}

/** Server-side paging contract handed to HistoryTable by HistoryPage. When absent the table falls back to slicing the given array client-side. */
export interface HistoryPaging {
  page: number;
  pageSize: number;
  total: number;
  hasNext: boolean;
  onPage: (page: number) => void;
}

const historyPageSize = 6;
const DAY_MS = 86_400_000;
export type HistoryBand = 'Today' | 'Yesterday' | 'This week' | 'Earlier';
const bandOrder: HistoryBand[] = ['Today', 'Yesterday', 'This week', 'Earlier'];

/** Absolute stamps for the Date column live in the two formatters below. */

/* Loop 149 · the disambiguator stamp carries seconds.
 *
 * Minute precision was not enough. Measured on the live corpus after the first
 * pass at this: five rows from 24 Aug still produced TWO identical labels —
 * `24 Aug 2026 / 24 Aug, 04:32` twice and `24 Aug, 04:29` twice. Two scans
 * seconds apart in a test corpus is not exotic; a --watch loop or a CI rerun
 * does it routinely. If this stamp's entire job is to tell same-day scans
 * apart, then minute resolution is not finishing the job.
 *
 * Only the old-row stamp gains seconds. Recent rows keep minute precision
 * because their relative label ("3 minutes ago") is already self-ordering and
 * a seconds column there would be noise.
 *
 * Loop 155 · and it is now the CLOCK ALONE. This formatter used to carry
 * `month`/`day` too, so an old row printed `16 Sept 2026` and then
 * `16 Sept 2026, 00:29:26` — the same date twice, in two formats, in one cell.
 * The stamp only ever appears when `relativeTime` has already degraded to a
 * bare date (see historyWhenLabel), which means the date half is by definition
 * already on screen. Repeating it is redundancy, and the part that was actually
 * missing — the time of day — is what the stamp is for. */
const disambiguatingStamp = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' });

/** Loop 149 · what to print in the Date column, and whether to add the clock.
 *
 * `relativeTime` degrades to a bare date past a week, and the absolute stamp
 * beside it was gated to `age < 7 days` — so every row older than a week got
 * exactly one label, the date. Measured on the live corpus: five consecutive
 * scans all rendered `24 Aug 2026`, an identical string on five rows whose whole
 * purpose is to be told apart. Two of them had different finding counts and no
 * visible way to say which was which.
 *
 * So the rule inverts past the 7-day mark: once the label has stopped being
 * relative it is no longer distinguishing anything on its own, and the clock is
 * the only remaining discriminator. Add the time exactly when the relative
 * label stops carrying order.
 */
function historyWhenLabel(stampValue: string | undefined | null, stampTime: number, forceClock = false): { relative: string; absolute: string | null } {
  const relative = relativeTime(stampValue);
  if (Number.isNaN(stampTime)) return { relative, absolute: null };
  const age = Date.now() - stampTime;
  // forceClock: the row's relative label is not unique on this page — a burst
  // of CI runs minutes apart all read "21 minutes ago", which is no label at
  // all when it is the same on every row. The clock (with seconds) is the
  // discriminator the relative label failed to be.
  const needsClock = forceClock || age < 0 || age >= 7 * DAY_MS;
  return { relative, absolute: needsClock ? disambiguatingStamp.format(stampTime) : null };
}

function startOfDay(time: number) {
  const day = new Date(time);
  day.setHours(0, 0, 0, 0);
  return day.getTime();
}

function bandOf(scan: Scan, todayStart: number, now: number): HistoryBand {
  const time = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  if (Number.isNaN(time)) return 'Earlier';
  const day = startOfDay(time);
  if (day >= todayStart) return 'Today';
  if (day === todayStart - DAY_MS) return 'Yesterday';
  if (now - time < 7 * DAY_MS) return 'This week';
  return 'Earlier';
}

/** Buckets scans by recency of finished_at ?? started_at; missing or unparseable stamps land in Earlier. Only non-empty bands are returned, in chronological order. */
export function historyDateBands(scans: Scan[], now = Date.now()): Array<{ band: HistoryBand; scans: Scan[] }> {
  const todayStart = startOfDay(now);
  const grouped: Record<HistoryBand, Scan[]> = { Today: [], Yesterday: [], 'This week': [], Earlier: [] };
  for (const scan of scans) grouped[bandOf(scan, todayStart, now)].push(scan);
  return bandOrder.filter((band) => grouped[band].length > 0).map((band) => ({ band, scans: grouped[band] }));
}

/** Local-day-bounds date match shared by HistoryPage's all-page filtering and
 *  HistoryTable. The date inputs are parsed as LOCAL day bounds
 *  (`new Date('2026-09-06')` alone reads as UTC midnight, so UTC+ users lost
 *  the 00:00-05:30 window). Scans with unparseable dates only match an unset
 *  filter. */
export function scanMatchesDateRange(scan: Scan, dateFrom?: string, dateTo?: string): boolean {
  if (!dateFrom && !dateTo) return true;
  const t = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  if (Number.isNaN(t)) return false;
  if (dateFrom && t < new Date(`${dateFrom}T00:00`).getTime()) return false;
  if (dateTo && t > new Date(`${dateTo}T23:59:59.999`).getTime()) return false;
  return true;
}

function findingsCounts(scan: Scan) {
  return { critical: scan.critical_count ?? 0, high: scan.high_count ?? 0, medium: scan.medium_count ?? 0, low: scan.low_count ?? 0, info: scan.info_count ?? 0 };
}

function hasMarkdownExport(scan: Scan) {
  return isTerminalScanState(scan.state) && (scan.total_findings ?? 0) > 0;
}

/** Downloads (or opens) an export by synthesizing the same anchor click the old inline links performed, so Content-Disposition handling stays identical. */
function triggerDownload(href: string) {
  void openSigned(href);
}

const severityOrder = ['critical', 'high', 'medium', 'low', 'info'] as const;

/** The findings cell reads as severity-composed counts — colored numbers via the
 *  severity tokens ("2 critical · 14 high"), zero buckets omitted — replacing the
 *  old misaligned pill bar. Info is one of the buckets: leaving it out made the
 *  visible split sum to less than the scan's total on every row that had info
 *  findings, so the numbers could never be reconciled. When the API total still
 *  exceeds the categorized buckets, the full total leads
 *  ("500 findings · 2 critical · 480 low"). */
function FindingsCell({ scan }: { scan: Scan }) {
  const counts = findingsCounts(scan);
  const categorized = counts.critical + counts.high + counts.medium + counts.low + counts.info;
  const total = scan.total_findings ?? categorized;
  // A scan that never finished has no meaningful zero — "0 findings" would read
  // as scanned-and-clean; only finished scans may claim a clean sheet.
  if (!total) return <span className="findings-zero tabular-nums">{scan.state === 'completed' || scan.state === 'completed_with_warnings' ? '0' : '—'}</span>;
  return (
    <span className="findings-inline tabular-nums" title={categorized > 0 ? severityOrder.filter((severity) => counts[severity] > 0).map((severity) => `${counts[severity]} ${severity}`).join(' · ') : undefined}>
      {total > categorized && <span className="findings-total">{count(total)}</span>}
      {severityOrder.filter((severity) => counts[severity] > 0).map((severity) => (
        <span key={severity} className={`findings-sev sev-${severity}`}>{count(counts[severity])} <em>{severity}</em></span>
      ))}
    </span>
  );
}

/** Human labels for discovery's skip reasons (core.SkipCounts) — why files the
 * walk saw did not become scan inputs. */
const SKIP_LABELS: Record<string, string> = {
  symlink: 'symlinks',
  excluded_default: 'by default rules',
  excluded_user: 'by your exclusions',
  outside_root: 'outside the workspace root',
  generated_content: 'as generated artifacts',
};

function skipCoverageSummary(skip?: Record<string, number>): string {
  if (!skip) return '';
  return Object.entries(skip)
    .filter(([, n]) => n > 0)
    .map(([reason, n]) => `${n} ${SKIP_LABELS[reason] ?? reason.replaceAll('_', ' ')}`)
    .join(', ');
}

/** One visible control per row ("Open report", the forward action); everything
 *  else — compare and the exports — lives in this overflow menu. */
function scanRowMenuItems(scan: Scan, compareBaseId?: string, onComparePick?: (scan: Scan) => void): RowMenuItem[] {
  const items: RowMenuItem[] = [];
  if (onComparePick) {
    if (!compareBaseId) {
      if (isComparableScan(scan)) items.push({ label: 'Compare with…', onSelect: () => onComparePick(scan) });
    } else if (scan.id !== compareBaseId && isComparableScan(scan)) {
      items.push({ label: 'Compare with this', onSelect: () => onComparePick(scan) });
    }
  }
  if (hasMarkdownExport(scan)) {
    items.push(
      { label: 'Export Markdown', onSelect: () => triggerDownload(api.markdownUrl(scan.id)) },
      { label: 'Export JSON', onSelect: () => triggerDownload(api.exportUrl(scan.id, 'json')) },
      { label: 'Export SARIF', onSelect: () => triggerDownload(api.exportUrl(scan.id, 'sarif')) },
      { label: 'Export HTML', onSelect: () => triggerDownload(api.exportUrl(scan.id, 'html')) },
    );
  }
  return items;
}

export function HistoryTable({ scans, go, paging, serverFiltered, dateFrom, dateTo, onClearDates, unfilteredTotal, compareBaseId, onComparePick }: { scans: Scan[]; go: (r: Route) => void; paging?: HistoryPaging; /** When true, rows are already date-filtered by the server; skip client re-filtering. */ serverFiltered?: boolean; dateFrom?: string; dateTo?: string; /** Recovery action rendered inside the filtered empty state. */ onClearDates?: () => void; /** Scan count with no date filter applied — tells "no scans at all" apart from "the filter excluded everything" when the server does the filtering. */ unfilteredTotal?: number; compareBaseId?: string; onComparePick?: (scan: Scan) => void }) {
  const [clientPage, setClientPage] = useState(0);
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(new Set());
  const toggleExpanded = (id: string) => setExpanded((current) => { const next = new Set(current); if (next.has(id)) next.delete(id); else next.add(id); return next; });
  const tableWrapRef = useRef<HTMLDivElement>(null);
  const [scrollCue, setScrollCue] = useState(false);
  // Right-edge scroll cue: at narrow widths most columns hide behind the
  // horizontal scroll with no other hint. The fade drops away once the table
  // fits or the user has scrolled to the end.
  useEffect(() => {
    const el = tableWrapRef.current;
    if (!el) return;
    const update = () => setScrollCue(el.scrollWidth > el.clientWidth + 1 && el.scrollLeft < el.scrollWidth - el.clientWidth - 1);
    update();
    el.addEventListener('scroll', update, { passive: true });
    window.addEventListener('resize', update);
    return () => { el.removeEventListener('scroll', update); window.removeEventListener('resize', update); };
  }, [scans]);
  const serverMode = !!paging;
  const pageSize = serverMode ? paging!.pageSize : historyPageSize;
  const pageCount = serverMode ? Math.max(1, Math.ceil((paging!.total || scans.length) / paging!.pageSize)) : Math.max(1, Math.ceil(scans.length / historyPageSize));
  const currentPage = serverMode ? Math.min(paging!.page, pageCount) : Math.min(clientPage, pageCount - 1);
  const first = serverMode ? (paging!.page - 1) * paging!.pageSize : currentPage * historyPageSize;
  const dateFiltered = serverFiltered ? scans : scans.filter((s) => scanMatchesDateRange(s, dateFrom, dateTo));
  const visibleScans = serverMode ? dateFiltered : dateFiltered.slice(first, first + historyPageSize);
  const windowTotal = paging ? paging.total : scans.length;
  const shownFrom = windowTotal ? first + 1 : 0;
  const shownTo = Math.min(first + pageSize, windowTotal);

  // Rows whose relative labels collide on this page ("21 minutes ago" on every
  // row of a CI burst) earn the clock stamp even though they are recent — the
  // whole point of the Date column is telling same-day scans apart.
  const relativeLabelCounts = new Map<string, number>();
  for (const scan of visibleScans) {
    const label = relativeTime(scan.finished_at ?? scan.started_at ?? '');
    relativeLabelCounts.set(label, (relativeLabelCounts.get(label) ?? 0) + 1);
  }
  // Band counts are exact only when the whole list fits on one page. Paged,
  // the same band continues onto other pages and the page-local slice count
  // ("Today (6)" repeated on all four pages) reads as the band's real total.
  const bandCountsExact = pageCount <= 1;

  const newestScanId = scans[0]?.id;
  useEffect(() => { if (!serverMode && newestScanId !== undefined) setClientPage(0); }, [newestScanId, serverMode]);

  // Active date filters that match nothing earn an empty state, not a bare
  // table with "Showing 0–0 of 0". This must be checked BEFORE the no-scans-at-all
  // state: server filtering reports total 0 for both, and the filter exclusion
  // case used to fall into "No scans yet — analyze this workspace" while the
  // toolbar beside it counted two dozen existing scans. The one exception: the
  // workspace genuinely has zero scans (the unfiltered total says so), where the
  // first-run message is the truthful one even with a filter typed in.
  // (A transient over-range server page — empty slice but total > 0 with no
  // filters — keeps the pagination below; the page resets itself to 1.)
  const filterActive = !!(dateFrom || dateTo);
  const filterExcludedAll = filterActive && (serverFiltered ? windowTotal === 0 && unfilteredTotal !== 0 : scans.length > 0 && dateFiltered.length === 0);
  if (filterExcludedAll) return <Empty title="No scans match these dates" icon={<span style={{ display: 'grid', placeItems: 'center', width: 48, height: 48, color: 'var(--color-ink-faint)' }}><ScanIcon /></span>} action={onClearDates ? <button type="button" className="button secondary" onClick={onClearDates}>Clear dates</button> : undefined}>Try widening the range or clearing the date filters.</Empty>;
  if (!scans.length && !windowTotal) return <Empty title="No scans yet" icon={<span style={{ display: 'grid', placeItems: 'center', width: 48, height: 48, color: 'var(--color-ink-faint)' }}><ScanIcon /></span>}>Analyze this workspace to create the first report.</Empty>;

  return <><div style={{ position: 'relative' }}><DataTableShell ref={tableWrapRef} label="Scan history table" className="history-table-wrap history-timeline overflow-x-auto overscroll-x-contain rounded-[var(--radius-card)] border border-[var(--color-rule-faint)] bg-[var(--color-surface)] shadow-[var(--shadow-card)]"><table className="table-dense rtable"><caption className="sr-only">Scan history for this workspace</caption><thead className="sticky top-0 z-[1] bg-[var(--color-surface-muted)]"><tr><th scope="col">Date</th><th scope="col">Status</th><th scope="col">Findings</th><th scope="col">Duration</th><th scope="col"><span className="sr-only">Actions</span></th></tr></thead><tbody>{historyDateBands(visibleScans).map(({ band, scans: banded }) => <Fragment key={band}><tr className="history-band-row"><th className="history-band" colSpan={5} scope="colgroup" data-count={bandCountsExact ? String(banded.length) : undefined} data-date={band}>{band}</th></tr>{banded.map((scan) => {
    const stateDisplay = scanStateDisplay(scan.state);
    const tone = scan.id === scans[0].id ? scan.state === 'failed' ? 'row-danger' : scan.state === 'completed_with_warnings' ? 'row-warning' : '' : '';
    const isOpen = expanded.has(scan.id);
    const runs = scan.analyzer_runs ?? [];
    const stampValue = scan.finished_at ?? scan.started_at ?? '';
    const stampTime = new Date(stampValue).getTime();
    // Recent scans read "2 hours ago · Sep 15, 14:05"; older ones fall back to
    // the absolute short date that relativeTime already produces by itself.
    const when = historyWhenLabel(stampValue, stampTime, (relativeLabelCounts.get(relativeTime(stampValue)) ?? 0) > 1);
    const menuItems = scanRowMenuItems(scan, compareBaseId, onComparePick);
    return <Fragment key={scan.id}><tr className={[tone, isOpen ? 'is-expanded' : ''].filter(Boolean).join(' ') || undefined}><td title={preciseDate(stampValue)}><span className="history-date"><button type="button" className="history-disclose" aria-expanded={isOpen} aria-controls={`history-detail-${scan.id}`} aria-label={`${isOpen ? 'Hide' : 'Show'} details for the scan from ${relativeTime(stampValue)}`} onClick={() => toggleExpanded(scan.id)}><span className="disclose-arrow" aria-hidden="true">▸</span></button><span className="history-when"><span className="history-relative">{when.relative}</span>{when.absolute && <><span className="history-abs-sep" aria-hidden="true">·</span><span className="history-abs">{when.absolute}</span></>}</span></span></td><td data-label="Status"><div className="history-status"><Badge variant={stateDisplay.variant} className="whitespace-nowrap">{stateDisplay.label}</Badge>{scan.profile && <span className="badge profile-badge">{scan.profile}</span>}</div></td><td data-label="Findings"><FindingsCell scan={scan} /></td><td data-label="Duration">{compactDuration(scan.duration_ms)}</td><td className="rtable-actions"><div className="table-actions history-actions"><button type="button" className="text-button" onClick={() => go({ page: 'scan', id: scan.id })}>Open report</button>{compareBaseId === scan.id && <span className="compare-base-tag">Base scan</span>}<RowMenu label={`Actions for scan ${scan.id}`} items={menuItems} /></div></td></tr>{isOpen && <tr className="history-detail-row rtable-sub"><td colSpan={5}><div className="history-detail" id={`history-detail-${scan.id}`}><dl className="history-detail-meta"><div><dt>Started</dt><dd>{preciseDate(scan.started_at)}</dd></div><div><dt>Finished</dt><dd>{preciseDate(scan.finished_at)}</dd></div>{scan.profile && <div><dt>Profile</dt><dd>{scan.profile}</dd></div>}</dl>{scan.snapshot && <p className="history-coverage">Selected {scan.snapshot.selected_file_count ?? 0} of {scan.snapshot.candidate_file_count ?? 0} candidate files{skipCoverageSummary(scan.snapshot.skip_counts) && <>, skipped {skipCoverageSummary(scan.snapshot.skip_counts)}</>}{(scan.snapshot.exclusions?.length ?? 0) > 0 && <> · {scan.snapshot.exclusions!.length} exclusion{scan.snapshot.exclusions!.length === 1 ? '' : 's'} in effect</>}</p>}{scan.error_summary && <div className="inline-warning">{scan.state === 'failed' || scan.state === 'interrupted' ? 'Failure reason' : 'Warning'}: {scan.error_summary}</div>}{!scan.error_summary && scan.state === 'failed' && <div className="inline-warning">Failure reason: not recorded — the scan did not finish, but no error detail was stored with it.</div>}{runs.length > 0 && <ul className="history-analyzers">{runs.map((run) => <li key={run.analyzer_id}><span>{analyzerName(run.analyzer_id)}</span><span className={`state ${run.status}`}>{run.status.replaceAll('_', ' ')}</span></li>)}</ul>}</div></td></tr>}</Fragment>;
  })}</Fragment>)}</tbody></table></DataTableShell>{scrollCue && <div aria-hidden="true" style={{ position: 'absolute', top: 0, right: 0, bottom: 0, width: '2.25rem', pointerEvents: 'none', borderRadius: '0 var(--radius-card) var(--radius-card) 0', background: 'linear-gradient(to right, transparent, var(--color-surface))' }} />}</div><ListFooter variant="toolbar" className="history-pagination" liveRange={!paging} rangeClassName={!paging ? 'history-pagination-count tabular-nums' : undefined} rangeText={!paging ? <>Showing <strong>{shownFrom} to {shownTo}</strong> of <strong>{windowTotal}</strong> scans</> : undefined} pagination={{ 'aria-label': 'Scan history pagination', hasPrevious: serverMode ? paging!.page > 1 : currentPage > 0, hasNext: serverMode ? !!paging!.hasNext : currentPage < pageCount - 1, onPrevious: () => serverMode ? paging!.onPage(paging!.page - 1) : setClientPage(currentPage - 1), onNext: () => serverMode ? paging!.onPage(paging!.page + 1) : setClientPage(currentPage + 1), currentPage: serverMode ? paging!.page : currentPage + 1, pageCount, variant: 'outline' }} /></>;
}

/** Score trend at a glance: completed scans only (failed runs are not a score of 0). */
function HistoryTiles({ workspaceId, total }: { workspaceId: string; total?: number }) {
  const trends = useLoad((signal) => api.trends(workspaceId, undefined, { signal }), [workspaceId]);
  const points = (trends.data ?? []).filter((point) => typeof point.score === 'number');
  // While the trend request is in flight the tiles paint as placeholders so the
  // toolbar and table below them do not jump when the real values land; a
  // workspace with no completed scans at all still hides the row.
  if (points.length === 0) {
    if (!trends.loading || trends.data) return null;
    return (
      <div className="stat-tiles history-tiles" aria-busy="true">
        <StatTile icon={Gauge} value="—" label="Latest grade" />
        <StatTile icon={Activity} value="—" label="Completed scans" />
        <StatTile icon={HistoryIcon} value="—" label="All runs" />
      </div>
    );
  }
  const latest = points[points.length - 1]!;
  const scores = points.map((point) => Math.round(point.score ?? 0));
  const tone = latest.grade === 'A' ? 'ok' : latest.grade === 'B' ? 'warn' : 'danger';
  return (
    <div className="stat-tiles history-tiles">
      <StatTile icon={Gauge} tone={tone} value={`${latest.grade ?? '—'} · ${scores[scores.length - 1]}`} label="Latest grade" />
      <StatTile icon={Activity} value={points.length} label="Completed scans" extra={scores.length > 1 ? <Sparkline values={scores} label={`Risk score trend: ${scores.join(', ')}`} /> : undefined} />
      {/* Always three tiles: the scan count arriving late used to pop a third
          card into the row and shift the toolbar under the user's cursor. */}
      <StatTile icon={HistoryIcon} value={typeof total === 'number' ? total : '—'} label="All runs" />
    </div>
  );
}
