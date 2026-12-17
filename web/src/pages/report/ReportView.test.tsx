import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ReportView } from './ReportView';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

const scan = {
  id: 'scan-1',
  workspace_id: 'ws-1',
  state: 'completed',
  started_at: '2026-08-12T00:00:00Z',
  finished_at: '2026-08-12T00:00:02Z',
  total_findings: 3,
  critical_count: 0,
  high_count: 2,
  medium_count: 1,
  low_count: 0,
  info_count: 0,
  analyzer_runs: [{ analyzer_id: 'ruff', status: 'succeeded' }],
};
const finding = { id: 'finding-1', analyzer_id: 'ruff', severity: 'high', category: 'correctness', title: 'Example finding', message: 'Undefined name', relative_path: 'src/main.py', start_line: 4 };

const previewBody = {
  path: 'src/main.py',
  lines: [
    { number: 3, text: 'import os' },
    { number: 4, text: 'x = undefined_name' },
    { number: 5, text: 'print(x)' },
  ],
  highlight_start_line: 4,
  highlight_end_line: 4,
};

function findingsPage() {
  return { items: [finding], total: 1, limit: 100, offset: 0, has_more: false, page: 1, page_size: 100, has_next: false };
}

const fetchMock = vi.fn((input: string, _init?: RequestInit) => {
  if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, comparison: { new_count: 1, fixed_count: 0, persistent_count: 0 }, warnings: [], severity_counts: { critical: 0, high: 2, medium: 1, low: 0, info: 0 }, status_counts: { new: 3, persistent: 0, suppressed: 0 }, facets: { category: { correctness: 1 }, analyzer: { ruff: 1 } }, suppressions: [] }));
  if (input.includes('/preview')) return Promise.resolve(json(previewBody));
  if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json(findingsPage()));
  return Promise.resolve(json({ items: [] }));
});

/** Only list requests — the preview endpoint also matches a loose /findings substring,
 *  and the status-chip totals are one-row count probes (page_size=1), not list loads. */
function findingUrls() {
  return fetchMock.mock.calls.map(([input]) => String(input)).filter((url) => url.includes('/findings?') && !/[?&]page_size=1(&|$)/.test(url));
}

async function render() {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<ReportView scanId="scan-1" />); });
  await settle();
  return host;
}

/** Types into a React-controlled input the way a real user does (native value setter). */
async function type(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => {
    setter.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

async function click(element: Element) {
  await act(async () => { (element as HTMLButtonElement).click(); });
}

async function press(target: Element, key: string) {
  await act(async () => { target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })); });
}

async function advance(ms: number) {
  await act(async () => { await vi.advanceTimersByTimeAsync(ms); });
}

/** Drains enough microtask turns for a fetch -> json -> setState chain under fake timers; two turns can be one short. */
async function settle() {
  for (let i = 0; i < 8; i += 1) await act(async () => { await Promise.resolve(); });
}

/** One chip button inside a labelled toolbar group, matched by its own text. */
function chipIn(host: HTMLElement, groupLabel: string, text: string) {
  const group = host.querySelector(`fieldset[aria-label="${groupLabel}"]`)!;
  return [...group.querySelectorAll<HTMLButtonElement>('.chip')].find((button) => button.textContent!.startsWith(text))!;
}

function rows(host: HTMLElement) {
  return [...host.querySelectorAll<HTMLTableRowElement>('tbody tr[data-index]')];
}

/** Opens a finding row's overflow menu the way a keyboard user does (Enter on its
 *  trigger). Radix portals the items to document.body, so lookups leave the host. */
async function openRowMenu(host: HTMLElement, index: number) {
  const trigger = rows(host)[index].querySelector<HTMLButtonElement>('button[aria-label^="Actions for"]')!;
  await press(trigger, 'Enter');
  return [...document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
}

/** Opens a row menu and returns the one item whose label matches. */
async function rowMenuItem(host: HTMLElement, index: number, label: string) {
  const items = await openRowMenu(host, index);
  return items.find((item) => item.textContent === label)!;
}

/** The foot carries two status spans ("Showing N of M" plus "End of list" when done) — the last one is the terminal state. */
function footStatus(host: HTMLElement) {
  return [...host.querySelectorAll('.load-more-status')].at(-1)!.textContent;
}

beforeEach(() => {
  vi.useFakeTimers();
  fetchMock.mockClear();
  window.history.replaceState(null, '', window.location.pathname);
  window.localStorage.clear();
});

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  vi.useRealTimers();
});

