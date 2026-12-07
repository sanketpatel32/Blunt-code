import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { SourcePane } from './SourcePane';
import type { Finding } from '../../types';

declare global { var IS_REACT_ACT_ENVIRONMENT: boolean | undefined }
globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

const finding = {
  id: 'finding-1', analyzer_id: 'test', severity: 'high', category: 'security', title: 'Use parameter binding',
  message: 'message', relative_path: 'main.py', start_line: 1, fingerprint: 'fp',
} as Finding;

async function renderPane(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => {
    root.render(<SourcePane scanId="scan-1" scanKind="diff" finding={finding} workspaceId="workspace-1" workspaceRoot="C:/repo" onClose={() => {}} onPrev={() => {}} onNext={() => {}} hasPrev={false} hasNext={false} onSuppress={() => {}} onRestore={() => {}} />);
  });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

function button(host: HTMLElement, label: string) {
  return [...host.querySelectorAll('button')].find((candidate) => candidate.textContent === label);
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

describe('SourcePane cloud AI confirmation', () => {
  it('shows the exact payload and hashes before allowing an explicit confirmed send', async () => {
    const confirmation = 'a'.repeat(64);
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: false, cloud_ai_enabled: true, cloud_ai_provider: 'openai-compatible', cloud_ai_endpoint: 'https://api.example.test/v1/chat/completions', cloud_ai_model: 'gpt-test', cloud_ai_key_configured: true }));
      if (input.includes('/cloud-ai/preview')) return Promise.resolve(json({ provider: 'openai-compatible', endpoint: 'https://api.example.test/v1/chat/completions', model: 'gpt-test', scan_profile: 'standard', payload: '{"model":"gpt-test","redacted":"***"}', payload_sha256: 'b'.repeat(64), confirmation_sha256: confirmation, inert: true }));
      if (input.includes('/cloud-ai/send')) return Promise.resolve(json({ text: 'read-only cloud output', inert: true }));
      if (input.includes('/preview')) return Promise.resolve(json({ path: 'main.py', lines: [{ number: 1, text: 'x' }], highlight_start_line: 1, highlight_end_line: 1 }));
      return Promise.resolve(json({}));
    });
    const host = await renderPane(fetchMock);
    await act(async () => { button(host, 'Review cloud AI payload')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(host.textContent).toContain('Exact redacted provider payload');
    expect(host.textContent).toContain('{"model":"gpt-test","redacted":"***"}');
    expect(host.textContent).toContain(confirmation);
    expect(host.textContent).toContain('https://api.example.test/v1/chat/completions');
    expect(host.textContent).toContain('standard');
    expect(fetchMock.mock.calls.some(([url]) => String(url).includes('/cloud-ai/send'))).toBe(false);
    const sendButton = button(host, 'Send confirmed payload') as HTMLButtonElement;
    expect(sendButton.disabled).toBe(true);
    await act(async () => { host.querySelector<HTMLInputElement>('.cloud-ai-confirm input[type="checkbox"]')!.click(); });
    expect((button(host, 'Send confirmed payload') as HTMLButtonElement).disabled).toBe(false);
    await act(async () => { button(host, 'Send confirmed payload')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    const sendCall = fetchMock.mock.calls.find(([url]) => String(url).includes('/cloud-ai/send'));
    expect(sendCall).toBeTruthy();
    expect(JSON.parse(String((sendCall![1] as RequestInit).body))).toEqual({ payload_sha256: 'b'.repeat(64), confirmation_sha256: confirmation });
    expect(host.textContent).toContain('read-only cloud output');
    expect(host.textContent).toContain('Read-only cloud suggestion');
  });
});

describe('SourcePane editor launch feedback', () => {
  it('confirms a VS Code launch request and points to the manual fallback', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({}));
      if (input.includes('/preview')) return Promise.resolve(json({ path: 'main.py', lines: [{ number: 1, text: 'x' }], highlight_start_line: 1, highlight_end_line: 1 }));
      return Promise.resolve(json({}));
    });
    const host = await renderPane(fetchMock);
    const open = host.querySelector<HTMLAnchorElement>('.open-in-editor')!;
    expect(open.href).toContain('vscode://');
    open.addEventListener('click', (event) => event.preventDefault()); // keep jsdom from following the external protocol

    await act(async () => { open.dispatchEvent(new MouseEvent('click', { bubbles: true, cancelable: true })); });
    const status = host.querySelector('.source-action-status');
    expect(status?.getAttribute('role')).toBe('status');
    expect(status?.textContent).toBe('VS Code launch requested. If nothing opens, use Copy location.');
  });

  it('says when copying the location fails instead of leaving the click silent', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/settings')) return Promise.resolve(json({}));
      if (input.includes('/preview')) return Promise.resolve(json({ path: 'main.py', lines: [{ number: 1, text: 'x' }], highlight_start_line: 1, highlight_end_line: 1 }));
      return Promise.resolve(json({}));
    });
    const host = await renderPane(fetchMock);
    await act(async () => { button(host, 'Copy location')!.click(); await Promise.resolve(); await Promise.resolve(); });
    const alert = host.querySelector('.source-action-status[role="alert"]');
    expect(alert?.textContent).toBe('Copy failed. Select the location text above and copy it manually.');
  });
});
