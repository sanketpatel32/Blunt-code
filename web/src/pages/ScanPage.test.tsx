import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import type { Finding, Scan } from '../types';
import { ScanPage } from './ScanPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

/** ScanPage streams events over fetch (Authorization-capable), so tests feed
 *  it a real ReadableStream instead of a stubbed EventSource. A stream that
 *  never closes matches an idle SSE connection. */
function pendingStream(): Response {
  return new Response(new ReadableStream({ start() {} }), { status: 200, headers: { 'Content-Type': 'text/event-stream' } });
}

/** Records every stream so tests can push server events (history replays
 *  and live updates) into the page exactly as the SSE endpoint would. */
class DispatchingEventSource {
  static instances: DispatchingEventSource[] = [];
  private encoder = new TextEncoder();
  private controller!: ReadableStreamDefaultController<Uint8Array>;
  readonly response: Response;
  constructor(public url: string) {
    DispatchingEventSource.instances.push(this);
    this.response = new Response(
      new ReadableStream<Uint8Array>({ start: (controller) => { this.controller = controller; } }),
      { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
    );
  }
  dispatch(type: string, data: unknown) {
    this.controller.enqueue(this.encoder.encode(`event: ${type}\ndata: ${JSON.stringify(data)}\n\n`));
  }
  /** Simulates a dropped connection: the fetch read rejects like a network cut. */
  drop() { this.controller.error(new Error('stream dropped')); }
  close() {}
}

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

function scanFixture(overrides: Partial<Scan> = {}): Scan {
  return { id: 'scan-1', workspace_id: 'ws-1', state: 'completed', started_at: '2026-08-12T00:00:00Z', finished_at: '2026-08-12T00:00:02Z', total_findings: 5, analyzer_runs: [{ analyzer_id: 'biome', status: 'succeeded' }], ...overrides };
}

async function renderScanPage(scan: Scan, fixed: unknown = { fixed: [], total_fixed: 0, comparison_available: false, previous_scan_id: null }, active?: number) {
  const fetchMock = vi.fn((input: string) => {
    if (input.endsWith(`/scans/${scan.id}`)) return Promise.resolve(json(scan));
    if (input.endsWith(`/scans/${scan.id}/fixed`)) return Promise.resolve(json(fixed));
    if (input.endsWith(`/scans/${scan.id}/report?view=summary`)) return Promise.resolve(json({ scan, comparison: {}, warnings: [], findings: [], status_counts: active == null ? undefined : { new: active, persistent: 0, suppressed: 0 } }));
    if (input.includes(`/scans/${scan.id}/findings`)) return Promise.resolve(json({ items: [], total: 0, limit: 25, offset: 0, has_more: false }));
    if (input.endsWith('/events')) return Promise.resolve(pendingStream());
    return Promise.resolve(json({}));
  });
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<ScanPage id={scan.id} go={vi.fn<(route: Route) => void>()} notify={vi.fn<(notice: Notice) => void>()} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return { host, fetchMock };
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

const fixedFinding = (index: number): Finding => ({ id: `f-${index}`, analyzer_id: index % 2 ? 'ruff' : 'biome', severity: 'medium', category: 'style', title: `Fixed issue ${index}`, message: 'Resolved', relative_path: `src/file${index}.ts`, start_line: index + 1 });

describe('ScanPage what-changed panel', () => {
  it('renders the fixed findings with counts, severity pills, and file locations', async () => {
    const fixed = {
      fixed: [
        { id: 'f-1', analyzer_id: 'biome', severity: 'high', category: 'correctness', title: 'Unused import', message: 'Remove it', relative_path: 'src/main.py', start_line: 4 },
        { id: 'f-2', analyzer_id: 'ruff', severity: 'medium', category: 'style', rule_id: 'F401', message: 'Imported but unused', relative_path: 'src/util.py', start_line: 12 },
      ],
      total_fixed: 2,
      comparison_available: true,
      previous_scan_id: 'scan-0',
    };
    const { host } = await renderScanPage(scanFixture({ fixed_count: 2 }), fixed);
    const panel = host.querySelector<HTMLElement>('.what-changed')!;
    expect(panel).not.toBeNull();
    expect(panel.textContent).toContain('What changed');
    expect(panel.textContent).toContain('Fixed since the previous scan');
    expect(panel.textContent).toContain('2 findings fixed');
    const rows = [...panel.querySelectorAll('.what-changed-row')];
    expect(rows).toHaveLength(2);
    expect(rows[0].querySelector('.severity.high')?.textContent).toBe('high');
    expect(rows[0].textContent).toContain('Unused import');
    expect(rows[0].textContent).toContain('src/main.py:4');
    expect(rows[0].textContent).toContain('Biome');
    expect(rows[1].textContent).toContain('F401');
    expect(rows[1].textContent).toContain('src/util.py:12');
    expect(panel.querySelector('.what-changed-more')).toBeNull();
  });

  it('stays hidden when the backend has no previous scan to compare against', async () => {
    const { host, fetchMock } = await renderScanPage(
      scanFixture({ fixed_count: 3 }),
      { fixed: [], total_fixed: 0, comparison_available: false, previous_scan_id: null },
    );
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/scans/scan-1/fixed', expect.objectContaining({ headers: expect.anything() }));
    expect(host.querySelector('.what-changed')).toBeNull();
    expect(host.textContent).not.toContain('What changed');
  });

  it('stays hidden, without requesting the comparison, when nothing was fixed', async () => {
    const { host, fetchMock } = await renderScanPage(scanFixture({ fixed_count: 0 }));
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/fixed'))).toBe(false);
    expect(host.querySelector('.what-changed')).toBeNull();
  });

  it('caps the visible rows at ten and expands the rest through the details element', async () => {
    const findings = Array.from({ length: 13 }, (_, index) => fixedFinding(index + 1));
    const { host } = await renderScanPage(
      scanFixture({ fixed_count: 13 }),
      { fixed: findings, total_fixed: 13, comparison_available: true, previous_scan_id: 'scan-0' },
    );
    const panel = host.querySelector<HTMLElement>('.what-changed')!;
    expect(panel.querySelector('.what-changed-headline')?.textContent).toContain('13 findings fixed');
    expect([...panel.querySelectorAll('.what-changed > .what-changed-list > .what-changed-row')]).toHaveLength(10);
    const details = panel.querySelector<HTMLDetailsElement>('.what-changed-more')!;
    expect(details).not.toBeNull();
    expect(details.open).toBe(false);
    expect(details.querySelector('summary')?.textContent).toBe('+3 more fixed');
    expect(details.querySelectorAll('.what-changed-row')).toHaveLength(3);
    await act(async () => { details.querySelector('summary')!.click(); });
    expect(details.open).toBe(true);
    expect([...panel.querySelectorAll('.what-changed-row')]).toHaveLength(13);
  });

  it('skips the panel silently when the comparison request fails, leaving the report intact', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-1')) return Promise.resolve(json(scanFixture({ fixed_count: 4 })));
      if (input.endsWith('/scans/scan-1/fixed')) return Promise.resolve(json({ error: { code: 'COMPARISON_UNAVAILABLE', message: 'No baseline.' } }, 503));
      if (input.endsWith('/scans/scan-1/report')) return Promise.resolve(json({ scan: scanFixture({ fixed_count: 4 }), comparison: {}, warnings: [], findings: [] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 25, offset: 0, has_more: false }));
      if (input.endsWith('/events')) return Promise.resolve(pendingStream());
      return Promise.resolve(json({}));
    });
    vi.stubGlobal('fetch', fetchMock);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<ScanPage id="scan-1" go={vi.fn<(route: Route) => void>()} notify={vi.fn<(notice: Notice) => void>()} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.querySelector('.what-changed')).toBeNull();
    expect(host.querySelector('.report')).not.toBeNull();
  });

  it('keeps the full panel for completed_with_warnings scans', async () => {
    const { host } = await renderScanPage(
      scanFixture({ state: 'completed_with_warnings', fixed_count: 1 }),
      { fixed: [fixedFinding(1)], total_fixed: 1, comparison_available: true, previous_scan_id: 'scan-0' },
    );
    const panel = host.querySelector<HTMLElement>('.what-changed')!;
    expect(panel).not.toBeNull();
    expect(panel.textContent).toContain('Fixed since the previous scan');
    expect(panel.textContent).toContain('1 finding fixed');
  });

  it('tells the truth about a cancelled scan: a muted note, never a "fixed" panel, no comparison fetch', async () => {
    const { host, fetchMock } = await renderScanPage(
      scanFixture({ state: 'cancelled', fixed_count: 3 }),
      { fixed: [fixedFinding(1)], total_fixed: 3, comparison_available: true, previous_scan_id: 'scan-0' },
    );
    expect(host.querySelector('.what-changed')).toBeNull();
    expect(host.textContent).not.toContain('Fixed since the previous scan');
    const note = host.querySelector('.what-changed-cancelled')!;
    expect(note.textContent).toContain('3 findings no longer detected — but this scan was cancelled, so some analyzers never ran; these may reappear.');
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes('/fixed'))).toBe(false);
  });

  it('wording the honesty note for interrupted scans too', async () => {
    const { host } = await renderScanPage(
      scanFixture({ state: 'interrupted', fixed_count: 1 }),
      { fixed: [fixedFinding(1)], total_fixed: 1, comparison_available: true, previous_scan_id: 'scan-0' },
    );
    const note = host.querySelector('.what-changed-cancelled')!;
    expect(note.textContent).toContain('1 finding no longer detected — but this scan was interrupted, so some analyzers never ran; it may reappear.');
  });

  it('names analyzers (not engines) in the hero meta and verdict stats, in the hero meta line', async () => {
    const { host } = await renderScanPage(scanFixture({ total_findings: 5, new_count: 2, critical_count: 1 }));
    expect(host.querySelector('.scan-hero-meta')?.textContent).toContain('1 of 1 analyzer ran');
    expect(host.querySelector('.scan-hero-meta')?.textContent).toContain('profile');
    const toggle = host.querySelector<HTMLButtonElement>('[aria-controls="scan-breakdown"]')!;
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    expect(host.querySelector('.verdict-stats')).toBeNull();
    await act(async () => toggle.click());
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    const stats = [...host.querySelectorAll('.verdict-stats .verdict-stat')];
    expect(stats.map((stat) => stat.querySelector('dt')?.textContent)).toEqual(['Risk score', 'New', 'Fixed', 'Persistent', 'Analyzers ran']);
    expect(host.textContent).not.toContain('engine');
  });

  it('explains the verdict stats: tooltips, Persistent math, and the spaced score+range', async () => {
    const { host } = await renderScanPage(scanFixture({ total_findings: 5, new_count: 2, critical_count: 1 }));
    await act(async () => host.querySelector<HTMLButtonElement>('.breakdown-toggle')!.click());
    const stats = new Map([...host.querySelectorAll('.verdict-stats .verdict-stat')].map((stat) => [stat.querySelector('dt')?.textContent, stat]));
    expect(stats.get('Risk score')?.querySelector('dd')?.textContent).toBe('10 band 5–19'); // score, then the labeled band — a bare range reads as part of the number
    expect(stats.get('Risk score')?.getAttribute('title')).toBe('Weighted: critical ×10, high ×5, medium ×2, low ×1 · A 0–4, B 5–19, C 20–49, D 50+');
    expect(stats.get('New')?.querySelector('dd')?.textContent).toBe('2');
    expect(stats.get('Fixed')?.querySelector('dd')?.textContent).toBe('0');
    expect(stats.get('Persistent')?.querySelector('dd')?.textContent).toBe('3'); // total_findings − new_count
    for (const key of ['New', 'Fixed', 'Persistent']) {
      expect(stats.get(key)?.getAttribute('title')).toBe('New = found for the first time in this scan · Fixed = gone since the previous completed scan · Persistent = carried over');
    }
    const labels = [...host.querySelectorAll('.verdict-bar-label')].map((label) => label.textContent);
    expect(labels).toEqual(['Critical', 'High', 'Medium', 'Low', 'Info']); // verdict card matches chip casing
  });

  it('headlines failed and cancelled scans as scans, not analyses', async () => {
    const { host } = await renderScanPage(scanFixture({ state: 'cancelled', total_findings: 0, fixed_count: 0 }));
    expect(host.querySelector('h1')?.textContent).toBe('Scan cancelled');
  });
});


