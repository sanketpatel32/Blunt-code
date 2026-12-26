// Client-side sanity lint for the rule's pattern value. The rules list is a
// localStorage scratchpad (never sent to the backend), so this is intentionally
// local-only. validateYaml accepts any balanced "key: value" line, which let an
// obviously malformed pattern like "(" save cleanly and render mock findings.
// Backslash-escaped characters (e.g. `\(` matching a literal paren) are skipped.
export function lintPattern(pattern: string | undefined): string | null {
  if (!pattern) return null;
  let parenDepth = 0;
  let inBracket = false;
  let quote: '"' | "'" | null = null;
  let escaped = false;
  for (const ch of pattern) {
    if (escaped) { escaped = false; continue; }
    if (ch === '\\') { escaped = true; continue; }
    if (quote) {
      if (ch === quote) quote = null;
      continue;
    }
    if (ch === '"' || ch === "'") { quote = ch; continue; }
    if (ch === '(') parenDepth += 1;
    else if (ch === ')') parenDepth -= 1;
    else if (ch === '[') inBracket = true;
    else if (ch === ']') inBracket = false;
  }
  if (quote) return 'Pattern looks malformed: unclosed quote';
  if (parenDepth > 0) return "Pattern looks malformed: unbalanced '('";
  if (parenDepth < 0) return "Pattern looks malformed: unbalanced ')'";
  if (inBracket) return "Pattern looks malformed: unbalanced '['";
  return null;
}
