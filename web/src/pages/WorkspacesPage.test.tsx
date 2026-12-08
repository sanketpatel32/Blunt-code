import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Workspace } from '../types';
import { filterWorkspacesByTag, sortWorkspaces, WorkspacesPage } from './WorkspacesPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function workspace(overrides: Partial<Workspace> & Pick<Workspace, 'id' | 'name'>): Workspace {
  return { root_path: `C:\\code\\${overrides.id}`, ...overrides };
}

const fixtures = [
  workspace({ id: 'ws-alpha', name: 'Alpha', tags: ['go', 'cli', 'windows', 'legacy'], risk: { grade: 'B', score: 41.6 }, last_scan_at: '2026-03-12T10:00:00', latest_scan: { id: 's-a', workspace_id: 'ws-alpha', state: 'completed', finished_at: '2026-03-12T10:00:00', total_findings: 8, critical_count: 1, high_count: 4, medium_count: 1, low_count: 2 } }),
  workspace({ id: 'ws-beta', name: 'beta', tags: ['Windows'], risk: { grade: 'A', score: 3.2 }, last_scan_at: '2026-03-14T09:00:00', latest_scan: { id: 's-b', workspace_id: 'ws-beta', state: 'completed_with_warnings', finished_at: '2026-03-14T09:00:00', total_findings: 1, critical_count: 0, high_count: 0, medium_count: 0, low_count: 1 } }),
  workspace({ id: 'ws-gamma', name: 'Gamma' }),
];

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
}

/** Mirrors GET /workspaces?sort=&order=&tag=&search=&page= so UI tests exercise server-driven list behavior. */
const fetchMock = vi.fn((input: string) => {
  if (String(input).split('?')[0] !== '/api/v1/workspaces') return Promise.resolve(json([]));
  const u = new URL(input, 'http://local.test');
  let list = [...fixtures];
  const tagNeedle = u.searchParams.get('tag')?.trim() ?? '';
  if (tagNeedle) list = filterWorkspacesByTag(list, tagNeedle);
  const searchNeedle = u.searchParams.get('search')?.trim().toLowerCase() ?? '';
  if (searchNeedle) {
    list = list.filter((w) => {
      if ((w.name ?? '').toLowerCase().includes(searchNeedle)) return true;
      return (w.tags ?? []).some((t) => t.toLowerCase().includes(searchNeedle));
    });
  }
  const sortRaw = u.searchParams.get('sort') ?? 'last_opened';
  const order = u.searchParams.get('order') === 'asc' ? 'asc' : 'desc';
  // last_opened is a different server ordering; the mock leaves fixture order so mapping a column to it shows up.
  if (sortRaw === 'name' || sortRaw === 'findings' || sortRaw === 'last_scan') list = sortWorkspaces(list, sortRaw, order);
  const page = Math.max(1, Number(u.searchParams.get('page') ?? '1'));
  const pageSize = Math.max(1, Number(u.searchParams.get('page_size') ?? '25'));
  const total = list.length;
  const items = list.slice((page - 1) * pageSize, page * pageSize);
  return Promise.resolve(json({ items, total, page, page_size: pageSize, has_next: page * pageSize < total }));
});

async function renderPage() {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<WorkspacesPage go={() => {}} onAdd={() => {}} notify={() => {}} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

function rowNames(host: HTMLElement) {
  return [...host.querySelectorAll('.ws-table tbody .ws-name')].map((name) => name.textContent);
}

function sortButton(host: HTMLElement, label: string) {
  return [...host.querySelectorAll<HTMLButtonElement>('.ws-table thead .th-sort')].find((button) => button.textContent!.startsWith(label))!;
}

async function click(host: HTMLElement, label: string) {
  await act(async () => { sortButton(host, label).click(); });
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  vi.useRealTimers();
  fetchMock.mockClear();
});