describe('ReportView toolbar filters', () => {
  it('debounces the search box so typing does not refetch on every keystroke', async () => {
    const host = await render();
    const search = host.querySelector<HTMLInputElement>('[placeholder="Search message, rule, or file"]')!;
    expect(findingUrls()).toHaveLength(1);

    await type(search, 'ev');
    await advance(30);
    await type(search, 'eval');
    expect(findingUrls()).toHaveLength(1); // typing never triggers an extra request

    await advance(300);
    expect(findingUrls()).toHaveLength(2);
    expect(findingUrls()[1]).toContain('q=eval');
    expect(window.location.search).toContain('q=eval'); // shareable links carry the search
  });

  it('severity chips are multi-select and send the comma list the server accepts', async () => {
    const host = await render();
    const high = chipIn(host, 'Severity', 'High');
    const medium = chipIn(host, 'Severity', 'Medium');
    expect(high.querySelector('.chip-count')!.textContent).toBe('2'); // chips double as the legend
    expect(high.getAttribute('aria-pressed')).toBe('false');

    await click(high);
    expect(findingUrls().at(-1)).toContain('severity=high');
    expect(high.getAttribute('aria-pressed')).toBe('true');

    await click(medium);
    expect(findingUrls().at(-1)).toContain('severity=high%2Cmedium'); // comma list, one request

    await click(high);
    expect(findingUrls().at(-1)).toContain('severity=medium');
    expect(findingUrls().at(-1)).not.toContain('medium,'); // unselecting keeps the rest
  });

  it('disables zero-count severities and keeps an active chip selectable', async () => {
    const host = await render();
    expect(chipIn(host, 'Severity', 'Critical').disabled).toBe(true);
    expect(chipIn(host, 'Severity', 'High').disabled).toBe(false);
  });

  it('status chips are single-select and clicking the active chip clears it', async () => {
    const host = await render();
    await click(chipIn(host, 'Status', 'New'));
    expect(findingUrls().at(-1)).toContain('status=new');

    await click(chipIn(host, 'Status', 'Still present'));
    expect(findingUrls().at(-1)).toContain('status=persistent');
    expect(findingUrls().at(-1)).not.toContain('persistent,'); // single-select, not a list

    await click(chipIn(host, 'Status', 'Still present'));
    expect(findingUrls().at(-1)).not.toContain('status='); // clicking the active chip clears it
  });

  it('status chips carry per-status counts from the report payload and read as labels, not raw statuses', async () => {
    const rows = [
      { ...finding, id: 'finding-new-1', status: 'new' },
      { ...finding, id: 'finding-new-2', status: 'new' },
      { ...finding, id: 'finding-persistent', status: 'persistent' },
      { ...finding, id: 'finding-suppressed', status: 'suppressed' },
    ];
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: rows }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: rows, total: rows.length, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(chipIn(host, 'Status', 'New').querySelector('.chip-count')!.textContent).toBe('2');
      expect(chipIn(host, 'Status', 'Still present').querySelector('.chip-count')!.textContent).toBe('1'); // "persistent" value, human label
      expect(chipIn(host, 'Status', 'Suppressed').querySelector('.chip-count')!.textContent).toBe('1');
    });
  });

  it('status chips prefer the server status_counts, which include suppressed findings the report payload omits', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ ...findingsPage(), status_counts: { new: 7, persistent: 3, suppressed: 4 } }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(chipIn(host, 'Status', 'New').querySelector('.chip-count')!.textContent).toBe('7');
      expect(chipIn(host, 'Status', 'Still present').querySelector('.chip-count')!.textContent).toBe('3');
      expect(chipIn(host, 'Status', 'Suppressed').querySelector('.chip-count')!.textContent).toBe('4');
    });
  });

  it('gives a failed tool with no findings no "0" chip; a clean tool keeps its 0', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan: { ...scan, analyzer_runs: [{ analyzer_id: 'ruff', status: 'succeeded' }, { analyzer_id: 'biome', status: 'failed', message: 'not installed' }, { analyzer_id: 'gitleaks-secrets', status: 'succeeded' }] }, warnings: [], findings: [finding] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [finding], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      const labels = [...host.querySelectorAll('fieldset[aria-label="Tool"] .chip')].map((chip) => chip.textContent);
      expect(labels).toEqual(['Ruff1', 'Gitleaks0']);
    });
  });

  it('tool chips carry per-tool finding counts and toggle the analyzer filter', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan: { ...scan, analyzer_runs: [{ analyzer_id: 'ruff', status: 'succeeded', duration_ms: 1500 }, { analyzer_id: 'biome', status: 'succeeded', duration_ms: 40 }] }, warnings: [], findings: [finding, { ...finding, id: 'finding-2', analyzer_id: 'biome' }, { ...finding, id: 'finding-3', analyzer_id: 'biome' }] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [finding, { ...finding, id: 'finding-2', analyzer_id: 'biome' }, { ...finding, id: 'finding-3', analyzer_id: 'biome' }], total: 3, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      const ruff = chipIn(host, 'Tool', 'Ruff');
      expect(ruff.querySelector('.chip-count')!.textContent).toBe('1'); // count from the report payload
      expect(ruff.getAttribute('title')).toContain('1.5s'); // run duration rides along as hover context
      expect(chipIn(host, 'Tool', 'Biome').querySelector('.chip-count')!.textContent).toBe('2');

      await click(ruff);
      expect(findingUrls().at(-1)).toContain('analyzer=ruff');

      await click(ruff);
      expect(findingUrls().at(-1)).not.toContain('analyzer='); // clicking the active chip clears it
    });
  });

  it('the Type rail lists only categories present, busiest first, and filters by category', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding, { ...finding, id: 'f2', category: 'security' }, { ...finding, id: 'f3' }] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [finding], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      const rail = host.querySelector('fieldset[aria-label="Type"]')!;
      const chips = [...rail.querySelectorAll<HTMLButtonElement>('.chip')];
      expect(chips.map((chip) => chip.querySelector('.chip-count')!.textContent)).toEqual(['2', '1']); // correctness first
      expect(chips[0].textContent).toContain('Correctness'); // finding categories get human labels, not raw ids
      expect(chips[1].textContent).toContain('Security');

      await click(chips[0]);
      expect(findingUrls().at(-1)).toContain('category=correctness');
      expect(host.querySelector('.filter-chips')?.textContent).toContain('Correctness');
    });
  });

  it('Clear resets every filter at once instead of waiting out the debounce', async () => {
    const host = await render();
    await type(host.querySelector<HTMLInputElement>('[placeholder="Search message, rule, or file"]')!, 'eval');
    await advance(300);
    await click(chipIn(host, 'Severity', 'High'));
    expect(findingUrls().at(-1)).toContain('severity=high');

    await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Clear')!);
    expect(findingUrls().at(-1)).not.toContain('q=');
    expect(findingUrls().at(-1)).not.toContain('severity=');
    expect(host.querySelector('.filter-chips')).toBeNull();
  });

  it('shows filters from the closed popover and leaves visible toolbar controls out of the summary', async () => {
    const host = await render();
    await type(host.querySelector<HTMLInputElement>('[placeholder="Search message, rule, or file"]')!, 'eval');
    await click(chipIn(host, 'Severity', 'High'));
    await click(chipIn(host, 'Tool', 'Ruff'));
    await click(chipIn(host, 'Status', 'New'));
    await settle();
    const applied = host.querySelector('.filter-chips')!;
    expect(applied.querySelectorAll('li')).toHaveLength(2);
    expect(applied.textContent).toContain('New');
    expect(applied.textContent).toContain('Ruff');
    expect(findingUrls().at(-1)).toContain('severity=high');
    expect(findingUrls().at(-1)).toContain('analyzer=ruff');
    expect(findingUrls().at(-1)).toContain('status=new');
  });

  it('keeps rendering chips for path/rule params from old shared URLs even though no inputs exist for them', async () => {
    window.history.replaceState(null, '', `${window.location.pathname}?path=src%2Fmain.py&rule=F821`);
    const host = await render();
    expect(host.textContent).toContain('file: src/main.py');
    expect(host.textContent).toContain('rule: F821');

    await click(host.querySelector<HTMLButtonElement>('[aria-label="Remove file filter"]')!);
    expect(findingUrls().at(-1)).not.toContain('path=');
    expect(host.textContent).toContain('rule: F821'); // the untouched filter survives
  });

  it('toggles row density and remembers the choice', async () => {
    const host = await render();
    expect(host.querySelector('.finding-list')!.className).not.toContain('finding-dense');

    await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Compact')!);
    expect(host.querySelector('.finding-list')!.className).toContain('finding-dense');
    expect(window.localStorage.getItem('bluntcode.findingsDensity')).toBe('compact');
    expect(host.querySelector('.density-toggle')?.getAttribute('aria-pressed')).toBe('true');
  });
});

