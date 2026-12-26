import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { Workbench } from './Workbench';
import { Review } from './Review';
import { api } from '../api';
import type { Finding, Scan } from '../types';

const project = { name: 'Shop checkout', id: 'shop', root_path: 'sample' };
const scan: Scan = {
  workspace_id: project.id,
  id: 'scan1',
  state: 'completed',
  profile: 'local',
  total_findings: 0,
};
const issue: Finding = {
  id: 'issue',
  analyzer_id: 'secrets',
  relative_path: 'config.py',
  severity: 'high',
  category: 'security',
  title: 'hardcoded credential',
  message: 'private example',
  start_line: 4,
};
let root: Root, host: HTMLElement;
beforeEach(() => {
  sessionStorage.clear();
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  history.replaceState({}, '', '/');
  host = document.createElement('div');
  document.body.appendChild(host);
  root = createRoot(host);
  vi.spyOn(api, 'workspaces').mockResolvedValue([project]);
  vi.spyOn(api, 'scansPage').mockResolvedValue({
    items: [scan],
    page: 1,
    page_size: 1,
    total: 1,
    has_next: false,
  });
  vi.spyOn(api, 'scan').mockResolvedValue(scan);
  vi.spyOn(api, 'reportSummary').mockResolvedValue({ scan });
  vi.spyOn(api, 'findings').mockResolvedValue({ total: 0, items: [], has_more: false, offset: 0, limit: 50 });
  vi.spyOn(api, 'findingPreview').mockResolvedValue({
    path: 'config.py',
    lines: [{ number: 4, text: 'private example' }],
  });
});
afterEach(() => {
  act(() => root.unmount());
  host.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});
async function review(s: Scan = scan) {
  await act(async () => root.render(<Review scan={s} open={() => {}} missing={false} />));
  if (s.total_findings) {
    await click('.all-issues');
    await click('.category-toggle');
  }
}
it('shows the project once and qualifies a local check', async () => {
  await act(async () => root.render(<Workbench />));
  expect(host.textContent?.match(/Shop checkout/g)).toHaveLength(1);
  expect(host.querySelector('main h1')?.textContent).toBe('Projects');
  expect(api.scansPage).not.toHaveBeenCalled();
  await click('.project-name');
  expect(host.querySelector('main h1')?.textContent).toBe('No local issues found');
  expect(host.querySelectorAll('aside')).toHaveLength(0);
});
it('does not show a clean verdict for an inconsistent report', async () => {
  vi.mocked(api.reportSummary).mockResolvedValue({ scan, status_counts: { new: 1, persistent: 0 } });
  await review();
  expect(host.textContent).toContain('Result counts disagree');
  expect(host.textContent).not.toContain('No local issues');
});
it('groups repeated findings and never loads a secret line', async () => {
  const items = Array.from({ length: 24 }, (_, i) => ({
    ...issue,
    id: String(i),
    relative_path: 'sample' + i + '.ts',
  }));
  vi.mocked(api.findings).mockResolvedValue({
    items,
    total: 24,
    limit: 50,
    offset: 0,
    has_more: false,
    groups: [{ ...issue, count: 24 }],
  });
  await review({ ...scan, total_findings: 24 });
  expect(host.querySelectorAll('.rule-row')).toHaveLength(1);
  expect(host.querySelector('.item')).toBeNull();
  await click('.rule-row');
  expect(host.querySelectorAll('.item')).toHaveLength(24);
  expect(host.textContent).not.toContain('private example');
  expect(api.findingPreview).not.toHaveBeenCalled();
  await act(async () => host.querySelectorAll<HTMLButtonElement>('.item')[12].click());
  expect(host.querySelector('.byline')?.textContent).toContain('sample12.ts');
});
it('separates missing suggestions from copyable edits', async () => {
  vi.mocked(api.findings).mockResolvedValue({
    items: [
      {
        ...issue,
        analyzer_id: 'format',
        title: 'Unused import',
        category: 'style',
        message: 'Remove unused import',
      },
    ],
    total: 1,
    limit: 50,
    offset: 0,
    has_more: false,
  });
  await review({ ...scan, total_findings: 1 });
  await click('.item');
  expect(host.textContent).toContain('Copy issue');
  expect(host.textContent).not.toContain('Copy suggestion');
});
it('keeps the failure summary in one place', async () => {
  await review({ ...scan, state: 'failed', error_summary: 'Folder unavailable' });
  expect(host.textContent?.match(/Folder unavailable/g)).toHaveLength(1);
  expect(api.findings).not.toHaveBeenCalled();
});
it('distinguishes incomplete coverage from a clean scan', async () => {
  await review({ ...scan, state: 'completed_with_warnings' });
  expect(host.textContent).toContain('Some checks didn’t finish');
  expect(host.querySelector('.art')).toBeNull();
});
it('offers one way to start on an empty installation', async () => {
  vi.mocked(api.workspaces).mockResolvedValue([]);
  await act(async () => root.render(<Workbench />));
  expect(host.querySelector('main button')?.textContent).toBe('Open folder');
  expect(api.scansPage).not.toHaveBeenCalled();
});

