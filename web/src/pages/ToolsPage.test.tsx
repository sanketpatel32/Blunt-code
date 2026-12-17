import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Notice } from '../lib/notice';
import { ToolsPage } from './ToolsPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

async function renderPage(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  const notify = vi.fn<(notice: Notice) => void>();
  root = createRoot(host);
  await act(async () => { root.render(<ToolsPage notify={notify} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return { host, notify };
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});


const shared = {id:'internal', display_name:'Hidden package', registered:true, managed_tool:'shared', languages:['javascript','typescript'], ready:false};
const builtIn = {id:'local', registered:true, languages:['go'], ready:true};
async function click(host: HTMLElement, selector: string) {
  await act(async () => { host.querySelector<HTMLElement>(selector)!.click(); });
}

describe('language support', () => {
  it('deduplicates downloads and refreshes both languages after confirmation', async () => {
    let ready = false;
    const fetchMock = vi.fn(async (url:string) => {
      if (url.endsWith('/tools/shared/install')) { ready = true; return json({ready}); }
      return json({items:[{...shared, ready}, {...shared, ready}, builtIn]});
    });
    const {host} = await renderPage(fetchMock);
    expect(host.textContent).not.toContain('Hidden package');
    expect(host.textContent).toContain('Built in');
    expect(host.querySelectorAll('li input')).toHaveLength(2);
    for (const input of host.querySelectorAll<HTMLInputElement>('li input')) await act(async () => input.click());
    await click(host,'.language-heading button');
    expect(ready).toBe(false);
    expect(host.querySelector('dialog')?.textContent).toContain('JavaScript, TypeScript');
    await click(host,'dialog footer button:last-child');
    expect(fetchMock.mock.calls.filter(([url])=>url.includes('/install'))).toHaveLength(1);
    expect(host.querySelectorAll('li input')).toHaveLength(0);
  });

  it('can cancel without downloading', async () => {
    const fetchMock = vi.fn(async () => json({items:[shared]}));
    const {host} = await renderPage(fetchMock);
    await click(host,'li input');
    await click(host,'.language-heading button');
    await act(async () => [...host.querySelectorAll<HTMLButtonElement>('dialog button')].find(b=>b.textContent==='Cancel')!.click());
    expect(host.querySelector('dialog')).toBeNull();
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('keeps failed downloads selectable and does not disclose internal errors', async () => {
    const fetchMock = vi.fn(async (url:string) => url.includes('/install') ? json({error:'internal'},500) : json({items:[shared]}));
    const {host,notify} = await renderPage(fetchMock);
    await click(host,'li input');
    await click(host,'.language-heading button');
    await click(host,'dialog footer button:last-child');
    expect(notify).toHaveBeenCalledWith(expect.objectContaining({kind:'error'}));
    expect(host.textContent).toContain('Install (1)');
    expect(host.textContent).not.toContain('internal');
  });

  it('filters by readiness and skips disabled registrations', async () => {
    const {host} = await renderPage(vi.fn(async () => json({items:[shared,builtIn,{...shared,registered:false,languages:['rust']}]})));
    expect(host.textContent).not.toContain('Rust');
    await click(host,'.segmented button:nth-child(2)');
    expect(host.textContent).toContain('Go');
    expect(host.textContent).not.toContain('JavaScript');
    await click(host,'.segmented button:nth-child(3)');
    expect(host.textContent).toContain('JavaScript');
    expect(host.textContent).not.toContain('Built in');
  });
});