describe('ReportView sorting', () => {
  function sortButton(host: HTMLElement, label: string) {
    return [...host.querySelectorAll<HTMLButtonElement>('.findings-table thead .th-sort')].find((button) => button.textContent!.startsWith(label))!;
  }

  function headerCell(host: HTMLElement, label: string) {
    return [...host.querySelectorAll('.findings-table thead th')].find((th) => th.textContent!.startsWith(label))!;
  }

  it('defaults to severity descending so critical findings load on top', async () => {
    const host = await render();
    expect(findingUrls()[0]).toContain('sort=severity');
    expect(findingUrls()[0]).toContain('order=desc'); // the old build shipped asc — critical landed last
    expect(headerCell(host, 'Severity').getAttribute('aria-sort')).toBe('descending');
  });

  it('keeps the Finding column non-sortable while the others expose sort buttons', async () => {
    const host = await render();
    const headers = [...host.querySelectorAll('.findings-table thead th')];
    expect(headers.map((th) => th.querySelector('button.th-sort') !== null)).toEqual([true, false, true, true, true]);
    expect(headers.slice(0, 5).map((th) => th.textContent!.replace(/[^A-Za-z]/g, ''))).toEqual(['Severitysorteddescending', 'Finding', 'File', 'Tool', 'Status']);
  });

  it('toggles severity between descending and ascending, updating aria-sort and the request', async () => {
    const host = await render();
    await click(sortButton(host, 'Severity'));
    expect(findingUrls().at(-1)).toContain('order=asc');
    expect(headerCell(host, 'Severity').getAttribute('aria-sort')).toBe('ascending');
    expect(sortButton(host, 'Severity').textContent).toContain('▲');

    await click(sortButton(host, 'Severity'));
    expect(findingUrls().at(-1)).toContain('order=desc');
    expect(headerCell(host, 'Severity').getAttribute('aria-sort')).toBe('descending');
  });

  it('switching columns applies that column default and clears the previous sort', async () => {
    const host = await render();
    await click(sortButton(host, 'File'));
    expect(findingUrls().at(-1)).toContain('sort=path');
    expect(findingUrls().at(-1)).toContain('order=asc');
    expect(headerCell(host, 'File').getAttribute('aria-sort')).toBe('ascending');
    expect(headerCell(host, 'Severity').getAttribute('aria-sort')).toBe('none');

    await click(sortButton(host, 'Severity')); // back from another column: descending default again
    expect(findingUrls().at(-1)).toContain('order=desc');
  });

  it('gives resize separators the widened hit-target class and keeps arrow-key resizing functional', async () => {
    const host = await render();
    const handle = host.querySelector<HTMLElement>('[aria-label="Resize severity column"]')!;
    expect(handle.className).toBe('column-resize-handle');

    await press(handle, 'ArrowRight');
    expect((headerCell(host, 'Severity') as HTMLElement).style.width).toBe('176px');
    expect(handle.getAttribute('aria-valuenow')).toBe('176');
  });
});

