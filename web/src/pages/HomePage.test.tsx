import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import type { RecentScanItem, Scan, ScanSummary, Workspace } from '../types';
import { HomePage } from './HomePage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

const go = vi.fn<(route: Route) => void>();
const notify = vi.fn<(notice: Notice) => void>();

function anHourAgo() {
  return new Date(Date.now() - 3_600_000).toISOString();
}

function scanItem(overrides: Partial<RecentScanItem> = {}): RecentScanItem {
  return {
    id: 'scan-1',
    workspace_id: 'ws-1',
    workspace_name: 'Example API',
    state: 'completed',
    profile: 'standard',
    started_at: anHourAgo(),
    finished_at: anHourAgo(),
    total_findings: 21,
    critical_count: 3,
    high_count: 4,
    medium_count: 9,
    low_count: 5,
    info_count: 0,
    ...overrides,
  };
}

/** Latest-scan payload hung off a workspace — what the ledger and verdict grade. */
function latestScan(overrides: Partial<Scan> = {}): Scan {
  return {
    id: 'scan-1',
    workspace_id: 'ws-1',
    state: 'completed',
    started_at: anHourAgo(),
    finished_at: anHourAgo(),
    total_findings: 21,
    critical_count: 3,
    high_count: 4,
    medium_count: 9,
    low_count: 5,
    info_count: 0,
    ...overrides,
  };
}

const summary: ScanSummary = {
  workspaces_total: 5,
  workspaces_scanned: 3,
  critical_count: 3,
  high_count: 4,
  medium_count: 9,
  low_count: 5,
  info_count: 0,
  total_findings: 21,
  scans_total: 12,
  scans_last_7d: 6,
  active_scans: 1,
};

function workspaceItem(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Example API',
    root_path: 'C:\\code\\example',
    languages: ['Python'],
    latest_scan: latestScan(),
    ...overrides,
  };
}

/** Envelope for `api.workspacesPage` (Home dashboard ledger). */
function workspacesPage(items: Workspace[], total?: number, statsFleet?: { scanned_workspaces: number; partial_assessments: number }) {
  const t = total ?? items.length;
  const env = { items, total: t, page: 1, page_size: 25, has_next: t > 25 } as {
    items: Workspace[];
    total: number;
    page: number;
    page_size: number;
    has_next: boolean;
    statsFleet?: { scanned_workspaces: number; partial_assessments: number };
  };
  if (statsFleet) env.statsFleet = statsFleet;
  return env;
}

/** `sort=findings` mirrors the API: `COALESCE(latest.total_findings, -1)` from each workspace's newest scan row. */
function findingsSortKey(workspace: Workspace): number {
  const latest = workspace.latest_scan;
  if (!latest) return -1;
  return latest.total_findings ?? 0;
}

/** Resolves GET /workspaces?... the way the API does for Home + riskiest-workspace probe. */
function workspacesGETResponse(input: string, payload: unknown): unknown {
  const url = new URL(input, 'http://127.0.0.1');
  if (url.pathname !== '/api/v1/workspaces') return payload;
  const page = Math.max(1, parseInt(url.searchParams.get('page') ?? '1', 10) || 1);
  const pageSize = Math.min(100, Math.max(1, parseInt(url.searchParams.get('page_size') ?? '25', 10) || 25));
  const sort = url.searchParams.get('sort') ?? '';
  const order = url.searchParams.get('order') ?? 'desc';
  let items: Workspace[] = [];
  let total = 0;
  if (Array.isArray(payload)) {
    items = payload as Workspace[];
    total = items.length;
  } else if (payload && typeof payload === 'object' && 'items' in (payload as object)) {
    const env = payload as { items: Workspace[]; total?: number };
    items = env.items ?? [];
    total = typeof env.total === 'number' ? env.total : items.length;
  }
  const search = (url.searchParams.get('search') ?? '').trim().toLowerCase();
  if (search) {
    items = items.filter((w) => [w.name, w.root_path, ...(w.languages ?? [])].some((value) => (value ?? '').toLowerCase().includes(search)));
    total = items.length;
  }
  if (sort === 'findings') {
    const dir = order === 'asc' ? 1 : -1;
    items = [...items].sort((a, b) => {
      const va = findingsSortKey(a);
      const vb = findingsSortKey(b);
      if (va !== vb) return dir * (va - vb);
      const tie = a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
      return order === 'asc' ? tie : -tie;
    });
  }
  if (pageSize === 1 && sort === 'findings' && order === 'desc') {
    const row = items[0];
    return { items: row ? [row] : [], total, page: 1, page_size: 1, has_next: total > 1 };
  }
  const start = (page - 1) * pageSize;
  const slice = items.slice(start, start + pageSize);
  return { items: slice, total, page, page_size: pageSize, has_next: start + slice.length < total };
}

/** GET /api/v1/workspaces (paged list), not POST create nor /workspaces/{id}. */
function isWorkspacesListGET(input: string, init?: RequestInit): boolean {
  if (init?.method && init.method !== 'GET') return false;
  return input.split('?')[0] === '/api/v1/workspaces';
}

/** Recent activity feed: GET /api/v1/scans?limit=…&offset=… */
function isRecentScansGET(input: string, init?: RequestInit): boolean {
  if (init?.method && init.method !== 'GET') return false;
  return input.split('?')[0] === '/api/v1/scans';
}

/** GET /api/v1/stats — fields HomePage reads for workspace count and 7-day sparkline. */
function statsEnvelope(summary: ScanSummary, workspaceTotal: number, opts?: { scannedWorkspaces?: number; partial?: number; lastAssessmentAt?: string }) {
  const scansByDay = Array.from({ length: 7 }, (_, i) => ({
    date: `2026-01-${String(i + 1).padStart(2, '0')}`,
    total: i === 6 ? (summary.scans_last_7d ?? 0) : 0,
    completed: 0,
  }));
  const scannedWs = opts?.scannedWorkspaces ?? summary.workspaces_scanned;
  return {
    workspaces: workspaceTotal,
    scanned_workspaces: scannedWs,
    partial_assessments: opts?.partial ?? 0,
    last_assessment_at: opts?.lastAssessmentAt ?? '',
    scans: { total: summary.scans_total, completed: summary.workspaces_scanned, running: summary.active_scans },
    findings: {
      severity: {
        critical: summary.critical_count,
        high: summary.high_count,
        medium: summary.medium_count,
        low: summary.low_count,
        info: summary.info_count,
      },
      total: summary.total_findings,
    },
    suppressions: 0,
    scans_by_day: scansByDay,
    generated_at: '2026-01-07T12:00:00Z',
  };
}

