import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ScanReviewDialog } from './ScanReviewDialog';

globalThis.IS_REACT_ACT_ENVIRONMENT = true;
let root: Root;
afterEach(async () => { await act(async () => root?.unmount()); document.body.replaceChildren(); vi.unstubAllGlobals(); });
const planned = { selected_files: 3, candidate_files: 5, dependency_inputs: ['go.mod'], exclusions: ['vendor/**'], skip_counts: { excluded_user: 2 }, analyzers: [{ id: 'osv-dependencies', display_name: 'OSV Scanner', managed_tool: 'osv-dependencies', planned: true, ready: false, registered: true, reason: 'Setup required', network: 'outbound', network_note: 'Queries advisory services.' }], setup: { tools: 1, download_bytes: 58970112, estimated: false } };
async function render(body: unknown, status = 200) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })));
  const host = document.createElement('div'); document.body.append(host); root = createRoot(host);
  const confirm = vi.fn();
  const cancel = vi.fn();
  await act(async () => { root.render(<ScanReviewDialog workspaceId="ws-1" workspaceName="Example" profile="deep" confirmLabel="Run deep scan" busy={false} onCancel={cancel} onConfirm={confirm} />); });
  for (let i = 0; i < 3; i++) await act(async () => { await Promise.resolve(); });
  const dialog = document.querySelector('dialog')!;
  const button = [...dialog.querySelectorAll('button')].find((b) => b.textContent === 'Run deep scan')!;
  return { dialog, button, confirm, cancel };
}
describe('authoritative scan review', () => {
  it('shows real selection and outbound network before explicitly starting', async () => {
    const { dialog, button, confirm } = await render(planned);
    expect(dialog.textContent).toContain('3 selected source files');
    expect(dialog.textContent).toContain('May contact external services');
    expect(dialog.textContent).toContain('Setup required');
    expect(dialog.textContent).toContain('First run setup');
    expect(dialog.textContent).toContain('56.2 MB of downloads');
    expect(confirm).not.toHaveBeenCalled();
    expect(button.disabled).toBe(false);
    await act(async () => button.click());
    expect(confirm).toHaveBeenCalledOnce();
  });
  it('blocks starting when no analyzers have applicable inputs', async () => {
    const { dialog, button } = await render({ ...planned, analyzers: [] });
    expect(button.disabled).toBe(true);
    expect(dialog.textContent).toContain('No analyzers have applicable inputs');
  });
  it('blocks starting and offers retry when discovery fails', async () => {
    const { dialog, button } = await render({ error: { code: 'DISCOVERY_FAILED', message: 'Folder is unavailable.' } }, 500);
    expect(button.disabled).toBe(true);
    expect(dialog.textContent).toContain('Folder is unavailable.');
    expect(dialog.textContent).toContain('Retry review');
  });
  it('uses the native modal path: Cancel receives focus and Escape cancels once', async () => {
    const { dialog, cancel } = await render(planned);
    const cancelButton = [...dialog.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.textContent === 'Cancel')!;
    expect(document.activeElement).toBe(cancelButton);
    await act(async () => {
      dialog.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true, cancelable: true }));
    });
    expect(cancel).toHaveBeenCalledTimes(1);
  });
  it('does not treat an invalid response as an empty or ready plan', async () => {
    const { dialog, button } = await render({});
    expect(button.disabled).toBe(true);
    expect(dialog.textContent).toContain('server did not return a scan plan');
  });
  it('translates scan-service unavailability into guidance without the raw code', async () => {
    const { dialog, button } = await render({ error: { code: 'SCAN_UNAVAILABLE', message: 'Scan service is unavailable.' } }, 503);
    expect(button.disabled).toBe(true);
    expect(dialog.textContent).toContain('Scan service is unavailable right now');
    expect(dialog.textContent).not.toContain('SCAN_UNAVAILABLE:');
    expect(dialog.textContent).toContain('Retry review');
  });
});
