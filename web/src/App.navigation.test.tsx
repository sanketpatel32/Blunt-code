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

const emptyStats = {
  workspaces: 0,
  scanned_workspaces: 0,
  partial_assessments: 0,
  last_assessment_at: '',
  scans: { total: 0, completed: 0, running: 0 },
  findings: { severity: { critical: 0, high: 0, medium: 0, low: 0, info: 0 }, total: 0 },
  suppressions: 0,
  scans_by_day: Array.from({ length: 7 }, (_, i) => ({ date: `2026-01-${String(i + 1).padStart(2, '0')}`, total: 0, completed: 0 })),
  generated_at: '2026-01-07T12:00:00Z',
};

async function renderApp(fetchMock?: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock ?? vi.fn((input: string) => {
    if (input === '/api/v1/stats') return Promise.resolve(json(emptyStats));
    // Live scans stream over fetch: hold the connection open inertly.
    if (input.endsWith('/events')) return Promise.resolve(new Response(new ReadableStream({ start() {} }), { status: 200, headers: { 'Content-Type': 'text/event-stream' } }));
    return Promise.resolve(json({ items: [] }));
  }));
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<App />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

describe('navigation resilience', () => {
  beforeEach(() => { window.history.replaceState({}, '', '/'); });
  afterEach(async () => { await act(async () => { root?.unmount(); }); document.body.replaceChildren(); vi.unstubAllGlobals(); });

  it('renders the 404 page for an unknown path instead of Home', async () => {
    window.history.replaceState({}, '', '/definitely/not/a/page');
    const host = await renderApp();
    expect(host.textContent).toContain('Page not found');
    expect(host.textContent).toContain('Nothing here');
    expect(host.textContent).not.toContain('Recent projects');
    const home = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Open project');
    expect(home).toBeInstanceOf(HTMLElement);
    await act(async () => { home!.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(window.location.pathname).toBe('/');
    expect(host.textContent).toContain('Choose folder');
  });

  it('keeps global destinations in the header', async () => {
    const host = await renderApp();
    const labels = [...host.querySelectorAll('.studio-apps a')].map(link => link.textContent);
    expect(labels).toEqual(expect.arrayContaining(['Tools', 'CLI Docs']));
    // Rule drafts are hidden until scans execute them (lib/features.ts): no dead nav entry.
    for (const removed of ['Rules', 'Home', 'Workspaces', 'Search']) expect(labels).not.toContain(removed);
    expect(labels).toEqual(expect.arrayContaining(['Settings', 'About']));
    const about = [...host.querySelectorAll<HTMLAnchorElement>('.studio-link')].find((a) => a.textContent === 'About')!;
    await act(async () => { about.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(window.location.pathname).toBe('/about');
    expect(document.title).toBe('About · Blunt Code'); // per-page tab title, no ids
    expect(host.textContent).toContain('No telemetry');
    const main = host.querySelector('main#main-content');
    expect(document.activeElement).toBe(main); // SPA navigation moves keyboard/AT users into the destination
    expect(main?.getAttribute('aria-label')).toBe('About');
  });

  it('omits project navigation without a workspace', async () => {
    const host = await renderApp();
    expect(host.querySelector('.studio-tabs')).toBeNull();
    // And the second nav bar is gone from the page body entirely.
    expect(host.querySelector('.workspace-context')).toBeNull();
  });

  it.each(['.brand', '.studio-apps .studio-link[href="/tools"]'])('preserves modified clicks on %s', async (selector) => {
    window.history.replaceState({}, '', '/about');
    const host = await renderApp();
    const link = host.querySelector<HTMLAnchorElement>(selector)!;
    for (const modifier of ['ctrlKey', 'metaKey', 'shiftKey', 'altKey']) {
      let intercepted = true;
      // Observe after React's delegated handler, then suppress jsdom's native
      // navigation (it cannot open a new browser tab).
      const observe = (event: MouseEvent) => { intercepted = event.defaultPrevented; event.preventDefault(); };
      document.addEventListener('click', observe, { once: true });
      await act(async () => { link.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true, [modifier]: true })); });
      expect(intercepted).toBe(false);
      expect(window.location.pathname).toBe('/about');
    }
    await act(async () => { link.click(); });
    expect(window.location.pathname).toBe(link.getAttribute('href'));
  });

  it('exposes a skip link to main content as the first link in the app', async () => {
    const host = await renderApp();
    const skip = host.querySelector<HTMLAnchorElement>('a.skip-link');
    expect(skip?.getAttribute('href')).toBe('#main-content');
    expect(skip?.textContent).toBe('Skip to main content');
    expect(host.querySelector('a')).toBe(skip);
    expect(host.querySelector('main#main-content')).not.toBeNull();
  });

  it('adds the chosen folder from the project view and opens it without a second dialog', async () => {
    const folder = { id: 'ws-layer', name: 'layer-backend', root_path: 'C:/dev/layer-backend' };
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.endsWith('/system/select-folder')) return Promise.resolve(json({ path: folder.root_path }));
      if (input.endsWith('/workspaces') && init?.method === 'POST') return Promise.resolve(json(folder));
      if (input.endsWith('/ws-layer')) return Promise.resolve(json(folder));
      if (input.endsWith('/stats')) return Promise.resolve(json(emptyStats));
      return Promise.resolve(json({ items: [] }));
    });
    const host = await renderApp(fetchMock);
    const trigger = host.querySelector<HTMLButtonElement>('.studio-bar .project-switch')!;
    await act(async () => { trigger.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })); });
    await act(async () => document.querySelector<HTMLElement>('.project-add')!.click());
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/workspaces', expect.objectContaining({
      method: 'POST', body: JSON.stringify({ root_path: folder.root_path }),
    }));
    expect(window.location.pathname).toBe('/workspaces/ws-layer');
    expect(trigger.textContent).toContain('layer-backend');
    expect(host.querySelector('#add-workspace-path')).toBeNull();
  });

  it('reads the open project once and starts one local check directly from the project view', async () => {
    window.history.replaceState({}, '', '/workspaces/demo');
    const project = {id:'demo', name:'Notes', root_path:'C:/dev/notes'};
    const fetchMock = vi.fn(async (path:string, init?:RequestInit) => {
      if (path === '/api/v1/workspaces/demo') return json(project);
      if (init?.method === 'POST') return new Promise<Response>(() => {});
      return json({items:[]});
    });
    const host = await renderApp(fetchMock);
    expect(fetchMock.mock.calls.filter(([url]) => url === '/api/v1/workspaces/demo')).toHaveLength(1);
    expect(host.querySelectorAll('button[title="Check project"]')).toHaveLength(1);
    const check = host.querySelector<HTMLButtonElement>('button[title="Check project"]')!;
    expect(check.disabled).toBe(false);
    await act(async () => { check.click(); check.click(); });
    const posts = fetchMock.mock.calls.filter(([,init]) => init?.method === 'POST');
    expect(posts).toHaveLength(1);
    expect(posts[0][0]).toBe('/api/v1/workspaces/demo/scans');
    expect(JSON.parse(String(posts[0][1]?.body))).toEqual({profile:'local'});
    expect(check.disabled).toBe(true);
  });

  it('blocks local checks if the open folder has gone away', async () => {
    window.history.replaceState({}, '', '/workspaces/demo');
    const host = await renderApp(vi.fn(async (path:string) => json(path.endsWith('/demo')
      ? {id:'demo', name:'Missing', root_missing:true, root_problem:'missing'} : {items:[]})));
    expect(host.querySelector<HTMLButtonElement>('button[title="Check project"]')?.disabled).toBe(true);
  });

  it('keeps the current folder above the global links when visiting tools', async () => {
    window.history.replaceState({}, '', '/workspaces/layer');
    const project = { id: 'layer', name: 'layer-backend', root_path: 'C:/dev/layer', pr_repository: 'github.com/team/layer' };
    const host = await renderApp(vi.fn((path: string) => {
      if (path === '/api/v1/workspaces/layer') return Promise.resolve(json(project));
      return Promise.resolve(json({ items: [] }));
    }));
    const header = host.querySelector('.studio-header')!;
    const labels = () => [...header.querySelectorAll('.studio-tabs a')].map(el => el.textContent);
    expect(labels()).toEqual(['Overview', 'Pull requests', 'Files & paths', 'Scan history', 'Pentest & Security', 'Project actions']);
    await act(async () => header.querySelector<HTMLAnchorElement>('a[href="/tools"]')!.click());
    expect(header.querySelector('.studio-tabs')).not.toBeNull();
    expect(host.querySelector('.project-switch strong')?.textContent).toBe('layer-backend');
    expect(header.querySelector('a[aria-current="page"]')?.textContent).toBe('Tools');
    expect(header.querySelectorAll('[aria-current="page"]')).toHaveLength(1);
    await act(async () => header.querySelector<HTMLAnchorElement>('a[href="/workspaces/layer"]')!.click());
    expect(window.location.pathname).toBe('/workspaces/layer');
  });

  it('keeps project commands scoped to the current folder when navigating by keyboard', async () => {
    window.history.replaceState({}, '', '/workspaces/demo');
    const host = await renderApp(vi.fn(async (path: string) => json(path.endsWith('/demo')
      ? { id: 'demo', name: 'Notes' } : { items: [] })));
    await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true })); });
    expect(host.querySelector('#command-option-current-pulls')).toBeNull();
    expect(host.querySelector('#command-option-current-actions')).not.toBeNull();
    const history = host.querySelector<HTMLElement>('#command-option-current-history')!;
    await act(async () => history.click());
    expect(window.location.pathname).toBe('/workspaces/demo/scans');
    expect(host.querySelector('.command-palette')).toBeNull();
  });

  it('appends lazily loaded workspace entries behind the static commands when the palette opens', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input === '/api/v1/stats') return Promise.resolve(json(emptyStats));
      if (String(input).split('?')[0] === '/api/v1/workspaces') {
        return Promise.resolve(json({ workspaces: [
          { id: 'ws-alpha', name: 'Alpha', root_path: 'C:\\code\\alpha' },
          { id: 'ws-beta', name: 'Beta', root_path: 'C:\\code\\beta' },
        ] }));
      }
      return Promise.resolve(json({ items: [] }));
    });
    const host = await renderApp(fetchMock);
    expect(host.querySelector('.command-palette')).toBeNull(); // closed until Ctrl+K

    await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); }); // let the lazy workspace load settle
    const options = [...host.querySelectorAll('[role="option"] .palette-label')].map((option) => option.textContent);
    // Static commands stay first; the two workspace entries follow them.
    expect(options[0]).toBe('Tools');
    for (const label of ['Alpha', 'Beta']) {
      expect(options).toContain(label);
      expect(options.indexOf(label)).toBeGreaterThan(options.indexOf('Tools'));
    }
  });
});

