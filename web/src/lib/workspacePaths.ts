import type { Workspace } from '../types';

export type RootFields = Pick<Workspace, 'root_missing' | 'root_problem' | 'root_path'>;

/** Short label for a workspace whose folder can no longer be used. */
export function rootProblemLabel(workspace: RootFields): string {
  if (workspace.root_problem === 'not_directory') return 'Not a folder';
  if (workspace.root_problem === 'unreadable') return 'Folder unreadable';
  if (workspace.root_problem === 'probe_timeout') return 'Folder unreachable';
  return 'Folder missing';
}

/** Full sentence explaining the root problem and the two ways out (restore or remove). */
export function rootProblemDescription(workspace: RootFields): string {
  const path = workspace.root_path || 'This workspace folder';
  if (workspace.root_problem === 'not_directory') return `${path} is now a file, not a folder. Restore the folder or remove this workspace.`;
  if (workspace.root_problem === 'unreadable') return `${path} cannot be read. Check its permissions or remove this workspace.`;
  if (workspace.root_problem === 'probe_timeout') return `${path} did not respond in time — the drive may be disconnected or the filesystem is hung. Check the folder is reachable, or remove this workspace.`;
  return `${path} no longer exists. Restore the folder or remove this workspace.`;
}

/** Client-side check for the one mistake the server cannot fix: a relative
 *  path means nothing to the app, which runs from its own folder. Absolute
 *  Windows (C:\\, \\\\server\\share), POSIX (/…) and home (~) paths pass. */
export function normalizeFolderPath(value: string): string {
  // Windows Explorer's "Copy as path" includes surrounding quotes; they are
  // shell quoting, not part of the folder name.
  return value.trim().replace(/^["']|["']$/g, '');
}

export function folderPathProblem(value: string): string {
  const path = normalizeFolderPath(value);
  if (/^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\') || path.startsWith('/') || path === '~' || /^~[\\/]/.test(path)) return '';
  if (/^[A-Za-z]:$/.test(path)) return `Add a backslash to scan the whole drive (${path}\\), or pick a folder on it.`;
  return 'Use the full folder path, for example C:\\Projects\\my-app, or use Browse to pick it.';
}
