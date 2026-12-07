import type { Workspace } from '../types';
import { Sheet, SheetTrigger, SheetContent, SheetTitle, SheetDescription } from './ui/sheet';
import * as React from 'react';
import { href, type Route } from '../lib/router';
import { navigateFromLink } from '../lib/navigation';
import type { Theme } from '../hooks/useTheme';
import { Button, buttonVariants } from './ui/button';
import SwitchButton from './kokonutui/switch-button';
import {
  Check,
  Command as CommandIcon,
  FileCode,
  FolderCog,
  HelpCircle,
  Info,
  Languages,
  LayoutDashboard,
  Menu,
  Power,
  Search,
  Settings,
  SlidersHorizontal,
  Terminal,
} from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import { NotificationsCenter } from './NotificationsCenter';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuShortcut, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger, DropdownMenuTrigger } from './ui/dropdown-menu';
import { cn } from '../lib/utils';
import { LOCALES, useT } from '../lib/i18n';
import { useReducedMotion } from '../hooks/useReducedMotion';
import { workspaceSections } from './WorkspaceContext';
import { FEATURES } from '../lib/features';

type NavItem = { route: Route; label: string; icon: LucideIcon; hint: string };

/**
 * BLUNT CODE — APP SHELL
 *
 * A left rail, not a top bar. This is the structural change: a horizontal nav
 * over full-width content is the single most recognisable shape of a generic
 * SaaS dashboard, and no amount of type or colour work makes that shell feel
 * designed. Every serious developer tool puts its navigation in a vertical rail
 * on the left, and there is a practical reason as well as an aesthetic one:
 *
 *   - All EIGHT top-level pages are visible. The old bar showed four and hid
 *     Rules, CLI, Settings and About behind a "More" menu, so half the app was
 *     invisible and you had to know it existed.
 *   - There is room for the workspace's own pages. Overview / Pentest / Files /
 *     History used to occupy a second horizontal bar with a monospace
 *     "IN THIS WORKSPACE" label on top of every one of those pages. Inside a
 *     workspace they now live in the rail under the workspace's name, so
 *     exactly one navigation element exists on screen at any time.
 *
 * Grouped by frequency, not alphabet: the pages you live in are at the top, the
 * reference material (Rules, CLI) sits in the middle, and Settings/About plus
 * the app-level utilities close the rail.
 */
const PRIMARY: ReadonlyArray<Route['page']> = ['home', 'workspaces', 'search', 'tools'];
const SECONDARY: ReadonlyArray<Route['page']> = FEATURES.ruleStudio ? ['rules', 'cli'] : ['cli'];
const SETTINGS_PAGES: ReadonlyArray<Route['page']> = ['settings', 'about'];

const NAV_ICONS: Partial<Record<Route['page'], LucideIcon>> = {
  home: LayoutDashboard,
  workspaces: FolderCog,
  search: Search,
  tools: SlidersHorizontal,
  rules: FileCode,
  cli: Terminal,
  settings: Settings,
  about: Info,
};

const NAV_HINTS: Record<Route['page'], string> = {
  home: 'Risk across every workspace',
  workspaces: 'Your registered projects',
  search: 'Findings across all scans',
  tools: 'Analyzer status and installs',
  rules: 'Your custom YAML rules',
  cli: 'Command-line reference',
  settings: 'App preferences',
  about: 'Version, updates and privacy',
  workspace: 'Workspace overview',
  files: 'Workspace files and rules',
  history: 'Scan history',
  pulls: 'Pull requests',
  scan: 'One scan in detail',
  pentest: 'Dynamic web probes',
  'not-found': 'Page not found',
};

