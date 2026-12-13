import { useEffect, useRef, useState } from 'react';
import { api } from '../api';
import { streamEvents } from '../session';
import type { AnalyzerRun, Finding, Scan } from '../types';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { SEVERITY_LABELS, analyzerName, count, date, elapsed, findingLocation, scanStateDisplay } from '../lib/format';
import { analyzerStatusLabels, eventCopy, isTerminalScanState, latestAnalyzerCompletions, effectiveLiveState, liveHeadline, severityTotalsSoFar, stageLabels, type ScanEvent } from '../lib/scanEvents';
import { bandFor, coverageFromRuns, coveragePartial, coverageText, gradeExplanation, riskGrade, riskScore, severityCountsOf } from '../lib/risk';
import { useLoad } from '../hooks/useLoad';
import { useTicker } from '../hooks/useTicker';
import { ErrorPanel, Loading, SeverityCounts } from '../components/ui';
import { SkeletonLines } from '../components/skeletons';
import { ReportView } from './report/ReportView';
import { PRReport } from './report/PRReport';
import { pushNotification } from '../lib/notifications';
import { analyzerMeta, categoryColor, CATEGORY_LABELS, FINDING_CATEGORY_LABELS } from '../lib/analyzerCatalog';
import { useReducedMotion } from '../hooks/useReducedMotion';
import { Button } from '../components/ui/button';
import { GradeTile } from '../components/GradeTile';
import { PageHeader } from '../components/PageHeader';
import { SkeletonCards } from '../components/skeletons';
import { CategoryBars, SeverityDonut } from '../components/viz/Charts';
import { AlertOctagon, Gauge, RotateCcw, ShieldCheck, Sparkles, Repeat2, Cpu } from 'lucide-react';

export type { ScanEvent } from '../lib/scanEvents';

/** Pushes "Scan completed · big-monorepo (standard)" to the notification
 *  center; falls back to the profile alone when the workspace can't load. */
function announceCompleted(current?: Scan | null) {
  const push = (name?: string) => {
    const what = [name, current?.profile ? `${current.profile} scan` : 'scan'].filter(Boolean).join(' · ');
    try { pushNotification({ title: 'Scan completed', message: `${what.charAt(0).toUpperCase()}${what.slice(1)} finished`, kind: 'success' }); } catch { /* storage unavailable */ }
  };
  if (!current?.workspace_id) { push(); return; }
  api.workspace(current.workspace_id).then((work) => push(work?.name), () => push());
}

