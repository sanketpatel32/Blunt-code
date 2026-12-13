import { Sparkline } from '../components/viz/Sparkline';
import { useCallback, useEffect, useState } from 'react';
import { Plus } from 'lucide-react';
import { ApiError, api } from '../api';
import type { Scan, Workspace } from '../types';
import { href, type Route } from '../lib/router';
import { navigateFromLink } from '../lib/navigation';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { count, date, languageColor, languageNames, relativeTime, scanStateDisplay } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { useDebouncedValue } from '../hooks/useDebouncedValue';
import { Empty, ErrorPanel } from '../components/ui';
import { Button } from '../components/ui/button';
import { Input } from '../components/ui/input';
import { FolderIcon } from '../components/icons';
import { SkeletonTable } from '../components/skeletons';
import { ConfirmationDialog } from '../components/dialogs';
import { ScanReviewDialog } from '../components/ScanReviewDialog';
import { WorkspaceTemplates } from '../components/WorkspaceTemplates';
import { RowMenu, type RowMenuItem } from '../components/RowMenu';
import { PageHeader } from '../components/PageHeader';
import { riskGrade, riskScore, severityCountsOf } from '../lib/risk';
import { GradeTile } from '../components/GradeTile';
import { DataTableShell } from '../components/DataTableShell';
import { FilterBar } from '../components/FilterBar';
import { ListFooter } from '../components/ListFooter';
import { RootMissingBadge, rootProblemDescription } from '../components/RootMissingBadge';

const WS_PAGE_SIZE = 25;