function homeFetchMock(
  scansPayload: unknown,
  workspacesPayload: unknown = workspacesPage([workspaceItem()]),
  toolsPayload: unknown = { items: [{ id: 'ruff', ready: true }, { id: 'semgrep', ready: true }] },
) {
  return vi.fn((input: string, init?: RequestInit) => {
    if (input.includes('/scan-plan?')) return Promise.resolve(json({ profile: 'standard', selected_files: 1, candidate_files: 1, dependency_inputs: [], exclusions: [], skip_counts: {}, analyzers: [{ id: 'ruff', display_name: 'Ruff', planned: true, ready: true, registered: true, reason: 'Ready to run', network: 'none' }] }));
    if (isRecentScansGET(input, init)) return Promise.resolve(json(scansPayload));
    if (input.split('?')[0] === '/api/v1/workspaces' && init?.method === 'POST') return Promise.resolve(json({ id: 'ws-new', name: 'New', root_path: 'C:\\code\\new' }));
    if (isWorkspacesListGET(input, init)) return Promise.resolve(json(workspacesGETResponse(input, workspacesPayload)));
    if (input === '/api/v1/stats') {
      const s = typeof scansPayload === 'object' && scansPayload && 'summary' in (scansPayload as object)
        ? (scansPayload as { summary: ScanSummary }).summary
        : summary;
      const wt = typeof workspacesPayload === 'object' && workspacesPayload && 'total' in (workspacesPayload as object)
        ? (workspacesPayload as { total: number }).total
        : 1;
      let extra: { scannedWorkspaces?: number; partial?: number; lastAssessmentAt?: string } | undefined;
      if (typeof workspacesPayload === 'object' && workspacesPayload && 'items' in (workspacesPayload as object)) {
        const wp = workspacesPayload as { items: Workspace[]; statsFleet?: { scanned_workspaces: number; partial_assessments: number } };
        const items = wp.items;
        const partial = items.filter((w) => {
          const cov = w.latest_scan_coverage ?? w.assessment_coverage;
          return !!cov && (cov.failed > 0 || cov.warned > 0);
        }).length;
        const graded = items.filter((w) => {
          const latest = w.latest_scan;
          if (latest && (latest.state === 'completed' || latest.state === 'completed_with_warnings')) return true;
          const c = w.last_completed_scan;
          return !!(c && (c.state === 'completed' || c.state === 'completed_with_warnings'));
        }).length;
        const lastFinished = items
          .map((workspace) => workspace.latest_scan?.finished_at ?? workspace.last_completed_scan?.finished_at)
          .filter((value): value is string => Boolean(value))
          .sort()
          .at(-1);
        extra = {
          scannedWorkspaces: wp.statsFleet?.scanned_workspaces ?? graded,
          partial: wp.statsFleet?.partial_assessments ?? partial,
          lastAssessmentAt: lastFinished,
        };
      }
      return Promise.resolve(json(statsEnvelope(s, wt, extra)));
    }
    if (input.endsWith('/tools')) return Promise.resolve(json(toolsPayload));
    return Promise.resolve(json({ items: [] }));
  });
}

async function render(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<HomePage go={go} onAdd={() => {}} notify={notify} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

function findButton(host: HTMLElement, text: string) {
  return [...host.querySelectorAll('button')].find((button) => button.textContent?.includes(text));
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  localStorage.clear();
  go.mockClear();
  notify.mockClear();
});

