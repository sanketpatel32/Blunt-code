import { useEffect, useState } from 'react';
import type { Finding } from '../types';
import { friendlyFindingTitle } from '../lib/format';

export const labels = { fix: 'Needs a fix', clear: 'Not an issue', skip: 'Skipped' };
export type Decision = keyof typeof labels;
export const sensitive = (f: Finding) =>
  /secret|gitleaks|credential|private[ _-]?key|password|access[ _-]?token/i.test(
    [f.analyzer_id, f.rule_id, f.title, f.category].join(' '),
  );
export const issueTitle = (f: Finding) =>
  sensitive(f)
    ? 'Possible secret in code'
    : f.title || f.rule_id
      ? friendlyFindingTitle(f)
      : f.message.split(/[.\n]/)[0] || 'Review this line';
export const priority = (s: string) => (s === 'info' ? 'Info' : s.charAt(0).toUpperCase() + s.slice(1));
export const folder = (f: Finding) =>
  f.relative_path?.replaceAll('\\', '/').split('/').slice(0, -1).join('/') || '.';
export function issueGroups(items: Finding[]) {
  const groups = new Map<string, { label: string; key: string; items: Finding[] }>();
  for (const issue of items) {
    const label = issueTitle(issue);
    const key = JSON.stringify([label, issue.analyzer_id, issue.rule_id, issue.severity, issue.diff_class]);
    if (!groups.has(key)) groups.set(key, { key, label, items: [] });
    groups.get(key)!.items.push(issue);
  }
  return Array.from(groups.values());
}

// Keep only opaque finding IDs and choices. A review never suppresses a future result.
function read(key: string) {
  try {
    const rows = JSON.parse(sessionStorage.getItem(key) ?? '[]') as [string, Decision][];
    return new Map(rows.filter(([id, value]) => typeof id === 'string' && Object.hasOwn(labels, value)));
  } catch {
    return new Map<string, Decision>();
  }
}
export function useDecisions(scanId: string) {
  const key = 'blunt.review.' + scanId;
  const [marks, set] = useState(() => read(key));
  const [last, remember] = useState<{ before: Map<string, Decision>; id: string; message: string }>();
  useEffect(() => {
    try {
      sessionStorage.setItem(key, JSON.stringify([...marks]));
    } catch {
      /* Memory only */
    }
  }, [key, marks]);
  function mark(rows: Finding[], value: Decision) {
    if (!rows.length) return;
    const next = new Map(marks);
    rows.forEach((row) => next.set(row.id, value));
    remember({
      before: marks,
      id: rows[0].id,
      message: rows.length === 1 ? labels[value] : rows.length + ' marked · ' + labels[value],
    });
    set(next);
    return next;
  }
  function undo() {
    if (!last) return;
    set(last.before);
    remember(undefined);
    return last.id;
  }
  return { marks, mark, last, undo, remember };
}
