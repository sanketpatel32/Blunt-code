import { useWorkspaceContext } from '../hooks/useWorkspaceContext';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ReactElement } from 'react';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import type { RiskProfile, Scan, Workspace } from '../types';
import { RiskCard, WorkspacePage } from './WorkspaceDetailPage';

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

/** The workspace payload's latest_scan never carries `snapshot` — that field only ships on scan-list rows. */
function workspacePayload(overrides: Partial<Workspace> = {}): Workspace {
  return {
    id: 'ws-1',
    name: 'Claire Frontend',
    root_path: 'C:\\code\\claire-frontend',
    languages: ['TypeScript', 'Go'],
    latest_scan: { id: 'scan-1', workspace_id: 'ws-1', state: 'completed', total_findings: 3 },
    ...overrides,
  };
}

function scanRow(overrides: Partial<Scan> = {}): Scan {
  return { id: 'scan-1', workspace_id: 'ws-1', state: 'completed', total_findings: 3, ...overrides };
}

function detailFetchMock(scanList: unknown, workspace: Workspace = workspacePayload(), risk: unknown = { available: false }) {
  return vi.fn((input: string) => {
    if (input.endsWith('/workspaces/ws-1/scans')) return Promise.resolve(json(scanList));
    if (input.endsWith('/workspaces/ws-1/risk')) return Promise.resolve(json(risk));
    if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json(workspace));
    return Promise.resolve(json({ items: [] }));
  });
}

async function render(fetchMock: ReturnType<typeof vi.fn>, actionsOpen = true) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  function Project() {
    const workspace = useWorkspaceContext({page:'workspace', id:'ws-1'});
    return <WorkspacePage workspace={workspace} actionsOpen={actionsOpen} id="ws-1" go={go} notify={notify} />;
  }
  await act(async () => { root.render(<Project />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

/** Direct render for exported subcomponents (RiskCard trend words) without page-level fetches. */
async function renderElement(ui: ReactElement) {
  vi.stubGlobal('fetch', vi.fn());
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(ui); });
  await act(async () => { await Promise.resolve(); });
  return host;
}

async function openPanel(host: HTMLElement, label: string) {
  const button = [...host.querySelectorAll('button')].find(el => (el.getAttribute('aria-label') ?? el.textContent) === label)!;
  await act(async () => { button.click(); });
}

async function openLanguagesTab(host: HTMLElement) {
  await openPanel(host, 'Insights');
  const tab = [...host.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((button) => button.textContent === 'Languages');
  expect(tab).toBeInstanceOf(HTMLElement);
  // Radix tabs activate on mousedown, which jsdom's click() does not synthesize.
  await act(async () => {
    tab!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 }));
    await Promise.resolve();
    await Promise.resolve();
  });
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  go.mockClear();
  notify.mockClear();
});

describe('WorkspaceDetailPage per-language coverage', () => {
  it('hides the unfinished Dependencies insight tab without leaving a gap', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow({ snapshot: { languages: { Go: 3 } } })] }));
    await openPanel(host, 'Insights');
    const tabs = [...host.querySelectorAll('[role="tab"]')].map((tab) => tab.textContent);
    expect(tabs).toEqual(['Trends', 'Pentest & OWASP', 'Severity', 'Languages', 'Compliance']);
  });

  it('backfills the workspace latest_scan snapshot from the scans list so the Languages tab shows real counts', async () => {
    const host = await render(detailFetchMock({
      scans: [scanRow({ snapshot: { languages: { TypeScript: 42, Go: 28 } } })],
    }));
    await openLanguagesTab(host);

    // The donut replaced bare pills: per-language files render with a real total.
    const donut = host.querySelector('section[aria-label="Language distribution"]');
    expect(donut?.textContent).toContain('TypeScript');
    expect(donut?.textContent).toContain('42');
    expect(donut?.textContent).toContain('70'); // total files in the donut center
    expect(donut?.querySelector('svg[role="img"]')).not.toBeNull();
    expect(donut?.textContent).not.toContain('No discovery snapshot available');
  });

  it('keeps the honest empty note when no scan in the history recorded a snapshot', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow()] }));
    await openLanguagesTab(host);

    const donut = host.querySelector('section[aria-label="Language distribution"]');
    expect(donut?.querySelector('svg[role="img"]')).toBeNull(); // pills, not an invented chart
    expect(donut?.textContent).toContain('No discovery snapshot available for this scan yet.');
  });

  it('backfills the snapshot from the completed fallback scan when the latest scan was cancelled', async () => {
    // The coverage backfill must follow the effective (completed) scan, or the
    // Languages tab loses its counts exactly on the cancelled-latest workspaces.
    const workspace = workspacePayload({
      latest_scan: { id: 'scan-2', workspace_id: 'ws-1', state: 'cancelled', total_findings: 0 },
    });
    const host = await render(detailFetchMock({
      scans: [
        scanRow({ id: 'scan-2', state: 'cancelled', total_findings: 0, finished_at: '2026-09-15T18:59:26Z' }),
        scanRow({ id: 'scan-1', state: 'completed', total_findings: 493, finished_at: '2026-09-15T04:20:51Z', snapshot: { languages: { TypeScript: 42, Go: 28 } } }),
      ],
    }, workspace));
    await openLanguagesTab(host);

    const donut = host.querySelector('section[aria-label="Language distribution"]');
    expect(donut?.textContent).toContain('70'); // counts came from the completed scan's snapshot
    expect(donut?.querySelector('svg[role="img"]')).not.toBeNull();
  });
});