describe('HomePage risk board — verdict', () => {
  it('keeps fleet verdict from global stats when the workspace list fails to load', async () => {
    const base = homeFetchMock({ scans: [], total: 0, summary });
    const fetchMock = vi.fn((input: string, init?: RequestInit) => isWorkspacesListGET(input, init)
      ? Promise.resolve(json({ error: { code: 'INTERNAL', message: 'database is locked' } }, 500))
      : base(input, init));
    const host = await render(fetchMock);
    expect(host.querySelector('.verdict-letter')?.getAttribute('data-grade')).toBe('D');
    expect(host.querySelector('.verdict-hero-num')?.textContent).toBe('21');
    // Activity tiles are hidden when the ledger fails so we do not invent "0/N scanned".
    expect(host.querySelector('.verdict-tiles')).toBeNull();
    expect(host.textContent).toContain("Couldn't load your workspaces");
  });

  it('grades the whole board with the backend formula (3c+4h+9m+5l → score 73, grade D)', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));

    expect(host.querySelector('.verdict-letter')?.getAttribute('data-grade')).toBe('D');
    expect(host.querySelector('.verdict-score')?.textContent).toContain('73');
    expect(host.textContent).toContain('Critical risk.');
    // Score explainability: the weighting travels on the grade tile, the band
    // meaning on the tile's label, and the scale as an inline band range — the
    // old four-tile ruler row is gone (one summary strip, no stacked bands).
    expect(host.querySelector('.verdict-grade')?.getAttribute('title')).toBe('Weighted risk score: critical ×10, high ×5, medium ×2, low ×1');
    expect(host.querySelector('.verdict-grade')?.getAttribute('aria-label')).toContain('Grade bands: A 0–4, B 5–19, C 20–49, D 50+');
    const range = host.querySelector('.verdict-bandrange');
    expect(range?.textContent).toContain('D');
    expect(range?.textContent).toContain('50+');
    // One hero number per view, carrying its composition right below.
    expect(host.querySelector('.verdict-hero-num')?.textContent).toBe('21');
    expect(host.querySelector('.verdict-bar')).not.toBeNull();
  });

  it('tallies severity from the latest completed scan of each workspace', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    // The hero figure and its scope sentence are separate lines now, so the
    // whitespace between them collapses and textContent has no word boundary.
    // The sentence a screen reader gets lives on the aria-label instead — this
    // asserts that string, and the two visible halves below.
    expect(host.querySelector('.verdict-hero .sr-only')?.textContent).toBe('21 findings across the latest completed scan of 1 workspace.');
    expect(host.querySelector('.verdict-hero-num')?.textContent).toBe('21');
    expect(host.querySelector('.verdict-hero-unit')?.textContent).toBe('findings');
    expect(host.querySelector('.verdict-hero-ctx')?.textContent).toContain('1 workspace');

    const bar = host.querySelector('.verdict-bar')!;
    expect(bar.querySelectorAll('i')).toHaveLength(4); // critical, high, medium, low — info is zero
    const legend = [...host.querySelectorAll('.verdict-legend li')];
    expect(legend.map((li) => li.textContent)).toEqual(['critical3', 'high4', 'medium9', 'low5', 'info0']);
  });

  it('pairs the grade with partial analyzer coverage instead of implying full assurance', async () => {
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      workspacesPage([
        workspaceItem({
          latest_scan: latestScan({ state: 'completed_with_warnings' }),
          latest_scan_coverage: { total: 5, succeeded: 3, failed: 1, warned: 1 },
        }),
      ]),
    ));

    const caveat = host.querySelector('.verdict-caveat');
    expect(caveat?.textContent).toContain('Partial coverage');
    expect(caveat?.textContent).toContain('1/1');
    const badge = host.querySelector('.ledger-partial-badge');
    expect(badge?.textContent).toBe('partial');
    expect(badge?.getAttribute('title')).toContain('3 of 5 analyzers ran');
    expect(badge?.getAttribute('title')).toContain("1 didn't run");
    expect(badge?.getAttribute('title')).toContain('1 with warnings');
  });

  it('keeps every ledger row in the DOM inside a bounded scroll viewport', async () => {
    const items = Array.from({ length: 30 }, (_, i) =>
      workspaceItem({ id: `ws-${i}`, name: `Service ${i}` }),
    );
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage(items, 30),
    ));
    const scroll = host.querySelector('.board-ledger .ledger-scroll');
    expect(scroll).not.toBeNull();
    expect(host.querySelectorAll('.ledger-scroll .ledger-row[data-workspace-id]')).toHaveLength(25);
  });

  it('pages the ledger for large fleets and names total count in the footer', async () => {
    const items = Array.from({ length: 110 }, (_, i) =>
      workspaceItem({
        id: `ws-${i}`,
        name: `Service ${i}`,
        latest_scan: latestScan({ id: `scan-${i}`, total_findings: 200 - i, critical_count: 1, high_count: 0, medium_count: 0, low_count: 0, info_count: 0 }),
      }),
    );
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage(items, 110, { scanned_workspaces: 90, partial_assessments: 0 }),
    ));
    expect(host.textContent).toContain('Showing 1–25 of 110 by risk');
    const page1Ids = [...host.querySelectorAll('.ledger-row[data-workspace-id]')].map((el) => el.getAttribute('data-workspace-id'));
    expect(page1Ids).toHaveLength(25);
    expect(page1Ids[0]).toBe('ws-0');
    expect(page1Ids[24]).toBe('ws-24');
    const next = findButton(host, 'Next');
    expect(next).toBeInstanceOf(HTMLElement);
    expect(next!.disabled).toBe(false);
    await act(async () => { next!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Showing 26–50 of 110 by risk');
    const page2Ids = [...host.querySelectorAll('.ledger-row[data-workspace-id]')].map((el) => el.getAttribute('data-workspace-id'));
    expect(page2Ids).toHaveLength(25);
    expect(page2Ids[0]).toBe('ws-25');
    expect(page2Ids[24]).toBe('ws-49');
    const union = new Set([...page1Ids, ...page2Ids]);
    expect(union.size).toBe(50);
  });

  it('renders the last partial ledger page without skipping rows (26 workspaces → 25 + 1)', async () => {
    const items = Array.from({ length: 26 }, (_, i) =>
      workspaceItem({
        id: `edge-${i}`,
        name: `Edge ${i}`,
        latest_scan: latestScan({ id: `scan-${i}`, total_findings: 100 - i, critical_count: 1, high_count: 0, medium_count: 0, low_count: 0, info_count: 0 }),
      }),
    );
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage(items, 26, { scanned_workspaces: 26, partial_assessments: 0 }),
    ));
    expect(host.querySelectorAll('.ledger-row[data-workspace-id]')).toHaveLength(25);
    await act(async () => {
      findButton(host, 'Next')!.click();
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(host.textContent).toContain('Showing 26–26 of 26 by risk');
    const lastIds = [...host.querySelectorAll('.ledger-row[data-workspace-id]')].map((el) => el.getAttribute('data-workspace-id'));
    expect(lastIds).toEqual(['edge-25']);
  });

  it('claims no partial caveat when every analyzer run completed cleanly', async () => {
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      workspacesPage([workspaceItem({ latest_scan_coverage: { total: 5, succeeded: 5, failed: 0, warned: 0 } })]),
    ));

    expect(host.querySelector('.verdict-caveat')).toBeNull();
    expect(host.querySelector('.ledger-partial-badge')).toBeNull();
  });

  it('shows the real activity stats in the rail, not scores invented by the UI', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));

    const rail = host.querySelector('.verdict-tiles')!;
    expect(rail.textContent).toContain('Scans · 7 days');
    expect(rail.textContent).toContain('6');
    expect(rail.textContent).toContain('Scanned');
    expect(rail.textContent).toContain('1/1'); // from the workspace list, not the stale summary shape
    expect(rail.textContent).toContain('Last scan');
    expect(rail.textContent).toContain('1h ago');
    expect(rail.textContent).not.toContain('1 hour ago');
    const lastScanTile = [...rail.querySelectorAll<HTMLElement>('.stat-tile')].find((tile) => tile.textContent?.includes('Last scan'))!;
    expect(lastScanTile.getAttribute('title')).toBeTruthy();
    // The glanceable visual summaries stay in the mobile DOM; CSS moves them
    // onto their own row instead of dropping the information at narrow widths.
    expect(host.querySelector('.verdict-donut svg')).not.toBeNull();
    expect(rail.querySelectorAll('.stat-tile-extra').length).toBeGreaterThan(0);
    expect(rail.textContent).toContain('Tools ready');
    expect(rail.textContent).toContain('2/2');
    // A count never appears twice: active scans live only in the header pill.
    expect(rail.textContent).not.toContain('Active scans');
    expect(host.querySelector('.board-live')?.textContent).toContain('1 scan running');
  });

  it('flags running scans in the page header badge', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary: { ...summary, active_scans: 2 } }));
    expect(host.querySelector('.board-live')?.textContent).toContain('2 scans running');
  });

  it('says not graded yet when workspaces exist but none finished a scan', async () => {
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary: { ...summary, active_scans: 0 } },
      workspacesPage([workspaceItem({ latest_scan: undefined })]),
    ));
    expect(host.querySelector('.verdict-grade')?.getAttribute('data-grade')).toBe('none');
    expect(host.textContent).toContain('No completed scans yet');
    // Ungraded: no scale context, and no hero count that would read as scanned-and-clean.
    expect(host.querySelector('.verdict-bandrange')).toBeNull();
    expect(host.querySelector('.verdict-hero-num')).toBeNull();
  });

  it('drills into findings search from the severity tally, pre-filtered to the worst band', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    // The action names the specific next step rather than a destination:
    // "Explore findings" said where the button was, this says what to do, and
    // it lands on exactly the band it promised.
    const explore = findButton(host, 'Fix the');
    expect(explore).toBeInstanceOf(HTMLElement);
    expect(explore!.textContent).toContain('critical');
    await act(async () => { explore!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'search', q: 'severity=critical' });
  });

  it('names the next step from the worst band present, not the largest count', async () => {
    // A board whose only findings are low must not shout about high. The verb
    // follows the band, so the prompt always points at the worst thing there is.
    const lowOnly = workspaceItem({
      id: 'ws-low', name: 'Mild',
      latest_scan: latestScan({ critical_count: 0, high_count: 0, medium_count: 0, low_count: 7, total_findings: 7 }),
    });
    const lowOnlySummary = { ...summary, critical_count: 0, high_count: 0, medium_count: 0, low_count: 7, info_count: 0, total_findings: 7 };
    const host = await render(homeFetchMock({ scans: [], total: 0, summary: lowOnlySummary }, workspacesPage([lowOnly])));
    expect(findButton(host, 'Skim the')).toBeInstanceOf(HTMLElement);
    expect(findButton(host, 'Fix the')).toBeUndefined();
  });
});