describe('sortWorkspaces ordering', () => {
  it('defaults to last scan descending and keeps never-scanned workspaces last in both directions', () => {
    expect(sortWorkspaces(fixtures, 'last_scan', 'desc').map((entry) => entry.id)).toEqual(['ws-beta', 'ws-alpha', 'ws-gamma']);
    expect(sortWorkspaces(fixtures, 'last_scan', 'asc').map((entry) => entry.id)).toEqual(['ws-alpha', 'ws-beta', 'ws-gamma']);
  });

  it('compares names case-insensitively and falls back to zero findings for unscanned workspaces', () => {
    expect(sortWorkspaces(fixtures, 'name', 'asc').map((entry) => entry.name)).toEqual(['Alpha', 'beta', 'Gamma']);
    expect(sortWorkspaces(fixtures, 'name', 'desc').map((entry) => entry.name)).toEqual(['Gamma', 'beta', 'Alpha']);
    expect(sortWorkspaces(fixtures, 'findings', 'desc').map((entry) => entry.id)).toEqual(['ws-alpha', 'ws-beta', 'ws-gamma']);
    expect(sortWorkspaces(fixtures, 'findings', 'asc').map((entry) => entry.id)).toEqual(['ws-gamma', 'ws-beta', 'ws-alpha']);
  });
});

describe('WorkspacesPage sortable columns', () => {
  it('renders newest-scanned first before any interaction', async () => {
    const host = await renderPage();
    expect(rowNames(host)).toEqual(['beta', 'Alpha', 'Gamma']);
    const active = host.querySelector('.ws-table thead .th-sort.active');
    expect(active?.textContent).toContain('Last scan');
    expect(host.querySelector('.ws-table thead th[aria-sort="descending"]')).not.toBeNull();
    expect(active?.querySelector('.sort-arrow')?.textContent).toBe('▼');
  });

  it('sorts by name ascending on first click, flips to descending on the second, and moves the arrow', async () => {
    const host = await renderPage();
    await click(host, 'Workspace');
    expect(rowNames(host)).toEqual(['Alpha', 'beta', 'Gamma']);
    expect(sortButton(host, 'Workspace').className).toBe('th-sort active');
    expect(sortButton(host, 'Workspace').querySelector('.sort-arrow')?.textContent).toBe('▲');
    expect(host.querySelector('.ws-table thead th[aria-sort="ascending"]')).not.toBeNull();
    await click(host, 'Workspace');
    expect(rowNames(host)).toEqual(['Gamma', 'beta', 'Alpha']);
    expect(sortButton(host, 'Workspace').querySelector('.sort-arrow')?.textContent).toBe('▼');
  });

  it('asks the server for last-scan ordering, not last-opened', async () => {
    const host = await renderPage();
    const sorts = () => fetchMock.mock.calls.map(([input]) => new URL(String(input), 'http://local.test')).filter((u) => u.pathname === '/api/v1/workspaces').map((u) => u.searchParams.get('sort'));
    expect(sorts()).toEqual(['last_scan']);
    await click(host, 'Workspace');
    await click(host, 'Last scan');
    expect(sorts()).toEqual(['last_scan', 'name', 'last_scan']);
    expect(sorts()).not.toContain('last_opened');
  });

  it('switches columns with a fresh descending sort for counts and dates', async () => {
    const host = await renderPage();
    await click(host, 'Findings');
    expect(rowNames(host)).toEqual(['Alpha', 'beta', 'Gamma']);
    expect(sortButton(host, 'Findings').className).toBe('th-sort active');
    expect(sortButton(host, 'Last scan').className).toBe('th-sort');
    await click(host, 'Findings');
    expect(rowNames(host)).toEqual(['Gamma', 'beta', 'Alpha']);
    await click(host, 'Last scan');
    expect(rowNames(host)).toEqual(['beta', 'Alpha', 'Gamma']);
  });
});

