import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { DiffSummary, Finding, Scan } from '../../types';
import { PRReport } from './PRReport';
import { SourcePane } from './SourcePane';

declare global { var IS_REACT_ACT_ENVIRONMENT: boolean | undefined }
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

const prScan: Scan = {
  id: 'scan-1', workspace_id: 'w1', state: 'completed', profile: 'standard', kind: 'diff', diff_source: 'pr', diff_verdict: 'warn',
  pr_meta: { pr_host: 'github.com', pr_repo: 'acme/app', pr_number: 42, pr_url: 'https://github.com/acme/app/pull/42', head_sha: 'a'.repeat(40), base_tip_sha: 'b'.repeat(40) },
};

function summary(overrides: Partial<DiffSummary> = {}): DiffSummary {
  return {
    scan_id: 'scan-1', state: 'completed', verdict: 'warn', incomplete: false,
    counts: { introduced: 2, related: 1, existing: 5, fixed: 3, not_evaluated: 0 },
    coverage: {
      head: { analyzers: [{ analyzer_id: 'semgrep', applicable: true, outcome: 'succeeded' }, { analyzer_id: 'ruff', applicable: true, outcome: 'succeeded' }, { analyzer_id: 'biome', applicable: false, outcome: 'skipped' }] },
      base: { analyzers: [{ analyzer_id: 'semgrep', applicable: true, outcome: 'succeeded' }] },
    },
    ...overrides,
  };
}

const finding = { id: 'f1', analyzer_id: 'semgrep', severity: 'high', category: 'security', message: 'tainted sql', relative_path: 'app.py', start_line: 3, fingerprint: 'fp1', diff_class: 'introduced' } as Finding;

function mockFetch(diff: DiffSummary | Response) {
  return vi.fn((input: string) => {
    if (input.includes('/diff-summary')) return Promise.resolve(diff instanceof Response ? diff : json(diff));
    if (input.includes('/findings?')) return Promise.resolve(json({ items: [finding], total: 1, limit: 100, offset: 0, has_more: false, page: 1, page_size: 100, has_next: false, facets: { category: { security: 1 }, analyzer: { semgrep: 1 } } }));
    if (input.endsWith('/report')) return Promise.resolve(json({ scan: prScan, findings: [finding], workspace: { id: 'w1', name: 'app', root_path: 'C:/app' } }));
    if (input.includes('/suppressions')) return Promise.resolve(json({ items: [] }));
    return Promise.resolve(json({}));
  });
}

async function flush() {
  await act(async () => { for (let i = 0; i < 8; i += 1) await Promise.resolve(); });
}

async function renderReport(fetchMock: ReturnType<typeof vi.fn>, scan: Scan = prScan) {
  vi.stubGlobal('fetch', fetchMock);
  window.history.replaceState(null, '', '/scans/scan-1');
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<PRReport scan={scan} notify={() => {}} go={() => {}} />); });
  await flush();
  return host;
}