describe('Workspace overview graphs', () => {
  it('shows real timing and skips empty plots for clean local checks', async () => {
    const local = scanRow({profile:'local',total_findings:0,high_count:0,medium_count:0,low_count:0,critical_count:0,duration_ms:22,snapshot:{languages:{python:1}}});
    const host = await render(detailFetchMock({ scans: [local, {...local,id:'older'}] },workspacePayload({latest_scan:local})),false);
    expect(host.textContent).toContain('22ms');
    expect(host.textContent).toContain('No findings in local checks');
    expect(host.querySelector('.overview-files strong')?.textContent).toBe('1 file');
    expect(host.querySelector('.finding-total, .overview-history')).toBeNull();
    expect(host.querySelectorAll('.project-buttons button[aria-label="Check project"]')).toHaveLength(1);
  });

  it('links file counts to the corresponding language', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow({snapshot:{languages:{python:20,go:4}}})] }), false);
    expect(host.querySelector('button:not(.studio-check), details, select, h2, h3, [aria-haspopup="menu"]')).toBeNull();
    expect(host.querySelector('.overview-files')?.textContent).toContain('24 files');
    expect(host.querySelector('.recent-reports > a')?.getAttribute('href')).toMatch(/^\/scans\//);
    expect(host.querySelector('.language-bar')?.getAttribute('href')).toContain('/files?lang=python');
    expect(host.querySelector('.report-link')?.getAttribute('href')).toMatch(/^\/scans\//);
    expect(host.querySelector('.overview-history')).toBeNull();
  });

  it('only compares completed scans of the same profile', async () => {
    const host = await render(detailFetchMock({scans:[
      scanRow({id:'a',profile:'quick',total_findings:10}),
      scanRow({id:'b',state:'failed',total_findings:0}),
      scanRow({id:'c',total_findings:2}),
      scanRow({id:'scan-1',total_findings:3}),
    ]}));
    expect(host.querySelectorAll('.overview-history .scan-bar')).toHaveLength(2);
  });
});

describe('WorkspaceDetailPage cancelled-latest fallback (C2)', () => {
  it('grades the metric cards on the last completed scan and says so in plain words', async () => {
    const workspace = workspacePayload({
      latest_scan: { id: 'scan-2', workspace_id: 'ws-1', state: 'cancelled', total_findings: 0, critical_count: 0, high_count: 0, error_summary: 'Cancelled by user.' },
    });
    const risk: RiskProfile = { available: true, score: 950, grade: 'D', trend: 'down', previous_score: 954 };
    const host = await render(detailFetchMock({
      scans: [
        scanRow({ id: 'scan-2', state: 'cancelled', total_findings: 0, critical_count: 0, high_count: 0, finished_at: '2026-09-15T18:59:26Z', analyzer_runs: [{ analyzer_id: 'gitleaks-secrets', status: 'succeeded' }] }),
        scanRow({ id: 'scan-1', state: 'completed', total_findings: 493, critical_count: 12, high_count: 30, finished_at: '2026-09-15T04:20:51Z' }),
      ],
    }, workspace, risk));

    expect(host.querySelector('.finding-total strong')?.textContent).toBe('493');
    expect(host.querySelector('.overview-footer')?.textContent).toContain('42 critical or high');

    // The one-line bridge near the Latest-scan panel.
    expect(host.textContent).toContain('Last scan was cancelled — showing the last completed scan (493 findings,');
    // The panel still truthfully reports the attempt that ran last.
    expect(host.textContent).toContain('cancelled ·');

    await openPanel(host, 'Scan setup');
    // C4: analyzer rows read like products; the raw id never leaks into the text.
    expect(host.textContent).toContain("No analyzers match this project's languages yet.");
    expect(host.textContent).not.toContain('gitleaks-secrets');
  });

  it('shows a first check instead of placeholder metrics for a new project', async () => {
    const host = await render(detailFetchMock({ scans: [] }, workspacePayload({ latest_scan: undefined })));
    expect(host.querySelector('.workspace-verdict')).toBeNull();
    expect(host.textContent).toContain('Start with a local check');
    expect(host.textContent).not.toContain('no scan yet');
  });

  it('labels limited coverage and shows framework evidence without assigning a grade', async () => {
    const local = scanRow({ profile: 'local', snapshot: { frameworks: ['TanStack Start'] } });
    const host = await render(detailFetchMock({ scans: [local] }, workspacePayload({ latest_scan: local })));
    expect(host.textContent).toContain('TanStack Start');
    expect(host.textContent).toContain('3 findings in local checks');
    expect(host.querySelector('.workspace-verdict')).toBeNull();
  });
});

