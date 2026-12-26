import { useLoad } from './hooks/useLoad';
import { Loading, ErrorPanel } from './components/ui';
import { useWorkspaceContext } from './hooks/useWorkspaceContext';
import { workspaceSections } from './components/workspaceSections';
import { FolderOpen, Keyboard, HardDrive, SlidersHorizontal, Terminal, Info, Settings, ShieldAlert, Sun, Moon, FolderPlus, Settings2 } from 'lucide-react';
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { api } from './api';
import type { Workspace } from './types';
import { href, parseRoute, type Route } from './lib/router';
import { isTextEntryTarget, parseShortcut } from './lib/shortcuts';
import { isActiveScanState } from './lib/scanEvents';
import { message, type Notice } from './lib/notice';
import { AppShell } from './components/AppShell';
import { AppClosedScreen } from './components/AppClosedScreen';
import { ErrorBoundary } from './components/ErrorBoundary';
import { ToastStack } from './components/toasts';
import { useToasts } from './hooks/useToasts';
import { AddWorkspaceDialog, ConfirmationDialog } from './components/dialogs';
import { CommandPalette } from './components/CommandPalette';
import { type Command } from './lib/commandSearch';
import { ShortcutsDialog } from './components/ShortcutsDialog';
import { useTheme } from './hooks/useTheme';
import { I18nProvider } from './lib/I18nProvider';
import { useT } from './lib/i18n';
import { WorkspacePage } from './pages/WorkspaceDetailPage';
import { FilesPage } from './pages/FilesPage';
import { HistoryPage } from './pages/HistoryPage';
import { PullRequestsPage } from './pages/PullRequestsPage';
import { ScanPage } from './pages/ScanPage';
import { ToolsPage } from './pages/ToolsPage';
import { SettingsPage } from './pages/SettingsPage';
import { SkeletonCards } from './components/skeletons';
import { LazyMotion, MotionConfig } from 'motion/react';

// Motion's animation features load after first paint; until then `m.*`
// elements render statically at their final state.
const loadMotionFeatures = () => import('./lib/motionFeatures').then((mod) => mod.default);

const PentestPage = lazy(() => import('./pages/PentestPage').then((m) => ({ default: m.PentestPage })));
const RuleStudioPage = lazy(() => import('./pages/RuleStudioPage').then((m) => ({ default: m.RuleStudioPage })));


import { AboutPage } from './pages/AboutPage';
import { CLIPage } from './pages/CLIPage';
import { NotFoundPage } from './pages/NotFoundPage';
import { FEATURES } from './lib/features';

/** Keys that complete a "g" navigation sequence: g h/w/t/s/c/a -> the matching page. */
const SEQUENCE_TARGETS: Partial<Record<string, Route['page']>> = { t: 'tools', s: 'settings', c: 'cli', a: 'about' };
/** How long "g" stays armed waiting for its second key. */
const SEQUENCE_ARM_MS = 800;

/** Per-page document.title. Route-level only: ids are opaque UUIDs and are
 *  never fetched into titles. */
const PAGE_TITLES: Record<Route['page'], string> = {
  start: 'Open project',
  workspace: 'Workspace',
  files: 'Files',
  history: 'Scan history',
  pulls: 'Pull requests',
  scan: 'Scan',
  tools: 'Tools',
  pentest: 'Pentest',
  rules: 'Rules',
  settings: 'Settings',
  about: 'About',
  cli: 'CLI docs',
  'not-found': 'Page not found',
};

/** What the tab shows once the backend has stopped itself: plain close, or the update handoff. */
type Farewell = { mode: 'stopped' } | { mode: 'updating'; version: string };

