import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '../api';
import type { Route } from '../lib/router';
import type { Finding, Scan } from '../types';
import { HistoryPage, HistoryTable } from './HistoryPage';
import { historyDateBands, scanMatchesDateRange } from '../lib/historyDates';

function compareFinding(id: string): Finding {
  return { id, analyzer_id: 'biome', severity: 'medium', category: 'maintainability', title: `Finding ${id}`, message: 'Something to fix.', relative_path: 'src/a.ts', start_line: 3 };
}

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>();
  return { ...actual, api: { ...actual.api, workspace: vi.fn(), scansPage: vi.fn(), scan: vi.fn(), compareScans: vi.fn(), trends: vi.fn(async () => []) } };
});

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function scan(overrides: Partial<Scan> & Pick<Scan, 'id' | 'state'>): Scan {
  return { workspace_id: 'ws-1', ...overrides };
}

async function renderTable(scans: Scan[]) {
  const host = document.createElement('div');
  document.body.append(host);
  const go = vi.fn<(route: Route) => void>();
  root = createRoot(host);
  await act(async () => { root.render(<HistoryTable scans={scans} go={go} />); });
  return { host, go };
}

function dataRows(host: HTMLElement) {
  return [...host.querySelectorAll<HTMLElement>('tbody tr')].filter((row) => !row.matches('.history-band-row, .history-detail-row'));
}

function bandHeaders(host: HTMLElement) {
  return [...host.querySelectorAll<HTMLTableCellElement>('tbody tr.history-band-row th')];
}

/** Row actions live in a Radix overflow menu: open one row's menu (its trigger
 *  is the only other visible control beside "Open report") and return its items. */
async function openRowMenu(row: HTMLElement) {
  const trigger = row.querySelector<HTMLButtonElement>('button[aria-label^="Actions for scan"]');
  expect(trigger, 'row exposes an actions menu').toBeInstanceOf(HTMLElement);
  await act(async () => {
    trigger!.dispatchEvent(new MouseEvent('pointerdown', { button: 0, bubbles: true, cancelable: true }));
  });
  await act(async () => {});
  return [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')];
}

/** Pick one item from the currently open row menu (Radix selects on click/Enter). */
async function pickMenuItem(label: string) {
  const item = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((candidate) => candidate.textContent === label);
  expect(item, `no "${label}" menu item`).toBeInstanceOf(HTMLElement);
  await act(async () => {
    item!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
    item!.click();
  });
  await act(async () => {});
}

async function closeRowMenu() {
  await act(async () => {
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
  });
  await act(async () => {});
}

function menuTrigger(row: HTMLElement) {
  return row.querySelector('button[aria-label^="Actions for scan"]');
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.useRealTimers();
});

describe('historyDateBands buckets', () => {
  const now = new Date('2026-03-15T12:00:00').getTime();

  it('sorts scans into Today / Yesterday / This week / Earlier by finished_at', () => {
    const bands = historyDateBands([
      scan({ id: 'old', state: 'completed', finished_at: '2026-03-01T10:00:00' }),
      scan({ id: 'week', state: 'completed', finished_at: '2026-03-12T10:00:00' }),
      scan({ id: 'yesterday', state: 'completed', finished_at: '2026-03-14T23:59:00' }),
      scan({ id: 'today', state: 'completed', finished_at: '2026-03-15T08:30:00' }),
    ], now);
    expect(bands.map(({ band }) => band)).toEqual(['Today', 'Yesterday', 'This week', 'Earlier']);
    expect(bands.map(({ scans }) => scans.map((entry) => entry.id))).toEqual([['today'], ['yesterday'], ['week'], ['old']]);
  });

  it('prefers finished_at over started_at when both exist', () => {
    const bands = historyDateBands([scan({ id: 's1', state: 'completed', started_at: '2026-02-20T10:00:00', finished_at: '2026-03-15T09:00:00' })], now);
    expect(bands[0]?.band).toBe('Today');
  });

  it('falls back to started_at when a scan never finished', () => {
    const bands = historyDateBands([scan({ id: 's1', state: 'running', started_at: '2026-03-13T10:00:00', finished_at: null })], now);
    expect(bands[0]?.band).toBe('This week');
  });

  it('puts missing or invalid dates into Earlier', () => {
    const bands = historyDateBands([
      scan({ id: 'undated', state: 'queued' }),
      scan({ id: 'broken', state: 'failed', started_at: 'not-a-date' }),
    ], now);
    expect(bands.map(({ band }) => band)).toEqual(['Earlier']);
    expect(bands[0]?.scans.map((entry) => entry.id)).toEqual(['undated', 'broken']);
  });

  it('drops empty bands instead of rendering bare headers', () => {
    const bands = historyDateBands([scan({ id: 'today-only', state: 'completed', finished_at: '2026-03-15T11:00:00' })], now);
    expect(bands).toHaveLength(1);
    expect(bands[0]?.band).toBe('Today');
  });
});

