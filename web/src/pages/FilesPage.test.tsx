import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { Notice } from '../lib/notice';
import { buttonVariants } from '../components/ui/button';
import { FilesPage } from './FilesPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

/** Queued responses for lazy child loads (`/tree?path=…`); each expansion shifts one, defaulting to an empty folder. */
const childResponses = new Map<string, Array<Response | Promise<Response>>>();
function enqueueChild(path: string, body: unknown, status = 200) {
  const queue = childResponses.get(path) ?? [];
  queue.push(json(body, status));
  childResponses.set(path, queue);
}

const fetchMock = vi.fn((input: string) => {
  if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json({ id: 'ws-1', name: 'Example', root_path: 'C:\\code\\example' }));
  const child = input.match(/\/tree\?path=([^&]+)$/);
  if (child) { const queued = childResponses.get(decodeURIComponent(child[1]!))?.shift(); return Promise.resolve(queued ?? json({ items: [] })); }
  if (input.endsWith('/tree')) return Promise.resolve(json({ items: [
    { path: 'src', name: 'src', type: 'directory', included: true },
    { path: 'docs', name: 'docs', type: 'directory', included: true },
  ] }));
  if (input.endsWith('/rules')) return Promise.resolve(json({ items: [] }));
  if (input.endsWith('/path-overrides')) return Promise.resolve(json({ items: [] }));
  return Promise.resolve(json({ items: [] }));
});

async function render() {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<FilesPage id="ws-1" notify={(_notice: Notice) => {}} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

function visiblePaths(host: HTMLElement) {
  return [...host.querySelectorAll<HTMLInputElement>('[aria-label^="Include "]')].map((input) => input.getAttribute('aria-label'));
}

function toggle(host: HTMLElement, label: string) {
  return host.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);
}

async function type(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => {
    setter.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

/** Flushes the fetch → json → setState microtask chain behind a lazy child load. */
async function flush() {
  for (let i = 0; i < 6; i += 1) await Promise.resolve();
}

let scrollIntoViewMock: ReturnType<typeof vi.fn>;

beforeEach(() => {
  childResponses.clear();
  vi.useFakeTimers();
  scrollIntoViewMock = vi.fn();
  // jsdom has no scrollIntoView; the tree uses it when keyboard focus crosses
  // the virtualized window boundary. The mock makes that handoff observable.
  Object.defineProperty(window.Element.prototype, 'scrollIntoView', { configurable: true, writable: true, value: scrollIntoViewMock });
});

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  window.history.replaceState(null, '', '/'); // language-filter tests push ?lang= URLs around
  Reflect.deleteProperty(window.Element.prototype, 'scrollIntoView');
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('FilesPage tree search', () => {
  it('debounces tree filtering so typing stays responsive and clearing applies immediately', async () => {
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']);

    await type(search, 'src');
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']); // debounce window keeps the full tree

    await act(async () => { vi.advanceTimersByTime(200); });
    expect(visiblePaths(host)).toEqual(['Include src']);

    await type(search, '');
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']); // clearing flushes without the delay
  });

  it('searches loaded children recursively, auto-expands ancestors, and restores collapse when cleared', async () => {
    enqueueChild('src', { items: [{ path: 'src/main.py', name: 'main.py', type: 'file', included: true }] });
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    await act(async () => { toggle(host, 'Collapse src')!.click(); }); // children stay cached while the folder sits collapsed
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']);

    await type(search, 'main.py');
    await act(async () => { vi.advanceTimersByTime(200); });
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/main.py']); // nested match found, ancestor auto-expanded
    expect(toggle(host, 'Collapse src')).not.toBeNull();
    expect(host.textContent).toContain('1 matching path');
    expect(host.textContent).toContain('Searching loaded folders');

    await type(search, '');
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']); // manual (collapsed) state restored
    expect(toggle(host, 'Expand src')).not.toBeNull();
    expect(toggle(host, 'Collapse src')).toBeNull();
  });

  it('highlights the matching substring inside node names', async () => {
    enqueueChild('src', { items: [{ path: 'src/main.py', name: 'main.py', type: 'file', included: true }] });
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    await type(search, 'ain');
    await act(async () => { vi.advanceTimersByTime(200); });
    const marks = [...host.querySelectorAll('.tree-name mark')];
    expect(marks).toHaveLength(1);
    expect(marks[0]!.textContent).toBe('ain');
    expect(marks[0]!.closest('.tree-name')?.textContent).toBe('main.pyPython'); // name plus its resolved language badge
  });

  it('echoes the path tail around a hit that lives outside the row name', async () => {
    enqueueChild('src', { items: [{ path: 'src/workflow/engine.py', name: 'engine.py', type: 'file', included: true }] });
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    await type(search, 'workflow');
    await act(async () => { vi.advanceTimersByTime(200); });
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/workflow/engine.py']);
    expect(host.querySelectorAll('.tree-name mark')).toHaveLength(0); // the name itself has no hit to mark
    const hint = host.querySelector('small[title="src/workflow/engine.py"]')!;
    expect(hint.textContent).toBe('src/workflow/engine.py'); // short path: shown whole, match marked inside
    expect(hint.querySelector('mark')!.textContent).toBe('workflow');
  });

  it('marks failed child loads inline and retries them', async () => {
    enqueueChild('src', { error: { code: 'TREE_READ_FAILED', message: 'Folder could not be read.' } }, 500);
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(host.textContent).toContain('Could not load');
    const retry = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Retry');
    expect(retry).toBeInstanceOf(HTMLElement);

    enqueueChild('src', { items: [{ path: 'src/main.py', name: 'main.py', type: 'file', included: true }] });
    await act(async () => { retry!.click(); await flush(); });
    expect(host.textContent).not.toContain('Could not load');
    expect(visiblePaths(host)).toContain('Include src/main.py');
  });

  it('shows a spinner on the toggle while a folder load is pending', async () => {
    childResponses.set('src', [new Promise<Response>(() => {})]);
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(host.querySelector('.tree-toggle .spinner')).not.toBeNull();
  });

  it('focuses the search box with "/" and clears it with Escape', async () => {
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    expect(document.activeElement).not.toBe(search);

    await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: '/', bubbles: true, cancelable: true })); });
    expect(document.activeElement).toBe(search);

    await type(search, 'src');
    await act(async () => { vi.advanceTimersByTime(200); });
    expect(visiblePaths(host)).toEqual(['Include src']);

    await act(async () => { search.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true })); });
    expect(search.value).toBe('');
    expect(visiblePaths(host)).toEqual(['Include src', 'Include docs']); // cleared immediately, no debounce wait
    expect(document.activeElement).not.toBe(search); // blurred
  });
});

