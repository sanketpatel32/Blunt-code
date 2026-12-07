import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { QueryBuilder } from './QueryBuilder';
import type { QueryGroup } from '../lib/queryBuilder';

// React/act environment for direct createRoot tests.
declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;
let host: HTMLDivElement;

function renderBuilder(group: QueryGroup, onApply = vi.fn(), textQuery = '') {
  host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  act(() => {
    root!.render(<QueryBuilder group={group} onChange={() => {}} onApply={onApply} textQuery={textQuery} />);
  });
  return { host, onApply };
}

function buttonByLabel(label: string): HTMLButtonElement | null {
  return host.querySelector(`button[aria-label="${label}"]`);
}

afterEach(() => {
  if (root) act(() => root!.unmount());
  root = undefined;
  document.body.replaceChildren();
});

describe('QueryBuilder unsupported-query guard', () => {
  it('explains a negated severity and disables apply/share instead of serializing a broader query', () => {
    const onApply = vi.fn();
    renderBuilder({ logic: 'AND', rows: [{ id: '1', field: 'severity', op: '!=', value: 'high' }] }, onApply);

    expect(host.querySelector('[role="alert"]')?.textContent).toContain('This query cannot be applied exactly.');
    expect(host.textContent).toContain('Severity only supports exact matching.');
    expect(buttonByLabel('Share query link')?.disabled).toBe(true);
    const apply = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Apply filters') as HTMLButtonElement;
    expect(apply.disabled).toBe(true);

    act(() => { apply.click(); });
    expect(onApply).not.toHaveBeenCalled();
  });

  it('applies an exact supported query with its structured severity intact', () => {
    const onApply = vi.fn();
    renderBuilder({ logic: 'AND', rows: [{ id: '1', field: 'severity', op: '=', value: 'high' }] }, onApply, 'secret token');

    expect(host.querySelector('[role="alert"]')).toBeNull();
    expect(host.querySelector('[aria-label="URL preview"]')?.textContent).toContain('severity=high');
    expect(host.querySelector('[aria-label="URL preview"]')?.textContent).toContain('q=secret+token');
    const apply = [...host.querySelectorAll('button')].find((button) => button.textContent === 'Apply filters') as HTMLButtonElement;
    expect(apply.disabled).toBe(false);
    act(() => { apply.click(); });
    expect(onApply).toHaveBeenCalledWith(expect.objectContaining({ severity: 'high', q: '' }));
  });
});