describe('HistoryTable date bands', () => {
  beforeEach(() => { vi.useFakeTimers(); vi.setSystemTime(new Date('2026-03-15T12:00:00').getTime()); });

  it('groups rows under spanning band headers in chronological order', async () => {
    const iso = (offsetHoursAgo: number) => new Date(new Date('2026-03-15T12:00:00').getTime() - offsetHoursAgo * 3_600_000).toISOString();
    const { host } = await renderTable([
      scan({ id: 'scan-now', state: 'completed', profile: 'now', finished_at: iso(2) }),
      scan({ id: 'scan-yesterday', state: 'completed', profile: 'yesterday', finished_at: iso(26) }),
      scan({ id: 'scan-week', state: 'completed', profile: 'week', finished_at: iso(72) }),
      scan({ id: 'scan-old', state: 'completed', profile: 'old', finished_at: iso(24 * 30) }),
    ]);
    const bands = bandHeaders(host);
    expect(bands.map((header) => header.textContent)).toEqual(['Today', 'Yesterday', 'This week', 'Earlier']);
    expect(bands.map((header) => header.colSpan)).toEqual([5, 5, 5, 5]);
    const sequence = [...host.querySelectorAll('tbody tr')].map((row) => row.classList.contains('history-band-row') ? `band:${row.textContent}` : `row:${row.querySelector('.profile-badge')?.textContent}`);
    expect(sequence).toEqual(['band:Today', 'row:now', 'band:Yesterday', 'row:yesterday', 'band:This week', 'row:week', 'band:Earlier', 'row:old']);
  });

  it('adds a faint absolute stamp beside recent relative dates', async () => {
    const iso = (offsetHoursAgo: number) => new Date(new Date('2026-03-15T12:00:00').getTime() - offsetHoursAgo * 3_600_000).toISOString();
    const { host } = await renderTable([
      scan({ id: 'recent', state: 'completed', finished_at: iso(2) }),
      scan({ id: 'ancient', state: 'completed', finished_at: iso(24 * 30) }),
    ]);
    const rows = dataRows(host);
    const recentStamp = rows[0].querySelector('.history-when')!;
    expect(recentStamp.querySelector('.history-relative')?.textContent).toContain('hours ago');
    expect(recentStamp.querySelector('.history-abs')?.textContent).not.toBe(''); // "Sep 15, 10:00"-style stamp
    expect(rows[0].querySelector('td')?.getAttribute('title')).toContain('2026'); // full timestamp in the tooltip
    expect(rows[1].querySelector('.history-relative')?.textContent).toContain('2026');
  });

  /* Loop 149. `relativeTime` degrades to a bare date past a week, and the
     absolute stamp used to be gated to `age < 7 days` — so every older row got
     exactly one label and five scans on the same day rendered five identical
     strings. The clock is now added precisely when the relative label stops
     distinguishing rows. */
  it('adds the clock to old rows, because a bare date cannot tell same-day scans apart', async () => {
    const at = (iso: string) => new Date(iso).toISOString();
    const { host } = await renderTable([
      scan({ id: 'old-a', state: 'completed', finished_at: at('2026-02-10T09:15:00Z') }),
      scan({ id: 'old-b', state: 'completed', finished_at: at('2026-02-10T16:40:00Z') }),
      // Minutes apart, same minute on the clock: the case minute precision
      // could not resolve. Two scans seconds apart is routine for --watch and
      // for a CI rerun, so the stamp has to carry seconds to do its job.
      scan({ id: 'old-c', state: 'completed', finished_at: at('2026-02-10T16:41:07Z') }),
      scan({ id: 'old-d', state: 'completed', finished_at: at('2026-02-10T16:41:52Z') }),
    ]);
    const rows = dataRows(host);
    // Both rows fall in the same band and share a date; the stamp is the only
    // thing that tells them apart, so it must be present on all of them...
    for (const row of rows) {
      // Locale-agnostic: this box renders "10 Feb 2026", en-US renders "Feb 10".
      expect(row.querySelector('.history-relative')?.textContent).toMatch(/Feb.*10|10.*Feb/);
      expect(row.querySelector('.history-abs')?.textContent).not.toBe('');
    }
    // ...and no two rows may end up with the same rendered label.
    const labels = rows.map((row) => row.querySelector('.history-when')?.textContent);
    expect(new Set(labels).size).toBe(labels.length);
  });

  it('does not add a second stamp to a row whose relative label still orders it', async () => {
    const iso = (offsetHoursAgo: number) => new Date(new Date('2026-03-15T12:00:00').getTime() - offsetHoursAgo * 3_600_000).toISOString();
    const { host } = await renderTable([
      scan({ id: 'yesterday', state: 'completed', finished_at: iso(26) }),
    ]);
    // "Yesterday" is a distinct, self-ordering label — a second stamp beside it
    // is the redundancy loop 144 removed elsewhere.
    const row = dataRows(host)[0];
    expect(row.querySelector('.history-relative')?.textContent).toBe('Yesterday');
    expect(row.querySelector('.history-abs')).toBeNull();
  });
});