describe('RiskCard trend words (C8, D2 audit: grade owns the color)', () => {
  it('says "worsened" with a neutral delta note and a decorative arrow when the trend is up', async () => {
    const host = await renderElement(<RiskCard risk={{ available: true, score: 60, grade: 'C', trend: 'up', previous_score: 55 }} />);
    expect(host.textContent).toContain('worsened 5 pts');
    const note = host.querySelector('.risk-trend');
    expect(note?.querySelector('svg[aria-hidden="true"]')).not.toBeNull(); // arrow icon, hidden from screen readers
    expect(note?.className).not.toContain('text-[var(--color-success)]');
    expect(note?.className).not.toContain('text-[var(--color-warning)]'); // neutral ink — no second verdict color beside the grade
    expect(host.textContent).not.toContain('▲');
  });

  it('says "improved … since last scan" with a neutral delta note when the trend is down', async () => {
    const host = await renderElement(<RiskCard risk={{ available: true, score: 950, grade: 'D', trend: 'down', previous_score: 954 }} />);
    expect(host.textContent).toContain('improved 4 pts since last scan');
    const note = host.querySelector('.risk-trend');
    expect(note?.querySelector('svg[aria-hidden="true"]')).not.toBeNull();
    expect(note?.className).not.toContain('text-[var(--color-success)]'); // neutral ink — a green note beside a red grade read as two verdicts
    expect(host.textContent).not.toContain('▼');
  });

  it('says "no change" for a flat trend', async () => {
    const host = await renderElement(<RiskCard risk={{ available: true, score: 50, grade: 'C', trend: 'flat', previous_score: 50 }} />);
    expect(host.textContent).toContain('no change');
  });

  it('explains the score on hover (C3) and rewords partial coverage', async () => {
    const host = await renderElement(<RiskCard risk={{ available: true, score: 60, grade: 'C', complete: false, coverage: { total: 10, succeeded: 9, failed: 1, warned: 0 } }} />);
    expect(host.querySelector('.risk-score')?.getAttribute('title')).toContain('critical ×10');
    expect(host.textContent).toContain('9 of 10 analyzers ran');
    expect(host.textContent).not.toContain('9/10');
  });

  it('explains the grade in plain language and marks a partial-coverage grade provisional', async () => {
    const host = await renderElement(<RiskCard risk={{ available: true, score: 12, grade: 'B', complete: false, counts: { high: 2, low: 2 }, coverage: { total: 4, succeeded: 3, failed: 1, warned: 0 } }} />);
    expect(host.querySelector('.risk-explain')?.textContent).toContain('B means moderate risk. The score of 12 comes mostly from 2 high and 2 low findings');
    expect(host.querySelector('.risk-explain')?.textContent).toContain('treat this grade as provisional');
    expect(host.querySelector('.grade-provisional')).not.toBeNull();
  });

});

describe('WorkspacePage copy path', () => {
  it('clears the "Copied" feedback timer when the page unmounts', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(() => Promise.resolve()) }, configurable: true });
    const host = await render(detailFetchMock({ items: [scanRow()], total: 1 }));
    const setTimeoutSpy = vi.spyOn(window, 'setTimeout');
    expect(host.querySelector('.workspace-path, .page-heading-main')).toBeNull();
    await openPanel(host, 'Workspace settings');
    const copy = host.querySelector<HTMLButtonElement>('button[aria-label="Copy path"]');
    expect(copy).toBeInstanceOf(HTMLElement);
    await act(async () => { copy!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(copy!.title).toBe('Copied');
    const timerIndex = setTimeoutSpy.mock.calls.findIndex(([, delay]) => delay === 1400);
    expect(timerIndex).toBeGreaterThanOrEqual(0);
    const timerId = setTimeoutSpy.mock.results[timerIndex].value;
    const clearTimeoutSpy = vi.spyOn(window, 'clearTimeout');
    await act(async () => { root.unmount(); });
    expect(clearTimeoutSpy).toHaveBeenCalledWith(timerId);
    setTimeoutSpy.mockRestore();
    clearTimeoutSpy.mockRestore();
    Reflect.deleteProperty(navigator, 'clipboard');
  });
});