export function App() {
  const [route, setRoute] = useState(parseRoute);
  const workspaceContext = useWorkspaceContext(route);
  const [addOpen, setAddOpen] = useState(false);
  const [closeOpen, setCloseOpen] = useState(false);
  const [closing, setClosing] = useState(false);
  const [farewell, setFarewell] = useState<Farewell | null>(null);
  const [activeScanWorkspaces, setActiveScanWorkspaces] = useState<string[]>([]);
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [seqArmed, setSeqArmed] = useState(false);
  const seqTimer = useRef(0);
  const updateChecked = useRef(false);
  const mainRef = useRef<HTMLElement>(null);
  const { toasts, notify, dismiss } = useToasts();
  const { theme, toggleTheme } = useTheme();
  const go = useCallback((next: Route) => { window.history.pushState({}, '', href(next)); setRoute(next); }, []);
  const resume = useCallback((id: string) => {
    if (parseRoute().page !== 'start') return;
    const next: Route = {page:'workspace', id};
    window.history.replaceState({}, '', href(next));
    setRoute(next);
  }, []);
  const [choosingFolder, setChoosingFolder] = useState(false);
  const pickerBusy = useRef(false);
  const chooseFolder = useCallback(async () => {
    if (pickerBusy.current) return;
    pickerBusy.current = true;
    setChoosingFolder(true);
    try {
      const folder = await api.selectFolder();
      if (folder.cancelled || !folder.path) return;
      const project = await api.createWorkspace({ root_path: folder.path });
      if (project.existing) notify({ kind: 'info', text: 'Workspace already registered — opening it' });
      go({ page: 'workspace', id: project.id });
    } catch (error) {
      notify({ kind: 'error', text: message(error) });
      setAddOpen(true);
    } finally {
      pickerBusy.current = false;
      setChoosingFolder(false);
    }
  }, [go, notify]);
  const stopApp = useCallback(async () => {
    try {
      await api.stopServer();
      return true;
    } catch {
      // Shutdown tears connections down mid-response, so a failed stop call is
      // usually the server already dying. One health probe tells the two cases
      // apart: no answer means closed, an answer means a real stop failure.
      try { await api.health(); return false; } catch { return true; }
    }
  }, []);
  const closeApp = async () => {
    setClosing(true);
    if (await stopApp()) { setCloseOpen(false); setFarewell({ mode: 'stopped' }); return; }
    notify({ kind: 'error', text: 'Blunt Code could not be closed from this tab. Quit it from the taskbar or Task Manager.' });
    setClosing(false);
  };
  // Update handoff from the About page: swap the whole UI to the update
  // screen, then stop the server — the staged updater waits up to 60s for
  // our exit before swapping the binary and relaunching the new version.
  const updateHandoff = useCallback((version: string) => {
    setFarewell({ mode: 'updating', version });
    void api.stopServer().catch(() => undefined);
  }, []);
  // While the close confirmation is open, name any workspace with a live scan
  // so cancelling it is an informed decision, not a surprise.
  useEffect(() => {
    if (!closeOpen) return;
    let cancelled = false;
    api.recentScans().then((recent) => {
      if (cancelled) return;
      const active = (recent.scans ?? []).filter((scan) => isActiveScanState(scan.state));
      setActiveScanWorkspaces([...new Set(active.map((scan) => scan.workspace_name).filter(Boolean))]);
    }).catch(() => { if (!cancelled) setActiveScanWorkspaces([]); });
    return () => { cancelled = true; };
  }, [closeOpen]);
  // Automatic update check, opt-in only (Settings → Check for updates
  // automatically): it calls GitHub, so nothing leaves the machine until the
  // user asks for it. When enabled, one silent check per tab session; a newer
  // release surfaces as a toast that jumps straight to the updater. Failures
  // — offline mode, no network — stay quiet; this must never nag.
  useEffect(() => {
    if (updateChecked.current) return;
    updateChecked.current = true;
    let cancelled = false;
    api.settings().then((settings) => {
      if (cancelled || settings?.update_check !== true || settings.offline) return undefined;
      return api.checkUpdate();
    }).then((result) => {
      if (cancelled || !result?.available) return;
      notify({ kind: 'info', text: `Blunt Code ${result.latest} is available.`, action: { label: 'Review update', onClick: () => go({ page: 'about' }) } });
    }).catch(() => { });
    return () => { cancelled = true; };
  }, [go, notify]);
  useEffect(() => { const handler = () => setRoute(parseRoute()); window.addEventListener('popstate', handler); return () => window.removeEventListener('popstate', handler); }, []);
  // Name the tab after the page; ids never appear (see PAGE_TITLES).
  useEffect(() => { document.title = `${PAGE_TITLES[route.page]} · Blunt Code`; }, [route.page]);
  // Client-side navigation resets neither scroll nor focus by itself. Move
  // keyboard/screen-reader users into the destination landmark when the page
  // or record id changes; query-only filter rewrites are not navigation. A
  // still-open modal owns focus, so navigation underneath it does not steal it.
  const routeFocusKey = `${route.page}:${'id' in route ? route.id ?? '' : ''}`;
  const previousRouteFocusKey = useRef(routeFocusKey);
  useEffect(() => {
    if (previousRouteFocusKey.current === routeFocusKey) return;
    previousRouteFocusKey.current = routeFocusKey;
    if (document.querySelector('dialog[open], [role="dialog"][data-state="open"]')) return;
    if (document.scrollingElement) document.scrollingElement.scrollTop = 0;
    mainRef.current?.focus({ preventScroll: true });
  }, [routeFocusKey]);
  const disarmSequence = useCallback(() => { if (seqTimer.current) { window.clearTimeout(seqTimer.current); seqTimer.current = 0; } setSeqArmed(false); }, []);
  const armSequence = useCallback(() => { if (seqTimer.current) window.clearTimeout(seqTimer.current); seqTimer.current = window.setTimeout(() => { seqTimer.current = 0; setSeqArmed(false); }, SEQUENCE_ARM_MS); setSeqArmed(true); }, []);
  useEffect(() => () => { if (seqTimer.current) window.clearTimeout(seqTimer.current); }, []);
  // Ctrl/Cmd+K opens the command palette from anywhere — including inside text
  // fields and over other dialogs — so it gets its own listener ahead of (and
  // independent of) the single-key shortcut machinery below.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.altKey) return;
      if (event.key.toLowerCase() !== 'k') return;
      event.preventDefault();
      setPaletteOpen((open) => !open);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);
  // Global shortcuts: sequence navigation, add-workspace, focus search, help dialog.
  // Keystrokes aimed at a field, already handled elsewhere (defaultPrevented), or
  // owned by an open dialog are left alone; the shortcuts help itself stays live
  // so Escape (via its dialog hook) and the other keys keep working over it.
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      // Escape always ends an armed sequence, even when a dialog consumed it to close itself.
      if (event.key === 'Escape' && seqTimer.current) disarmSequence();
      if (isTextEntryTarget(event.target)) return;
      if (event.defaultPrevented) return;
      if (document.querySelector('dialog[open]:not([data-shortcuts-dialog])')) return;
      const wasArmed = seqTimer.current !== 0;
      if (wasArmed) disarmSequence();
      const key = parseShortcut(event);
      if (!key) return;
      if (key === 'g') { event.preventDefault(); armSequence(); return; }
      const target = wasArmed ? SEQUENCE_TARGETS[key] : undefined;
      // A g-sequence that lands somewhere must also clear the overlays the
      // keyboard could have left open: the shortcuts help (exempt from the
      // dialog check above) would otherwise ride on top of the new page.
      if (target) { event.preventDefault(); setShortcutsOpen(false); go({ page: target }); return; }
      if (key === 'n') { event.preventDefault(); setAddOpen(true); return; }
      if (key === '/') {
        const search = document.querySelector<HTMLInputElement>('.filter-search input') ?? document.querySelector<HTMLInputElement>('.tree-panel .search input') ?? document.querySelector<HTMLInputElement>('.search-input');
        if (search) { event.preventDefault(); search.focus(); }
        return;
      }
      if (key === '?') { event.preventDefault(); setShortcutsOpen(true); }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [go, armSequence, disarmSequence]);
  // Memoized so the palette's filtered results only recompute when a command actually changes.
  const paletteCommands = useMemo<Command[]>(() => [
    { id: 'nav-tools', icon: <SlidersHorizontal/>, label: 'Tools', keywords: 'analyzers ruff biome semgrep duplication', hint: 'g t', group: 'Navigation', run: () => go({ page: 'tools' }) },
    { id: 'nav-cli', icon: <Terminal/>, label: 'CLI Docs', keywords: 'cli terminal commands headless manual reference automation ci cd', hint: 'g c', group: 'Navigation', run: () => go({ page: 'cli' }) },
    { id: 'nav-settings', icon: <Settings/>, label: 'Settings', keywords: 'preferences', hint: 'g s', group: 'Navigation', run: () => go({ page: 'settings' }) },
    { id: 'nav-about', icon: <Info/>, label: 'About', keywords: 'version info', hint: 'g a', group: 'Navigation', run: () => go({ page: 'about' }) },
    { id: 'nav-pentest', icon: <ShieldAlert/>, label: 'Pentest', keywords: FEATURES.pentestTemplateLibraries ? 'pentest zap nuclei burp hacking' : 'pentest dast owasp hacking', group: 'Navigation', run: () => go({ page: 'pentest' }) },
    { id: 'action-add-workspace', icon: <FolderPlus/>, label: 'Add workspace', keywords: 'new project folder scan', group: 'Actions', run: chooseFolder },
    { id: 'action-theme', icon: theme === 'dark' ? <Sun/> : <Moon/>, label: theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme', keywords: 'dark light mode appearance', group: 'Actions', run: toggleTheme },
    { id: 'action-shortcuts', icon: <Keyboard/>, label: 'Show keyboard shortcuts', keywords: 'help keys', hint: '?', group: 'Actions', run: () => setShortcutsOpen(true) },
  ], [go, theme, toggleTheme, chooseFolder]);
  // Dynamic workspace entries load lazily the first time the palette opens;
  // failures degrade to the static list silently (the palette is navigation
  // sugar, not a report), and no request fires on routes that never open it.
  const [workspacesForPalette, setWorkspacesForPalette] = useState<Workspace[]>([]);
  useEffect(() => {
    if (!paletteOpen) return;
    let cancelled = false;
    api.workspaces().then((items) => { if (!cancelled) setWorkspacesForPalette(items); }).catch(() => { });
    return () => { cancelled = true; };
  }, [paletteOpen]);
  const workspaceCommands = useMemo<Command[]>(() => workspacesForPalette.map((workspace) => ({
    id: `nav-workspace-${workspace.id}`,
    icon: <FolderOpen/>,
    label: workspace.name || 'Untitled workspace',
    keywords: `${workspace.name} project open`,
    group: 'Workspaces',
    run: () => go({ page: 'workspace', id: workspace.id }),
  })), [workspacesForPalette, go]);
  const currentProject = workspaceContext.railWorkspace;
  const allPaletteCommands = useMemo(() => {
    if (!currentProject) return [...paletteCommands, ...workspaceCommands];
    const { id, pr_repository } = currentProject;
    const sections = workspaceSections(id, { pullRequests: Boolean(pr_repository) });
    const projectCommands: Command[] = sections.map(({ key, icon, label, route }) => ({
      id: 'current-' + key, icon, label, group: 'Current project', run: () => go(route),
    }));
    projectCommands.push({
      id: 'current-actions', icon: <Settings2/>, label: 'Project actions', group: 'Current project',
      keywords: 'scan setup workspace settings', run: () => go({ page: 'workspace', id, q: 'actions' }),
    });
    return [
      ...paletteCommands.filter(command => command.id !== 'nav-pentest'),
      ...projectCommands,
      ...workspaceCommands,
    ];
  }, [currentProject, paletteCommands, workspaceCommands, go]);
  // The backend is gone once the farewell screen shows; render it instead of
  // the app frame so no dead buttons or error states can be clicked.
  if (farewell) return <div className="app-frame"><AppClosedScreen mode={farewell.mode} version={farewell.mode === 'updating' ? farewell.version : undefined} /></div>;
  return <I18nProvider><MotionConfig reducedMotion="user"><LazyMotion features={loadMotionFeatures}><div className="app-frame">
    <a href="#main-content" className="skip-link">Skip to main content</a>
    <div className="studio">
      <AppShell notify={notify} workspace={workspaceContext.railWorkspace} route={route} onNavigate={go} onAdd={chooseFolder} choosingFolder={choosingFolder} onClose={() => setCloseOpen(true)} theme={theme} onToggleTheme={toggleTheme} onShowShortcuts={() => setShortcutsOpen(true)} seqArmed={seqArmed} />
      <div className="app-content">
    <main ref={mainRef} className="main" id="main-content" tabIndex={-1} aria-label={PAGE_TITLES[route.page]}>
      <ErrorBoundary resetKey={href(route)}>
        {/* Keyed by page + id (never the query string), so filter changes
            that rewrite ?severity= never remount or re-animate the page. */}
        <div key={routeFocusKey} className="route-motion">
          <Page workspace={workspaceContext} resume={resume} route={route} go={go} notify={notify} onAdd={chooseFolder} pickingFolder={choosingFolder} onManualAdd={() => setAddOpen(true)} onUpdateHandoff={updateHandoff} />
        </div>
      </ErrorBoundary>
    </main>
      </div>
    </div>
    {addOpen && <AddWorkspaceDialog onClose={() => setAddOpen(false)} onCreated={(workspace) => { setAddOpen(false); if (workspace.existing) notify({ kind: 'info', text: 'Workspace already registered — opening it' }); go({ page: 'workspace', id: workspace.id }); }} notify={notify} />}
    {closeOpen && <ConfirmationDialog title="Close Blunt Code?" description={activeScanWorkspaces.length ? `A scan is still running on ${activeScanWorkspaces.join(', ')} — closing now cancels it. Your workspaces and reports stay saved on this computer.` : 'This ends the local app. Any active scan will be cancelled; your workspaces and reports stay saved on this computer.'} confirmLabel="Close app" busy={closing} onCancel={() => setCloseOpen(false)} onConfirm={() => void closeApp()} />}
    {shortcutsOpen && <ShortcutsDialog onClose={() => setShortcutsOpen(false)} />}
    {/* Mounted only while open so useDialogA11y's mount-time focus move/restore actually runs — an always-mounted palette never receives keyboard focus. */}
    {paletteOpen && <CommandPalette open onClose={() => setPaletteOpen(false)} commands={allPaletteCommands} />}
    <ToastStack toasts={toasts} onDismiss={dismiss} />
  </div></LazyMotion></MotionConfig></I18nProvider>;
}

