import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '../api';
import type { RecentScanItem, Scan, Severity, Workspace } from '../types';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { compactRelativeTime, count, date, languageNames, preciseDate, relativeTime, scanStateDisplay } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { useDebouncedValue } from '../hooks/useDebouncedValue';
import { Empty, ErrorPanel, PrivacyNotice } from '../components/ui';
import { Button } from '../components/ui/button';
import { SkeletonCards, SkeletonLines, SkeletonTable } from '../components/skeletons';
import { ConfirmationDialog } from '../components/dialogs';
import { WorkspaceTemplates } from '../components/WorkspaceTemplates';
import { PageHeader } from '../components/PageHeader';
import { PathCopy } from '../components/PathCopy';
import { ScanActionDropdown } from '../components/ScanActionDropdown';
import { RowMenu } from '../components/RowMenu';
import { RootMissingBadge, rootProblemDescription } from '../components/RootMissingBadge';
import { FolderIcon, ScanIcon } from '../components/icons';
import { Activity, AlertTriangle, CalendarDays, ChevronRight, Clock3, FolderCheck, FolderOpen, FolderPlus, Wrench } from 'lucide-react';
import { StatTile } from '../components/viz/StatTile';
import { Sparkline } from '../components/viz/Sparkline';
import { Ring } from '../components/viz/Ring';
import { SEVERITY_COLOR, SEVERITY_ORDER, trendPointsFromScans } from '../lib/chartData';
import { isActiveScanState } from '../lib/scanEvents';
import { GRADE_BANDS, bandFor, coverageText, gradeDepth, riskGrade, riskScore, severityCountsOf } from '../lib/risk';
import { GradeTile } from '../components/GradeTile';
import { ListFooter } from '../components/ListFooter';
import { DataPanel } from '../components/DataPanel';

const FEED_LIMIT = 12;
const LEDGER_PAGE_SIZE = 25;
const LEDGER_STORAGE_KEY = 'bluntcode.homeLedgerPage';

/** The ledger page the user last viewed, or 1 when storage is empty, unreadable, or garbage. */
function readStoredLedgerPage(): number {
  try {
    const raw = localStorage.getItem(LEDGER_STORAGE_KEY);
    const n = raw ? Number(raw) : 1;
    return Number.isInteger(n) && n >= 1 ? n : 1;
  } catch {
    return 1;
  }
}

/** Short date for the cancelled-scan fallback note ("showing 15 Sep 2026 results"). */
const shortDateFmt = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });

function shortDate(value?: string | null): string | null {
  if (!value) return null;
  const time = new Date(value).getTime();
  if (Number.isNaN(time)) return null;
  return shortDateFmt.format(time);
}

/**
 * The scan whose findings are a workspace's current risk: the latest scan when it
 * finished cleanly, otherwise the newest scan that actually completed. The API
 * supplies `last_completed_scan` only when the newest run was cancelled/interrupted,
 * so a good completed report isn't hidden behind a dead run's "—" grade. When the
 * fallback is used the row says so (`superseded`) and the state badge stays honest
 * about the cancelled run; workspaces with no completed scan at all stay ungraded.
 */
function riskScanOf(workspace: Workspace): { scan?: Scan; superseded: boolean } {
  const latest = workspace.latest_scan;
  if (latest && (latest.state === 'completed' || latest.state === 'completed_with_warnings')) {
    return { scan: latest, superseded: false };
  }
  const completed = workspace.last_completed_scan;
  if (completed && findingsAreFinal(completed.state)) return { scan: completed, superseded: true };
  return { superseded: false };
}

type FeedFilter = 'all' | 'running' | 'completed' | 'warnings';

/** States whose totals are final; anything else never finished counting, so no number is honest yet. */
function findingsAreFinal(state?: string): boolean {
  return state === 'completed' || state === 'completed_with_warnings';
}

/** Tab label for a feed filter; the empty state reuses it so its quote matches the buttons. */
function feedFilterLabel(filter: FeedFilter): string {
  if (filter === 'all') return 'All';
  if (filter === 'warnings') return 'Warnings';
  return filter.charAt(0).toUpperCase() + filter.slice(1);
}