describe('HomePage risk board — ledger', () => {
  const sixtyWorkspaces = () => Array.from({ length: 60 }, (_, i) =>
    workspaceItem({ id: `p-${i}`, name: `Paged ${i}`, latest_scan: latestScan({ id: `scan-p-${i}`, total_findings: 100 - i }) }));
  /** Ledger requests only (the riskiest-workspace probe asks for page_size=1). */
  const ledgerCalls = (fetchMock: ReturnType<typeof vi.fn>) => fetchMock.mock.calls
    .map(([input]) => String(input))
    .filter((input) => input.startsWith('/api/v1/workspaces?') && input.includes('page_size=25'));

  it('restores the stored ledger page on mount instead of resetting it to page 1', async () => {
    localStorage.setItem('bluntcode.homeLedgerPage', '3');
    const fetchMock = homeFetchMock({ scans: [], total: 0, summary }, workspacesPage(sixtyWorkspaces(), 60));
    const host = await render(fetchMock);
    const calls = ledgerCalls(fetchMock);
    expect(calls.length).toBeGreaterThan(0);
    expect(calls.every((input) => new URL(input, 'http://x').searchParams.get('page') === '3')).toBe(true);
    expect(localStorage.getItem('bluntcode.homeLedgerPage')).toBe('3');
    expect(host.textContent).toContain('Showing 51–60 of 60 by risk');
  });

  it('ignores a garbage stored page', async () => {
    localStorage.setItem('bluntcode.homeLedgerPage', '2abc');
    const fetchMock = homeFetchMock({ scans: [], total: 0, summary }, workspacesPage(sixtyWorkspaces(), 60));
    await render(fetchMock);
    expect(ledgerCalls(fetchMock)[0]).toContain('page=1&');
  });

  it('resets the restored page to 1 once a new search settles', async () => {
    localStorage.setItem('bluntcode.homeLedgerPage', '2');
    const fetchMock = homeFetchMock({ scans: [], total: 0, summary }, workspacesPage(sixtyWorkspaces(), 60));
    const host = await render(fetchMock);
    expect(ledgerCalls(fetchMock).at(-1)).toContain('page=2&');
    const input = host.querySelector<HTMLInputElement>('.board-filter input')!;
    const nativeSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      nativeSetter.call(input, 'Paged');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 350)); });
    const last = new URL(ledgerCalls(fetchMock).at(-1)!, 'http://x').searchParams;
    expect(last.get('search')).toBe('Paged');
    expect(last.get('page')).toBe('1');
    expect(localStorage.getItem('bluntcode.homeLedgerPage')).toBe('1');
  });

  it('ranks workspaces by weighted risk and pushes never-scanned to the bottom', async () => {
    const risky = workspaceItem({ id: 'ws-risky', name: 'Risky Core', latest_scan: latestScan({ critical_count: 1, high_count: 1, medium_count: 0, low_count: 0, total_findings: 2 }) }); // 10+5 = 15 → B
    const mild = workspaceItem({ id: 'ws-mild', name: 'Mild Web', latest_scan: latestScan({ critical_count: 0, high_count: 0, medium_count: 0, low_count: 2, total_findings: 2 }) }); // 2 → A
    const fresh = workspaceItem({ id: 'ws-fresh', name: 'Fresh Add', latest_scan: undefined });
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      workspacesPage([fresh, mild, risky]), // shuffled on purpose
    ));

    const rows = [...host.querySelectorAll('.ledger-row')];
    expect(rows.map((row) => row.querySelector('.ledger-name')?.textContent)).toEqual(['Risky Core', 'Mild Web', 'Fresh Add']);
    expect(rows[0].querySelector('.ledger-grade')?.textContent).toBe('B');
    expect(rows[0].querySelector('.ledger-score')?.textContent).toContain('15');
    expect(rows[1].querySelector('.ledger-grade')?.textContent).toBe('A');
    expect(rows[2].querySelector('.ledger-grade')?.textContent).toBe('–');
    expect(rows[2].textContent).toContain('Never scanned');
    // The dashed tile is the ungraded signal; no second dash chip follows it.
    expect(rows[2].querySelector('.ledger-score')).toBeNull();
  });

  it('ignores non-terminal latest scans for risk and shows their live state instead', async () => {
    const running = workspaceItem({ id: 'ws-live', name: 'Live One', latest_scan: latestScan({ state: 'running', finished_at: null, critical_count: 9 }) });
    const host = await render(homeFetchMock({ scans: [], total: 0, summary }, workspacesPage([running])));

    expect(host.querySelector('.ledger-grade')?.textContent).toBe('–'); // running counts are not risk
    expect(host.textContent).toContain('Scan running');
    expect(host.querySelector('.verdict-grade')?.getAttribute('data-grade')).toBe('none');
  });

  it('navigates to the workspace from the ledger name and to workspaces from the footer', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    await act(async () => { host.querySelector<HTMLButtonElement>('.ledger-name')!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'workspace', id: 'ws-1' });
    const all = findButton(host, 'All workspaces');
    await act(async () => { all!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'workspaces' });
  });

  it('keeps one visible control per row: scan split-button, remove behind the overflow menu', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    // The row's forward action is the scan split-button…
    expect(host.querySelector('.ledger-row .ledger-actions button'));// scan action dropdown trigger lives in the row
    // …and the destructive action is NOT directly visible on the row: it lives
    // in the RowMenu, named for the workspace, behind its confirmation dialog.
    const menuTrigger = host.querySelector<HTMLButtonElement>('button[aria-label="More actions for Example API"]');
    expect(menuTrigger).not.toBeNull();
    const rowButtons = [...host.querySelectorAll('.ledger-actions button')];
    expect(rowButtons.map((button) => button.textContent)).not.toContain('Remove');
  });
});