describe('ReportView virtualized window pagination', () => {
  const TOTAL = 250;

  /** Page-mode mock: answers whichever page/page_size the URL asks for, mirroring the server envelope. */
  function pageMock(body: (host: HTMLElement) => Promise<void>, overrides?: { has_next?: boolean; has_more?: boolean }) {
    return fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], facets: { category: { correctness: TOTAL }, analyzer: { ruff: TOTAL } }, suppressions: [] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) {
        const url = new URL(input, 'http://localhost');
        const page = Number(url.searchParams.get('page') ?? '1');
        const pageSize = Number(url.searchParams.get('page_size') ?? '100');
        const start = (page - 1) * pageSize;
        const items = Array.from({ length: Math.min(pageSize, Math.max(0, TOTAL - start)) }, (_, index) => ({ ...finding, id: `finding-${start + index}` }));
        const hasNext = overrides?.has_next ?? start + pageSize < TOTAL;
        return Promise.resolve(json({ items, total: TOTAL, limit: pageSize, offset: start, has_more: overrides?.has_more ?? hasNext, page, page_size: pageSize, has_next: hasNext }));
      }
      return Promise.resolve(json({ items: [] }));
    }, async () => { await body(await render()); });
  }

  function loadedStatus(host: HTMLElement) {
    return host.querySelector('.load-more-status')!.textContent;
  }

  async function scrollToRow(host: HTMLElement, index: number) {
    const scroller = host.querySelector<HTMLElement>('.findings-table')!;
    await act(async () => {
      scroller.scrollTop = index * 68;
      scroller.dispatchEvent(new Event('scroll', { bubbles: true }));
    });
    await settle();
  }

  it('fetches page one up front, renders only a bounded viewport window, and loads later pages on scroll', async () => {
    await pageMock(async (host) => {
      expect(findingUrls()[0]).toContain('page=1');
      expect(findingUrls()[0]).toContain('page_size=100');
      expect(loadedStatus(host)).toBe('Loaded 100 of 250');
      expect(rows(host).length).toBeGreaterThan(0);
      expect(rows(host).length).toBeLessThan(40); // the point of virtualization: 100 cached rows do not become 100 DOM rows

      await scrollToRow(host, 105);
      expect(findingUrls().at(-1)).toContain('page=2');
      expect(loadedStatus(host)).toBe('Loaded 200 of 250');
      expect(rows(host).length).toBeLessThan(60);
      expect(new Set(rows(host).map((row) => row.getAttribute('data-index'))).size).toBe(rows(host).length); // no duplicate positions

      await scrollToRow(host, 245);
      expect(findingUrls().at(-1)).toContain('page=3');
      expect(loadedStatus(host)).toBe('Loaded 250 of 250');
      expect(footStatus(host)).toBe('End of list');
      expect([...host.querySelectorAll('button')].some((button) => button.textContent === 'Show more')).toBe(false);
    });
  }, 45000);

  it('uses the exact server total as the virtual row count even when legacy pagination flags disagree', async () => {
    await pageMock(async (host) => {
      expect(host.querySelectorAll('.findings-table tbody tr[data-index]').length).toBeGreaterThan(0);
      expect(loadedStatus(host)).toBe('Loaded 100 of 250');
    }, { has_next: false, has_more: true });
  });

  it('a filter change resets the sparse row cache and restarts on window one', async () => {
    await pageMock(async (host) => {
      await scrollToRow(host, 105);
      expect(loadedStatus(host)).toBe('Loaded 200 of 250');

      await click(chipIn(host, 'Severity', 'High'));
      expect(findingUrls().at(-1)).toContain('severity=high');
      expect(findingUrls().at(-1)).toContain('page=1');
      await settle();
      expect(loadedStatus(host)).toBe('Loaded 100 of 250');
    });
  });

  it('searching after scrolling restarts on window one instead of hiding matches in stale rows', async () => {
    await pageMock(async (host) => {
      await scrollToRow(host, 105);
      expect(loadedStatus(host)).toBe('Loaded 200 of 250');

      await type(host.querySelector<HTMLInputElement>('[placeholder="Search message, rule, or file"]')!, 'eval');
      await advance(300);
      expect(findingUrls().at(-1)).toContain('q=eval');
      expect(findingUrls().at(-1)).toContain('page=1');
      await settle();
      expect(loadedStatus(host)).toBe('Loaded 100 of 250');
    });
  }, 20000);

  it('the rows-per-fetch selector offers API-legal windows and restarts on window one', async () => {
    await pageMock(async (host) => {
      const sizeButtons = [...host.querySelectorAll<HTMLButtonElement>('.load-more .page-size button')];
      expect(sizeButtons.map((button) => button.textContent)).toEqual(['25', '50', '100', '200']);
      expect(sizeButtons.find((button) => button.getAttribute('aria-pressed') === 'true')!.textContent).toBe('100');
      expect(window.location.search).not.toContain('page_size='); // the default stays out of shareable URLs

      await scrollToRow(host, 105);
      await click(sizeButtons.find((button) => button.textContent === '50')!);
      const last = findingUrls().at(-1)!;
      expect(last).toContain('page_size=50');
      expect(last).toContain('page=1');
      expect(window.location.search).toContain('page_size=50'); // shareable links reproduce the fetch window
    });
  });
});

