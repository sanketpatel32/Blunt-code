import { act, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CommandPalette } from './CommandPalette';
import { filterCommands, type Command } from '../lib/commandSearch';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;
let container: HTMLDivElement | undefined;

afterEach(() => {
  if (root) act(() => root!.unmount());
  root = undefined;
  container?.remove();
  container = undefined;
});

const commands: Command[] = [
  { id: 'home', label: 'Go to Home', keywords: 'dashboard', run: vi.fn() },
  { id: 'tools', label: 'Go to Tools', keywords: 'ruff biome', run: vi.fn() },
  { id: 'theme', label: 'Switch to dark theme', keywords: 'appearance light', run: vi.fn() },
];

function press(target: Element, key: string) {
  act(() => { target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })); });
}

function Harness({ items }: { items: Command[] }) {
  const [open, setOpen] = useState(true);
  return <CommandPalette open={open} onClose={() => setOpen(false)} commands={items} />;
}

function render(ui: React.ReactNode) {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  act(() => root!.render(ui));
  return container!;
}

describe('filterCommands', () => {
  it('matches labels and keywords case-insensitively', () => {
    const hits = filterCommands(commands, 'RUFF');
    expect(hits.map((c) => c.id)).toEqual(['tools']);
  });

  it('ranks label prefixes above mid-string keyword matches', () => {
    const ranked = filterCommands([
      { id: 'infix', label: 'Quick scan workspace', run: () => {} },
      { id: 'prefix', label: 'Scan now', keywords: 'quick', run: () => {} },
    ], 'scan');
    expect(ranked.map((c) => c.id)).toEqual(['prefix', 'infix']);
  });

  it('subsequence-matches as a fuzzy fallback so "wrkspc" finds Workspaces', () => {
    const hits = filterCommands([{ id: 'ws', label: 'Go to Workspaces', keywords: 'projects', run: () => {} }], 'wrkspc');
    expect(hits.map((c) => c.id)).toEqual(['ws']);
  });

  it('ranks exact and substring matches above fuzzy subsequence matches', () => {
    const ranked = filterCommands([
      { id: 'fuzzy', label: 'Go to Workspaces', keywords: 'projects', run: () => {} },
      { id: 'substring', label: 'My wrkspc tools', run: () => {} },
      { id: 'prefix', label: 'wrkspc finder', run: () => {} },
    ], 'wrkspc');
    expect(ranked.map((c) => c.id)).toEqual(['prefix', 'substring', 'fuzzy']);
  });
});

describe('CommandPalette interactions', () => {
  it('filters as you type and runs the highlighted command on Enter', () => {
    const dom = render(<Harness items={commands} />);
    const input = dom.querySelector<HTMLInputElement>('input')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    act(() => {
      setter.call(input, 'too');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    const options = [...dom.querySelectorAll('[role="option"]')];
    // "go to tools" contains "too" (substring tier); the fuzzy fallback also
    // subsequence-matches "go to home", which ranks below.
    expect(options).toHaveLength(2);
    expect(options[0].textContent).toContain('Go to Tools');
    expect(options[1].textContent).toContain('Go to Home');
    press(input, 'Enter');
    expect((commands[1].run as ReturnType<typeof vi.fn>)).toHaveBeenCalledTimes(1);
  });

  it('moves the active option with arrow keys and announces via aria-activedescendant', () => {
    const dom = render(<Harness items={commands} />);
    const input = dom.querySelector<HTMLInputElement>('input')!;
    press(input, 'ArrowDown');
    press(input, 'ArrowDown');
    const options = [...dom.querySelectorAll('[role="option"]')];
    expect(options[2].getAttribute('aria-selected')).toBe('true');
    expect(input.getAttribute('aria-activedescendant')).toBe('command-option-theme');
    press(input, 'Enter');
    expect((commands[2].run as ReturnType<typeof vi.fn>)).toHaveBeenCalledTimes(1);
  });

  it('runs the visible selection when commands from different groups interleave', () => {
    const items = ['Navigation', 'Actions', 'Navigation'].map((group, i) => ({
      group, id: String(i), label: 'Item ' + i, run: vi.fn(),
    }));
    const dom = render(<Harness items={items} />);
    const input = dom.querySelector('input')!;
    press(input, 'ArrowDown');
    const selected = dom.querySelector('[aria-selected="true"]')!;
    expect(input.getAttribute('aria-activedescendant')).toBe(selected.id);
    press(input, 'Enter');
    expect(items.find(item => item.label === selected.textContent)!.run).toHaveBeenCalledOnce();
  });

  it('shows a live empty message when nothing matches', () => {
    const dom = render(<Harness items={commands} />);
    const input = dom.querySelector<HTMLInputElement>('input')!;
    const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
    act(() => {
      setter.call(input, 'zzz');
      input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    expect(dom.querySelector('.palette-empty')?.textContent).toContain('No matching command');
  });
});

describe('CommandPalette open/close focus', () => {
  function ToggleHarness({ items }: { items: Command[] }) {
    const [open, setOpen] = useState(false);
    return <>
      <button type="button" onClick={() => setOpen(true)}>Open palette</button>
      {open && <CommandPalette open onClose={() => setOpen(false)} commands={items} />}
    </>;
  }

  it('moves keyboard focus into the input when opened and restores the trigger on close', () => {
    const dom = render(<ToggleHarness items={commands} />);
    const trigger = [...dom.querySelectorAll('button')].find((b) => b.textContent === 'Open palette')!;
    act(() => { trigger.focus(); trigger.click(); });
    const input = dom.querySelector<HTMLInputElement>('input');
    expect(input).not.toBeNull();
    expect(document.activeElement).toBe(input); // Ctrl+K must land typing in the palette
    press(input!, 'Escape');
    expect(dom.querySelector('input[aria-label="Search commands"]')).toBeNull();
    expect(document.activeElement).toBe(trigger); // focus restored to the opener
  });
});