export function ScanPage({ id, go, notify }: { id: string; go?: (r: Route) => void; notify: (n: Notice) => void }) {
  const scan = useLoad((signal) => api.scan(id, { signal }), [id]);
  const [events, setEvents] = useState<ScanEvent[]>([]);
  const eventSeq = useRef(0);
  const [streamState, setStreamState] = useState<'connecting' | 'live' | 'reconnecting'>('connecting');
  const [streamAttempts, setStreamAttempts] = useState(0);
  // Cancel in-flight guard: a second click while the request is out would
  // otherwise surface the server's 409 as an error toast for a normal race.
  const [cancelling, setCancelling] = useState(false);
  const [rerunning, setRerunning] = useState(false);
  const scanState = scan.data?.state;
  // The completion notice names the project, not a raw scan id prefix.
  const scanRef = useRef(scan.data);
  scanRef.current = scan.data;
  const scanReload = scan.reload;
  // A scan that answers NOT_FOUND is gone for good (pruned, or a stale deep link);
  // the live stream and its scanReload loop must stop instead of retrying forever.
  // useLoad errors are strings like "SCAN_NOT_FOUND: Scan was not found."
  const scanMissing = !!scan.error && scan.error.includes('NOT_FOUND');
  useEffect(() => {
    if (scanMissing) return;
    if (scanState && isTerminalScanState(scanState)) {
      setStreamState('live');
      return;
    }
    let abort: AbortController | undefined; let retry: number | undefined;
    // Set once the effect is torn down: an aborted stream fires no further
    // events, but the guard makes cleanup authoritative so a straggler
    // rejection can never schedule one more reconnect (or reload).
    let disposed = false;
    // Set on `connected`: the very next event starts the server's history
    // replay, so it replaces the list instead of appending to it. Without
    // this, every reconnect (including the undefined -> actual scan state
    // transition right after first load) appends a second copy of replayed
    // history and double-counts every analyzer's findings.
    let replaceNext = false;
    const receive = (type: string, raw: string) => {
      try {
        const envelope = JSON.parse(raw) as { type?: string; data?: Record<string, unknown> };
        const data = (envelope.data ?? envelope) as Omit<ScanEvent, 'type' | 'at'>;
        const next: ScanEvent = { ...data, type: envelope.type ?? type, at: Date.now(), seq: eventSeq.current++ };
        setEvents((old) => { if (replaceNext) { replaceNext = false; return [next]; } return [...old.slice(-31), next]; });
        setStreamState('live');
        if (next.type === 'scan.completed') { announceCompleted(scanRef.current); void scanReload(); } else if (next.type === 'scan.cancelled') void scanReload();
      } catch { /* Invalid optional event payloads do not interrupt the scan. */ }
    };
    let attempt = 0;
    const connect = () => {
      if (disposed) return;
      setStreamState((state) => state === 'live' ? 'reconnecting' : state);
      // fetch carries the bearer header where EventSource cannot, so live
      // progress needs no ticket at all.
      abort = new AbortController();
      const signal = abort.signal;
      void streamEvents(`/api/v1/scans/${encodeURIComponent(id)}/events`, (type, raw) => {
        if (disposed) return;
        if (type === 'connected') {
          attempt = 0;
          setStreamAttempts(0);
          setStreamState('live');
          replaceNext = true;
          return;
        }
        receive(type, raw);
      }, signal).then(() => { if (!disposed) onDrop(); }, () => { if (!disposed) onDrop(); });
    };
    const onDrop = () => {
      if (disposed) return;
      setStreamState('reconnecting');
      attempt += 1;
      setStreamAttempts(attempt);
      const delay = Math.min(15_000, Math.round(1000 * Math.pow(1.5, attempt - 1)));
      retry = window.setTimeout(() => { void scanReload(); connect(); }, delay);
    };
    connect();
    return () => { disposed = true; abort?.abort(); if (retry) window.clearTimeout(retry); };
  }, [id, scanState, scanReload, scanMissing]);
  const current = scan.data;
  const terminal = current && isTerminalScanState(current.state);
  useTicker(!terminal);
  // Live totals come from analyzer completion events (deduped per analyzer)
  // because the scan record's summary fields only land when the scan
  // finalizes — until then they read as zeros.
  const completions = latestAnalyzerCompletions(events);
  const reportedFindings = [...completions.values()].reduce((acc, event) => acc + (event.findings ?? 0), 0);
  const liveSeverity = severityTotalsSoFar(events);
  const findingsSoFar = Math.max(current?.total_findings ?? 0, reportedFindings);
  async function cancel() {
    if (cancelling) return;
    setCancelling(true);
    try { await api.cancelScan(id); await scan.reload(); } catch (e) { notify({ kind: 'error', text: message(e) }); } finally { setCancelling(false); }
  }
  async function rerun() {
    if (!current?.workspace_id || rerunning) return;
    setRerunning(true);
    try {
      const next = await api.startScan(current.workspace_id, current.profile, current.snapshot?.target_url);
      if (go && next?.id) go({ page: 'scan', id: next.id });
    } catch (e) { notify({ kind: 'error', text: message(e) }); } finally { setRerunning(false); }
  }
  // A background reload (after suppress/restore) keeps the page mounted.
  if (scan.loading && !scan.data) return <div className="page scan-page" aria-busy="true"><SkeletonCards count={1} variant="metric" /><SkeletonLines lines={6} /></div>;
  if (scan.error && !scan.data) return <div className="page"><PageHeader title={scanMissing ? 'Scan not found' : 'Scan unavailable'} /><ErrorPanel error={scan.error} retry={scanMissing ? undefined : scan.reload} actions={go && <>
    <Button size="sm" onClick={() => go({ page: 'home' })}>Back to overview</Button>
    <Button variant="outline" size="sm" onClick={() => go({ page: 'workspaces' })}>Workspaces</Button>
  </>} /></div>;
  if (!current) return <div className="page"><Loading /></div>;
  const live = !terminal;
  /** Diff scans (PR scans included) are judged by their verdict, not by the
   *  head side's whole-file severity mix, which counts Existing findings too. */
  const diffScan = current.kind === 'diff';
  const diffVerdict = diffScan ? current.diff_verdict : undefined;
  // The badge follows the event log: analyzers running means "Running", not
  // the stale "Preparing" the last persisted state carried.
  const state = scanStateDisplay(live ? effectiveLiveState(events, current.state) : current.state);
  const counts = severityCountsOf(current);
  const total = current.total_findings ?? 0;
  const critical = counts.critical ?? 0;
  const score = riskScore(counts);
  const graded = current.state === 'completed' || current.state === 'completed_with_warnings';
  const localCheck = current.profile === 'local' && !diffScan;
  const grade = graded && total > 0 && !localCheck ? riskGrade(score) : null;
  // Zero findings only mean "all clear" when coverage was complete; a warned
  // scan (failed or degraded analyzers) must never present a clean bill.
  const incomplete = current.state === 'completed_with_warnings';
  /* The page title is the VERDICT and nothing else.
   *
   * It used to be `${band} — ${count} findings, ${critical} critical — coverage
   * incomplete` — 65 characters carrying three separate facts, which measured
   * at 28px while every other route's h1 measured 40px. The type had been
   * shrunk to make a sentence fit a title slot, and that is why this page was
   * the one place in the app where the h1 scale disagreed with itself.
   *
   * So the three facts go where each of them belongs, and none of them is
   * lost:
   *   verdict → the h1            "Critical risk"   (matches the grade tile
   *                                 beside it, so the eye reads them as one)
   *   counts  → `.scan-hero-stats` "2,899 findings · 50 critical"
   *   caveat  → `.scan-hero-caveat`, beside the counts
   * A title is a label. Three facts in one is a sentence wearing a label's
   * clothes, and it is why this h1 was a different size from all twelve others.
   *
   * THE CAVEAT IS NOT OPTIONAL, and moving it is where this change could have
   * quietly cost the page its honesty. Two different states need two different
   * qualifications, and each was previously welded onto the end of the title:
   *   completed_with_warnings → "coverage incomplete" (analyzers failed/degraded)
   *   interrupted             → "partial results below" (the scan was killed)
   * A first pass at this split kept only the first and dropped the second,
   * which is precisely the regression the "partial results below" assertion
   * exists to catch: an interrupted scan that looks identical to a finished one
   * invites the reader to treat half a scan as the whole thing. So `caveat` is
   * derived from the state, and neither state reaches a rendered page without
   * its qualification.
   */
  const interrupted = current.state === 'interrupted';
  const verdict = live
    ? liveHeadline(events, current.state)
    : current.state === 'failed' ? 'Scan failed'
      : current.state === 'cancelled' ? 'Scan cancelled'
        : interrupted ? 'Scan interrupted'
          : diffScan ? DIFF_HEADLINES[diffVerdict ?? ''] ?? 'Diff scanned'
          : total === 0
            ? incomplete ? 'No findings' : current.profile === 'local' ? 'No local findings' : 'All clear'
            : localCheck ? 'Local security findings' : bandFor(riskGrade(score)).label;
  /* Real counts, still exact. `count()` formats 2899 as "2,899" for reading;
     the aria-label keeps the raw digits so assistive tech is not read a
     comma-separated number one character at a time. */
  const stats: string[] = total === 0 || diffScan ? [] : [`${count(total)} ${total === 1 ? 'finding' : 'findings'}`];
  if (critical > 0 && !diffScan) stats.push(`${count(critical)} critical`);
  const statsLabel = stats.join(', ');
  const caveat = interrupted ? 'partial results below' : incomplete ? 'coverage incomplete' : '';
  const runs = current.analyzer_runs ?? [];
  const coverage = coverageFromRuns(runs);
  const explanation = graded && grade && !diffScan ? gradeExplanation(counts, coverage) : null;
  /** Card accent follows the worst finding on the page: danger > warning > success > neutral. */
  const heroTone = live ? 'live' : diffVerdict ? DIFF_TONES[diffVerdict] : critical > 0 || (counts.high ?? 0) > 0 ? 'danger' : (counts.medium ?? 0) > 0 || incomplete ? 'warning' : total === 0 ? 'success' : 'neutral';
  const startedText = date(current.started_at);
  const durationText = elapsed(current.started_at, current.finished_at);
  return <div className="page scan-page">
    <header className="scan-hero" data-tone={heroTone}>
      <div className="scan-hero-main">
        <div className="scan-hero-title-row" title={explanation ?? undefined}>
          {diffVerdict && !live
            ? <GradeTile grade={null} placeholder={diffVerdict === 'pass' ? '✓' : diffVerdict === 'block' ? '✕' : '!'} tone={diffVerdict === 'pass' ? 'clear' : 'warning'} size="lg" className="scan-grade scan-grade-clear" />
            : localCheck && graded && total > 0
            ? <GradeTile grade={null} placeholder="!" tone="warning" size="lg" className="scan-grade" />
            : graded && grade
            ? <GradeTile grade={grade} size="lg" flip className={`scan-grade${coveragePartial(coverage) ? ' grade-provisional' : ''}`} />
            : current.state === 'failed' || current.state === 'cancelled'
              ? <GradeTile grade={null} placeholder="✕" tone="warning" size="lg" className="scan-grade scan-grade-clear" />
            : incomplete
              ? <GradeTile grade={null} placeholder="!" tone="warning" size="lg" className="scan-grade scan-grade-clear" />
              : <GradeTile grade={null} placeholder="✓" tone="clear" size="lg" className="scan-grade scan-grade-clear" />}
          <div className="scan-hero-copy">
            <h1 className="page-title">{verdict}</h1>
            {/* The counts and the qualification the old headline carried, as
                their own line. Rendered when there is anything to say — a clean
                zero-finding scan shows "All clear" alone rather than "0 findings
                · coverage complete". */}
            {(stats.length > 0 || caveat) && (
              <p className="scan-hero-stats" role="group" aria-label={[statsLabel, caveat].filter(Boolean).join(', ')}>
                {stats.length > 0 && <span aria-hidden="true">{stats.join(' · ')}</span>}
                {caveat && <span className="scan-hero-caveat">{caveat}</span>}
              </p>
            )}
            <p className="scan-hero-meta">
              {/* The scan's identity rides the meta line under the verdict,
                  not an eyebrow above it (54): profile, outcome, then times. */}
              <span className={`scan-state-badge variant-${state.variant}`}>{state.label}</span>
              <span>{current.profile === 'local' ? 'Secrets and static security only' : (current.profile || 'Unknown') + ' profile'}</span>
              <span>Started {startedText}</span>
              <span aria-hidden="true">·</span>
              <span>{live ? `elapsed ${durationText}` : durationText}</span>
              {runs.length > 0 && <>
                <span aria-hidden="true">·</span>
                <span>{coverageText(coverage!)}</span>
              </>}
            </p>
            {/* The reason a scan failed or warned must survive outside the
                live panel — "no eligible inputs" scans fail instantly, so
                their explanation would otherwise never be seen here. */}
            {explanation && <p className="scan-hero-explain sr-only">{explanation}</p>}
            {terminal && current.error_summary && (
              <p className="scan-hero-reason" role="note">{current.error_summary}</p>
            )}
          </div>
        </div>
        {live && <div className="scan-hero-progress"><ScanProgressBar scan={current} events={events} /></div>}
      </div>
      <div className="scan-hero-side">
        {/* The green .live skin belongs to streaming; a finished report is quiet —
            "Saved report" must not glow green over a critical-risk headline. */}
        <span className={`stream-state${terminal ? '' : ` ${streamState}`}`} aria-live="polite">
          <i aria-hidden="true" />
          {terminal ? 'Saved report' : streamState === 'live' ? 'Live updates' : streamState === 'reconnecting' ? `Reconnecting${streamAttempts > 1 ? ` (try ${streamAttempts})` : ''}` : 'Connecting'}
        </span>
        <div className="scan-hero-actions">
          {live && (
            <Button variant="destructive" size="sm" onClick={cancel} disabled={cancelling}>
              {cancelling ? 'Cancelling…' : 'Cancel scan'}
            </Button>
          )}
          {go && current.workspace_id && (
            <Button variant="outline" size="sm" onClick={() => go({ page: 'workspace', id: current.workspace_id })}>
              Workspace
            </Button>
          )}
        </div>
      </div>
    </header>
    {live && <section className="progress-layout">
      <ScanStageList scan={current} events={events} />
      <aside className="scan-side" aria-busy={!terminal ? 'true' : 'false'}>
        <div className="scan-side-head">
          <h2 className="scan-metric"><span className="scan-metric-value">{count(findingsSoFar)}</span> <span className="scan-metric-label">{findingsSoFar === 1 ? 'finding' : 'findings'} so far</span></h2>
        </div>
        <SeverityCounts counts={liveSeverity} pending={completions.size === 0} />
        <LiveAnalyzerStrip runs={current.analyzer_runs} events={events} />
        {current.error_summary && <div className="inline-warning">{current.error_summary}</div>}
      </aside>
    </section>}
    {terminal && total > 0 && !diffScan && !localCheck && <section className="analysis-verdict verdict-card" data-tone={heroTone} aria-label="Verdict">
      <div className="verdict-distro">
        <h2 className="sr-only">Findings by severity</h2>
        <div className="verdict-distro-donut"><SeverityDonut counts={counts} size={132} /></div>
        <ul className="verdict-bars">
          {(['critical', 'high', 'medium', 'low', 'info'] as const).map((sev) => {
            const value = counts[sev] ?? 0;
            const pct = total > 0 ? Math.max(value > 0 ? 2 : 0, Math.round((value / total) * 100)) : 0;
            return <li key={sev} className={`verdict-bar-row ${value === 0 ? 'is-zero' : ''}`}>
              <span className="verdict-bar-label"><i className={`sev-dot sev-${sev}`} aria-hidden="true" />{SEVERITY_LABELS[sev]}</span>
              <span className="verdict-bar-count">{count(value)}</span>
              <span className="verdict-bar-track" role="img" aria-label={`${value} ${sev} ${value === 1 ? 'finding' : 'findings'}`}>
                <i className={`verdict-bar-fill sev-${sev}`} aria-hidden="true" style={{ width: `${pct}%` }} />
              </span>
            </li>;
          })}
        </ul>
      </div>
      <dl className="verdict-stats">
        <div className="verdict-stat" title={RISK_SCORE_TOOLTIP}><dt><Gauge className="verdict-stat-icon" aria-hidden="true" />Risk score</dt><dd>{score}<span className="verdict-stat-note"> band {bandFor(riskGrade(score)).range}</span></dd></div>
        <div className="verdict-stat" title={VERDICT_TRIO_TOOLTIP}><dt><Sparkles className="verdict-stat-icon" aria-hidden="true" />New</dt><dd>{current.new_count ?? 0}</dd></div>
        <div className="verdict-stat" title={VERDICT_TRIO_TOOLTIP}><dt><ShieldCheck className="verdict-stat-icon" aria-hidden="true" />Fixed</dt><dd>{current.fixed_count ?? 0}</dd></div>
        <div className="verdict-stat" title={VERDICT_TRIO_TOOLTIP}><dt><Repeat2 className="verdict-stat-icon" aria-hidden="true" />Persistent</dt><dd>{Math.max(0, total - (current.new_count ?? 0))}</dd></div>
        <div className="verdict-stat"><dt><Cpu className="verdict-stat-icon" aria-hidden="true" />Analyzers ran</dt><dd>{coverage ? `${coverage.succeeded} of ${coverage.total}` : '—'}</dd></div>
      </dl>
    </section>}
    {terminal && total > 0 && !diffScan && !localCheck && <ScanFacets scanId={id} />}
    {current.state === 'failed' && <section className="scan-failed-panel" role="alert">
      <AlertOctagon className="scan-failed-icon" aria-hidden="true" />
      <div className="scan-failed-copy">
        <h2>Nothing was graded</h2>
      </div>
      {current.workspace_id && <Button size="sm" onClick={() => void rerun()} disabled={rerunning}><RotateCcw className="mr-1.5 h-4 w-4" aria-hidden="true" />{rerunning ? 'Starting…' : 'Re-run'}</Button>}
    </section>}
    {terminal && !diffScan && (current.fixed_count ?? 0) > 0 && (current.state === 'completed' || current.state === 'completed_with_warnings'
      ? <WhatChanged scanId={id} fixedCount={current.fixed_count ?? 0} />
      : current.state === 'cancelled' || current.state === 'interrupted'
        ? <CancelledDiffNote fixedCount={current.fixed_count ?? 0} state={current.state} />
        : null)}
    {terminal && (diffScan
      ? graded && <PRReport scan={current} notify={notify} go={go} runs={current.analyzer_runs ?? []} onCountsChanged={() => { void scanReload(); }} />
      : <ReportView scanId={id} notify={notify} go={go} runs={current.analyzer_runs ?? []} onCountsChanged={() => { void scanReload(); }} />)}
  </div>;
}