describe('ReportView split pane', () => {
  function twoFindings(body: (host: HTMLElement) => Promise<void>) {
    return fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding, { ...finding, id: 'finding-2', title: 'Second finding', start_line: 9 }] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [finding, { ...finding, id: 'finding-2', title: 'Second finding', start_line: 9 }], total: 2, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => { await body(await render()); });
  }

  it('clicking a row docks the source pane with the finding code beside the list', async () => {
    await twoFindings(async (host) => {
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('closed');
      await click(rows(host)[0]);
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('open');
      const previewCalls = fetchMock.mock.calls.map(([input]) => String(input)).filter((url) => url.includes('/preview'));
      expect(previewCalls.at(-1)).toContain('/scans/scan-1/findings/finding-1/preview');
      await settle();
      const pane = host.querySelector('.source-pane')!;
      expect(pane.textContent).toContain('src/main.py:4');
      expect(pane.querySelectorAll('pre.code-preview code').length).toBe(3);
      expect(pane.querySelectorAll('pre.code-preview code.highlight').length).toBe(1); // only the flagged line
      expect(pane.textContent).toContain('Undefined name');
      expect(rows(host)[0].className).toContain('active'); // the list marks the row the pane shows
    });
  });

  it('prev/next walk the selection along the list and disable at the ends', async () => {
    await twoFindings(async (host) => {
      await click(rows(host)[0]);
      await settle();
      const pane = host.querySelector('.source-pane')!;
      const prev = pane.querySelector<HTMLButtonElement>('[aria-label="Previous finding"]')!;
      const next = pane.querySelector<HTMLButtonElement>('[aria-label="Next finding"]')!;
      expect(prev.disabled).toBe(true);
      expect(next.disabled).toBe(false);

      await click(next);
      await settle();
      expect(rows(host)[1].className).toContain('active');
      expect(host.querySelector('.source-pane')!.textContent).toContain('src/main.py:9');
      expect(host.querySelector('.source-pane')!.querySelector<HTMLButtonElement>('[aria-label="Next finding"]')!.disabled).toBe(true);

      await click(host.querySelector('.source-pane')!.querySelector<HTMLButtonElement>('[aria-label="Previous finding"]')!);
      await settle();
      expect(rows(host)[0].className).toContain('active');
    });
  });

  it('synthesizes the rule-docs link and a readable heading when the title just echoes the rule id', async () => {
    const sonar = { ...finding, id: 'finding-sonar', analyzer_id: 'sonarqube', rule_id: 'typescript:S3776', title: 'typescript:S3776', message: 'Cognitive Complexity of functions should not be too high. Refactor.' };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [sonar] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [sonar], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(rows(host)[0]);
      await settle();
      const pane = host.querySelector('.source-pane')!;
      const docs = pane.querySelector<HTMLAnchorElement>('a[title="Opens the rule\'s documentation"]')!;
      expect(docs.textContent).toBe('Rule docs');
      expect(docs.getAttribute('href')).toBe('https://rules.sonarsource.com/typescript/RSPEC-3776/');
      expect(pane.querySelector('h2.source-title')!.textContent).toBe('Cognitive Complexity of functions should not be too high'); // heading, not the rule id
      expect(pane.querySelector('.context-row code')!.textContent).toBe('typescript:S3776'); // the rule id moves to its chip
    });
  });

  it('shows prose remediation and the machine fix suggestion as two distinct blocks', async () => {
    const guided = {
      ...finding,
      id: 'finding-guided',
      analyzer_id: 'semgrep',
      rule_id: 'blunt-code.python.yaml-unsafe-load',
      remediation: 'Use yaml.safe_load() so only plain data objects are constructed.',
      documentation_url: 'https://pyyaml.org/wiki/PyYAMLDocumentation',
      metadata: { fix_suggestion: 'yaml.safe_load(data)', category: 'security' },
    };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [guided] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [guided], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(rows(host)[0]);
      await settle();
      const pane = host.querySelector('.source-pane')!;
      expect(pane.querySelector('.remediation')!.textContent).toBe('Use yaml.safe_load() so only plain data objects are constructed.');
      const suggestion = pane.querySelector('.fix-suggestion')!;
      expect(suggestion.textContent).toContain('Suggested replacement');
      expect(suggestion.querySelector('pre code')!.textContent).toBe('yaml.safe_load(data)');
      // Prose and replacement text stay in their own elements — the replacement
      // must not be mistaken for the guidance or vice versa.
      expect(pane.querySelector('.remediation')!.textContent).not.toContain('yaml.safe_load(data)');
      expect(pane.querySelector<HTMLAnchorElement>('a[title="Opens the rule\'s documentation"]')!.getAttribute('href')).toBe('https://pyyaml.org/wiki/PyYAMLDocumentation');
    });
  });

  it('omits the fix suggestion block for findings without one, including malformed metadata', async () => {
    const plain = { ...finding, id: 'finding-plain', remediation: 'Define the name before use.', metadata: { fix_suggestion: 42 } };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [plain] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [plain], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(rows(host)[0]);
      await settle();
      const pane = host.querySelector('.source-pane')!;
      expect(pane.querySelector('.remediation')!.textContent).toBe('Define the name before use.');
      expect(pane.querySelector('.fix-suggestion')).toBeNull();
    });
  });

  it('never renders a javascript: documentation_url as a link, falling back to the safe semgrep search link', async () => {
    const evil = { ...finding, id: 'finding-evil', analyzer_id: 'semgrep', rule_id: 'python/lang/correctness', documentation_url: 'javascript:alert(1)' };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [evil] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [evil], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(rows(host)[0]);
      await settle();
      const pane = host.querySelector('.source-pane')!;
      for (const anchor of pane.querySelectorAll('a')) {
        expect(anchor.getAttribute('href') ?? '').not.toMatch(/^javascript:/i);
      }
      expect(pane.querySelector<HTMLAnchorElement>('a[title="Opens the rule\'s documentation"]')!.getAttribute('href')).toBe('https://semgrep.dev/r?q=python%2Flang%2Fcorrectness');
    });
  });

  it('Escape closes the pane and the list returns to full width', async () => {
    await twoFindings(async (host) => {
      await click(rows(host)[0]);
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('open');
      await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })); });
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('closed');
      expect(host.querySelector('.source-pane')).toBeNull();
    });
  });

  it('rows expose explicit Open controls: ArrowDown moves focus, activation opens and focuses the pane', async () => {
    await twoFindings(async (host) => {
      const openers = () => [...host.querySelectorAll<HTMLButtonElement>('.findings-table tbody .finding-open')];
      expect(rows(host)[0].getAttribute('tabindex')).toBeNull();
      expect(rows(host)[0].getAttribute('role')).toBeNull();
      const first = openers()[0];
      first.focus();
      await press(first, 'ArrowDown');
      expect(document.activeElement).toBe(openers()[1]);

      await act(async () => { openers()[1].click(); });
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('open');
      expect(rows(host)[1].className).toContain('active');
      expect(document.activeElement).toBe(host.querySelector('.source-pane'));
    });
  });

  it('Escape inside an open dialog leaves the pane open; the next Escape closes it', async () => {
    await twoFindings(async (host) => {
      await click(rows(host)[0]);
      expect(host.querySelector('.source-pane')).not.toBeNull();
      const dialog = document.createElement('dialog');
      dialog.setAttribute('open', '');
      const inside = document.createElement('button');
      dialog.append(inside);
      document.body.append(dialog);
      try {
        await act(async () => { inside.focus(); });
        await press(inside, 'Escape'); // the dialog layer owns Escape
        expect(host.querySelector('.source-pane')).not.toBeNull();
      } finally {
        dialog.remove();
      }
      await act(async () => { window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' })); });
      expect(host.querySelector('.source-pane')).toBeNull();
    });
  });

  it('preview errors map to friendly copy instead of a raw error panel', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding] }));
      if (input.includes('/preview')) return Promise.resolve(json({ error: { code: 'SOURCE_FILE_NOT_FOUND', message: 'gone' } }, 404));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json(findingsPage()));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(rows(host)[0]);
      await settle();
      const note = host.querySelector('.source-pane-error')!;
      expect(note.textContent).toContain('Preview unavailable');
      expect(note.textContent).toContain('The file moved or was deleted after this scan ran');
    });
  });
});