describe('HomePage cancelled-scan fallback and trajectory', () => {
  it('grades from the last completed scan when the newest run was cancelled, and says so', async () => {
    const fallback = workspaceItem({
      id: 'ws-fb',
      name: 'Cancelled Then Good',
      latest_scan: latestScan({
        id: 'scan-dead',
        state: 'cancelled',
        finished_at: anHourAgo(),
        total_findings: 0,
        critical_count: 0,
        high_count: 0,
        medium_count: 0,
        low_count: 0,
      }),
      last_completed_scan: latestScan({
        id: 'scan-good',
        state: 'completed',
        finished_at: anHourAgo(),
        total_findings: 7,
        critical_count: 1,
        high_count: 1,
        medium_count: 2,
        low_count: 3, // 10+5+4+3 = 22 → C
        new_count: 1,
        fixed_count: 4,
      }),
    });
    const fallbackSummary = {
      ...summary,
      critical_count: 1,
      high_count: 1,
      medium_count: 2,
      low_count: 3,
      info_count: 0,
      total_findings: 7,
      workspaces_scanned: 1,
      workspaces_total: 1,
    };
    const host = await render(homeFetchMock({ scans: [], total: 0, summary: fallbackSummary }, workspacesPage([fallback])));

    // The row grades the completed report, not the dead run.
    expect(host.querySelector('.ledger-grade')?.textContent).toBe('C');
    expect(host.querySelector('.ledger-count')?.textContent).toContain('7 findings');
    // The verdict and the "N of M workspaces" count use the same rule.
    expect(host.querySelector('.verdict-letter')?.getAttribute('data-grade')).toBe('C');
    expect(host.querySelector('.verdict-tiles')?.textContent).toContain('1/1');
    expect(host.querySelector('.verdict-hero .sr-only')?.textContent).toBe('7 findings across the latest completed scan of 1 workspace.');
    // Honest note + honest state badge about the cancelled run.
    const note = host.querySelector('.ledger-fallback-note');
    expect(note?.textContent).toContain('Latest scan cancelled');
    expect(note?.textContent).toContain('results');
    expect(host.querySelector('.ledger-last')?.textContent).toContain('Cancelled');
    // Trajectory chip comes from the completed scan's comparison.
    const delta = host.querySelector('.ledger-delta');
    expect(delta?.textContent).toBe('↓ 4 fixed, ↑ 1 new');
    expect(delta?.getAttribute('title')).toBe('Since the previous completed scan');
    // The grade owns the row's color: the delta stays neutral ink even when
    // fixes outnumber new findings (no green tint beside a red grade).
    expect(delta?.className).not.toContain('--color-success');
  });

  it('keeps the honest ungraded row when a cancelled scan has no completed predecessor', async () => {
    const dead = workspaceItem({
      name: 'Only Cancelled',
      latest_scan: latestScan({
        state: 'cancelled',
        finished_at: anHourAgo(),
        total_findings: 0,
        critical_count: 0,
        high_count: 0,
        medium_count: 0,
        low_count: 0,
      }),
    });
    const host = await render(homeFetchMock({ scans: [], total: 0, summary }, workspacesPage([dead])));

    expect(host.querySelector('.ledger-grade')?.textContent).toBe('–');
    expect(host.querySelector('.ledger-score')).toBeNull();
    expect(host.textContent).toContain('Scan cancelled');
    expect(host.querySelector('.ledger-fallback-note')).toBeNull();
    expect(host.querySelector('.ledger-delta')).toBeNull();
    expect(host.querySelector('.verdict-grade')?.getAttribute('data-grade')).toBe('none');
  });

  it('omits the trajectory chip when the scan reports no fixes or new findings', async () => {
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([workspaceItem({ latest_scan: latestScan({ new_count: 0, fixed_count: 0 }) })]),
    ));
    expect(host.querySelector('.ledger-delta')).toBeNull();
  });

  it('keeps the trajectory chip neutral ink so the grade owns the color, even when risk rises', async () => {
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([workspaceItem({ latest_scan: latestScan({ new_count: 3, fixed_count: 1 }) })]),
    ));
    const delta = host.querySelector('.ledger-delta');
    expect(delta?.textContent).toBe('↓ 1 fixed, ↑ 3 new');
    expect(delta?.className).toContain('ledger-delta');
    expect(delta?.className).not.toContain('--color-warning');
    expect(delta?.className).not.toContain('--color-success');
  });

  it('pluralizes the hero line across the latest completed scans of several workspaces', async () => {
    const second = workspaceItem({
      id: 'ws-2',
      name: 'Second',
      latest_scan: latestScan({ total_findings: 5, critical_count: 0, high_count: 1, medium_count: 2, low_count: 0, info_count: 0 }),
    });
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      workspacesPage([workspaceItem(), second]),
    ));
    expect(host.textContent).toContain('across the latest completed scans of 2 workspaces.');
  });

  it('talks about analyzers and optional tools instead of engines', async () => {
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      undefined,
      { items: [{ id: 'ruff', ready: true }, { id: 'semgrep', ready: false }] },
    ));
    expect(host.querySelector('.verdict-tiles')?.textContent).toContain('Tools ready');
    const foot = host.querySelector('.board-foot-note')?.textContent ?? '';
    expect(foot).toContain('Manage optional analyzers');
    expect(foot).toContain('1/2 ready');
    expect(host.textContent).not.toContain('engine');
  });
});

