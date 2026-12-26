import { useT } from '../lib/i18n';
import type { WorkspaceState } from '../hooks/useWorkspaceContext';
import { StatTile } from '../components/viz/StatTile';
import { Suspense, lazy, useEffect, useRef, useState, type ReactNode } from 'react';
import { type SeverityCountFields, coveragePartial, coverageText, gradeExplanation } from '../lib/risk';
import { useDialogA11y } from '../hooks/useDialogA11y';
import { ArrowUpRight, X, Files, History, ArrowRight, ScanLine } from 'lucide-react';
import { api } from '../api';
import { openSigned } from '../session';
import type { AnalyzerRun, RiskProfile, Scan } from '../types';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { analyzerName, compactDuration, date, languageNames, isMissingToolMessage, languageColor } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { Empty, ErrorPanel, LanguageBadges, Loading } from '../components/ui';
import { ScanIcon } from '../components/icons';
import { SkeletonCards } from '../components/skeletons';
import { SeverityTrendSection } from '../components/SeverityTrendChart';
import { SuppressionsSection } from '../components/SuppressionsPanel';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs';
import { ConfirmationDialog } from '../components/dialogs';

import { analyzerMeta, categoryColor, CATEGORY_LABELS } from '../lib/analyzerCatalog';
import { languageCoverageFromSnapshot, severityCountsFromSummary, SEVERITY_COLOR, SEVERITY_ORDER, trendPointsFromScans, type LanguageCoverage } from '../lib/chartData';
import { Copy, Check, ShieldAlert, BarChart3, AlertTriangle, Layers, FileSearch, ShieldCheck, ArrowDown, ArrowUp, FileDown, Settings2, CalendarDays } from 'lucide-react';

import { SeverityBar } from '../components/viz/SeverityBar';

import { StartCheck } from '../components/StartCheck';
import { PreScanSummary } from '../components/PreScanSummary';
import { href } from '../lib/router';
import { navigateFromLink } from '../lib/navigation';
import { GradeTile } from '../components/GradeTile';
import { FEATURES } from '../lib/features';
import { RootMissingBadge } from '../components/RootMissingBadge';
import { rootProblemDescription, rootProblemLabel } from '../lib/workspacePaths';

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

