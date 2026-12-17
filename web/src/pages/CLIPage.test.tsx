import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { CLIPage } from './CLIPage';

declare global {
  var IS_REACT_ACT_ENVIRONMENT: boolean | undefined;
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let root: Root;

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
}

function metaMock() {
  return vi.fn((input: string) => {
    if (input.endsWith('/meta')) return Promise.resolve(json({ version: '0.19.0', api_version: 'v1', os: 'windows', architecture: 'amd64' }));
    return Promise.resolve(json({}));
  });
}

async function renderPage() {
  vi.stubGlobal('fetch', metaMock());
  const host = document.createElement('div');
  document.body.append(host);
  root = createRoot(host);
  await act(async () => { root.render(<CLIPage />); });
  await act(async () => { await Promise.resolve(); await Promise.resolve(); });
  return host;
}

function stubClipboard() {
  const writeText = vi.fn((_text: string) => Promise.resolve(true));
  Object.defineProperty(window.navigator, 'clipboard', { value: { writeText }, configurable: true });
  return writeText;
}

function commandNavItem(host: HTMLElement, label: string) {
  return [...host.querySelectorAll<HTMLButtonElement>('.cli-nav-item')].find((button) => button.textContent === label);
}

function commandDetail(host: HTMLElement) {
  return host.querySelector<HTMLElement>('article.cli-detail');
}

function setInputValue(input: HTMLInputElement, value: string) {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')!.set!;
  setter.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
  input.dispatchEvent(new Event('change', { bubbles: true }));
}

async function openCommandBuilder(host: HTMLElement) {
  const builderTab = [...host.querySelectorAll('button.tab')].find((button) => button.textContent?.includes('Builder')) as HTMLButtonElement;
  expect(builderTab).toBeInstanceOf(HTMLButtonElement);
  await act(async () => { builderTab.click(); });
}

afterEach(() => {
  if (root) {
    act(() => { root.unmount(); });
  }
  document.body.innerHTML = '';
  vi.restoreAllMocks();
});

