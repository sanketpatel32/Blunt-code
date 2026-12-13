import { Suspense, lazy, useEffect, useRef, useState, type ReactNode } from 'react';
import { type SeverityCountFields, coveragePartial, coverageText, gradeExplanation } from '../lib/risk';
import { ChevronDown } from 'lucide-react';
import { api } from '../api';
import { openSigned } from '../session';
import type { AnalyzerRun, RiskProfile, Scan } from '../types';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { analyzerName, date, findingLocation, isMissingToolMessage, languageColor } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { Empty, ErrorPanel, LanguageBadges, Loading } from '../components/ui';
import { ScanIcon } from '../components/icons';
import { SkeletonCards, SkeletonLines, SkeletonTable } from '../components/skeletons';
import { SeverityTrendSection } from '../components/SeverityTrendChart';
import { SuppressionsSection } from '../components/SuppressionsPanel';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs';
import { ConfirmationDialog } from '../components/dialogs';
import { HistoryTable } from './HistoryPage';
import { analyzerMeta, categoryColor, CATEGORY_LABELS } from '../lib/analyzerCatalog';
import { languageCoverageFromSnapshot, severityCountsFromSummary, sparkSeries, trendPointsFromScans, type LanguageCoverage } from '../lib/chartData';
import { useReducedMotion } from '../hooks/useReducedMotion';
import { Copy, Check, ShieldAlert, BarChart3, AlertTriangle, Layers, FileSearch, ShieldCheck, ArrowDown, ArrowUp, FileText, FileDown, Settings2, Eraser, Trash2, CalendarDays, Gauge, History } from 'lucide-react';
import { StatTile } from '../components/viz/StatTile';
import { SeverityBar } from '../components/viz/SeverityBar';
import { RowMenu, type RowMenuItem } from '../components/RowMenu';
import { ScanActionDropdown } from '../components/ScanActionDropdown';
import { PreScanSummary } from '../components/PreScanSummary';
import { PageHeader } from '../components/PageHeader';
import { GradeTile } from '../components/GradeTile';
import { FEATURES } from '../lib/features';
import { RootMissingBadge, rootProblemDescription, rootProblemLabel } from '../components/RootMissingBadge';

const AnalyticsCharts = lazy(() => import('../components/AnalyticsCharts').then((m) => ({ default: m.AnalyticsCharts })));
const DependencyGraph = lazy(() => import('../components/DependencyGraph').then((m) => ({ default: m.DependencyGraph })) );
const ComplianceMatrix = lazy(() => import('../components/ComplianceMatrix').then((m) => ({ default: m.ComplianceMatrix })) );

/** A scan only speaks for the workspace once it finished; everything else (cancelled, interrupted, queued, running) records zeros or unknowns. */
function isCompletedState(state?: string | null): boolean {
  return state === 'completed' || state === 'completed_with_warnings';
}

/** Completion timestamp for ordering; hostile timestamps order as "oldest" instead of throwing. */
function scanTime(scan: Scan): number {
  const time = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  return Number.isNaN(time) ? 0 : time;
}

/** C3 · the number is only useful once the math behind it is one hover away. */
const RISK_SCORE_EXPLAINER = 'Weighted risk score: critical ×10, high ×5, medium ×2, low · A 0–4, B 5–19, C 20–49, D 50+';
/** Matches the workspace-name limit the settings editor previously enforced silently. */
const WORKSPACE_NAME_MAX = 80;

function workspaceNameProblem(value: string): string {
  const name = value.trim();
  if (!name) return 'Enter a workspace name.';
  if ([...name].length > WORKSPACE_NAME_MAX) return `Keep the name to ${WORKSPACE_NAME_MAX} characters or fewer.`;
  return '';
}