export function HomePage({ go, onAdd, notify }: { go: (r: Route) => void; onAdd: () => void; notify: (n: Notice) => void }) {
  const [ledgerPage, setLedgerPage] = useState(readStoredLedgerPage);
  const [ledgerFilter, setLedgerFilter] = useState('');
  const debouncedLedgerSearch = useDebouncedValue(ledgerFilter.trim(), 280);
  // A new (settled) search starts from page 1. Adjusted during render rather
  // than in an effect so it never fires on mount and clobbers the restored page.
  const [ledgerSearchBasis, setLedgerSearchBasis] = useState(debouncedLedgerSearch);
  if (ledgerSearchBasis !== debouncedLedgerSearch) {
    setLedgerSearchBasis(debouncedLedgerSearch);
    setLedgerPage(1);
  }
  const loadWorkspacesPage = useCallback(
    (signal: AbortSignal) =>
      api.workspacesPage({
        page: ledgerPage,
        page_size: LEDGER_PAGE_SIZE,
        sort: 'findings',
        order: 'desc',
        search: debouncedLedgerSearch || undefined,
      }, { signal }),
    [ledgerPage, debouncedLedgerSearch],
  );
  const workspaces = useLoad(loadWorkspacesPage, [loadWorkspacesPage]);
  const riskiestWorkspace = useLoad(
    () => api.workspacesPage({ page: 1, page_size: 1, sort: 'findings', order: 'desc' }),
    [],
  );
  const workspaceItems = workspaces.data?.items ?? [];
  const workspaceTotal = workspaces.data?.total ?? workspaceItems.length;
  const ledgerSearchActive = ledgerFilter.trim() !== '';
  const ledgerHasPrev = ledgerPage > 1;
  const ledgerHasNext = workspaces.data?.has_next === true;
  const tools = useLoad(api.tools, []);
  const [feedOffset, setFeedOffset] = useState(0);
  const loadRecent = useCallback((signal: AbortSignal) => api.recentScans({ limit: FEED_LIMIT, offset: feedOffset }, { signal }), [feedOffset]);
  const recent = useLoad(loadRecent, [loadRecent]);
  const stats = useLoad(api.stats, []);
  const byDay = stats.data?.scans_by_day ?? [];

  const scans = recent.data?.scans ?? [];
  const summary = recent.data?.summary;
  const feedHasMore = recent.data?.has_more === true;
  const readyTools = tools.data?.filter((tool) => tool.ready).length ?? 0;
  const totalTools = tools.data?.length ?? 0;

  const [pickingFolder, setPickingFolder] = useState(false);
  const [feedFilter, setFeedFilter] = useState<FeedFilter>('all');

  useEffect(() => {
    if (workspaceTotal > 0 && ledgerPage > 1 && (ledgerPage - 1) * LEDGER_PAGE_SIZE >= workspaceTotal) {
      const maxPage = Math.max(1, Math.ceil(workspaceTotal / LEDGER_PAGE_SIZE));
      setLedgerPage(maxPage);
    }
  }, [ledgerPage, workspaceTotal]);

  useEffect(() => {
    try {
      localStorage.setItem(LEDGER_STORAGE_KEY, String(ledgerPage));
    } catch { /* ignore */ }
  }, [ledgerPage]);

  const setFeedFilterAndReset = (next: FeedFilter) => {
    setFeedFilter(next);
    setFeedOffset(0);
  };

  // First run = stats report zero workspaces and no activity (don't flash empty before stats loads).
  const firstRun = stats.data?.workspaces === 0
    && !workspaces.loading
    && !stats.loading
    && !workspaces.error
    && !stats.error
    && !(recent.data?.scans?.length);

  const fleetVerdict = useMemo(() => {
    const s = stats.data?.findings?.severity;
    if (!s) return null;
    const counts: Record<Severity, number> = {
      critical: s.critical ?? 0,
      high: s.high ?? 0,
      medium: s.medium ?? 0,
      low: s.low ?? 0,
      info: s.info ?? 0,
    };
    const tallied = counts.critical + counts.high + counts.medium + counts.low + counts.info;
    const total = stats.data?.findings?.total ?? 0;
    const score = riskScore(counts);
    const scanned = stats.data?.scanned_workspaces ?? 0;
    const partialScans = stats.data?.partial_assessments ?? 0;
    const lastFinished = stats.data?.last_assessment_at ?? null;
    return {
      counts,
      score,
      grade: riskGrade(score),
      scanned,
      totalFindings: tallied > 0 ? tallied : total,
      partialScans,
      lastFinished,
    };
  }, [stats.data]);

  const verdict = fleetVerdict;

  // ── The verdict: one score from the latest completed scan of each workspace ──
  // (When the newest run was cancelled/interrupted, the newest scan that actually
  // completed stands in — see riskScanOf — so a good report still grades the board.)
  const ledgerBase = useMemo(() => {
    return workspaceItems.map((workspace) => {
      const { scan: current, superseded } = riskScanOf(workspace);
      const score = current ? riskScore(severityCountsOf(current)) : null;
      const coverage = workspace.assessment_coverage ?? (workspace.latest_scan?.id === current?.id ? workspace.latest_scan_coverage : undefined);
      const partial = !!current && !!coverage && (coverage.failed > 0 || coverage.warned > 0);
      return { workspace, current, superseded, score, total: current?.total_findings ?? 0, coverage, partial };
    });
  }, [workspaceItems]);

  // ── The ledger: server-ranked page (findings desc); the server's search (name, path, language) is the only filter ──
  const ledgerRows = useMemo(() => {
    const scored = ledgerBase.filter((row) => row.score !== null);
    const unscored = ledgerBase
      .filter((row) => row.score === null)
      .sort((a, b) => a.workspace.name.localeCompare(b.workspace.name));
    return [...scored, ...unscored];
  }, [ledgerBase]);

  const feedRows = useMemo(() => {
    return scans.filter((scan) => {
      if (feedFilter === 'running') return isActiveScanState(scan.state);
      if (feedFilter === 'completed') return scan.state === 'completed';
      if (feedFilter === 'warnings') return scan.state === 'completed_with_warnings' || scan.state === 'failed' || scan.state === 'cancelled' || scan.state === 'interrupted';
      return true;
    });
  }, [scans, feedFilter]);

  // ── The header's single primary action ──
  // "Run scan" targets the riskiest workspace we know about (top of the ledger
  // ranking). When nothing is graded yet it falls back to the first workspace —
  // an unscanned workspace is exactly the one that needs a scan — and when the
  // workspace list itself is unavailable, to the most recently scanned one from
  // the activity feed. ScanActionDropdown owns the confirm-first flow, the
  // profile picker, and the pentest entries, so the old action wall collapses
  // into one split button plus this page's real secondary, "Add workspace".
  const scanTarget = useMemo(() => {
    const top = riskiestWorkspace.data?.items?.[0];
    if (top) {
      const { scan: current } = riskScanOf(top);
      if (current) return { id: top.id, name: top.name, profile: top.default_profile };
    }
    const scored = ledgerBase.filter((row) => row.score !== null);
    if (scored[0]) return { id: scored[0].workspace.id, name: scored[0].workspace.name, profile: scored[0].workspace.default_profile };
    const first = workspaceItems[0];
    if (first) return { id: first.id, name: first.name, profile: first.default_profile };
    const latest = scans[0];
    if (latest) return { id: latest.workspace_id, name: latest.workspace_name || undefined, profile: undefined };
    return null;
  }, [riskiestWorkspace.data, ledgerBase, workspaceItems, scans]);

  async function handlePickFolder() {
    if (pickingFolder) return;
    setPickingFolder(true);
    try {
      const result = await api.selectFolder();
      if (!result.cancelled && result.path) {
        const created = await api.createWorkspace({ root_path: result.path });
        notify({ kind: 'info', text: `Added workspace "${created.name}"` });
        go({ page: 'workspace', id: created.id });
      }
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setPickingFolder(false);
    }
  }

  if (firstRun) {
    return (
      <div className="page board-page">
        <PageHeader
          title="Overview"
        />

        {/* One primary on the screen: the empty card owns the call to action, so
            the header no longer repeats the same two buttons above it. */}
        <Empty
          title="Point Blunt Code at a project"
          icon={<FolderIcon />}
          tone="positive"
          action={
            <div className="flex flex-wrap items-center justify-center gap-3">
              <Button onClick={onAdd}>Add your first workspace</Button>
              <Button variant="outline" onClick={() => void handlePickFolder()} disabled={pickingFolder}>
                <FolderOpen className="mr-1.5 h-4 w-4" />
                {pickingFolder ? 'Opening…' : 'Browse folder…'}
              </Button>
            </div>
          }
        >
          Pick any folder on this computer. Blunt Code looks for secrets, vulnerable dependencies, and risky code — locally, without touching your files.
          <br />
          <span className="mt-2 inline-flex flex-wrap items-center justify-center gap-x-2 gap-y-1 text-xs text-[var(--color-ink-faint)]" role="group" aria-label="Getting started: add a workspace, run a scan, review findings">
            <span>1. Add a workspace</span>
            <span aria-hidden="true">→</span>
            <span>2. Run a scan</span>
            <span aria-hidden="true">→</span>
            <span>3. Review findings</span>
          </span>
        </Empty>

        <PrivacyNotice />
        <WorkspaceTemplates onUseTemplate={onAdd} />
      </div>
    );
  }

  const activeScans = summary?.active_scans ?? 0;
  const verdictTallied = !!verdict && verdict.scanned > 0;
  const statsFailed = !!stats.error && !stats.data;
  const verdictUnavailable = statsFailed || (!stats.loading && !verdict);
  // The workspace list failed to load: ledger rows are unavailable.
  const boardFailed = !!workspaces.error && !workspaces.data;
  const statsWorkspaceTotal = stats.data?.workspaces ?? workspaceTotal;
  const ledgerMaxPage = workspaceTotal <= 0 ? 1 : Math.max(1, Math.ceil(workspaceTotal / LEDGER_PAGE_SIZE));
  const ledgerRangeStart = workspaceItems.length === 0 ? 0 : (ledgerPage - 1) * LEDGER_PAGE_SIZE + 1;
  const ledgerRangeEnd = (ledgerPage - 1) * LEDGER_PAGE_SIZE + workspaceItems.length;

  return (
    <div className="page board-page">
      <PageHeader
        title="Overview"
        badge={activeScans > 0 ? (
          <span className="board-live">
            <i className="board-live-dot" aria-hidden="true" />
            {activeScans} scan{activeScans === 1 ? '' : 's'} running
          </span>
        ) : undefined}
        actions={
          scanTarget ? (
            <>
              {/*
                The page's ONE primary: run a scan on the riskiest workspace.
                The split-button's overflow carries the profiles and pentest
                entries; the confirm-first dialog survives inside it.
              */}
              <ScanActionDropdown
                workspaceId={scanTarget.id}
                workspaceName={scanTarget.name}
                defaultProfile={scanTarget.profile}
                size="default"
                go={go}
                notify={notify}
                onScanStarted={workspaces.reload}
              />
              <Button variant="outline" onClick={onAdd}>
                <FolderPlus className="mr-1.5 h-4 w-4" />
                Add workspace
              </Button>
            </>
          ) : (
            // No scan target at all (workspace list failed with no feed history):
            // adding a workspace becomes the forward action.
            <Button onClick={onAdd}>
              <FolderPlus className="mr-1.5 h-4 w-4" />
              Add workspace
            </Button>
          )
        }
      />

      {/* ── Verdict: how risky is the code right now ──
          Always visible. This panel is the entire reason the board exists — the
          grade, the hero count and the severity tally together answer "how bad
          is it and where do I start" — and it used to sit behind a collapsed
          <details> labelled "Current assessment details and severity
          distribution". A dashboard whose only verdict is one click away is a
          dashboard that shows four metric cards and a table, which is exactly
          what the rest of this screen already is. So the panel is on the page;
          the tallies stay in their own disclosure inside it. */}
      {stats.loading || workspaces.loading ? (
        <div className="board-verdict-loading"><SkeletonCards count={1} variant="metric" /></div>
      ) : (
        /* data-focus="hero" is the opt-in hook for the ONE raised surface a
           page gets. It was painted with the same recipe as the analyzer
           strip three panels below it, so the answer to "how risky is my
           code" had no advantage over a status footer. Enforceable in the
           markup: one data-focus per route. */
        <section className="board-verdict" data-focus="hero" aria-label="Current risk across your workspaces">
          {/* One head line answers "how bad is it" — grade tile, then the hero
              count — instead of the old three-column strip where the grade
              occupied its own 90px-tall bordered column and pushed the
              composition bar into a card three times the height of its content. */}
          <div className="verdict-head">
            <div
              className="verdict-grade"
              data-grade={verdictTallied && verdict ? verdict.grade : 'none'}
              title="Weighted risk score: critical ×10, high ×5, medium ×2, low ×1"
              role="img"
              aria-label={verdictTallied && verdict
                ? `Grade ${verdict.grade}, ${bandFor(verdict.grade).label.toLowerCase()}, score ${verdict.score}. Grade bands: ${GRADE_BANDS.map((band) => `${band.grade} ${band.range}`).join(', ')}.`
                : statsFailed ? 'Grade unavailable: global overview could not be loaded.'
                  : boardFailed ? 'Grade unavailable: your workspaces could not be loaded.'
                    : 'Not graded yet: no completed scans.'}
            >
              {verdictUnavailable
                ? <GradeTile grade={null} placeholder="!" tone="warning" size="xl" className="verdict-letter" />
                : <GradeTile grade={verdictTallied && verdict ? verdict.grade : null} size="xl" flip className="verdict-letter" />}
              {/* The grade owns the color; its label and band range stay neutral ink. */}
              <span className="verdict-grade-text" aria-hidden="true">
                <span className="verdict-bandlabel">{verdictTallied && verdict && <>{bandFor(verdict.grade).label}.</>}</span>
                <span className="verdict-score">
                  {verdictTallied && verdict ? (
                    <>score <strong className="tabular-nums">{verdict.score}</strong></>
                  ) : statsFailed ? 'grade unavailable' : boardFailed ? 'grade unavailable' : (
                    'not graded yet'
                  )}
                </span>
                {verdictTallied && verdict && (
                  <span className="verdict-bandrange">band {verdict.grade} · {bandFor(verdict.grade).range}</span>
                )}
              </span>
            </div>

            <div className="verdict-main">
                      {verdictTallied && verdict ? (
                // The one hero number on the page.
                //
                // This was a single <p> holding the number, the word "findings"
                // and the sentence "across the latest completed scans of 10
                // workspaces", with `.verdict-hero` set to
                // `align-items: baseline`. All three therefore sat on ONE
                // baseline: the rendered page read `5740findings across the
                // latest completed scans of 10 workspaces.`, with the
                // largest number in the app butted against a paragraph and no
                // space between them. A flex baseline does not make a 72px
                // number and 16px prose coexist — it forces the prose down to
                // the big number's baseline, which is the collision.
                //
                // So the number and its unit are one block (a figure, baseline-
                // aligned with each other) and the scope sentence is a separate
                // line beneath it. The measurement is now the first line of the
                // panel and the qualification is the second, which is also how
                // a caption should read.
                //
                // The hidden sentence is load-bearing and was not optional. Putting
                // two things on two lines means the whitespace between them
                // collapses (a flex container ignores whitespace-only text), so
                // the accessible name went from one sentence to the three
                // fragments "21" / "findings" / "across the latest completed
                // scan of 1 workspace." — no word boundaries at all. One
                // visually hidden sentence, visible children aria-hidden, gives
                // assistive tech a single clean sentence and costs the sighted
                // reader nothing. (It was an aria-label, which a <p> may not
                // carry: axe aria-prohibited-attr.)
                <p className="verdict-hero">
                  <span className="sr-only">{`${verdict.totalFindings} finding${verdict.totalFindings === 1 ? '' : 's'} across the latest completed scan${verdict.scanned === 1 ? '' : 's'} of ${verdict.scanned} workspace${verdict.scanned === 1 ? '' : 's'}.`}</span>
                  <span className="verdict-hero-figure" aria-hidden="true">
                    <span className="verdict-hero-num tabular-nums">{verdict.totalFindings}</span>
                    <span className="verdict-hero-unit">finding{verdict.totalFindings === 1 ? '' : 's'}</span>
                  </span>
                  <span className="verdict-hero-ctx" aria-hidden="true" title={`Latest completed scan of ${verdict.scanned} workspace${verdict.scanned === 1 ? '' : 's'}`}>
                    <FolderCheck className="h-3.5 w-3.5" /> {verdict.scanned} workspace{verdict.scanned === 1 ? '' : 's'}
                  </span>
                </p>
              ) : (
                <p className="verdict-line">
                  {statsFailed ? (
                    <>Couldn't load the global overview. Nothing is lost — try again from your browser.</>
                  ) : workspaces.error ? (
                    <>Couldn't load your workspaces. Nothing is lost. Use "Try again" in the panel below to reload the board.</>
                  ) : workspaceTotal > 0 ? (
                    <>No completed scans yet; run a scan to grade your code.</>
                  ) : (
                    <>Add a workspace to start grading your code.</>
                  )}
                </p>
              )}
              {boardFailed && verdictTallied && verdict && (
                <p className="verdict-line">
                  Couldn&apos;t load your workspaces. Nothing is lost. Use &quot;Try again&quot; in the panel below to reload the board.
                </p>
              )}
            </div>

            {/* The page's one outbound action, and it names the SPECIFIC next
                step rather than offering a place to go. "Explore findings"
                told the user where the button was; "Fix the 15 criticals" tells
                them what to do, and leads with the most severe band rather than
                the total, which is the number they could not act on. Falls
                through the bands in order so the wording always points at the
                worst thing present. */}
            {verdictTallied && verdict && verdict.totalFindings > 0 && (
              <div className="verdict-donut">
                <StaticSeverityDonut counts={verdict.counts} size={112} onSelect={(sev) => go({ page: 'search', q: `severity=${sev}` })} />
              </div>
            )}

            {verdictTallied && verdict && verdict.totalFindings > 0 && (
              <button
                type="button"
                className="verdict-explore"
                onClick={() => verdict && go({ page: 'search', q: nextStepQuery(verdict.counts) })}
              >
                {nextStepLabel(verdict.counts)}
                <ChevronRight className="h-3 w-3" aria-hidden="true" />
              </button>
            )}
          </div>

          {verdictTallied && verdict && verdict.partialScans > 0 && (
            <p className="verdict-caveat" title="Some analyzers did not finish; those grades reflect only what completed.">
              <AlertTriangle className="h-3.5 w-3.5" aria-hidden="true" />
              <span>Partial coverage</span>
              <b className="tabular-nums">{verdict.partialScans}/{verdict.scanned}</b>
            </p>
          )}

          {verdictTallied && verdict && (
            <SeverityTally counts={verdict.counts} total={verdict.totalFindings} />
          )}

          {/* Without the workspace list these would be invented zeros
              ("Workspaces scanned 0 of 0"), so a failed load shows none. */}
          {!boardFailed && !statsFailed && <div className="verdict-tiles stat-tiles" role="group" aria-label="Scan activity at a glance">
            {/* Active scans deliberately absent: the header's live pill already
                carries that count, and a count must never appear twice. */}
            <StatTile
              icon={CalendarDays}
              value={summary?.scans_last_7d ?? 0}
              label="Scans · 7 days"
              extra={byDay.length ? <Sparkline values={byDay.map((d) => d.total)} width={64} height={24} label={`Scans per day, last 7 days: ${byDay.map((d) => d.total).join(', ')}`} /> : undefined}
            />
            <StatTile
              icon={FolderCheck}
              value={verdict ? `${verdict.scanned}/${statsWorkspaceTotal}` : '—'}
              label="Scanned"
              title={verdict ? `${verdict.scanned} of ${statsWorkspaceTotal} workspaces have a completed scan` : 'Overview unavailable'}
              extra={verdict && verdict.scanned > 0 ? <Ring value={verdict.scanned} max={statsWorkspaceTotal} size={36} stroke={4} label={`${verdict.scanned} of ${statsWorkspaceTotal} workspaces scanned`}><span /></Ring> : undefined}
            />
            <StatTile icon={Clock3} value={verdict?.lastFinished ? compactRelativeTime(verdict.lastFinished) : '—'} label="Last scan" title={verdict?.lastFinished ? preciseDate(verdict.lastFinished) : undefined} />
            <StatTile
              icon={Wrench}
              value={tools.error || tools.loading ? '—' : `${readyTools}/${totalTools}`}
              label="Tools ready"
              // A tools-endpoint outage used to render as "0/0 · warning" — a
              // scan-health signal indistinguishable from real tool failures.
              title={tools.error ? 'Tool status unavailable — the tools endpoint did not answer' : undefined}
              tone={tools.error ? undefined : totalTools ? (readyTools === totalTools ? 'ok' : readyTools === 0 ? 'warn' : undefined) : undefined}
              extra={!tools.error && readyTools > 0 ? <Ring value={readyTools} max={totalTools} size={36} stroke={4} tone="var(--color-success)" label={`${readyTools} of ${totalTools} optional tools ready`}><span /></Ring> : undefined}
            />
          </div>}
        </section>
      )}

      {/* No metric strip. The four cards that used to sit here each restated a
          number the verdict panel already shows — "Workspaces assessed 17 / 18"
          against the rail's "Workspaces scanned 17 of 18", "Critical + high 1768"
          against the tally's Critical 65 / High 1703 — and worst of all
          "Incomplete assessments 7" against the caveat's "6 of 17 scanned
          workspaces ran with partial analyzer coverage". Two different counts
          for what reads as one condition, two rows apart, is worse than saying
          it once: the reader cannot tell whether to trust either.

          The verdict is now the single place the board's numbers live. */}

      {/* ── Two questions side by side: where is the risk · what happened lately ── */}
      <div className="board-columns">
        <DataPanel
          panelClassName="board-panel board-ledger"
          titleId="ledger-heading"
          title="Workspace assessments"
          headerActions={(workspaceTotal > 0 || ledgerFilter.trim() !== '') ? (
            <label className="board-filter">
              <span className="sr-only">Filter workspaces by name, path, or language</span>
              <input
                type="search"
                placeholder="Filter workspaces…"
                value={ledgerFilter}
                onChange={(e) => setLedgerFilter(e.target.value)}
              />
            </label>
          ) : undefined}
          footer={(
            <ListFooter
              rangeText={workspaceTotal > 0 ? (
                workspaceItems.length === 0
                  ? <>No rows on page {ledgerPage} of {ledgerMaxPage} (total {workspaceTotal}).</>
                  : (
                    <>
                      Showing {ledgerRangeStart}–{ledgerRangeEnd} of {workspaceTotal} by risk
                      {debouncedLedgerSearch ? ` (matching “${debouncedLedgerSearch}”)` : ''}
                    </>
                  )
              ) : undefined}
              pagination={workspaceTotal > 0 && ledgerMaxPage > 1 ? {
                'aria-label': 'Workspace assessments pagination',
                hasPrevious: ledgerHasPrev,
                hasNext: ledgerHasNext,
                busy: workspaces.loading,
                onPrevious: () => setLedgerPage((p) => Math.max(1, p - 1)),
                onNext: () => setLedgerPage((p) => p + 1),
                currentPage: ledgerPage,
                pageCount: ledgerMaxPage,
                variant: 'ghost',
              } : null}
              actions={(
                <Button variant="ghost" size="sm" onClick={() => go({ page: 'workspaces' })}>
                  All workspaces <ChevronRight className="ml-0.5 h-3.5 w-3.5" />
                </Button>
              )}
            />
          )}
        >
          {workspaces.loading ? (
            <SkeletonTable rows={5} cols={4} className="board-skeleton" />
          ) : workspaces.error ? (
            <ErrorPanel error={workspaces.error} retry={workspaces.reload} />
          ) : !ledgerSearchActive && !ledgerBase.length && workspaceTotal === 0 ? (
            <Empty
              title="No workspaces yet"
              icon={<FolderIcon />}
              action={<Button variant="outline" onClick={onAdd}>Add workspace</Button>}
            >
              Choose a folder. Blunt Code never changes your source files.
            </Empty>
          ) : !ledgerRows.length && ledgerSearchActive ? (
            <div className="board-empty-filter">
              <p>No workspaces match “{ledgerFilter.trim()}”.</p>
              <Button variant="ghost" size="sm" onClick={() => setLedgerFilter('')}>Clear filter</Button>
            </div>
          ) : !ledgerRows.length ? (
            <div className="board-empty-filter">
              <p>No workspaces on page {ledgerPage}.</p>
              <Button variant="ghost" size="sm" onClick={() => setLedgerPage(1)}>Go to first page</Button>
            </div>
          ) : (
            <div className="ledger-scroll" tabIndex={-1}>
              <ol className="ledger-list">
                {ledgerRows.map((row) => (
                  <LedgerRow
                    key={row.workspace.id}
                    workspace={row.workspace}
                    score={row.score}
                    go={go}
                    notify={notify}
                    onRemoved={workspaces.reload}
                  />
                ))}
              </ol>
            </div>
          )}
        </DataPanel>

        {/* The activity column is a stack, not a lone panel. The feed API serves a
            fixed ten most-recent rows while the ledger beside it lists every
            workspace, so at 18 workspaces the two columns differ by ~1,100px of
            height. `align-items: stretch` makes both columns end on the same line
            (they are halves of one question and should not ragged-edge), and this
            wrapper gives the short one something real to hold in the space the
            stretch now owns: the analyzer-readiness strip, which used to run
            full-width at the very bottom of the page, below the fold on this
            screen, where it was the least connected thing on it. */}
        <div className="board-side">
          <DataPanel
            panelClassName="board-panel board-activity"
            titleId="activity-heading"
            title={(
              <>
                <Activity className="h-4 w-4 text-[var(--color-accent)]" />
                What happened lately
              </>
            )}
            headerActions={scans.length > 0 ? (
              <div className="feed-filters" role="group" aria-label="Filter recent activity">
                {(['all', 'running', 'completed', 'warnings'] as FeedFilter[]).map((filter) => (
                  <button
                    key={filter}
                    type="button"
                    className={`feed-filter-btn ${feedFilter === filter ? 'active' : ''}`}
                    aria-pressed={feedFilter === filter}
                    onClick={() => setFeedFilterAndReset(filter)}
                  >
                    {feedFilterLabel(filter)}
                  </button>
                ))}
              </div>
            ) : undefined}
            footer={scans.length > 0 && !recent.loading && !recent.error ? (
              <ListFooter
                rangeText={(
                  <>
                    {(recent.data?.offset ?? 0) + 1}–{(recent.data?.offset ?? 0) + feedRows.length} of {summary?.scans_total ?? feedRows.length}{' '}
                    {feedFilter === 'all' ? 'scans' : `${feedFilterLabel(feedFilter).toLowerCase()} scans`}
                  </>
                )}
                pagination={{
                  'aria-label': 'Recent activity pagination',
                  hasPrevious: feedOffset > 0,
                  hasNext: feedHasMore,
                  onPrevious: () => setFeedOffset((o) => Math.max(0, o - FEED_LIMIT)),
                  onNext: () => setFeedOffset((o) => o + FEED_LIMIT),
                  variant: 'outline',
                }}
                actions={(
                  <Button variant="ghost" size="sm" onClick={() => go({ page: 'search' })}>
                    Search findings <ChevronRight className="ml-0.5 h-3.5 w-3.5" />
                  </Button>
                )}
              />
            ) : undefined}
          >
            {recent.loading ? (
              <div className="board-skeleton" role="status" aria-busy="true"><SkeletonLines lines={5} /></div>
            ) : recent.error ? (
              <ErrorPanel error={recent.error} retry={recent.reload} />
            ) : !scans.length ? (
              <Empty title="No scans yet" icon={<ScanIcon />}>
                Run a scan to follow what changed across your projects.
              </Empty>
            ) : !feedRows.length ? (
              <div className="board-empty-filter">
                <p>No scans matching the “{feedFilterLabel(feedFilter)}” filter.</p>
                <Button variant="ghost" size="sm" onClick={() => setFeedFilter('all')}>Show all activity</Button>
              </div>
            ) : (
              <>
                <TrendBars scans={feedRows} />
                <ol className="feed-list">
                  {feedRows.map((scan) => (
                    <FeedRow key={scan.id} scan={scan} go={go} />
                  ))}
                </ol>
              </>
            )}
          </DataPanel>

          <p className="board-foot-note px-1 text-sm text-[var(--color-ink-faint)]">
            Tools: <button type="button" className="text-button" onClick={() => go({ page: 'tools' })}>Manage optional analyzers</button>
            {tools.data && !tools.loading && !tools.error && (
              <span className="tabular-nums"> · {readyTools}/{totalTools} ready</span>
            )}
          </p>
        </div>
      </div>
    </div>
  );
}

