import { humanizeAnalyzerError, isMissingToolMessage } from '../../lib/format';

/** How many chips a growing rail shows before collapsing its tail. Seven fills
 *  a row on the 1440px report toolbar with the label and count still legible;
 *  eight started wrapping the tail onto a second line. */
export const RAIL_LEAD = 7;

/** The top `limit` entries by `weight`, with `selected` promoted into the rail
 *  if it fell outside. Ties keep their existing order, so the rail does not
 *  reshuffle between renders when counts are equal. */
export function leadingWithSelection(
  entries: string[],
  selected: string | undefined,
  weight: (entry: string) => number,
  limit: number,
): string[] {
  if (entries.length <= limit) return entries;
  const ranked = [...entries].sort((a, b) => weight(b) - weight(a));
  const lead = ranked.slice(0, limit);
  // Promotion trades the last visible slot, not an appended one: a chip past
  // the limit would just recreate the wrap this is meant to remove.
  if (selected && entries.includes(selected) && !lead.includes(selected)) lead[lead.length - 1] = selected;
  return entries.filter((entry) => lead.includes(entry));
}

/** Seven analyzers failing for the same reason read as one line, not seven:
 *  "Ruff, Biome, Gitleaks — Not installed on this computer." */
export function groupAnalyzerWarnings(warnings: string[]) {
  const groups = new Map<string, { key: string; reason: string; tools: string[]; raw: string[]; missing: boolean }>();
  for (const warning of warnings) {
    const text = humanizeAnalyzerError(warning);
    const split = /^([^:]{1,40}): (.+)$/.exec(text);
    const tool = split && !/\s{2,}/.test(split[1]) ? split[1] : null;
    const reason = tool ? split![2] : text;
    const missing = Boolean(tool) && isMissingToolMessage(reason);
    const key = missing ? 'missing' : tool ? `t:${reason}` : `r:${text}`;
    const group = groups.get(key) ?? { key, reason, tools: [], raw: [], missing };
    if (tool && !group.tools.includes(tool)) group.tools.push(tool);
    group.raw.push(warning);
    groups.set(key, group);
  }
  return [...groups.values()];
}