export function WorkspacePage({ workspace, id, go, notify, actionsOpen }: { workspace: WorkspaceState; actionsOpen?:boolean; id: string; go: (r: Route) => void; notify: (n: Notice) => void }) {
  const { t } = useT();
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
  const [panel,setPanel] = useState<'setup'|'risk'|'insights'|'suppressed'|null>(null);
  const closePanel = () => setPanel(null);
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
  // Never interpret a cancelled or incomplete attempt as a clean scan.
  const newestCompletedScan = scanHistory
    .filter((scan) => isCompletedState(scan.state))
    .reduce<Scan | undefined>((newest, scan) => (!newest || scanTime(scan) > scanTime(newest) ? scan : newest), undefined);
  const latest = isCompletedState(rawLatest?.state)
    ? rawLatest
    : withSnapshot(item?.last_completed_scan ?? newestCompletedScan);
  const fellBackToCompleted = Boolean(rawLatest && latest && rawLatest.id !== latest.id);
  const fallbackNotice = fellBackToCompleted && rawLatest && latest
    ? `Last scan was ${rawLatest.state.replaceAll('_', ' ')} — showing the last completed scan (${latest.total_findings ?? 0} findings, ${date(latest.finished_at ?? latest.started_at)}).`
    : null;
  // Real per-language file counts live on the effective scan's discovery snapshot; when it is absent the language list renders without counts rather than inventing them.
  const coverage = languageCoverageFromSnapshot(latest?.snapshot);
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
  async function remove() { setDeleting(true); try { await api.deleteWorkspace(id); go({ page: 'start' }); notify({ kind: 'info', text: 'Workspace removed from Blunt Code.' }); } catch (e) { notify({ kind: 'error', text: message(e) }); setDeleting(false); } }
  if (workspace.loading) return <div className="page"><Loading /></div>;
  if (workspace.error) return <div className="page">
    {actionsOpen ? <OverviewDialog title="Project actions" onClose={() => go({page:'workspace',id})}>
      <ErrorPanel error={workspace.error} retry={workspace.reload} />
    </OverviewDialog> : <ErrorPanel error={workspace.error} retry={workspace.reload}/>}
  </div>;
  if (!item) return <div className="page"><Loading /></div>;
  // Null (not 0) when nothing has completed: an unscanned workspace must not read as "all clear".
  const criticalHigh = latest ? (latest.critical_count ?? 0) + (latest.high_count ?? 0) : null;
  const firstVisit = !rawLatest && !latest && !scans.error && !scans.loading;

  const fileCount = coverage.reduce((sum, row) => sum + row.files, 0);
  const recent = [...scanHistory].sort((a, b) => scanTime(b) - scanTime(a)).slice(0, 5);
  const comparable = scanHistory.filter(scan => isCompletedState(scan.state) &&
    scan.profile === latest?.profile && scan.kind === latest?.kind && scan.total_findings != null)
    .sort((a, b) => scanTime(a) - scanTime(b)).slice(-12);
  return <div className="page workspace-page project-overview">
    <div className="workspace-page-body">
    <header className="project-hero">
      <div className="project-lead">
        <h1 className={(item.name?.length ?? 0) > 40 ? 'long-project-name' : undefined}>{item.name || 'Untitled workspace'}</h1>
        {latest ? <>
          <div className="overview-meta">
            <span className="scan-summary">{scanSummary(latest)}</span>
            <span><CalendarDays size={15}/>{date(latest.finished_at ?? latest.started_at)}</span>
            {latest.duration_ms != null && <span>{compactDuration(latest.duration_ms)}</span>}
            {latest.snapshot?.frameworks?.join(' · ')}
          </div>
          <div className="overview-footer">
            {latest.profile !== 'local' && risk.data?.available && <span className="overview-score" title={RISK_SCORE_EXPLAINER}>
              <GradeTile grade={risk.data.grade} size="sm"/> Risk score {risk.data.score?.toLocaleString()}{(risk.data.complete === false || (risk.data.coverage && coveragePartial(risk.data.coverage))) && ' · provisional'}
            </span>}
            {latest.total_findings !== 0 && <span>{criticalHigh} critical or high</span>}
          </div>
        </> : firstVisit && !item.root_missing && <p>{t('project.first')}</p>}
        {!latest && !scans.loading && !!item.languages?.length && <LanguageBadges languages={item.languages}/>}
      </div>
        <div className="project-buttons">
          <StartCheck key={item.id} kind="local" workspace={item} notify={notify} go={go}/>
          {latest && <ProjectLink route={{page:'scan',id:latest.id}} go={go} className="report-link">{t('project.view')} <ArrowUpRight size={17}/></ProjectLink>}
        </div>
    </header>
    {item.root_missing && <section className="root-missing-panel" role="alert" aria-label={rootProblemLabel(item)}>
      <AlertTriangle className="root-missing-icon" aria-hidden="true" />
      <div className="root-missing-copy">
        <strong>{rootProblemLabel(item)}</strong>
        <p>{rootProblemDescription(item)} Scans and file selection are unavailable until then; past scans and reports stay readable.</p>
      </div>

    </section>}
    {scans.error && !actionsOpen && <ErrorPanel error={scans.error} retry={scans.reload}/> }
    {fallbackNotice && <p role="note" className="availability-note">{fallbackNotice}</p>}
    {rawLatest && rawLatest.state !== 'completed' && <p className="availability-note" role="status">
      Latest attempt · {rawLatest.state.replaceAll('_', ' ')} · {date(rawLatest.finished_at ?? rawLatest.started_at)}. {rawLatest.error_summary}

    </p>}
    {!latest && scans.loading && <SkeletonCards count={2} variant="chart" />}

    {latest && <>

      <div className="overview-plots">
        {latest.total_findings !== 0 && <SeverityPlot scan={latest} go={go}/>}
        {coverage.length ? <figure className="overview-files" aria-label="Files by language">
          <figcaption><strong>{fileCount.toLocaleString()} {fileCount === 1 ? 'file' : 'files'}</strong></figcaption>
          {coverage.map(({language,files,aggregate}) => {
            const bar = <>
              <span>{aggregate ? 'Other' : languageNames[language] ?? language}</span>
              <i><i style={{width:100 * files / Math.max(1, fileCount) + '%', background:aggregate ? 'var(--color-ink-faint)' : `color-mix(in oklab, ${languageColor(language)} 68%, var(--color-ink))`}}/></i>
              <strong>{files.toLocaleString()}</strong>
            </>;
            return aggregate ? <div key={language} className="language-bar">{bar}</div> :
              <ProjectLink className="language-bar" key={language} go={go} route={{page:'files',id,q:'lang='+encodeURIComponent(language)}}>{bar}</ProjectLink>;
          })}
        </figure> : <figure aria-label="Languages">
          {item.languages?.length ? <LanguageBadges languages={item.languages}/> : 'No supported source languages found'}
          <p className="muted">File counts were not recorded for this scan.</p>
        </figure>}
      </div>
      {comparable.length > 1 && comparable.some(scan => scan.total_findings) && <HistoryPlot scans={comparable} go={go}/>}
    </>}
    {recent.length ? <section className="recent-reports" aria-label="Recent scans">
      <header>
        <ProjectLink route={{page:'history',id}} go={go}>{t('nav.history')} <ArrowRight size={16}/></ProjectLink>
      </header>
      {recent.map(scan => <ProjectLink key={scan.id} route={{page:'scan', id:scan.id}} go={go}>
        <span><History size={16}/>{date(scan.finished_at ?? scan.started_at)}</span>
        <span>{scan.profile}</span>
        <span>{scan.state === 'completed_with_warnings' ? 'Partial results' : scan.state.replaceAll('_',' ')}</span>
        <span>{isCompletedState(scan.state) && scan.total_findings != null
          ? scan.total_findings.toLocaleString() + (scan.total_findings === 1 ? ' finding' : ' findings')
          : '—'}</span>
        <ArrowUpRight size={16} aria-hidden="true"/>
      </ProjectLink>)}
    </section> : <nav className="project-shortcuts" aria-label="Project shortcuts">
      <ProjectLink route={{page:'files',id}} go={go}><Files/>{t('project.select')}<ArrowRight/></ProjectLink>
      <ProjectLink route={{page:'history',id}} go={go}><History/>{t('nav.history')}<ArrowRight/></ProjectLink>
      <ProjectLink route={{page:'workspace',id,q:'actions'}} go={go}><ScanLine/>{t('project.options')}<ArrowRight/></ProjectLink>
    </nav>}
    {rawLatest && !latest && <AnalyzerStatuses runs={rawLatest.analyzer_runs}/>}
    </div>
    {actionsOpen && <>
    {!panel && !editing && !deleteOpen && <OverviewDialog title="Project actions" onClose={() => go({page:'workspace',id})}>
      {scans.error && <ErrorPanel error={scans.error} retry={scans.reload}/>}
      <div className="overview-actions">
        <button type="button" className="button secondary" onClick={openSettings} aria-label="Workspace settings" title="Workspace settings"><Settings2 size={17}/> Workspace settings</button>
        <button type="button" className="button secondary" disabled={!!item.root_missing} onClick={() => setPanel('setup')}><ScanLine size={17}/>Scan setup</button>
      </div>
      {item.root_missing && <div className="overview-actions">
        <button type="button" className="button secondary" onClick={() => void workspace.reload()}>Check again</button>
        <button type="button" className="button danger" onClick={() => setDeleteOpen(true)}>Remove workspace</button>
      </div>}
      {rawLatest && rawLatest.id !== latest?.id && <button type="button" className="button secondary" onClick={() => go({page:'scan',id:rawLatest.id})}>View latest attempt</button>}
      {latest && <div className="overview-actions">
        <button type="button" className="button secondary" onClick={() => go({page:'scan',id:latest.id})}><ArrowUpRight size={17}/>View report</button>
        <button type="button" className="button secondary" onClick={() => setPanel('insights')}><BarChart3 size={16}/>Insights</button>
        <button type="button" className="button secondary" onClick={() => void openSigned(api.markdownUrl(latest.id))}><FileDown size={16}/>Export Markdown</button>
        {latest.profile !== 'local' && <button type="button" className="button secondary" onClick={() => setPanel('risk')}><ShieldAlert size={17}/>Risk details</button>}
      </div>}
    </OverviewDialog>}
    {panel === 'risk' && <OverviewDialog title="Risk score" onClose={closePanel}><RiskCard risk={risk.data}/></OverviewDialog>}
    {panel === 'setup' && <OverviewDialog title="Scan setup" onClose={closePanel}>
        <fieldset className="profile-picker segmented" aria-label="Scan profile">{['quick', 'standard', 'deep', 'pentest'].map((value) => <button key={value} type="button" aria-pressed={profile === value} onClick={() => setProfile(value)}>{value}</button>)}</fieldset>
        <AdvancedSummary id={id} languages={item.languages} profile={profile} />
        <StartCheck kind="review" workspace={item} profile={profile} go={go} notify={notify} />
    </OverviewDialog>}
    {panel === 'insights' && <OverviewDialog title="Insights" onClose={closePanel}>
    <Tabs defaultValue="trends" className="workspace-insights">
      <div className="workspace-insights-head">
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
      <AnalyzerStatuses runs={latest?.analyzer_runs} go={go}/>
    </OverviewDialog>}
    {panel === 'suppressed' && <OverviewDialog title="Suppressed findings" onClose={closePanel}><SuppressionsSection workspaceId={id} notify={notify}/></OverviewDialog>}
    {editing && <OverviewDialog title="Workspace settings" busy={savingSettings} onClose={() => setEditing(false)}>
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
    <form className="settings-editor" onKeyDown={(event) => { if (event.key === 'Escape' && !savingSettings) setEditing(false); }} noValidate onSubmit={(event) => { event.preventDefault(); void saveSettings(); }} aria-label="Workspace settings">
      <label className="settings-editor-name" htmlFor="workspace-settings-name">
        Name
        <input
          id="workspace-settings-name" autoFocus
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
    </form>
      <div className="overview-actions">
        <button type="button" className="button secondary" onClick={() => {setEditing(false); setPanel('suppressed');}}>Suppressed findings</button>
        <button type="button" className="button secondary" onClick={() => {setEditing(false); setPruneOpen(true);}}>Prune scan history</button>
        <button type="button" className="button danger" onClick={() => {setEditing(false); setDeleteOpen(true);}}>Remove workspace</button>
      </div>
    </OverviewDialog>}
    {pruneOpen && <OverviewDialog title="Prune scan history" busy={pruning} onClose={() => setPruneOpen(false)}><form className="settings-editor" onSubmit={(event) => { event.preventDefault(); setPruneConfirm(true); }} aria-label="Prune scan history"><label>Keep newest<input type="number" min={1} max={100} value={pruneKeep} onChange={(event) => setPruneKeep(Number(event.target.value))} /></label><div className="editor-actions"><button type="submit" className="button secondary" disabled={pruning}>Delete older scans</button><button type="button" className="button secondary" onClick={() => setPruneOpen(false)}>Cancel</button></div></form></OverviewDialog>}
    {pruneConfirm && <ConfirmationDialog title="Delete older scan history?" description={`Keep the newest ${pruneKeep} terminal scans. Older scans, their findings, and reports will be removed permanently. Active scans and project files are retained.`} confirmLabel="Delete older scans" busy={pruning} onCancel={() => setPruneConfirm(false)} onConfirm={() => { setPruneConfirm(false); void prune(); }} />}
  {deleteOpen && <ConfirmationDialog title="Remove this workspace?" description="This removes the saved workspace, file rules, and local scan history from Blunt Code. Your project files will not be changed." confirmLabel="Remove workspace" busy={deleting} onCancel={() => setDeleteOpen(false)} onConfirm={remove} />}
    </>}
  </div>;
}