/** The most severe band actually present, and the wording for the board's one
 *  outbound action. The user opened a risk board because something is wrong;
 *  telling them "2999 findings" is a total they cannot act on, so the action
 *  names the worst band and the action verb for it. Bands are walked in
 *  severity order, so a clean codebase still gets a truthful prompt. */
function worstBand(counts: Record<Severity, number>): Severity | null {
  for (const severity of SEVERITY_ORDER) {
    if ((counts[severity] ?? 0) > 0) return severity;
  }
  return null;
}

const BAND_VERB: Record<Severity, string> = {
  critical: 'Fix the',
  high: 'Review the',
  medium: 'Triage the',
  low: 'Skim the',
  info: 'Read the',
};

function nextStepLabel(counts: Record<Severity, number>): string {
  const worst = worstBand(counts);
  if (!worst) return 'No findings yet';
  const n = counts[worst] ?? 0;
  return `${BAND_VERB[worst]} ${count(n)} ${worst}`;
}

/** Pre-filters the findings search to the band the action promises, so the
 *  click lands on exactly what the label said it would. */
function nextStepQuery(counts: Record<Severity, number>): string | undefined {
  const worst = worstBand(counts);
  return worst ? `severity=${worst}` : undefined;
}

/** Static severity donut for the home verdict. Recharts animates every slice
 *  from empty whenever the fleet counts refresh, which made the composition
 *  visibly restart behind the same totals; this SVG renders only final
 *  geometry. Segments stay clickable and keyboard-operable. */
