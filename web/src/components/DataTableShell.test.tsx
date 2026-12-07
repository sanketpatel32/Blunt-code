import { act } from 'react';
import { createRoot } from 'react-dom/client';
import { afterEach, describe, expect, it } from 'vitest';
import { DataTableShell } from './DataTableShell';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

afterEach(() => {
  document.body.innerHTML = '';
});

describe('DataTableShell', () => {
  it('exposes the horizontal scroller as a named keyboard-focusable region', () => {
    const host = document.createElement('div');
    document.body.appendChild(host);
    const root = createRoot(host);
    act(() => {
      root.render(
        <DataTableShell label="Scan results table">
          <table><tbody><tr><td>row</td></tr></tbody></table>
        </DataTableShell>,
      );
    });

    const region = host.querySelector('[role="region"]');
    expect(region?.getAttribute('aria-label')).toBe('Scan results table');
    expect(region?.getAttribute('tabindex')).toBe('0');
    expect(region?.classList.contains('table-wrap')).toBe(true);
    act(() => root.unmount());
  });
});
