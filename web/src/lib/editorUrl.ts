import type { Finding } from '../types';

export function editorUrl(root: string | undefined, finding: Finding) {
  if (!root || !finding.relative_path) return;
  const absolute = root.replaceAll('\\', '/');
  const base = absolute.replace(/\/+$/, '');
  const rel = finding.relative_path.replaceAll('\\', '/');
  if (
    !/^(?:[a-z]:\/|\/(?!\/))/i.test(absolute) ||
    rel.startsWith('/') ||
    rel.includes(':') ||
    rel.split('/').some((segment) => !segment || segment === '.' || segment === '..')
  )
    return;
  const path = (base + '/' + rel)
    .split('/')
    .map((part) => (/^[a-z]:$/i.test(part) ? part : encodeURIComponent(part)))
    .join('/');
  const line = finding.start_line ? ':' + finding.start_line : '';
  return 'vscode://file' + (path.startsWith('/') ? '' : '/') + path + line;
}