describe('HomePage risk board — activity feed', () => {
  it('renders recent scans with state, profile, findings and relative time', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));

    const row = host.querySelector('.feed-list .feed-row')!;
    expect(row.querySelector('.feed-workspace')?.textContent).toBe('Example API');
    expect(row.querySelector('.state-tag.state-success')?.textContent).toBe('Completed');
    expect(row.querySelector('.feed-profile')?.textContent).toBe('standard');
    expect(row.querySelector('.feed-findings')?.textContent).toContain('21 findings');
    expect(row.querySelectorAll('.severity-dots i')).toHaveLength(4); // critical, high, medium, low; info is zero
    expect(row.querySelector('.feed-time')?.textContent).toBe('1 hour ago');
  });

  it('draws the trend from real per-scan totals, oldest to newest', async () => {
    const scans = [
      scanItem({ id: 'a', total_findings: 10 }),
      scanItem({ id: 'b', total_findings: 4 }),
      scanItem({ id: 'c', total_findings: 21 }),
    ];
    const host = await render(homeFetchMock({ scans, total: 3, summary }));
    const bars = host.querySelectorAll('.trend-bars i');
    expect(bars).toHaveLength(3);
    expect(host.querySelector('.board-trend-label')?.textContent).toContain('Findings per recent scan');
    expect(host.querySelector('.board-trend-label')?.textContent).toContain('older → newer');
  });

  it('hides the trend until at least two scans exist', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    expect(host.querySelector('.trend-bars')).toBeNull();
  });

  it('filters the feed by status chip', async () => {
    const scans = [
      scanItem({ id: 'scan-1', state: 'completed' }),
      scanItem({ id: 'scan-2', state: 'running', finished_at: null }),
      scanItem({ id: 'scan-3', state: 'completed_with_warnings' }),
    ];
    const host = await render(homeFetchMock({ scans, total: 3, summary }));
    const runningTab = [...host.querySelectorAll<HTMLButtonElement>('.feed-filter-btn')].find((b) => b.textContent === 'Running');
    expect(runningTab).toBeInstanceOf(HTMLElement);

    await act(async () => { runningTab!.click(); });
    const rows = host.querySelectorAll('.feed-list .feed-row');
    expect(rows).toHaveLength(1);
    expect(rows[0].querySelector('.state-tag.state-accent')?.textContent).toBe('Running');
  });

  it('navigates to the scan report and the workspace from a feed row', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem()], total: 1, summary }));
    const row = host.querySelector('.feed-list .feed-row')!;
    await act(async () => { row.querySelector<HTMLButtonElement>('.feed-detail')!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'scan', id: 'scan-1' });
    await act(async () => { row.querySelector<HTMLButtonElement>('.feed-workspace')!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'workspace', id: 'ws-1' });
  });

  it('reloads the activity feed when Try again is clicked after a transient error', async () => {
    let scansCalls = 0;
    const okPayload = { scans: [scanItem()], total: 1, summary };
    const base = homeFetchMock(okPayload);
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (isRecentScansGET(input, init)) {
        scansCalls += 1;
        if (scansCalls === 1) {
          return Promise.resolve(json({ error: { code: 'INTERNAL', message: 'upstream timeout' } }, 500));
        }
        return Promise.resolve(json(okPayload));
      }
      return base(input, init);
    });
    const host = await render(fetchMock);
    const activity = host.querySelector('.board-activity')!;
    expect(activity.querySelector('.error-panel')).not.toBeNull();
    expect(activity.textContent).toContain('upstream timeout');
    const tryAgain = [...activity.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Try again');
    expect(tryAgain).toBeDefined();
    await act(async () => { tryAgain!.click(); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(activity.querySelector('.feed-list .feed-row')).not.toBeNull();
    expect(scansCalls).toBeGreaterThanOrEqual(2);
  });

  it('shows the empty feed state and keeps the header scan primary available for the unscanned workspace', async () => {
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary: { ...summary, active_scans: 0 } },
      workspacesPage([workspaceItem()]),
    ));
    expect(host.textContent).toContain('No scans yet');
    expect(host.querySelector('.empty .empty-icon svg')).not.toBeNull();
    expect(host.querySelector('.board-live')).toBeNull();
    // A workspace exists even though it has never been scanned — the primary
    // stays available and targets it, instead of disabling itself.
    const runScan = findButton(host, 'Run scan');
    expect(runScan).toBeInstanceOf(HTMLElement);
    expect(runScan!.disabled).toBe(false);
  });
});