describe('CLIPage', () => {
  it('keeps tab focus, selection and the visible panel together', async () => {
    const host = await renderPage();
    const tabs = host.querySelectorAll<HTMLElement>('[role="tab"]');
    expect(tabs).toHaveLength(4);
    tabs[0].focus();
    for (const [key, index] of [['ArrowLeft', 3], ['ArrowRight', 0], ['End', 3], ['Home', 0]] as const) {
      act(() => { document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true })); });
      expect(document.activeElement).toBe(tabs[index]);
      expect(tabs[index].getAttribute('aria-selected')).toBe('true');
      expect(host.querySelector('[role="tabpanel"]')?.id).toBe(tabs[index].getAttribute('aria-controls'));
    }
  });

  it('opens on a single copyable synopsis with the guide in its own tab', async () => {
    const host = await renderPage();
    expect(host.querySelector('h1')?.textContent).toBe('bluntcode scan');
    expect(host.querySelectorAll('[title="Copy synopsis"]')).toHaveLength(1);
    expect(host.querySelector('.cli-start')).toBeNull();
    expect(host.textContent).toContain('Reference');
    expect(host.textContent).toContain('CI/CD');
    expect(host.textContent).toContain('Builder');
    expect(host.textContent).toContain('bluntcode scan');
  });

  it('shares selection between the compact picker and desktop index and restores it after clearing', async () => {
    const host = await renderPage();
    const picker = host.querySelector<HTMLSelectElement>('.cli-picker')!;
    await act(async () => {
      picker.value = 'report';
      picker.dispatchEvent(new Event('change', { bubbles: true }));
    });
    expect(host.querySelector('.cli-nav-item[aria-current]')?.textContent).toBe('report');
    const input = host.querySelector<HTMLInputElement>('.cli-search-input')!;
    await act(async () => setInputValue(input, 'no-matching-command'));
    expect(host.querySelector('[role="status"]')?.textContent).toContain('No matches');
    expect(commandDetail(host)).toBeNull();
    await act(async () => host.querySelector<HTMLButtonElement>('.cli-search-clear')!.click());
    expect(commandDetail(host)?.id).toBe('report');
  });

  it('filters commands by search input', async () => {
    const host = await renderPage();
    const input = host.querySelector('input[placeholder*="Search commands"]') as HTMLInputElement;
    expect(input).not.toBeNull();

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'pentest');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });

    const navItems = [...host.querySelectorAll<HTMLButtonElement>('.cli-nav-item')];
    expect(navItems.map((button) => button.textContent)).toEqual(['scan', 'workspace', 'pentest']);
    expect(host.querySelector('.cli-cmd-title')?.textContent).toBe('bluntcode scan'); // the current pick survives while it still matches

    await act(async () => { commandNavItem(host, 'pentest')!.click(); });
    expect(host.querySelector('.cli-cmd-title')?.textContent).toBe('bluntcode pentest');
  });

  it('switches to CI/CD tab and shows GitHub Actions workflow', async () => {
    const host = await renderPage();
    const tabs = Array.from(host.querySelectorAll('button.tab')) as HTMLButtonElement[];
    const ciTab = tabs.find((b) => b.textContent?.includes('CI/CD'));
    expect(ciTab).toBeInstanceOf(HTMLElement);

    await act(async () => {
      ciTab!.click();
    });

    expect(host.textContent).toContain('GitHub Actions with SARIF Code Scanning');
    expect(host.textContent).toContain('Git Pre-Commit Hook');
    expect(host.textContent).toContain('upload-sarif');
  });

  it('renders the GitHub Actions recipe with PowerShell paths and line continuations intact', async () => {
    const host = await renderPage();
    const tabs = Array.from(host.querySelectorAll('button.tab')) as HTMLButtonElement[];
    const ciTab = tabs.find((b) => b.textContent?.includes('CI/CD'));

    await act(async () => {
      ciTab!.click();
    });

    // First pre block in the CI tab is the GitHub Actions workflow.
    const code = host.querySelector('pre.cli-code-pre code')?.textContent ?? '';
    // Template-literal escapes previously swallowed these backslashes.
    expect(code).toContain('.\\install.ps1 -SkipBrowser');
    expect(code).toContain('$env:LOCALAPPDATA\\Programs\\BluntCode');
    expect(code).toMatch(
      /run: \|\s+bluntcode scan \. \\[\s\S]+--profile standard \\[\s\S]+--fail-on high\+ \\[\s\S]+--format sarif \\[\s\S]+--output bluntcode-results\.sarif/,
    );
    // The four `\` shell line-continuations must survive with their newlines.
    expect(code.match(/\\\n/g)?.length).toBe(4);
  });

  it('documents the prune command with its --keep flag', async () => {
    const host = await renderPage();
    const input = host.querySelector('input[placeholder*="Search commands"]') as HTMLInputElement;

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'prune');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });

    expect(host.textContent).toContain('bluntcode prune');
    expect(host.textContent).toContain('--keep');
    expect(host.textContent).toContain('Running scans are never deleted');
  });

  it('documents risk grading honestly: unbounded weighted score with A–D grade bands, not a fake 0-100 scale', async () => {
    const host = await renderPage();
    const input = host.querySelector('input[placeholder*="Search commands"]') as HTMLInputElement;

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'risk');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });

    // Real weighted sums are unbounded (scores run 900+); the docs must state
    // the actual grade bands instead of implying a 0-100 percentage scale.
    expect(host.textContent).toContain('weighted risk score (unbounded) with letter grades A–D (A 0–4, B 5–19, C 20–49, D 50+)');
    expect(host.textContent).not.toContain('(0-100)');
  });

  it('associates Builder labels with their controls', async () => {
    const host = await renderPage();
    const tabs = Array.from(host.querySelectorAll('button.tab')) as HTMLButtonElement[];
    const builderTab = tabs.find((b) => b.textContent?.includes('Builder'));

    await act(async () => {
      builderTab!.click();
    });

    const labeledControls = ['builder-target', 'builder-profile', 'builder-fail-on', 'builder-format', 'builder-output'];
    for (const id of labeledControls) {
      const control = host.querySelector(`#${id}`) as (HTMLInputElement | HTMLSelectElement) | null;
      expect(control, `missing #${id}`).not.toBeNull();
      const label = [...host.querySelectorAll('label')].find((l) => l.htmlFor === id);
      expect(label, `label for #${id} not associated`).toBeInstanceOf(HTMLElement);
      expect(control!.labels).toContain(label!);
    }
  });

  it('switches to Builder and generates custom command', async () => {
    const host = await renderPage();
    const tabs = Array.from(host.querySelectorAll('button.tab')) as HTMLButtonElement[];
    const builderTab = tabs.find((b) => b.textContent?.includes('Builder'));
    expect(builderTab).toBeInstanceOf(HTMLElement);

    await act(async () => {
      builderTab!.click();
    });

    expect(host.querySelector('#cli-panel-builder')?.getAttribute('aria-labelledby')).toBe('cli-tab-builder');
    expect(host.querySelector('[aria-label="Generated command"]')).not.toBeNull();

    const targetInput = host.querySelector('input[value="."]') as HTMLInputElement;
    expect(targetInput).not.toBeNull();

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(targetInput, 'src/api');
      targetInput.dispatchEvent(new Event('input', { bubbles: true }));
      targetInput.dispatchEvent(new Event('change', { bubbles: true }));
    });

    expect(host.textContent).toContain('bluntcode scan src/api');
  });

  it('quotes spaced target and output paths as single shell arguments in the generated command', async () => {
    const host = await renderPage();
    await openCommandBuilder(host);

    const targetInput = host.querySelector<HTMLInputElement>('#builder-target')!;
    const outputInput = host.querySelector<HTMLInputElement>('#builder-output')!;
    await act(async () => {
      setInputValue(targetInput, 'C:\\Users\\Devin Wilson\\my project');
      setInputValue(outputInput, 'reports\\audit results.sarif');
    });

    expect(host.querySelector('.cli-generated-code')?.textContent).toContain('"C:\\Users\\Devin Wilson\\my project"');
    expect(host.querySelector('.cli-generated-code')?.textContent).toContain('--output "reports\\audit results.sarif"');
  });

  it('shows an inline error and disables copy when builder input cannot be copied safely', async () => {
    const host = await renderPage();
    await openCommandBuilder(host);

    const targetInput = host.querySelector<HTMLInputElement>('#builder-target')!;
    await act(async () => {
      setInputValue(targetInput, 'src$(whoami)');
    });

    expect(host.querySelector('#builder-target-error')?.textContent).toMatch(/cannot contain/);
    expect(host.querySelector('.cli-generated-code')?.textContent).toBe('Fix the highlighted input before copying this command.');
    const copyButton = host.querySelector<HTMLButtonElement>('.cli-generated-box button');
    expect(copyButton?.disabled).toBe(true);
  });

  it('copies command on button click', async () => {
    const writeText = stubClipboard();
    const host = await renderPage();
    const copyBtn = host.querySelector('button[title="Copy synopsis"]') as HTMLButtonElement;
    expect(copyBtn).not.toBeNull();

    await act(async () => {
      copyBtn.click();
    });

    expect(writeText).toHaveBeenCalled();
  });

  it('renders with theme-compliant classes in both dark and light modes without hardcoded colors', async () => {
    document.documentElement.setAttribute('data-theme', 'dark');
    const darkHost = await renderPage();
    expect(darkHost.querySelector('.cli-page')).not.toBeNull();
    expect(darkHost.querySelector('.cli-detail')).not.toBeNull();
    expect(darkHost.querySelector('.cli-command-card')).not.toBeNull();
    expect(darkHost.querySelector('.cli-terminal-box')).not.toBeNull();

    // Verify no elements carry hardcoded #fff, #1e1e1e, or rgba inline background colors
    const elementsWithInlineBg = Array.from(darkHost.querySelectorAll('[style*="background"]'));
    const hardcodedBgs = elementsWithInlineBg.filter((el) => {
      const s = el.getAttribute('style') || '';
      return s.includes('#fff') || s.includes('#1e1e1e') || s.includes('rgba(0,0,0');
    });
    expect(hardcodedBgs).toHaveLength(0);

    document.documentElement.setAttribute('data-theme', 'light');
  });

  it('documents the clean command and tools uninstall subcommand', async () => {
    const host = await renderPage();
    const input = host.querySelector('input[placeholder*="Search commands"]') as HTMLInputElement;

    // Search for clean
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'clean');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });
    await act(async () => { commandNavItem(host, 'clean')!.click(); });
    expect(commandDetail(host)?.textContent).toContain('bluntcode clean');
    expect(commandDetail(host)?.textContent).toContain('--vacuum');
    expect(commandDetail(host)?.textContent).toContain('--cache');

    // Search for tools
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'tools');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });
    await act(async () => { commandNavItem(host, 'tools')!.click(); });
    expect(commandDetail(host)?.textContent).toContain('bluntcode tools');
    expect(commandDetail(host)?.textContent).toContain('uninstall');
  });

  it('uses the command index to open a target command', async () => {
    const host = await renderPage();
    expect(host.querySelector('.cli-nav')?.getAttribute('aria-label')).toBe('Command index');
    expect(commandNavItem(host, 'scan')).toBeInstanceOf(HTMLElement);

    await act(async () => { commandNavItem(host, 'pentest')!.click(); });
    expect(commandDetail(host)?.id).toBe('pentest');
    expect(host.querySelector('.cli-cmd-title')?.textContent).toBe('bluntcode pentest');
  });

  it('clears search when clear button is clicked', async () => {
    const host = await renderPage();
    const input = host.querySelector('input[placeholder*="Search commands"]') as HTMLInputElement;

    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value')?.set;
      setter?.call(input, 'doctor');
      input.dispatchEvent(new Event('input', { bubbles: true }));
      input.dispatchEvent(new Event('change', { bubbles: true }));
    });

    expect(host.textContent).toContain('bluntcode doctor');
    expect(host.textContent).not.toContain('bluntcode tools');

    const clearBtn = host.querySelector('.cli-search-clear') as HTMLButtonElement | null;
    expect(clearBtn).not.toBeNull();

    await act(async () => {
      clearBtn?.click();
    });

    expect(input.value).toBe('');
    expect(commandNavItem(host, 'tools')).toBeInstanceOf(HTMLElement);
    expect(host.querySelector('.cli-cmd-title')?.textContent).toBe('bluntcode scan');

    await act(async () => { commandNavItem(host, 'tools')!.click(); });
    expect(host.querySelector('.cli-cmd-title')?.textContent).toBe('bluntcode tools');
  });

  it('applies workflow presets in Builder', async () => {
    const host = await renderPage();
    const tabs = Array.from(host.querySelectorAll('button.tab')) as HTMLButtonElement[];
    const builderTab = tabs.find((b) => b.textContent?.includes('Builder'));

    await act(async () => {
      builderTab!.click();
    });

    expect(host.querySelector('[aria-label="Presets"]')).not.toBeNull();
    const fastLintBtn = Array.from(host.querySelectorAll('.cli-preset-btn')).find((b) =>
      b.textContent?.includes('Quick lint'),
    ) as HTMLButtonElement | undefined;
    expect(fastLintBtn).toBeInstanceOf(HTMLElement);

    await act(async () => {
      fastLintBtn!.click();
    });

    expect(host.textContent).toContain('bluntcode scan . --profile quick --incremental --quiet');
  });

  it('copies command from start here section', async () => {
    const writeText = stubClipboard();
    const host = await renderPage();
    await act(async () => { host.querySelector<HTMLButtonElement>('#cli-tab-guide')!.click(); });
    const miniCopyBtn = host.querySelector('.cli-mini-copy') as HTMLButtonElement | null;
    expect(miniCopyBtn).not.toBeNull();

    await act(async () => {
      miniCopyBtn?.click();
    });

    expect(writeText).toHaveBeenCalledWith('bluntcode scan .');
  });
});