/** Hero headline and card tone per diff verdict. */
const DIFF_HEADLINES: Record<string, string> = { pass: 'Pass', warn: 'Warn', block: 'Block', incomplete: 'Incomplete' };
const DIFF_TONES: Record<string, string> = { pass: 'success', warn: 'warning', block: 'danger', incomplete: 'warning' };

/** Stripe/Linear bento progress: 4px height card, shimmer indeterminate 1.6s, spring determinate width, success/danger terminal. */
function ScanProgressBar({ scan, events }: { scan: Scan; events: ScanEvent[] }) {
  const terminal = isTerminalScanState(scan.state);
  const liveDone = new Set(events.filter((event) => ['analyzer.completed', 'analyzer.failed', 'analyzer.skipped'].includes(event.type)).map((event) => event.analyzer_id ?? event.name));
  const runs = scan.analyzer_runs ?? [];
  const total = runs.length || undefined;
  const doneFromRuns = runs.filter((run) => run.status !== 'running' && run.status !== 'pending').length;
  const done = terminal ? total ?? 1 : Math.max(doneFromRuns, liveDone.size) || undefined;
  let state = 'indeterminate';
  let percent: number | undefined;
  if (terminal) { state = scan.state === 'failed' ? 'failed' : 'done'; percent = 100; }
  else if (total && done !== undefined) { state = 'determinate'; percent = Math.min(100, Math.round((done / total) * 100)); }
  const label = percent !== undefined ? `Scan progress: ${percent}%` : 'Scan in progress';
  return <div className={`scan-progress-card ${state}`} aria-hidden={false}>
    <div className={`scan-progress ${state}`} role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent ?? undefined} aria-busy={!terminal}>
      {/* scaleX, never width: the fill is a transform of a full-width bar (10a). */}
      <i className="progress-fill" style={percent !== undefined ? ({ transform: `scaleX(${percent / 100})`, willChange: 'transform' } as never) : undefined} />
    </div>
    {percent !== undefined && <span className="scan-progress-meta" style={{ fontVariantNumeric: 'tabular-nums' } as never}>{percent}%</span>}
  </div>;
}