async function queue() {
  const items = [issue, { ...issue, id: 'second', relative_path: 'other.ts' }];
  vi.mocked(api.findings).mockResolvedValue({ items, total: 2, limit: 50, offset: 0, has_more: false });
  await review({ ...scan, total_findings: 2 });
}
async function press(key: string, target: EventTarget = document) {
  await act(async () => {
    target.dispatchEvent(
      new KeyboardEvent('keydown', { key, code: 'Key' + key.toUpperCase(), bubbles: true, cancelable: true }),
    );
  });
}
async function click(selector: string) {
  await act(async () => host.querySelector<HTMLButtonElement>(selector)!.click());
}
it('moves through findings, supports undo and keeps decisions separate from source', async () => {
  await queue();
  await press('j');
  expect(host.querySelector('.byline')?.textContent).toContain('other.ts');
  await press('k');
  await press('r');
  expect(host.querySelector('.row-state.fix')).toBeTruthy();
  expect(host.querySelector('.byline')?.textContent).toContain('other.ts');
  expect(sessionStorage.getItem('blunt.review.scan1')).not.toContain('config.py');
  await click('.undo button');
  expect(host.querySelector('.row-state.fix')).toBeNull();
  expect(host.querySelector('.byline')?.textContent).toContain('config.py');
  await press('n');
  await press('s');
  expect(host.querySelector('.done')?.textContent).toContain('1 skipped');
  expect(host.querySelector('.done')?.textContent).toContain('1 cleared');
  expect(api.findingPreview).not.toHaveBeenCalled();
});
it('hides the matching line on blur and on navigation', async () => {
  await queue();
  await click('.item');
  await click('.protected-line button');
  expect(host.textContent).toContain('private example');
  await act(async () => {
    window.dispatchEvent(new Event('blur'));
  });
  expect(host.textContent).not.toContain('private example');
  await click('.protected-line button');
  await press('j');
  expect(host.textContent).not.toContain('private example');
  expect(api.findingPreview).toHaveBeenCalledTimes(2);
});
it('does not review items while typing or while another panel is open', async () => {
  await queue();
  const input = document.createElement('input');
  host.appendChild(input);
  await press('r', input);
  expect(host.querySelector('.row-state.fix')).toBeNull();
  await act(async () =>
    root.render(<Review scan={{ ...scan, total_findings: 2 }} open={() => {}} missing={false} blocked />),
  );
  await press('n');
  await press('s');
  await press('j');
  expect(host.querySelector('.byline')).toBeNull();
  expect(host.querySelectorAll('.row-state.clear,.row-state.skip')).toHaveLength(0);
});
it('starts a new report without the previous decisions', async () => {
  await queue();
  await click('.item');
  await press('r');
  await review({ ...scan, id: 'replacement', total_findings: 2 });
  await click('.item');
  expect(host.querySelector('.row-state.fix')).toBeNull();
  expect(host.querySelector('.byline')?.textContent).toContain('config.py');
});

it('clears a revealed line when returning to the list', async () => {
  await queue();
  await click('.item');
  await click('.protected-line button');
  expect(host.textContent).toContain('private example');
  await click('.prev');
  expect(host.textContent).not.toContain('private example');
});