describe('FilesPage bulk selection', () => {
  function bulkButton(host: HTMLElement, label: string) {
    return [...host.querySelectorAll<HTMLButtonElement>('.tree-bulkbar-actions button')].find((button) => button.textContent === label)!;
  }

  function checkedCount(host: HTMLElement) {
    return [...host.querySelectorAll<HTMLInputElement>('.tree-row input[type="checkbox"]')].filter((input) => input.checked).length;
  }

  it('selects, excludes, and inverts every shown path in one click', async () => {
    const host = await render();
    expect(host.querySelector('.tree-bulkbar-count')!.textContent).toContain('2 of 2 shown included');
    expect(checkedCount(host)).toBe(2); // both top-level dirs start included

    await act(async () => { bulkButton(host, 'Exclude all').click(); await flush(); });
    expect(checkedCount(host)).toBe(0);
    expect(host.querySelector('.tree-bulkbar-count')!.textContent).toContain('0 of 2 shown included');

    await act(async () => { bulkButton(host, 'Select all').click(); await flush(); });
    expect(checkedCount(host)).toBe(2);

    await act(async () => { bulkButton(host, 'Invert').click(); await flush(); });
    expect(checkedCount(host)).toBe(0);
  });

  it('a folder checkbox cascades to its loaded children and clears the partial flag once uniform', async () => {
    enqueueChild('src', [
      { path: 'src/a.py', name: 'a.py', type: 'file', included: true },
      { path: 'src/b.py', name: 'b.py', type: 'file', included: true },
    ]);
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    const boxes = [...host.querySelectorAll<HTMLInputElement>('[aria-label^="Include "]')];
    expect(boxes).toHaveLength(4);

    // Exclude one child: the src folder must read as partial.
    await act(async () => { boxes.find((box) => box.getAttribute('aria-label') === 'Include src/a.py')!.click(); await flush(); });
    const srcBox = host.querySelector<HTMLInputElement>('[aria-label="Include src"]')!;
    expect(srcBox.checked).toBe(true); // longest-prefix still includes src itself
    expect(srcBox.indeterminate).toBe(true);

    // Excluding the folder itself is a decision: uniform, no longer partial.
    await act(async () => { srcBox.click(); await flush(); });
    expect(host.querySelector<HTMLInputElement>('[aria-label="Include src"]')!.indeterminate).toBe(false);
    expect(checkedCount(host)).toBe(1); // only docs stays checked
  });
});