/** A completed scan is stated, not celebrated: the drafted sheet carries no
 *  confetti. The old 12-dot burst lived here. */

/** Live per-analyzer pills grouped by category with colored left border per category, stagger fadeIn. */
export function LiveAnalyzerStrip({ runs, events }: { runs?: AnalyzerRun[]; events: ScanEvent[] }) {
  // Latest outcome per analyzer from the live log, so a pill never reads
  // "Running" after the event list already said it finished or failed.
  const live = new Map<string, { status: string; message?: string }>();
  for (const event of events) {
    const id = event.analyzer_id ?? event.name;
    if (!id) continue;
    if (event.type === 'analyzer.started') live.set(id, { status: 'running' });
    else if (event.type === 'analyzer.completed') live.set(id, { status: 'succeeded' });
    else if (event.type === 'analyzer.failed') live.set(id, { status: 'failed', message: event.error });
    else if (event.type === 'analyzer.skipped') live.set(id, { status: 'skipped', message: event.message });
  }
  const completions = latestAnalyzerCompletions(events);
  const pills = runs?.length
    ? runs.map((run) => {
      const seen = live.get(run.analyzer_id);
      return seen && (run.status === 'running' || run.status === 'pending') ? { id: run.analyzer_id, status: seen.status, message: seen.message ?? run.message } : { id: run.analyzer_id, status: run.status, message: run.message };
    })
    : [...live.entries()].map(([id, seen]) => ({ id, status: seen.status, message: seen.message }));
  const reduced = useReducedMotion();
  if (!pills.length) return null;
  const grouped = new Map<string, typeof pills>();
  for (const p of pills) {
    const cat = analyzerMeta(p.id)?.category ?? 'other';
    const arr = grouped.get(cat) ?? [];
    arr.push(p);
    grouped.set(cat, arr);
  }
  return <div className="live-analyzers-grouped" role="group" aria-label="Analyzer progress">
    {[...grouped.entries()].map(([cat, items], gIdx) => (
      <div key={cat} className="live-category" style={{ borderLeftColor: categoryColor(cat as never) } as never}>
        <span className="live-category-label" style={{ borderLeftColor: categoryColor(cat as never) } as never}>{CATEGORY_LABELS[cat as never] ?? cat}</span>
        <ul className="live-analyzers" aria-label={`${cat} analyzers`}>
          {items.map((pill, pIdx) => {
            const skipped = pill.status === 'skipped';
            const failed = pill.status === 'failed';
            const found = pill.status === 'succeeded' ? completions.get(pill.id)?.findings : undefined;
            return <li key={pill.id} title={skipped || failed ? (pill.message || (skipped ? 'Skipped — no applicable files or not enabled for this profile' : 'Failed')) : undefined} className={reduced ? '' : 'live-pill-enter'} style={reduced ? undefined : { animationDelay: `${(gIdx * items.length + pIdx) * 40}ms`, willChange: 'transform, opacity' } as never}>
              <span className="badge"><i className="category-dot" style={{ background: categoryColor((analyzerMeta(pill.id)?.category ?? 'security') as never) } as never} aria-hidden="true" />{analyzerName(pill.id)}</span>
              <span className={`state ${pill.status}`}>{analyzerStatusLabels[pill.status] ?? pill.status}</span>
              {found !== undefined && <span className="pill-count">{count(found)} {found === 1 ? 'finding' : 'findings'}</span>}
              {skipped && <span className="text-xs" style={{ color: 'var(--color-ink-faint)', marginLeft: '4px' }} role="note">skipped: {pill.message || 'no applicable files'}</span>}
              {failed && pill.message && <span className="text-xs" style={{ color: 'var(--color-danger)', marginLeft: '4px' }} role="note">{pill.message}</span>}
            </li>;
          })}
        </ul>
      </div>
    ))}
    <div className="category-dots" aria-hidden="true">{[...grouped.keys()].map((cat) => <i key={cat} className="category-dot" style={{ background: categoryColor(cat as never) } as never} title={cat} />)}</div>
  </div>;
}

