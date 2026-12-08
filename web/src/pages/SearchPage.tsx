import { Fragment, useEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type ReactNode } from 'react';
import { api } from '../api';
import type { SearchedFinding, SearchFindingsPage, Severity, Workspace } from '../types';
import { SEVERITY_COLOR } from '../lib/chartData';
import type { Route } from '../lib/router';
import { analyzerName, findingLocation, friendlyFindingTitle } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { useDebouncedValue } from '../hooks/useDebouncedValue';
import { useDialogA11y } from '../hooks/useDialogA11y';
import { Empty, ErrorPanel } from '../components/ui';
import { MagnifierIcon } from '../components/icons';
import { SkeletonTable } from '../components/skeletons';
import { SavedFilters } from '../components/SavedFilters';
import type { FindingFilter } from './report/ReportView';
import { QueryBuilder } from '../components/QueryBuilder';
import { filterToQueryGroup, type QueryGroup } from '../lib/queryBuilder';
import { Sheet, SheetContent, SheetHeader, SheetTitle, SheetDescription } from '../components/ui/sheet';
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '../components/ui/tooltip';
import { PageHeader } from '../components/PageHeader';
import { ListFooter } from '../components/ListFooter';
import { DataTableShell } from '../components/DataTableShell';
import { FilterBar } from '../components/FilterBar';
import { Badge } from '../components/ui/badge';
import { Button } from '../components/ui/button';
import { Card } from '../components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '../components/ui/select';
import {
  Search,
  Filter,
  SlidersHorizontal,
  ChevronDown,
  ShieldAlert,
  Zap,
  KeyRound,
  LayoutList,
  LayoutGrid,
  X,
  ExternalLink,
  RotateCcw,
  Bookmark,
  Plus,
} from 'lucide-react';
import { analyzerMeta } from '../lib/analyzerCatalog';

const SEARCH_PAGE_SIZE = 25;
const SEARCH_DEBOUNCE_MS = 250;
const SEVERITIES = ['critical', 'high', 'medium', 'low', 'info'] as const satisfies readonly Severity[];
const ANALYZERS = [
  'pentest',
  'dast-probe',
  'semgrep',
  'secrets',
  'gitleaks-secrets',
  'osv-dependencies',
  'container-trivy',
  'iac-checkov',
  'sonarqube',
  'ruff',
  'biome',
  'license-scan',
  'todo',
] as const;

const SEARCH_COLUMNS = [
  ['finding', 'Finding'],
  ['location', 'Location'],
  ['severity', 'Severity'],
  ['actions', 'Actions'],
] as const;

/** Accessible name for the clickable result rows/cards — mirrors ReportView's row labeling. */
function findingActionLabel(finding: SearchedFinding) {
  const name = finding.title ?? finding.rule_id ?? 'finding';
  return `${finding.severity} ${name}${finding.relative_path ? ` in ${finding.relative_path}` : ''} — open quick look`;
}

/**
 * Rule engines echo their own id as the message lead ("aws-access-token: Identified…")
 * while the title already shows the id — rendering both gives "aws-access-token:
 * aws-access-token: …". The page-local strip (lib/format is shared and frozen for
 * this wave) drops the "${lead}: " prefix so the id never appears twice.
 */
function stripMessagePrefix(finding: Pick<SearchedFinding, 'title' | 'rule_id' | 'message'>): string {
  const lead = finding.title || finding.rule_id;
  const message = finding.message ?? '';
  if (!lead) return message;
  const prefix = `${lead}: `;
  return message.startsWith(prefix) ? message.slice(prefix.length) : message;
}

/** The heading a result deserves: a real backend title wins; a title that merely
 *  echoes the rule id is upgraded to the first clause of the prefix-stripped
 *  message via the shared formatter, so an opaque id never leads a row. */
function findingDisplayTitle(finding: Pick<SearchedFinding, 'title' | 'rule_id' | 'message'>): string {
  const realTitle = finding.title && finding.title !== finding.rule_id ? finding.title : undefined;
  return friendlyFindingTitle({ title: realTitle, rule_id: finding.rule_id, message: stripMessagePrefix(finding) });
}

/** Grouping key: consecutive results sharing rule + file collapse into one group. */
function resultGroupKey(finding: SearchedFinding) {
  return `${finding.rule_id ?? ''}\u0000${finding.relative_path ?? ''}`;
}

/** A result's location split into the two halves that matter, so the table can
 *  give each one its own truncation rule.
 *
 *  The cell used to render `shortFindingLocation()` — the last two path
 *  segments plus `:line:col` — inside one pill in a 21% column. Measured on the
 *  live corpus the pill clipped at ~20 characters, so a row read
 *  `…/pentest/pentest_te…` and the only thing that identifies a finding — which
 *  file, which line — was the part that had been cut off. Hovering the title
 *  recovered it, but a column you must hover to read is not a column.
 *
 *  `file` is the basename with the line (and column) suffix; it never shrinks.
 *  `dir` is the parent directory and it is the part that gives way, so
 *  degradation order is the reverse of importance.
 *
 *  The directory is pre-collapsed to its last two segments with an ellipsis in
 *  front (`…/.delta/Blunt-code/`) rather than handed to CSS whole: letting the
 *  browser truncate `a/b/c/d/e/` from the right keeps the least useful part of
 *  the path (the first segment) and discards the part immediately above the
 *  file, which is the only directory anyone reads. The full `path:line:col`
 *  still rides on the cell's title. */
function findingLocationParts(finding: SearchedFinding): { file: string; dir: string } {
  const location = findingLocation(finding);
  const path = finding.relative_path;
  if (!path) return { file: location, dir: '' };
  const lastSlash = Math.max(path.lastIndexOf('/'), path.lastIndexOf('\\'));
  const dirPath = lastSlash > 0 ? path.slice(0, lastSlash + 1) : '';
  if (!dirPath) return { file: location.slice(lastSlash + 1), dir: '' };
  const segments = dirPath.split(/[\\/]/).filter(Boolean);
  const dir = segments.length > 2 ? `\u2026/${segments.slice(-2).join('/')}/` : dirPath;
  return { file: location.slice(lastSlash + 1), dir };
}

/** The Location cell: `basename:line` in mono, then the parent directory as a
 *  dimmed suffix that absorbs all the truncation. Project-level findings (no
 *  path) render the label alone, centred against the file rows. */
