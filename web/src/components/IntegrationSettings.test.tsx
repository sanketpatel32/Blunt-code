import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Notice } from '../lib/notice';
import type { IntegrationStatus } from '../types';
import { IntegrationSettings } from './IntegrationSettings';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}

globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

function integrationStatus(host: IntegrationStatus['host'], overrides: Partial<IntegrationStatus> = {}): IntegrationStatus {
  return {
    host,
    connected: false,
    source: 'anonymous',
    credential_kind: 'anonymous',
    identity_state: 'anonymous',
    repo_access: 'anonymous',
    ...overrides,
  };
}

function both(github: Partial<IntegrationStatus> = {}, bitbucket: Partial<IntegrationStatus> = {}) {
  return [integrationStatus('github.com', github), integrationStatus('bitbucket.org', bitbucket)];
}

function integrationMock(items: IntegrationStatus[], responses?: { put?: Response | (() => Response); delete?: Response }) {
  return vi.fn((input: string, init?: RequestInit) => {
    if (input.startsWith('/api/v1/integrations') && init?.method === 'PUT') {
      return Promise.resolve(typeof responses?.put === 'function' ? responses.put() : responses?.put ?? json(items[0]));
    }
    if (input.startsWith('/api/v1/integrations') && init?.method === 'DELETE') {
      return Promise.resolve(responses?.delete ?? new Response(null, { status: 204 }));
    }
    if (input.startsWith('/api/v1/integrations')) return Promise.resolve(json({ items }));
    if (input.startsWith('/api/v1/workspaces')) return Promise.resolve(json({ workspaces: [] }));
    return Promise.resolve(json({}));
  });
}

async function renderIntegrations(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock);
  const host = document.createElement('div');
  document.body.append(host);
  const notify = vi.fn<(notice: Notice) => void>();
  root = createRoot(host);
  await act(async () => { root.render(<IntegrationSettings notify={notify} />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); await Promise.resolve(); });
  return { host, notify };
}

function card(host: HTMLElement, label: string) {
  const found = [...host.querySelectorAll<HTMLElement>('.integration-card')].find((candidate) => candidate.textContent?.includes(label));
  expect(found, `${label} integration card`).toBeTruthy();
  return found!;
}

function buttonIn(scope: HTMLElement, label: string) {
  const found = [...scope.querySelectorAll('button')].find((candidate) => candidate.textContent === label);
  expect(found, `${label} button`).toBeTruthy();
  return found! as HTMLButtonElement;
}