const FIXED_VISIBLE_LIMIT = 10;
const mediumTime = new Intl.DateTimeFormat(undefined, { timeStyle: 'medium' });

/** Hover explainers for the verdict stat trio and the weighted risk score. */
const VERDICT_TRIO_TOOLTIP = 'New = found for the first time in this scan · Fixed = gone since the previous completed scan · Persistent = carried over';
const RISK_SCORE_TOOLTIP = 'Weighted: critical ×10, high ×5, medium ×2, low ×1 · A 0–4, B 5–19, C 20–49, D 50+';

function WhatChanged({ scanId, fixedCount }: { scanId: string; fixedCount: number }) {
  const fixed = useLoad((signal) => api.fixedFindings(scanId, { signal }), [scanId]);
  const header = <header className="what-changed-header"><div><h2>What changed</h2><p>Fixed since the previous scan</p></div></header>;
  if (fixed.loading) return <section className="what-changed what-changed-loading" aria-busy="true">{header}<SkeletonLines lines={2} /></section>;
  if (fixed.error || !fixed.data?.comparison_available) return null;
  const list = fixed.data.fixed ?? [];
  const total = fixed.data.total_fixed ?? fixedCount;
  const visible = list.slice(0, FIXED_VISIBLE_LIMIT);
  const rest = list.slice(FIXED_VISIBLE_LIMIT);
  return <section className="what-changed"><header className="what-changed-header"><div><h2>What changed</h2><p>Fixed since the previous scan</p></div><p className="what-changed-headline"><strong>{total}</strong> {total === 1 ? 'finding' : 'findings'} fixed</p></header><ul className="what-changed-list">{visible.map((finding) => <FixedRow finding={finding} key={finding.id || finding.fingerprint} />)}</ul>{rest.length > 0 && <details className="what-changed-more"><summary>+{rest.length} more fixed</summary><ul className="what-changed-list">{rest.map((finding) => <FixedRow finding={finding} key={finding.id || finding.fingerprint} />)}</ul>{total > list.length && <p className="what-changed-note">Showing the top {list.length} of {total} fixed findings.</p>}</details>}</section>;
}