export function WorkspacePage({ id, go, notify }: { id: string; go: (r: Route) => void; notify: (n: Notice) => void }) {
  const workspace = useLoad((signal) => api.workspace(id, { signal }), [id]);
  const scans = useLoad((signal) => api.scans(id, { signal }), [id]);
  const risk = useLoad((signal) => api.risk(id, { signal }), [id]);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [profile, setProfile] = useState('standard');
  const [editing, setEditing] = useState(false);
  const [nameDraft, setNameDraft] = useState('');
  const [profileDraft, setProfileDraft] = useState('standard');
  const [trustDraft, setTrustDraft] = useState(false);
  const [savingSettings, setSavingSettings] = useState(false);
  const [settingsNameError, setSettingsNameError] = useState('');
  const settingsNameRef = useRef<HTMLInputElement>(null);
  const [pruneOpen, setPruneOpen] = useState(false);
  const [pruneKeep, setPruneKeep] = useState(20);
  const [pruning, setPruning] = useState(false);
  const [pruneConfirm, setPruneConfirm] = useState(false);
  const [copied, setCopied] = useState(false);
  const copyTimer = useRef<number | undefined>(undefined);
  const mounted = useRef(true);
  useEffect(() => { mounted.current = true; return () => { mounted.current = false; window.clearTimeout(copyTimer.current); }; }, []);
  const reduced = useReducedMotion();
  // Declared before the handlers below use it (openSettings reads name/profile).
  const item = workspace.data;
  useEffect(() => {
    if (item?.default_profile && item.default_profile !== 'local') setProfile(item.default_profile);
  }, [item?.id, item?.default_profile]);
  const scanHistory = scans.data ?? [];
  // The workspace payload's latest_scan omits the discovery snapshot that scan-list
  // rows carry (Scan.snapshot), so backfill it from the matching history row before
  // computing per-language coverage — without the backfill the Languages tab never
  // shows counts even though the snapshot is recorded.
  const withSnapshot = (scan?: Scan | null): Scan | undefined =>
    scan ? { ...scan, snapshot: scan.snapshot ?? scanHistory.find((row) => row.id === scan.id)?.snapshot } : undefined;
  const rawLatest = withSnapshot(item?.latest_scan);
  // C2 · a cancelled/interrupted/queued "latest" scan records zeros, so metric cards
  // built from it lied ("0 findings") beside a Risk card graded on real data. Metrics
  // grade on the newest scan that actually finished: prefer latest_scan only when it
  // completed, else the server's last_completed_scan, else the newest completed row
  // from the loaded history. The raw latest stays on the Latest-scan panel, where
  // "what ran last" belongs, with a notice bridging the two.
  const newestCompletedScan = scanHistory
    .filter((scan) => isCompletedState(scan.state))
    .reduce<Scan | undefined>((newest, scan) => (!newest || scanTime(scan) > scanTime(newest) ? scan : newest), undefined);
  const latest = isCompletedState(rawLatest?.state)
    ? rawLatest
    : withSnapshot(item?.last_completed_scan ?? newestCompletedScan);
  const fellBackToCompleted = Boolean(rawLatest && latest && rawLatest.id !== latest.id);
  const emptyVerdictLabel = rawLatest
    ? rawLatest.state === 'failed'
      ? 'last scan failed'
      : `latest scan ${rawLatest.state.replaceAll('_', ' ')}`
    : 'no scan yet';
  const failedWithoutCompleted = rawLatest?.state === 'failed' && !latest;
  // Plain-words bridge for the fallback above, shown next to the Latest-scan panel.
  const fallbackNotice = fellBackToCompleted && rawLatest && latest
    ? `Last scan was ${rawLatest.state.replaceAll('_', ' ')} — showing the last completed scan (${latest.total_findings ?? 0} findings, ${date(latest.finished_at ?? latest.started_at)}).`
    : null;
  // Real per-language file counts live on the effective scan's discovery snapshot; when it is absent the language list renders without counts rather than inventing them.
  const coverage = languageCoverageFromSnapshot(latest?.snapshot);
  // Confetti celebrates a fresh completed run — a cancelled one is not a milestone.
  function copyPath() {
    const p = workspace.data?.root_path ?? '';
    if (!p) return;
    navigator.clipboard?.writeText(p).then(() => {
      if (!mounted.current) return;
      setCopied(true);
      window.clearTimeout(copyTimer.current);
      copyTimer.current = window.setTimeout(() => setCopied(false), 1400);
    }).catch(() => {});
  }
  function openSettings() { setNameDraft(item?.name ?? ''); setProfileDraft(item?.default_profile ?? 'standard'); setTrustDraft(Boolean(item?.trust_repo_analyzer_config)); setSettingsNameError(''); setEditing(true); }
  async function saveSettings() {
    const name = nameDraft.trim();
    const problem = workspaceNameProblem(nameDraft);
    if (problem) {
      setSettingsNameError(problem);
      settingsNameRef.current?.focus();
      return;
    }
    setSavingSettings(true);
    try {
      await api.updateWorkspace(id, { name, default_profile: profileDraft, trust_repo_analyzer_config: trustDraft });
      await workspace.reload();
      setEditing(false);
      notify({ kind: 'success', text: 'Workspace settings saved.' });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
    } finally {
      setSavingSettings(false);
    }
  }
  async function prune() { setPruning(true); try { const result = await api.pruneScans(id, pruneKeep); setPruneOpen(false); await Promise.all([workspace.reload(), scans.reload()]); notify({ kind: 'success', text: `Deleted ${result.deleted} old scan${result.deleted === 1 ? '' : 's'}; kept the newest ${result.kept}.` }); } catch (e) { notify({ kind: 'error', text: message(e) }); } finally { setPruning(false); } }
  async function remove() { setDeleting(true); try { await api.deleteWorkspace(id); go({ page: 'workspaces' }); notify({ kind: 'info', text: 'Workspace removed from Blunt Code.' }); } catch (e) { notify({ kind: 'error', text: message(e) }); setDeleting(false); } }
  if (workspace.loading) return <div className="page"><Loading /></div>;
  // A NOT_FOUND workspace never loads, so "Try again" alone is a dead end — offer the way back.
  if (workspace.error) return <div className="page"><ErrorPanel error={workspace.error} retry={workspace.reload} actions={workspace.error.includes('NOT_FOUND') && <button type="button" className="button secondary" onClick={() => go({ page: 'workspaces' })}>Back to Workspaces</button>} /></div>;
  if (!item) return <div className="page"><Loading /></div>;
  // Null (not 0) when nothing has completed: an unscanned workspace must not read as "all clear".
  const criticalHigh = latest ? (latest.critical_count ?? 0) + (latest.high_count ?? 0) : null;
  const firstVisit = !rawLatest && !latest && !scans.error && !scans.loading;
  // Design contract: Check project is the page's one visible primary; every other
  // action folds into this overflow menu, destructive Remove last. Navigation
  // is not duplicated here — the sidebar owns Overview / Pentest / Files / History.
  const workspaceMenu: RowMenuItem[] = [
    { label: 'View last report', icon: <FileText className="h-4 w-4" />, disabled: !latest, onSelect: () => { if (latest) go({ page: 'scan', id: latest.id }); } },
    ...(latest ? [{ label: 'Export Markdown', icon: <FileDown className="h-4 w-4" />, onSelect: () => { void openSigned(api.markdownUrl(latest.id)); } }] : []),
    { label: 'Workspace settings', icon: <Settings2 className="h-4 w-4" />, onSelect: openSettings },
    // No ellipsis: this opens the inline editor below, not a separate dialog.
    { label: 'Prune scan history', icon: <Eraser className="h-4 w-4" />, onSelect: () => setPruneOpen(true) },
    { label: 'Remove workspace', icon: <Trash2 className="h-4 w-4" />, tone: 'danger', onSelect: () => setDeleteOpen(true) },
  ];
  return <div className="page workspace-page">
    {/* No workspace sub-nav: the app rail lists this workspace's pages while
        you are inside it. */}
    <div className="workspace-page-body">
    {/* 1 · Identify + Act — one PageHeader row: who this is on the left, the
        single primary (Run scan) and the overflow menu on the right. */}
    <PageHeader
      title={item.name}
      badge={
        item.languages?.length ? (
          <div className="workspace-lang-dots flex items-center gap-1.5 flex-wrap" role="group" aria-label="Detected languages">
            {/* Color is signal: at most three language dots on the page — the
                rest fold into one neutral tag (full list on hover, and for
                screen readers via the sr-only badges). */}
            {item.languages.slice(0, 3).map((lang) => (
              <span key={lang} className="ws-lang-dot text-xs flex items-center gap-1 px-2 py-0.5 rounded-[var(--radius-xs)] bg-[var(--color-surface-muted)] border border-[var(--color-rule-faint)] text-[var(--color-ink-soft)] font-mono">
                <i className="w-1.5 h-1.5 rounded-full shrink-0" style={{ background: languageColor(lang) }} />
                {lang}
              </span>
            ))}
            {item.languages.length > 3 && <span className="tag" title={`Also: ${item.languages.slice(3).join(', ')}`}>+{item.languages.length - 3} more</span>}
            <span className="sr-only"><LanguageBadges languages={item.languages} /></span>
          </div>
        ) : (
          <span className="text-xs text-[var(--color-ink-faint)]">{firstVisit ? 'Languages detected during scan' : 'No supported source languages found'}</span>
        )
      }
      meta={
        <div className="workspace-path-row flex items-center gap-1.5 font-mono text-xs">
          {/* flex-1 + break-all, not truncate: an ellipsized text node still
              lays out at full width and runs under the copy button (73), and
              past the screen on a phone (34). A path is one unbroken string;
              it breaks anywhere and never clips. */}
          <code className="workspace-path min-w-0 flex-1 break-all text-left text-[var(--color-ink-faint)]" title={item.root_path}>
            {item.root_path || 'No root path configured'}
          </code>
          <RootMissingBadge workspace={item} />
          {item.root_path && (
            <button type="button" className="workspace-copy-btn shrink-0" onClick={copyPath} aria-label="Copy path" title={copied ? 'Copied' : 'Copy path'}>
              {copied ? <Check className="h-3.5 w-3.5 text-[var(--color-success)]" /> : <Copy className="h-3.5 w-3.5" />}
            </button>
          )}
        </div>
      }
      actions={
        <div className="workspace-header-actions">
          <ScanActionDropdown projectCheck workspaceId={id} size="default" go={go} notify={notify} disabled={item.root_missing === true} disabledReason={item.root_missing ? rootProblemDescription(item) : undefined} />
          <RowMenu label={`Actions for ${item.name}`} items={workspaceMenu} align="end" />
        </div>
      }
    >
    </PageHeader>
    {/* A deleted or moved folder cannot be scanned or browsed: say so up front
        and offer the way out, instead of letting the first scan fail. History
        and reports stay readable. */}
    {item.root_missing && <section className="root-missing-panel" role="alert" aria-label={rootProblemLabel(item)}>
      <AlertTriangle className="root-missing-icon" aria-hidden="true" />
      <div className="root-missing-copy">
        <h2>{rootProblemLabel(item)}</h2>
        <p>{rootProblemDescription(item)} Scans and file selection are unavailable until then; past scans and reports stay readable.</p>
      </div>
      <button type="button" className="button secondary" onClick={() => void workspace.reload()}>Check again</button>
      <button type="button" className="button danger" onClick={() => setDeleteOpen(true)}>Remove workspace</button>
    </section>}
    <section className="project-check" aria-label="Project checks">
      <div className="project-scope">
        <div>
          <h2>{firstVisit ? 'Start with a local check' : 'Local security check'}</h2>
          <p>Find exposed secrets and risky code without downloading tools.</p>
          {!!latest?.snapshot?.frameworks?.length && <p className="project-stack"><strong>Detected</strong> {latest.snapshot.frameworks.join(' · ')}</p>}
        </div>
        {!item.root_missing && <button className="button secondary" type="button" onClick={() => go({page:'files', id})}>Review files</button>}
      </div>
      <Disclosure label="Advanced scan" hint={profile}>
        <fieldset className="profile-picker segmented" aria-label="Scan profile">{['quick', 'standard', 'deep', 'pentest'].map((value) => <button key={value} type="button" aria-pressed={profile === value} onClick={() => setProfile(value)}>{value}</button>)}</fieldset>
        <AdvancedSummary id={id} languages={item.languages} profile={profile} />
        <ScanActionDropdown workspaceId={id} workspaceName={item.name} defaultProfile={profile} variant="outline" go={go} notify={notify} disabled={item.root_missing === true} />
      </Disclosure>
    </section>
    {rawLatest && rawLatest.state !== 'completed' && <p className="availability-note" role="status">
      Latest attempt · {rawLatest.state.replaceAll('_', ' ')}. {rawLatest.error_summary}
      {' '}<button type="button" className="button secondary" onClick={() => go({page:'scan',id:rawLatest.id})}>View scan</button>
    </p>}
    {latest?.profile === 'local' && <section className="project-scope" aria-label="Local check results">
      <div>
        <h2>{latest.total_findings ?? 0} {(latest.total_findings === 1) ? 'finding' : 'findings'} in local checks</h2>
        <p>{criticalHigh} critical or high. Use an advanced scan for lint or dependency checks.</p>
      </div>
      <button type="button" className="button secondary" onClick={() => go({page:'scan', id:latest.id})}>View results</button>
    </section>}
    {latest && <p className="availability-note ws-scan-chips" role="note" title={fallbackNotice ?? 'Counts describe this completed scan.'}>
      <span className="viz-card-chip"><CalendarDays className="h-3 w-3" aria-hidden="true" />{date(latest.finished_at ?? latest.started_at)}</span>
      <span className="viz-card-chip"><Gauge className="h-3 w-3" aria-hidden="true" />{latest.profile ?? 'standard'}</span>
      <span className="viz-card-chip" data-state={latest.state}>{latest.state.replaceAll('_', ' ')}</span>
      {fallbackNotice && <span className="viz-card-chip" data-tone="warn"><History className="h-3 w-3" aria-hidden="true" />earlier result</span>}
    </p>}
    {/* Editors submit as secondary: Run scan stays the screen's one primary. */}
    {pruneOpen && <form className="settings-editor" onSubmit={(event) => { event.preventDefault(); setPruneConfirm(true); }} aria-label="Prune scan history"><label>Keep newest<input type="number" min={1} max={100} value={pruneKeep} onChange={(event) => setPruneKeep(Number(event.target.value))} /></label><div className="editor-actions"><button type="submit" className="button secondary" disabled={pruning}>Delete older scans</button><button type="button" className="button secondary" onClick={() => setPruneOpen(false)}>Cancel</button></div></form>}
    {pruneConfirm && <ConfirmationDialog title="Delete older scan history?" description={`Keep the newest ${pruneKeep} terminal scans. Older scans, their findings, and reports will be removed permanently. Active scans and project files are retained.`} confirmLabel="Delete older scans" busy={pruning} onCancel={() => setPruneConfirm(false)} onConfirm={() => { setPruneConfirm(false); void prune(); }} />}
    {editing && <form className="settings-editor" noValidate onSubmit={(event) => { event.preventDefault(); void saveSettings(); }} aria-label="Workspace settings">
      <label className="settings-editor-name" htmlFor="workspace-settings-name">
        Name
        <input
          id="workspace-settings-name"
          ref={settingsNameRef}
          value={nameDraft}
          onChange={(event) => { setNameDraft(event.target.value); if (settingsNameError) setSettingsNameError(''); }}
          onBlur={() => setSettingsNameError(workspaceNameProblem(nameDraft))}
          required
          aria-invalid={settingsNameError ? true : undefined}
          aria-describedby={`workspace-settings-name-count${settingsNameError ? ' workspace-settings-name-error' : ''}`}
        />
        <small id="workspace-settings-name-count" className="muted">{[...nameDraft.trim()].length}/{WORKSPACE_NAME_MAX} characters</small>
        {settingsNameError && <p id="workspace-settings-name-error" className="field-error" role="alert">{settingsNameError}</p>}
      </label>
      <div className="settings-editor-profile"><span>Default profile</span><fieldset className="segmented" aria-label="Default profile">{['quick', 'standard', 'deep', 'pentest'].map((value) => <button key={value} type="button" aria-pressed={profileDraft === value} onClick={() => setProfileDraft(value)}>{value}</button>)}</fieldset></div>
      <label className="settings-editor-trust"><input type="checkbox" checked={trustDraft} onChange={(event) => setTrustDraft(event.target.checked)} /> <span>Trust this repository's analyzer config files</span> <span className="muted">Security decision: when on, files the scanned repository ships (.gitleaks.toml, .gitleaksignore, trivy.yaml, .trivyignore, .checkov.yaml, osv-scanner.toml, ruff/pyproject.toml, biome.json) can disable rules or exclude paths from this audit. Leave off for code you do not control.</span></label>
      <div className="editor-actions"><button type="submit" className="button secondary" disabled={savingSettings}>Save</button><button type="button" className="button secondary" onClick={() => setEditing(false)}>Cancel</button></div>
    </form>}

    {failedWithoutCompleted && <p className="availability-note" role="note">Last scan failed. Summary cards need a completed scan; review the failure below or run a new scan.</p>}
    {/* 3 · Verdict — three headline numbers; the rest are one click away.
        Cards grade on the effective (completed) scan; with nothing completed they
        read "—" + "no scan yet" instead of zeros that imply all-clear. */}
    {firstVisit || latest?.profile === 'local' ? null : !latest && scans.loading ? <SkeletonCards count={3} /> : <section className={`workspace-verdict ${reduced ? '' : 'is-animated'}`} aria-label="Latest scan summary">
      <div className="summary-grid premium">
        <RiskCard risk={risk.data} unscanned={!latest} emptyLabel={emptyVerdictLabel} />
        <PremiumSummaryCard label="Critical + high" emptyLabel={emptyVerdictLabel} value={criticalHigh} tone="high" icon={<ShieldAlert className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.critical_count != null && s.high_count != null ? s.critical_count + s.high_count : undefined) : null} delay={1} />
        <PremiumSummaryCard label="Total findings" emptyLabel={emptyVerdictLabel} value={latest ? latest.total_findings ?? 0 : null} icon={<BarChart3 className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.total_findings) : null} delay={2} />
      </div>
      <Disclosure label="All severity counts" hint={latest ? `${latest.total_findings ?? 0} findings` : emptyVerdictLabel}>
        <div className="summary-grid premium">
          <PremiumSummaryCard label="Medium" emptyLabel={emptyVerdictLabel} value={latest ? latest.medium_count ?? 0 : null} tone="medium" icon={<AlertTriangle className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.medium_count) : null} delay={1} />
          <PremiumSummaryCard label="Low + info" emptyLabel={emptyVerdictLabel} value={latest ? (latest.low_count ?? 0) + (latest.info_count ?? 0) : null} icon={<Layers className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.low_count != null && s.info_count != null ? s.low_count + s.info_count : undefined) : null} delay={2} />
          <PremiumSummaryCard label="New" emptyLabel={emptyVerdictLabel} value={latest ? latest.new_count ?? 0 : null} icon={<FileSearch className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.new_count) : null} delay={3} />
          <PremiumSummaryCard label="Fixed" emptyLabel={emptyVerdictLabel} value={latest ? latest.fixed_count ?? 0 : null} icon={<ShieldCheck className="h-4 w-4" />} spark={latest ? sparkSeries(scanHistory, (s) => s.fixed_count) : null} delay={4} />
        </div>
      </Disclosure>
    </section>}

    {/* Decision-useful content first: the highest-severity findings from the
        effective scan sit directly under the summary strip, so "what do I fix
        first" never needs a tab hunt. The full list stays on the report. */}
    {latest && <TopFindingsStrip scanId={latest.id} go={go} />}

    {/* 4 · Insights — five diagnostics share one card, one on screen at a time.
        Radix only mounts the selected panel, so the lazy chunks stay unloaded
        until someone actually asks for them. */}
    {!firstVisit && <>
    <Disclosure label="Trends, languages and compliance">
    <Tabs defaultValue="trends" className="workspace-insights">
      <div className="workspace-insights-head">
        <h2>Insights</h2>
        <TabsList>
          <TabsTrigger value="trends">Trends</TabsTrigger>
          <TabsTrigger value="pentest">Pentest &amp; OWASP</TabsTrigger>
          <TabsTrigger value="severity">Severity</TabsTrigger>
          <TabsTrigger value="languages">Languages</TabsTrigger>
          {FEATURES.workspaceDependencies && <TabsTrigger value="dependencies">Dependencies</TabsTrigger>}
          <TabsTrigger value="compliance">Compliance</TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value="trends">
        <Suspense fallback={<div className="skeleton-chart" role="status" aria-busy="true"><span className="skeleton-chart-label">Loading trends…</span></div>}>
          <ProjectTrends id={id} scanHistory={scanHistory} latest={latest} coverage={coverage} />
        </Suspense>
      </TabsContent>
      <TabsContent value="pentest"><WorkspacePentestInsight workspaceId={id} scanId={latest?.id} go={go} /></TabsContent>
      <TabsContent value="severity"><SeverityTrendSection workspaceId={id} /></TabsContent>
      <TabsContent value="languages">
        {item.languages?.length
          ? <LanguageDistributionDonut names={item.languages} coverage={coverage} workspaceId={id} go={go} />
          : <Empty title="No languages detected" icon={<FileSearch />}>Run a scan to see how this project is split across languages.</Empty>}
      </TabsContent>
      {FEATURES.workspaceDependencies && <TabsContent value="dependencies">
        <Suspense fallback={<SkeletonCards count={1} variant="chart" />}>
          <DependencyGraph languages={item.languages} />
        </Suspense>
      </TabsContent>}
      <TabsContent value="compliance">
        {latest
          ? <ComplianceSection scanId={latest.id} go={go} />
          : <Empty title="Nothing to map yet" icon={<ScanIcon />}>Compliance mapping needs a completed scan.</Empty>}
      </TabsContent>
    </Tabs>
    </Disclosure>

    {/* 5 · Activity — what ran, and what it found. The panel shows the scan that actually
        ran last (even a cancelled one — that is the truthful "latest attempt"); when the
        verdict cards above grade on an older completed scan instead, the notice says so. */}
    <section className="split-section workspace-history-section"><div className="workspace-section-card"><h2>Latest scan</h2>{(rawLatest ?? latest) ? <>{fallbackNotice && <p className="muted" role="note">{fallbackNotice}</p>}<p className="muted">{(rawLatest ?? latest)!.state.replaceAll('_', ' ')} · {date((rawLatest ?? latest)!.finished_at ?? (rawLatest ?? latest)!.started_at)}</p>{(rawLatest ?? latest)!.error_summary && <div className="inline-warning">Warning: {(rawLatest ?? latest)!.error_summary}</div>}<AnalyzerStatuses runs={(rawLatest ?? latest)!.analyzer_runs} go={go} /></> : <Empty title="Ready when you are" icon={<ScanIcon />}>Run the first scan to get a combined report.</Empty>}</div><div className="workspace-section-card"><h2>Scan history</h2>{scans.loading ? <SkeletonTable rows={4} cols={10} /> : scans.error ? <ErrorPanel error={scans.error} retry={scans.reload} /> : <HistoryTable scans={scans.data ?? []} go={go} />}</div></section>

    {/* 6 · Housekeeping — set once, then ignored. The section's own subtitle explains "Suppress". */}
    <Disclosure label="Suppressed findings"><SuppressionsSection workspaceId={id} notify={notify} /></Disclosure>
    </>}
  </div>
  {deleteOpen && <ConfirmationDialog title="Remove this workspace?" description="This removes the saved workspace, file rules, and local scan history from Blunt Code. Your project files will not be changed." confirmLabel="Remove workspace" busy={deleting} onCancel={() => setDeleteOpen(false)} onConfirm={remove} />}</div>;
}

