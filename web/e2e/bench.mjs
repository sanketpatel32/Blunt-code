// Reproducible, local-only timings. The scan and build are outside the timed loop.
import assert from 'node:assert/strict';
import { writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { withApp } from './isolated.mjs';

function prepare(project, scan) {
  const keys = Array.from({ length: 120 }, (_, i) => '"key' + i + '":1,"key' + i + '":2');
  const contents = '{\n' + keys.join(',\n') + '\n}';
  for (let i = 1; i <= 80; i++) writeFileSync(join(project, 'items' + i + '.json'), contents);
  scan();
  return scan();
}

await withApp(prepare, async (url, _project, scanId) => {
  const token = new URLSearchParams(url.hash.slice(1)).get('token');
  assert.ok(token, 'Missing local sign-in token');
  const headers = { Authorization: 'Bearer ' + token };
  const active = 'findings?status=new%2Cpersistent&view=';
  const requests = {
    groups: active + 'groups',
    queue: active + 'rows&page=1&page_size=50&sort=severity&order=desc',
    report: 'report?view=summary',
  };
  const timings = { groups: [], queue: [], report: [] };
  for (let round = -3; round < 15; round++) {
    for (const [name, query] of Object.entries(requests)) {
      const start = performance.now();
      const response = await fetch(url.origin + '/api/v1/scans/' + scanId + '/' + query, { headers });
      const data = await response.json();
      const elapsed = performance.now() - start;
      assert.equal(response.status, 200);
      assert.equal(name === 'report' ? data.status_counts.persistent : data.total, 9600);
      if (name === 'groups') assert.equal(data.groups[0].count, 9600);
      if (name === 'queue') assert.equal(data.items.length, 50);
      if (round >= 0) timings[name].push(elapsed);
    }
  }
  console.log('9,600 findings · 3 warmups · 15 requests per view, including JSON decoding');
  for (const [name, values] of Object.entries(timings)) {
    values.sort((a, b) => a - b);
    console.log(name, 'median', values[7].toFixed(1), 'ms · p90', values[13].toFixed(1), 'ms');
  }
});