describe('FilesPage save', () => {
  async function renderWithNotify() {
    const seen: Notice[] = [];
    vi.stubGlobal('fetch', fetchMock);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<FilesPage id="ws-1" notify={(notice) => { seen.push(notice); }} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    return { host, seen };
  }

  function saveButton(host: HTMLElement) {
    return [...host.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.textContent?.includes('Save selection'))!;
  }

  function putBodies() {
    const calls = fetchMock.mock.calls as unknown as Array<[string, RequestInit?]>;
    return calls
      .filter(([, init]) => init?.method === 'PUT')
      .map(([input, init]) => ({ url: String(input), body: JSON.parse(String(init?.body)) }));
  }

  it('sends the {rules} envelope the backend requires and reports success', async () => {
    fetchMock.mockClear();
    const { host, seen } = await renderWithNotify();
    expect(saveButton(host).disabled).toBe(true); // nothing changed yet — Save stays disabled
    await act(async () => { [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Add path pattern'))!.click(); await flush(); });
    expect(saveButton(host).disabled).toBe(true); // an empty draft is explained, not silently dropped
    expect(host.textContent).toContain('Enter a path pattern or remove this row');
    await act(async () => { host.querySelector<HTMLButtonElement>('[aria-label="Remove path pattern"]')!.click(); await flush(); });
    expect(saveButton(host).disabled).toBe(false); // the edit cycle still marks the working copy dirty
    await act(async () => { saveButton(host).click(); await flush(); await flush(); });
    const puts = putBodies();
    expect(puts).toHaveLength(2);
    expect(puts[0]!.url).toContain('/rules');
    expect(puts[0]!.body).toEqual({ rules: [] }); // bare arrays used to earn a 400 INVALID_JSON here
    expect(puts[1]!.url).toContain('/path-overrides');
    expect(puts[1]!.body).toEqual({ overrides: [] });
    expect(seen.at(-1)).toMatchObject({ kind: 'info' });
    expect(saveButton(host).disabled).toBe(true); // success clears the dirty flag
  });

  it('saves checkbox overrides once an unfinished empty-pattern row is removed', async () => {
    fetchMock.mockClear();
    const { host } = await renderWithNotify();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    await act(async () => { host.querySelector<HTMLInputElement>('[aria-label="Include src"]')!.click(); await flush(); });
    await act(async () => { [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Add path pattern'))!.click(); await flush(); });
    expect(saveButton(host).disabled).toBe(true);
    await act(async () => { host.querySelector<HTMLButtonElement>('[aria-label="Remove path pattern"]')!.click(); await flush(); });
    await act(async () => { saveButton(host).click(); await flush(); await flush(); });
    const puts = putBodies();
    expect(puts[0]!.body).toEqual({ rules: [] });
    expect(puts[1]!.body).toEqual({ overrides: [{ relative_path: 'src', mode: 'exclude' }] });
  });
});

describe('FilesPage tree helpers', () => {
  it('shows the workspace root path once, with the full path reachable, and a loaded-path count', async () => {
    enqueueChild('src', [{ path: 'src/main.py', name: 'main.py', type: 'file', included: true }]);
    const host = await render();
    // The path is rendered once, by PathCopy, which also carries the full path
    // in a title and the copy button. It used to be printed twice — once raw in
    // a bordered box that read as an editable field, once by PathCopy.
    const roots = host.querySelectorAll('.workspace-root');
    expect(roots).toHaveLength(1);
    const code = roots[0].querySelector('code');
    expect(code).not.toBeNull();
    // The truncated tail is shown; the full absolute path stays in the title.
    expect(code!.getAttribute('title')).toBeTruthy();
    expect(host.querySelector('.path-copy-button')).not.toBeNull();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(host.textContent).toContain('3 paths loaded'); // 2 top-level + 1 fetched child
    expect(host.textContent).toContain('Collapse all');
  });

  it('collapses every open folder without dropping the loaded children', async () => {
    enqueueChild('src', [
      { path: 'src/a.py', name: 'a.py', type: 'file', included: true },
      { path: 'src/sub', name: 'sub', type: 'directory', included: true },
    ]);
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(visiblePaths(host)).toContain('Include src/a.py');

    await act(async () => { [...host.querySelectorAll('button')].find((b) => b.textContent === 'Collapse all')!.click(); });
    expect(visiblePaths(host)).not.toContain('Include src/a.py'); // folded

    // Re-expanding serves from cache: no second fetch for the same folder.
    const callsBefore = fetchMock.mock.calls.filter(([input]) => String(input) === '/api/v1/workspaces/ws-1/tree?path=src').length;
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(visiblePaths(host)).toContain('Include src/a.py');
    const callsAfter = fetchMock.mock.calls.filter(([input]) => String(input) === '/api/v1/workspaces/ws-1/tree?path=src').length;
    expect(callsAfter).toBe(callsBefore);
  });
});

describe('FilesPage language filter', () => {
  const py = { path: 'src/main.py', name: 'main.py', type: 'file', included: true };
  const tsx = { path: 'src/app.tsx', name: 'app.tsx', type: 'file', included: true };

  function chips(host: HTMLElement) {
    return [...host.querySelectorAll<HTMLButtonElement>('.chip-rail .chip')].map((chip) => chip.textContent);
  }

  it('builds the rail from file extensions when the API omits language, with per-language counts', async () => {
    enqueueChild('src', { items: [py, tsx, { path: 'src/util.ts', name: 'util.ts', type: 'file', included: true }] });
    const host = await render();
    expect(chips(host)).toEqual(['All languages']); // nothing loaded yet, nothing offered
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(chips(host)).toEqual(['All languages', 'TypeScript2', 'Python1']); // count-sorted
  });

  it('filters by a resolved language and rewrites the URL so a reload keeps it', async () => {
    enqueueChild('src', { items: [py, tsx] });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    await act(async () => { [...host.querySelectorAll<HTMLButtonElement>('.chip-rail .chip')].find((chip) => chip.textContent === 'Python1')!.click(); await flush(); });
    expect(window.location.search).toBe('?lang=python');
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/main.py']); // app.tsx pruned, docs fanned out and emptied away

    await act(async () => { [...host.querySelectorAll('button')].find((b) => b.textContent === 'Clear filter')!.click(); await flush(); });
    expect(window.location.search).toBe(''); // cleared state owns the URL too — a reload cannot re-apply it
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/main.py', 'Include src/app.tsx', 'Include docs']);
  });

  it('lands a ?lang= deep link on a filtered tree instead of "No matching paths"', async () => {
    window.history.pushState({}, '', '/workspaces/ws-1/files?lang=typescript');
    enqueueChild('src', { items: [py, tsx] });
    const host = await render();
    await act(async () => { await flush(); }); // one-level fan-out loads both top folders
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/app.tsx']); // empty docs pruned, main.py pruned
  });

  it('re-applies the filter when the URL changes under a mounted page (Back/Forward)', async () => {
    enqueueChild('src', { items: [py, tsx] });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    // App re-renders the mounted page on popstate; the filter must follow the URL.
    window.history.pushState({}, '', '/workspaces/ws-1/files?lang=typescript');
    await act(async () => { root.render(<FilesPage id="ws-1" notify={(_notice: Notice) => {}} />); });
    await act(async () => { await flush(); });
    expect(visiblePaths(host)).toEqual(['Include src', 'Include src/app.tsx']);
  });

  it('mounts wide folders without per-row enter animations', async () => {
    enqueueChild('src', { items: Array.from({ length: 30 }, (_, i) => ({ path: `src/f${i}.py`, name: `f${i}.py`, type: 'file', included: true })) });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    const rows = [...host.querySelectorAll<HTMLElement>('li.tree-item')];
    expect(rows).toHaveLength(32);
    expect(rows.every((row) => row.style.animationDelay === '')).toBe(true);
  });

  it('labels the summary count as saved path choices, distinct from the bulk bar’s shown-included count', async () => {
    enqueueChild('src', { items: [py] });
    const host = await render();
    expect(host.querySelector('.tree-summary-bar')!.textContent).toContain('0 saved path choices');
    await act(async () => { toggle(host, 'Include docs')!.click(); await flush(); }); // exclude docs
    await act(async () => { toggle(host, 'Include docs')!.click(); await flush(); }); // back to include — one include override
    expect(host.querySelector('.tree-summary-bar')!.textContent).toContain('1 saved path choice');
  });
});


describe('FilesPage treeview accessibility', () => {
  function item(host: HTMLElement, name: string) {
    return [...host.querySelectorAll<HTMLElement>('[role="treeitem"]')].find((row) => row.getAttribute('aria-label') === name)!;
  }

  it('uses tree roles, roving tabindex, and arrow-key expansion/movement', async () => {
    enqueueChild('src', { items: [{ path: 'src/main.py', name: 'main.py', type: 'file', included: true }] });
    const host = await render();
    expect(host.querySelector('ul[role="tree"]')).not.toBeNull();
    const src = item(host, 'src');
    expect(src.getAttribute('aria-level')).toBe('1');
    expect(src.getAttribute('aria-expanded')).toBe('false');
    expect(src.getAttribute('aria-checked')).toBe('true');
    expect(src.tabIndex).toBe(0);
    expect(item(host, 'docs').tabIndex).toBe(-1);
    await act(async () => { src.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true, cancelable: true })); await flush(); });
    expect(item(host, 'src').getAttribute('aria-expanded')).toBe('true');
    await act(async () => { item(host, 'src').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true })); });
    expect(document.activeElement).toBe(item(host, 'main.py'));
    expect(item(host, 'src').tabIndex).toBe(-1);
    expect(item(host, 'main.py').tabIndex).toBe(0);
    await act(async () => { item(host, 'main.py').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true, cancelable: true })); });
    expect(document.activeElement).toBe(item(host, 'src'));
    await act(async () => { item(host, 'src').dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true, cancelable: true })); });
    expect(item(host, 'src').getAttribute('aria-expanded')).toBe('false');
    expect(host.querySelectorAll('[role="group"]')).toHaveLength(0);
  });

  it('windows large expanded trees while preserving level, position, and group semantics', async () => {
    enqueueChild('src', { items: Array.from({ length: 150 }, (_, i) => ({ path: `src/file-${String(i).padStart(4, '0')}.py`, name: `file-${String(i).padStart(4, '0')}.py`, type: 'file', included: true })) });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    expect(host.textContent).toContain('152 paths loaded'); // src + docs + 150 fetched files
    const rendered = [...host.querySelectorAll<HTMLElement>('[role="treeitem"]')];
    expect(rendered.length).toBeGreaterThan(10);
    expect(rendered.length).toBeLessThan(60); // bounded window, not all 151 visible rows

    const src = item(host, 'src');
    expect(src.getAttribute('aria-posinset')).toBe('1');
    expect(src.getAttribute('aria-setsize')).toBe('2');
    const firstFile = item(host, 'file-0000.py');
    expect(firstFile.getAttribute('aria-level')).toBe('2');
    expect(firstFile.getAttribute('aria-posinset')).toBe('1');
    expect(firstFile.getAttribute('aria-setsize')).toBe('150');
    expect(firstFile.closest('ul[role="group"]')).not.toBeNull();
    expect(src.contains(firstFile)).toBe(true); // group hierarchy survives windowing
  });

  it('moves arrow-key focus across the rendered window boundary', async () => {
    enqueueChild('src', { items: Array.from({ length: 120 }, (_, i) => ({ path: `src/file-${String(i).padStart(4, '0')}.py`, name: `file-${String(i).padStart(4, '0')}.py`, type: 'file', included: true })) });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    const rendered = [...host.querySelectorAll<HTMLElement>('[role="treeitem"]')];
    expect(rendered.length).toBeLessThan(60);
    const last = rendered.at(-1)!;
    const match = /^file-(\d{4})\.py$/.exec(last.getAttribute('aria-label') ?? '');
    expect(match).not.toBeNull();
    const nextName = `file-${String(Number(match![1]) + 1).padStart(4, '0')}.py`;
    expect(host.querySelector(`[aria-label="${nextName}"]`)).toBeNull(); // outside the initial window

    scrollIntoViewMock.mockClear();
    await act(async () => { last.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true, cancelable: true })); });
    const next = item(host, nextName);
    expect(document.activeElement).toBe(next);
    expect(next.tabIndex).toBe(0);
    expect(last.tabIndex).toBe(-1);
    expect(scrollIntoViewMock).toHaveBeenCalled();
    expect(host.querySelectorAll('[role="treeitem"]')).toHaveLength(rendered.length + 1); // one pinned row, not another full page

    await act(async () => { next.dispatchEvent(new KeyboardEvent('keydown', { key: 'End', bubbles: true, cancelable: true })); });
    const end = item(host, 'docs'); // docs is the last depth-first row, after src's files
    expect(document.activeElement).toBe(end);
    expect(end.tabIndex).toBe(0);
    await act(async () => { end.dispatchEvent(new KeyboardEvent('keydown', { key: 'Home', bubbles: true, cancelable: true })); });
    expect(document.activeElement).toBe(item(host, 'src'));
  });

  it('keeps a large search result set bounded to the rendered window', async () => {
    enqueueChild('src', { items: Array.from({ length: 150 }, (_, i) => ({ path: `src/file-${String(i).padStart(4, '0')}.py`, name: `file-${String(i).padStart(4, '0')}.py`, type: 'file', included: true })) });
    const host = await render();
    await act(async () => { toggle(host, 'Expand src')!.click(); await flush(); });
    const search = host.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    await type(search, 'file-');
    await act(async () => { vi.advanceTimersByTime(200); });
    expect(host.textContent).toContain('150 matching paths');
    expect(item(host, 'file-0000.py')).toBeInstanceOf(HTMLElement);
    expect(host.querySelectorAll('[role="treeitem"]').length).toBeLessThan(60);
  });

  it('activates inclusion from the focused treeitem without tabbing through every checkbox', async () => {
    const host = await render();
    expect(host.querySelectorAll('[role="treeitem"][tabindex="0"]')).toHaveLength(1);
    expect(host.querySelectorAll('.tree-row input[type="checkbox"][tabindex="-1"]')).toHaveLength(2);
    const src = item(host, 'src');
    await act(async () => { src.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', bubbles: true, cancelable: true })); await flush(); });
    expect(item(host, 'src').getAttribute('aria-checked')).toBe('false');
    expect(host.querySelector<HTMLInputElement>('[aria-label="Include src"]')!.checked).toBe(false);
  });
});

