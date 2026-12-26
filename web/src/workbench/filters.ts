export const priorities = ['critical', 'high', 'medium', 'low', 'info'] as const;
export const fields = ['q', 'severity', 'path', 'rule', 'analyzer', 'category', 'diff_class', 'missing_rule'];
export type Preset = { name: string; query: string };
export const storageKey = (workspace: string, diff: boolean) =>
  'blunt.filters.' + workspace + (diff ? '.changes' : '.full');

export function clearSavedFilters(workspace: string) {
  try {
    localStorage.removeItem(storageKey(workspace, false));
    localStorage.removeItem(storageKey(workspace, true));
  } catch {
    /* Storage may be disabled. */
  }
}

export function presets(key: string): Preset[] {
  try {
    const stored = JSON.parse(localStorage.getItem(key) ?? '[]');
    return Array.isArray(stored)
      ? stored
          .filter((p) => typeof p?.name === 'string' && typeof p.query === 'string' && p.name.length <= 48)
          .slice(0, 12)
      : [];
  } catch {
    return [];
  }
}

export function clean(params: URLSearchParams, diff: boolean) {
  const next = new URLSearchParams();
  for (const [key, value] of params) {
    if (!value.trim() || (key === 'status' && (diff || value === 'new,persistent'))) continue;
    if ((!diff && key === 'diff_class') || (!fields.includes(key) && key !== 'status')) continue;
    next.set(key, value.trim());
  }
  if (next.has('rule')) next.delete('missing_rule');
  return next;
}
