import { readFileSync } from 'node:fs';
// Check the same sRGB variables used by the Windows frontend.
function linear(hex) {
  return hex.match(/[\da-f]{2}/gi).map((pair) => {
    const v = parseInt(pair, 16) / 255;
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  });
}
function luminance([r, g, b]) {
  // linear sRGB already; clamp then ITU-R BT.709 weights
  const cl = (x) => Math.min(1, Math.max(0, x));
  return 0.2126 * cl(r) + 0.7152 * cl(g) + 0.0722 * cl(b);
}
function ratio(L1, L2) {
  const a = luminance(L1);
  const b = luminance(L2);
  const hi = Math.max(a, b);
  const lo = Math.min(a, b);
  return (hi + 0.05) / (lo + 0.05);
}

const css = readFileSync(new URL('../src/workbench/app.css', import.meta.url), 'utf8');
function palette(block) {
  return Object.fromEntries(
    [...block.matchAll(/--([\w-]+):\s*(#[0-9a-f]{6});/gi)].map(([, name, hex]) => [name, linear(hex)]),
  );
}
const [dark, light] = css.split(":root[data-theme='light']");
let failures = 0;
function check(name, bg, fg, min = 4.5) {
  const r = ratio(bg, fg);
  const pass = r >= min;
  if (!pass) failures++;
  console.log(
    name.padEnd(64),
    r.toFixed(2).padStart(5),
    '  ',
    pass ? 'PASS' : 'FAIL',
    min !== 4.5 ? `(min ${min})` : '',
  );
}
console.log('pair'.padEnd(64), 'ratio   AA-normal(4.5)');

for (const [theme, colors] of [
  ['Dark', palette(dark)],
  ['Light', { ...palette(dark), ...palette(light.split('}')[0]) }],
]) {
  console.log(theme);
  for (const ink of ['text', 'secondary', 'weak', 'blue', 'amber', 'green', 'critical', 'high', 'low']) {
    for (const bg of ['bg', 'surface', 'raised', 'rail']) check(ink + ' on ' + bg, colors[bg], colors[ink]);
  }
  check('Primary action', colors.accent, linear('#ffffff'));
}
if (failures) {
  console.error(`${failures} pairing(s) below WCAG AA.`);
  process.exitCode = 1;
}