describe('FilesPage rule validation', () => {
  it('explains malformed glob syntax and keeps it from being saved', async () => {
    fetchMock.mockClear();
    const host = await render();
    await act(async () => { [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Add path pattern'))!.click(); await flush(); });
    const pattern = host.querySelector<HTMLInputElement>('input[aria-label="Path pattern"]')!;
    await type(pattern, 'src/[broken');
    expect(host.textContent).toContain('Close the character class with ]');
    expect(pattern.getAttribute('aria-invalid')).toBe('true');
    const save = [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Save selection'))!;
    expect(save.disabled).toBe(true);
    expect(host.textContent).toContain('1 invalid pattern');
  });

  it('flags duplicate patterns instead of sending the same decision twice', async () => {
    const host = await render();
    const add = () => [...host.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Add path pattern'))!;
    await act(async () => { add().click(); await flush(); });
    await act(async () => { add().click(); await flush(); });
    const inputs = [...host.querySelectorAll<HTMLInputElement>('input[aria-label="Path pattern"]')];
    await type(inputs[0]!, '**/generated/**');
    await type(inputs[1]!, '**/generated/**');
    expect(host.textContent).toContain('This pattern is already listed');
    expect(inputs[1]!.getAttribute('aria-invalid')).toBe('true');
    expect(host.textContent).toContain('2 invalid patterns');
  });
});

describe('FilesPage empty states and excluded labels', () => {
  async function localRender(workspaceBody: unknown, treeBody: unknown) {
    const localFetch = vi.fn((input: string) => {
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json(workspaceBody));
      const child = input.match(/\/tree\?path=([^&]+)$/);
      if (child) return Promise.resolve(json({ items: [] }));
      if (input.endsWith('/tree')) return Promise.resolve(json(treeBody));
      if (input.endsWith('/rules')) return Promise.resolve(json({ items: [] }));
      if (input.endsWith('/path-overrides')) return Promise.resolve(json({ items: [] }));
      return Promise.resolve(json({ items: [] }));
    });
    vi.stubGlobal('fetch', localFetch);
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<FilesPage id="ws-1" notify={(_notice: Notice) => {}} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });
    return host;
  }

  it('shows the undiscovered-tree dead end when the workspace has never been scanned', async () => {
    const host = await localRender({ id: 'ws-1', name: 'Fresh', root_path: 'C:\\code\\fresh' }, { items: [] });
    expect(host.textContent).toContain('No files discovered yet');
    expect(host.textContent).toContain('Run a scan to populate the file tree.');
    expect(host.textContent).not.toContain('Try a shorter search');
  });

  it('separates the scan-empty dead end from filtered search copy', async () => {
    const scanned = { id: 'ws-1', name: 'Scanned', root_path: 'C:\\code\\scanned', last_scan_at: '2026-09-01T00:00:00Z' };
    const scannedEmpty = await localRender(scanned, { items: [] });
    expect(scannedEmpty.textContent).toContain('No files discovered yet');
    expect(scannedEmpty.textContent).toContain('The last scan selected no files — check the workspace path and exclusion rules.');
    expect(scannedEmpty.textContent).not.toContain('Try a shorter search');

    await act(async () => { root.unmount(); });
    document.body.replaceChildren();

    const filtered = await localRender({ id: 'ws-1', name: 'Fresh', root_path: 'C:\\code\\fresh' }, { items: [
      { path: 'src', name: 'src', type: 'directory', included: true },
    ] });
    const search = filtered.querySelector<HTMLInputElement>('[placeholder="src or package.json"]')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      setter.call(search, 'zzz-no-match');
      search.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => { vi.advanceTimersByTime(200); });
    expect(filtered.textContent).toContain('No matching paths');
    expect(filtered.textContent).toContain('Try a shorter search');
  });

  it('labels excluded reasons in plain words instead of raw enum values', async () => {
    const host = await localRender({ id: 'ws-1', name: 'Example', root_path: 'C:\\code\\example' }, { items: [
      { path: 'vendor', name: 'vendor', type: 'directory', included: false, excluded_reason: 'excluded_user' },
      { path: 'node_modules', name: 'node_modules', type: 'directory', included: false, excluded_reason: 'excluded_default' },
      { path: 'schema.gen.go', name: 'schema.gen.go', type: 'file', included: false, excluded_reason: 'generated_content' },
      { path: 'odd', name: 'odd', type: 'directory', included: false, excluded_reason: 'outside_root' },
    ] });
    const excluded = [...host.querySelectorAll('.tree-excluded')].map((el) => el.textContent);
    expect(excluded).toContain('Excluded: your rules');
    expect(excluded).toContain('Excluded: default rules');
    expect(excluded).toContain('Excluded: generated file');
    expect(excluded).toContain('Excluded: outside root'); // unmapped reasons humanize instead of showing raw underscores
  });
});

describe('FilesPage reset and dirty state', () => {
  function actionButton(host: HTMLElement, label: string) {
    return [...host.querySelectorAll<HTMLButtonElement>('.files-toolbar button')].find((button) => button.textContent?.includes(label))!;
  }

  function unsaved(host: HTMLElement) {
    return [...host.querySelectorAll('.files-toolbar [role="status"]')].some((span) => span.textContent === 'Unsaved changes');
  }

  it('Reset re-fetches the saved overrides and Save stays disabled until the working copy changes', async () => {
    const seen: Notice[] = [];
    const saved = [{ relative_path: 'docs', mode: 'exclude' }];
    const localFetch = vi.fn((input: string) => {
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json({ id: 'ws-1', name: 'Example', root_path: 'C:\\code\\example' }));
      const child = input.match(/\/tree\?path=([^&]+)$/);
      if (child) return Promise.resolve(json({ items: [] }));
      if (input.endsWith('/tree')) return Promise.resolve(json({ items: [
        { path: 'src', name: 'src', type: 'directory', included: true },
        { path: 'docs', name: 'docs', type: 'directory', included: true },
      ] }));
      if (input.endsWith('/rules')) return Promise.resolve(json({ rules: [] }));
      if (input.endsWith('/path-overrides')) return Promise.resolve(json({ items: saved }));
      return Promise.resolve(json({ items: [] }));
    });
    vi.stubGlobal('fetch', localFetch);
    const calls = (suffix: string) => (localFetch.mock.calls as unknown as Array<[string]>).filter(([input]) => input.endsWith(suffix)).length;
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<FilesPage id="ws-1" notify={(notice) => { seen.push(notice); }} />); });
    await act(async () => { await Promise.resolve(); await Promise.resolve(); });

    const docs = () => host.querySelector<HTMLInputElement>('[aria-label="Include docs"]')!;
    expect(docs().checked).toBe(false); // the saved exclude is live on load
    expect(actionButton(host, 'Save selection').disabled).toBe(true); // clean working copy
    expect(unsaved(host)).toBe(false);

    await act(async () => { docs().click(); await flush(); }); // a user edit marks the selection dirty
    expect(docs().checked).toBe(true);
    expect(actionButton(host, 'Save selection').disabled).toBe(false);
    expect(unsaved(host)).toBe(true);

    const getsBefore = calls('/path-overrides');
    await act(async () => { actionButton(host, 'Reset').click(); await flush(); await flush(); });
    expect(docs().checked).toBe(false); // saved state restored, not wiped to empty
    expect(actionButton(host, 'Save selection').disabled).toBe(true); // Reset clears the dirty flag too
    expect(unsaved(host)).toBe(false);
    expect(calls('/path-overrides')).toBe(getsBefore + 1); // Reset re-fetched rather than clearing
    expect(seen.at(-1)).toMatchObject({ kind: 'info' });
  });
});