describe('ReportView suppression actions', () => {
  const FINGERPRINT = 'f'.repeat(64);
  const fingerprinted = { ...finding, fingerprint: FINGERPRINT };
  const suppressedItem = { ...finding, id: 'finding-suppressed', fingerprint: FINGERPRINT, status: 'suppressed' };

  async function flush() {
    await act(async () => { await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
  }

  function callsFor(method: string) {
    return fetchMock.mock.calls.filter(([, init]) => init?.method === method);
  }

  it('suppresses from a row: opens the dialog, posts the fingerprint, and refreshes the findings', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [fingerprinted] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [fingerprinted], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ fingerprint: FINGERPRINT, created_at: '2026-08-24T00:00:00Z' }, 201));
    }, async () => {
      const host = await render();
      const suppressItem = await rowMenuItem(host, 0, 'Suppress…');
      expect(suppressItem.textContent).toBe('Suppress…');
      await click(suppressItem);
      expect(host.querySelector('dialog')!.textContent).toContain('Suppressing hides this finding, matched by its fingerprint, from this workspace’s counts, grade, reports, and CI gate — in this scan and all future ones.');

      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'False positive')!); // a reason is required
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Suppress finding')!);
      await flush();
      const posts = callsFor('POST');
      expect(posts).toHaveLength(1);
      expect(posts[0][0]).toBe('/api/v1/workspaces/ws-1/suppressions');
      expect(JSON.parse(String(posts[0][1]!.body))).toEqual({ fingerprint: FINGERPRINT, reason: 'False positive' });
      expect(host.querySelector('dialog')).toBeNull(); // closes on success
      expect(findingUrls()).toHaveLength(2); // the list refetches so the row status flips
    });
  });

  it('restores a suppressed finding via DELETE and refreshes the findings', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [suppressedItem] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [suppressedItem], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(new Response(null, { status: 204 }));
    }, async () => {
      const host = await render();
      expect(host.querySelector('.status-text.suppressed')!.textContent).toBe('suppressed');
      expect(host.querySelector('[aria-label="Suppress Example finding"]')).toBeNull(); // suppressed rows restore instead
      await click(await rowMenuItem(host, 0, 'Restore'));
      await flush();
      const deletes = callsFor('DELETE');
      expect(deletes).toHaveLength(1);
      expect(deletes[0][0]).toBe(`/api/v1/workspaces/ws-1/suppressions/${FINGERPRINT}`);
      expect(findingUrls()).toHaveLength(2);
    });
  });

  it('offers no suppress action when a finding carries no fingerprint', async () => {
    const host = await render();
    expect(host.querySelector('.suppress-finding')).toBeNull();
    expect(host.querySelector('.restore-finding')).toBeNull();
    const items = await openRowMenu(host, 0);
    expect(items.map((item) => item.textContent)).toEqual(['Copy details']); // copy survives; suppress/restore are fingerprint-gated
  });

  it('shows the recorded suppression reason inline on the suppressed row (IMP-14)', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], suppressions: [{ fingerprint: FINGERPRINT, reason: 'third-party generated code', created_at: '2026-08-24T00:00:00Z' }] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [suppressedItem], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      const reason = host.querySelector('.suppression-reason')!;
      expect(reason.textContent).toBe('third-party generated code');
      expect(reason.getAttribute('title')).toBe('Suppressed: third-party generated code');
    });
  });

  it('the suppress toast carries a View suppressions action when navigation is available', async () => {
    const notify = vi.fn();
    const go = vi.fn();
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [fingerprinted] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [fingerprinted], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ fingerprint: FINGERPRINT, created_at: '2026-09-15T00:00:00Z' }, 201));
    }, async () => {
      vi.stubGlobal('fetch', fetchMock);
      const host = document.createElement('div');
      document.body.append(host);
      root = createRoot(host);
      await act(async () => { root.render(<ReportView scanId="scan-1" notify={notify} go={go} />); });
      await settle();
      await click(await rowMenuItem(host, 0, 'Suppress…'));
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'False positive')!); // a reason is required
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Suppress finding')!);
      await settle();
      const notice = notify.mock.calls.at(-1)![0];
      expect(notice.kind).toBe('success');
      expect(notice.text).not.toContain('Suppressions section.');
      expect(notice.action.label).toBe('View suppressions');
      notice.action.onClick();
      expect(go).toHaveBeenCalledWith({ page: 'workspace', id: 'ws-1' });
    });
  });

  it('without navigation the suppress toast points at the workspace Suppressions section instead', async () => {
    const notify = vi.fn();
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [fingerprinted] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [fingerprinted], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ fingerprint: FINGERPRINT, created_at: '2026-09-15T00:00:00Z' }, 201));
    }, async () => {
      vi.stubGlobal('fetch', fetchMock);
      const host = document.createElement('div');
      document.body.append(host);
      root = createRoot(host);
      await act(async () => { root.render(<ReportView scanId="scan-1" notify={notify} />); });
      await settle();
      await click(await rowMenuItem(host, 0, 'Suppress…'));
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'False positive')!); // a reason is required
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Suppress finding')!);
      await settle();
      const notice = notify.mock.calls.at(-1)![0];
      expect(notice.action).toBeUndefined();
      expect(notice.text).toContain("Manage them from the workspace's Suppressions section.");
    });
  });
});

describe('ReportView bulk actions', () => {
  it('select-all and per-row checkboxes drive a bulk toolbar with a live count', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding, { ...finding, id: 'finding-2' }] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [finding, { ...finding, id: 'finding-2' }], total: 2, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(host.querySelector('[role="toolbar"][aria-label="Bulk actions"]')).toBeNull();

      await click(rows(host)[0].querySelector<HTMLInputElement>('input[type="checkbox"]')!);
      const toolbar = host.querySelector('[role="toolbar"][aria-label="Bulk actions"]')!;
      expect(toolbar.textContent).toContain('1 selected');
      expect(toolbar.textContent).toContain('Copy');

      await click(host.querySelector<HTMLInputElement>('[aria-label="Select all"]')!);
      expect(toolbar.querySelector('[aria-live="polite"]')!.textContent).toBe('2 selected');
    });
  });
});

describe('ReportView bulk suppression', () => {
  const FP1 = 'a'.repeat(64);
  const FP2 = 'b'.repeat(64);

  it('suppresses every selected finding with one confirmed reason, then clears the selection', async () => {
    const first = { ...finding, fingerprint: FP1 };
    const second = { ...finding, id: 'finding-2', title: 'Second finding', fingerprint: FP2 };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [first, second] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [first, second], total: 2, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ fingerprint: 'ok', created_at: '2026-09-11T00:00:00Z' }, 201));
    }, async () => {
      const host = await render();
      const checkboxes = [...host.querySelectorAll<HTMLInputElement>('tbody input[type="checkbox"]')];
      await click(checkboxes[0]!);
      await click(checkboxes[1]!);
      expect(host.querySelector('[role="toolbar"][aria-label="Bulk actions"]')?.textContent).toContain('2 selected');

      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Suppress selected')!);
      expect(host.querySelector('dialog')).not.toBeNull();
      expect(host.textContent).toContain('applies to all 2 selected findings'); // queue context line

      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'False positive')!); // a reason is required
      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Suppress finding')!);
      await settle();
      await settle();
      const posts = fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST');
      expect(posts).toHaveLength(2); // both findings, not just the last one selected
      expect(JSON.parse(String(posts[0][1]!.body))).toEqual({ fingerprint: FP1, reason: 'False positive' });
      expect(JSON.parse(String(posts[1][1]!.body))).toEqual({ fingerprint: FP2, reason: 'False positive' });
      expect(host.querySelector('dialog')).toBeNull(); // closes on success
      expect(host.querySelector('[role="toolbar"][aria-label="Bulk actions"]')).toBeNull(); // selection cleared
      expect(findingUrls()).toHaveLength(2); // list refetched so the statuses flip
    });
  });
});