async function renderLiveScanPage(scan: Scan) {
  const fetchMock = vi.fn((input: string) => {
    if (input.endsWith(`/scans/${scan.id}`)) return Promise.resolve(json(scan));
    if (input.endsWith('/events')) return Promise.resolve(new DispatchingEventSource(input).response);
    return Promise.resolve(json({}));
  });
  vi.stubGlobal('fetch', fetchMock);
  DispatchingEventSource.instances = [];
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<ScanPage id={scan.id} go={vi.fn<(route: Route) => void>()} notify={vi.fn<(notice: Notice) => void>()} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return { host, fetchMock };
}

async function replayHistory(source: DispatchingEventSource) {
  source.dispatch('connected', {});
  source.dispatch('scan.stage', { type: 'scan.stage', data: { stage: 'Preparing workspace' } });
  source.dispatch('analyzer.completed', { type: 'analyzer.completed', data: { analyzer_id: 'biome', findings: 3, severities: { low: 3 } } });
  source.dispatch('analyzer.completed', { type: 'analyzer.completed', data: { analyzer_id: 'gitleaks-secrets', findings: 10768, severities: { critical: 9460, high: 1308 } } });
  // Frames ride a real ReadableStream: reads land on a later macrotask, so
  // flushed calls need a timer tick, not just promise resolution.
  await new Promise((resolve) => setTimeout(resolve, 0));
}