// Moving these reads into the disclosure children keeps the project overview
// independent of analyzer probes, exclusion lists and trend history.
function AdvancedSummary({ id, languages, profile }: { id: string; languages?: string[]; profile: string }) {
  const analyzers = useLoad(api.analyzers, []);
  const rules = useLoad((signal) => api.rules(id, { signal }), [id]);
  const overrides = useLoad((signal) => api.pathOverrides(id, { signal }), [id]);
  if (analyzers.loading || rules.loading || overrides.loading) return <Loading />;
  const error = analyzers.error || rules.error || overrides.error;
  if (error) return <p role="alert">{error}</p>;
  return <PreScanSummary
    profile={profile}
    languages={languages}
    analyzers={analyzers.data ?? []}
    exclusionCount={
      (rules.data?.rules ?? []).filter((rule) => {
        const typed = rule as { rule_type?: string; enabled?: boolean };
        return typed.enabled !== false && typed.rule_type?.includes('exclude');
      }).length +
      (overrides.data ?? []).filter((override) => override.mode === 'exclude').length
    }
  />;
}

function ProjectTrends({ id, scanHistory, latest, coverage }: { id: string; scanHistory: Scan[]; latest?: Scan; coverage: LanguageCoverage[] }) {
  const trendSeries = useLoad((signal) => api.trends(id, undefined, { signal }), [id]);
  return <AnalyticsCharts
    series={trendSeries.data ?? undefined}
    trends={trendPointsFromScans(scanHistory)}
    severityCounts={severityCountsFromSummary({ critical_count: latest?.critical_count, high_count: latest?.high_count, medium_count: latest?.medium_count, low_count: latest?.low_count, info_count: latest?.info_count })}
    languages={coverage}
  />;
}