it('keeps filenames distinct under a shared long path', async () => {
  const path = 'checkout/legacy-payment-adapters/versions/';
  const items = ['first.ts', 'second.ts'].map((id) => ({ ...issue, id, relative_path: path + id }));
  vi.mocked(api.findings).mockResolvedValue({ items, total: 2, limit: 50, offset: 0, has_more: false });
  await review({ ...scan, total_findings: 2 });
  const files = Array.from(host.querySelectorAll('.filename'));
  expect(files.map((file) => file.textContent)).toEqual(['first.ts', 'second.ts']);
  expect(files[1].getAttribute('title')).toEqual(path + 'second.ts:4');
  await click('.item');
  expect(host.querySelector('.file-path')?.textContent).toBe('first.ts:4');
});

it('offers one next step per project without fetching report data', async () => {
  vi.mocked(api.workspaces).mockResolvedValue([
    { ...project, latest_scan: scan },
    { ...project, id: 'a', name: 'Catalog', latest_scan: { ...scan, total_findings: 14 } },
    { ...project, id: 'b', name: 'Search', latest_scan: { ...scan, state: 'completed_with_warnings' } },
    { ...project, id: 'c', name: 'Archive', root_missing: true },
    { ...project, id: 'd', name: 'New folder' },
  ]);
  await act(async () => root.render(<Workbench />));
  const rows = Array.from(host.querySelectorAll('.project-row'));
  expect(rows).toHaveLength(5);
  expect(rows.map((row) => row.querySelector('.next-action')?.textContent)).toEqual([
    'Recheck',
    'Review',
    'Review',
    'Manage',
    'Check',
  ]);
  expect(rows[2].textContent).toContain('Partial results');
  expect(api.findings).not.toHaveBeenCalled();
  expect(api.scansPage).not.toHaveBeenCalled();
});
it('keeps review open across both page boundaries', async () => {
  const items = Array.from({ length: 51 }, (_, i) => ({
    ...issue,
    id: String(i),
    relative_path: 'file-' + i + '.ts',
  }));
  vi.mocked(api.findings).mockImplementation(async (_id, params) => {
    const offset = params?.page === '2' ? 50 : 0;
    return { items: items.slice(offset, offset + 50), limit: 50, offset, total: 51, has_more: offset === 0 };
  });
  await review({ ...scan, total_findings: 51 });
  await act(async () => host.querySelectorAll<HTMLButtonElement>('.item')[49].click());
  await press('j');
  expect(host.querySelector('.file-path')?.textContent).toBe('file-50.ts:4');
  await press('k');
  expect(host.querySelector('.file-path')?.textContent).toBe('file-49.ts:4');
});
it('never starts a quick recheck when the plan includes outbound requests', async () => {
  vi.mocked(api.workspaces).mockResolvedValue([{ ...project, latest_scan: scan }]);
  vi.spyOn(api, 'scanPlan').mockResolvedValue({
    selected_files: 2,
    analyzers: [{ planned: true, network: 'outbound', ready: true }],
  } as Awaited<ReturnType<typeof api.scanPlan>>);
  const start = vi.spyOn(api, 'startScan');
  await act(async () => root.render(<Workbench />));
  await click('.next-action');
  expect(start).not.toHaveBeenCalled();
  expect(host.querySelector('dialog')?.textContent).toContain('Network access');
});

it('switches themes from the workspace and keeps all five check types available', async () => {
  vi.spyOn(api, 'settings').mockResolvedValue({ offline: true, open_browser: true } as Awaited<
    ReturnType<typeof api.settings>
  >);
  vi.spyOn(api, 'scanPlan').mockResolvedValue({ selected_files: 1, analyzers: [] } as unknown as Awaited<
    ReturnType<typeof api.scanPlan>
  >);
  await act(async () => root.render(<Workbench />));
  await click('.theme');
  expect(localStorage.getItem('bluntcode-theme')).toBe(document.documentElement.dataset.theme);
  await click('.theme');
  await click('button[aria-label="Settings"]');
  expect(host.querySelector('dialog')?.textContent).toContain('Open window at startup');
  expect(host.querySelector('dialog')?.textContent).toContain('AI and privacy');
  await click('button[aria-label="Close"]');
  await click('.next-action');
  expect(Array.from(host.querySelectorAll('.profiles button'), (b) => b.textContent)).toEqual([
    'Local',
    'Quick',
    'Standard',
    'Deep',
    'Security',
  ]);
});