describe('browser history and hostile URLs', () => {
  beforeEach(() => { window.history.replaceState({}, '', '/'); });
  afterEach(async () => { await act(async () => { root?.unmount(); }); document.body.replaceChildren(); vi.unstubAllGlobals(); });

  /** Models the browser's Back/Forward buttons: the URL is already the target
   *  entry and popstate tells the app to re-parse it. */
  async function popTo(path: string, host: HTMLElement) {
    window.history.replaceState({}, '', path);
    await act(async () => { window.dispatchEvent(new PopStateEvent('popstate')); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    return host;
  }

  it('follows back and forward navigation (popstate) without remounting the app', async () => {
    const host = await renderApp();
    const aboutItem = host.querySelector<HTMLAnchorElement>('.studio-header a[href="/about"]')!;
    expect(aboutItem).toBeInstanceOf(HTMLElement);
    await act(async () => { aboutItem.click(); await Promise.resolve(); await Promise.resolve(); });
    expect(window.location.pathname).toBe('/about');
    expect(host.textContent).toContain('No telemetry');

    await popTo('/', host); // Back: home again
    expect(window.location.pathname).toBe('/');
    expect(host.textContent).toContain('Choose folder');
    expect(host.textContent).not.toContain('No telemetry');

    await popTo('/about', host); // Forward: About again
    expect(window.location.pathname).toBe('/about');
    expect(host.textContent).toContain('No telemetry');
  });

  it('shows the error panel for an unknown scan id and never executes the id as markup', async () => {
    window.history.replaceState({}, '', '/scans/zzz%3Cscript%3Ealert(1)%3C%2Fscript%3E');
    const fetchMock = vi.fn(() => Promise.resolve(json({}, 404)));
    const host = await renderApp(fetchMock);
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.querySelector('[role="alert"].error-panel')).not.toBeNull();
    expect(host.textContent).toContain('Could not load this view');
    expect(host.querySelectorAll('script, img').length).toBe(0); // the hostile id stayed inert data
  });

  it('renders hostile URL parameters as inert input values, never markup', async () => {
    window.history.replaceState({}, '', '/search?q=%3Cimg%20src%3Dx%20onerror%3Dalert(1)%3E');
    const host = await renderApp();
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    expect(host.querySelectorAll('img[onerror], script').length).toBe(0);
    expect(window.location.search).toBe('');
    expect(host.querySelector('#search-results')).toBeNull();
  });
});