describe('HistoryTable expandable rows', () => {
  const detailed = (id: string, overrides: Partial<Scan> = {}): Scan => scan({
    id,
    state: 'completed_with_warnings',
    profile: 'deep',
    started_at: '2026-03-15T09:00:00Z',
    finished_at: '2026-03-15T09:04:30Z',
    total_findings: 4,
    error_summary: 'ruff crashed on generated files',
    analyzer_runs: [{ analyzer_id: 'biome', status: 'success' }, { analyzer_id: 'ruff', status: 'failed' }],
    ...overrides,
  });

  it('reveals a spanning detail strip with timestamps, profile, warning, and analyzer pills on demand', async () => {
    const { host } = await renderTable([detailed('scan-1'), detailed('scan-2', { error_summary: null, analyzer_runs: [] })]);
    expect(host.querySelector('.history-detail-row')).toBeNull();
    const disclose = host.querySelector<HTMLButtonElement>('.history-disclose')!;
    expect(disclose.getAttribute('aria-expanded')).toBe('false');
    await act(async () => { disclose.click(); });
    expect(disclose.getAttribute('aria-expanded')).toBe('true');
    expect(host.querySelectorAll('.history-detail-row')).toHaveLength(1);
    const cell = host.querySelector<HTMLTableCellElement>('.history-detail-row td')!;
    expect(cell.colSpan).toBe(5);
    const detail = cell.querySelector('.history-detail')!;
    const meta = detail.textContent!;
    expect(meta).toContain('Started');
    expect(meta).toContain('Finished');
    expect(meta).toContain('deep');
    expect(detail.querySelector('.inline-warning')?.textContent).toBe('Warning: ruff crashed on generated files');
    const pills = [...detail.querySelectorAll('.history-analyzers .state')];
    expect(pills.map((pill) => pill.className)).toEqual(['state success', 'state failed']);
    expect(pills.map((pill) => pill.textContent)).toEqual(['success', 'failed']);
  });

  it('toggles closed again without leaving the strip behind', async () => {
    const { host } = await renderTable([detailed('scan-1')]);
    const disclose = host.querySelector<HTMLButtonElement>('.history-disclose')!;
    await act(async () => { disclose.click(); });
    await act(async () => { disclose.click(); });
    expect(host.querySelector('.history-detail-row')).toBeNull();
    expect(disclose.getAttribute('aria-expanded')).toBe('false');
  });

  it('omits the warning block and analyzer list when a scan has neither', async () => {
    const { host } = await renderTable([scan({ id: 'scan-1', state: 'completed' })]);
    await act(async () => { host.querySelector<HTMLButtonElement>('.history-disclose')!.click(); });
    const detail = host.querySelector('.history-detail')!;
    expect(detail.querySelector('.inline-warning')).toBeNull();
    expect(detail.querySelector('.history-analyzers')).toBeNull();
    expect(detail.textContent).toContain('Started');
  });

  it('keeps expansions independent per row', async () => {
    const { host } = await renderTable([detailed('scan-1'), detailed('scan-2', { error_summary: null, analyzer_runs: [] })]);
    const [first, second] = [...host.querySelectorAll('.history-disclose')] as HTMLButtonElement[];
    await act(async () => { first.click(); });
    expect(first.getAttribute('aria-expanded')).toBe('true');
    expect(second.getAttribute('aria-expanded')).toBe('false');
    expect(host.querySelectorAll('.history-detail-row')).toHaveLength(1);
  });

  it('explains discovery coverage from the snapshot: selected vs candidate, skip reasons, exclusions', async () => {
    const withSnapshot = detailed('scan-1', {
      snapshot: {
        candidate_file_count: 120,
        selected_file_count: 84,
        skip_counts: { symlink: 2, generated_content: 31, excluded_user: 3 },
        exclusions: ['build/**', 'vendor/**'],
      },
    });
    const { host } = await renderTable([withSnapshot]);
    await act(async () => { host.querySelector<HTMLButtonElement>('.history-disclose')!.click(); });
    const coverage = host.querySelector('.history-coverage')!;
    expect(coverage.textContent).toContain('Selected 84 of 120 candidate files');
    expect(coverage.textContent).toContain('2 symlinks');
    expect(coverage.textContent).toContain('31 as generated artifacts');
    expect(coverage.textContent).toContain('3 by your exclusions');
    expect(coverage.textContent).toContain('2 exclusions in effect');
  });

  it('omits the coverage line when the scan carries no snapshot', async () => {
    const { host } = await renderTable([detailed('scan-1')]);
    await act(async () => { host.querySelector<HTMLButtonElement>('.history-disclose')!.click(); });
    expect(host.querySelector('.history-coverage')).toBeNull();
  });
});

