import { StartCheck } from './StartCheck';
import type { Notice } from '../lib/notice';
import { WorkspaceSwitcher } from './WorkspaceSwitcher';
import type { Workspace } from '../types';
import { Sheet, SheetTrigger, SheetContent, SheetTitle, SheetDescription } from './ui/sheet';
import * as React from 'react';
import { href, type Route } from '../lib/router';
import { navigateFromLink } from '../lib/navigation';
import type { Theme } from '../hooks/useTheme';
import { Button } from './ui/button';
import SwitchButton from './kokonutui/switch-button';
import {
  Check,
  Search,
  FileCode,
  HelpCircle,
  Info,
  Languages,
  Menu,
  Power,
  Settings,
  SlidersHorizontal,
  Settings2,
  Terminal,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { NotificationsCenter } from './NotificationsCenter';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuShortcut, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from './ui/dropdown-menu';
import { LOCALES, useT } from '../lib/i18n';
import { workspaceSections } from './WorkspaceContext';
import { FEATURES } from '../lib/features';

type NavItem = { route: Route; label: string; icon: LucideIcon; hint: string };

const GLOBAL_PAGES: ReadonlyArray<Route['page']> = ['tools', ...(FEATURES.ruleStudio ? ['rules' as const] : []), 'cli'];
const SETTINGS_PAGES: ReadonlyArray<Route['page']> = ['settings', 'about'];

const NAV_ICONS: Partial<Record<Route['page'], LucideIcon>> = {
  tools: SlidersHorizontal,
  rules: FileCode,
  cli: Terminal,
  settings: Settings,
  about: Info,
};

const NAV_HINTS: Record<Route['page'], string> = {
  tools: 'Language support',
  rules: 'Your custom YAML rules',
  cli: 'Command-line reference',
  settings: 'App preferences',
  about: 'Version, updates and privacy',
  start: 'Open project',
  workspace: 'Workspace overview',
  files: 'Workspace files and rules',
  history: 'Scan history',
  pulls: 'Pull requests',
  scan: 'One scan in detail',
  pentest: 'Dynamic web probes',
  'not-found': 'Page not found',
};

export function AppShell({ notify, workspace, onAdd, choosingFolder, route, onNavigate, onClose, theme, onToggleTheme, onShowShortcuts, seqArmed = false }: { notify?: (notice: Notice) => void; workspace?: Workspace; route: Route; onNavigate: (route: Route) => void; onAdd?: () => void; choosingFolder?: boolean; onClose: () => void; theme: Theme; onToggleTheme: () => void; onShowShortcuts?: () => void; seqArmed?: boolean }) {
  const { t } = useT();
  const [mobileOpen, setMobileOpen] = React.useState(false);

  const openCommandPalette = () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
  const items = (pages: ReadonlyArray<Route['page']>): NavItem[] =>
    pages.map((page) => ({
      route: { page } as Route,
      label: t(`nav.${page}` as never),
      icon: NAV_ICONS[page]!,
      hint: NAV_HINTS[page],
    }));

  const inWorkspace = ['workspace', 'files', 'history', 'pulls', 'pentest'].includes(route.page) && 'id' in route;
  const workspaceId = workspace?.id ?? (inWorkspace ? route.id : undefined);
  const workspaceNav = workspaceId ? workspaceSections(workspaceId, { pullRequests: Boolean(workspace?.pr_repository) }) : [];

  function destination(next: Route, label: string, icon: React.ReactNode, title = label) {
    const active = next.page === route.page && next.id === route.id && (route.page !== 'workspace' || (next.q === 'actions') === (route.q === 'actions'));
    return <a key={label} href={href(next)} aria-current={active ? 'page' : undefined}
      className="studio-link" aria-label={label} title={title}
      onClick={event => navigateFromLink(event, () => { setMobileOpen(false); onNavigate(next); })}>
      {icon}<span>{label}</span>
    </a>;
  }
  const globalLinks = [...items(GLOBAL_PAGES), ...items(SETTINGS_PAGES)].map(({route, label, icon: Icon, hint}) =>
    destination(route, label, <Icon aria-hidden="true" />, label + ' · ' + hint));
  const projectLabels: Record<string, string> = {
    overview: t('dashboard.overview'), files: t('nav.files'), history: t('nav.history'),
    pulls: t('nav.pulls'), pentest: t('nav.security'),
  };
  const projectLinks = workspaceId && <>
    {workspaceNav.map(section => destination(section.route, projectLabels[section.key] ?? section.label, section.icon))}
    {destination({page:'workspace', id:workspaceId, q:'actions'}, t('nav.actions'), <Settings2 aria-hidden="true"/>)}
  </>;
  const home: Route = workspace ? { page: 'workspace', id: workspace.id } : { page: 'start' };
  const check = route.page !== 'workspace' && workspace && notify && <StartCheck key={workspace.id} kind="local" workspace={workspace}
    go={next => { setMobileOpen(false); onNavigate(next); }} notify={notify} />;
  const themeLabel = theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark');

  return <header className="studio-header">
    <div className="studio-bar">
      <a className="brand" aria-label="Blunt Code" href={href(home)} onClick={event => navigateFromLink(event, () => onNavigate(home))}>
        <span className="studio-mark" aria-hidden="true"/><b>Blunt Code</b>
      </a>
      <WorkspaceSwitcher current={workspace} onSelect={onNavigate} onAdd={onAdd} busy={choosingFolder} />
      <button className="studio-search" type="button" onClick={openCommandPalette} title={t('nav.search') + ' (Ctrl+K)'} aria-label={t('nav.search')}>
        <Search size={16} aria-hidden="true" /><span>{t('common.commands')}</span><kbd>Ctrl K</kbd>
      </button>
      {projectLinks && <div className="studio-tabs">
        <nav aria-label="Project navigation">{projectLinks}</nav>
      </div>}
      <nav className="studio-apps" aria-label="Main navigation">{globalLinks}</nav>
      <div className="sidebar-check">{check}</div>
      <div className="studio-utilities">
        {seqArmed && <span className="seq-hint" aria-hidden="true">g…</span>}
        <NotificationsCenter routeKey={href(route)} />
        <SwitchButton className="theme-toggle" theme={theme} reveal={false} onThemeChange={next => { if (next !== theme) onToggleTheme(); }}
          aria-label={themeLabel} title={themeLabel} />
        <UtilityMenu onShowShortcuts={onShowShortcuts} onClose={onClose} />
      </div>
      <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
        <SheetTrigger asChild><Button variant="ghost" size="icon" className="studio-menu" aria-label={t('nav.menu')}><Menu aria-hidden="true" /></Button></SheetTrigger>
        <SheetContent side="right" className="studio-drawer">
          <SheetTitle>Blunt Code</SheetTitle>
          <SheetDescription className="sr-only">Project and application navigation</SheetDescription>
          {check}
          {projectLinks && <nav aria-label="Project">{projectLinks}</nav>}
          <nav aria-label="Application">{globalLinks}</nav>
        </SheetContent>
      </Sheet>
    </div>
  </header>;
}

function UtilityMenu({ onShowShortcuts, onClose }: { onShowShortcuts?: () => void; onClose: () => void }) {
  const { t, locale, setLocale } = useT();
  const showHelp = React.useRef(false);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="studio-more" aria-label="More options" title="More options">
          <MoreDots />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-[13rem] p-1" onCloseAutoFocus={() => {
        if (showHelp.current) {
          showHelp.current = false;
          // Let the menu restore its trigger before the dialog records focus.
          queueMicrotask(() => onShowShortcuts?.());
        }
      }}>
        <DropdownMenuItem onSelect={() => { showHelp.current = true; }} className="gap-2 cursor-pointer">
          <HelpCircle className="h-4 w-4 text-[var(--color-ink-faint)]" aria-hidden="true" />
          <span className="font-medium">{t('common.shortcuts')}</span>
          <DropdownMenuShortcut>?</DropdownMenuShortcut>
        </DropdownMenuItem>
        <DropdownMenuSub>
          <DropdownMenuSubTrigger className="gap-2 cursor-pointer">
            <Languages className="h-4 w-4 text-[var(--color-ink-faint)]" aria-hidden="true" />
            <span className="font-medium">{t('common.language')}</span>
          </DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="min-w-[11rem] p-1">
            {LOCALES.map((l) => (
              <DropdownMenuItem key={l.value} onSelect={() => setLocale(l.value as never)} className="flex items-center justify-between gap-2 cursor-pointer">
                <span className="flex items-center gap-2">
                  <span className="font-mono font-semibold">{l.label}</span>
                  <span className="text-[var(--color-ink-soft)]">{l.name}</span>
                </span>
                {locale === l.value && <Check className="h-3.5 w-3.5 text-[var(--color-accent-strong)]" />}
              </DropdownMenuItem>
            ))}
          </DropdownMenuSubContent>
        </DropdownMenuSub>
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={onClose} className="nav-danger-item gap-2 cursor-pointer text-[var(--color-danger)] focus:text-[var(--color-danger)]">
          <Power className="h-4 w-4" aria-hidden="true" />
          <span className="font-medium">{t('common.closeApp')}</span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function MoreDots() {
  return (
    <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden="true">
      <circle cx="12" cy="5" r="1" fill="currentColor" />
      <circle cx="12" cy="12" r="1" fill="currentColor" />
      <circle cx="12" cy="19" r="1" fill="currentColor" />
    </svg>
  );
}