function OverviewDialog({title,onClose,busy,children}: {title:string; onClose:()=>void; busy?:boolean; children:ReactNode}) {
  const {dialogRef} = useDialogA11y({onClose,busy});
  return <dialog ref={dialogRef} className="modal-dialog overview-dialog" aria-label={title}>
    <div className="confirmation-dialog">
      <header><strong>{title}</strong><button type="button" className="icon-button" aria-label="Close" disabled={busy} onClick={onClose}><X size={17}/></button></header>
      {children}
    </div>
  </dialog>;
}

function scanSummary({ profile, total_findings: total, state }: Scan) {
  const local = profile === 'local';
  const scope = local ? 'local checks' : (profile ?? 'standard') + ' scan';
  if (state === 'completed_with_warnings') return 'Partial results · ' + scope;
  if (total === 0) return 'No findings in ' + scope;
  if (!local) return scope;
  if (total == null) return 'Local check';
  return total.toLocaleString() + (total === 1 ? ' finding' : ' findings') + ' in local checks';
}

type Go = (route: Route) => void;

function ProjectLink({route,go,children,className}: {route:Route; go:Go; children:ReactNode; className?:string}) {
  return <a className={className} href={href(route)} onClick={event => navigateFromLink(event, () => go(route))}>{children}</a>;
}

