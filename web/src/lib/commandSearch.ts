import type { ReactNode } from 'react';

export type Command = {
  id: string;
  label: string;
  keywords?: string;
  hint?: string;
  icon?: ReactNode;
  group?: string;
  run: () => void;
};

/** True when every character of query appears in haystack in order, gaps
 *  allowed: the fuzzy fallback that lets "sttngs" find "Settings". */
function isSubsequence(query: string, haystack: string): boolean {
  let at = 0;
  for (const char of query) {
    at = haystack.indexOf(char, at);
    if (at === -1) return false;
    at += 1;
  }
  return true;
}

/** Exact/substring matches first, subsequence (fuzzy) matches after; all
 *  case-insensitive and ranked within their tier by input order. */
export function filterCommands(commands: Command[], query: string): Command[] {
  const q = query.trim().toLowerCase();
  if (!q) return commands;
  const starts: Command[] = [];
  const includes: Command[] = [];
  const fuzzy: Command[] = [];
  for (const command of commands) {
    const haystack = `${command.label} ${command.keywords ?? ''}`.toLowerCase();
    if (command.label.toLowerCase().startsWith(q)) starts.push(command);
    else if (haystack.includes(q)) includes.push(command);
    else if (isSubsequence(q, haystack)) fuzzy.push(command);
  }
  return [...starts, ...includes, ...fuzzy];
}