/** Types into the tag filter the way a real user does (native value setter bypasses React's value tracking). */
async function typeTagQuery(host: HTMLElement, value: string) {
  const input = host.querySelector<HTMLInputElement>('input[aria-label="Filter by tag"]')!;
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => {
    setter.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

describe('WorkspacesPage server paging', () => {
  it('disables Next when the envelope has_next is false even if total implies another page', async () => {
    const many = Array.from({ length: 30 }, (_, i) =>
      workspace({ id: `ws-${i}`, name: `Workspace ${i}` }),
    );
    const fetch = vi.fn((input: string) => {
      if (String(input).split('?')[0] !== '/api/v1/workspaces') return Promise.resolve(json([]));
      return Promise.resolve(json({
        items: many.slice(0, 25),
        total: 30,
        page: 1,
        page_size: 25,
        has_next: false,
      }));
    });
    vi.stubGlobal('fetch', fetch);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<WorkspacesPage go={() => {}} onAdd={() => {}} notify={() => {}} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const nav = host.querySelector('nav[aria-label="Workspaces pagination"]');
    expect(nav).not.toBeNull();
    const next = [...nav!.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Next');
    expect(next).toBeDefined();
    expect(next!.disabled).toBe(true);
    await act(async () => { root.unmount(); });
    document.body.replaceChildren();
    vi.unstubAllGlobals();
  });
});

describe('WorkspacesPage row tags and filter (Loop W2)', () => {
  it('shows up to two tag chips per row and collapses the rest into +N', async () => {
    vi.useFakeTimers();
    const host = await renderPage();
    const rows = [...host.querySelectorAll('.ws-table tbody tr')];
    const alphaTags = rows[1]!.querySelectorAll('.ws-tags .tag');
    // Alpha carries four tags; only two render plus a +N chip whose title lists the hidden ones.
    expect([...alphaTags].map((chip) => chip.textContent)).toEqual(['go', 'cli', '+2']);
    expect(alphaTags[2]!.getAttribute('title')).toBe('windows, legacy');
    expect(rows[0]!.querySelectorAll('.ws-tags .tag')).toHaveLength(1);
    expect(rows[2]!.querySelector('.ws-tags')).toBeNull(); // no tags, no list
  });

  it('filters rows once typing settles and restores every row when cleared', async () => {
    vi.useFakeTimers();
    const host = await renderPage();
    expect(rowNames(host)).toEqual(['beta', 'Alpha', 'Gamma']);

    await typeTagQuery(host, 'win');
    await act(async () => { vi.advanceTimersByTime(150); });
    expect(rowNames(host)).toEqual(['beta', 'Alpha', 'Gamma']); // debounce still pending
    await act(async () => { vi.advanceTimersByTime(100); });
    expect(rowNames(host)).toEqual(['beta', 'Alpha']); // both carry a *windows* tag (case-insensitive)
    // Server-paged list: toolbar uses the filtered total only (not "N of M" vs full corpus).
    expect(host.querySelector('.ws-count')?.textContent).toBe('2 workspaces');

    await typeTagQuery(host, '');
    expect(rowNames(host)).toEqual(['beta', 'Alpha', 'Gamma']); // clearing bypasses the debounce
    expect(host.querySelector('.ws-count')?.textContent).toBe('3 workspaces');
  });

  it('keeps the sort order inside the filtered slice and shows the empty state for unknown tags', async () => {
    vi.useFakeTimers();
    const host = await renderPage();
    expect(filterWorkspacesByTag(fixtures, 'CLI').map((entry) => entry.id)).toEqual(['ws-alpha']); // pure helper is case-insensitive too

    await typeTagQuery(host, 'zzz-not-a-tag');
    await act(async () => { vi.advanceTimersByTime(250); });
    expect(host.querySelectorAll('.ws-table tbody tr')).toHaveLength(0);
    expect(host.querySelector('.empty h2')?.textContent).toBe('No workspaces match this tag');
    expect(host.textContent).toContain('zzz-not-a-tag');
  });
});

describe('WorkspacesPage risk chips (Loop W3)', () => {
  it('grades the RISK column from the latest finished scan — the same math as the board', async () => {
    vi.useFakeTimers();
    const host = await renderPage();
    const rows = [...host.querySelectorAll('.ws-table tbody tr')];
    const betaRisk = rows[0]!.querySelector('.ws-risk')!;
    expect(betaRisk.textContent).toBe('A'); // grade only; compact
    expect(betaRisk.querySelector('[data-grade]')!.getAttribute('data-grade')).toBe('A');
    expect(betaRisk.getAttribute('title')).toBe('Weighted risk score 1 from the latest finished scan');
    // The fixture's stale payload `risk: { grade: 'B', score: 41.6 }` MUST lose to
    // the computed grade — no endpoint populates that field, the client does the math.
    const alphaRisk = rows[1]!.querySelector('.ws-risk')!;
    expect(alphaRisk.textContent).toBe('C');
    expect(alphaRisk.querySelector('[data-grade]')!.getAttribute('data-grade')).toBe('C');
    expect(alphaRisk.getAttribute('title')).toBe('Weighted risk score 34 from the latest finished scan');
    expect(rows[2]!.querySelector('.ws-risk')).toBeNull(); // never scanned → no chip
    expect(rows[2]!.querySelector('.ws-cell-risk')?.textContent).toBe('Never scanned');
  });
});

describe('WorkspacesPage remove-dialog focus', () => {
  it('returns focus to the row actions trigger after Escape dismisses removal', async () => {
    const host = await renderPage();
    const row = [...host.querySelectorAll<HTMLElement>('.ws-table tbody tr')].find((candidate) => candidate.textContent?.includes('Alpha'))!;
    const trigger = row.querySelector<HTMLButtonElement>('button[aria-label^="Actions for"]')!;
    await act(async () => {
      trigger.dispatchEvent(new MouseEvent('pointerdown', { button: 0, bubbles: true, cancelable: true }));
    });
    await act(async () => {});
    const item = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((candidate) => candidate.textContent === 'Remove workspace…')!;
    await act(async () => {
      item.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
      item.click();
    });
    await act(async () => {});
    const dialog = host.querySelector('dialog');
    expect(dialog?.textContent).toContain('Remove this workspace?');
    await act(async () => {
      dialog!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
      await new Promise((resolve) => window.setTimeout(resolve, 0));
    });
    expect(host.querySelector('dialog')).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });
});

describe('WorkspacesPage missing workspace folder (#62)', () => {
  it('badges a workspace whose folder is gone and disables its scan and file actions', async () => {
    const missing = workspace({ id: 'ws-gone', name: 'Gone', root_path: 'C:\\temp\\gone', root_missing: true, root_problem: 'missing' });
    const healthy = workspace({ id: 'ws-ok', name: 'Healthy', root_missing: false });
    fetchMock.mockImplementationOnce(() => Promise.resolve(json({ items: [missing, healthy], total: 2, page: 1, page_size: 25, has_next: false })));
    const host = await renderPage();
    const rows = [...host.querySelectorAll<HTMLTableRowElement>('tbody tr')];
    const gone = rows.find((row) => row.textContent?.includes('Gone'))!;
    const ok = rows.find((row) => row.textContent?.includes('Healthy'))!;
    const badge = gone.querySelector('.root-missing-badge');
    expect(badge?.textContent).toBe('Folder missing');
    expect(badge?.getAttribute('title')).toContain('C:\\temp\\gone no longer exists');
    expect(gone.className).toContain('ws-row-missing');
    expect(gone.querySelector('.ws-name-link')?.getAttribute('aria-label')).toContain('folder missing');
    const scan = [...gone.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Scan')!;
    expect(scan.disabled).toBe(true);
    expect(scan.title).toContain('Restore the folder or remove this workspace');
    expect(ok.querySelector('.root-missing-badge')).toBeNull();
    expect([...ok.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Scan')!.disabled).toBe(false);
  });
});
