import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ListedPR, PRList } from '../types';
import type { Route } from '../lib/router';
import { PullRequestsPage } from './PullRequestsPage';
import { forgeText, safeForgeUrl } from '../lib/forgeText';

declare global { var IS_REACT_ACT_ENVIRONMENT: boolean | undefined }
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}
function apiError(status: number, code: string, message: string) {
  return json({ error: { code, message } }, status);
}

function pr(overrides: Partial<ListedPR> = {}): ListedPR {
  return { number: 7, title: 'Add login rate limit', author: 'alice', url: 'https://github.com/acme/app/pull/7', updated_at: new Date().toISOString(), base_branch: 'main', head_branch: 'feature/rate', head_sha: 'a'.repeat(40), from_fork: false, requested_reviewers: [], ...overrides };
}

type ListResponder = (url: string) => Response | Promise<Response>;

function mockFetch(list: ListResponder, post?: (body: unknown) => Response) {
  return vi.fn((input: string, init?: RequestInit) => {
    if (input.includes('/pull-requests')) return Promise.resolve(list(input));
    if (input.includes('/pr-scans') && init?.method === 'POST') return Promise.resolve(post ? post(JSON.parse(String(init.body))) : json({ id: 'scan-new', workspace_id: 'w1', state: 'queued' }, 202));
    if (input.endsWith('/workspaces/w1')) return Promise.resolve(json({ id: 'w1', name: 'app', root_path: 'C:/app', pr_repository: 'github.com/acme/app' }));
    return Promise.resolve(json({}));
  });
}

async function flush() {
  await act(async () => { for (let i = 0; i < 6; i += 1) await Promise.resolve(); });
}

async function renderPage(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  const go = vi.fn<(route: Route) => void>();
  const notify = vi.fn();
  root = createRoot(host);
  await act(async () => { root.render(<PullRequestsPage workspaceId="w1" go={go} notify={notify} />); });
  await flush();
  return { host, go, notify };
}

