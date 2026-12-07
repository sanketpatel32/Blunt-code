import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Scan } from '../../types';
import { PRCommentPanel } from './PRCommentPanel';

declare global { var IS_REACT_ACT_ENVIRONMENT: boolean | undefined }
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;

const sha = 'c'.repeat(64);
const prScan: Scan = {
  id: 'scan-1', workspace_id: 'w1', state: 'completed', profile: 'standard', kind: 'diff', diff_source: 'pr', diff_verdict: 'warn',
  pr_meta: { pr_host: 'github.com', pr_repo: 'acme/app', pr_number: 42, pr_url: 'https://github.com/acme/app/pull/42', head_sha: 'a'.repeat(40), base_tip_sha: 'b'.repeat(40) },
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

/** Answers previews with a body holding hostile-looking text, and posts with `postReply` in order. */
function mockFetch(...postReplies: Response[]) {
  return vi.fn((_input: string, init?: RequestInit) => {
    const body = JSON.parse(String(init?.body ?? '{}')) as { dry_run?: boolean };
    if (body.dry_run) return Promise.resolve(json({ body: '### Blunt Code PR scan\n<img src=x onerror=alert(1)>\n', body_sha256: sha, posted: false }));
    return Promise.resolve(postReplies.shift() ?? json({ body: 'x', body_sha256: sha, posted: true, action: 'created', comment_id: '5' }));
  });
}

async function flush() {
  await act(async () => { for (let i = 0; i < 8; i += 1) await Promise.resolve(); });
}

async function render(fetchMock: ReturnType<typeof vi.fn>, scan: Scan = prScan) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<PRCommentPanel scan={scan} />); });
  return host;
}

function button(host: HTMLElement, label: string) {
  return [...host.querySelectorAll('button')].find((candidate) => candidate.textContent === label);
}

async function click(host: HTMLElement, label: string) {
  const target = button(host, label);
  expect(target, `button ${label}`).toBeTruthy();
  await act(async () => { target?.click(); });
  await flush();
}

function sentBodies(fetchMock: ReturnType<typeof vi.fn>) {
  return fetchMock.mock.calls.map(([, init]) => JSON.parse(String((init as RequestInit).body)));
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

describe('PRCommentPanel', () => {
  it('previews as inert text, then posts the previewed hash', async () => {
    const fetchMock = mockFetch();
    const host = await render(fetchMock);
    expect(fetchMock).not.toHaveBeenCalled();
    await click(host, 'Preview summary comment');
    expect(host.querySelector('pre')?.textContent).toContain('<img src=x onerror=alert(1)>');
    expect(host.querySelector('img')).toBeNull();
    expect(host.textContent).toContain(sha);
    await click(host, 'Post summary');
    expect(sentBodies(fetchMock)).toEqual([{ dry_run: true }, { body_sha256: sha }]);
    expect(String(fetchMock.mock.calls[1][0])).toBe('/api/v1/scans/scan-1/pr-comment');
    expect(host.querySelector('[role="status"]')?.textContent).toContain('Summary comment posted on #42');
  });

  it('offers Post anyway only after an unconfirmed earlier post', async () => {
    const fetchMock = mockFetch(json({ error: { code: 'COMMENT_CONFIRMATION_REQUIRED', message: "Couldn't confirm the earlier post — check the PR." } }, 409));
    const host = await render(fetchMock);
    await click(host, 'Preview summary comment');
    expect(button(host, 'Post anyway')).toBeUndefined();
    await click(host, 'Post summary');
    expect(host.querySelector('[role="alert"]')?.textContent).toContain("Couldn't confirm the earlier post — check the PR.");
    await click(host, 'Post anyway');
    expect(sentBodies(fetchMock).at(-1)).toEqual({ body_sha256: sha, confirm_new: true });
  });

  it('drops the preview when the scan is stale', async () => {
    const fetchMock = mockFetch(json({ error: { code: 'PR_SCAN_STALE', message: 'stale' } }, 409));
    const host = await render(fetchMock);
    await click(host, 'Preview summary comment');
    await click(host, 'Post summary');
    expect(host.querySelector('[role="alert"]')?.textContent).toContain('Rescan before posting');
    expect(host.querySelector('pre')).toBeNull();
  });

  it('reports an offline refusal', async () => {
    const fetchMock = mockFetch(json({ error: { code: 'OFFLINE', message: 'Offline mode is enabled; turn it off in Settings to post a comment.' } }, 409));
    const host = await render(fetchMock);
    await click(host, 'Preview summary comment');
    await click(host, 'Post summary');
    expect(host.querySelector('[role="alert"]')?.textContent).toContain('OFFLINE');
  });

  it('renders nothing for unfinished or non-PR scans', async () => {
    const running = await render(mockFetch(), { ...prScan, state: 'running' });
    expect(running.textContent).toBe('');
    await act(async () => { root.unmount(); });
    const local = await render(mockFetch(), { ...prScan, pr_meta: undefined });
    expect(local.textContent).toBe('');
  });
});