function FixedRow({ finding }: { finding: Finding }) {
  return <li className="what-changed-row"><span className={`severity ${finding.severity}`}>{finding.severity}</span><span className="what-changed-rule">{finding.title ?? finding.rule_id ?? 'Finding'}</span><code>{findingLocation(finding)}</code><span className="badge">{analyzerName(finding.analyzer_id)}</span></li>;
}

/**
 * A cancelled/interrupted scan still reports fixed_count from whatever ran, but
 * "13 findings fixed" would be a lie — engines that never ran did not fix anything.
 * The diff gets no panel and no /fixed fetch; this muted note keeps the number honest.
 */
function CancelledDiffNote({ fixedCount, state }: { fixedCount: number; state: string }) {
  const reason = state === 'interrupted' ? 'interrupted' : 'cancelled';
  return <section className="what-changed-cancelled">
    <p role="note" style={{ margin: 0, color: 'var(--color-ink-soft)', fontSize: 'var(--text-sm)' } as never}>
      {count(fixedCount)} {fixedCount === 1 ? 'finding' : 'findings'} no longer detected — but this scan was {reason}, so some analyzers never ran; {fixedCount === 1 ? 'it' : 'these'} may reappear.
    </p>
  </section>;
}

function ScanStageList({ scan, events }: { scan: Scan; events: ScanEvent[] }) {
  const journey = events.filter((event) => event.type !== 'scan.started');
  const fallback = scan.state === 'queued' ? 'Waiting for the scan to begin.' : scan.state === 'interrupted' ? 'Scan interrupted before every analyzer finished.' : stageLabels[scan.state] ?? 'Working';
  const entries = journey.length ? journey : [{ type: 'scan.stage', stage: fallback, at: Date.now() } as ScanEvent];
  const active = !isTerminalScanState(scan.state) ? entries.at(-1) : undefined;
  const status = active ? `Latest: ${eventCopy(active)}` : scan.state === 'interrupted' ? 'Scan interrupted — completed checks are still available.' : scan.state.replaceAll('_', ' ');
  const reduced = useReducedMotion();
  const terminal = isTerminalScanState(scan.state);
  // On completed/failed scans the status line just repeats the page title's
  // outcome; interrupted keeps it — it carries the "partial report saved" note.
  const showStatus = !terminal || scan.state === 'interrupted';
  return <section className="stage-list"><header><div><h2>{terminal ? 'How the analysis ran' : 'What is happening now'}</h2></div><span>{entries.length} update{entries.length === 1 ? '' : 's'}</span></header>{showStatus && <p className={`flow-now ${active ? 'active' : ''}`} role="status" aria-live="polite"><i aria-hidden="true" />{status}</p>}<ol className="scan-flow" tabIndex={0} role="region" aria-label="Scan progress events">{entries.map((event, index) => { const state = event.type.includes('failed') ? 'failed' : event.type.includes('completed') ? 'done' : event.type.includes('cancelled') ? 'interrupted' : index === entries.length - 1 && !isTerminalScanState(scan.state) ? 'current' : ''; return <li className={`${state} ${reduced ? '' : 'stage-enter'}`} key={event.seq ?? `${event.type}-${event.at}`} style={reduced ? undefined : { animationDelay: `${index * 40}ms`, willChange: 'transform, opacity' } as never}><i className={`flow-marker flow-marker-spring ${state === 'current' ? 'current' : ''}`} aria-hidden="true" style={reduced ? undefined : { willChange: 'transform' } as never} /><div><strong>{eventCopy(event)}</strong><small style={{ fontVariantNumeric: 'tabular-nums' } as never}>{mediumTime.format(event.at)}</small></div></li>; })}</ol></section>;
}