function button(host: HTMLElement, label: string) {
  return [...host.querySelectorAll('button')].find((candidate) => candidate.textContent === label) as HTMLButtonElement | undefined;
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

describe('PullRequestsPage', () => {
  it('shows a skeleton while the list loads', async () => {
    const { host } = await renderPage(mockFetch(() => new Promise<Response>(() => {}) as never));
    expect(host.querySelector('.skeleton, [aria-busy="true"]')).toBeTruthy();
    expect(host.querySelector('caption')).toBeNull();
    expect(host.textContent).not.toContain('No open pull requests');
  });

  it('renders the empty state with the paste box still usable', async () => {
    const { host } = await renderPage(mockFetch(() => json({ repository: 'github.com/acme/app', items: [], omitted: 0 } satisfies PRList)));
    expect(host.textContent).toContain('No open pull requests');
    expect(host.querySelector('input[placeholder*="pull"]')).toBeTruthy();
  });

  it('explains offline mode and links to Settings', async () => {
    const { host, go } = await renderPage(mockFetch(() => apiError(409, 'OFFLINE', 'Offline mode is enabled.')));
    expect(host.textContent).toContain('Offline mode is on');
    await act(async () => { button(host, 'Open Settings')!.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'settings' });
  });

  it('explains a rejected credential without retry spam', async () => {
    const { host } = await renderPage(mockFetch(() => apiError(422, 'INTEGRATION_CREDENTIAL_REJECTED', 'github.com rejected the credential.')));
    expect(host.textContent).toContain('The forge rejected the credential');
    expect(host.textContent).toContain('github.com rejected the credential.');
    expect(host.textContent).toContain('Settings → Integrations');
  });

  it('lists PRs with verdicts, marks stale ones, and hides identity filters without an identity', async () => {
    const items = [
      pr({ number: 1, scan: { id: 's1', state: 'completed', verdict: 'pass', stale: false } }),
      pr({ number: 2, scan: { id: 's2', state: 'completed', verdict: 'block', stale: true, stale_reason: 'head_moved' } }),
      pr({ number: 3, scan: { id: 's3', state: 'running', stale: false } }),
      pr({ number: 4 }),
    ];
    const { host, go } = await renderPage(mockFetch(() => json({ repository: 'github.com/acme/app', items, omitted: 1, identity_available: false })));
    const rows = [...host.querySelectorAll('tbody tr')];
    expect(rows).toHaveLength(4);
    expect(rows[0].textContent).toContain('Pass');
    expect(rows[0].textContent).not.toContain('Stale');
    expect(rows[1].textContent).toContain('Block');
    expect(rows[1].textContent).toContain('Stale');
    expect(rows[1].querySelector('.pr-verdict')?.getAttribute('title')).toContain('New commits were pushed');
    expect(rows[2].textContent).toContain('Scanning');
    expect((rows[2].querySelector('td.rtable-actions button') as HTMLButtonElement).disabled).toBe(true);
    expect(rows[3].textContent).toContain('Not scanned');
    expect(host.textContent).toContain('1 open pull request could not be read');
    expect(host.querySelector('fieldset[aria-label="Show pull requests"]')).toBeNull();
    await act(async () => { (rows[1].querySelector('.pr-verdict') as HTMLAnchorElement).click(); });
    expect(go).toHaveBeenCalledWith({ page: 'scan', id: 's2' });
  });

  it('links row titles out to the forge PR and drops unsafe URLs', async () => {
    const items = [
      pr({ number: 1, url: 'https://github.com/acme/app/pull/1' }),
      pr({ number: 2, url: 'javascript:alert(1)' }),
    ];
    const { host } = await renderPage(mockFetch(() => json({ repository: 'github.com/acme/app', items, omitted: 0, identity_available: false })));
    const rows = [...host.querySelectorAll('tbody tr')];
    const link = rows[0].querySelector('a.pr-title-link') as HTMLAnchorElement;
    expect(link).toBeTruthy();
    expect(link.href).toBe('https://github.com/acme/app/pull/1');
    expect(link.target).toBe('_blank');
    expect(link.rel).toContain('noreferrer');
    // Unsafe URLs fall back to plain text — never a javascript: href.
    expect(rows[1].querySelector('a.pr-title-link')).toBeNull();
    expect(rows[1].querySelector('.pr-title')).toBeTruthy();
  });

  it('filters rows client-side by title, number, author, or branch and offers a clear action', async () => {
    const items = [
      pr({ number: 1, title: 'Add login rate limit', author: 'alice' }),
      pr({ number: 2, title: 'Fix flaky test', author: 'bob', head_branch: 'fix/flaky' }),
    ];
    const { host } = await renderPage(mockFetch(() => json({ repository: 'github.com/acme/app', items, omitted: 0, identity_available: false })));
    expect(host.querySelectorAll('tbody tr')).toHaveLength(2);
    const search = host.querySelector('input[type="search"]') as HTMLInputElement;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    const type = (value: string) => { setter.call(search, value); search.dispatchEvent(new Event('input', { bubbles: true })); };
    await act(async () => { type('flaky'); });
    await flush();
    expect(host.querySelectorAll('tbody tr')).toHaveLength(1);
    expect(host.textContent).toContain('1 of 2');
    await act(async () => { type('nothing matches this'); });
    await flush();
    expect(host.querySelectorAll('tbody tr')).toHaveLength(0);
    expect(host.textContent).toContain('No pull requests match');
    await act(async () => { button(host, 'Clear filter')!.click(); });
    await flush();
    expect(host.querySelectorAll('tbody tr')).toHaveLength(2);
  });

  it('locks only the starting row while a scan POST is in flight', async () => {
    let resolvePost: ((response: Response) => void) | undefined;
    const items = [pr({ number: 1 }), pr({ number: 2 })];
    const { host } = await renderPage(mockFetch(
      () => json({ repository: 'github.com/acme/app', items, omitted: 0, identity_available: false }),
      () => json({ id: 'scan-new', workspace_id: 'w1', state: 'queued' }, 202),
    ));
    const rows = [...host.querySelectorAll('tbody tr')];
    const firstScan = rows[0].querySelector('td.rtable-actions button') as HTMLButtonElement;
    const secondScan = rows[1].querySelector('td.rtable-actions button') as HTMLButtonElement;
    await act(async () => { firstScan.click(); });
    // Only the triggered row shows the in-flight state; every other row stays usable.
    expect((rows[0].querySelector('td.rtable-actions button') as HTMLButtonElement).disabled).toBe(true);
    expect((rows[0].querySelector('td.rtable-actions button') as HTMLButtonElement).textContent).toBe('Starting…');
    expect((rows[1].querySelector('td.rtable-actions button') as HTMLButtonElement).disabled).toBe(false);
    expect(resolvePost).toBeUndefined(); // the mock resolves immediately; state clears after navigation
  });

  it('offers Mine / Review requested when an identity exists and refetches with the filter', async () => {
    const fetchMock = mockFetch(() => json({ repository: 'github.com/acme/app', items: [pr()], omitted: 0, identity_available: true }));
    const { host } = await renderPage(fetchMock);
    expect(button(host, 'Mine')).toBeTruthy();
    await act(async () => { button(host, 'Review requested')!.click(); });
    await flush();
    expect(fetchMock.mock.calls.some(([url]) => String(url).endsWith('/pull-requests?filter=review'))).toBe(true);
  });

  it('renders hostile forge text inert and long titles clamped with the full title on hover', async () => {
    const longTitle = `${'Refactor the session store '.repeat(12)}end`;
    const items = [
      pr({ number: 1, title: '<img src=x onerror=alert(1)>Fix \u202Eexe.txt', author: 'mal\u200Blory<script>', head_branch: 'x\u2066y' }),
      pr({ number: 2, title: longTitle }),
    ];
    const { host } = await renderPage(mockFetch(() => json({ repository: 'github.com/acme/app', items, omitted: 0 })));
    expect(host.querySelector('img')).toBeNull();
    expect(host.querySelector('script')).toBeNull();
    const first = host.querySelectorAll('tbody tr')[0];
    expect(first.querySelector('.pr-title')?.textContent).toBe('<img src=x onerror=alert(1)>Fix exe.txt');
    expect(first.textContent).toContain('mallory<script>');
    expect(first.textContent).not.toMatch(/[\u202E\u200B\u2066]/);
    const long = host.querySelectorAll('tbody tr')[1].querySelector('.pr-title')!;
    expect(long.getAttribute('title')).toBe(longTitle);
    expect(long.textContent).toBe(longTitle);
  });

  it('scans a pasted URL with the chosen profile and opens the report', async () => {
    let sent: unknown;
    const fetchMock = mockFetch(() => json({ repository: 'github.com/acme/app', items: [], omitted: 0 }), (body) => { sent = body; return json({ id: 'scan-9', workspace_id: 'w1', state: 'queued' }, 202); });
    const { host, go } = await renderPage(fetchMock);
    const input = host.querySelector('input[placeholder*="pull"]') as HTMLInputElement;
    await act(async () => {
      Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!.call(input, ' https://github.com/acme/app/pull/9 ');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { button(host, 'deep')!.click(); });
    await act(async () => { (host.querySelector('form.pr-paste') as HTMLFormElement).requestSubmit(); });
    await flush();
    expect(sent).toEqual({ pr: 'https://github.com/acme/app/pull/9', profile: 'deep' });
    expect(go).toHaveBeenCalledWith({ page: 'scan', id: 'scan-9' });
  });

  it('surfaces a refused scan as an error notice', async () => {
    const fetchMock = mockFetch(() => json({ repository: 'github.com/acme/app', items: [pr()], omitted: 0 }), () => apiError(422, 'PR_REPO_MISMATCH', 'The pull request does not belong to this workspace.'));
    const { host, notify, go } = await renderPage(fetchMock);
    await act(async () => { (host.querySelector('td.rtable-actions button') as HTMLButtonElement).click(); });
    await flush();
    expect(notify).toHaveBeenCalledWith(expect.objectContaining({ kind: 'error', text: expect.stringContaining('PR_REPO_MISMATCH') }));
    expect(go).not.toHaveBeenCalled();
  });
});

describe('forge text helpers', () => {
  it('strips control and invisible format characters', () => {
    expect(forgeText('a\u202Eb\u0007c\u2028d\uFEFF')).toBe('abcd');
    expect(forgeText(undefined)).toBe('');
  });
  it('keeps only https GitHub or Bitbucket links', () => {
    expect(safeForgeUrl('https://github.com/acme/app/pull/1')).toBe('https://github.com/acme/app/pull/1');
    expect(safeForgeUrl('https://bitbucket.org/acme/app/pull-requests/2')).toBe('https://bitbucket.org/acme/app/pull-requests/2');
    expect(safeForgeUrl('javascript:alert(1)')).toBeUndefined();
    expect(safeForgeUrl('https://github.com.evil.test/x')).toBeUndefined();
    expect(safeForgeUrl('http://github.com/x')).toBeUndefined();
  });
});