describe('HomePage risk board — feed regressions', () => {
  async function clickFilter(host: HTMLElement, label: string) {
    const tab = [...host.querySelectorAll<HTMLButtonElement>('.feed-filter-btn')].find((b) => b.textContent === label);
    expect(tab).toBeInstanceOf(HTMLElement);
    await act(async () => { tab!.click(); });
  }

  it('counts interrupted scans under Warnings and tones them as danger', async () => {
    const scans = [
      scanItem({ id: 'scan-1', state: 'interrupted', finished_at: null, total_findings: undefined, critical_count: 0, high_count: 0, medium_count: 0, low_count: 0 }),
      scanItem({ id: 'scan-2', state: 'completed' }),
    ];
    const host = await render(homeFetchMock({ scans, total: 2, summary }));
    await clickFilter(host, 'Warnings');

    const rows = host.querySelectorAll('.feed-list .feed-row');
    expect(rows).toHaveLength(1);
    expect(rows[0].querySelector('.state-tag.state-danger')?.textContent).toBe('Interrupted');
  });

  it('shows a dash instead of a findings count for scans that never finished', async () => {
    const unfinished = scanItem({ id: 'scan-1', state: 'cancelled', total_findings: undefined, critical_count: 0, high_count: 0, medium_count: 0, low_count: 0 });
    const clean = scanItem({ id: 'scan-2', total_findings: 0, critical_count: 0, high_count: 0, medium_count: 0, low_count: 0 });
    const host = await render(homeFetchMock({ scans: [unfinished, clean], total: 2, summary }));

    const rows = host.querySelectorAll('.feed-list .feed-row');
    // Unfinished rows keep the column aligned with a dash rather than inventing a count.
    expect(rows[0].querySelector('.feed-findings-text')?.textContent).toBe('—');
    expect(rows[1].querySelector('.feed-findings-text')?.textContent).toBe('0 findings'); // a completed 0 stays 0
  });

  it('quotes the tab label, not the raw filter key, when a filter has no matches', async () => {
    const host = await render(homeFetchMock({ scans: [scanItem({ state: 'running', finished_at: null })], total: 1, summary }));
    await clickFilter(host, 'Warnings');

    expect(host.querySelector('.board-empty-filter')?.textContent).toContain('No scans matching the “Warnings” filter.');
  });

  it('charts the scans on the selected feed tab so chart and list agree', async () => {
    const scans = [
      scanItem({ id: 'a', total_findings: 10 }),
      scanItem({ id: 'b', state: 'completed_with_warnings', total_findings: 5 }),
      scanItem({ id: 'c', state: 'completed_with_warnings', total_findings: 20 }),
      scanItem({ id: 'd', total_findings: 30 }),
    ];
    const host = await render(homeFetchMock({ scans, total: 4, summary }));
    expect(host.querySelectorAll('.trend-bars i')).toHaveLength(4); // All

    await clickFilter(host, 'Warnings');
    expect(host.querySelectorAll('.trend-bars i')).toHaveLength(2);

    await clickFilter(host, 'Completed');
    expect(host.querySelectorAll('.trend-bars i')).toHaveLength(2);
  });

  it('sqrt-scales bar heights so one outlier cannot flatten the rest onto the floor', async () => {
    const scans = [
      scanItem({ id: 'big', total_findings: 9000 }),
      scanItem({ id: 'small', total_findings: 100 }),
    ];
    const host = await render(homeFetchMock({ scans, total: 2, summary }));

    // Points render oldest → newest, so the small scan is the first bar.
    const bars = [...host.querySelectorAll<HTMLElement>('.trend-bars i')];
    expect(bars[0].style.height).toBe('11%'); // sqrt(100/9000) ≈ 10.5%; linear would floor this at 6%
    expect(bars[1].style.height).toBe('100%');
  });
});