describe('HistoryTable scan rows', () => {
  it('drops the always-zero New/Fixed columns (list items never carry those counts)', async () => {
    const { host } = await renderTable([scan({ id: 's1', state: 'completed', new_count: 5, fixed_count: 2 })]);
    const headers = [...host.querySelectorAll('thead th')].map((th) => th.textContent!.trim());
    expect(headers).not.toContain('New');
    expect(headers).not.toContain('Fixed');
    expect(dataRows(host)[0]!.querySelectorAll('td')).toHaveLength(5);
    expect((host.querySelector('.history-band') as HTMLTableCellElement | null)?.colSpan).toBe(5);
  });

  it('shows the scan profile as a badge beside the state pill, only when present', async () => {
    const { host } = await renderTable([
      scan({ id: 'scan-1', state: 'completed', profile: 'deep' }),
      scan({ id: 'scan-2', state: 'completed' }),
    ]);
    const badges = [...host.querySelectorAll('.profile-badge')];
    expect(badges.map((badge) => badge.textContent)).toEqual(['deep']);
    // The state pill uses the shared scanStateDisplay label (sentence case), not raw snake_case
    expect(badges[0].closest('td')?.textContent).toContain('Completed');
  });

  it('renders severity-composed counts inline, zero buckets omitted', async () => {
    const { host } = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 20, critical_count: 2, high_count: 5, medium_count: 10, low_count: 3 })]);
    const cell = host.querySelector('.findings-inline')!;
    expect(cell.getAttribute('title')).toBe('2 critical · 5 high · 10 medium · 3 low');
    expect(cell.textContent).toContain('2 critical');
    expect(cell.textContent).toContain('5 high');
    expect(cell.textContent).toContain('10 medium');
    expect(cell.textContent).toContain('3 low');
    expect(cell.querySelectorAll('.findings-sev')).toHaveLength(4); // one colored figure per nonzero bucket
  });

  it('omits zero-severity buckets instead of rendering "0 critical"', async () => {
    const { host } = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 480, low_count: 480 })]);
    const cell = host.querySelector('.findings-inline')!;
    expect(cell.textContent).toBe('480 low');
    expect(cell.querySelector('.sev-low')).not.toBeNull();
    expect(cell.querySelector('.findings-total')).toBeNull(); // total equals the sum — no leading duplicate
  });

  it('leads with the full total when findings exceed the four categorized buckets', async () => {
    const { host } = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 11230, critical_count: 4, high_count: 11224 })]);
    const cell = host.querySelector('.findings-inline')!;
    expect(cell.querySelector('.findings-total')?.textContent).toBe('11,230');
    expect(cell.textContent).toContain('4 critical');
    expect(cell.textContent).toContain('11,224 high');
  });

  it('renders a muted zero instead of counts when a scan found nothing', async () => {
    const { host } = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 0 })]);
    expect(host.querySelector('.findings-zero')?.textContent).toBe('0');
    expect(host.querySelector('.findings-inline')).toBeNull();
  });

  it('keeps one visible control per row: Open report plus the overflow menu, exports inside the menu only for terminal scans with findings', async () => {
    const { host } = await renderTable([
      scan({ id: 'scan-1', state: 'completed', total_findings: 5 }),
      scan({ id: 'scan-2', state: 'running', total_findings: 5 }),
      scan({ id: 'scan-3', state: 'completed', total_findings: 0 }),
    ]);
    const rows = dataRows(host);
    for (const row of rows) {
      expect([...row.querySelectorAll('button')].filter((button) => button.textContent === 'Open report')).toHaveLength(1);
    }

    const finishedMenu = await openRowMenu(rows[0]);
    // Standalone table (no compare wiring from the page) — exports only; the
    // page-level tests below cover the "Compare with…" items.
    expect(finishedMenu.map((item) => item.textContent)).toEqual(['Export Markdown', 'Export JSON', 'Export SARIF', 'Export HTML']);
    await closeRowMenu();

    // A running scan offers neither exports nor compare — no menu at all…
    expect(menuTrigger(rows[1])).toBeNull();
    // …and neither does a clean scan with zero findings in the standalone table.
    expect(menuTrigger(rows[2])).toBeNull();
  });

  it('marks only the newest warning or failed scan row with a status hint', async () => {
    const warned = await renderTable([
      scan({ id: 'scan-1', state: 'completed_with_warnings', total_findings: 4 }),
      scan({ id: 'scan-2', state: 'completed_with_warnings', total_findings: 4 }),
    ]);
    const rows = dataRows(warned.host);
    expect(rows[0].className).toBe('row-warning');
    expect(rows[1].className).toBe('');

    const failed = await renderTable([scan({ id: 'scan-1', state: 'failed', total_findings: 0 })]);
    expect(dataRows(failed.host)[0]?.className).toBe('row-danger');

    const clean = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 0 })]);
    expect(dataRows(clean.host)[0]?.className).toBe('');
  });

  it('still routes Open report to the scan page', async () => {
    const { host, go } = await renderTable([scan({ id: 'scan-1', state: 'completed', total_findings: 1 })]);
    const open = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Open report')!;
    await act(async () => { open.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'scan', id: 'scan-1' });
  });
});

