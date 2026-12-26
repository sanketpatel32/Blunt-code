// Run against an isolated app with the embedded UI. No personal token or existing workspace needed.
import assert from 'node:assert/strict';
import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdirSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { createInterface } from 'node:readline';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright';
import AxeBuilder from '@axe-core/playwright';

const root = fileURLToPath(new URL('../../', import.meta.url));
const temp = mkdtempSync(join(tmpdir(), 'blunt-smoke-'));
const project = join(temp, 'sample-project');
// Linux creates a "bluntcode" directory under XDG_DATA_HOME, just like the binary name.
const data = join(temp, 'data');
const exe = join(temp, process.platform === 'win32' ? 'bluntcode.exe' : 'bluntcode');
let app, browser;

async function start() {
  execFileSync('go', ['build', '-o', exe, './cmd/bluntcode'], { cwd: root });
  app = spawn(exe, ['--port', '0', '--no-browser'], {
    cwd: temp,
    env: { ...process.env, LOCALAPPDATA: data, XDG_DATA_HOME: data },
    stdio: ['ignore', 'pipe', 'inherit'],
  });
  const lines = createInterface({ input: app.stdout });
  const timeout = setTimeout(() => app.kill(), 30000);
  try {
    for await (const line of lines) {
      if (line.startsWith('Sign in: http://127.0.0.1:')) return new URL(line.slice(9));
    }
    throw Error('Isolated app did not start on loopback');
  } finally {
    clearTimeout(timeout);
  }
}

try {
  mkdirSync(data);
  mkdirSync(project);
  for (const file of ['alpha', 'beta', 'gamma']) {
    writeFileSync(join(project, file + '.json'), '{"count":1,"count":2}\n');
  }
  const url = await start();
  browser = await chromium.launch();
  const context = await browser.newContext({ colorScheme: 'light', reducedMotion: 'reduce' });
  const page = await context.newPage();
  page.setDefaultTimeout(8000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const button = name => page.getByRole('button', { name, exact: true });
  const click = name => button(name).click();
  const wait = selector => page.locator(selector).first().waitFor();
  const key = name => page.keyboard.press(name);
  const audit = async label => {
    const { violations } = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa']).analyze();
    assert.deepEqual(violations.map(v => [v.id, v.nodes.slice(0, 3).map(n => n.target)]), [], label);
    console.log('Passed accessibility checks on', label);
  };
  const resize = async width => {
    await page.setViewportSize({ width, height: 850 });
    await page.evaluate(() => document.fonts.ready);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width, 'horizontal overflow');
  };

  // Keep the ephemeral sign-in fragment out of navigation failure logs.
  await page.goto(url.href).catch(() => { throw Error('Could not load the isolated app'); });
  await button('Open folder').waitFor();
  await audit('empty library');
  await click('Open folder');
  await page.getByLabel('Folder path').fill(join(project, 'missing'));
  await click('Add project');
  await page.getByRole('alert').waitFor();
  await page.getByLabel('Folder path').fill(project);
  await click('Add project');
  await click('Scan project');
  await click('Local');
  await click('Start scan');
  await button('Review issues').waitFor({ timeout: 30000 });
  await audit('scan results');
  await click('Review issues');
  await wait('.item:nth-of-type(3)');
  const rows = page.locator('.queue-list .item');
  assert.equal(await rows.count(), 3);
  await wait('.inspector .code');
  await audit('review queue');
  await key('j');
  await wait('.item:nth-of-type(2)[aria-current=true]');
  await key('k');
  await wait('.item:nth-of-type(1)[aria-current=true]');
  for (const decision of ['r', 'n', 's']) {
    await key(decision);
    await wait('progress[value="1"]');
    await click('Undo');
    await wait('progress[value="0"]');
  }
  await key('r');
  await key('s');
  await wait('progress[value="2"]');
  await key('Control+z');
  await wait('progress[value="1"]');
  await key('Control+Shift+z');
  await wait('progress[value="2"]');
  await click('Undo');
  await click('Undo');
  await wait('progress[value="0"]');
  await click('Filter');
  await page.getByLabel('File path contains').fill('beta.json');
  await page.getByLabel('Rule ID').fill('duplicate-json-key');
  await page.getByText('Save this filter', { exact: true }).click();
  await page.getByLabel('Filter name').fill('Beta only');
  await click('Save');
  await button('Beta only').waitFor();
  await audit('saved filters');
  await click('Apply');
  await page.getByText(/1 match ·/).waitFor();
  await wait('.item');
  assert.equal(await rows.count(), 1);
  assert.match(await rows.first().innerText(), /beta\.json/);
  await click('Clear filters');
  await wait('.item:nth-of-type(3)');
  await click('Dark mode');
  await page.reload();
  await button('Light mode').waitFor();
  await click('Review issues');
  await wait('.item:nth-of-type(3)');
  await audit('dark review queue');
  await click('Filter');
  await click('Beta only');
  await page.getByText(/1 match ·/).waitFor();
  await wait('.item');
  assert.equal(await rows.count(), 1);
  await click('Clear filters');
  await wait('.item:nth-of-type(3)');
  for (const width of [1920, 1024, 768, 390, 320]) await resize(width);
  await page.locator('.queue-back button').click();
  await rows.first().click();
  await wait('.inspector');
  await page.locator('.queue-back button').click();
  await rows.first().waitFor();
  await resize(1366);
  writeFileSync(join(project, 'beta.json'), '{"count":1}\n');
  writeFileSync(join(project, 'build.yaml'), 'jobs:\n  build: one\n  build: two\n');
  await click('Scan project');
  await click('Local');
  await click('Start scan');
  await button('1 fixed').waitFor({ timeout: 30000 });
  await click('1 fixed');
  await page.locator('.change-path').filter({ hasText: 'beta.json' }).waitFor();
  await audit('scan comparison');
  await resize(320);
  await page.getByRole('button', { name: /1 New/i }).click();
  await page.locator('.change-path').filter({ hasText: 'build.yaml' }).waitFor();
  await key('Escape');
  await resize(1366);
  await click('History');
  await page.getByRole('dialog').waitFor();
  await key('Escape');
  await click('Projects');
  await click('Pin sample-project');
  await page.reload();
  await wait('.pins button');
  await audit('dark project library');
  await click('Last checked, sort projects');
  await page.getByRole('menuitemradio', { name: 'Name' }).click();
  await button('Name, sort projects').waitFor();
  await click('Light mode');
  await audit('light project library');
  await key('Control+k');
  await wait('#project-search:focus');
  await page.keyboard.type('no-match');
  assert.equal(await button('Pin sample-project').count(), 0);
  await click('Clear search');
  await button('Pin sample-project').waitFor();
  for (const name of ['Manage tools', 'Settings', 'CLI reference']) {
    await click(name);
    await page.getByRole('dialog').waitFor();
    await resize(320);
    await key('Escape');
    await resize(1366);
  }
  assert.deepEqual(errors, []);
  console.log('Workbench smoke passed');
} finally {
  await browser?.close();
  if (app && app.exitCode === null && !app.signalCode) {
    const closed = once(app, 'exit');
    app.kill();
    await closed;
  }
  rmSync(temp, { recursive: true, force: true, maxRetries: 4 });
}
