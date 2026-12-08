/**
 * Opt-in report-architecture performance measurement for a RUNNING dev UI.
 *
 * Expected setup:
 *   go run ./cmd/loopback-harness -i-understand-dev-only -demo-seed -data <fresh-dir> -port 8787
 *   cd web && npm run dev -- --port 5173
 *   node e2e/report-perf-verify.mjs
 *
 * The harness is loopback-only synthetic data. This script seeds the stress
 * shape (8,000 findings), opens its scan report through the Vite dev UI, and
 * reports API payload bytes, DOM size, row window size, heap, and search
 * input-to-result latency. It exits nonzero when the architecture regressions
 * return (full report rows embedded, unbounded DOM rows, slow loopback search).
 */
import { existsSync } from 'node:fs';
import { chromium } from 'playwright';

const BASE = process.env.BASE ?? 'http://127.0.0.1:5173';
const API_TOKEN = process.env.BLUNTCODE_TOKEN ?? '';
const DEMO_TOKEN = process.env.DEMO_TOKEN ?? '';
const AUTH = API_TOKEN ? { Authorization: `Bearer ${API_TOKEN}` } : {};

async function api(page, method, path, body) {
  const headers = { ...AUTH };
  if (DEMO_TOKEN) headers['X-Bluntcode-Demo-Token'] = DEMO_TOKEN;
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  const response = await page.request.fetch(`${BASE}/api/v1${path}`, { method, headers, data: body === undefined ? undefined : JSON.stringify(body) });
  if (!response.ok()) throw new Error(`${method} ${path}: ${response.status()} ${await response.text()}`);
  return response.json();
}

function apiResources(resources) {
  return resources
    .filter((entry) => entry.name.includes('/api/v1/'))
    .map((entry) => ({
      path: new URL(entry.name).pathname + new URL(entry.name).search,
      encoded: entry.encodedBodySize ?? 0,
      decoded: entry.decodedBodySize ?? 0,
      transfer: entry.transferSize ?? 0,
      duration: Math.round(entry.duration * 10) / 10,
    }));
}