describe('HistoryTable date filters', () => {
  // Built from LOCAL Date parts, then serialized — the assertions hold in every timezone.
  const midnight = new Date(2026, 2, 15, 0, 0, 0, 0); // local midnight of Mar 15
  const justBefore = new Date(midnight.getTime() - 60_000); // 23:59 local Mar 14

  async function renderFiltered(scans: Scan[], dateFrom?: string, dateTo?: string) {
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<HistoryTable scans={scans} go={vi.fn()} dateFrom={dateFrom} dateTo={dateTo} />); });
    return host;
  }

  it('parses From/To as local day bounds, not UTC midnights', async () => {
    const atMidnight = scan({ id: 'midnight', state: 'completed', total_findings: 1, finished_at: midnight.toISOString() });
    const beforeMidnight = scan({ id: 'late', state: 'completed', total_findings: 2, finished_at: justBefore.toISOString() });

    const fromHost = await renderFiltered([atMidnight, beforeMidnight], '2026-03-15');
    expect(fromHost.querySelector('.findings-total')?.textContent).toBe('1'); // local 00:00 belongs to From-day

    const toHost = await renderFiltered([atMidnight, beforeMidnight], undefined, '2026-03-14');
    expect(toHost.querySelector('.findings-total')?.textContent).toBe('2'); // 23:59 belongs to To-day
  });

  it('shows a filter empty state instead of a bare table when no scan matches the dates', async () => {
    const host = await renderFiltered([scan({ id: 's1', state: 'completed', finished_at: midnight.toISOString() })], '2027-01-01');
    expect(host.textContent).toContain('No scans match these dates');
    expect(host.querySelector('table')).toBeNull();
  });

  it('keeps the table when no date filters are set', async () => {
    const host = await renderFiltered([scan({ id: 's1', state: 'completed', finished_at: midnight.toISOString() })]);
    expect(host.querySelector('table')).not.toBeNull();
  });
});

describe('HistoryTable server paging', () => {
  const basePaging = (overrides: Partial<import('./HistoryPage').HistoryPaging> = {}): import('./HistoryPage').HistoryPaging => ({
    page: 1, pageSize: 6, total: 8, hasNext: true, onPage: vi.fn(), ...overrides,
  });

  it('renders the server slice untouched and drives onPage instead of slicing locally', async () => {
    const onPage = vi.fn();
    const scans = Array.from({ length: 6 }, (_, index) => scan({ id: `s${index}`, state: 'completed', finished_at: '2026-03-15T10:00:00Z' }));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<HistoryTable scans={scans} go={vi.fn()} paging={basePaging({ page: 2, total: 14, hasNext: true, onPage })} />); });
    expect(dataRows(host)).toHaveLength(6); // no double slicing of the served page
    expect(host.querySelector('output')!.textContent).toBe('Page 2 of 3');
    // The toolbar owns the scan total when server paging is active — no duplicate "Showing x–y of n" line.
    expect(host.querySelector('.history-pagination-count')).toBeNull();
    const [previous, next] = [...host.querySelectorAll<HTMLButtonElement>('.history-pagination button')];
    await act(async () => { previous.click(); });
    await act(async () => { next.click(); });
    expect(onPage).toHaveBeenNthCalledWith(1, 1);
    expect(onPage).toHaveBeenNthCalledWith(2, 3);
  });

  it('keeps the standalone "Showing x–y of n" line when no server paging is wired (embeds without a toolbar)', async () => {
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    const scans = Array.from({ length: 6 }, (_, index) => scan({ id: `s${index}`, state: 'completed', finished_at: '2026-03-15T10:00:00Z' }));
    await act(async () => { root.render(<HistoryTable scans={scans} go={vi.fn()} />); });
    expect(host.querySelector('.history-pagination-count')?.textContent).toBe('Showing 1 to 6 of 6 scans');
  });

  it('disables Previous on the first page and Next when the server reports no further pages', async () => {
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<HistoryTable scans={[scan({ id: 's0', state: 'completed' })]} go={vi.fn()} paging={basePaging({ page: 1, total: 13, hasNext: false })} />); });
    const buttons = [...host.querySelectorAll<HTMLButtonElement>('.history-pagination button')];
    expect(buttons[0].disabled).toBe(true);
    expect(buttons[1].disabled).toBe(true);
  });

  it('shows the empty state only when the whole history is empty, not on a transient over-range page', async () => {
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<HistoryTable scans={[]} go={vi.fn()} paging={basePaging({ page: 4, total: 18, hasNext: false })} />); });
    expect(host.querySelector('.history-pagination')).not.toBeNull();
    expect(host.textContent).not.toContain('No scans yet');
  });
});