/** Collapsed-by-default section; children mount on first open so lazy panels are never fetched for someone who does not look. */
function Disclosure({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  const [mounted, setMounted] = useState(false);
  return <details className="workspace-disclosure" onToggle={(event) => { if (event.currentTarget.open) setMounted(true); }}>
    <summary className="workspace-disclosure-toggle"><ChevronDown className="workspace-disclosure-caret" aria-hidden="true" />{label}{hint && <small>{hint}</small>}</summary>
    {mounted && <div className="workspace-disclosure-panel">{children}</div>}
  </details>;
}

/** `AppShell.tsx:118:9` — the identifying part of a finding's location with the
 *  directory stripped. Two analyzers can flag the same rule family on the same
 *  line at different columns (semgrep at :8, the secrets detector at :33) and
 *  share a message, so the column stays in the label: without it those two rows
 *  render byte-identical and the list claims three problems where there were
 *  two. Falls back to the shared locator when the finding has no path at all. */
function findingBasename(finding: { relative_path?: string; start_line?: number; start_column?: number }): string {
  const path = finding.relative_path;
  if (!path) return 'Project-level';
  const base = path.split(/[\\/]/).pop() ?? path;
  const line = finding.start_line ? `:${finding.start_line}` : '';
  const column = finding.start_column ? `:${finding.start_column}` : '';
  return `${base}${line}${column}`;
}

/** The three highest-severity findings of the effective scan — the page's
 *  answer to "what should I fix first?", kept out of the Insights tabs so it
 *  is never below the fold. Dense rows, not cards; a row opens the full
 *  report. Renders nothing for a clean (or unscanned) workspace. */
function TopFindingsStrip({ scanId, go }: { scanId: string; go: (r: Route) => void }) {
  const report = useLoad((signal) => api.report(scanId, { signal }), [scanId]);
  const findings = report.data?.findings ?? [];
  const severityRank: Record<string, number> = { critical: 0, high: 1, medium: 2, low: 3, info: 4 };
  const top = [...findings].sort((a, b) => (severityRank[a.severity] ?? 9) - (severityRank[b.severity] ?? 9)).slice(0, 3);
  if (report.loading) return <div className="workspace-top-findings is-loading" aria-busy="true"><SkeletonLines lines={2} /></div>;
  if (!top.length) return null;
  return (
    <section className="workspace-top-findings" aria-label="Highest severity findings">
      <h2>Fix these first</h2>
      <ul>
        {top.map((finding) => (
          <li key={finding.id || finding.fingerprint}>
            <button type="button" className="workspace-top-findings-row" onClick={() => go({ page: 'scan', id: scanId, q: `finding=${encodeURIComponent(finding.id)}` })} title="Open this finding">
              <span className={`severity ${finding.severity}`}>{finding.severity}</span>
              {/* The location leads the message, and it is the BASENAME with the
                  line, not the whole relative path.

                  This strip is the page's answer to "what do I fix first", and
                  the three rows it showed were three instances of the SAME rule
                  in the SAME file, distinguished only by line number — which the
                  old cell rendered as a 40%-width, ellipsised `relative_path`
                  column. Two of the three rows came out visually identical, so
                  a panel whose entire job is "these are different problems"
                  presented three identical-looking lines.

                  The basename never truncates and sits beside the severity, so
                  the eye gets severity → where → what, and the what is where the
                  rows genuinely differ. The full path stays on the title. */}
              {finding.relative_path && (
                <code title={findingLocation(finding)}>{findingBasename(finding)}</code>
              )}
              <span className="workspace-top-findings-message">{finding.message}</span>
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function MiniSparkline({ values }: { values: number[] }) {
  if (!values.length) return null;
  const max = Math.max(...values,1);
  const min = Math.min(...values);
  const range = Math.max(max-min,1);
  const w=100,h=28;
  const step = values.length>1 ? w/(values.length-1) : 0;
  const pts = values.map((v,i)=> `${i*step},${h - ((v-min)/range)*h}`);
  return <svg viewBox={`0 0 ${w} ${h}`} width="100%" height={h} preserveAspectRatio="none" aria-hidden="true" className="premium-sparkline"><polyline vectorEffect="non-scaling-stroke" fill="none" stroke="var(--color-accent)" strokeWidth={1.6} strokeLinejoin="round" strokeLinecap="round" points={pts.join(' ')} /></svg>;
}

/* `icon` is accepted for call-site compatibility but no longer drawn: the
   icon-in-a-tinted-square stat card was a template tell; the number leads. */
function PremiumSummaryCard({ label, value, tone, spark, delay, emptyLabel = 'no scan yet' }: { label: string; /** null = nothing has completed yet — the card reads "—" / "no scan yet" instead of a lying 0. */ value: number | null; tone?: string; icon?: ReactNode; spark?: number[] | null; delay: number; emptyLabel?: string }) {
  const unscanned = value == null;
  return <div className={`summary-card premium-card ${tone ?? ''}`} style={{ animationDelay: `${delay*40}ms` }}>
    <strong>{unscanned ? '—' : value}</strong>
    <span className="premium-card-label">{unscanned ? emptyLabel : label}</span>
    {/* Only a real multi-scan trend draws a line (sparkSeries returns null below two
        points). A flat series is a word, not a line glued to the card floor. */}
    {spark && spark.length > 1 && (new Set(spark).size > 1 ? <MiniSparkline values={spark} /> : <small className="premium-card-steady">steady · {spark.length} scans</small>)}
  </div>;
}

/** Analyzer status for the latest scan: one summary line (ran / not installed
 *  / failed, with a Set up tools action), then the per-analyzer rows grouped
 *  by category. The grid used to hide inside a <details> disclosure — users
 *  read the analyzer breakdown as normal status content, so it renders inline. */
export function AnalyzerStatuses({ runs, go }: { runs?: AnalyzerRun[]; go?: (r: Route) => void }) {
  if (!runs?.length) return <div className="analyzers"><h3>Analyzer status</h3><p className="muted">Analyzer detail appears after a scan.</p></div>;
  const grouped = new Map<string, typeof runs>();
  for (const r of runs) {
    const cat = analyzerMeta(r.analyzer_id)?.category ?? 'other';
    const arr = grouped.get(cat) ?? [];
    arr.push(r);
    grouped.set(cat, arr);
  }
  const missing = runs.filter((run) => run.status === 'failed' && isMissingToolMessage(run.message));
  const failed = runs.filter((run) => run.status === 'failed' && !isMissingToolMessage(run.message));
  const ran = runs.filter((run) => ['completed', 'succeeded', 'success'].includes(run.status));
  const skipped = runs.filter((run) => run.status === 'skipped');
  const parts = [`${ran.length} of ${runs.length - skipped.length} analyzers ran`];
  if (missing.length) parts.push(`${missing.length} not installed`);
  if (failed.length) parts.push(`${failed.length} failed`);
  if (skipped.length) parts.push(`${skipped.length} not needed`);
  return <div className="analyzers"><h3>Analyzer status</h3>
    <p className="analyzer-summary" role="note">{parts.join(' · ')}{missing.length > 0 && go && <> <button type="button" className="text-button" onClick={() => go({ page: 'tools' })}>Set up tools →</button></>}</p>
    <div className="analyzer-grid">{[...grouped.entries()].map(([cat, items]) => <div key={cat} className="analyzer-group"><span className="analyzer-group-label" style={{ borderLeftColor: categoryColor(cat as never) }}>{(CATEGORY_LABELS as Record<string, string>)[cat] ?? cat}</span>{items.map((run) => {
    const isSkipped = run.status === 'skipped';
    const notInstalled = run.status === 'failed' && isMissingToolMessage(run.message);
    // Display names read like products ("Gitleaks", not "gitleaks-secrets"); an
    // id missing from the map falls back to itself, and the raw id stays on hover.
    return <div className="analyzer-row" key={run.analyzer_id}><span title={run.analyzer_id}>{analyzerName(run.analyzer_id)}</span><span className={`state ${notInstalled ? 'not-installed' : run.status}`}>{notInstalled ? 'not installed' : run.status}</span>{isSkipped ? <small role="note" className="text-amber-600">Skipped: {run.message || 'no applicable files or profile excluded this analyzer'}</small> : notInstalled ? <small>Checks skipped until it is set up in Tools.</small> : run.message ? <small>{run.message}</small> : null}</div>;
  })}</div>)}</div>
  </div>;
}

function LanguageDistributionDonut({ names, coverage, workspaceId, go }: { names: string[]; coverage: LanguageCoverage[]; workspaceId: string; go: (r: Route) => void }) {
  function drill(lang: string) {
    // One navigation that carries the filter (Route.q) — a single history entry, and the files page opens pre-filtered.
    go({ page: 'files', id: workspaceId, q: `lang=${encodeURIComponent(lang)}` });
  }
  // Names-only mode: the scan snapshot recorded no per-language counts, so the
  // list renders without counts, percentages, or a total rather than inventing them.
  if (!coverage.length) {
    return (
      <section aria-label="Language distribution" className="workspace-section-card lang-donut-card">
        <div className="mb-3 flex items-center justify-between">
          <h3 className="font-display text-sm font-semibold tracking-tight">Language distribution</h3>
          <span className="rounded-full border border-[var(--color-rule)] bg-[var(--color-surface-muted)] px-2 py-0.5 text-xs font-semibold text-[var(--color-ink-faint)]">Click to filter files</span>
        </div>
        <ul className="lang-pill-legend" aria-label="Languages, select to filter files">
          {names.map((language) => (
            <li key={language}>
              <button type="button" onClick={() => drill(language)} className="lang-pill" aria-label={`Show only ${language} files`}>
                <i aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: languageColor(language) }} />
                <span>{language}</span>
              </button>
            </li>
          ))}
        </ul>
        <p className="muted mt-3 text-xs">No discovery snapshot available for this scan yet.</p>
      </section>
    );
  }
  const total = coverage.reduce((s, l) => s + l.files, 0);
  const colors = ['var(--color-accent)', 'var(--color-success)', 'var(--color-warning)', 'var(--color-danger)', 'var(--color-ink)', 'var(--color-accent-strong)', 'var(--color-ink-soft)', 'var(--color-ink-faint)'];
  const cx = 60; const cy = 60; const r = 46; const inner = 30;
  let angle = -90;
  const segs = coverage.map((row, i) => {
    // Clamp so a single-language project still draws its (near-)full ring: an arc from a point to itself renders nothing.
    const sweep = Math.min(total ? (row.files / total) * 360 : 0, 359.9);
    const start = angle; const end = angle + sweep; angle = end;
    const large = sweep > 180 ? 1 : 0;
    const rad = (d: number) => (d * Math.PI) / 180;
    const x1 = cx + r * Math.cos(rad(start)); const y1 = cy + r * Math.sin(rad(start));
    const x2 = cx + r * Math.cos(rad(end)); const y2 = cy + r * Math.sin(rad(end));
    const ix1 = cx + inner * Math.cos(rad(end)); const iy1 = cy + inner * Math.sin(rad(end));
    const ix2 = cx + inner * Math.cos(rad(start)); const iy2 = cy + inner * Math.sin(rad(start));
    const d = `M ${x1} ${y1} A ${r} ${r} 0 ${large} 1 ${x2} ${y2} L ${ix1} ${iy1} A ${inner} ${inner} 0 ${large} 0 ${ix2} ${iy2} Z`;
    return { ...row, d, color: row.aggregate ? 'var(--color-ink-faint)' : colors[i % colors.length] };
  });
  return (
    <section aria-label="Language distribution" className="workspace-section-card lang-donut-card">
      <div className="mb-3 flex items-center justify-between">
        <h3 className="font-display text-sm font-semibold tracking-tight">Language distribution</h3>
        <span className="rounded-full border border-[var(--color-rule)] bg-[var(--color-surface-muted)] px-2 py-0.5 text-xs font-semibold text-[var(--color-ink-faint)]">Click to filter files</span>
      </div>
      <div className="flex flex-wrap items-center gap-6">
        <svg viewBox="0 0 120 120" width={180} height={180} role="img" aria-label={`Language distribution: ${coverage.map((l) => `${l.language} ${l.files}`).join(', ')}`} className="shrink-0">
          {segs.map((s) => s.aggregate ? (
            // The "N more" slice stands for several languages, so it cannot drill into one.
            <path key={s.language} d={s.d} fill={s.color} stroke="var(--color-surface)" strokeWidth={1.2} />
          ) : (
            <path key={s.language} d={s.d} fill={s.color} stroke="var(--color-surface)" strokeWidth={1.2} className="cursor-pointer hover:opacity-80 focus:opacity-80" tabIndex={0} role="button" aria-label={`Filter files by ${s.language}`} onClick={() => drill(s.language)} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); drill(s.language); } }} />
          ))}
          {/* The hole paints after the segments but must never intercept their clicks. */}
          <circle cx={cx} cy={cy} r={inner - 0.5} fill="var(--color-surface)" style={{ pointerEvents: 'none' }} />
          <text x={cx} y={cy - 2} textAnchor="middle" fontSize={14} fontWeight={800} fill="var(--color-ink)" className="tabular-nums">{total}</text>
          <text x={cx} y={cy + 12} textAnchor="middle" fontSize={7} fontWeight={600} fill="var(--color-ink-faint)" style={{ letterSpacing: '0.06em', textTransform: 'uppercase' as const }}>files</text>
        </svg>
        <ul className="lang-pill-legend" aria-label="Language legend, select to filter">
          {segs.map((s) => (
            <li key={s.language}>
              {s.aggregate ? (
                <span className="lang-pill">
                  <i aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: s.color }} />
                  <span>{s.language}</span>
                  <span className="font-mono font-semibold">{s.files}</span>
                  <span className="lang-pill-pct">{total ? `${Math.round((s.files * 1000) / total) / 10}%` : '0%'}</span>
                </span>
              ) : (
                <button type="button" onClick={() => drill(s.language)} className="lang-pill" aria-label={`Show only ${s.language} files`}>
                  <i aria-hidden="true" className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ background: s.color }} />
                  <span>{s.language}</span>
                  <span className="font-mono font-semibold">{s.files}</span>
                  <span className="lang-pill-pct">{total ? `${Math.round((s.files * 1000) / total) / 10}%` : '0%'}</span>
                </button>
              )}
            </li>
          ))}
        </ul>
      </div>
    </section>
  );
}