it('opens an overview and only fetches rows for the chosen category', async () => {
  const facets = { category: { maintainability: 123, security: 1 }, analyzer: {} };
  vi.mocked(api.findings).mockImplementation(async (_, q) => ({
    items: [issue],
    total: q.category ? 1 : 124,
    limit: Number(q.page_size),
    offset: 0,
    has_more: false,
    facets,
  }));
  await act(async () =>
    root.render(<Review scan={{ ...scan, total_findings: 124 }} open={() => {}} missing={false} />),
  );
  expect(host.querySelector('h1')?.textContent).toBe('124 issues');
  expect(host.querySelector('.item')).toBeNull();
  await click('.all-issues');
  expect(host.querySelectorAll('.category-toggle[aria-expanded=false]')).toHaveLength(2);
  expect(host.querySelector('.category-toggle')?.textContent).toContain('123');
  expect(host.querySelector('.item')).toBeNull();
  await click('.category:last-child .category-toggle');
  expect(vi.mocked(api.findings).mock.lastCall?.[1]).toMatchObject({
    category: 'security',
    page: '1',
    page_size: '50',
  });
  expect(host.querySelectorAll('.item')).toHaveLength(1);
  await click('.category-toggle[aria-expanded=true]');
  expect(host.querySelector('.item')).toBeNull();
});
it('scans an explicit PR even if listing fails and never submits on selection', async () => {
  vi.spyOn(api, 'pullRequests').mockRejectedValue(new Error('Unable to list pull requests'));
  const start = vi.spyOn(api, 'startPRScan').mockResolvedValue(scan);
  await act(async () => root.render(<Workbench />));
  await click('.project-name');
  await click('[title="Scan a pull request"]');
  const input = host.querySelector<HTMLInputElement>('#pr-number')!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, '#123');
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
  expect(start).not.toHaveBeenCalled();
  await click('.pr-form .check');
  expect(start).toHaveBeenCalledWith('shop', '123', 'local');
});

it('separates newly introduced PR issues from existing and fixed results', async () => {
  const pr = { ...scan, kind: 'diff', pr_meta: { pr_number: 42 } };
  vi.spyOn(api, 'diffSummary').mockResolvedValue({
    scan_id: scan.id,
    state: 'completed',
    verdict: 'pass',
    incomplete: false,
    counts: { introduced: 0, related: 0, existing: 17, fixed: 2, not_evaluated: 0 },
  });
  await review(pr);
  expect(host.textContent).toContain('PR #42');
  expect(host.textContent).toContain('No new issues found');
  expect(host.textContent).toContain('17 existing');
  expect(vi.mocked(api.findings).mock.lastCall?.[1].diff_class).toBe('introduced');
  await click('.result-actions button');
  expect(vi.mocked(api.findings).mock.lastCall?.[1].diff_class).toBe('existing');
});

it('groups all 236 locations before paging and restores the category on return', async () => {
  const groups = [
    { ...issue, rule_id: 'a', severity: 'high' as const, count: 21 },
    { ...issue, rule_id: 'b', severity: 'medium' as const, count: 215 },
  ];
  vi.mocked(api.findings).mockImplementation(async (_, query) => ({
    items: [issue],
    total: query.rule ? 215 : 236,
    groups,
    limit: 1,
    offset: 0,
    has_more: true,
  }));
  await review({ ...scan, total_findings: 236 });
  expect(Array.from(host.querySelectorAll('.rule-row .location-count'), (el) => el.textContent)).toEqual([
    '21',
    '215',
  ]);
  expect(host.querySelector('.pages')).toBeNull();
  expect(vi.mocked(api.findings).mock.lastCall?.[1]).toMatchObject({ group_by: 'rule', page_size: '1' });
  await click('.rule-row:last-child');
  expect(vi.mocked(api.findings).mock.lastCall?.[1]).toMatchObject({
    rule: 'b',
    severity: 'medium',
    analyzer: 'secrets',
    category: 'security',
    page: '1',
  });
  expect(host.querySelector('.pages')).toBeTruthy();
  await click('.locations-head button');
  expect(host.querySelectorAll('.rule-row')).toHaveLength(2);
  expect(host.querySelector('.pages')).toBeNull();
});