describe('WorkspacePage missing workspace folder (#62)', () => {
  it('explains the missing folder, blocks scanning, and offers removal', async () => {
    const host = await render(detailFetchMock({ items: [scanRow()], total: 1 }, workspacePayload({ root_missing: true, root_problem: 'missing' })));
    const panel = host.querySelector('.root-missing-panel');
    expect(panel?.getAttribute('role')).toBe('alert');
    expect(panel?.textContent).toContain('Folder missing');
    expect(panel?.textContent).toContain('C:\\code\\claire-frontend no longer exists');
    expect([...host.querySelectorAll('button')].find(b => b.textContent === 'Scan setup')?.disabled).toBe(true);
    expect(panel!.querySelector('button')).toBeNull();
    const remove = [...host.querySelectorAll<HTMLButtonElement>('dialog button')].find((b) => b.textContent === 'Remove workspace')!;
    await act(async () => { remove.click(); });
    expect(document.body.textContent).toContain('Remove this workspace?');
  });

  it('shows no missing-folder state for a healthy workspace', async () => {
    const host = await render(detailFetchMock({ items: [scanRow()], total: 1 }, workspacePayload({ root_missing: false })));
    expect(host.querySelector('.root-missing-panel')).toBeNull();
    expect(host.querySelector('.root-missing-badge')).toBeNull();
    expect([...host.querySelectorAll('button')].find(b => b.textContent === 'Scan setup')?.disabled).toBe(false);
  });
});


describe('WorkspaceDetailPage failed latest scan', () => {
  it('does not call a failed scan workspace unscanned', async () => {
    const workspace = workspacePayload({
      latest_scan: { id: 'scan-failed', workspace_id: 'ws-1', state: 'failed', total_findings: 0 },
      last_completed_scan: undefined,
    });
    const host = await render(detailFetchMock({
      scans: [scanRow({ id: 'scan-failed', state: 'failed', total_findings: 0 })],
    }, workspace));
    expect(host.textContent).toContain('Latest attempt · failed');
    expect(host.querySelector('.overview-plots')).toBeNull();
    expect(host.textContent).not.toContain('no scan yet');
    expect(host.textContent).not.toContain('0 of 0 analyzers ready');
  });

  it('shows the empty-language message once', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow()] }, workspacePayload({ languages: [] })));
    const text = host.textContent ?? '';
    expect(text.split('No supported source languages found')).toHaveLength(2);
  });
});

describe('WorkspaceDetailPage housekeeping', () => {
  it('opens pruning from workspace settings', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow()] }));
    await openPanel(host, 'Workspace settings');
    await openPanel(host, 'Prune scan history');
    expect(host.querySelector('dialog[aria-label="Prune scan history"] input')).not.toBeNull();
  });
});

describe('WorkspaceDetailPage settings validation', () => {
  async function openSettings(host: HTMLElement) {
    await openPanel(host, 'Workspace settings');
    return host.querySelector<HTMLElement>('.settings-editor')!;
  }

  async function setInput(input: HTMLInputElement, value: string) {
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      setter.call(input, value);
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
  }

  it('keeps empty and overlong names inline instead of saving a silent revert or truncation', async () => {
    const host = await render(detailFetchMock({ scans: [scanRow()] }));
    const form = await openSettings(host);
    const input = form.querySelector<HTMLInputElement>('#workspace-settings-name')!;
    const save = [...form.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.type === 'submit')!;
    await setInput(input, '   ');
    await act(async () => { save.click(); });
    expect(form.querySelector('#workspace-settings-name-error')?.textContent).toBe('Enter a workspace name.');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(document.activeElement).toBe(input);

    await setInput(input, 'x'.repeat(81));
    expect(form.querySelector('#workspace-settings-name-error')).toBeNull();
    await act(async () => { save.click(); });
    expect(form.querySelector('#workspace-settings-name-error')?.textContent).toBe('Keep the name to 80 characters or fewer.');
    expect(form.textContent).toContain('81/80 characters');
  });
});