function LocationCell({ finding }: { finding: SearchedFinding }) {
  const { file, dir } = findingLocationParts(finding);
  return (
    <span className="search-location" title={findingLocation(finding)}>
      <span className="search-location-file">{file}</span>
      {dir && <span className="search-location-dir">{dir}</span>}
    </span>
  );
}

type SearchRow =
  | { kind: 'single'; finding: SearchedFinding }
  | { kind: 'group'; key: string; occurrences: SearchedFinding[] };

/** Collapse consecutive same rule+file results into groups (client-side; the API
 *  window is untouched). With 80k findings, six identical consecutive rows are
 *  unusable — one header with an occurrence count plus deduped line lines reads. */
function buildSearchRows(items: SearchedFinding[], grouped: boolean): SearchRow[] {
  const rows: SearchRow[] = [];
  for (const finding of items) {
    const last = rows[rows.length - 1];
    const key = resultGroupKey(finding);
    if (grouped && last && (last.kind === 'group' ? last.key : resultGroupKey(last.finding)) === key) {
      if (last.kind === 'group') last.occurrences.push(finding);
      else rows[rows.length - 1] = { kind: 'group', key, occurrences: [last.finding, finding] };
    } else {
      rows.push({ kind: 'single', finding });
    }
  }
  return rows;
}

function parseSeverities(value: string | null): ReadonlySet<string> {
  return new Set(value ? value.split(',').filter(Boolean) : []);
}

function parsePage(value: string | null): number {
  const p = Number(value);
  return Number.isFinite(p) && p >= 1 ? Math.floor(p) : 1;
}

function sameSet(a: ReadonlySet<string>, b: ReadonlySet<string>): boolean {
  return a.size === b.size && [...a].every((value) => b.has(value));
}

/** Mobile facets use the native modal dialog top layer: focus starts inside,
 *  Escape/backdrop close through the shared dialog behavior, and no fixed
 *  topbar can intercept the Close control. */
function MobileFilterDrawer({ onClose, children }: { onClose: () => void; children: ReactNode }) {
  const closeRef = useRef<HTMLButtonElement>(null);
  const { dialogRef } = useDialogA11y({ onClose, autoFocusRef: closeRef });
  return (
    <dialog ref={dialogRef} className="filter-drawer md:hidden" aria-labelledby="search-filter-drawer-title">
      <div className="filter-drawer-head">
        <h2 id="search-filter-drawer-title">Filter Results</h2>
        <Button ref={closeRef} variant="ghost" size="sm" onClick={onClose}>
          Close
        </Button>
      </div>
      <div className="filter-drawer-body">{children}</div>
    </dialog>
  );
}