const liveFixture = (): Scan => ({
  ...scanFixture({ state: 'running', total_findings: 0, started_at: '2026-09-03T00:00:00Z', finished_at: null }),
  analyzer_runs: [
    { analyzer_id: 'biome', status: 'succeeded' },
    { analyzer_id: 'gitleaks-secrets', status: 'succeeded' },
    { analyzer_id: 'semgrep', status: 'running' },
  ],
});

/** Locale number grouping varies ("10,771" vs "10.771"), so tests compare digits only. */
const digits = (text: string | null | undefined) => (text ?? '').replace(/[^\d]/g, '');

describe('ScanPage live results panel', () => {
  it("clears the previous scan's live events when navigating to another scan", async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-1')) return Promise.resolve(json(liveFixture()));
      if (input.endsWith('/scans/scan-2')) return Promise.resolve(json({ ...liveFixture(), id: 'scan-2' }));
      if (input.endsWith('/events')) return Promise.resolve(new DispatchingEventSource(input).response);
      return Promise.resolve(json({}));
    });
    vi.stubGlobal('fetch', fetchMock);
    DispatchingEventSource.instances = [];
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    const notify = vi.fn<(notice: Notice) => void>();
    await act(async () => { root.render(<ScanPage key="scan-1" id="scan-1" go={vi.fn<(route: Route) => void>()} notify={notify} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    await act(async () => { await replayHistory(DispatchingEventSource.instances.at(-1)!); });
    expect(digits(host.querySelector('.scan-metric-value')?.textContent)).toBe('10771'); // scan-1's replayed totals are live
    // App keys ScanPage by id, so the in-app jump between two running scans
    // (a "View scan" toast, a workspace link) remounts it with fresh state.
    await act(async () => { root.render(<ScanPage key="scan-2" id="scan-2" go={vi.fn<(route: Route) => void>()} notify={notify} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(digits(host.querySelector('.scan-metric-value')?.textContent)).toBe('0'); // scan-1's totals must not bleed into scan-2's panels
    expect([...host.querySelectorAll('.scan-flow li strong')].some((node) => node.textContent?.includes('biome finished'))).toBe(false);
    // The new scan's own stream still lands once it replays.
    const sourceB = DispatchingEventSource.instances.at(-1)!;
    expect(sourceB.url).toContain('/scans/scan-2/events');
    await act(async () => { await replayHistory(sourceB); });
    expect(digits(host.querySelector('.scan-metric-value')?.textContent)).toBe('10771');
  });

  it('opens just one stream for a running scan', async () => {
    const { host } = await renderLiveScanPage(liveFixture());
    expect(DispatchingEventSource.instances).toHaveLength(1);
    await act(async () => { await replayHistory(DispatchingEventSource.instances[0]); });
    const metric = digits(host.querySelector('.scan-metric-value')?.textContent);
    expect(metric).toBe('10771');
    expect(metric).not.toBe('21542');
    const flow = [...host.querySelectorAll('.scan-flow li strong')].map((node) => node.textContent);
    expect(flow.filter((text) => text?.includes('Biome finished'))).toHaveLength(1);
    expect(flow.filter((text) => text?.includes('Gitleaks finished'))).toHaveLength(1);
  });

  it('shows live severity totals and per-analyzer findings from completion events', async () => {
    const { host } = await renderLiveScanPage(liveFixture());
    expect(host.querySelector('.severity-counts')?.getAttribute('data-pending')).toBe('true');
    const live = DispatchingEventSource.instances.at(-1)!;
    await act(async () => { await replayHistory(live); });
    expect(host.querySelector('.severity-counts')?.getAttribute('data-pending')).toBeNull();
    expect(digits(host.querySelector('.severity-counts .critical')?.textContent)).toBe('9460');
    expect(digits(host.querySelector('.severity-counts .high')?.textContent)).toBe('1308');
    expect(digits(host.querySelector('.severity-counts .low')?.textContent)).toBe('3');
    const pills = [...host.querySelectorAll('.live-analyzers li')];
    expect(digits(pills.find((li) => li.textContent?.includes('Biome'))?.querySelector('.pill-count')?.textContent)).toBe('3');
    expect(digits(pills.find((li) => li.textContent?.includes('Gitleaks'))?.querySelector('.pill-count')?.textContent)).toBe('10768');
    expect(pills.find((li) => li.textContent?.includes('Semgrep'))?.querySelector('.pill-count')).toBeNull();
    // Pill states are labeled for humans ('done'), the raw status stays in the CSS class.
    const biomePill = pills.find((li) => li.textContent?.includes('Biome'))!;
    expect(biomePill.querySelector('.state.succeeded')?.textContent).toBe('done');
  });

  it('recovers live totals after a reconnect re-replays history', async () => {
    const { host } = await renderLiveScanPage(liveFixture());
    const [first] = DispatchingEventSource.instances;
    await act(async () => { await replayHistory(first); });
    vi.useFakeTimers();
    await act(async () => { first.drop(); await vi.advanceTimersByTimeAsync(1000); });
    vi.useRealTimers();
    expect(DispatchingEventSource.instances).toHaveLength(2);
    const second = DispatchingEventSource.instances[1];
    await act(async () => { await replayHistory(second); });
    await act(async () => { second.dispatch('analyzer.completed', { type: 'analyzer.completed', data: { analyzer_id: 'semgrep', findings: 5, severities: { medium: 5 } } }); await new Promise((resolve) => setTimeout(resolve, 0)); });
    expect(digits(host.querySelector('.scan-metric-value')?.textContent)).toBe('10776');
    expect(digits(host.querySelector('.severity-counts .medium')?.textContent)).toBe('5');
  });
});

describe('ScanPage terminal and action states (IMP-14)', () => {
  it('does not subscribe to live events when reopening a saved report', async () => {
    const {fetchMock} = await renderScanPage(scanFixture());
    expect(fetchMock.mock.calls.filter(([url]) => url.endsWith('/events'))).toHaveLength(0);
  });

  it('stops streaming and reloading when the scan is gone for good (404)', async () => {
    vi.useFakeTimers();
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-gone')) return Promise.resolve(json({ error: { code: 'SCAN_NOT_FOUND', message: 'Scan was not found.' } }, 404));
      if (input.endsWith('/events')) return Promise.resolve(new DispatchingEventSource(input).response);
      return Promise.resolve(json({}));
    });
    vi.stubGlobal('fetch', fetchMock);
    DispatchingEventSource.instances = [];
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<ScanPage id="scan-gone" go={vi.fn<(route: Route) => void>()} notify={vi.fn<(notice: Notice) => void>()} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(DispatchingEventSource.instances).toHaveLength(0);
    expect(host.querySelector('.error-panel')).not.toBeNull();
    // A missing scan is final: a way back instead of a retry that cannot work.
    const buttons = [...host.querySelectorAll('.error-panel button')].map((button) => button.textContent);
    expect(buttons).toEqual(['Back to overview']);
    await act(async () => { await vi.advanceTimersByTimeAsync(60_000); });
    expect(DispatchingEventSource.instances).toHaveLength(0); // never open a stream for a missing scan
  });

  it.each(['failed','cancelled','interrupted','completed_with_warnings'])('never treats an empty %s result as clean or filtered', async state => {
    const {host} = await renderScanPage(scanFixture({state, total_findings:0, analyzer_runs:[]}));
    expect(host.querySelector('.scan-hero')?.getAttribute('data-tone')).not.toBe('success');
    expect(host.querySelector('.scan-grade')?.textContent).not.toContain('✓');
    expect(host.textContent).not.toContain('No findings match these filters');
    expect(host.querySelector('.analysis-toolbar')).toBeNull();
  });

  it('withholds a clean verdict when the report contains active findings despite a saved zero', async () => {
    const { host } = await renderScanPage(scanFixture({ total_findings: 0 }), undefined, 1);
    expect(host.querySelector('h1')?.textContent).toBe('Review findings');
    expect(host.querySelector('.scan-hero')?.getAttribute('data-tone')).toBe('warning');
    expect(host.querySelector('.scan-grade')).toBeNull();
    expect(host.querySelector('.chip-count')).toBeNull();
  });

  it('explains the scope of a clean local check once and keeps export', async () => {
    const {host} = await renderScanPage(scanFixture({profile:'local', total_findings:0}));
    expect(host.querySelector('h1')?.textContent).toBe('No local findings');
    expect(host.textContent).not.toContain('No findings in local checks');
    expect(host.textContent).toContain('Lint and dependency checks');
    expect(host.textContent).toContain('Export report');
  });

  it('never retries a failed pull request as a whole-folder scan', async () => {
    const {host} = await renderScanPage(scanFixture({state:'failed', kind:'diff', diff_source:'pr', total_findings:0}));
    expect(host.textContent).not.toContain('Re-run');
    expect(host.textContent).toContain('Pull requests');
  });

  it('shows why a failed scan failed — no-eligible-inputs scans never fail silently', async () => {
    const { host } = await renderScanPage(scanFixture({ state: 'failed', total_findings: 0, error_summary: 'No supported source files were selected.' }));
    expect(host.querySelector('.scan-hero-reason')?.textContent).toContain('No supported source files were selected.');
    expect(host.querySelector('.scan-state-badge')?.textContent).toBe('Failed');
  });

  it('labels warned scans with a literal state badge and no fabricated reason', async () => {
    const { host } = await renderScanPage(scanFixture({ state: 'completed_with_warnings', total_findings: 0 }));
    expect(host.querySelector('.scan-state-badge')?.textContent).toBe('Completed with warnings');
    expect(host.querySelector('.scan-hero-reason')).toBeNull();
  });

  it('disables the cancel button while the cancel request is in flight', async () => {
    let releaseCancel: (() => void) | undefined;
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-1')) return Promise.resolve(json(liveFixture()));
      if (input.endsWith('/scans/scan-1/cancel')) return new Promise<Response>((resolve) => { releaseCancel = () => resolve(json({})); });
      if (input.endsWith('/events')) return Promise.resolve(pendingStream());
      return Promise.resolve(json({}));
    });
    vi.stubGlobal('fetch', fetchMock);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<ScanPage id="scan-1" go={vi.fn<(route: Route) => void>()} notify={vi.fn<(notice: Notice) => void>()} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const cancel = [...host.querySelectorAll('button')].find((button) => button.textContent?.includes('Cancel scan'))!;
    expect(cancel).toBeInstanceOf(HTMLElement);
    expect(cancel.hasAttribute('disabled')).toBe(false);
    await act(async () => { cancel.click(); });
    const busy = [...host.querySelectorAll('button')].find((button) => button.textContent?.includes('Cancelling'))!;
    expect(busy.hasAttribute('disabled')).toBe(true);
    await act(async () => { releaseCancel?.(); await Promise.resolve(); await Promise.resolve(); });
    const after = [...host.querySelectorAll('button')].find((button) => button.textContent?.includes('Cancel scan'));
    expect(after?.hasAttribute('disabled')).toBe(false);
  });
});

describe('ScanPage on a PR diff scan', () => {
  it('headlines the PR verdict and renders the PR report instead of the whole-scan grade', async () => {
    const { host } = await renderScanPage(scanFixture({ kind: 'diff', diff_source: 'pr', diff_verdict: 'block', total_findings: 9, critical_count: 4, profile: 'standard', pr_meta: { pr_number: 5, pr_repo: 'acme/app' } }));
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.querySelector('h1')?.textContent).toBe('Block');
    expect(host.querySelector('.scan-hero')?.getAttribute('data-tone')).toBe('danger');
    expect(host.textContent).not.toContain('4 critical');
    expect(host.querySelector('.verdict-card')).toBeNull();
    expect(host.querySelector('.pr-report')).toBeTruthy();
  });
});