function ComplianceSection({ scanId, go }: { scanId: string; go: (r: Route) => void }) {
  const report = useLoad((signal) => api.report(scanId, { signal }), [scanId]);
  const findings = report.data?.findings ?? [];
  if (report.loading) return <div className="skeleton-chart" role="status" aria-busy="true"><span className="skeleton-chart-label">Loading OWASP classification…</span></div>;
  if (!findings.length && !report.loading) return null;
  return (
    <Suspense fallback={<div className="skeleton-chart" role="status" aria-busy="true"><span className="skeleton-chart-label">Loading OWASP classification…</span></div>}>
      <div className="workspace-section-card">
        <ComplianceMatrix findings={findings} scanId={scanId}  />
      </div>
    </Suspense>
  );
}

export function RiskCard({ risk, unscanned, emptyLabel = 'no scan yet' }: { risk?: RiskProfile | null; /** true when no completed scan exists: "—" beats a 0 that reads as all-clear. */ unscanned?: boolean; emptyLabel?: string }) {
  if (!risk?.available || typeof risk.score !== 'number') return <div className="summary-card premium-card risk-hero"><GradeTile grade={null} size="lg" className="risk-grade" /><strong>{'—'}</strong><span>Risk score{unscanned ? ` · ${emptyLabel}` : ' · unavailable'}</span></div>;
  // C8 · words beat glyphs: "Risk D · ▼ 4" made screen readers say "down arrow" and
  // left everyone else guessing whether down was good. Trend direction now says
  // what happened. The delta note stays neutral ink with a decorative arrow:
  // the grade owns this card's color — a green "improved" beside a red grade
  // read as two verdicts disagreeing (design audit D2).
  const delta = typeof risk.previous_score === 'number' ? Math.abs(Math.round(risk.score - risk.previous_score)) : null;
  const noChange = { text: 'no change', arrow: null as ReactNode };
  const trendNote = risk.trend === 'flat'
    ? noChange
    : (risk.trend === 'up' || risk.trend === 'down') && delta != null
      ? delta === 0
        ? noChange
        : risk.trend === 'down'
          ? { text: `risk improved ${delta} pts since last scan`, arrow: <ArrowDown className="risk-trend-arrow" aria-hidden="true" /> }
          : { text: `risk worsened ${delta} pts since last scan`, arrow: <ArrowUp className="risk-trend-arrow" aria-hidden="true" /> }
      : null;
  const gradeTone = risk.grade === 'A' ? 'positive' : risk.grade === 'B' ? 'medium' : 'high';
  // A grade is only as strong as the scan behind it: when analyzer runs
  // failed or degraded, the score reflects partial coverage and the card
  // must say so instead of implying full assurance.
  const coverage = risk.coverage;
  const partial = !!coverage && (risk.complete === false || coveragePartial(coverage));
  const coverageNote = partial ? `Partial coverage: ${coverageText(coverage!)}` : null;
  const explanation = risk.counts ? gradeExplanation(risk.counts as SeverityCountFields, coverage) : null;
  return <div className={`summary-card premium-card risk-hero ${gradeTone}`} title={explanation ?? (risk.finished_at ? `Latest scan finished ${risk.finished_at}` : undefined)}>
    <GradeTile grade={risk.grade} size="lg" className={`risk-grade${partial ? ' grade-provisional' : ''}`} />
    <strong className="risk-score" title={RISK_SCORE_EXPLAINER}>{Math.round(risk.score)}</strong>
    {/* "Risk score", not "Risk D". The grade letter is already the tile beside
        it, so repeating it here printed the same D twice on one card and read
        as two different facts. Matches the board's score/band wording and the
        card's own unscanned label. */}
    <span>Risk score</span>
    {trendNote && <small role="note" className="risk-trend">{trendNote.arrow}{trendNote.text}</small>}
    {coverageNote && <span className="risk-coverage-note" data-partial="true">{coverageNote}</span>}
    {risk.counts && <SeverityBar counts={{ critical: risk.counts.critical ?? risk.counts.critical_count, high: risk.counts.high ?? risk.counts.high_count, medium: risk.counts.medium ?? risk.counts.medium_count, low: risk.counts.low ?? risk.counts.low_count, info: risk.counts.info ?? risk.counts.info_count }} height={6} />}
    {explanation && <p className="risk-explain sr-only">{explanation}</p>}
  </div>;
}

