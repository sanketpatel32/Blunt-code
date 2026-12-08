import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Route } from '../lib/router';
import { SearchPage } from './SearchPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
}

/** Search page fetch mock keyed by URL prefix; the last matching route wins. */
function searchMock(routes: Array<[RegExp | string, unknown]>) {
  return vi.fn((input: string) => {
    for (const [pattern, body] of routes) {
      if (typeof pattern === 'string' ? input.startsWith(pattern) : pattern.test(input)) return Promise.resolve(json(body));
    }
    return Promise.resolve(json({ items: [], total: 0, page: 1, page_size: 25, has_next: false }));
  });
}

async function renderPage(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<SearchPage go={vi.fn<(r: Route) => void>()} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

beforeEach(() => {
  window.history.replaceState(null, '', '/');
});

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

const hit = (id: string, scanId: string, severity: string, rule: string) => ({
  id, analyzer_id: 'semgrep', rule_id: rule, fingerprint: `f-${id}`, severity, category: 'security',
  title: '', message: `${rule} issue in app/run.py`, relative_path: 'app/run.py', start_line: 12,
  scan_id: scanId, workspace_id: 'ws-1',
});

describe('SearchPage', () => {
  it('searches the latest scan per workspace by default; Include older scans asks for scope=all', async () => {
    const fetchMock = searchMock([['/api/v1/findings/search', { items: [hit('f1', 'scan-9', 'high', 'py-eval')], total: 1, page: 1, page_size: 25, has_next: false }]]);
    const host = await renderPage(fetchMock);
    const searchUrls = () => fetchMock.mock.calls.map(([input]) => String(input)).filter((url) => url.startsWith('/api/v1/findings/search'));
    expect(searchUrls().every((url) => !url.includes('scope='))).toBe(true);
    const toggle = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Include older scans')!;
    expect(toggle.getAttribute('aria-pressed')).toBe('false');
    await act(async () => { toggle.click(); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    expect(searchUrls().at(-1)).toContain('scope=all');
    expect(window.location.search).toContain('scope=all');
  });

  it('renders results with severity pills and links back to the originating report', async () => {
    const host = await renderPage(searchMock([
      ['/api/v1/findings/search', {
        items: [hit('f1', 'scan-9', 'critical', 'py-eval'), hit('f2', 'scan-3', 'low', 'E501')],
        total: 2, page: 1, page_size: 25, has_next: false,
      }],
    ]));
    expect(host.querySelectorAll('tbody tr')).toHaveLength(2);
    expect(host.querySelector('.severity.critical')?.textContent).toBe('critical');
    const links = [...host.querySelectorAll<HTMLAnchorElement>('a')].filter((a) => a.textContent === 'Open');
    expect(links.map((a) => a.getAttribute('href'))).toEqual(['/scans/scan-9', '/scans/scan-3']);
    expect(host.querySelector('table caption')?.textContent).toBe('Global search results'); // Loop W6
  });

  it('derives analyzer facet chips from the served results, not a fixed list', async () => {
    const fetchMock = searchMock([
      ['/api/v1/findings/search', {
        items: [{ ...hit('f1', 'scan-9', 'high', 'sql-injection'), analyzer_id: 'codeql-scanner' }],
        total: 1, page: 1, page_size: 25, has_next: false,
      }],
    ]);
    const host = await renderPage(fetchMock);
    // 'codeql-scanner' is in no curated list — the chip exists because the
    // served page says the analyzer produced a hit, and it filters on click.
    const fieldset = host.querySelector('fieldset[aria-label="Filter by analyzer"]')!;
    const chip = [...fieldset.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('codeql-scanner'));
    expect(chip).toBeInstanceOf(HTMLElement);
    expect(chip!.querySelector('.chip-count')?.textContent).toBe('1');
    await act(async () => { chip!.click(); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const asked = fetchMock.mock.calls.map(([input]) => String(input));
    expect(asked.some((url) => url.includes('analyzer=codeql-scanner'))).toBe(true);
  });

  it('groups consecutive same rule+file results into one header with deduped occurrence lines', async () => {
    const secret = (id: string, line: number) => ({
      ...hit(id, 'scan-9', 'critical', 'aws-access-token'),
      message: 'aws-access-token: Identified a pattern that may indicate AWS credentials.',
      relative_path: '.env',
      start_line: line,
    });
    const host = await renderPage(searchMock([
      ['/api/v1/findings/search', {
        items: [secret('f1', 34), secret('f2', 37), secret('f3', 34)],
        total: 3, page: 1, page_size: 25, has_next: false,
      }],
    ]));
    // Three identical rows collapse into one group header…
    const group = host.querySelector('.search-group-row');
    expect(group).toBeInstanceOf(HTMLElement);
    expect(group!.querySelector('.search-quicklook')!.getAttribute('aria-label')).toContain('3 occurrences');
    // …whose title comes from the message clause, not the echoed rule id — the
    // id renders once (neutral rule tag), never the "aws-access-token:
    // aws-access-token: …" double.
    expect(group!.textContent).toContain('Identified a pattern that may indicate AWS credentials');
    expect(group!.textContent!.split('aws-access-token')).toHaveLength(2); // id appears exactly once
    // Occurrence lines are deduped by line number (34 appears twice upstream).
    // They share ONE indented row under the header rather than taking a
    // full-width table row each, so the count that matters is the number of
    // line links, not the number of <tr>s.
    expect(host.querySelectorAll('.search-occurrence-row')).toHaveLength(1);
    const lines2 = [...host.querySelectorAll<HTMLElement>('.search-occurrence')];
    expect(lines2.map((el) => el.textContent)).toEqual(['Line 34', 'Line 37']);
    // The compact pill is not the only place the path exists: keyboard focus
    // opens a tooltip with the complete location, and activation opens quick
    // look (the touch route) with the same location in readable text.
    expect(lines2[0].getAttribute('aria-label')).toContain('.env');
    await act(async () => {
      lines2[0].focus();
      await new Promise((resolve) => setTimeout(resolve, 260));
    });
    expect([...document.body.querySelectorAll('[role="tooltip"]')].some((tip) => tip.textContent?.includes('.env:34'))).toBe(true);
    await act(async () => { lines2[0].click(); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(document.body.textContent).toContain('.env:34');
    // Toggling the chip ungroups back to flat per-occurrence rows.
    const toggle = [...host.querySelectorAll<HTMLButtonElement>('.toolbar-filters .chip')].find((b) => b.textContent === 'Group by rule + file')!;
    expect(toggle.getAttribute('aria-pressed')).toBe('true');
    await act(async () => { toggle.click(); });
    expect(host.querySelectorAll('.search-group-row')).toHaveLength(0);
    expect(host.querySelectorAll('tbody tr')).toHaveLength(3);
  });

  it('shows the filtered empty state when workspaces exist but nothing matches', async () => {
    const host = await renderPage(searchMock([
      ['/api/v1/workspaces', [{ id: 'ws-1', name: 'Example', root_path: 'C:\\code\\example' }]],
    ]));
    expect(host.textContent).toContain('No matching findings');
    expect(host.textContent).not.toContain('Nothing to search yet');
  });

  it('shows the cold-start empty state with a route to the add-workspace flow when no workspaces exist', async () => {
    const go = vi.fn<(r: Route) => void>();
    vi.stubGlobal('fetch', searchMock([]));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<SearchPage go={go} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Nothing to search yet');
    expect(host.textContent).toContain('Add a workspace and run your first scan');
    const add = [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent === 'Add workspace')!;
    expect(add).toBeInstanceOf(HTMLElement);
    await act(async () => { add.click(); });
    expect(go).toHaveBeenCalledWith({ page: 'workspaces' });
  });

  it('filters by workspace through the name select while the URL keeps the mapped id', async () => {
    // jsdom lacks the pointer-capture and scroll APIs Radix Select relies on.
    Element.prototype.hasPointerCapture = () => false;
    Element.prototype.releasePointerCapture = () => {};
    Element.prototype.scrollIntoView = () => {};
    const calls: string[] = [];
    vi.stubGlobal('fetch', vi.fn((input: string) => {
      calls.push(String(input));
      if (String(input).split('?')[0] === '/api/v1/workspaces') return Promise.resolve(json([{ id: 'ws-uuid-77', name: 'Alpha', root_path: 'C:\\alpha' }]));
      return Promise.resolve(json({ items: [], total: 0, page: 1, page_size: 25, has_next: false }));
    }));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<SearchPage go={vi.fn<(r: Route) => void>()} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });

    // Open the workspace scope select and pick "Alpha" by its name.
    const trigger = host.querySelector<HTMLButtonElement>('[aria-label="Filter by workspace"]')!;
    expect(trigger.textContent).toContain('All workspaces');
    await act(async () => { trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); });
    const options = [...document.body.querySelectorAll<HTMLElement>('[role="option"]')];
    const alpha = options.find((o) => o.textContent === 'Alpha');
    expect(alpha).toBeInstanceOf(HTMLElement); // listed by name — never by raw id
    expect(options.map((o) => o.textContent)).not.toContain('ws-uuid-77');
    await act(async () => {
      alpha!.dispatchEvent(new Event('pointerdown', { bubbles: true }));
      alpha!.dispatchEvent(new Event('pointerup', { bubbles: true }));
      alpha!.click();
    });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });

    // The select shows the name; the request and the URL carry the mapped id.
    expect(host.querySelector('[aria-label="Filter by workspace"]')!.textContent).toContain('Alpha');
    const searchCalls = () => calls.filter((c) => c.includes('/findings/search'));
    expect(searchCalls().some((c) => c.includes('workspace_id=ws-uuid-77'))).toBe(true);
    expect(window.location.search).toContain('workspace=ws-uuid-77');

    // Picking "All workspaces" clears the scope everywhere.
    await act(async () => { host.querySelector<HTMLButtonElement>('[aria-label="Filter by workspace"]')!.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })); });
    const all = [...document.body.querySelectorAll<HTMLElement>('[role="option"]')].find((o) => o.textContent === 'All workspaces')!;
    await act(async () => {
      all.dispatchEvent(new Event('pointerdown', { bubbles: true }));
      all.dispatchEvent(new Event('pointerup', { bubbles: true }));
      all.click();
    });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(searchCalls().at(-1)).not.toContain('workspace_id=');
    expect(window.location.search).not.toContain('workspace=');
  });

  it('debounces typing into one request that carries q and paging params', async () => {
    vi.useFakeTimers();
    let fetchMock: ReturnType<typeof vi.fn>;
    vi.stubGlobal('fetch', fetchMock = vi.fn(() => Promise.resolve(json({ items: [], total: 0, page: 1, page_size: 25, has_next: false }))));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<SearchPage go={vi.fn()} />); });
    await act(async () => { await Promise.resolve(); });
    fetchMock.mockClear();
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      setter.call(input, 'race');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { vi.advanceTimersByTime(249); });
    expect(fetchMock).not.toHaveBeenCalled(); // still inside the debounce window
    await act(async () => { vi.advanceTimersByTime(10); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(String(fetchMock.mock.calls[0][0])).toContain('q=race');
    expect(String(fetchMock.mock.calls[0][0])).toContain('page=1');
    expect(String(fetchMock.mock.calls[0][0])).toContain('page_size=25');
  });

  it('pages forward and back through server windows and resets to page 1 on a new filter', async () => {
    vi.useFakeTimers();
    const calls: string[] = [];
    const fetchMock = vi.fn((input: string) => {
      calls.push(String(input));
      const url = String(input);
      const page = Number(new URL(url, 'http://x').searchParams.get('page') ?? '1');
      return Promise.resolve(json({
        items: page === 1 ? [hit('f1', 'scan-1', 'high', 'r1')] : [],
        total: 26, page, page_size: 25, has_next: page < 2,
      }));
    });
    vi.stubGlobal('fetch', fetchMock);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<SearchPage go={vi.fn()} />); });
    await act(async () => { await Promise.resolve(); });
    const next = [...host.querySelectorAll<HTMLButtonElement>('.findings-pagination button')].find((b) => b.textContent === 'Next')!;
    await act(async () => { next.click(); });
    await act(async () => { await Promise.resolve(); });
    expect(calls.at(-1)).toContain('page=2');
    const previous = [...host.querySelectorAll<HTMLButtonElement>('.findings-pagination button')].find((b) => b.textContent === 'Previous')!;
    await act(async () => { previous.click(); });
    await act(async () => { await Promise.resolve(); });
    expect(calls.at(-1)).toContain('page=1');
    // A severity pill click must reset to page 1.
    calls.length = 0;
    const pill = host.querySelector<HTMLButtonElement>('.severity-pill')!;
    await act(async () => { pill.click(); });
    await act(async () => { await Promise.resolve(); });
    expect(calls.at(-1)).toContain('page=1');
    expect(calls.at(-1)).toContain('severity=critical');
  });

  it('keeps a deep-linked page on mount and clamps an out-of-range page to the last served page', async () => {
    const calls: string[] = [];
    const fetchMock = vi.fn((input: string) => {
      calls.push(String(input));
      const page = Number(new URL(String(input), 'http://x').searchParams.get('page') ?? '1');
      return Promise.resolve(json({
        items: page === 2 ? [hit('f2', 'scan-2', 'high', 'r2')] : [hit('f1', 'scan-1', 'high', 'r1')],
        total: 26, page, page_size: 25, has_next: page < 2,
      }));
    });
    window.history.replaceState(null, '', '/search?q=error&page=999999');
    const host = await renderPage(fetchMock);
    const searchCalls = () => calls.filter((c) => c.includes('/findings/search'));
    expect(searchCalls()[0]).toContain('page=999999'); // the deep link survives the mount (no reset to 1)
    expect(searchCalls()[0]).toContain('q=error');
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(searchCalls().at(-1)).toContain('page=2'); // out-of-range page snapped to the last page
    expect(window.location.search).toContain('page=2');
    expect(host.querySelectorAll('tbody tr')).toHaveLength(1);
  });

  it('keeps the page restored by browser Back/Forward instead of resetting it and rewriting the URL', async () => {
    const calls: string[] = [];
    const fetchMock = vi.fn((input: string) => {
      calls.push(String(input));
      const page = Number(new URL(String(input), 'http://x').searchParams.get('page') ?? '1');
      return Promise.resolve(json({ items: [hit(`f${page}`, 'scan-1', 'high', 'r1')], total: 100, page, page_size: 25, has_next: page < 4 }));
    });
    window.history.replaceState(null, '', '/search?q=error&severity=high&page=3');
    await renderPage(fetchMock);
    const searchCalls = () => calls.filter((c) => c.includes('/findings/search')).map((c) => new URL(c, 'http://x').searchParams);

    // Forward to another entry, then Back to the paged one.
    window.history.pushState(null, '', '/search?q=other');
    await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(searchCalls().at(-1)!.get('q')).toBe('other');
    expect(searchCalls().at(-1)!.get('page')).toBe('1');

    window.history.replaceState(null, '', '/search?q=error&severity=high&page=3');
    await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    const last = searchCalls().at(-1)!;
    expect(last.get('q')).toBe('error');
    expect(last.get('severity')).toBe('high');
    expect(last.get('page')).toBe('3');
    // No request after the restore went out for page 1 with the restored filters.
    expect(searchCalls().filter((p) => p.get('q') === 'error' && p.get('page') === '1')).toHaveLength(0);
    expect(new URLSearchParams(window.location.search).get('page')).toBe('3');
  });

  it('still resets to page 1 when the user types a new query after a history restore', async () => {
    const calls: string[] = [];
    const fetchMock = vi.fn((input: string) => {
      calls.push(String(input));
      const page = Number(new URL(String(input), 'http://x').searchParams.get('page') ?? '1');
      return Promise.resolve(json({ items: [hit(`f${page}`, 'scan-1', 'high', 'r1')], total: 100, page, page_size: 25, has_next: page < 4 }));
    });
    const host = await renderPage(fetchMock);
    window.history.replaceState(null, '', '/search?q=error&page=3');
    await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await act(async () => { await Promise.resolve(); });
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    const nativeSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      nativeSetter.call(input, 'errors');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { await new Promise((resolve) => setTimeout(resolve, 300)); });
    const last = new URL(calls.filter((c) => c.includes('/findings/search')).at(-1)!, 'http://x').searchParams;
    expect(last.get('q')).toBe('errors');
    expect(last.get('page')).toBe('1');
    expect(new URLSearchParams(window.location.search).get('page')).toBeNull();
  });

  it('renders facet counts from API severity_counts and omits the badges on legacy payloads', async () => {
    const host = await renderPage(searchMock([
      ['/api/v1/findings/search', {
        items: [hit('f1', 'scan-9', 'critical', 'py-eval')],
        total: 1, page: 1, page_size: 25, has_next: false,
        severity_counts: { critical: 77897, high: 12 },
      }],
    ]));
    expect(host.querySelector('.severity-pill')?.textContent).toContain('77897'); // whole-result count, not the page's rows

    await act(async () => { root.unmount(); });
    document.body.replaceChildren();

    const legacy = await renderPage(searchMock([
      ['/api/v1/findings/search', {
        items: [hit('f1', 'scan-9', 'critical', 'py-eval')],
        total: 1, page: 1, page_size: 25, has_next: false,
      }],
    ]));
    expect(legacy.querySelector('.severity-pill')?.textContent).toBe('critical'); // no wrong page-local counts
  });

  it('opens the quick-look drawer from an explicit titled button, not a disguised table row', async () => {
    const host = await renderPage(searchMock([
      ['/api/v1/findings/search', {
        items: [hit('f1', 'scan-9', 'critical', 'py-eval')],
        total: 1, page: 1, page_size: 25, has_next: false,
      }],
    ]));
    const row = host.querySelector('tbody tr') as HTMLTableRowElement;
    expect(row.tabIndex).toBe(-1);
    expect(row.getAttribute('aria-label')).toBeNull();
    const quickLook = row.querySelector<HTMLButtonElement>('.search-quicklook')!;
    expect(quickLook.textContent).toContain('issue in app/run.py');
    expect(quickLook.getAttribute('aria-label')).toContain('app/run.py');
    await act(async () => { quickLook.click(); });
    expect(document.body.textContent).toContain('Diagnostic message'); // drawer is portaled to the body
  });

  it('keeps the completed result page visible and labels it while a refinement is pending', async () => {
    vi.useFakeTimers();
    let resolveRefinement!: (response: Response) => void;
    const fetchMock = vi.fn((input: string) => {
      const url = new URL(String(input), 'http://x');
      if (url.pathname === '/api/v1/findings/search' && url.searchParams.get('q') === 'critical') {
        return new Promise<Response>((resolve) => { resolveRefinement = resolve; });
      }
      if (url.pathname === '/api/v1/findings/search') {
        return Promise.resolve(json({ items: [hit('old', 'scan-9', 'high', 'py-eval')], total: 1, page: 1, page_size: 25, has_next: false }));
      }
      return Promise.resolve(json({ items: [], total: 0, page: 1, page_size: 25, has_next: false }));
    });
    const host = await renderPage(fetchMock);
    expect(host.textContent).toContain('py-eval issue in app/run.py');
    const input = host.querySelector<HTMLInputElement>('input[type="search"]')!;
    const nativeSetter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      nativeSetter.call(input, 'critical');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { vi.advanceTimersByTime(250); await Promise.resolve(); });
    expect(host.textContent).toContain('py-eval issue in app/run.py');
    expect(host.textContent).toContain('Refreshing results…');
    expect(host.querySelector('.search-main')!.getAttribute('aria-busy')).toBe('true');
    await act(async () => {
      resolveRefinement(json({ items: [{ ...hit('new', 'scan-8', 'critical', 'critical-rule'), message: 'critical-rule verified in app/run.py' }], total: 1, page: 1, page_size: 25, has_next: false }));
      await Promise.resolve(); await Promise.resolve();
    });
    expect(host.textContent).toContain('critical-rule verified in app/run.py');
    expect(host.textContent).not.toContain('py-eval issue in app/run.py');
    expect(host.textContent).not.toContain('Refreshing results…');
  });

  it('opens mobile filters as a focus-owned modal dialog and closes with Escape', async () => {
    const host = await renderPage(searchMock([]));
    const trigger = [...host.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.textContent?.includes('Filters'))!;
    trigger.focus();
    await act(async () => { trigger.click(); await Promise.resolve(); });
    const dialog = host.querySelector<HTMLDialogElement>('dialog.filter-drawer')!;
    expect(dialog.open).toBe(true);
    expect(dialog.getAttribute('aria-labelledby')).toBe('search-filter-drawer-title');
    expect(document.activeElement?.textContent).toBe('Close');
    await act(async () => { dialog.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })); await Promise.resolve(); });
    expect(host.querySelector('dialog.filter-drawer')).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it('keeps the final visible results column pinned', async () => {
    const host = await renderPage(searchMock([]));
    const toggles = [...host.querySelectorAll<HTMLInputElement>('.search-column-toggle input[type="checkbox"]')];
    expect(toggles).toHaveLength(4);
    for (const input of toggles.slice(0, 3)) await act(async () => { input.click(); });
    const checked = toggles.filter((input) => input.checked);
    expect(checked).toHaveLength(1);
    expect(checked[0]!.disabled).toBe(true);
    expect(host.textContent).toContain('At least one column stays visible.');
  });

});