export function WorkspacesPage({ go, onAdd, notify }: { go: (r: Route) => void; onAdd: () => void; notify: (n: Notice) => void }) {
  const [sort, setSort] = useState<WorkspaceSort>(()=>{ const sp=new URLSearchParams(window.location.search); const k=sp.get('sort') as WorkspaceSortKey; const d=sp.get('order'); if(k && ['name','last_scan','findings'].includes(k)) return { key:k, dir: d==='asc'||d==='desc'?d:'desc' }; return { key: 'last_scan', dir: 'desc' }; });
  const [tagQuery, setTagQuery] = useState(()=> new URLSearchParams(window.location.search).get('q') ?? '');
  const [search, setSearch] = useState(()=> new URLSearchParams(window.location.search).get('search') ?? '');
  const [page, setPage] = useState(() => {
    const p = Number(new URLSearchParams(window.location.search).get('page'));
    return Number.isInteger(p) && p > 0 ? p : 1;
  });
  const debouncedSearch = useDebouncedValue(search, search ? 300 : 0);
  const debouncedTagQuery = useDebouncedValue(tagQuery, tagQuery ? TAG_FILTER_DEBOUNCE_MS : 0);

  const loadWorkspaces = useCallback(
    (signal: AbortSignal) =>
      api.workspacesPage({
        page,
        page_size: WS_PAGE_SIZE,
        sort: sort.key,
        order: sort.dir,
        search: debouncedSearch || undefined,
        tag: debouncedTagQuery || undefined,
      }, { signal }),
    [page, sort.key, sort.dir, debouncedSearch, debouncedTagQuery]
  );
  const state = useLoad(loadWorkspaces, [loadWorkspaces]);
  // Overflow actions live at page level so at most one confirm dialog exists at a time.
  const [pendingScan, setPendingScan] = useState<{ workspace: Workspace; profile: string } | null>(null);
  const [scanning, setScanning] = useState(false);
  const [removeTarget, setRemoveTarget] = useState<Workspace | null>(null);
  const [removing, setRemoving] = useState(false);
  // URL sync
  useEffect(()=>{ const sp=new URLSearchParams(); if(debouncedTagQuery) sp.set('q',debouncedTagQuery); if(debouncedSearch) sp.set('search',debouncedSearch); if(sort.key!=='last_scan'||sort.dir!=='desc'){ sp.set('sort',sort.key); sp.set('order',sort.dir); } if(page>1) sp.set('page',String(page)); const qs=sp.toString(); const cur=window.location.search.replace(/^\?/,''); if(qs===cur) return; const nxt=qs? `${window.location.pathname}?${qs}${window.location.hash}` : `${window.location.pathname}${window.location.hash}`; window.history.replaceState(null,'',nxt); },[debouncedTagQuery, debouncedSearch, sort, page]);
  useEffect(()=>{ const onPop=()=>{ const sp=new URLSearchParams(window.location.search); setTagQuery(sp.get('q')??''); setSearch(sp.get('search')??''); const pg = Number(sp.get('page')); setPage(Number.isInteger(pg) && pg >= 1 ? pg : 1); const k=sp.get('sort') as WorkspaceSortKey; const d=sp.get('order'); if(k && ['name','last_scan','findings'].includes(k)) setSort({ key:k, dir: d==='asc'||d==='desc'?d:'desc' }); }; window.addEventListener('popstate',onPop); return()=>window.removeEventListener('popstate',onPop); },[]);
  useEffect(() => { setPage(1); }, [debouncedSearch, debouncedTagQuery, sort.key, sort.dir]);

  const list = state.data;
  const workspaces = list?.items ?? [];
  const total = list?.total ?? 0;
  const pageSize = list?.page_size ?? WS_PAGE_SIZE;
  const pageCount = Math.max(1, Math.ceil(total / pageSize));
  const hasNextPage = list?.has_next === true;
  useEffect(() => {
    if (!list || total === 0) return;
    if (page > pageCount) setPage(pageCount);
  }, [list, total, page, pageCount]);
  const tagNeedle = debouncedTagQuery.trim().toLowerCase();
  const hasFilter = !!(debouncedTagQuery || debouncedSearch);
  const rangeStart = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const rangeEnd = Math.min(page * pageSize, total);
  const countLine = total === 0 ? '0 workspaces' : pageCount > 1
    ? `${rangeStart}–${rangeEnd} of ${total} workspaces`
    : `${total} ${total === 1 ? 'workspace' : 'workspaces'}`;

  function openScan(workspace: Workspace, profile: string) { setPendingScan({ workspace, profile }); }

  async function runPendingScan(opts: { incremental: boolean }) {
    if (!pendingScan || scanning) return;
    setScanning(true);
    try {
      const active = await api.startScan(pendingScan.workspace.id, pendingScan.profile, undefined, opts);
      notify({ kind: 'info', text: `${pendingScan.profile.charAt(0).toUpperCase()}${pendingScan.profile.slice(1)} scan initiated.` });
      setPendingScan(null);
      go({ page: 'scan', id: active.id });
    } catch (e) {
      setPendingScan(null);
      // A scan already running for this workspace is not an error to fight —
      // the 409 carries the active scan id, so offer to open it instead of
      // leaving the user with a bare toast.
      if (e instanceof ApiError && e.code === 'SCAN_ALREADY_ACTIVE' && typeof e.details?.scan_id === 'string') {
        const activeId = e.details.scan_id as string;
        notify({ kind: 'info', text: 'A scan is already running for this workspace.', action: { label: 'View scan', onClick: () => go({ page: 'scan', id: activeId }) } });
      } else {
        notify({ kind: 'error', text: message(e) });
      }
    } finally {
      setScanning(false);
    }
  }

  async function removeWorkspace() {
    if (!removeTarget || removing) return;
    setRemoving(true);
    try {
      await api.deleteWorkspace(removeTarget.id);
      notify({ kind: 'info', text: 'Workspace removed from Blunt Code.' });
      setRemoveTarget(null);
      state.reload();
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setRemoving(false);
    }
  }

  const addPrimary = <Button size="sm" onClick={onAdd}><Plus aria-hidden="true" />Add workspace</Button>;

  const onSortHeader = (key: WorkspaceSortKey) => setSort((current) => (current.key === key ? { key, dir: current.dir === 'asc' ? 'desc' : 'asc' } : { key, dir: firstClickDir[key] }));

  return (
    <div className="page page-workspaces">
      <PageHeader
        title="Workspaces"
        meta={total > 0 ? 'Open a project to run a local check or review its findings.' : undefined}
        actions={total > 0 ? addPrimary : undefined}
      />
      {state.loading ? <SkeletonTable rows={8} cols={6} /> : state.error ? <ErrorPanel error={state.error} retry={state.reload} /> : !total && !hasFilter ? (
        <><Empty title="No workspaces yet" icon={<FolderIcon />} action={addPrimary}>Add a project folder to scan it for security findings. Scan history stays on this computer.</Empty><WorkspaceTemplates onUseTemplate={onAdd} /></>
      ) : (
        <>
          <FilterBar
            className="ws-toolbar"
            meta={<span className="ws-count">{countLine}</span>}
            onClear={hasFilter ? () => { setTagQuery(''); setSearch(''); } : undefined}
            filters={(
              <>
                <Input type="search" aria-label="Search workspaces" placeholder="Search workspaces…" value={search} onChange={(event) => setSearch(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape') setSearch(''); }} className="ws-filter-search w-44 sm:w-56" />
                <Input type="search" aria-label="Filter by tag" placeholder="Filter by tag…" value={tagQuery} onChange={(event) => setTagQuery(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape') setTagQuery(''); }} className="ws-filter-tag w-36 sm:w-44" />
              </>
            )}
          />
          {workspaces.length ? (
            <>
            <DataTableShell label="Workspaces table" className="ws-table-wrap" stickyFirstColumn>
              <table className="table-dense ws-table rtable">
                <caption className="sr-only">Registered workspaces with languages, risk grade, findings, and last scan</caption>
                <thead>
                  <tr>
                    <SortHeader label="Workspace" sortKey="name" sort={sort} onSort={onSortHeader} />
                    <th scope="col">Languages</th>
                    <th scope="col">Risk</th>
                    <SortHeader label="Findings" sortKey="findings" sort={sort} onSort={onSortHeader} />
                    <SortHeader label="Last scan" sortKey="last_scan" sort={sort} onSort={onSortHeader} />
                    <th scope="col"><span className="sr-only">Actions</span></th>
                  </tr>
                </thead>
                <tbody>
                  {workspaces.map((workspace) => <WorkspaceRow key={workspace.id} workspace={workspace} go={go} onScan={openScan} onRemove={setRemoveTarget} />)}
                </tbody>
              </table>
            </DataTableShell>
            {pageCount > 1 && (
              <ListFooter
                variant="toolbar"
                className="ws-toolbar"
                rangeText={<span className="text-sm text-[var(--color-ink-muted)]">Page {page} of {pageCount}</span>}
                pagination={{
                  'aria-label': 'Workspaces pagination',
                  hasPrevious: page > 1,
                  hasNext: hasNextPage,
                  onPrevious: () => setPage((p) => Math.max(1, p - 1)),
                  onNext: () => setPage((p) => p + 1),
                  variant: 'outline',
                }}
              />
            )}
            </>
          ) : debouncedSearch ? <Empty title={`No workspaces match “${debouncedSearch}”`} icon={<FolderIcon />} action={<Button variant="outline" size="sm" onClick={() => setSearch('')}>Clear search</Button>}>No workspace name or path contains “{debouncedSearch}”.</Empty> : <Empty title="No workspaces match this tag" icon={<FolderIcon />}>No workspace tags contain “{tagNeedle}”. Clear the filter to see every project.</Empty>}
        </>
      )}
      {pendingScan && <ScanReviewDialog workspaceId={pendingScan.workspace.id} workspaceName={pendingScan.workspace.name} profile={pendingScan.profile} confirmLabel={`Run ${pendingScan.profile} scan`} busy={scanning} onCancel={() => setPendingScan(null)} onConfirm={runPendingScan} />}
      {removeTarget && <ConfirmationDialog title="Remove this workspace?" description="This removes the saved workspace, file rules, and local scan history from Blunt Code. Your project files will not be changed." confirmLabel="Remove workspace" busy={removing} onCancel={() => {
        const id = removeTarget.id;
        setRemoveTarget(null);
        // Radix has already dropped the menu item's focus by the time this
        // dialog mounts, so the generic hook can only remember <body>. Return
        // keyboard users to the row overflow trigger that opened the dialog.
        window.setTimeout(() => {
          document.querySelector<HTMLElement>(`[data-workspace-actions="${id}"] button[aria-label^="Actions for"]`)?.focus();
        }, 0);
      }} onConfirm={removeWorkspace} />}
    </div>
  );
}

/** Typing waits for a pause before re-filtering so long tags never flicker per keystroke; short enough to feel instant. */
const TAG_FILTER_DEBOUNCE_MS = 200;

/** Client-side tag search: a workspace matches when ANY of its tags contains the query substring (case-insensitive); an empty query passes everything through. */
export function filterWorkspacesByTag(workspaces: Workspace[], query: string): Workspace[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return workspaces;
  return workspaces.filter((workspace) => (workspace.tags ?? []).some((tag) => tag.toLowerCase().includes(needle)));
}

export type WorkspaceSortKey = 'name' | 'last_scan' | 'findings';
export interface WorkspaceSort { key: WorkspaceSortKey; dir: 'asc' | 'desc'; }
// Dates and counts read best newest/largest-first, names alphabetically.
const firstClickDir: Record<WorkspaceSortKey, 'asc' | 'desc'> = { name: 'asc', last_scan: 'desc', findings: 'desc' };

function lastScanTime(workspace: Workspace): number | null {
  const time = new Date(workspace.last_scan_at ?? workspace.latest_scan?.finished_at ?? workspace.latest_scan?.started_at ?? '').getTime();
  return Number.isNaN(time) ? null : time;
}

/** Client-side ordering behind the sortable column headers; workspaces without any scan timestamp always sink to the end. */
export function sortWorkspaces(workspaces: Workspace[], key: WorkspaceSortKey, dir: 'asc' | 'desc'): Workspace[] {
  return [...workspaces].sort((a, b) => {
    if (key === 'name') { const order = a.name.localeCompare(b.name, undefined, { sensitivity: 'base' }); return dir === 'asc' ? order : -order; }
    if (key === 'findings') { const delta = (a.latest_scan?.total_findings ?? 0) - (b.latest_scan?.total_findings ?? 0); return dir === 'asc' ? delta : -delta; }
    const at = lastScanTime(a);
    const bt = lastScanTime(b);
    if (at === null || bt === null) return at === null && bt === null ? 0 : at === null ? 1 : -1;
    return dir === 'asc' ? at - bt : bt - at;
  });
}

/** Sortable table header button carrying the shared .th-sort treatment plus aria-sort for assistive tech. */
function SortHeader({ label, sortKey, sort, onSort }: { label: string; sortKey: WorkspaceSortKey; sort: WorkspaceSort; onSort: (key: WorkspaceSortKey) => void }) {
  const active = sort.key === sortKey;
  return (
    <th scope="col" aria-sort={active ? (sort.dir === 'asc' ? 'ascending' : 'descending') : undefined}>
      <button type="button" className={`th-sort${active ? ' active' : ''}`} aria-pressed={active} onClick={() => onSort(sortKey)}>
        {label}
        <span className="sort-arrow" aria-hidden="true">{active ? (sort.dir === 'asc' ? '▲' : '▼') : ''}</span>
        {active && <span className="sr-only"> (sorted {sort.dir === 'asc' ? 'ascending' : 'descending'})</span>}
      </button>
    </th>
  );
}

/** Max compact tags shown in the name cell; the rest collapse into a +N chip that titles the hidden ones. */
const MAX_ROW_TAGS = 2;
/** Language dots per the design contract: max three, remainder as a +N tag. */
const MAX_LANG_DOTS = 3;

/** Languages column: up to three color dots (lib/format languageColor) plus a "+N" tag; the full list lives in the tooltip and for screen readers. */
function LanguagesCell({ languages }: { languages?: string[] }) {
  const langs = languages ?? [];
  if (!langs.length) return <td data-label="Languages" className="ws-cell-langs"><span className="ws-none">Not detected</span></td>;
  const shown = langs.slice(0, MAX_LANG_DOTS);
  const extra = langs.length - shown.length;
  const names = langs.map((language) => languageNames[language] ?? language).join(', ');
  return (
    <td data-label="Languages" className="ws-cell-langs">
      <span className="ws-langs" title={names}>
        {shown.map((language) => <i key={language} aria-hidden="true" className="ws-lang" style={{ background: languageColor(language) }} />)}
        {extra > 0 && <span className="tag">+{extra}</span>}
        <span>{shown.map((language) => languageNames[language] ?? language).join(', ')}</span>
        <span className="sr-only">{names}</span>
      </span>
    </td>
  );
}

/** The finished scan the Findings column grades on: the latest when it actually
 *  finished, else the newest completed one — a cancelled or in-flight latest
 *  must not blank out (or half-report) a good prior result. */
function gradedScan(workspace: Workspace): Scan | undefined {
  const latest = workspace.latest_scan;
  if (latest && (latest.state === 'completed' || latest.state === 'completed_with_warnings')) return latest;
  return workspace.last_completed_scan;
}

/** Map a scanStateDisplay variant onto the shared .state pill classes ('outline' stays on the neutral base). */
const statePillClass: Record<string, string> = { success: 'success', warning: 'warning', danger: 'failed', accent: 'running' };

/** Findings column: the total with colored per-severity counts (severity tokens); zero buckets omitted.
 *  When no scan has finished yet, an in-flight or otherwise unfinished latest scan reports its state
 *  instead of a mute "—" so a running (or hostile-state) scan never reads as "no data". */
function FindingsCell({ workspace }: { workspace: Workspace }) {
  const scan = gradedScan(workspace);
  if (!scan) {
    const latest = workspace.latest_scan;
    if (!latest) return <td data-label="Findings" className="ws-cell-findings"><span className="ws-none">none</span></td>;
    const display = scanStateDisplay(latest.state);
    return <td data-label="Findings" className="ws-cell-findings"><span className={`ws-state state ${statePillClass[display.variant] ?? ''}`} title="This scan has not finished; findings appear once it does">{display.label}</span></td>;
  }
  const finishedTime = new Date(scan.finished_at ?? '').getTime();
  const title = !Number.isNaN(finishedTime) ? `Latest finished scan · ${date(scan.finished_at)}` : undefined;
  const critical = scan.critical_count ?? 0;
  const high = scan.high_count ?? 0;
  const medium = scan.medium_count ?? 0;
  const low = scan.low_count ?? 0;
  const info = scan.info_count ?? 0;
  const total = scan.total_findings;
  if (total == null) return <td data-label="Findings" className="ws-cell-findings"><span className="ws-none" title={title}>none</span></td>;
  if (!total) return <td data-label="Findings" className="ws-cell-findings"><span className="ws-findings-zero tabular-nums" title={title}>0</span></td>;
  const categorized = critical + high + medium + low + info;
  const severities = ([['critical', critical], ['high', high], ['medium', medium], ['low', low], ['info', info]] as const).filter(([, n]) => n > 0);
  return (
    <td data-label="Findings" className="ws-cell-findings">
      <span className="ws-findings tabular-nums" title={title}>
        {/* The total only leads when the colored buckets do not already sum to it. */}
        {total > categorized && <span className="ws-findings-total">{count(total)}</span>}
        {severities.map(([severity, n]) => <span key={severity} className={`ws-sev ws-sev-${severity}`}>{count(n)} <em>{severity}</em></span>)}
      </span>
      {workspace.trend && workspace.trend.length >= 2 && <Sparkline className="ws-spark" values={workspace.trend} width={64} height={18} label={`Findings over the last ${workspace.trend.length} completed scans: ${workspace.trend.join(', ')}`} />}
    </td>
  );
}

/** Last scan column: relative time with the absolute stamp in the tooltip; a failed scan keeps its danger signal. */
function LastScanCell({ workspace }: { workspace: Workspace }) {
  const value = workspace.last_scan_at ?? workspace.latest_scan?.finished_at ?? workspace.latest_scan?.started_at ?? null;
  const time = value ? new Date(value).getTime() : NaN;
  if (!value || Number.isNaN(time)) return <td data-label="Last scan" className="ws-cell-scan"><span className="ws-none">Never</span></td>;
  const failed = workspace.latest_scan?.state === 'failed';
  return <td data-label="Last scan" className="ws-cell-scan"><span className={`ws-scan tabular-nums${failed ? ' ws-scan-failed' : ''}`} title={failed ? `Last scan failed · ${date(value)}` : date(value)}>{relativeTime(value)}</span></td>;
}

/** One table row = one workspace. The row itself opens the detail view (click or
 *  Enter on the focused row); its ONE visible control is the default-profile Scan
 *  button — everything else, including Remove (danger, last), lives in the RowMenu. */
function WorkspaceRow({ workspace, go, onScan, onRemove }: { workspace: Workspace; go: (r: Route) => void; onScan: (workspace: Workspace, profile: string) => void; onRemove: (workspace: Workspace) => void }) {
  const open = () => go({ page: 'workspace', id: workspace.id });
  // A missing folder has no files to browse or scan; history and Remove stay reachable.
  const missing = workspace.root_missing === true;
  const menuItems: RowMenuItem[] = [
    { label: 'Open details', onSelect: open },
    { label: 'View files', disabled: missing, onSelect: () => go({ page: 'files', id: workspace.id }) },
    { label: 'Scan history', onSelect: () => go({ page: 'history', id: workspace.id }) },
    { label: 'Quick scan', disabled: missing, onSelect: () => onScan(workspace, 'quick') },
    { label: 'Deep scan', disabled: missing, onSelect: () => onScan(workspace, 'deep') },
    // Destructive action last, in the danger tone, behind its own confirmation dialog.
    { label: 'Remove workspace…', tone: 'danger', onSelect: () => onRemove(workspace) },
  ];
  const tags = workspace.tags ?? [];
  const visibleTags = tags.slice(0, MAX_ROW_TAGS);
  const hiddenTags = tags.slice(MAX_ROW_TAGS);
  // No endpoint populates Workspace.risk yet — grade the same scan the Findings
  // column reports on, through the same lib/risk math the Risk board uses, so a
  // grade here can never disagree with the one on Home.
  const graded = gradedScan(workspace);
  const score = graded && graded.profile !== 'local' ? riskScore(severityCountsOf(graded)) : null;
  const grade = score == null ? null : riskGrade(score);
  return (
    <tr className={missing ? 'ws-row-missing' : undefined}>
      <td className="ws-cell-name">
        <a className="ws-name ws-name-link" href={href({ page: 'workspace', id: workspace.id })} aria-label={`Open ${workspace.name || workspace.root_path || 'workspace'}${missing ? ' (folder missing)' : ''}`} onClick={(event) => navigateFromLink(event, open)}>{workspace.name || 'Untitled workspace'}</a>
        <span className="ws-sub">
          <RootMissingBadge workspace={workspace} className="ws-missing" />
          {workspace.root_path && <span className="ws-path" title={workspace.root_path}>{workspace.root_path}</span>}
          {visibleTags.length > 0 && (
            <span className="ws-tags">
              {visibleTags.map((tag) => <span key={tag} className="tag">{tag}</span>)}
              {hiddenTags.length > 0 && <span className="tag" title={hiddenTags.join(', ')}>+{hiddenTags.length}</span>}
            </span>
          )}
        </span>
      </td>
      <LanguagesCell languages={workspace.languages} />
      {/* "Never scanned" is only true when no scan exists at all — a failed
          latest scan still ran, so it grades as a dash, not a contradiction. */}
      <td data-label="Risk" className="ws-cell-risk">{graded?.profile === 'local' ? <span className="ws-none">Local only</span> : grade ? <span className="ws-risk" title={`Weighted risk score ${score} from the latest finished scan`}><GradeTile grade={grade} size="sm" announce /></span> : workspace.latest_scan ? <span className="ws-none" title="The latest scan did not finish, so there is no grade yet">—</span> : <span className="ws-none">Never scanned</span>}</td>
      <FindingsCell workspace={workspace} />
      <LastScanCell workspace={workspace} />
      {/* Buttons inside must not double-fire the row's open-on-click. */}
      <td className="ws-cell-actions" data-workspace-actions={workspace.id} onClick={(event) => event.stopPropagation()}>
        <div className="table-actions ws-actions">
          <Button className="row-action" variant="secondary" size="sm" disabled={missing} title={missing ? rootProblemDescription(workspace) : `Run ${workspace.default_profile ?? 'standard'} scan`} onClick={(event) => { event.stopPropagation(); onScan(workspace, workspace.default_profile ?? 'standard'); }}>Scan</Button>
          <RowMenu items={menuItems} label={`Actions for ${workspace.name || 'workspace'}`} />
        </div>
      </td>
    </tr>
  );
}