export function SearchPage({ go }: { go: (route: Route) => void }) {
  const [query, setQuery] = useState(() => new URLSearchParams(window.location.search).get('q') ?? '');
  const [severities, setSeverities] = useState<ReadonlySet<string>>(() => parseSeverities(new URLSearchParams(window.location.search).get('severity')));
  const [analyzer, setAnalyzer] = useState(() => new URLSearchParams(window.location.search).get('analyzer') ?? '');
  const [workspace, setWorkspace] = useState(() => new URLSearchParams(window.location.search).get('workspace') ?? '');
  /** Off by default: search reads each workspace's latest completed scan, so a
   *  finding that persisted across ten scans is one hit, not ten. */
  const [allScans, setAllScans] = useState(() => new URLSearchParams(window.location.search).get('scope') === 'all');
  const [visibleCols, setVisibleCols] = useState({ finding: true, location: true, severity: true, actions: true });
  const [viewMode, setViewMode] = useState<'cards' | 'table'>('table');
  const [selectedFinding, setSelectedFinding] = useState<SearchedFinding | null>(null);

  const [page, setPage] = useState(() => parsePage(new URLSearchParams(window.location.search).get('page')));
  const [pageSize] = useState(SEARCH_PAGE_SIZE);
  const [facetsOpen, setFacetsOpen] = useState(false);
  const [advancedOpen, setAdvancedOpen] = useState(false);
  // The "save current" name form, owned by the Saved Searches facet section.
  const [savedOpen, setSavedOpen] = useState(false);
  // True while `query` holds a value restored from history (Back/Forward): it
  // skips the typing debounce and must not reset the restored page.
  const [queryFromHistory, setQueryFromHistory] = useState(false);

  const debouncedQuery = useDebouncedValue(query, query && !queryFromHistory ? SEARCH_DEBOUNCE_MS : 0);
  // A newly settled typed query starts from page 1. Adjusted during render (not
  // in an effect) so neither the mount nor a history restore clobbers the page.
  const [settledQuery, setSettledQuery] = useState(debouncedQuery);
  if (settledQuery !== debouncedQuery) {
    setSettledQuery(debouncedQuery);
    if (!queryFromHistory) setPage(1);
  }

  // Filter changes made by the user reset paging here, in the event handlers;
  // history restores set state directly and keep their page.
  const changeQuery = (value: string) => {
    setQueryFromHistory(false);
    setQuery(value);
  };
  const changeSeverities = (update: ReadonlySet<string> | ((current: ReadonlySet<string>) => ReadonlySet<string>)) => {
    setSeverities(update);
    setPage(1);
  };
  const changeAnalyzer = (value: string) => {
    setAnalyzer(value);
    setPage(1);
  };
  const changeWorkspace = (value: string) => {
    setWorkspace(value);
    setPage(1);
  };
  const toggleAllScans = () => {
    setAllScans((value) => !value);
    setPage(1);
  };
  const applyFilter = (f: FindingFilter) => {
    changeSeverities(new Set(f.severity ? f.severity.split(',').filter(Boolean) : []));
    changeAnalyzer(f.analyzer);
    // The builder owns structured filters only; applying it must not erase
    // the separate free-text search box.
    if (f.q) changeQuery(f.q);
    changeWorkspace(f.path);
  };

  // The query builder edits a draft seeded from the live filters; the draft is
  // dropped as soon as the filters it was built from change.
  const filterBasis = JSON.stringify([[...severities], analyzer, workspace]);
  const [queryGroupDraft, setQueryGroupDraft] = useState<{ basis: string; group: QueryGroup } | null>(null);
  const liveQueryGroup = useMemo(
    () =>
      filterToQueryGroup({
        severity: [...severities].join(','),
        category: '',
        analyzer,
        rule: '',
        path: workspace,
        status: '',
        q: query,
      } as FindingFilter),
    [severities, analyzer, workspace, query],
  );
  const queryGroup = queryGroupDraft?.basis === filterBasis ? queryGroupDraft.group : liveQueryGroup;
  const workspacesList = useLoad(api.workspaces, []);
  const analyzerInventory = useLoad(api.analyzers, []);
  const workspaceOptions = workspacesList.data ?? [];

  const params = useMemo(() => {
    const value: Record<string, string> = { page: String(page), page_size: String(pageSize) };
    if (debouncedQuery) value.q = debouncedQuery;
    if (analyzer) value.analyzer = analyzer;
    if (severities.size) value.severity = [...severities].join(',');
    // The server scopes by workspace_id; the address bar keeps the shorter `workspace` key.
    if (workspace) value.workspace_id = workspace;
    if (allScans) value.scope = 'all';
    return value;
  }, [debouncedQuery, severities, analyzer, workspace, page, pageSize, allScans]);

  // URL sync
  useEffect(() => {
    const sp = new URLSearchParams();
    if (debouncedQuery) sp.set('q', debouncedQuery);
    if (analyzer) sp.set('analyzer', analyzer);
    if (severities.size) sp.set('severity', [...severities].join(','));
    if (workspace) sp.set('workspace', workspace);
    if (allScans) sp.set('scope', 'all');
    if (page !== 1) sp.set('page', String(page));
    const qs = sp.toString();
    const cur = window.location.search.replace(/^\?/, '');
    if (qs === cur) return;
    const next = qs ? `${window.location.pathname}?${qs}${window.location.hash}` : `${window.location.pathname}${window.location.hash}`;
    window.history.replaceState(null, '', next);
  }, [debouncedQuery, analyzer, severities, workspace, page, allScans]);

  useEffect(() => {
    const onPop = () => {
      const sp = new URLSearchParams(window.location.search);
      setQueryFromHistory(true);
      setQuery(sp.get('q') ?? '');
      setAnalyzer(sp.get('analyzer') ?? '');
      setWorkspace(sp.get('workspace') ?? '');
      setAllScans(sp.get('scope') === 'all');
      const next = parseSeverities(sp.get('severity'));
      setSeverities((current) => (sameSet(current, next) ? current : next));
      setPage(parsePage(sp.get('page')));
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  const state = useLoad((signal) => api.searchFindings(params, { signal }), [params.q, params.severity, params.analyzer, params.page, params.page_size, params.workspace_id, params.scope]);
  // Keep the last completed page visible while a slow follow-up query is in
  // flight. useLoad deliberately clears data when the key changes (so stale
  // rows can never pass as the new result); this page labels the old rows as
  // refreshing instead of replacing them with a blank skeleton for seconds.
  const [lastResults, setLastResults] = useState<SearchFindingsPage>();
  if (state.data && state.data !== lastResults) setLastResults(state.data);
  const results = state.data ?? (state.loading ? lastResults : undefined);
  const initialLoading = state.loading && !results;
  const refreshing = state.loading && Boolean(results);
  const items = results?.items ?? [];
  const total = results?.total ?? 0;
  const actualPageSize = results?.page_size ?? pageSize;
  const first = (page - 1) * actualPageSize;

  // Snap out-of-range pages (deep links like ?page=999999, or a result set that
  // shrank since the page was picked) back to the last page instead of issuing a
  // huge wasted OFFSET query. An empty result set (total 0) snaps to page 1.
  useEffect(() => {
    if (!state.data) return;
    const pageCount = Math.max(1, Math.ceil(state.data.total / (state.data.page_size || pageSize)));
    if (page > pageCount) setPage(pageCount);
  }, [state.data, page, pageSize]);

  const toggleSeverity = (severity: string) =>
    changeSeverities((current) => {
      const next = new Set(current);
      if (next.has(severity)) next.delete(severity);
      else next.add(severity);
      return next;
    });

  /** Result rows and cards open the quick-look drawer on click; Enter/Space get the same behavior. */
  const openFromKeyboard = (event: ReactKeyboardEvent, finding: SearchedFinding) => {
    if (event.key !== 'Enter' && event.key !== ' ') return;
    event.preventDefault();
    setSelectedFinding(finding);
  };

  /** Navigate to the finding's originating scan report (the one visible row action). */
  const openReport = (event: ReactMouseEvent, finding: SearchedFinding) => {
    event.preventDefault();
    event.stopPropagation();
    go({ page: 'scan', id: finding.scan_id });
  };

  // Severity facet counts: the API's `severity_counts` totals every matched
  // finding across the whole result set. Legacy payloads omit the field —
  // counting only this page's rows would read as authoritative ("High 0" against
  // 77k matches), so the badges are omitted instead.
  const severityCounts = state.data?.severity_counts as Record<string, number> | undefined;

  // Analyzer facet counts have no server facet; the served page is the only
  // honest source, so chips carry page-local counts and say so in the facet
  // title. Zero only ever means "not on this page" — never "no matches" — so
  // zero chips dim but stay clickable.
  const analyzerPageCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const finding of items) counts[finding.analyzer_id] = (counts[finding.analyzer_id] ?? 0) + 1;
    return counts;
  }, [items]);

  /** Facet chips come from the served page itself (plus the active selection),
   *  not a hand-maintained id list: a backend that grows a new analyzer gets
   *  its chip the moment it returns a hit, and a list that forgot an analyzer
   *  can no longer make it unfilterable. Counts stay page-local by design. */
  const facetAnalyzers = useMemo(() => {
    const present = new Set(Object.keys(analyzerPageCounts));
    if (analyzer) present.add(analyzer);
    return [...present].sort((a, b) => (analyzerPageCounts[b] ?? 0) - (analyzerPageCounts[a] ?? 0) || analyzerName(a).localeCompare(analyzerName(b)));
  }, [analyzerPageCounts, analyzer]);
  /** The advanced builder's option list: the curated bootstrap list plus the
   *  backend's live capability inventory and anything the served page carries,
   *  so a new analyzer is selectable before its first hit renders. */
  const knownAnalyzers = useMemo(() => {
    const ids = new Set<string>([...ANALYZERS]);
    for (const item of analyzerInventory.data ?? []) ids.add(item.id);
    for (const id of Object.keys(analyzerPageCounts)) ids.add(id);
    return [...ids].sort((a, b) => analyzerName(a).localeCompare(analyzerName(b)));
  }, [analyzerInventory.data, analyzerPageCounts]);
  // Rule+file grouping: defaults on when this page holds consecutive duplicates;
  // null means "follow the default" so a fresh result set re-decides.
  const [grouping, setGrouping] = useState<boolean | null>(null);
  const hasDuplicates = useMemo(() => {
    for (let i = 1; i < items.length; i++) {
      if (resultGroupKey(items[i]) === resultGroupKey(items[i - 1])) return true;
    }
    return false;
  }, [items]);
  const grouped = grouping ?? hasDuplicates;
  const rows = useMemo(() => buildSearchRows(items, grouped), [items, grouped]);

  const activeFiltersCount = useMemo(() => {
    let count = 0;
    if (query.trim()) count++;
    if (severities.size > 0) count += severities.size;
    if (analyzer) count++;
    if (workspace) count++;
    return count;
  }, [query, severities, analyzer, workspace]);

  const clearAll = () => {
    changeQuery('');
    changeSeverities(new Set());
    changeAnalyzer('');
    changeWorkspace('');
  };

  const applyPreset = (preset: 'critical_high' | 'security' | 'secrets') => {
    clearAll();
    switch (preset) {
      case 'critical_high':
        changeSeverities(new Set(['critical', 'high']));
        break;
      case 'security':
        changeAnalyzer('pentest');
        changeSeverities(new Set(['critical', 'high', 'medium']));
        break;
      case 'secrets':
        changeAnalyzer('secrets');
        changeSeverities(new Set(['critical', 'high']));
        break;
    }
  };


  const facets = (
    <div className="search-facets space-y-5">
      {/* Severities */}
      <div className="facet-section">
        <div className="flex items-center justify-between">
          <p className="facet-title text-xs font-semibold text-[var(--color-ink-faint)]">Severity</p>
          {severities.size > 0 && (
            <button type="button" onClick={() => changeSeverities(new Set())} className="text-xs text-[var(--color-accent-strong)] hover:underline">
              Reset
            </button>
          )}
        </div>
        <fieldset className="severity-pills mt-2 flex flex-col gap-1.5" aria-label="Filter by severity">
          {SEVERITIES.map((sev) => {
            const isSelected = severities.has(sev);
            return (
              <button
                key={sev}
                type="button"
                className={`severity-pill flex items-center justify-between rounded-[var(--radius-button)] px-2.5 py-1.5 text-xs font-medium transition-colors ${
                  isSelected
                    ? 'bg-[var(--color-surface-subtle)] border border-[var(--color-accent)] text-[var(--color-ink)] font-semibold shadow-xs'
                    : 'border border-transparent text-[var(--color-ink-soft)] hover:bg-[var(--color-surface-muted)] hover:text-[var(--color-ink)]'
                }`}
                aria-pressed={isSelected}
                onClick={() => toggleSeverity(sev)}
              >
                <div className="flex items-center gap-2">
                  {/* Loop 141 · was an inline ternary that painted critical and
                      high the same colour and low and info BOTH as
                      --color-ink-faint — so the two mildest bands were
                      indistinguishable in the one panel whose whole job is
                      choosing between them. Now the shared ramp. */}
                  <span
                    className="h-2 w-2 rounded-full severity-dot"
                    style={{ background: SEVERITY_COLOR[sev] }}
                  />
                  <span className="capitalize facet-sev-label">{sev}</span>
                </div>
                {severityCounts && (
                  <Badge variant={isSelected ? 'outline' : 'secondary'} className="facet-count-slot text-xs tabular-nums px-1.5 py-0">
                    {severityCounts[sev] ?? 0}
                  </Badge>
                )}
              </button>
            );
          })}
        </fieldset>
      </div>

      {/* Workspaces */}
      <div className="facet-section">
        <p className="facet-title text-xs font-semibold text-[var(--color-ink-faint)]">Workspace Scope</p>
        <div className="mt-2 space-y-2">
          {/* Names, not raw ids: the URL keeps persisting the workspace id, the
              select displays the human name for it. A deep-linked id stays an
              honest option until (and unless) the list can resolve its name. */}
          <Select value={workspace || 'all'} onValueChange={(val) => changeWorkspace(val === 'all' ? '' : val)}>
            <SelectTrigger className="w-full text-xs h-8" aria-label="Filter by workspace">
              <SelectValue placeholder="All workspaces" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">All workspaces</SelectItem>
              {workspaceOptions.map((w: Workspace) => (
                <SelectItem key={w.id} value={w.id}>
                  {w.name || w.id}
                </SelectItem>
              ))}
              {workspace && !workspaceOptions.some((w) => w.id === workspace) && (
                <SelectItem value={workspace}>{workspace}</SelectItem>
              )}
            </SelectContent>
          </Select>
        </div>
      </div>

      {/* Analyzers — shared .chip styling (state via aria-pressed), page-local
          counts. Zero-count analyzers are omitted, not dimmed: a page-local "0"
          chip is an unusable filter presented as noise; the facet hint keeps
          counts honest. Labelled "analyzer" to match every other surface —
          Home and the scan report both assert the word, and this facet was the
          last place still saying "engine". */}
      <div className="facet-section">
        <div className="flex items-center justify-between">
          <p className="facet-title text-xs font-semibold text-[var(--color-ink-faint)]">
            Analyzer <span className="search-facet-hint">· this page</span>
          </p>
          {analyzer && (
            <button type="button" onClick={() => changeAnalyzer('')} className="text-xs text-[var(--color-accent-strong)] hover:underline">
              All
            </button>
          )}
        </div>
        <fieldset className="chip-group mt-2" aria-label="Filter by analyzer">
          <button type="button" className="chip" aria-pressed={analyzer === ''} onClick={() => changeAnalyzer('')}>
            All analyzers
          </button>
          {/* The active selection stays visible even at zero so the current filter
              is always legible. */}
          {facetAnalyzers.map((id) => {
            const meta = analyzerMeta(id);
            const count = analyzerPageCounts[id] ?? 0;
            return (
              <button
                key={id}
                type="button"
                className="chip search-analyzer-chip"
                aria-pressed={analyzer === id}
                onClick={() => changeAnalyzer(id)}
              >
                {meta?.displayName ?? analyzerName(id)}
                <small className="chip-count">{count}</small>
              </button>
            );
          })}
        </fieldset>
      </div>

      {/* Saved Searches — one mechanism, owned by this section. The old build had
          two: a text-only list here plus a bare "Saved" button bolted to the
          bottom of the facet stack via <SavedFilters>, on a different
          localStorage key. The named preset wins because it carries the WHOLE
          filter state (severity, analyzer, workspace, query), not just the query
          string — and it now lives where its heading already was. */}
      <div className="facet-saved pt-3 border-t border-[var(--color-rule-faint)]">
        <div className="flex items-center justify-between gap-2">
          <p className="text-xs font-semibold text-[var(--color-ink-faint)] flex items-center gap-1.5">
            <Bookmark className="h-3 w-3" /> Saved Searches
          </p>
          {/* Opening the name form is the only way to create a preset, so the
              trigger is the section's action rather than a button parked after
              the empty state. Nothing to save = no affordance. */}
          {!savedOpen && (
            <button
              type="button"
              className="facet-saved-save text-xs text-[var(--color-accent-strong)] hover:underline flex items-center gap-0.5 disabled:opacity-50 disabled:no-underline disabled:cursor-not-allowed"
              onClick={() => setSavedOpen(true)}
              disabled={activeFiltersCount === 0}
              title={activeFiltersCount === 0 ? 'Apply a filter first, then save it as a preset' : 'Save the current filters as a named preset'}
            >
              <Plus className="h-3 w-3" /> Save current
            </button>
          )}
        </div>
        <div className="mt-2">
          <SavedFilters
            open={savedOpen}
            onOpenChange={setSavedOpen}
            filters={
              {
                severity: [...severities].join(','),
                analyzer,
                q: query,
                status: '',
                category: '',
                rule: '',
                path: workspace,
              } as FindingFilter
            }
            onLoad={applyFilter}
          />
        </div>
      </div>
    </div>
  );

  /** Rule tag next to a display title — skipped when the title already is the
   *  rule id (or leads with it), so one row never renders the id twice. */
  const ruleTagFor = (finding: SearchedFinding, title: string) =>
    finding.rule_id && finding.rule_id !== title ? (
      <code className="tag" key="rule">
        <span>{finding.rule_id}</span>
      </code>
    ) : null;

  const visibleColCount = Object.values(visibleCols).filter(Boolean).length;
  const toggleColumn = (key: keyof typeof visibleCols) => {
    setVisibleCols((current) => {
      // A results table with zero columns still reports thousands of matches;
      // keep the final visible column pinned instead of rendering blank rows.
      if (current[key] && Object.values(current).filter(Boolean).length === 1) return current;
      return { ...current, [key]: !current[key] };
    });
  };

  /** One visible action per row: "Open" jumps to the finding's scan report.
   *  Quick look is the explicit titled button inside the Finding cell. */
  const openLink = (finding: SearchedFinding) => (
    <a href={`/scans/${finding.scan_id}`} className="search-row-open" onClick={(event) => openReport(event, finding)}>
      Open
    </a>
  );

  return (
    <div className="page page-search search-page space-y-3">
      <PageHeader
        title="Search findings"
        actions={
          <>
            <Button variant="outline" size="sm" onClick={() => setAdvancedOpen(true)} aria-expanded={advancedOpen} aria-controls="search-advanced" className="gap-1.5 text-xs h-7 px-2.5">
              <SlidersHorizontal className="h-3 w-3" /> Advanced
            </Button>
            <Button variant="outline" size="sm" onClick={() => setFacetsOpen((v) => !v)} className="md:hidden gap-1.5 text-xs h-7 px-2.5">
              <Filter className="h-3 w-3" /> Filters {activeFiltersCount > 0 && `(${activeFiltersCount})`}
            </Button>
            {activeFiltersCount > 0 && (
              <Button variant="ghost" size="sm" onClick={clearAll} className="gap-1.5 text-xs h-7 px-2 text-[var(--color-ink-soft)] hover:text-[var(--color-danger)]">
                <RotateCcw className="h-3 w-3" /> Clear
              </Button>
            )}
          </>
        }
      />

      {/* Omnisearch Bar & Quick Presets */}
      <div className="space-y-2">
        <div className="search-toolbar relative flex items-center shadow-xs" role="search">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-[var(--color-ink-faint)]" aria-hidden="true" />
          <input
            type="search"
            className="search-input w-full rounded-[var(--radius-md)] border border-[var(--color-field-edge)] bg-[var(--color-surface)] py-2 pl-9 pr-10 text-xs sm:text-sm text-[var(--color-ink)] shadow-xs transition-colors placeholder:text-[var(--color-ink-faint)] focus:outline-none focus:ring-2 focus:ring-[var(--color-focus)]"
            placeholder="Search message text, vulnerability rules (e.g. sqli, xss, cwe), file paths, or CWE IDs…"
            aria-label="Search findings"
            value={query}
            onChange={(event) => changeQuery(event.target.value)}
          />
          {query && (
            <button
              type="button"
              onClick={() => changeQuery('')}
              className="absolute right-3.5 top-1/2 -translate-y-1/2 text-[var(--color-ink-faint)] hover:text-[var(--color-ink)] p-1 rounded-full"
              aria-label="Clear search input"
            >
              <X className="h-4 w-4" />
            </button>
          )}
        </div>

        {/* Quick Filter Chips */}
        <div className="flex flex-wrap items-center gap-1.5 text-xs">
          <span className="text-[var(--color-ink-faint)] font-medium mr-1">Quick Filters:</span>
          <button
            type="button"
            onClick={() => applyPreset('critical_high')}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full border border-[var(--color-rule-faint)] bg-[var(--color-surface-muted)] text-[var(--color-danger-text)] hover:bg-[var(--color-danger-soft)] transition-colors font-medium"
          >
            <ShieldAlert className="h-3 w-3" /> Critical &amp; High
          </button>
          <button
            type="button"
            onClick={() => applyPreset('security')}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full border border-[var(--color-rule-faint)] bg-[var(--color-surface-muted)] text-[var(--color-accent-strong)] hover:bg-[var(--color-accent-soft)] transition-colors font-medium"
          >
            <Zap className="h-3 w-3" /> Pentest &amp; OWASP
          </button>
          <button
            type="button"
            onClick={() => applyPreset('secrets')}
            className="inline-flex items-center gap-1 px-2.5 py-1 rounded-full border border-[var(--color-rule-faint)] bg-[var(--color-surface-muted)] text-[var(--color-warning-text)] hover:bg-[var(--color-warning-soft)] transition-colors font-medium"
          >
            <KeyRound className="h-3 w-3" /> Secrets &amp; Keys
          </button>
        </div>
      </div>

      {/* Advanced Query Builder Sheet */}
      <Sheet open={advancedOpen} onOpenChange={setAdvancedOpen}>
        <SheetContent side="right" className="w-full max-w-[460px] sm:max-w-[460px] overflow-y-auto" aria-label="Global search query builder" id="search-advanced">
          <SheetHeader>
            <SheetTitle>Advanced Query Builder</SheetTitle>
            <SheetDescription>Construct compound filters across workspaces, severity levels, rule IDs, and analyzers.</SheetDescription>
          </SheetHeader>
          <div className="mt-4">
            <QueryBuilder
              group={queryGroup}
              onChange={(group) => setQueryGroupDraft({ basis: filterBasis, group })}
              onApply={(f) => {
                applyFilter(f);
                setAdvancedOpen(false);
              }}
              facetCounts={severityCounts ? { severity: severityCounts } : undefined}
              analyzers={knownAnalyzers}
              textQuery={query}
            />
          </div>
        </SheetContent>
      </Sheet>

      {/* Main Search Layout */}
      <div className="search-layout grid grid-cols-1 md:grid-cols-[260px_1fr] gap-6 items-start">
        {/* Desktop Sidebar Facets */}
        <aside className="search-sidebar desktop-only hidden md:block p-4 rounded-[var(--radius-card)] border border-[var(--color-rule-faint)] bg-[var(--color-surface)] shadow-xs">
          {facets}
        </aside>

        {/* Mobile Filter Drawer */}
        {facetsOpen && <MobileFilterDrawer onClose={() => setFacetsOpen(false)}>{facets}</MobileFilterDrawer>}

        {/* Results Area */}
        <div className="search-main space-y-4 min-w-0" aria-busy={refreshing || undefined}>
          {/* Result toolbar: filters left, the single grounded count right. The
              matched total renders exactly once on this screen — here. */}
          <FilterBar
            className="search-results-toolbar"
            liveRange
            meta={state.loading ? (refreshing ? 'Refreshing results…' : 'Searching…') : total > 0 ? `Showing ${first + 1}–${Math.min(first + items.length, total)} of ${total.toLocaleString()}` : 'No matches'}
            filters={(
              <>
                <button
                  type="button"
                  className="chip"
                  aria-pressed={allScans}
                  title={allScans ? 'Showing every stored scan: a finding that persisted across scans appears once per scan' : 'Showing the latest completed scan of each workspace. Turn on to search older scans too'}
                  onClick={toggleAllScans}
                >
                  Include older scans
                </button>
                {total > 0 && (
                  <button
                    type="button"
                    className="chip"
                    aria-pressed={grouped}
                    title="Collapse consecutive results that share a rule and file"
                    onClick={() => setGrouping(!grouped)}
                  >
                    Group by rule + file
                  </button>
                )}
                <div className="segmented inline-flex items-center rounded-[var(--radius-button)] border border-[var(--color-rule)] bg-[var(--color-surface-muted)] p-0.5" role="group" aria-label="View mode">
                  <button
                    type="button"
                    onClick={() => setViewMode('table')}
                    aria-pressed={viewMode === 'table'}
                    className={`min-h-6 p-1.5 rounded-[calc(var(--radius-button)-2px)] transition-colors ${
                      viewMode === 'table' ? 'bg-[var(--color-surface)] text-[var(--color-ink)] shadow-xs' : 'text-[var(--color-ink-faint)] hover:text-[var(--color-ink)]'
                    }`}
                    title="Dense table view"
                  >
                    <LayoutList className="h-3.5 w-3.5" />
                  </button>
                  <button
                    type="button"
                    onClick={() => setViewMode('cards')}
                    aria-pressed={viewMode === 'cards'}
                    className={`min-h-6 p-1.5 rounded-[calc(var(--radius-button)-2px)] transition-colors ${
                      viewMode === 'cards' ? 'bg-[var(--color-surface)] text-[var(--color-ink)] shadow-xs' : 'text-[var(--color-ink-faint)] hover:text-[var(--color-ink)]'
                    }`}
                    title="Card list view"
                  >
                    <LayoutGrid className="h-3.5 w-3.5" />
                  </button>
                </div>
                {viewMode === 'table' && (
                  <details className="search-columns relative inline-block text-xs">
                    <summary className="search-columns-toggle flex items-center gap-1 px-2.5 py-1 rounded-[var(--radius-button)] border border-[var(--color-rule-faint)] bg-[var(--color-surface)] cursor-pointer text-[var(--color-ink-soft)] hover:text-[var(--color-ink)]">
                      <ChevronDown className="h-3.5 w-3.5" aria-hidden="true" />
                      <span>Columns</span>
                    </summary>
                    <div className="search-columns-panel absolute right-0 mt-1.5 w-44 rounded-[var(--radius-md)] border border-[var(--color-rule)] bg-[var(--color-surface)] p-2 shadow-lg z-20 space-y-1">
                      {SEARCH_COLUMNS.map(([key, label]) => (
                        <label key={key} className="search-column-toggle flex items-center gap-2 px-1.5 py-1 rounded text-xs text-[var(--color-ink-soft)] hover:bg-[var(--color-surface-muted)] cursor-pointer">
                          <input
                            type="checkbox"
                            checked={visibleCols[key as keyof typeof visibleCols]}
                            disabled={visibleCols[key as keyof typeof visibleCols] && visibleColCount === 1}
                            onChange={() => toggleColumn(key as keyof typeof visibleCols)}
                            className="h-6 w-6 rounded border-[var(--color-rule-strong)] text-[var(--color-accent)]"
                          />
                          <span>{label}</span>
                        </label>
                      ))}
                      <p className="search-columns-note">At least one column stays visible.</p>
                    </div>
                  </details>
                )}
              </>
            )}
          />

          {/* Results List / Table */}
          {initialLoading ? (
            <SkeletonTable rows={8} cols={4} />
          ) : state.error ? (
            <ErrorPanel error={state.error} retry={state.reload} />
          ) : total === 0 ? (
            workspacesList.data && workspacesList.data.length === 0 && activeFiltersCount === 0 ? (
              // Cold-start dead end: zero workspaces means zero scans, so the
              // "no matches" copy would mislead. The add-workspace dialog is
              // owned by App (no onAdd callback reaches this page), so route
              // to Workspaces where that flow lives.
              <Empty
                title="Nothing to search yet"
                icon={<MagnifierIcon />}
                action={
                  <Button variant="outline" size="sm" onClick={() => go({ page: 'workspaces' })} className="gap-1.5">
                    Add workspace
                  </Button>
                }
              >
                Add a workspace and run your first scan; findings from every scan land here.
              </Empty>
            ) : (
              <Empty title="No matching findings" icon={<MagnifierIcon />} action={activeFiltersCount > 0 ? (
                  <Button variant="outline" size="sm" onClick={clearAll} className="gap-1.5">
                    <RotateCcw className="h-3.5 w-3.5" /> Reset all filters
                  </Button>
                ) : undefined}>
                Nothing matches this query or these filters.
              </Empty>
            )
          ) : viewMode === 'cards' ? (
            /* Cards View — title leads, message de-duplicated, one quiet action. */
            <div className="grid gap-2.5">
              {items.map((finding: SearchedFinding) => {
                const meta = analyzerMeta(finding.analyzer_id);
                const title = findingDisplayTitle(finding);
                const message = stripMessagePrefix(finding);
                return (
                  <Card
                    key={`${finding.scan_id}:${finding.id}`}
                    className="p-3.5 hover:border-[var(--color-rule)] transition-colors cursor-pointer group"
                    role="button"
                    tabIndex={0}
                    aria-label={findingActionLabel(finding)}
                    onClick={() => setSelectedFinding(finding)}
                    onKeyDown={(event) => openFromKeyboard(event, finding)}
                  >
                    <div className="flex items-start justify-between gap-3">
                      <div className="space-y-1.5 min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className={`severity ${finding.severity} text-xs px-2 py-0.5 rounded font-semibold`}>
                            {finding.severity}
                          </span>
                          <LocationCell finding={finding} />
                          {ruleTagFor(finding, title)}
                          <span className="tag">
                            <span>{meta?.displayName ?? analyzerName(finding.analyzer_id)}</span>
                          </span>
                        </div>
                        <strong className="block text-sm font-semibold text-[var(--color-ink)] truncate" title={message}>
                          {title}
                        </strong>
                        {message && message !== title && (
                          <p className="text-xs text-[var(--color-ink-soft)] leading-relaxed line-clamp-2">{message}</p>
                        )}
                        {finding.remediation && (
                          <p className="text-xs text-[var(--color-ink-soft)] bg-[var(--color-surface-muted)] p-2 rounded-[var(--radius-sm)] font-mono truncate">
                            <span className="font-semibold text-[var(--color-ink)]">Fix: </span>
                            {finding.remediation}
                          </p>
                        )}
                      </div>

                      <div className="flex flex-col items-end gap-2 shrink-0">{openLink(finding)}</div>
                    </div>
                  </Card>
                );
              })}
            </div>
          ) : (
            /* Table View — dense single-line rows; consecutive same rule+file
               results collapse into a group header with deduped occurrence lines. */
            <DataTableShell label="Global search results table" className="overflow-x-auto rounded-[var(--radius-md)]">
              <table className="search-results table-dense rtable w-full text-left">
                <caption className="sr-only">Global search results</caption>
                <colgroup>
                  {visibleCols.finding && <col />}
                  {visibleCols.location && <col className="search-col-location" />}
                  {visibleCols.severity && <col className="search-col-severity" />}
                  {visibleCols.actions && <col className="search-col-actions" />}
                </colgroup>
                <thead>
                  <tr>
                    {visibleCols.finding && <th scope="col">Finding</th>}
                    {visibleCols.location && <th scope="col">Location</th>}
                    {visibleCols.severity && <th scope="col" className="search-cell-severity">Severity</th>}
                    {visibleCols.actions && (
                      <th scope="col" className="search-cell-action">Actions</th>
                    )}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row) => {
                    if (row.kind === 'single') {
                      const finding = row.finding;
                      const title = findingDisplayTitle(finding);
                      return (
                        <tr
                          key={`${finding.scan_id}:${finding.id}`}
                          className="search-row"
                          title={stripMessagePrefix(finding)}
                        >
                          {visibleCols.finding && (
                            <td className="search-cell-finding">
                              <span className="search-finding-line">
                                <button
                                  type="button"
                                  className="search-finding-title search-quicklook"
                                  aria-label={findingActionLabel(finding)}
                                  onClick={() => setSelectedFinding(finding)}
                                >
                                  {title}
                                </button>
                                {ruleTagFor(finding, title)}
                              </span>
                            </td>
                          )}
                          {visibleCols.location && (
                            <td className="search-cell-location" data-label="Location">
                              <LocationCell finding={finding} />
                            </td>
                          )}
                          {visibleCols.severity && (
                            <td className="search-cell-severity" data-label="Severity">
                              <span className={`severity ${finding.severity} text-xs px-2 py-0.5 rounded font-semibold`}>
                                {finding.severity}
                              </span>
                            </td>
                          )}
                          {visibleCols.actions && <td className="search-cell-action rtable-actions">{openLink(finding)}</td>}
                        </tr>
                      );
                    }
                    const head = row.occurrences[0];
                    const title = findingDisplayTitle(head);
                    // Occurrences of one rule in one file differ only by line; show
                    // each line once, in order, instead of N near-identical rows.
                    const seenLines = new Set<string>();
                    const lines = row.occurrences.filter((f) => {
                      const label = f.start_line ? `Line ${f.start_line}` : findingLocation(f);
                      if (seenLines.has(label)) return false;
                      seenLines.add(label);
                      return true;
                    });
                    return (
                      <Fragment key={`group:${row.key}:${head.scan_id}:${head.id}`}>
                        <tr
                          className="search-group-row"
                        >
                          {/* One real cell per column: the old colspan row floated
                              "N occurrences" + the Open link under the Severity
                              header, so the column lied about its contents, and
                              it repeated the path the Location cell already
                              prints. The group shares one rule, hence one
                              severity — the pill is honest here. */}
                          {visibleCols.finding && (
                            <td className="search-cell-finding">
                              <span className="search-group-line">
                                <span className={`search-group-dot sev-${head.severity}`} aria-hidden="true" />
                                <button
                                  type="button"
                                  className="search-group-title search-quicklook"
                                  aria-label={`${title} — ${row.occurrences.length} occurrences in ${head.relative_path ?? 'project'} — open quick look`}
                                  onClick={() => setSelectedFinding(head)}
                                >
                                  {title}
                                </button>
                                {ruleTagFor(head, title)}
                                <span className="search-group-count">
                                  {row.occurrences.length} occurrence{row.occurrences.length === 1 ? '' : 's'}
                                </span>
                              </span>
                            </td>
                          )}
                          {visibleCols.location && (
                            <td className="search-cell-location" data-label="Location">
                              <LocationCell finding={head} />
                            </td>
                          )}
                          {visibleCols.severity && (
                            <td className="search-cell-severity" data-label="Severity">
                              <span className={`severity ${head.severity} text-xs px-2 py-0.5 rounded font-semibold`}>
                                {head.severity}
                              </span>
                            </td>
                          )}
                          {visibleCols.actions && <td className="search-cell-action rtable-actions">{openLink(head)}</td>}
                        </tr>
                        {/* Every occurrence of one rule in one file used to be its
                            own full-width table row holding nothing but "Line 34",
                            so a 4-occurrence group cost five rows and pushed real
                            findings off screen. The lines are now one indented row
                            of individually-clickable line links under the header. */}
                        {lines.length > 0 && (
                          <tr className="search-occurrence-row rtable-sub">
                            <td colSpan={visibleColCount}>
                              <span className="search-occurrence-line">
                                <TooltipProvider delayDuration={200}>
                                  {lines.map((finding) => (
                                    <Tooltip key={`${finding.scan_id}:${finding.id}`}>
                                      <TooltipTrigger asChild>
                                        <button
                                          type="button"
                                          className="search-occurrence"
                                          aria-label={findingActionLabel(finding)}
                                          onClick={(event) => { event.stopPropagation(); setSelectedFinding(finding); }}
                                        >
                                          {finding.start_line ? `Line ${finding.start_line}` : findingLocationParts(finding).file}
                                        </button>
                                      </TooltipTrigger>
                                      {/* The pill stays short ("Line 34"), so keyboard
                                          and touch users need a deliberate route to the
                                          complete location. Focus/hover reveal it here;
                                          activating the pill opens quick look, where the
                                          same location is part of the dialog text. */}
                                      <TooltipContent side="top" collisionPadding={8} className="max-w-[min(32rem,calc(100vw-2rem))] whitespace-normal break-all leading-snug">
                                        {findingLocation(finding)}
                                      </TooltipContent>
                                    </Tooltip>
                                  ))}
                                </TooltipProvider>
                              </span>
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </DataTableShell>
          )}

          {/* Pagination — the window range lives in the toolbar meta; the nav
              carries only movement, so the matched total is never rendered twice. */}
          {total > 0 && (
            <ListFooter
              variant="toolbar"
              className="findings-pagination pt-3 border-t border-[var(--color-rule-faint)] justify-end"
              liveRange
              rangeText={<output className="text-xs font-semibold tabular-nums" aria-live="polite">Page {page}</output>}
              pagination={{
                'aria-label': 'Search result pagination',
                hasPrevious: page > 1,
                hasNext: state.data?.has_next === true,
                onPrevious: () => setPage(page - 1),
                onNext: () => setPage(page + 1),
                variant: 'outline',
              }}
            />
          )}
        </div>
      </div>

      {/* Quick Finding Detail Drawer */}
      <Sheet open={Boolean(selectedFinding)} onOpenChange={(open) => !open && setSelectedFinding(null)}>
        <SheetContent side="right" className="w-full sm:max-w-md overflow-y-auto space-y-4" aria-label="Finding detail preview">
          {selectedFinding && (
            <>
              <SheetHeader>
                <div className="flex items-center gap-2">
                  <span className={`severity ${selectedFinding.severity} text-xs px-2 py-0.5 rounded font-semibold`}>
                    {selectedFinding.severity}
                  </span>
                  {selectedFinding.rule_id && selectedFinding.rule_id !== findingDisplayTitle(selectedFinding) && (
                    <Badge variant="outline" className="text-xs font-mono">
                      {selectedFinding.rule_id}
                    </Badge>
                  )}
                </div>
                <SheetTitle className="text-base mt-2">{findingDisplayTitle(selectedFinding)}</SheetTitle>
                <SheetDescription className="font-mono text-xs text-[var(--color-ink-soft)]">
                  {findingLocation(selectedFinding)}
                </SheetDescription>
              </SheetHeader>

              <div className="space-y-3 pt-2">
                <div>
                  <h4 className="text-xs font-semibold text-[var(--color-ink-faint)]">Diagnostic message</h4>
                  <p className="mt-1 text-xs text-[var(--color-ink)] leading-relaxed bg-[var(--color-surface-muted)] p-3 rounded-[var(--radius-sm)]">
                    {stripMessagePrefix(selectedFinding)}
                  </p>
                </div>

                {selectedFinding.remediation && (
                  <div>
                    <h4 className="text-xs font-semibold text-[var(--color-ink-faint)]">Remediation guidance</h4>
                    <p className="mt-1 text-xs text-[var(--color-accent-strong)] leading-relaxed bg-[var(--color-accent-soft)] p-3 rounded-[var(--radius-sm)] font-mono">
                      {selectedFinding.remediation}
                    </p>
                  </div>
                )}

                <div className="pt-2 flex flex-col gap-2">
                  <Button
                    onClick={() => {
                      const sid = selectedFinding.scan_id;
                      setSelectedFinding(null);
                      go({ page: 'scan', id: sid });
                    }}
                    className="w-full gap-2 bg-[var(--color-accent)] text-[var(--color-accent-ink)]"
                  >
                    <ExternalLink className="h-4 w-4" /> Open Full Scan Report
                  </Button>
                </div>
              </div>
            </>
          )}
        </SheetContent>
      </Sheet>
    </div>
  );
}