describe('ReportView export foot', () => {
  it('opens export scopes and carries the active filter in the CSV href', async () => {
    const host = await render();
    await click(chipIn(host, 'Severity', 'High')); // filter first so the CSV link carries it
    await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Export report')!);
    const dialog = document.querySelector('[role="dialog"]')!;
    const items = [...dialog.querySelectorAll('.export-item')] as HTMLElement[];
    expect(items.map((item) => item.textContent)).toEqual(['Markdown.md', 'HTML.html', 'SARIF.sarif', 'JSON.json', 'CSV (current filters).csv', 'Jira CSV.csv · loaded rows']);
    expect(items[0].getAttribute('href')).toBe('/api/v1/scans/scan-1/report.md');
    const csvHref = (items[4] as HTMLAnchorElement).getAttribute('href')!;
    expect(csvHref).toContain('/api/v1/scans/scan-1/findings.csv?');
    expect(csvHref).toContain('severity=high'); // the active filter rides along
    expect(csvHref).toContain('sort=severity');
    expect(csvHref).toContain('order=desc'); // the export mirrors the fixed default sort
    expect(csvHref).not.toContain('page='); // paging params stay off the export
    expect(items.slice(0, 5).every((item) => (item as HTMLAnchorElement).hasAttribute('download'))).toBe(true); // plain GET navigation, no fetch
    expect(items[3].getAttribute('href')).toBe('/api/v1/scans/scan-1/findings.json');
    const open = dialog.querySelector('.export-open') as HTMLAnchorElement;
    expect(open.getAttribute('href')).toBe('/api/v1/scans/scan-1/report.html?inline=1');
    expect(open.target).toBe('_blank');
    expect(open.rel).toContain('noopener');
  });

  it('keeps the result count accessible and omits pagination for a single finding', async () => {
    const host = await render();
    expect(host.querySelector('.toolbar-top [aria-live]')?.textContent).toContain('1 finding');
    expect(host.querySelector('.load-more')).toBeNull();
    expect(host.querySelector('.findings-table tbody input')?.getAttribute('aria-label')).toContain(' at ');
  });

  it('explains full, filtered and loaded scopes before downloading', async () => {
    const host = await render();
    await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Export report')!);
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('Full scan report');
    expect(dialog.textContent).toContain('beyond the loaded page');
    expect(dialog.textContent).toContain('1 rows currently loaded');
  });
});

describe('ReportView finding row copy', () => {
  it('copies a readable multi-line summary to the clipboard and confirms inline', async () => {
    const rich = { ...finding, rule_id: 'F821', start_column: 7, remediation: 'Define the name before use.', status: 'new' };
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [rich] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [rich], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      const writeText = vi.fn(() => Promise.resolve());
      Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true }); // jsdom ships no clipboard API
      try {
        const copyItem = await rowMenuItem(host, 0, 'Copy details');
        await click(copyItem);
        await settle();
        expect(writeText).toHaveBeenCalledTimes(1);
        expect(writeText).toHaveBeenCalledWith('[high] F821 — Undefined name\nsrc/main.py:4:7\nanalyzer: ruff\nremediation: Define the name before use.');
      } finally {
        delete (navigator as { clipboard?: unknown }).clipboard;
      }
    });
  });
});