function OpenProject({ resume, onAdd, busy, manual }: { resume: (id:string)=>void; onAdd: () => void; busy: boolean; manual: () => void }) {
  const { t } = useT();
  const recent = useLoad(signal => api.workspacesPage({page: 1, page_size: 1, sort: 'last_opened', order: 'desc'}, {signal}), []);
  const id = recent.data?.items?.[0]?.id;
  useEffect(() => {
    if (parseRoute().page !== 'start') return;
    if (id) resume(id);
    else if (!recent.loading) window.history.replaceState({}, '', '/');
  }, [id, recent.loading, resume]);
  if (recent.loading || id) return <Loading />;
  return <div className="launchpad">
    <h1>{t('project.title')}</h1>
    {recent.error && <ErrorPanel error={recent.error} retry={recent.reload} />}
    <div className="launch-actions">
      <button className="button primary" disabled={busy} onClick={onAdd}><FolderOpen size={18}/>{t(busy ? 'project.choosing' : 'project.choose')}</button>
      <button className="button secondary" disabled={busy} onClick={manual}><Keyboard size={18}/>{t('project.enter')}</button>
    </div>
    <small><HardDrive size={15}/> {t('project.local')}</small>
  </div>;
}

function Page({ workspace, resume, route, go, notify, onAdd, pickingFolder, onManualAdd, onUpdateHandoff }: { workspace: ReturnType<typeof useWorkspaceContext>; resume: (id:string)=>void; route: Route; go: (r: Route) => void; notify: (n: Notice) => void; onAdd: () => void; pickingFolder: boolean; onManualAdd: () => void; onUpdateHandoff: (version: string) => void }) {
  // parseRoute guarantees these routes always carry an id; the fallback keeps
  // the type honest if a malformed URL ever slips through.
  const id = 'id' in route ? route.id : undefined;
  switch (route.page) {
    case 'start': return <OpenProject resume={resume} onAdd={onAdd} busy={pickingFolder} manual={onManualAdd} />;
    case 'workspace': return id ? <WorkspacePage workspace={workspace} actionsOpen={route.q === "actions"} key={id} id={id} go={go} notify={notify} /> : <NotFoundPage go={go} />;
    case 'files': return id ? <FilesPage workspace={workspace} id={id} go={go} notify={notify} /> : <NotFoundPage go={go} />;
    case 'history': return id ? <HistoryPage workspaceId={id} go={go} /> : <NotFoundPage go={go} />;
    case 'pulls': return id ? <PullRequestsPage key={id} workspaceId={id} go={go} notify={notify} /> : <NotFoundPage go={go} />;
    case 'scan': return id ? <ScanPage key={id} id={id} go={go} notify={notify} /> : <NotFoundPage go={go} />;
    case 'tools': return <ToolsPage notify={notify} />;
    case 'cli': return <CLIPage />;
    // The key remounts the page when the workspace id in the URL changes, so
    // per-workspace state never survives into another workspace's view.
    case 'pentest': return <Suspense fallback={<SkeletonCards count={3} variant="chart" />}><PentestPage key={id ?? 'pentest'} workspaceId={id} go={go} notify={notify} /></Suspense>;
    case 'rules': if (!FEATURES.ruleStudio) return <NotFoundPage go={go} />; return <Suspense fallback={<SkeletonCards count={2} />}><RuleStudioPage /></Suspense>;
    case 'settings': return <SettingsPage notify={notify} />;
    case 'about': return <AboutPage onUpdateHandoff={onUpdateHandoff} />;
    case 'not-found': return <NotFoundPage go={go} />;
  }
}
