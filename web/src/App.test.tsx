import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

/** `GET /api/v1/workspaces?...` list (Home + Workspaces pages), not `POST` nor `/workspaces/{id}`. */
function isWorkspacesListGET(input: string, init?: RequestInit): boolean {
  if (init?.method && init.method !== 'GET') return false;
  return input.split('?')[0] === '/api/v1/workspaces';
}

function workspacesListPage(items: unknown[]) {
  return { items, total: items.length, page: 1, page_size: 100, has_next: false };
}

async function render(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<App />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

/** Close app lives in the nav's "More options" overflow (nav-clarity pass), a
 *  Radix menu portaled outside the app host. Open the trigger with its
 *  keyboard affordance, then pick the danger item. */
async function closeAppDialog(host: HTMLElement) {
  const moreOptions = host.querySelector('button[aria-label="More options"]');
  expect(moreOptions).toBeInstanceOf(HTMLElement);
  await act(async () => { moreOptions!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); });
  const closeApp = [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"]')].find((item) => item.textContent === 'Close app');
  expect(closeApp).toBeInstanceOf(HTMLElement);
  await act(async () => { closeApp!.click(); await Promise.resolve(); await Promise.resolve(); });
}

describe('Blunt Code', () => {
  beforeEach(() => { window.history.replaceState({}, '', '/'); });
  afterEach(async () => { await act(async () => { root?.unmount(); }); document.body.replaceChildren(); vi.unstubAllGlobals(); });

  it.each(['/', '/workspaces', '/search?q=old', '/findings'])('resumes the latest project from %s', async path => {
    window.history.replaceState({}, '', path);
    const project = {id:'ws-1', name:'Example API', root_path:'/example'};
    const fetchMock = vi.fn((input: string) => {
      if (isWorkspacesListGET(input)) return Promise.resolve(json(workspacesListPage([project])));
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json(project));
      return Promise.resolve(json({items:[]}));
    });
    await render(fetchMock);
    expect(window.location.pathname).toBe('/workspaces/ws-1');
    expect(window.location.search).toBe('');
    expect(fetchMock.mock.calls.some(([url]) => url.includes('sort=last_opened&order=desc'))).toBe(true);
  });

  it('offers a folder picker and manual entry without a project', async () => {
    const host = await render(vi.fn(() => Promise.resolve(json(workspacesListPage([])))));
    expect(host.textContent).toContain('Choose folder');
    expect(host.textContent).toContain('Enter folder path');
  });

  it('shows the backend error without exposing implementation detail', async () => {
    const fetchMock = vi.fn((input: string, init?: RequestInit) => Promise.resolve(isWorkspacesListGET(input, init)
      ? json({ error: { code: 'WORKSPACE_PATH_INACCESSIBLE', message: 'Workspace directory is unavailable.' } }, 422)
      : json({ items: [] })));
    const host = await render(fetchMock);
    expect(host.textContent).toContain('Could not load this view');
    expect(host.textContent).toContain('WORKSPACE_PATH_INACCESSIBLE: Workspace directory is unavailable.');
  });

  it('loads the real rules envelope and saves a file exclusion', async () => {
    window.history.replaceState({}, '', '/workspaces/ws-1/files');
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json({ id: 'ws-1', name: 'Example', root_path: 'C:\\code\\example' }));
      if (input.endsWith('/tree')) return Promise.resolve(json({ items: [{ path: 'src', name: 'src', type: 'directory', included: true, has_children: true }] }));
      if (input.endsWith('/rules')) return Promise.resolve(json({ items: [] }));
      if (input.endsWith('/path-overrides') && init?.method === 'PUT') return Promise.resolve(json({ items: [{ relative_path: 'src', mode: 'exclude' }] }));
      if (input.endsWith('/path-overrides')) return Promise.resolve(json({ items: [] }));
      return Promise.resolve(json({ items: [] }));
    });

    const host = await render(fetchMock);
    const checkbox = host.querySelector<HTMLInputElement>('input[aria-label="Include src"]');
    expect(checkbox).not.toBeNull();
    await act(async () => { checkbox!.click(); });
    const save = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Save selection');
    await act(async () => { save!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/workspaces/ws-1/path-overrides', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ overrides: [{ relative_path: 'src', mode: 'exclude' }] }) }));
  });

  it('shows language support instead of package identifiers', async () => {
    window.history.replaceState({}, '', '/tools');
    const host = await render(vi.fn(() => Promise.resolve(json({ items: [
      {id:'ghost', registered:true, ready:false, managed_tool:'ghost', languages:['python']},
    ]}))));
    expect(host.textContent).toContain('Python');
    expect(host.textContent).not.toContain('ghost');
  });

  it('shows layout skeletons with a screen-reader loading label while data is pending', async () => {
    const pending = new Promise<Response>(() => {});
    const fetchMock = vi.fn(() => pending);
    const host = await render(fetchMock);
    expect(host.textContent).toContain('Loading');
  });

  it('paginates scan history in the workspace view', async () => {
    window.history.replaceState({}, '', '/workspaces/ws-1/scans');
    const scans = Array.from({ length: 7 }, (_, index) => ({
      id: `scan-${index + 1}`,
      workspace_id: 'ws-1',
      state: 'completed',
      started_at: `2026-08-${String(index + 1).padStart(2, '0')}T10:00:00Z`,
      finished_at: `2026-08-${String(index + 1).padStart(2, '0')}T10:01:00Z`,
      new_count: index + 1,
    }));
    const fetchMock = vi.fn((input: string) => {
      if (input.includes('/workspaces/ws-1/scans?')) {
        const page = Number(new URL(input, 'http://localhost').searchParams.get('page'));
        return Promise.resolve(json({ items: scans.slice((page - 1)*6,page*6), page, total:7, page_size:6, has_next:page===1 }));
      }
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json({ id: 'ws-1', name: 'Example API', root_path: 'C:\\code\\example-api', latest_scan: scans[0] }));
      return Promise.resolve(json({ items: [] }));
    });

    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Page 1 of 2');
    expect([...host.querySelectorAll('button')].filter((button) => button.textContent === 'Open report')).toHaveLength(6);
    const next = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Next');
    expect(next).toBeInstanceOf(HTMLElement);
    await act(async () => { next!.click(); });
    expect(host.textContent).toContain('Page 2 of 2');
    expect([...host.querySelectorAll('button')].filter((button) => button.textContent === 'Open report')).toHaveLength(1);
  });

  it('renders a saved report without opening a live stream from documented endpoints', async () => {
    window.history.replaceState({}, '', '/scans/scan-1');
    const scan = { id: 'scan-1', workspace_id: 'ws-1', state: 'completed', started_at: '2026-08-12T00:00:00Z', finished_at: '2026-08-12T00:00:02Z', total_findings: 1, analyzer_runs: [{ analyzer_id: 'biome', status: 'succeeded' }, { analyzer_id: 'semgrep', status: 'succeeded' }, { analyzer_id: 'sonarqube', status: 'succeeded' }] };
    const finding = { id: 'finding-1', analyzer_id: 'biome', severity: 'high', category: 'correctness', title: 'Example finding', message: 'Undefined name', relative_path: 'src/main.py', start_line: 4 };
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-1')) return Promise.resolve(json(scan));
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, comparison: { new_count: 1, fixed_count: 0, persistent_count: 0 }, warnings: [], findings: [finding] }));
      if (input.endsWith('/scans/scan-1/findings/finding-1/preview')) return Promise.resolve(json({ path: 'src/main.py', highlight_start_line: 4, highlight_end_line: 4, lines: [{ number: 3, text: 'before()' }, { number: 4, text: 'undefinedName()' }, { number: 5, text: 'after()' }] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json(input.includes('analyzer=semgrep') ? { items: [], total: 0, limit: 25, offset: 0, has_more: false } : { items: [finding], total: 1, limit: 25, offset: 0, has_more: false }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.some(([url]) => url.endsWith('/events'))).toBe(false);
    // The h1 is the verdict ALONE; the counts sit in their own line beside it.
    // It used to be one 65-character sentence carrying verdict + counts +
    // caveat, which is why this route's h1 was 28px against 40px elsewhere.
    expect(host.querySelector('.scan-hero h1')?.textContent).toBe('Low risk');
    expect(host.querySelector('.scan-hero-stats')?.textContent).toContain('1 finding');
    expect(host.textContent).toContain('Example finding');
    expect(host.querySelector('.findings-table table')).not.toBeNull();
    // The browser owns popover visibility, Escape and focus restoration.
    const filters = host.querySelector<HTMLButtonElement>('button[popovertarget]')!;
    const panel = host.querySelector<HTMLElement>('.toolbar-groups')!;
    expect(panel.getAttribute('popover')).toBe('auto');
    expect(filters.getAttribute('popovertarget')).toBe(panel.id);
    expect(filters.getAttribute('aria-controls')).toBe(panel.id);
    expect(panel.querySelector('[popovertargetaction="hide"]')?.getAttribute('popovertarget')).toBe(panel.id);
    const toolChips = [...host.querySelectorAll<HTMLButtonElement>('.analysis-toolbar fieldset[aria-label="Tool"] .chip')];
    expect(toolChips.map((chip) => chip.textContent)).toEqual(['Biome1', 'Semgrep0', 'SonarQube0']);
    expect(host.querySelector('.load-more')).toBeNull();
    expect(host.textContent).toContain('3 of 3 analyzers ran'); // the meta line carries the outcome
    await act(async () => { toolChips.find((chip) => chip.textContent === 'Semgrep0')!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Semgrep reported no findings');
    await act(async () => { toolChips.find((chip) => chip.textContent === 'Semgrep0')!.click(); await Promise.resolve(); await Promise.resolve(); }); // clicking the active chip clears it
    // Clicking the row docks the source pane beside the list instead of opening a modal.
    const row = host.querySelector<HTMLTableRowElement>('.findings-table tbody tr');
    await act(async () => { row!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('open');
    expect(host.textContent).toContain('undefinedName()');
    expect(host.querySelector('.source-pane .code-preview code.highlight')?.textContent).toContain('undefinedName()');
  });

  it('shows an interrupted scan as a saved partial report, not a live scan', async () => {
    window.history.replaceState({}, '', '/scans/scan-interrupted');
    const scan = { id: 'scan-interrupted', workspace_id: 'ws-1', state: 'interrupted', started_at: '2026-08-12T00:00:00Z', finished_at: '2026-08-12T00:00:02Z', total_findings: 3, error_summary: 'Previous application process exited before scan completion.' };
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-interrupted')) return Promise.resolve(json(scan));
      if (input.includes('/scans/scan-interrupted/report')) return Promise.resolve(json({ scan, comparison: {}, warnings: ['Analysis was interrupted.'], findings: [] }));
      if (input.includes('/scans/scan-interrupted/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 25, offset: 0, has_more: false }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Saved report');
    // The caveat MOVED out of the h1 when the headline was split, so this now
    // asserts it survives as its own element. An interrupted scan that reads
    // like a finished one invites treating half a scan as the whole thing.
    expect(host.querySelector('.scan-hero h1')?.textContent).toBe('Scan interrupted');
    expect(host.querySelector('.scan-hero-caveat')?.textContent).toBe('partial results below');
    expect(host.textContent).not.toContain('Cancel scan');
  });

  it('summarizes a completed scan with zero findings and no filters', async () => {
    window.history.replaceState({}, '', '/scans/scan-clean');
    const scan = { id: 'scan-clean', workspace_id: 'ws-1', state: 'completed', started_at: '2026-08-12T00:00:00Z', finished_at: '2026-08-12T00:00:02Z', total_findings: 0, analyzer_runs: [{ analyzer_id: 'ruff', status: 'succeeded' }, { analyzer_id: 'semgrep', status: 'succeeded' }] };
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans/scan-clean')) return Promise.resolve(json(scan));
      if (input.includes('/scans/scan-clean/report')) return Promise.resolve(json({ scan, comparison: { new_count: 0, fixed_count: 0, persistent_count: 0 }, warnings: [], findings: [] }));
      if (input.includes('/scans/scan-clean/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 25, offset: 0, has_more: false }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    // A clean zero-finding scan shows the verdict alone — no "0 findings", and
    // no "coverage complete" chip, because a scan with nothing to report has no
    // qualification worth printing.
    expect(host.querySelector('.scan-hero h1')?.textContent).toBe('No active findings');
    expect(host.querySelector('.scan-hero-stats')).toBeNull();
    expect(host.textContent).toContain('No findings were reported by the checks that ran.');
    expect(host.textContent).not.toContain('No findings match these filters');
    expect(host.querySelector('.scan-grade')?.textContent).toContain('✓');
  });
});

describe('closing the app', () => {
  beforeEach(() => { window.history.replaceState({}, '', '/'); });
  afterEach(async () => { await act(async () => { root?.unmount(); }); document.body.replaceChildren(); vi.unstubAllGlobals(); });

  async function openCloseDialog(host: HTMLElement) {
    await closeAppDialog(host);
    return host.querySelector('.confirmation-dialog')!;
  }

  it('replaces the app with the stopped screen once the server confirms shutdown', async () => {
    const fetchMock = vi.fn((input: string, _init?: RequestInit) => {
      if (input.endsWith('/system/stop')) return Promise.resolve(json({ state: 'stopping' }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    const dialog = await openCloseDialog(host);
    const confirm = [...dialog.querySelectorAll('button')].find((button) => button.textContent === 'Close app')!;
    await act(async () => { confirm.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.some(([input, init]) => String(input).endsWith('/system/stop') && (init as RequestInit | undefined)?.method === 'POST')).toBe(true);
    expect(host.textContent).toContain('Blunt Code has stopped');
    expect(host.textContent).toContain('stay saved on this computer');
    // The dead app is gone: no rail, no nav, no clickable remnants, just the
    // farewell card.
    expect(host.querySelector('.studio-header')).toBeNull();
    expect(host.querySelector('.studio')).toBeNull();
    expect(host.textContent).toContain('Close this tab');
  });

  it('still stops when shutdown severs the connection mid-response', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/system/stop')) return Promise.reject(new TypeError('connection closed'));
      if (input.endsWith('/health')) return Promise.reject(new TypeError('connection closed'));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    const dialog = await openCloseDialog(host);
    const confirm = [...dialog.querySelectorAll('button')].find((button) => button.textContent === 'Close app')!;
    await act(async () => { confirm.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Blunt Code has stopped');
  });

  it('names the workspace with a running scan in the confirmation', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/scans')) return Promise.resolve(json({ scans: [
        { id: 'scan-live', workspace_id: 'ws-1', workspace_name: 'Example API', state: 'running' },
        { id: 'scan-old', workspace_id: 'ws-2', workspace_name: 'Other', state: 'completed' },
      ], total: 2 }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await openCloseDialog(host);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('A scan is still running on Example API');
  });
});

describe('update awareness', () => {
  beforeEach(() => { window.history.replaceState({}, '', '/'); });
  afterEach(async () => { await act(async () => { root?.unmount(); }); document.body.replaceChildren(); vi.unstubAllGlobals(); });

  it('never calls the update check unless the user opted in', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true, update_check: false }));
      if (input.endsWith('/update/check')) return Promise.resolve(json({ current: '0.16.23', latest: '0.17.0', available: true, release_url: '', release_notes: '' }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.filter(([input]) => String(input).endsWith('/update/check'))).toHaveLength(0);
    expect(host.textContent).not.toContain('is available.');
  });

  it('skips the opted-in check while offline mode is on', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: true, open_browser: true, update_check: true }));
      return Promise.resolve(json({ items: [] }));
    });
    await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.filter(([input]) => String(input).endsWith('/update/check'))).toHaveLength(0);
  });

  it('toasts once about a newer release with a link to the updater', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true, update_check: true }));
      if (input.endsWith('/update/check')) return Promise.resolve(json({ current: '0.16.23', latest: '0.17.0', available: true, release_url: 'https://example.com/r', release_notes: 'Notes' }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Blunt Code 0.17.0 is available.');
    const review = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Review update');
    expect(review).toBeInstanceOf(HTMLElement);
    await act(async () => { review!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(window.location.pathname).toBe('/about');
  });

  it('stays silent when the release matches', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true, update_check: true }));
      if (input.endsWith('/update/check')) return Promise.resolve(json({ current: '0.16.23', latest: '0.16.23', available: false, release_url: '', release_notes: '' }));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await render(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.filter(([input]) => String(input).endsWith('/update/check'))).toHaveLength(1);
    expect(host.textContent).not.toContain('is available.');
  });
});