function StaticSeverityDonut({ counts, size = 112, onSelect }: { counts: Record<Severity, number>; size?: number; onSelect: (severity: Severity) => void }) {
  const total = SEVERITY_ORDER.reduce((sum, severity) => sum + (counts[severity] ?? 0), 0);
  if (total <= 0) return null;
  const stroke = 14;
  const radius = (size - stroke) / 2;
  const circumference = 2 * Math.PI * radius;
  const gap = total > 0 && SEVERITY_ORDER.filter((severity) => counts[severity] > 0).length > 1 ? 1.4 : 0;
  let offset = 0;
  const segments = SEVERITY_ORDER.filter((severity) => counts[severity] > 0).map((severity) => {
    const value = counts[severity] ?? 0;
    const length = Math.max(0, (value / total) * circumference - gap);
    const segment = { severity, value, length, offset };
    offset += (value / total) * circumference;
    return segment;
  });
  const label = `Severity breakdown: ${SEVERITY_ORDER.map((severity) => `${counts[severity] ?? 0} ${severity}`).join(', ')}`;

  return (
    <span className="home-severity-donut" style={{ width: size, height: size }}>
      <svg viewBox={`0 0 ${size} ${size}`} width={size} height={size} role="group" aria-label={label}>
        <circle cx={size / 2} cy={size / 2} r={radius} fill="none" stroke="var(--color-rule-faint)" strokeWidth={stroke} />
        {segments.map((segment) => (
          <g
            key={segment.severity}
            role="button"
            tabIndex={0}
            aria-label={`Show ${segment.value} ${segment.severity} findings`}
            onClick={() => onSelect(segment.severity)}
            onKeyDown={(event) => {
              if (event.key === 'Enter' || event.key === ' ') {
                event.preventDefault();
                onSelect(segment.severity);
              }
            }}
          >
            <circle
              cx={size / 2}
              cy={size / 2}
              r={radius}
              fill="none"
              stroke={SEVERITY_COLOR[segment.severity]}
              strokeWidth={stroke}
              strokeDasharray={`${segment.length} ${Math.max(0, circumference - segment.length)}`}
              strokeDashoffset={-segment.offset}
              transform={`rotate(-90 ${size / 2} ${size / 2})`}
            />
          </g>
        ))}
      </svg>
      <span className="viz-donut-center" aria-hidden="true"><b>{total}</b></span>
    </span>
  );
}