function tab(host: HTMLElement, label: string) {
  return [...host.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find((candidate) => candidate.textContent?.startsWith(label));
}

function findingsCalls(fetchMock: ReturnType<typeof vi.fn>) {
  return fetchMock.mock.calls.map(([url]) => String(url)).filter((url) => url.includes('/findings?'));
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

describe('PRReport', () => {
  it('shows a loading state before the diff summary lands', async () => {
    const host = await renderReport(vi.fn(() => new Promise<Response>(() => {})));
    expect(host.querySelector('.pr-report-summary[aria-busy="true"]')).toBeTruthy();
  });

  it('leads with verdict, pinned SHAs and per-side coverage', async () => {
    const host = await renderReport(mockFetch(summary()));
    expect(host.querySelector('.pr-report-verdict-badge')?.textContent).toBe('Warn');
    expect(host.textContent).toContain('#42 · acme/app');
    expect(host.querySelector<HTMLAnchorElement>('.pr-report-identity a')?.href).toBe('https://github.com/acme/app/pull/42');
    expect(host.textContent).toContain('aaaaaaaaaaaa');
    expect(host.textContent).toContain('2 of 2 analyzers succeeded');
    expect(host.textContent).toContain('1 of 1 analyzers succeeded');
  });

  it('says why an incomplete verdict cannot vouch for the change', async () => {
    const host = await renderReport(mockFetch(summary({
      verdict: 'incomplete', incomplete: true,
      coverage: { head: { analyzers: [{ analyzer_id: 'semgrep', applicable: true, outcome: 'failed' }, { analyzer_id: 'ruff', applicable: true, outcome: 'succeeded' }], uncovered: [{ Path: 'big.bin', Reason: 'too_large' }] }, base: { analyzers: [] } },
    })), { ...prScan, diff_verdict: 'incomplete' });
    expect(host.querySelector('.pr-report-verdict-badge')?.textContent).toBe('Incomplete');
    expect(host.textContent).toContain('cannot vouch for it');
    expect(host.textContent).toContain('1 of 2 analyzers succeeded');
    expect(host.querySelector('.pr-report-gaps')?.textContent).toContain('failed on head');
    expect(host.textContent).toContain('1 changed file was not materialized');
  });

  it('notes unchecked dependency CVEs unless the scan ran deep', async () => {
    const standard = await renderReport(mockFetch(summary()));
    expect(standard.textContent).toContain('Dependency CVEs not checked — use deep');
    await act(async () => { root.unmount(); });
    document.body.replaceChildren();
    const deep = await renderReport(mockFetch(summary()), { ...prScan, profile: 'deep' });
    expect(deep.textContent).not.toContain('Dependency CVEs not checked');
  });

  it('opens on Introduced, switches tiers, and keeps Existing behind "Show existing"', async () => {
    const fetchMock = mockFetch(summary());
    const host = await renderReport(fetchMock);
    expect([...host.querySelectorAll('[role="tab"]')].map((t) => t.textContent)).toEqual(['Introduced2', 'Related1', 'Fixed3']);
    expect(findingsCalls(fetchMock).every((url) => url.includes('diff_class=introduced'))).toBe(true);
    expect(host.textContent).not.toContain('Suppressed');
    await act(async () => { tab(host, 'Fixed')!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); });
    await flush();
    expect(findingsCalls(fetchMock).some((url) => url.includes('diff_class=fixed'))).toBe(true);
    const toggle = host.querySelector<HTMLInputElement>('.pr-report-existing input')!;
    expect(toggle.checked).toBe(false);
    await act(async () => { toggle.click(); });
    expect(tab(host, 'Existing')?.textContent).toBe('Existing5');
    await act(async () => { tab(host, 'Existing')!.dispatchEvent(new MouseEvent('mousedown', { bubbles: true, button: 0 })); });
    await flush();
    expect(findingsCalls(fetchMock).some((url) => url.includes('diff_class=existing'))).toBe(true);
    await act(async () => { toggle.click(); });
    expect(tab(host, 'Existing')).toBeUndefined();
    expect(tab(host, 'Introduced')?.getAttribute('aria-selected')).toBe('true');
  });

  it('never links a forge URL that is not https GitHub or Bitbucket', async () => {
    const host = await renderReport(mockFetch(summary()), { ...prScan, pr_meta: { ...prScan.pr_meta, pr_url: 'javascript:alert(1)', pr_repo: 'acme/\u202Eppa' } });
    expect(host.querySelector('.pr-report-identity a')).toBeNull();
    expect(host.querySelector('.pr-report-identity')?.textContent).toContain('#42 · acme/ppa');
  });

  it('shows an error panel when the diff summary is missing', async () => {
    const host = await renderReport(mockFetch(json({ error: { code: 'DIFF_SUMMARY_NOT_FOUND', message: 'Diff summary was not found.' } }, 404)));
    expect(host.querySelector('.error-panel')).toBeTruthy();
  });
});

describe('SourcePane on a PR scan', () => {
  it('explains source_unavailable and offers no editor link', async () => {
    vi.stubGlobal('fetch', vi.fn((input: string) => {
      if (input.includes('/preview')) return Promise.resolve(json({ error: { code: 'SOURCE_UNAVAILABLE', message: 'The pinned diff source is unavailable.' } }, 422));
      return Promise.resolve(json({}));
    }));
    const host = document.createElement('div');
    document.body.append(host);
    root = createRoot(host);
    await act(async () => { root.render(<SourcePane scanId="scan-1" scanKind="diff" finding={finding} workspaceId="w1" onClose={() => {}} onPrev={() => {}} onNext={() => {}} hasPrev={false} hasNext={false} onSuppress={() => {}} onRestore={() => {}} />); });
    await flush();
    expect(host.querySelector('.source-pane-error')?.textContent).toContain('pinned source for this scan is no longer available');
    expect(host.querySelector('.open-in-editor')).toBeNull();
  });
});
