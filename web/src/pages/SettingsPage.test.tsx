import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Notice } from '../lib/notice';
import { I18nProvider } from '../lib/I18nProvider';
import { SettingsPage } from './SettingsPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

/** Settings fetch stub with a data directory and a switchable open-folder responder. */
function settingsMock(respond: () => Response | Promise<Response> = () => new Response(null, { status: 204 })) {
  return vi.fn((input: string, _init?: RequestInit) => {
    if (input.endsWith('/meta')) return Promise.resolve(json({ data_directory: 'C:\\Users\\you\\BluntCode' }));
    if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true }));
    if (input.endsWith('/system/open-folder')) return Promise.resolve(respond());
    return Promise.resolve(json({}));
  });
}

async function renderPage(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  const notify = vi.fn<(notice: Notice) => void>();
  root = createRoot(host);
  await act(async () => { root.render(<I18nProvider><SettingsPage notify={notify} /></I18nProvider>); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return { host, notify };
}

function button(host: HTMLElement, label: string) {
  return [...host.querySelectorAll('button')].find((candidate) => candidate.textContent === label);
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  window.localStorage.removeItem('bluntcode.lang');
});

describe('SettingsPage data folders', () => {
  it('renders every folder button beside the stored data directory', async () => {
    const { host } = await renderPage(settingsMock());
    expect(host.textContent).toContain('Data folders');
    expect(host.textContent).toContain('Everything Blunt Code keeps');
    expect(host.textContent).toContain('C:\\Users\\you\\BluntCode');
    for (const label of ['Reports', 'Logs', 'Tools', 'App data']) expect(button(host, label)).toBeInstanceOf(HTMLElement);
  });

  /* Loop 148. The path printed twice — once as a read-only "Data directory"
     setting under Privacy, once under Data folders — so the page opened with
     the same 34-character string in two places 40px apart and read as though
     they were two different directories. One directory, one mention. */
  it('states the data directory exactly once', async () => {
    const { host } = await renderPage(settingsMock());
    const occurrences = (host.textContent!.match(/C:\\Users\\you\\BluntCode/g) ?? []).length;
    expect(occurrences).toBe(1);
  });

  it('opens a folder through the endpoint and reports success', async () => {
    const fetchMock = settingsMock();
    const { host, notify } = await renderPage(fetchMock);
    await act(async () => { button(host, 'Reports')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/system/open-folder', expect.objectContaining({ method: 'POST', body: JSON.stringify({ kind: 'reports' }) }));
    expect(notify).toHaveBeenCalledWith({ kind: 'success', text: 'Opened the reports folder.' });
    expect(button(host, 'Reports')!.textContent).toBe('Reports');
  });

  it('explains a missing folder as information, not an error', async () => {
    const fetchMock = settingsMock(() => json({ error: { code: 'FOLDER_NOT_FOUND', message: 'Reports folder does not exist yet.' } }, 409));
    const { host, notify } = await renderPage(fetchMock);
    await act(async () => { button(host, 'Reports')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(notify).toHaveBeenCalledWith({ kind: 'info', text: 'The reports folder is created after your first scan.' });
    expect(notify).not.toHaveBeenCalledWith(expect.objectContaining({ kind: 'error' }));
  });

  it('surfaces other open-folder failures as error notices', async () => {
    const fetchMock = settingsMock(() => json({ error: { code: 'FOLDER_OPEN_FAILED', message: 'Explorer could not be started.' } }, 500));
    const { host, notify } = await renderPage(fetchMock);
    await act(async () => { button(host, 'Logs')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(notify).toHaveBeenCalledWith({ kind: 'error', text: 'FOLDER_OPEN_FAILED: Explorer could not be started.' });
  });

  it('marks only the opening button busy while the request is pending', async () => {
    let release!: (response: Response) => void;
    const pending = new Promise<Response>((resolve) => { release = resolve; });
    const { host, notify } = await renderPage(settingsMock(() => pending));
    const reports = button(host, 'Reports')!;
    await act(async () => { reports.click(); });
    expect(reports.textContent).toContain('Opening…');
    expect(reports.disabled).toBe(true);
    for (const label of ['Logs', 'Tools', 'App data']) expect(button(host, label)!.disabled).toBe(false);
    await act(async () => { release(new Response(null, { status: 204 })); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(reports.textContent).toBe('Reports');
    expect(reports.disabled).toBe(false);
    expect(notify).toHaveBeenCalledWith({ kind: 'success', text: 'Opened the reports folder.' });
  });
});

describe('SettingsPage toggles', () => {
  it('renders switches with checked state and saves the flipped value', async () => {
    const fetchMock = settingsMock();
    const { host } = await renderPage(fetchMock);
    const browserSwitch = host.querySelector('button[role="switch"][aria-label="Open desktop window automatically"]')!;
    expect(browserSwitch.getAttribute('aria-checked')).toBe('true');
    expect(host.textContent).toContain('Offline mode');
    await act(async () => { (browserSwitch as HTMLButtonElement).click(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/settings', expect.objectContaining({ method: 'PATCH', body: JSON.stringify({ open_browser: false }) }));
  });

  it('keeps just the selected category visible', async () => {
    const { host } = await renderPage(settingsMock());
    const active = () => [...host.querySelectorAll('.settings-list section')].filter(el => !el.closest('[hidden]')).map(el => el.id);
    expect(active()).toEqual(['pref-general']);
    await act(async () => host.querySelector<HTMLButtonElement>('#choose-privacy')!.click());
    expect(active()).toEqual(['pref-privacy']);
    expect(host.querySelector('.preferences-nav [aria-current]')?.textContent).toBe('Privacy');
  });

  it('keeps the automatic update check off by default and saves the opt-in', async () => {
    const fetchMock = settingsMock();
    const { host } = await renderPage(fetchMock);
    const updateSwitch = host.querySelector('button[role="switch"][aria-label="Check for updates automatically"]')!;
    expect(updateSwitch.getAttribute('aria-checked')).toBe('false');
    expect(host.textContent).toContain('api.github.com');
    await act(async () => { (updateSwitch as HTMLButtonElement).click(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/settings', expect.objectContaining({ method: 'PATCH', body: JSON.stringify({ update_check: true }) }));
  });

  it('reflects offline mode as on when the backend reports it', async () => {
    const mock = vi.fn((input: string) => {
      if (input.endsWith('/meta')) return Promise.resolve(json({ data_directory: 'C:\\Users\\you\\BluntCode' }));
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: true, open_browser: false }));
      return Promise.resolve(json({}));
    });
    const { host } = await renderPage(mock);
    const offline = host.querySelector('button[role="switch"][aria-label="Offline mode"]')!;
    expect(offline.getAttribute('aria-checked')).toBe('true');
    const browser = host.querySelector('button[role="switch"][aria-label="Open desktop window automatically"]')!;
    expect(browser.getAttribute('aria-checked')).toBe('false');
  });
});

describe('SettingsPage storage cleanup', () => {
  it('opens confirmation dialog and runs system clean', async () => {
    const fetchMock = vi.fn((input: string) => {
      if (input.endsWith('/meta')) return Promise.resolve(json({ data_directory: 'C:\\Users\\you\\BluntCode' }));
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true }));
      if (input.endsWith('/system/clean')) return Promise.resolve(json({ reclaimed_bytes: 104857600, logs_removed: 5, cache_cleared: true, db_vacuumed: true }));
      return Promise.resolve(json({}));
    });
    const { host, notify } = await renderPage(fetchMock);
    expect(host.textContent).toContain('Storage & Cleanup');
    const cleanBtn = button(host, 'Clean & reclaim space')!;
    expect(cleanBtn).toBeInstanceOf(HTMLElement);
    await act(async () => { cleanBtn.click(); });
    const dialog = host.querySelector('dialog[open]')!;
    expect(dialog).not.toBeNull();
    expect(dialog.textContent).toContain('Clean storage and caches?');
    const confirmBtn = [...dialog.querySelectorAll('button')].find((b) => b.textContent === 'Clean storage')!;
    await act(async () => { confirmBtn.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/system/clean', expect.objectContaining({ method: 'POST', body: JSON.stringify({ all: true }) }));
    expect(notify).toHaveBeenCalledWith({ kind: 'success', text: expect.stringContaining('Storage cleaned: reclaimed 100.0 MB') });
  });
});

describe('SettingsPage local AI', () => {
  it('saves an explicit loopback endpoint, model, and opt-in together', async () => {
    const fetchMock = settingsMock();
    const { host } = await renderPage(fetchMock);
    const type = async (input: HTMLInputElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
      await act(async () => {
        setter.call(input, value);
        input.dispatchEvent(new Event('input', { bubbles: true }));
      });
    };
    await type(host.querySelector<HTMLInputElement>('input[type="url"]')!, 'http://127.0.0.1:11434/v1/chat/completions');
    await type(host.querySelector<HTMLInputElement>('input[placeholder="local-model"]')!, 'local-fake');
    await act(async () => { host.querySelector<HTMLInputElement>('.local-ai-enable input[type="checkbox"]')!.click(); });
    await act(async () => { button(host, 'Save local AI settings')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/settings', expect.objectContaining({
      method: 'PATCH',
      body: JSON.stringify({
        local_ai_enabled: true,
        local_ai_endpoint: 'http://127.0.0.1:11434/v1/chat/completions',
        local_ai_model: 'local-fake',
      }),
    }));
  });

  it('rejects a non-loopback local AI endpoint before saving', async () => {
    const fetchMock = settingsMock();
    const { host } = await renderPage(fetchMock);
    const input = host.querySelector<HTMLInputElement>('input[type="url"]')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    await act(async () => {
      setter.call(input, 'https://example.com/v1/chat/completions');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(host.textContent).toContain('Local AI only accepts loopback hosts');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(button(host, 'Save local AI settings')!.disabled).toBe(true);
    await act(async () => { button(host, 'Save local AI settings')!.click(); await Promise.resolve(); });
    expect(fetchMock.mock.calls.some(([url, init]) => String(url).endsWith('/settings') && (init as RequestInit | undefined)?.method === 'PATCH')).toBe(false);
  });

  it('marks local AI settings busy while saving', async () => {
    let release!: (response: Response) => void;
    const pending = new Promise<Response>((resolve) => { release = resolve; });
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.endsWith('/meta')) return Promise.resolve(json({ data_directory: 'C:\\Users\\you\\BluntCode' }));
      if (input.endsWith('/settings') && init?.method === 'PATCH') return pending;
      if (input.endsWith('/settings')) return Promise.resolve(json({ offline: false, open_browser: true }));
      return Promise.resolve(json({}));
    });
    const { host } = await renderPage(fetchMock);
    const form = host.querySelector<HTMLFormElement>('.local-ai-form')!;
    await act(async () => { button(host, 'Save local AI settings')!.click(); });
    expect(form.getAttribute('aria-busy')).toBe('true');
    expect(host.textContent).toContain('Saving settings…');
    expect(button(host, 'Saving…')!.disabled).toBe(true);
    await act(async () => { release(json({})); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(button(host, 'Save local AI settings')!.disabled).toBe(false);
  });

  it('localizes the Settings shell in German and discloses the remaining translation scope', async () => {
    window.localStorage.setItem('bluntcode.lang', 'de');
    const { host } = await renderPage(settingsMock());
    expect(host.querySelector('h1')?.textContent).toBe('Einstellungen');
    expect(host.textContent).toContain('Datenschutz');
    expect(host.textContent).toContain('Datenordner');
    expect(host.textContent).toContain('detaillierte Einstellungen und Analyzer-Ausgaben bleiben auf Englisch');
    expect(host.querySelector<HTMLSelectElement>('#pref-general select')?.value).toBe('de');
  });
});


describe('SettingsPage cloud AI', () => {
  it('stores the provider key only through the vault endpoint and saves settings without it', async () => {
    const fetchMock = settingsMock();
    const { host, notify } = await renderPage(fetchMock);
    const type = async (input: HTMLInputElement, value: string) => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
      await act(async () => {
        setter.call(input, value);
        input.dispatchEvent(new Event('input', { bubbles: true }));
      });
    };
    const form = host.querySelectorAll<HTMLFormElement>('.local-ai-form')[1]!;
    await type(form.querySelector<HTMLInputElement>('input[type="url"]')!, 'https://api.openai.com/v1/chat/completions');
    await type(form.querySelector<HTMLInputElement>('input[type="text"]')!, 'gpt-test');
    await type(form.querySelector<HTMLInputElement>('input[type="password"]')!, 'sk-test-secret');
    await act(async () => { form.querySelector<HTMLInputElement>('.local-ai-enable input[type="checkbox"]')!.click(); });
    await act(async () => { button(host, 'Save cloud AI settings')!.click(); await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
    expect(fetchMock).toHaveBeenCalledWith('/api/v1/cloud-ai/credentials/openai-compatible', expect.objectContaining({ method: 'PUT', body: JSON.stringify({ key: 'sk-test-secret' }) }));
    const settingsCall = fetchMock.mock.calls.find(([url, init]) => String(url).endsWith('/settings') && (init as RequestInit | undefined)?.method === 'PATCH');
    expect(settingsCall).toBeTruthy();
    const body = JSON.parse(String((settingsCall![1] as RequestInit).body));
    expect(body).toEqual({ cloud_ai_enabled: true, cloud_ai_provider: 'openai-compatible', cloud_ai_endpoint: 'https://api.openai.com/v1/chat/completions', cloud_ai_model: 'gpt-test' });
    expect(JSON.stringify(body)).not.toContain('sk-test-secret');
    expect(notify).toHaveBeenCalledWith({ kind: 'success', text: 'Cloud AI settings and encrypted key saved.' });
  });
});