function SeverityPlot({scan,go}: {scan:Scan;go:Go}) {
  const counts = severityCountsFromSummary(scan);
  const total = scan.total_findings ?? Object.values(counts).reduce((a,b) => a+b,0);
  return <figure className="overview-severity" aria-label="Findings by severity">
    <div className="finding-total"><strong>{total.toLocaleString()}</strong>{total === 1 ? 'finding' : 'findings'}</div>
    <div className="severity-track" aria-hidden="true">
      {SEVERITY_ORDER.map(key => counts[key] > 0 && <i key={key} style={{background:SEVERITY_COLOR[key],flex:counts[key]}}/>)}
    </div>
    <div className="severity-links">{SEVERITY_ORDER.map(key =>
      <ProjectLink key={key} route={{page:'scan',id:scan.id,q:'severity='+key}} go={go}>
        <span><i style={{background:SEVERITY_COLOR[key]}}/>{key}</span>
        <strong>{counts[key].toLocaleString()}</strong>
      </ProjectLink>
    )}</div>
  </figure>;
}

function HistoryPlot({scans,go}: {scans:Scan[];go:Go}) {
  const max = Math.max(1,...scans.map(scan => scan.total_findings ?? 0));
  return <figure className="overview-history" aria-label="Findings per scan">
    <figcaption><strong>{scans[0].profile} · {scans.length} scans</strong></figcaption>
    <div>{scans.map(scan => {
      const when = date(scan.finished_at ?? scan.started_at);
      const count = scan.total_findings ?? 0;
      return <a className="scan-bar" key={scan.id} href={href({page:'scan',id:scan.id})}
        onClick={event => navigateFromLink(event, () => go({page:'scan',id:scan.id}))}
        title={when} aria-label={when + ', ' + count + ' findings'}>
        {count.toLocaleString()}<i style={{height:count / max * 84 + 'px'}}/>
        <small>{new Date(scanTime(scan)).toLocaleDateString(undefined,{month:'short',day:'numeric'})}</small>
      </a>;
    })}</div>
  </figure>;
}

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
    <div className="analyzer-grid">{[...grouped.entries()].map(([cat, items]) => <div key={cat} className="analyzer-group">{items.length > 1 && <span className="analyzer-group-label" style={{ borderLeftColor: categoryColor(cat as never) }}>{(CATEGORY_LABELS as Record<string, string>)[cat] ?? cat}</span>}{items.map((run) => {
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