describe('HomePage quick actions', () => {
  it('targets the header scan primary at the riskiest workspace and confirms by name', async () => {
    const risky = workspaceItem({ id: 'ws-risky', name: 'Risky Core', latest_scan: latestScan({ id: 's-r', workspace_id: 'ws-risky', critical_count: 2, high_count: 0, medium_count: 0, low_count: 0, total_findings: 2 }) }); // 20 → C
    const mild = workspaceItem({ id: 'ws-mild', name: 'Mild Web', latest_scan: latestScan({ id: 's-m', workspace_id: 'ws-mild', critical_count: 0, high_count: 0, medium_count: 0, low_count: 1, total_findings: 1 }) }); // 1 → A
    const host = await render(homeFetchMock({ scans: [], total: 0, summary }, workspacesPage([mild, risky])));

    // The page's one primary is the header's Run scan split-button…
    const runScan = findButton(host, 'Run scan');
    expect(runScan).toBeInstanceOf(HTMLElement);
    expect(runScan!.disabled).toBe(false);
    // …and it names its target: the riskiest workspace, not the mildest.
    await act(async () => { runScan!.click(); });
    const dialog = document.querySelector('[role="dialog"]');
    expect(document.getElementById(dialog?.getAttribute('aria-labelledby') ?? '')?.textContent).toBe('Run standard scan?');
    expect(document.getElementById(dialog?.getAttribute('aria-describedby') ?? '')?.textContent).toContain('on Risky Core');
  });

  it('starts a scan on the most recently scanned workspace after confirming it by name', async () => {
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.includes('/scan-plan?')) return Promise.resolve(json({ profile: 'standard', selected_files: 1, candidate_files: 1, dependency_inputs: [], exclusions: [], skip_counts: {}, analyzers: [{ id: 'ruff', display_name: 'Ruff', planned: true, ready: true, registered: true, reason: 'Ready to run', network: 'none' }] }));
      if (input === '/api/v1/workspaces/ws-2/scans' && init?.method === 'POST') return Promise.resolve(json({ id: 'scan-new', workspace_id: 'ws-2', state: 'queued' }));
      if (isRecentScansGET(input, init)) return Promise.resolve(json({ scans: [scanItem({ id: 'scan-9', workspace_id: 'ws-2', workspace_name: 'Second Project' }), scanItem()], total: 2, summary }));
      if (isWorkspacesListGET(input, init)) return Promise.resolve(json({ items: [], total: 0, page: 1, page_size: 100, has_next: false }));
      if (input === '/api/v1/stats') return Promise.resolve(json(statsEnvelope(summary, 0)));
      if (input.endsWith('/tools')) return Promise.resolve(json({ items: [] }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    // With no workspace list to rank, the header primary falls back to the most
    // recently scanned workspace from the feed…
    const runScan = findButton(host, 'Run scan');
    expect(runScan).toBeInstanceOf(HTMLElement);
    expect(runScan!.disabled).toBe(false);

    // …and the split-button still confirms first — nothing is posted until the
    // dialog accepts (one misclick cannot start a minutes-long job).
    await act(async () => { runScan!.click(); });
    const dialog = document.querySelector('[role="dialog"]');
    expect(document.getElementById(dialog?.getAttribute('aria-labelledby') ?? '')?.textContent).toBe('Run standard scan?');
    expect(document.getElementById(dialog?.getAttribute('aria-describedby') ?? '')?.textContent).toContain('on Second Project');
    expect(fetchMock).not.toHaveBeenCalledWith('/api/v1/workspaces/ws-2/scans', expect.objectContaining({ method: 'POST' }));
    const confirm = [...dialog!.querySelectorAll('button')].find((button) => button.textContent === 'Run standard scan');
    expect(confirm).toBeInstanceOf(HTMLElement);
    await act(async () => { confirm!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/workspaces/ws-2/scans', expect.objectContaining({ method: 'POST' }));
    expect(go).toHaveBeenCalledWith({ page: 'scan', id: 'scan-new' });
  });

  it('shows the first-run onboarding when nothing exists yet', async () => {
    const host = await render(homeFetchMock({ scans: [], total: 0 }, workspacesPage([])));
    expect(host.textContent).toContain('Point Blunt Code at a project');
    expect(host.textContent).toContain('Add your first workspace');
    expect(host.textContent).toContain('secrets, vulnerable dependencies, and risky code');
    expect(host.textContent).toContain('1. Add a workspace');
    expect(host.textContent).toContain('2. Run a scan');
    expect(host.textContent).toContain('3. Review findings');
    expect(host.querySelector('.board-verdict')).toBeNull();
  });
});

describe('HomePage optional tools foot', () => {
  it('reports real tool readiness and names the missing tools, without implying the analyzer total', async () => {
    const host = await render(homeFetchMock(
      { scans: [scanItem()], total: 1, summary },
      undefined,
      { items: [{ id: 'ruff', ready: true }, { id: 'semgrep', ready: true }, { id: 'gitleaks', ready: false }] },
    ));
    const foot = host.querySelector('.board-foot-note')?.textContent ?? '';
    expect(foot).toContain('2/3 ready');
    expect(host.querySelector('.board-foot-chip')).toBeNull();
  });
});

describe('HomePage workspace paths and languages', () => {
  const DEEP_PATH = 'C:\\Users\\sanpa\\OneDrive\\Desktop\\Claire\\claire-core\\src\\Suremed_agent\\complete_prod';

  function stubClipboard() {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(window.navigator, 'clipboard', { value: { writeText }, configurable: true });
    return writeText;
  }

  it('keeps shallow paths whole and offers a copy button for the full path', async () => {
    const host = await render(homeFetchMock({ scans: [], total: 0, summary }));
    const path = host.querySelector('.ledger-identity .path-copy code')!;
    expect(path.textContent).toBe('C:\\code\\example');
    expect(path.getAttribute('title')).toBe('C:\\code\\example');
    const copy = host.querySelector<HTMLButtonElement>('.ledger-identity .path-copy-button')!;
    expect(copy.getAttribute('aria-label')).toBe('Copy full path');
  });

  it('shows deep paths as their last two segments and copies the full path on click', async () => {
    const writeText = stubClipboard();
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([workspaceItem({ name: 'Deep Project', root_path: DEEP_PATH })]),
    ));
    const path = host.querySelector('.ledger-identity .path-copy code')!;
    expect(path.textContent).toBe('…\\Suremed_agent\\complete_prod');
    expect(path.getAttribute('title')).toBe(DEEP_PATH);
    const copy = host.querySelector<HTMLButtonElement>('.ledger-identity .path-copy-button')!;
    await act(async () => { copy.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(writeText).toHaveBeenCalledWith(DEEP_PATH);
    expect(copy.getAttribute('aria-label')).toBe('Copied to clipboard');
    expect(copy.className).toContain('copied');
    Reflect.deleteProperty(window.navigator, 'clipboard');
  });

  it('shows every server search match, not only rows whose languages contain the query', async () => {
    const fetchMock = homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([
        workspaceItem({ id: 'ws-api', name: 'Payments API', root_path: 'C:\\code\\payments', languages: ['go'] }),
        workspaceItem({ id: 'ws-web', name: 'Storefront', root_path: 'C:\\code\\store', languages: ['typescript'] }),
      ]),
    );
    const host = await render(fetchMock);
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    const typeQuery = async (value: string) => {
      await act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
        input.dispatchEvent(new Event('input', { bubbles: true }));
      });
      await act(async () => { await new Promise((resolve) => setTimeout(resolve, 350)); });
      await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    };
    const names = () => [...host.querySelectorAll('.ledger-row .ledger-name')].map((el) => el.textContent);
    await typeQuery('payments');
    expect(names()).toEqual(['Payments API']);
    await typeQuery('typescript');
    expect(names()).toEqual(['Storefront']);
    const searches = fetchMock.mock.calls.map(([input]) => new URL(String(input), 'http://127.0.0.1')).filter((u) => u.pathname === '/api/v1/workspaces').map((u) => u.searchParams.get('search'));
    expect(searches).toContain('payments');
    expect(searches).toContain('typescript');
  });

  it('summarises detected languages on the path line and keeps the full list reachable', async () => {
    // The languages used to be three bordered chips in a column of their own,
    // which was the widest thing in the row and pushed the workspace name into
    // ellipsis. They are quiet text on the path line now — capped for width,
    // with the complete set still reachable on hover.
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([workspaceItem({ name: 'Polyglot', root_path: 'C:\\code\\poly', languages: ['python', 'dockerfile', 'exoticlang'] })]),
    ));
    const langs = host.querySelector('.ledger-languages')!;
    expect(langs.textContent).toBe('Python, Dockerfile +1');
    expect(langs.getAttribute('title')).toBe('Detected languages: Python, Dockerfile, exoticlang');
    // Human-readable names, raw ids only for languages the catalog does not know.
    expect(langs.getAttribute('title')).not.toContain('python');
  });

  it('caps the language summary at two plus an overflow count', async () => {
    const many = ['python', 'typescript', 'go', 'rust', 'ruby', 'haskell', 'lua'];
    const host = await render(homeFetchMock(
      { scans: [], total: 0, summary },
      workspacesPage([workspaceItem({ name: 'Polyglot', root_path: 'C:\\code\\poly', languages: many })]),
    ));
    const langs = host.querySelector('.ledger-languages')!;
    expect(langs.textContent).toBe('Python, TypeScript +5');
    expect(langs.getAttribute('title')).toBe('Detected languages: Python, TypeScript, Go, Rust, Ruby, Haskell, Lua');
  });

  it('tones completed_with_warnings as a warning, abbreviated for the row, with the full label in the title', async () => {
    const warned = workspaceItem({
      name: 'Warned',
      latest_scan: latestScan({ state: 'completed_with_warnings', total_findings: 5, critical_count: 0, high_count: 0, medium_count: 2, low_count: 3 }),
    });
    const host = await render(homeFetchMock({ scans: [], total: 0, summary }, workspacesPage([warned])));
    const tag = host.querySelector('.ledger-last .state-tag')!;
    // The long form was the widest string in the ledger and repeated down every
    // row, so the row shows a short word — with the full label in the title.
    // Deliberately NOT an sr-only copy too: that made screen readers announce
    // the doubled "Warnings Completed with warnings".
    expect(tag.className).toContain('state-warning');
    expect(tag.getAttribute('title')).toBe('Completed with warnings');
    expect(tag.textContent).toBe('Warnings');
  });
});