it('filters the project library and pins only opaque ids', async () => {
  vi.mocked(api.workspaces).mockResolvedValue([
    { ...project, latest_scan: { ...scan, total_findings: 2 } },
    { ...project, name: 'Docs', id: 'docs', latest_scan: { ...scan, state: 'interrupted' } },
    { ...project, name: 'Clean', id: 'clean', latest_scan: scan },
  ]);
  await act(async () => root.render(<Workbench />));
  await click('.project-filters button:nth-child(2)');
  expect(host.querySelectorAll('.project-row')).toHaveLength(1);
  await click('.pin');
  expect(JSON.parse(localStorage.getItem('bluntcode-pins')!)).toEqual(['shop']);
  expect(host.querySelector('.pins')?.textContent).toContain(project.name);
  await click('.pin');
  await click('.project-filters button:nth-child(3)');
  expect(host.querySelector('.project-row')?.textContent).toContain('Interrupted');
  expect(host.querySelectorAll('.project-row')).toHaveLength(1);
});

it('reviews across rules, preserves progress and never retrieves hidden evidence automatically', async () => {
  const other: Finding = {
    ...issue,
    id: 'json',
    analyzer_id: 'correctness',
    title: 'Duplicate JSON key',
    category: 'correctness',
    severity: 'medium',
    message: 'Repeated entry',
    relative_path: 'data.json',
    start_line: 3,
  };
  vi.mocked(api.findings).mockResolvedValue({
    items: [issue, other],
    groups: [
      { ...issue, count: 1 },
      { ...other, count: 1 },
    ],
    total: 2,
    limit: 50,
    offset: 0,
    has_more: false,
  });
  vi.mocked(api.findingPreview).mockResolvedValue({
    path: 'data.json',
    lines: [
      { number: 2, text: 'before' },
      { number: 3, text: 'match' },
    ],
  });
  await act(async () =>
    root.render(
      <Review
        scan={{ ...scan, total_findings: 2, state: 'completed_with_warnings' }}
        open={() => {}}
        missing={false}
      />,
    ),
  );
  await click('.overview-title button');
  expect(host.querySelector('.warning')?.textContent).toContain('Some checks');
  expect(host.querySelector('.split .protected-line')).toBeTruthy();
  expect(api.findingPreview).not.toHaveBeenCalled();
  expect(vi.mocked(api.findings).mock.lastCall?.[1]).toMatchObject({ sort: 'severity', page_size: '50' });
  await press('s');
  expect(host.querySelector('.review-head')?.textContent).toContain('Reviewed 1 of 2');
  expect(host.querySelector('.pages')?.textContent).toContain('Row 2 of 2');
  expect(host.querySelector('.code .match')?.textContent).toContain('match');
  await click('.undo button');
  expect(host.querySelector('.review-head')?.textContent).toContain('Reviewed 0 of 2');
  expect(host.querySelector('.split .protected-line')).toBeTruthy();
  await click('.queue-back button');
  expect(host.querySelector('.inspect-pane')).toBeNull();
  await click('.item:nth-child(2)');
  expect(host.querySelector('.inspector')?.textContent).toContain('data.json:3');
});