/** Global severity tally with drill-down into findings search.
 *  Segment widths are sqrt-scaled, not proportional. A real board here reads
 *  15 critical / 860 high / 1380 medium / 738 low — proportional, critical is
 *  half a percent of the ribbon, i.e. an invisible sliver beside a solid amber
 *  block. The chart then says "mostly fine" about a codebase with criticals in
 *  it, which is the one thing a risk board must never do. The sqrt curve (the
 *  same one TrendBars uses so one outlier scan cannot flatten the rest) keeps
 *  every non-zero band visible while still reading as composition, and the
 *  exact counts stay spelled out in the legend below. aria-label and title
 *  always carry the true numbers, so the geometry never becomes the data.
 */
function SeverityTally({ counts, total }: { counts: Record<Severity, number>; total: number }) {
  const present = SEVERITY_ORDER.filter((severity) => counts[severity] > 0);
  const label = `Current findings by severity: ${present.length ? present.map((severity) => `${counts[severity]} ${severity}`).join(', ') : 'none yet'}`;

  return (
    <div className="verdict-tally">
      {total > 0 && (
        <div className="severity-stack verdict-bar" role="img" aria-label={label} title={label}>
          {present.map((severity) => (
            <i
              key={severity}
              className={`seg-${severity}`}
              style={{ flexGrow: Math.sqrt(counts[severity]) }}
            />
          ))}
        </div>
      )}
      <ul className="verdict-legend">
        {SEVERITY_ORDER.map((severity) => (
          <li key={severity} className={counts[severity] > 0 ? severity : 'zero'}>
            <i className={`seg-${severity}`} aria-hidden="true" />
            <span className="capitalize">{severity}</span>
            <span className="legend-count tabular-nums">{counts[severity]}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

/** Honest micro-chart: findings per recent scan, oldest → newest. Follows the feed
 *  tab (unfinished scans have no total to chart — a bar for them would repeat the
 *  feed's "0 findings" lie), and heights use a sqrt scale so one outlier scan
 *  cannot flatten the rest onto the floor; titles keep the real totals. */
function TrendBars({ scans }: { scans: RecentScanItem[] }) {
  const points = trendPointsFromScans(scans.filter((scan) => findingsAreFinal(scan.state)));
  if (points.length < 2) return null;
  const max = Math.max(...points.map((point) => point.total), 1);
  const label = `Findings per recent scan, oldest to newest: ${points.map((point) => point.total).join(', ')}`;

  return (
    <div className="board-trend">
      <p className="board-trend-label">
        Findings per recent scan <span aria-hidden="true">· older → newer</span>
      </p>
      <div className="trend-bars" role="img" aria-label={label} title={label}>
        {points.map((point, index) => (
          <i
            key={index}
            style={{ height: `${Math.max(6, Math.round(Math.sqrt(point.total / max) * 100))}%` }}
            title={`${point.label}: ${point.total}`}
          />
        ))}
      </div>
    </div>
  );
}

function FeedRow({ scan, go }: { scan: RecentScanItem; go: (r: Route) => void }) {
  const timestamp = scan.finished_at ?? scan.started_at;
  // Scans that never finished have no real total — "0 findings" would read as
  // scanned-and-clean, so only final states show a number; unfinished rows carry
  // the state pill alone (a bare "—" reads like lost data).
  const findings = findingsAreFinal(scan.state) ? scan.total_findings ?? 0 : null;
  const state = scanStateDisplay(scan.state);

  return (
    <li className="feed-row">
      <button
        type="button"
        className="feed-workspace"
        onClick={() => go({ page: 'workspace', id: scan.workspace_id })}
        title={`Open ${scan.workspace_name || 'Workspace'}`}
      >
        <span className="truncate">{scan.workspace_name || 'Workspace'}</span>
      </button>
      <button
        type="button"
        className="feed-detail"
        onClick={() => go({ page: 'scan', id: scan.id })}
        title={`View scan results for ${scan.workspace_name || 'Workspace'}`}
      >
        <StateTag state={state} />
        {scan.profile && <span className="feed-profile">{scan.profile}</span>}
        <span className="feed-findings">
          <SeverityDots scan={scan} />
          {/* A failed/interrupted scan has no count — render the dash so the
              column still reads as data and the timestamp column never
              visually drifts between rows. */}
          <span className="feed-findings-text">
            {findings === null ? '—' : `${findings} ${findings === 1 ? 'finding' : 'findings'}`}
          </span>
        </span>
        <span className="feed-time" title={timestamp ? date(timestamp) : undefined}>
          {relativeTime(timestamp)}
        </span>
      </button>
    </li>
  );
}

function SeverityDots({ scan }: { scan: RecentScanItem }) {
  const counts: Array<[Severity, number | undefined]> = [
    ['critical', scan.critical_count],
    ['high', scan.high_count],
    ['medium', scan.medium_count],
    ['low', scan.low_count],
    ['info', scan.info_count]
  ];
  const present = counts.filter(([, count]) => (count ?? 0) > 0);
  if (!present.length) return null;

  return (
    <>
      <span className="severity-dots" aria-hidden="true">
        {present.map(([severity]) => (
          <i key={severity} className={severity} />
        ))}
      </span>
      <span className="sr-only">
        {' '}
        ({present.map(([severity, count]) => `${count} ${severity}`).join(', ')})
      </span>
    </>
  );
}

/** Ledger rows summarise detected languages as quiet text on the path line.
 *  They used to be three bordered chips (plus an overflow chip) in a column of
 *  their own — ~400px of pills, the widest thing in the row, sitting above the
 *  findings bar they were competing with. As plain text on the second line they
 *  cost nothing, and the full list stays in the title. */
function LedgerLanguages({ languages }: { languages?: string[] }) {
  if (!languages?.length) return <span className="muted">No languages detected</span>;
  const shown = languages.slice(0, 2);
  const rest = languages.slice(2);
  const all = languages.map((language) => languageNames[language] ?? language).join(', ');
  return (
    <span className="ledger-languages" title={`Detected languages: ${all}`}>
      {shown.map((language) => languageNames[language] ?? language).join(', ')}
      {rest.length > 0 && <span className="ledger-lang-more"> +{rest.length}</span>}
    </span>
  );
}

/** Short label for a scan state, used wherever a state repeats down a column
 *  of rows. "Completed with warnings" is the widest string in the feed and was
 *  printed in full on three of eleven rows; the dot already carries the
 *  variant, and the full label rides along in the title and the sr-only text so
 *  nothing is actually dropped. */
const SHORT_STATE: Record<string, string> = {
  completed_with_warnings: 'Warnings',
};

/** A status dot plus a compact label. Colour carries the variant, so a column
 *  of these reads as one quiet metadata strip instead of a stack of alarms.
 *
 *  The full label lives in `title` and nowhere else. An sr-only copy alongside
 *  the short word would make a screen reader announce the doubled
 *  "Warnings Completed with warnings", which is worse than either alone - the
 *  short word is already an accurate name for the state. */
function StateTag({ state }: { state: { label: string; variant: string } }) {
  return (
    <span className={`state-tag state-${state.variant}`} title={state.label}>
      <i aria-hidden="true" />
      {SHORT_STATE[state.label.toLowerCase().replaceAll(' ', '_')] ?? state.label}
    </span>
  );
}

/** Trajectory chip from the scan's comparison with its predecessor: neutral ink by
 *  design — the row's grade tile owns the color, and a green "improved" beside a
 *  red grade reads incoherent. The payload carries no predecessor severity
 *  counts, so "crossed a grade boundary" (the only case that would earn color)
 *  cannot be computed honestly; the chip stays monochrome and says what changed.
 * Hidden when the scan recorded neither count (older backends omit them). */
function DeltaChip({ scan }: { scan: Scan }) {
  const fixed = scan.fixed_count ?? 0;
  const fresh = scan.new_count ?? 0;
  if (fixed === 0 && fresh === 0) return null;
  const parts = [
    fixed > 0 ? `↓ ${fixed} fixed` : null,
    fresh > 0 ? `↑ ${fresh} new` : null,
  ].filter(Boolean).join(', ');

  return (
    <span
      className="ledger-delta"
      title="Since the previous completed scan"
    >
      {parts}
    </span>
  );
}

function LedgerRow({
  workspace,
  score,
  go,
  notify,
  onRemoved
}: {
  workspace: Workspace;
  score: number | null;
  go: (r: Route) => void;
  notify: (n: Notice) => void;
  onRemoved: () => void;
}) {
  const scan = workspace.latest_scan;
  // The row grades the newest scan that actually finished; `superseded` marks rows
  // where that is a stand-in for a cancelled/interrupted newest run.
  const { scan: current, superseded } = riskScanOf(workspace);
  const state = scanStateDisplay(scan?.state);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);

  async function remove() {
    setDeleting(true);
    try {
      await api.deleteWorkspace(workspace.id);
      setDeleteOpen(false);
      notify({ kind: 'info', text: 'Workspace removed from Blunt Code.' });
      onRemoved();
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setDeleting(false);
    }
  }

  const counts: Array<[Severity, number | undefined]> = [
    ['critical', current?.critical_count],
    ['high', current?.high_count],
    ['medium', current?.medium_count],
    ['low', current?.low_count],
    ['info', current?.info_count]
  ];
  const present = counts.filter(([, count]) => (count ?? 0) > 0);
  const total = current?.total_findings ?? present.reduce((sum, [, count]) => sum + (count ?? 0), 0);
  const breakdown = present.length ? present.map(([severity, count]) => `${count} ${severity}`).join(', ') : 'none';
  const grade = score !== null ? riskGrade(score) : null;
  // Loop 147 · how far into its band this score sits; null when ungraded.
  const depth = gradeDepth(score, grade);
  // The row's grade is only as strong as its scan: flag rows whose latest
  // scan lost analyzer runs, so "few findings" never reads as full assurance.
  const coverage = workspace.assessment_coverage ?? (workspace.latest_scan?.id === current?.id ? workspace.latest_scan_coverage : undefined);
  const partialCoverage = !!current && !!coverage && (coverage.failed > 0 || coverage.warned > 0);

  return (
    <li className="ledger-row" data-workspace-id={workspace.id} data-scored={score !== null || undefined} data-root-missing={workspace.root_missing || undefined}>
      {/* The grade tile and its score are one object: the letter answers "how
          bad", the number under it answers "how much of it". They used to live
          at opposite ends of the row (tile left, "6489 risk" chip right), so
          every row carried the same fact twice in two visual languages and the
          right edge stacked a second metadata cell beside the actions. */}
      <span className="ledger-grade-wrap">
        <GradeTile
          grade={grade}
          size="sm"
          className="ledger-grade"
          style={depth !== null ? ({ '--grade-depth': depth.toFixed(3) } as React.CSSProperties) : undefined}
        />
        {score !== null && (
          <span
            className="ledger-score tabular-nums"
            title="Weighted risk score: critical ×10, high ×5, medium ×2, low ×1"
          >
            {score}
          </span>
        )}
      </span>
      {grade && (
        <span className="sr-only">
          {bandFor(grade).label}, weighted score {score}.
        </span>
      )}

      <div className="ledger-identity">
        <button
          type="button"
          className="ledger-name"
          onClick={() => go({ page: 'workspace', id: workspace.id })}
        >
          {workspace.name}
        </button>
        <RootMissingBadge workspace={workspace} className="ledger-missing" />
        <span className="ledger-sub">
          <PathCopy path={workspace.root_path} />
          <LedgerLanguages languages={workspace.languages} />
        </span>
        {superseded && current && scan && (
          <small
            className="muted ledger-fallback-note"
            title={`Latest run ${state.label.toLowerCase()}${current.finished_at ? ` on ${date(current.finished_at)}` : ''}; grades come from the newest completed scan.`}
          >
            Latest scan {state.label.toLowerCase()}, showing {shortDate(current.finished_at) ?? 'earlier'} results
          </small>
        )}
      </div>

      <div className="ledger-mid">
        {current ? (
          <>
            {/* Bar on its own line, provenance underneath. They used to share
                one flex row with the count and the trajectory chip, which
                forced the whole cell wide enough for four inline items and
                pushed the row to three ragged lines. */}
            {/* Same sqrt scale as the board tally above: a workspace with 3
                criticals out of 1358 findings would draw critical as a
                2px sliver on a 330px track, so the row's one glance would say
                "fine" about the exact rows a user opens this board to find. */}
            <span className="severity-stack ledger-bar" role="img" aria-label={`Findings by severity: ${breakdown}`} title={breakdown}>
              {present.map(([severity, count]) => (
                <i key={severity} className={`seg-${severity}`} style={{ flexGrow: Math.sqrt(count ?? 0) }} />
              ))}
            </span>
            <span className="ledger-mid-meta">
              <span className="ledger-count tabular-nums">
                {total} {total === 1 ? 'finding' : 'findings'}
              </span>
              <DeltaChip scan={current} />
              {workspace.trend && workspace.trend.length >= 2 && (
                <Sparkline values={workspace.trend} width={56} height={18} label={`Findings over the last ${workspace.trend.length} completed scans: ${workspace.trend.join(', ')}`} />
              )}
              {partialCoverage && coverage && (
                <span
                  className="ledger-partial-badge"
                  title={`Partial coverage: ${coverageText(coverage)}. The grade reflects only what ran.`}
                >
                  partial
                </span>
              )}
            </span>
          </>
        ) : (
          <span className="ledger-never">
            {scan ? 'Scan ' + state.label.toLowerCase() : 'Never scanned'}
          </span>
        )}
      </div>

      <div className="ledger-meta">
        <span className="ledger-last">
          {scan ? (
            <>
              <StateTag state={state} />
              <small title={scan.finished_at ? date(scan.finished_at) : undefined}>
                {scan.finished_at ? relativeTime(scan.finished_at) : 'In progress'}
              </small>
            </>
          ) : (
            <small>No scans yet</small>
          )}
        </span>
      </div>

      <div className="ledger-actions">
        {/* The row's controls stay icon-sized: the header already carries the
            page's one primary "Run scan", so a column of full split-buttons
            down the ledger was the loudest thing on the board. The accessible
            names survive (sr-only label), and the confirm-first flow, profile
            picker, and pentest entries live on in the dropdown. Remove stays
            behind the RowMenu trigger with its confirmation dialog. */}
        <ScanActionDropdown
          workspaceId={workspace.id}
          workspaceName={workspace.name}
          defaultProfile={workspace.default_profile}
          size="icon"
          variant="ghost"
          go={go}
          notify={notify}
          onScanStarted={onRemoved}
          disabled={workspace.root_missing === true}
          disabledReason={workspace.root_missing ? rootProblemDescription(workspace) : undefined}
        />
        <RowMenu
          label={`More actions for ${workspace.name}`}
          items={[{ label: 'Remove workspace', tone: 'danger', onSelect: () => setDeleteOpen(true) }]}
        />
      </div>

      {deleteOpen && (
        <div className="ledger-confirm">
          <ConfirmationDialog
            title="Remove this workspace?"
            description="This removes the saved workspace, file rules, and local scan history from Blunt Code. Your project files will not be changed."
            confirmLabel="Remove workspace"
            busy={deleting}
            onCancel={() => setDeleteOpen(false)}
            onConfirm={remove}
          />
        </div>
      )}
    </li>
  );
}