export function AppShell({ workspace, route, onNavigate, onClose, theme, onToggleTheme, onShowShortcuts, seqArmed = false }: { workspace?: Workspace; route: Route; onNavigate: (route: Route) => void; onAdd?: () => void; onClose: () => void; theme: Theme; onToggleTheme: () => void; onShowShortcuts?: () => void; seqArmed?: boolean }) {
  const { t } = useT();
  const reduced = useReducedMotion();
  const [mobileOpen, setMobileOpen] = React.useState(false);

  // One handler for every "open the command palette" control. The rail search,
  // this mobile bar's utility button and the desktop topbar all funnel through
  // App's global Ctrl+K listener exactly as a real keystroke does, so there is
  // one implementation of the action and no second entry point to keep in sync.
  const openCommandPalette = () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));

  const items = (pages: ReadonlyArray<Route['page']>): NavItem[] =>
    pages.map((page) => ({
      route: { page } as Route,
      label: t(`nav.${page}` as never),
      icon: NAV_ICONS[page]!,
      hint: NAV_HINTS[page],
    }));

  // Workspace-scoped pages appear in the rail only while inside a workspace,
  // under its name. `route.id` is the workspace id on exactly these routes.
  const inWorkspace = ['workspace', 'files', 'history', 'pulls', 'pentest'].includes(route.page) && 'id' in route;
  const workspaceId = workspace?.id ?? (inWorkspace ? route.id : undefined);
  const workspaceNav = workspaceId ? workspaceSections(workspaceId, { pullRequests: Boolean(workspace?.pr_repository) }) : [];

  const link = ({ route: next, label, icon: Icon, hint }: NavItem) => {
    const active = route.page === next.page;
    return (
      <a
        key={next.page}
        href={href(next)}
        className={cn('rail-link', active && 'active')}
        aria-current={active ? 'page' : undefined}
        title={hint}
        onClick={(event) => navigateFromLink(event, () => onNavigate(next))}
      >
        <Icon className="rail-link-icon" aria-hidden="true" />
        <span className="rail-link-label">{label}</span>
      </a>
    );
  };

  return (
    <>
      <aside className={cn('app-rail', reduced && 'nav-no-motion')}>
        <a className="rail-brand" href={href({ page: 'home' })} onClick={(event) => navigateFromLink(event, () => onNavigate({ page: 'home' }))}>
          <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true" focusable="false">
            <rect width="32" height="32" rx="0" fill="var(--color-brand-mark)" />
            <path d="M16 5.2 L23.6 9 L23.6 17.2 C23.6 21 20.2 24.5 16 26.8 C11.8 24.5 8.4 21 8.4 17.2 L8.4 9 Z" fill="none" stroke="var(--color-brand-line)" strokeOpacity="0.14" strokeWidth="1" strokeLinejoin="round" />
            <path d="M11.8 15.9 L15.2 19.1 L20.6 12.1" fill="none" stroke="var(--color-brand-line)" strokeWidth="2.7" strokeLinecap="round" strokeLinejoin="round" opacity="0.96" />
            <circle cx="23.4" cy="7.2" r="1.7" fill="var(--color-brand-accent)" />
          </svg>
          <b>Blunt Code</b>
        </a>

        <nav className="rail-nav" aria-label="Main navigation">
          <ul className="rail-group">{items(PRIMARY).map((item) => <li key={item.route.page}>{link(item)}</li>)}</ul>

          {workspaceNav.length > 0 && (
            <div className="rail-workspace">
              {/* The name is a label, not a headline: one line, ellipsized, the
                  full name on hover — three ragged wrapped lines used to shove
                  the actual sections halfway down the rail. */}
              <p className="rail-group-label rail-ws-name" title={workspace?.name ?? undefined}>{workspace?.name ?? 'This workspace'}</p>
              <ul className="rail-group">
                {workspaceNav.map((section) => {
                  const active = isSameSection(route, section.route);
                  return (
                    <li key={section.key}>
                      <a
                        href={href(section.route)}
                        className={cn('rail-link', active && 'active')}
                        aria-current={active ? 'page' : undefined}
                        title={section.label}
                        onClick={(event) => navigateFromLink(event, () => onNavigate(section.route))}
                      >
                        {/* section.icon is a ready-made ReactNode (WorkspaceContext
                            owns those icons), not a component reference. */}
                        <span className="rail-link-icon" aria-hidden="true">{section.icon}</span>
                        <span className="rail-link-label">{section.label}</span>
                      </a>
                    </li>
                  );
                })}
              </ul>
            </div>
          )}

          <ul className="rail-group rail-group-secondary">{items(SECONDARY).map((item) => <li key={item.route.page}>{link(item)}</li>)}</ul>
        </nav>

        <div className="rail-foot">
          {/* One search affordance, and it is the thing the palette actually
              does. The old header advertised it as a "Ctrl K" pill — a keyboard
              shortcut badge worn as chrome, which is a template tell.

              It moves HERE, out of the navigation list. This rail is read
              positionally: the user's eye lands in the PRIMARY group (Home,
              Workspaces, Search, Tools) and reads down. Parking a text input
              ~500px above the list's midpoint put a *destination* control in
              the same column as *places*, which is why the rail read as two
              competing things. At the foot it sits with the other utilities,
              below every destination, where a shortcut affordance belongs. */}
          <button
            type="button"
            className="rail-search"
            onClick={openCommandPalette}
            title="Search and commands (Ctrl+K)"
          >
            <CommandIcon className="rail-search-icon" aria-hidden="true" />
            <span>{t('common.commands')}</span>
          </button>

          {/* Settings and About only. The theme toggle used to sit in this list
              as a full-width row with a text label — visually identical to a
              nav destination, so a twice-a-session preference got the same
              weight as Settings. It is now an icon button in the utility
              cluster below, which is what it is: a preference, not a place. */}
          <ul className="rail-group">
            {items(SETTINGS_PAGES).map((item) => <li key={item.route.page}>{link(item)}</li>)}
          </ul>

          <div className="rail-util">
            <SwitchButton
              className="rail-util-btn theme-toggle"
              theme={theme}
              onThemeChange={(next) => { if (next !== theme) onToggleTheme(); }}
              aria-label={theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')}
              title={theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')}
            />
            {/* The rail's utility row sits at the viewport bottom edge — a
                bottom-anchored menu pops up over the page or clips, and a
                right-anchored one detaches into the page's bottom-left
                corner. Opening straight up keeps the panel planted on the
                bell it belongs to. */}
            <NotificationsCenter routeKey={href(route)} side="top" align="start" />
            {seqArmed && <span className="seq-hint" aria-hidden="true">g…</span>}
            <UtilityMenu onShowShortcuts={onShowShortcuts} onClose={onClose} />
          </div>
        </div>
      </aside>

      {/* Phone bar (<=700px): brand, a drawer with every destination, and the
          same utilities as the rail foot — search, notifications, theme. */}
      <header className={cn('app-topbar', reduced && 'nav-no-motion')}>
        <a className="brand" aria-label="Blunt Code home" href={href({ page: 'home' })} onClick={(event) => navigateFromLink(event, () => onNavigate({ page: 'home' }))}>
          <svg className="brand-mark" viewBox="0 0 32 32" aria-hidden="true" focusable="false">
            <rect width="32" height="32" rx="0" fill="var(--color-brand-mark)" />
            <path d="M16 5.2 L23.6 9 L23.6 17.2 C23.6 21 20.2 24.5 16 26.8 C11.8 24.5 8.4 21 8.4 17.2 L8.4 9 Z" fill="none" stroke="var(--color-brand-line)" strokeOpacity="0.14" strokeWidth="1" strokeLinejoin="round" />
            <path d="M11.8 15.9 L15.2 19.1 L20.6 12.1" fill="none" stroke="var(--color-brand-line)" strokeWidth="2.7" strokeLinecap="round" strokeLinejoin="round" opacity="0.96" />
            <circle cx="23.4" cy="7.2" r="1.7" fill="var(--color-brand-accent)" />
          </svg>
          <b>Blunt Code</b>
        </a>
        <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
          <SheetTrigger asChild><Button variant="ghost" size="icon" className="rail-util-btn topbar-menu" aria-label="Open navigation" title="Menu"><Menu className="h-5 w-5" aria-hidden="true" /></Button></SheetTrigger>
          <SheetContent side="left" className="w-72 bg-[var(--color-surface)]">
            <SheetTitle>Blunt Code</SheetTitle>
            <SheetDescription>Pages and workspace sections</SheetDescription>
            <nav aria-label="Mobile navigation" className="mt-6" onClick={(event) => { if ((event.target as Element).closest('a')) setMobileOpen(false); }}>
              <ul className="rail-group">{items([...PRIMARY, ...SECONDARY, ...SETTINGS_PAGES]).map((item) => <li key={item.route.page}>{link(item)}</li>)}</ul>
              {workspaceNav.length > 0 && <><p className="rail-group-label rail-ws-name mt-6" title={workspace?.name ?? undefined}>{workspace?.name ?? 'This workspace'}</p><ul className="rail-group">{workspaceNav.map((section) => <li key={section.key}><a className={cn('rail-link', isSameSection(route, section.route) && 'active')} aria-current={isSameSection(route, section.route) ? 'page' : undefined} href={href(section.route)} onClick={(e) => navigateFromLink(e, () => onNavigate(section.route))}><span className="rail-link-icon" aria-hidden="true">{section.icon}</span><span className="rail-link-label">{section.label}</span></a></li>)}</ul></>}
            </nav>
          </SheetContent>
        </Sheet>
        <div className="nav-actions">
          {/* Command search, here rather than in a second bar.
              
              The mobile layout used to stack TWO headers: this one (brand +
              Menu + theme) and DesignTopbar below it (breadcrumb + a wide
              "Search commands  Ctrl K" button). That is ~110px of chrome
              before the first pixel of content on a 844px viewport, the app's
              name printed twice, and a search label that truncated to
              "Search comman…" at 412px.
              
              So the breadcrumb bar does not exist below 700px and its one
              genuinely useful control — opening the palette — moves up here to
              sit with the other utilities. The page title already names where
              you are, and the Menu sheet carries every destination including
              this workspace's own sections. */}
          <Button variant="ghost" size="icon" className="rail-util-btn" onClick={openCommandPalette} aria-label="Search and commands" title="Search and commands (Ctrl+K)">
            <CommandIcon className="h-4 w-4" aria-hidden="true" />
          </Button>
          <NotificationsCenter routeKey={href(route)} />
          <SwitchButton className={cn(buttonVariants({ variant: 'ghost', size: 'icon' }), 'rail-util-btn')} theme={theme} onThemeChange={(next) => { if (next !== theme) onToggleTheme(); }} aria-label={theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')} title={theme === 'dark' ? t('common.switchToLight') : t('common.switchToDark')} />
          <UtilityMenu onShowShortcuts={onShowShortcuts} onClose={onClose} />
        </div>
      </header>
    </>
  );
}

/** App-level utilities that are not destinations. The rail and the phone bar
 *  are both in the DOM (CSS picks one), so this menu is a component rather
 *  than a copy: shortcuts, language and Close stay reachable at every width. */
function UtilityMenu({ onShowShortcuts, onClose }: { onShowShortcuts?: () => void; onClose: () => void }) {
  const { t, locale, setLocale } = useT();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" className="rail-util-btn" aria-label="More options" title="More options">
          <MoreDots />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-[13rem] p-1">
        <DropdownMenuItem onSelect={() => onShowShortcuts?.()} className="gap-2 cursor-pointer">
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

function isSameSection(a: Route, b: Route): boolean {
  return a.page === b.page && a.id === b.id && ['workspace', 'files', 'history', 'pulls', 'pentest'].includes(a.page);
}