async function typeIn(selector: string, value: string) {
  const input = host.querySelector<HTMLInputElement>(selector)!;
  await act(async () => {
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

it('undoes and redoes several decisions, then drops the redo branch on a new choice', async () => {
  await queue();
  await click('.item');
  await press('r');
  await press('s');
  expect(host.querySelector('.done')).toBeTruthy();
  await click('[aria-keyshortcuts="Control+z"]');
  await click('[aria-keyshortcuts="Control+z"]');
  expect(host.querySelector('.row-state')).toBeNull();
  await click('[aria-keyshortcuts="Control+Shift+z"]');
  expect(host.querySelector('.row-state.fix')).toBeTruthy();
  await press('n');
  expect(host.querySelector('[aria-keyshortcuts="Control+Shift+z"]')).toBeNull();
  expect(host.querySelector('.done')?.textContent).toContain('1 cleared');
});

it('keeps the rule scope when refining results, and saves and deletes a project filter', async () => {
  localStorage.removeItem('blunt.filters.shop.full');
  const item = { ...issue, rule_id: 'demo-rule' };
  vi.mocked(api.findings).mockResolvedValue({
    items: [item], total: 1, limit: 50, offset: 0, has_more: false,
    groups: [{ ...item, count: 1 }],
  });
  await review({ ...scan, total_findings: 1 });
  await click('.rule-row');
  await click('.list-heading .tools button:last-child');
  const input = (n: string) => host.querySelector<HTMLInputElement>('[name="' + n + '"]')!.value;
  expect(input('analyzer')).toBe('secrets');
  expect(input('rule')).toBe('demo-rule');
  expect(input('category')).toBe('security');
  await typeIn('[name="path"]', 'src/');
  await click('.save-filter summary');
  await typeIn('[aria-label="Filter name"]', 'Source');
  await click('.save-filter button');
  expect(localStorage.getItem('blunt.filters.shop.full')).not.toContain('private example');
  expect(localStorage.getItem('blunt.filters.shop.changes')).toBeNull();
  await click('.issue-filters .actions .text');
  await click('.list-heading .tools button:last-child');
  await click('.saved-filters button:first-child');
  expect(vi.mocked(api.findings).mock.lastCall?.[1]).toMatchObject({
    path: 'src/', category: 'security', severity: 'high', rule: 'demo-rule', analyzer: 'secrets',
  });
  await click('.list-heading .tools button:last-child');
  await click('[aria-label="Remove filter Source"]');
  expect(localStorage.getItem('blunt.filters.shop.full')).toBeNull();
});

it('opens the previous fixes, filters all pages and never copies secret message text', async () => {
  const copy = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal('navigator', { clipboard: { writeText: copy } });
  const current = { ...scan, started_at: '2026-01-02T12:00:00Z' };
  vi.mocked(api.scan).mockResolvedValue(current);
  vi.mocked(api.reportSummary).mockResolvedValue({ scan: current, comparison: { fixed_count: 31 } });
  vi.spyOn(api, 'scans').mockResolvedValue([
    current, { ...scan, id: 'prior', started_at: '2026-01-01T12:00:00Z' },
    { ...scan, id: 'later', started_at: '2026-01-03T12:00:00Z' },
  ]);
  const fixed = Array.from({ length: 31 }, (_, i) => ({ ...issue, id: String(i), relative_path: 'config' + i + '.py' }));
  vi.spyOn(api, 'compareScans').mockResolvedValue({
    available: true, previous_scan_id: 'prior', fixed, new: null, persistent: null, not_evaluated: ['ruff'],
  });
  await act(async () => root.render(<Workbench />));
  await click('.project-name');
  await click('.result-actions button');
  expect(api.compareScans).toHaveBeenCalledWith(scan.id, '');
  expect(host.querySelector('option[value="later"]')).toBeNull();
  expect(host.querySelectorAll('.change-line')).toHaveLength(25);
  expect(host.querySelector('dialog')?.textContent).toContain('Excluded from fixes');
  await click('.changes .actions button:last-child');
  expect(host.querySelectorAll('.change-line')).toHaveLength(6);
  await typeIn('[aria-label="Search comparison"]', 'config0.py');
  expect(host.querySelectorAll('.change-line')).toHaveLength(1);
  expect(host.querySelector('dialog')?.textContent).not.toContain('private example');
  await click('.changes .pair button');
  expect(copy).toHaveBeenCalledWith('- [High] Possible secret — config0.py:4');
  await click('.change-groups button:first-child');
  expect(host.querySelectorAll('.change-line')).toHaveLength(0);
  expect(api.findingPreview).not.toHaveBeenCalled();
});