describe('HistoryTable accessibility caption (Loop W6)', () => {
  it('names the history table for screen readers', async () => {
    const { host } = await renderTable([scan({ id: 's1', state: 'completed' })]);
    expect(host.querySelector('table caption')?.textContent).toBe('Scan history for this workspace');
  });
});

describe('HistoryPage', () => {
  // Built from LOCAL Date parts so the filter assertions hold in every timezone.
  const localIso = (year: number, month: number, day: number) => new Date(year, month - 1, day, 12, 0, 0).toISOString();
  const onAug29 = (id: string): Scan => scan({ id, state: 'completed', started_at: localIso(2026, 8, 29), finished_at: localIso(2026, 8, 29) });
  const offRange = (id: string, day: number): Scan => scan({ id, state: 'completed', started_at: localIso(2026, 8, day), finished_at: localIso(2026, 8, day) });

  function mockPages(pages: Scan[][], total: number) {
    vi.mocked(api.workspace).mockResolvedValue({ id: 'ws-1', name: 'Example API', root_path: 'C:\\code\\example-api' });
    vi.mocked(api.scansPage).mockImplementation(async (_id: string, page: number, pageSize: number, q?: { date_from?: string; date_to?: string }) => {
      const hasDate = !!(q?.date_from || q?.date_to);
      const flat = pages.flat();
      const workspaceTotal = total;
      if (!hasDate) {
        const items = pages[page - 1] ?? [];
        return {
          items,
          total: workspaceTotal,
          page,
          page_size: pageSize,
          has_next: (page - 1) * pageSize + items.length < workspaceTotal,
        };
      }
      const pool = flat.filter((s) => scanMatchesDateRange(s, q?.date_from, q?.date_to));
      const t = pool.length;
      const start = (page - 1) * pageSize;
      const items = pool.slice(start, start + pageSize);
      return {
        items,
        total: t,
        page,
        page_size: pageSize,
        has_next: start + items.length < t,
        total_unfiltered: flat.length,
        ...(q?.date_from ? { date_from: q.date_from } : {}),
        ...(q?.date_to ? { date_to: q.date_to } : {}),
      };
    });
  }

  async function renderPage() {
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<HistoryPage workspaceId="ws-1" go={vi.fn<(route: Route) => void>()} />); });
    await act(async () => {});
    return host;
  }

  beforeEach(() => {
    vi.mocked(api.workspace).mockReset();
    vi.mocked(api.scansPage).mockReset();
    vi.mocked(api.scan).mockReset();
    vi.mocked(api.compareScans).mockReset();
    window.history.replaceState(null, '', '/');
  });

  afterEach(() => { window.history.replaceState(null, '', '/'); });

  it('restores the page from ?page= on mount and keeps the param in sync on navigation', async () => {
    mockPages([Array.from({ length: 6 }, (_, i) => offRange(`a${i}`, 10 + i)), Array.from({ length: 6 }, (_, i) => offRange(`b${i}`, 20 + i)), [offRange('c0', 28)]], 13);
    window.history.replaceState(null, '', '/workspaces/ws-1/scans?page=3&sort=asc');
    const host = await renderPage();
    expect(api.scansPage).toHaveBeenCalledWith('ws-1', 3, 6, { signal: expect.any(AbortSignal) });
    expect(host.querySelector('output')!.textContent).toBe('Page 3 of 3');
    const [previous] = [...host.querySelectorAll<HTMLButtonElement>('.history-pagination button')];
    await act(async () => { previous!.click(); });
    await act(async () => {});
    expect(window.location.search).toBe('?page=2&sort=asc'); // other params survive
    expect(host.querySelector('output')!.textContent).toBe('Page 2 of 3');
  });

  it('uses server-side date bounds and paging; the toolbar count is the only place totals repeat', async () => {
    mockPages([
      [onAug29('a1'), offRange('x1', 10), onAug29('a2'), offRange('x2', 11), offRange('x3', 12), offRange('x4', 13)],
      [offRange('x5', 14), onAug29('a3')],
    ], 8);
    const host = await renderPage();
    vi.mocked(api.scansPage).mockClear();

    const from = host.querySelector<HTMLInputElement>('input[aria-label="Filter from date"]')!;
    const nativeSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      nativeSetter.call(from, '2026-08-29');
      from.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => {});

    expect(api.scansPage).toHaveBeenCalledWith('ws-1', 1, 6, { date_from: '2026-08-29', signal: expect.any(AbortSignal) });
    expect(dataRows(host)).toHaveLength(3);
    expect(host.querySelector('.history-count')!.textContent).toBe('3 of 8 scans');
    expect(host.querySelector('output')!.textContent).toBe('Page 1 of 1');
    expect(host.querySelector('.history-pagination')).not.toBeNull();
  });

  it('reports the reader\'s position in the history, not just its size', async () => {
    mockPages([Array.from({ length: 6 }, (_, i) => onAug29(`s${i}`))], 17);
    const host = await renderPage();
    // "17 scans" alone never reconciled with "Page 1 of 3" and six rows on
    // screen - the reader had to do the subtraction. The range rides along.
    expect(host.querySelector('.history-count')!.textContent).toBe('17 scans · 1–6');
  });

  it('omits the range when everything fits on one page - "1-6 of 6" is arithmetic with no payoff', async () => {
    mockPages([Array.from({ length: 4 }, (_, i) => onAug29(`s${i}`))], 4);
    const host = await renderPage();
    expect(host.querySelector('.history-count')!.textContent).toBe('4 scans');
  });

  it('clears the filter back to normal server paging', async () => {
    mockPages([[onAug29('a1'), offRange('x1', 10)]], 2);
    const host = await renderPage();
    const clear = host.querySelector<HTMLButtonElement>('.history-toolbar .ws-filter-clear');
    expect(clear).toBeNull(); // no filter yet, nothing to clear
    expect(host.querySelector('.history-count')!.textContent).toBe('2 scans');
    const from = host.querySelector<HTMLInputElement>('input[aria-label="Filter from date"]')!;
    const nativeSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      nativeSetter.call(from, '2026-08-29');
      from.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => {});
    expect(host.querySelector('.history-count')!.textContent).toBe('1 of 2 scans');
    await act(async () => { host.querySelector<HTMLButtonElement>('.history-toolbar .ws-filter-clear')!.click(); });
    await act(async () => {});
    expect(host.querySelector('.history-pagination button')).not.toBeNull(); // controls return
    expect(host.querySelector('.history-count')!.textContent).toBe('2 scans'); // full total again, once
  });

  describe('compare workflow', () => {
    const olderScan = scan({ id: 'older', state: 'completed', finished_at: localIso(2026, 8, 20), total_findings: 40 });
    const newerScan = scan({ id: 'newer', state: 'completed', finished_at: localIso(2026, 8, 29), total_findings: 35 });

    function mockComparePages(pages: Scan[][]) {
      mockPages(pages, pages.flat().length);
      vi.mocked(api.scan).mockImplementation(async (id: string) => pages.flat().find((entry) => entry.id === id) ?? null);
      vi.mocked(api.compareScans).mockResolvedValue({
        available: true,
        current_scan_id: 'newer',
        previous_scan_id: 'older',
        summary: { new: 1, fixed: 2, persistent: 3 },
        new: [compareFinding('n1')],
        fixed: [compareFinding('f1'), compareFinding('f2')],
        persistent: [compareFinding('p1')],
        not_evaluated: [],
      });
    }

    async function clickButton(host: HTMLElement, label: string) {
      const button = [...host.querySelectorAll('button')].find((candidate) => candidate.textContent === label);
      expect(button, `no "${label}" button`).toBeInstanceOf(HTMLElement);
      await act(async () => { button!.click(); });
      await act(async () => {});
    }

    it('offers a visible "Compare latest two scans" that opens the panel directly, with seconds in the stamps', async () => {
      mockComparePages([[newerScan, olderScan]]);
      const host = await renderPage();
      await clickButton(host, 'Compare latest two scans');
      await act(async () => {});
      expect(api.compareScans).toHaveBeenCalledWith('newer', 'older');
      expect(window.location.search).toBe('?compare=newer&with=older');
      const sub = host.querySelector('.compare-sub')!.textContent!;
      expect(sub).toMatch(/\d{1,2}:\d{2}:\d{2}/); // two scans a minute apart must not read the same
      expect([...host.querySelectorAll('button')].some((button) => button.textContent === 'Compare latest two scans')).toBe(false);
      await clickButton(host, 'Close comparison');
      expect(host.querySelector('.compare-panel')).toBeNull();
    });

    it('walks selection: strip appears on compare pick, other rows offer "Compare with this", picking completes the pair', async () => {
      mockComparePages([[newerScan, olderScan]]);
      const host = await renderPage();
      // One visible control per row: "Open report" + the row's overflow menu.
      const rows = dataRows(host);
      expect(rows).toHaveLength(2);
      for (const row of rows) {
        expect([...row.querySelectorAll('button')].filter((button) => button.textContent === 'Open report')).toHaveLength(1);
        expect(menuTrigger(row)).not.toBeNull();
      }

      await openRowMenu(rows[0]);
      await pickMenuItem('Compare with…'); // first row = newer
      const strip = host.querySelector('.compare-strip')!;
      expect(strip.getAttribute('role')).toBe('region');
      expect(strip.getAttribute('aria-label')).toBe('Scan comparison selection');
      expect(strip.textContent).toContain('Comparing the');
      expect(strip.textContent).toContain('35'); // the base scan's finding count
      expect(strip.textContent).toContain("pick a second scan from a row's actions menu");
      expect(window.location.search).toBe('?compare=newer');
      expect(host.querySelector('.compare-base-tag')?.textContent).toBe('Base scan');
      const secondMenu = await openRowMenu(dataRows(host)[1]);
      expect(secondMenu.map((item) => item.textContent)).toContain('Compare with this');
      await pickMenuItem('Compare with this'); // second row = older
      expect(api.compareScans).toHaveBeenCalledWith('newer', 'older'); // ordered (newer, older)
      expect(window.location.search).toBe('?compare=newer&with=older');
      expect(host.querySelector('.compare-panel')).not.toBeNull();
      expect(host.querySelector('.compare-headline')!.textContent).toContain('1 new');
      expect(host.querySelector('.compare-strip')).toBeNull();
      // Pair complete: row menus KEEP a compare entry so the pair can be
      // changed without closing the panel first — picking it restarts the
      // selection with that scan as the new base.
      const finalMenu = await openRowMenu(dataRows(host)[0]);
      expect(finalMenu.map((item) => item.textContent)).toEqual(['Compare with…', 'Export Markdown', 'Export JSON', 'Export SARIF', 'Export HTML']);
      await closeRowMenu();
    });

    it('restarts the selection when a compare menu item is picked while a comparison is open', async () => {
      mockComparePages([[newerScan, olderScan]]);
      const host = await renderPage();
      const rows = dataRows(host);
      await openRowMenu(rows[0]);
      await pickMenuItem('Compare with…');
      const secondMenu = await openRowMenu(dataRows(host)[1]);
      expect(secondMenu.map((item) => item.textContent)).toContain('Compare with this');
      await pickMenuItem('Compare with this');
      expect(host.querySelector('.compare-panel')).not.toBeNull();
      // With the panel up, picking Compare with… on a row abandons the old
      // pair and starts a fresh selection rooted at that row's scan.
      await openRowMenu(dataRows(host)[1]);
      await pickMenuItem('Compare with…');
      expect(host.querySelector('.compare-panel')).toBeNull();
      expect(host.querySelector('.compare-strip')).not.toBeNull();
      expect(window.location.search).toBe('?compare=older');
    });

    it('exits via Cancel compare and via Escape', async () => {
      mockComparePages([[newerScan, olderScan]]);
      const host = await renderPage();
      const rows = dataRows(host);
      await openRowMenu(rows[0]);
      await pickMenuItem('Compare with…');
      expect(host.querySelector('.compare-strip')).not.toBeNull();
      await clickButton(host, 'Cancel compare');
      expect(host.querySelector('.compare-strip')).toBeNull();
      expect(window.location.search).toBe('');
      const freshMenu = await openRowMenu(dataRows(host)[0]);
      expect(freshMenu.map((item) => item.textContent)).toContain('Compare with…');
      await closeRowMenu();

      await openRowMenu(dataRows(host)[0]); // selection again…
      await pickMenuItem('Compare with…');
      await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })); }); // …Esc is the keyboard way out
      await act(async () => {});
      expect(host.querySelector('.compare-strip')).toBeNull();
      expect(window.location.search).toBe('');
    });

    it('restores a completed comparison from a ?compare=&with= deep link, ordering the request newest-first', async () => {
      mockComparePages([[newerScan, olderScan]]);
      window.history.replaceState(null, '', '/?compare=older&with=newer'); // deliberately reversed
      const host = await renderPage();
      expect(api.compareScans).toHaveBeenCalledWith('newer', 'older');
      expect(host.querySelector('.compare-panel')).not.toBeNull();
      expect(host.querySelector('.compare-headline')!.textContent).toContain('2 fixed');
      expect(host.querySelector('.compare-strip')).toBeNull();
    });

    it('gates cancelled scans behind a partial-scan acceptance and skips non-comparable states', async () => {
      const cancelled = scan({ id: 'part', state: 'cancelled', finished_at: localIso(2026, 8, 28), total_findings: 9 });
      const failed = scan({ id: 'bad', state: 'failed', finished_at: localIso(2026, 8, 27), total_findings: 2 });
      mockComparePages([[newerScan, cancelled, failed]]);
      const host = await renderPage();
      const rows = dataRows(host);
      expect(rows).toHaveLength(3);
      // failed is terminal but never comparable — its menu carries exports only
      const failedMenu = await openRowMenu(rows[2]);
      expect(failedMenu.map((item) => item.textContent)).toEqual(['Export Markdown', 'Export JSON', 'Export SARIF', 'Export HTML']);
      await closeRowMenu();
      // cancelled is comparable, gated behind the explicit "compare anyway" strip
      await openRowMenu(rows[1]);
      await pickMenuItem('Compare with…');
      const strip = host.querySelector('.compare-strip--warning')!;
      expect(strip.textContent).toContain('partial scan');
      expect(window.location.search).toBe(''); // nothing committed yet
      await clickButton(host, 'Compare anyway');
      expect(window.location.search).toBe('?compare=part');
      await openRowMenu(rows[0]);
      await pickMenuItem('Compare with this');
      expect(api.compareScans).toHaveBeenCalledWith('newer', 'part'); // newer scan is still "current"
    });
  });
});