describe('FilesPage broken workspace', () => {
  it('fails once, surfaces a single error, and keeps Save/Reset unactionable', async () => {
    const seen: Notice[] = [];
    const urls: string[] = [];
    vi.stubGlobal('fetch', vi.fn((input: string) => {
      urls.push(String(input));
      if (input.endsWith('/workspaces/ws-1')) return Promise.resolve(json({ error: { code: 'NOT_FOUND', message: 'No such workspace.' } }, 404));
      return Promise.resolve(json({ items: [] }));
    }));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<FilesPage id="ws-1" notify={(notice) => { seen.push(notice); }} />); });
    await act(async () => { for (let i = 0; i < 6; i += 1) await Promise.resolve(); });
    expect(urls.filter((url) => url.includes('/rules') || url.includes('/path-overrides'))).toEqual([]); // gated behind the workspace probe
    expect(urls.filter((url) => url.endsWith('/workspaces/ws-1'))).toHaveLength(1);
    expect(host.querySelectorAll('[role="alert"]')).toHaveLength(1); // one error surface, no duplicate
    expect(seen).toEqual([]); // no redundant toast
    const buttons = [...host.querySelectorAll<HTMLButtonElement>('button')];
    expect(buttons.find((button) => button.textContent?.includes('Save selection'))!.disabled).toBe(true);
    expect(buttons.find((button) => button.textContent?.includes('Reset'))!.disabled).toBe(true);
  });
});

describe('disabled button treatment', () => {
  it('a disabled primary sheds its accent fill rather than fading it', () => {
    // jsdom loads no CSS, so computed styles cannot prove this. The class
    // contract can: the FILLED variants must declare that they drop the fill,
    // go neutral, and opt back into full opacity. Without `disabled:opacity-100`
    // the base class's `disabled:opacity-50` would halve a saturated accent,
    // which yields a LAVENDER button that still reads as filled and clickable —
    // how a disabled "Save selection" came to look like the most important
    // control on the files page, beside a healthy "Reset" that read as secondary.
    const filled = buttonVariants({ variant: 'default' });
    expect(filled).toContain('disabled:bg-[var(--color-surface)]');
    expect(filled).toContain('disabled:text-[var(--color-ink-faint)]');
    expect(filled).toContain('disabled:opacity-100');
    expect(buttonVariants({ variant: 'destructive' })).toContain('disabled:opacity-100');
    // The ghost variant is untouched: halving a transparent button's opacity
    // correctly greys its text, which is what "off" should look like.
    expect(buttonVariants({ variant: 'ghost' })).not.toContain('disabled:bg-');
  });
});