async function main() {
  const systemChrome = ['C:/Program Files/Google/Chrome/Application/chrome.exe', 'C:/Program Files (x86)/Microsoft/Edge/Application/msedge.exe', 'C:/Program Files/Microsoft/Edge/Application/msedge.exe'].find((path) => existsSync(path));
  const browser = await chromium.launch(systemChrome ? { executablePath: systemChrome } : {});
  const context = await browser.newContext();
  const page = await context.newPage();
  if (API_TOKEN) await page.goto(`${BASE}/#token=${API_TOKEN}`, { waitUntil: 'domcontentloaded' });

  const seed = await api(page, 'POST', '/system/seed-demo', { preset: 'stress' });
  const workspaceId = seed.workspace_ids?.[0];
  if (!workspaceId) throw new Error(`stress seed returned no workspace id: ${JSON.stringify(seed)}`);
  const scanList = await api(page, 'GET', `/workspaces/${encodeURIComponent(workspaceId)}/scans`);
  const scans = Array.isArray(scanList) ? scanList : scanList.items ?? scanList.scans ?? [];
  const scan = scans.filter((item) => item.state === 'completed').sort((a, b) => (b.total_findings ?? 0) - (a.total_findings ?? 0))[0];
  if (!scan?.id) throw new Error(`stress seed returned no completed scan: ${JSON.stringify(scanList).slice(0, 500)}`);

  await page.goto('about:blank');
  await page.evaluate(() => performance.clearResourceTimings()).catch(() => {});
  await page.goto(`${BASE}/scans/${scan.id}`, { waitUntil: 'domcontentloaded', timeout: 60_000 });
  await page.locator('.findings-table tbody tr[data-index]').first().waitFor({ state: 'visible', timeout: 30_000 });
  await page.waitForLoadState('networkidle', { timeout: 30_000 }).catch(() => {});

  const initial = await page.evaluate(() => ({
    domNodes: document.getElementsByTagName('*').length,
    rowNodes: document.querySelectorAll('.findings-table tbody tr[data-index]').length,
    spacerNodes: document.querySelectorAll('.findings-table tbody tr.virtual-spacer').length,
    heapBytes: performance.memory?.usedJSHeapSize ?? 0,
    resources: performance.getEntriesByType('resource').map((entry) => ({
      name: entry.name,
      encodedBodySize: entry.encodedBodySize ?? 0,
      decodedBodySize: entry.decodedBodySize ?? 0,
      transferSize: entry.transferSize ?? 0,
      duration: entry.duration ?? 0,
    })),
  }));
  const initialApi = apiResources(initial.resources);
  const reportRequests = initialApi.filter((entry) => entry.path.includes('/report'));
  const findingRequests = initialApi.filter((entry) => entry.path.includes('/findings?'));
  const initialApiBytes = initialApi.reduce((sum, entry) => sum + entry.encoded, 0);

  const search = page.locator('input[placeholder="Search message, rule, or file"]');
  const started = Date.now();
  await search.fill('DEMO-0001');
  await page.waitForFunction(() => {
    const count = document.querySelector('.toolbar-result-count strong')?.textContent;
    return count && count !== '8000' && document.querySelector('.findings-table tbody tr[data-index]');
  }, undefined, { timeout: 5_000 });
  const searchLatencyMs = Date.now() - started;

  const afterSearch = await page.evaluate(() => ({
    domNodes: document.getElementsByTagName('*').length,
    rowNodes: document.querySelectorAll('.findings-table tbody tr[data-index]').length,
    totalText: document.querySelector('.toolbar-result-count strong')?.textContent ?? '',
    resources: performance.getEntriesByType('resource').map((entry) => ({
      name: entry.name,
      encodedBodySize: entry.encodedBodySize ?? 0,
      decodedBodySize: entry.decodedBodySize ?? 0,
      transferSize: entry.transferSize ?? 0,
      duration: entry.duration ?? 0,
    })),
  }));
  const searchApi = apiResources(afterSearch.resources).filter((entry) => entry.path.includes('q=DEMO-0001'));

  const result = {
    scanId: scan.id,
    totalFindings: scan.total_findings,
    initial: {
      domNodes: initial.domNodes,
      rowNodes: initial.rowNodes,
      spacerNodes: initial.spacerNodes,
      heapMB: Math.round(initial.heapBytes / 1024 / 1024 * 10) / 10,
      apiEncodedBytes: initialApiBytes,
      reportRequests,
      findingRequests,
    },
    search: {
      latencyMs: searchLatencyMs,
      totalText: afterSearch.totalText,
      domNodes: afterSearch.domNodes,
      rowNodes: afterSearch.rowNodes,
      requests: searchApi,
    },
  };
  console.log(JSON.stringify(result, null, 2));

  const failures = [];
  if (reportRequests.some((entry) => !entry.path.includes('view=summary'))) failures.push('full /report was requested by the interactive UI');
  if ((reportRequests[0]?.encoded ?? 0) > 100_000) failures.push(`summary report too large: ${reportRequests[0]?.encoded}`);
  if ((findingRequests[0]?.encoded ?? 0) > 100_000) failures.push(`first findings page too large: ${findingRequests[0]?.encoded}`);
  if (initialApiBytes > 300_000) failures.push(`initial API payload too large: ${initialApiBytes}`);
  if (initial.rowNodes > 60) failures.push(`virtual window rendered too many rows: ${initial.rowNodes}`);
  if (initial.domNodes > 3_000) failures.push(`initial DOM too large: ${initial.domNodes}`);
  if (searchLatencyMs > 300) failures.push(`search latency ${searchLatencyMs}ms exceeds 300ms`);
  if (failures.length) {
    console.error('REPORT PERF CHECK FAILED:\n- ' + failures.join('\n- '));
    process.exitCode = 1;
  } else {
    console.log('REPORT PERF CHECK PASSED');
  }
  await browser.close();
}

main().catch((error) => {
  console.error(error);
  process.exit(1);
});