function WorkspacePentestInsight({ workspaceId, scanId, go }: { workspaceId: string; scanId?: string; go: (r: Route) => void }) {
  const report = useLoad((signal) => (scanId ? api.report(scanId, { signal }) : Promise.resolve(null)), [scanId]);
  const findings = report.data?.findings ?? [];
  const secFindings = findings.filter((f) => {
    const cat = (f.category || '').toLowerCase();
    const a = (f.analyzer_id || '').toLowerCase();
    const r = (f.rule_id || '').toLowerCase();
    return (
      cat === 'pentest' ||
      cat === 'security' ||
      cat === 'vulnerability' ||
      a === 'pentest' ||
      a === 'secrets' ||
      a === 'gitleaks-secrets' ||
      a === 'semgrep' ||
      r.includes('sqli') ||
      r.includes('xss') ||
      r.includes('ssrf') ||
      r.includes('jwt') ||
      r.includes('rce') ||
      r.includes('secret')
    );
  });

  const critical = secFindings.filter((f) => f.severity === 'critical').length;
  const high = secFindings.filter((f) => f.severity === 'high').length;
  const medium = secFindings.filter((f) => f.severity === 'medium').length;

  return (
    <div className="workspace-section-card space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h3 className="text-base font-semibold text-[var(--color-ink)] flex items-center gap-2">
          <ShieldAlert className="h-4 w-4 text-[var(--color-danger)]" />OWASP &amp; Pentest
        </h3>
        <button type="button" className="button ghost" onClick={() => go({ page: 'pentest', id: workspaceId })}>
          Open Pentest
        </button>
      </div>

      <div className="stat-tiles">
        <StatTile icon={ShieldAlert} tone="danger" value={critical} label="Critical" title="RCE, SQLi, hardcoded JWT, XXE" />
        <StatTile icon={AlertTriangle} tone="warn" value={high} label="High" title="SSRF, XSS, path traversal, CORS" />
        <StatTile icon={Layers} value={medium} label="Medium" title="Weak hashes, missing headers, debug" />
      </div>

      {secFindings.length > 0 ? (
        <div className="space-y-2">
          <h4 className="text-xs font-semibold text-[var(--color-ink)]">Top identified security issues</h4>
          <div className="space-y-1.5">
            {secFindings.slice(0, 5).map((f) => (
              <div key={f.id || f.fingerprint} className="flex items-center justify-between gap-2 p-2.5 rounded-[var(--radius-sm)] border border-[var(--color-rule-faint)] bg-[var(--color-surface)] text-xs">
                <div className="min-w-0 flex-1">
                  <span className="font-semibold text-[var(--color-ink)]">{f.relative_path}:{f.start_line}</span>
                  <span className="text-[var(--color-ink-soft)] ml-2">{f.message}</span>
                </div>
                <span className={`state ${f.severity} text-xs px-2 py-0.5 rounded`}>{f.severity}</span>
              </div>
            ))}
          </div>
        </div>
      ) : (
        <div className="p-4 rounded-[var(--radius-md)] border border-[var(--color-success)]/30 bg-[var(--color-success-soft)] text-xs text-[var(--color-ink-soft)] flex items-center gap-2">
          <ShieldCheck className="h-4 w-4 text-[var(--color-success)] shrink-0" />
          <span>No OWASP issues in the latest scan</span>
        </div>
      )}
    </div>
  );
}