async function setInput(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
  await act(async () => {
    setter.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

async function submit(scope: HTMLElement) {
  await act(async () => {
    buttonIn(scope, 'Save token').click();
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
  });
}

afterEach(async () => {
  await act(async () => { root?.unmount(); });
  document.body.replaceChildren();
  localStorage.clear();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

describe('IntegrationSettings states', () => {
  it('renders a connected validated integration', async () => {
    const { host } = await renderIntegrations(integrationMock(both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'available',
      identity: { username: 'octocat' },
      repo_access: 'validated',
      repository: 'acme/repo',
    })));
    const github = card(host, 'GitHub');
    expect(github.textContent).toContain('Connected');
    expect(github.textContent).toContain('Encrypted local vault');
    expect(github.textContent).toContain('Signed in as octocat');
    expect(github.textContent).toContain('Validated for acme/repo');
  });

  it('renders anonymous integrations honestly', async () => {
    const { host } = await renderIntegrations(integrationMock(both()));
    for (const label of ['GitHub', 'Bitbucket']) {
      const integration = card(host, label);
      expect(integration.textContent).toContain('Anonymous');
      expect(integration.textContent).toContain('No credential configured');
      expect(buttonIn(integration, 'Test').disabled).toBe(true);
    }
  });

  it('renders a Bitbucket access token as unverified until repository use', async () => {
    const { host } = await renderIntegrations(integrationMock(both({}, {
      connected: true,
      source: 'vault',
      credential_kind: 'bitbucket_access_token',
      identity_state: 'identity_less',
      repo_access: 'unverified',
    })));
    const bitbucket = card(host, 'Bitbucket');
    expect(bitbucket.textContent).toContain('Unverified');
    expect(bitbucket.textContent).toContain('Unverified until repository use');
  });

  it('renders a valid identity-less Bitbucket user token', async () => {
    const { host } = await renderIntegrations(integrationMock(both({}, {
      connected: true,
      source: 'vault',
      credential_kind: 'bitbucket_user_api_token',
      identity_state: 'identity_less',
      repo_access: 'unverified',
    })));
    const bitbucket = card(host, 'Bitbucket');
    expect(bitbucket.textContent).toContain('Identity-less');
    expect(bitbucket.textContent).toContain('Identity-less credential');
  });

  it('renders validation errors without treating them as connection details', async () => {
    const { host } = await renderIntegrations(integrationMock(both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'error',
      repo_access: 'error',
      message: 'Repository access check failed: upstream rejected ***',
    })));
    const github = card(host, 'GitHub');
    expect(github.textContent).toContain('Error');
    expect(github.textContent).toContain('Identity check failed');
    expect(github.textContent).toContain('Repository access check failed');
    expect(github.textContent).toContain('upstream rejected ***');
  });
});

describe('IntegrationSettings actions', () => {
  it('adds a token through PUT, clears the secret input, and never exposes it in the page or web storage', async () => {
    const secret = 'super-secret-integration-token';
    const connected = both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'available',
      identity: { username: 'octocat' },
      repo_access: 'unverified',
    });
    const fetchMock = integrationMock(both(), { put: json(connected[0]) });
    const { host, notify } = await renderIntegrations(fetchMock);
    const github = card(host, 'GitHub');
    await act(async () => { buttonIn(github, 'Add').click(); });
    const input = github.querySelector<HTMLInputElement>('input[type="password"]')!;
    expect(input).toBeTruthy();
    expect(input.labels?.[0]?.textContent).toBe('GitHub token');
    await setInput(input, secret);
    await submit(github);

    const put = fetchMock.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'PUT');
    expect(put).toBeTruthy();
    expect(JSON.parse(String((put![1] as RequestInit).body))).toEqual({ token: secret, intent: 'store' });
    expect(github.querySelector('input[type="password"]')).toBeNull();
    expect(host.textContent).not.toContain(secret);
    for (let index = 0; index < localStorage.length; index += 1) {
      expect(localStorage.getItem(localStorage.key(index)!)).not.toContain(secret);
    }
    for (let index = 0; index < sessionStorage.length; index += 1) {
      expect(sessionStorage.getItem(sessionStorage.key(index)!)).not.toContain(secret);
    }
    expect(notify).toHaveBeenCalledWith({ kind: 'success', text: 'GitHub token saved.' });
  });

  it('shows add validation errors inline with an alert and keeps the form available', async () => {
    const failure = json({ error: { code: 'INTEGRATION_CREDENTIAL_REJECTED', message: 'The integration host rejected this credential.' } }, 422);
    const fetchMock = integrationMock(both(), { put: failure });
    const { host } = await renderIntegrations(fetchMock);
    const github = card(host, 'GitHub');
    await act(async () => { buttonIn(github, 'Add').click(); });
    await setInput(github.querySelector<HTMLInputElement>('input[type="password"]')!, 'bad-token');
    await submit(github);
    const alert = github.querySelector<HTMLElement>('[role="alert"]');
    expect(alert?.textContent).toContain('INTEGRATION_CREDENTIAL_REJECTED');
    expect(github.querySelector<HTMLInputElement>('input[type="password"]')?.getAttribute('aria-invalid')).toBe('true');
  });

  it('tests the current credential with explicit test intent and announces the result politely', async () => {
    const items = both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'available',
      identity: { username: 'octocat' },
      repo_access: 'unverified',
    });
    const fetchMock = integrationMock(items, { put: json(items[0]) });
    const { host } = await renderIntegrations(fetchMock);
    const github = card(host, 'GitHub');
    await act(async () => {
      buttonIn(github, 'Test').click();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    const put = fetchMock.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'PUT');
    expect(JSON.parse(String((put![1] as RequestInit).body))).toEqual({ intent: 'test' });
    expect(github.querySelector('[role="status"]')?.textContent).toContain('Test passed: signed in as octocat.');
  });

  it('removes only the stored token through DELETE and explains fallback sources', async () => {
    const items = both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'available',
      identity: { username: 'octocat' },
      repo_access: 'unverified',
    });
    const fetchMock = integrationMock(items);
    const { host } = await renderIntegrations(fetchMock);
    const github = card(host, 'GitHub');
    await act(async () => {
      buttonIn(github, 'Remove').click();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    const remove = fetchMock.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'DELETE');
    expect(remove?.[0]).toBe('/api/v1/integrations/github.com/token');
    expect((remove?.[1] as RequestInit).body).toBeUndefined();
    expect(github.querySelector('[role="status"]')?.textContent).toContain('Environment or credential-helper credentials can still apply.');
  });

  it('uses the selected workspace scope on reloads and explicit tests', async () => {
    const workspaceID = '11111111-1111-1111-1111-111111111111';
    const items = both({
      connected: true,
      source: 'vault',
      credential_kind: 'github_token',
      identity_state: 'available',
      identity: { username: 'octocat' },
      repo_access: 'validated',
      workspace_id: workspaceID,
      repository: 'acme/repo',
    });
    const fetchMock = vi.fn((input: string, init?: RequestInit) => {
      if (input.startsWith('/api/v1/integrations') && init?.method === 'PUT') return Promise.resolve(json(items[0]));
      if (input.startsWith('/api/v1/integrations')) return Promise.resolve(json({ items }));
      if (input.startsWith('/api/v1/workspaces')) return Promise.resolve(json({ workspaces: [{ id: workspaceID, name: 'Repo', root_path: 'C:\\repo' }] }));
      return Promise.resolve(json({}));
    });
    const { host } = await renderIntegrations(fetchMock);
    const select = host.querySelector<HTMLSelectElement>('#integration-workspace-scope')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLSelectElement.prototype, 'value')!.set!;
    await act(async () => {
      setter.call(select, workspaceID);
      select.dispatchEvent(new Event('change', { bubbles: true }));
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(fetchMock.mock.calls.some(([input]) => String(input).includes(`/api/v1/integrations?workspace_id=${workspaceID}`))).toBe(true);
    const github = card(host, 'GitHub');
    await act(async () => {
      buttonIn(github, 'Test').click();
      await Promise.resolve();
      await Promise.resolve();
      await Promise.resolve();
    });
    const put = fetchMock.mock.calls.find(([, init]) => (init as RequestInit | undefined)?.method === 'PUT');
    expect(JSON.parse(String((put![1] as RequestInit).body))).toEqual({ intent: 'test', workspace_id: workspaceID });
  });
});
