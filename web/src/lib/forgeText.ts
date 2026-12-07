/**
 * PR titles, authors and branch names come from GitHub or Bitbucket, so anyone
 * who can open a pull request controls them. React already escapes markup;
 * this strips what escaping does not: control characters and invisible
 * format characters (bidi overrides, isolates, zero-width marks) that can
 * make "evil.exe" read as "exe.live" or hide text. Same set the CLI's
 * terminalSafe removes. The result is rendered as plain text, never as HTML
 * or Markdown.
 */
export function forgeText(value: string | null | undefined): string {
  return (value ?? '').replace(/[\p{Cc}\p{Cf}\u2028\u2029]/gu, '');
}

const FORGE_ORIGINS = new Set(['https://github.com', 'https://bitbucket.org']);

/** A forge-supplied link, kept only when it parses to an https GitHub or
 *  Bitbucket origin; anything else (javascript:, lookalike hosts) is dropped. */
export function safeForgeUrl(value: string | null | undefined): string | undefined {
  if (!value) return undefined;
  try {
    const url = new URL(value);
    return FORGE_ORIGINS.has(url.origin) ? url.href : undefined;
  } catch {
    return undefined;
  }
}