describe('ReportView finding cells', () => {
  function withFinding(row: typeof finding & { rule_id?: string; fingerprint?: string }, body: (host: HTMLElement) => Promise<void>) {
    return fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [row] }));
      if (input.includes('/preview')) return Promise.resolve(json(previewBody));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [row], total: 1, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => { await body(await render()); });
  }

  it('the Tool cell shows a compact display name and never repeats the rule id', async () => {
    await withFinding({ ...finding, analyzer_id: 'sonarqube', rule_id: 'typescript:S2699' }, async (host) => {
      const toolCell = host.querySelector('.findings-table tbody tr td:nth-child(4)')!;
      expect(toolCell.textContent).toBe('SonarQube');
      expect(toolCell.querySelector('.tag')).not.toBeNull(); // analyzer id renders as neutral metadata, not a colored badge
    });
  });

  it('rows never repeat the rule id: the message drops the prefix the title already carries', async () => {
    await withFinding({ ...finding, analyzer_id: 'secrets', rule_id: 'aws-access-token', title: 'aws-access-token', message: 'aws-access-token: AWS Access Token detected in source' }, async (host) => {
      const summary = host.querySelector('.findings-table tbody tr .finding-summary')!;
      expect(summary.querySelector('strong')!.textContent).toBe('aws-access-token'); // the rule's own name stays the heading
      expect(summary.querySelector('.finding-message')!.textContent).toBe('AWS Access Token detected in source'); // prefix stripped once
      expect(summary.textContent!.toLowerCase().split('aws-access-token')).toHaveLength(2); // the id appears exactly once in the row
    });
  });

  it('when the title is synthesized from the message, the row body keeps only the remainder', async () => {
    await withFinding({ ...finding, analyzer_id: 'sonarqube', rule_id: 'typescript:S3776', title: 'typescript:S3776', message: 'Cognitive Complexity of functions should not be too high. Refactor.' }, async (host) => {
      const summary = host.querySelector('.findings-table tbody tr .finding-summary')!;
      expect(summary.querySelector('strong')!.textContent).toBe('Cognitive Complexity of functions should not be too high'); // heading, not the rule id
      expect(summary.querySelector('.finding-message')!.textContent).toBe('Refactor.'); // no clause duplicated under the heading
    });
  });

  it('falls back to the message when an analyzer emits an empty title, keeping compact rows and actions named', async () => {
    await withFinding({ ...finding, title: '', message: 'Undefined name' }, async (host) => {
      const summary = host.querySelector('.findings-table tbody tr .finding-summary')!;
      expect(summary.querySelector('strong')!.textContent).toBe('Undefined name');
      expect(rows(host)[0].querySelector('.finding-open')?.getAttribute('aria-label')).toContain('high Undefined name in src/main.py');
      expect(rows(host)[0].querySelector('.finding-open')?.getAttribute('aria-label')).not.toContain('  ');
      expect(rows(host)[0].querySelector('button[aria-label="Actions for Undefined name"]')).not.toBeNull();
      expect(summary.querySelector('.finding-message')).toBeNull(); // the fallback is not echoed below itself

      await click([...host.querySelectorAll('button')].find((button) => button.textContent === 'Compact')!);
      expect(host.querySelector('.finding-list')!.className).toContain('finding-dense');
      expect(host.querySelector('.findings-table tbody tr .finding-summary strong')!.textContent).toBe('Undefined name');
    });
  });

  it('when the message is too long to summarize, the row prints it once and in full', async () => {
    // The regression: a synthesized title is the message's opening clause capped
    // at 80 chars with a literal "…". Past that cap the title is a PREFIX of the
    // message ending in "…" where the message ends in a real character, so the
    // body's startsWith de-duplication could never fire and the row printed the
    // same sentence twice - once bold and chopped mid-word, once underneath.
    // SonarQube cognitive-complexity findings hit this on every row.
    const long = 'Refactor this function to reduce its Cognitive Complexity from 37 to the 15 allowed.';
    expect(long.length).toBeGreaterThan(80);
    await withFinding({ ...finding, analyzer_id: 'sonarqube', rule_id: 'typescript:S3776', title: 'typescript:S3776', message: long }, async (host) => {
      const summary = host.querySelector('.findings-table tbody tr .finding-summary')!;
      const heading = summary.querySelector('strong')!.textContent!;
      // Nothing is lost to the 80-char cap...
      expect(heading).toBe(long);
      expect(heading).not.toContain('…');
      // ...and the message is not echoed underneath itself.
      expect(summary.querySelector('.finding-message')).toBeNull();
    });
  });

  it('a finding row carries explicit open and overflow controls', async () => {
    await withFinding({ ...finding, fingerprint: 'f'.repeat(64) }, async (host) => {
      expect(rows(host)[0].querySelectorAll('button')).toHaveLength(2); // the RowMenu trigger; no stray action buttons
      const items = await openRowMenu(host, 0);
      expect(items.map((item) => item.textContent)).toEqual(['Copy details', 'Suppress…']);
    });
  });

  it('the File cell shows the path tail with line number and keeps the full path in its title', async () => {
    await withFinding({ ...finding, relative_path: 'src/components/deep/nested/Widget.tsx', start_line: 12 }, async (host) => {
      const code = host.querySelector('.findings-table tbody tr td:nth-child(3) code')!;
      expect(code.textContent).toBe('…/nested/Widget.tsx:12');
      expect(code.getAttribute('title')).toBe('src/components/deep/nested/Widget.tsx:12');
    });
  });

  it('clicking the File cell opens the source pane like the rest of the row', async () => {
    await withFinding(finding, async (host) => {
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('closed');
      await click(host.querySelector('.findings-table tbody tr td:nth-child(3)')!);
      expect(host.querySelector('.analysis-split')!.getAttribute('data-pane')).toBe('open');
    });
  });
});

describe('ReportView states and guards', () => {
  it('renders the all-clear panel for a completed zero-finding scan', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan: { ...scan, total_findings: 0, high_count: 0, medium_count: 0 }, warnings: [], findings: [] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(host.textContent).toContain('No findings were reported by the checks that ran.');
      expect(host.querySelector('.findings-table tbody tr')).toBeNull();
    });
  });

  it('keeps filter-empty messaging when filters exclude everything', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: [finding] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(host.textContent).toContain('No findings match these filters');
      expect(host.textContent).toContain('Try clearing one or more filters.');
    });
  });

  it('names the tool when one engine reported nothing', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan: { ...scan, analyzer_runs: [{ analyzer_id: 'biome', status: 'succeeded' }] }, warnings: [], findings: [] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: [], total: 0, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      await click(chipIn(host, 'Tool', 'Biome'));
      await settle();
      expect(host.textContent).toContain('Biome reported no findings');
    });
  });

  it('renders report warnings inline above the toolbar', async () => {
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: ['semgrep exited 1'], findings: [finding] }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json(findingsPage()));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(host.querySelector('.inline-warning')!.textContent).toContain('Incomplete analysis');
      expect(host.querySelector('.inline-warning')!.textContent).toContain('semgrep exited 1');
    });
  });

  it('surfaces a failed report load as an error panel with retry', async () => {
    await fetchMock.withImplementation(() => Promise.resolve(json({ error: { code: 'BOOM', message: 'report exploded' } }, 500)), async () => {
      const host = await render();
      expect(host.textContent).toContain('report exploded');
    });
  });

  it('renders hostile rows (10k-char messages, huge paths) through a bounded virtual window', async () => {
    const hostile = Array.from({ length: 100 }, (_, index) => ({
      ...finding,
      id: `hostile-${index}`,
      message: 'x'.repeat(10_000) + ` tail ${index}`,
      relative_path: `src/${'deep/'.repeat(200)}file${index}.py`,
      remediation: 'y'.repeat(5_000),
    }));
    await fetchMock.withImplementation((input: string) => {
      if (input.includes('/scans/scan-1/report')) return Promise.resolve(json({ scan, warnings: [], findings: hostile }));
      if (input.includes('/scans/scan-1/findings')) return Promise.resolve(json({ items: hostile, total: 100, limit: 100, offset: 0, has_more: false, has_next: false }));
      return Promise.resolve(json({ items: [] }));
    }, async () => {
      const host = await render();
      expect(host.querySelectorAll('.findings-table tbody tr[data-index]').length).toBeLessThan(30);
      expect(host.querySelector('.finding-message')?.textContent).toContain('tail 0');
    });
  });

  it('tints critical/high/medium rows and leaves low/info rows clean', async () => {
    const host = await render();
    expect(host.querySelector('.findings-table tbody tr.row-high')).not.toBeNull();
    expect(host.querySelector('.findings-table tbody tr.row-critical')).toBeNull();
    expect(host.querySelector('.findings-table tbody tr.row-medium')).toBeNull();
    expect(host.querySelector('.findings-table tbody tr .severity')!.textContent).toBe('High'); // capitalized like the legend chips
  });

  it('names the findings table for screen readers', async () => {
    const host = await render();
    expect(host.querySelector('.findings-table caption')?.textContent).toBe('Findings matching the current filters');
  });
});