/** Where the findings cluster: category and tool bars from the findings
 *  endpoint's facets. Clicking a bar applies that filter to the report below. */
function ScanFacets({ scanId }: { scanId: string }) {
  const facets = useLoad((signal) => api.findings(scanId, { page: '1', page_size: '1' }, { signal }).then((page) => page.facets ?? null), [scanId]);
  const toRows = (map?: Record<string, number>, label?: (key: string) => string) => Object.entries(map ?? {}).filter(([, v]) => v > 0).sort((a, b) => b[1] - a[1]).slice(0, 8).map(([name, value]) => ({ name: label ? label(name) : name, key: name, value }));
  const categories = toRows(facets.data?.category, (key) => FINDING_CATEGORY_LABELS[key] ?? key);
  const tools = toRows(facets.data?.analyzer, analyzerName);
  if (facets.loading) return <div className="bento scan-facets"><div className="span-6"><SkeletonCards count={1} variant="chart" /></div><div className="span-6"><SkeletonCards count={1} variant="chart" /></div></div>;
  if (!categories.length && !tools.length) return null;
  const apply = (key: 'category' | 'analyzer', value: string) => {
    const query = new URLSearchParams(window.location.search);
    query.set(key, value);
    query.delete('page');
    window.history.replaceState(null, '', `${window.location.pathname}?${query.toString()}${window.location.hash}`);
    window.dispatchEvent(new PopStateEvent('popstate'));
    document.querySelector('.report')?.scrollIntoView({ block: 'start' });
  };
  return <div className="bento scan-facets">
    {categories.length > 0 && <article className="viz-card span-6" aria-label="Findings by category">
      <header><h3>Categories</h3><span className="viz-card-chip">{categories.length}</span></header>
      <CategoryBars items={categories} onSelect={(name) => { const row = categories.find((c) => c.name === name); if (row) apply('category', row.key); }} />
    </article>}
    {tools.length > 0 && <article className="viz-card span-6" aria-label="Findings by tool">
      <header><h3>Tools</h3><span className="viz-card-chip">{tools.length}</span></header>
      <CategoryBars items={tools} tone="var(--color-ink-soft)" onSelect={(name) => { const row = tools.find((t) => t.name === name); if (row) apply('analyzer', row.key); }} />
    </article>}
  </div>;
}
