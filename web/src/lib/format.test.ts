import { describe, expect, it } from 'vitest';
import { SEVERITY_LABELS, analyzerName, compactDuration, compactRelativeTime, date, elapsed, findingFixSuggestion, formatBytes, friendlyFindingTitle, humanizeAnalyzerError, relativeTime, ruleDocsUrl, scanStateDisplay, shortFindingLocation, shortPath } from './format';

const NOW = new Date('2026-08-22T12:00:00Z').getTime();

function ago(ms: number) {
  return new Date(NOW - ms).toISOString();
}

function mediumDate(time: number) {
  return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(new Date(time));
}

describe('relativeTime', () => {
  it('keeps the missing-value fallback used by call sites', () => {
    expect(relativeTime(null, NOW)).toBe('Not analyzed yet');
    expect(relativeTime(undefined, NOW)).toBe('Not analyzed yet');
  });

  it('describes the last 45 seconds as just now', () => {
    expect(relativeTime(ago(0), NOW)).toBe('Just now');
    expect(relativeTime(ago(44_999), NOW)).toBe('Just now');
  });

  it('rounds 45 seconds and beyond up to minutes', () => {
    expect(relativeTime(ago(45_000), NOW)).toBe('1 minute ago');
    expect(relativeTime(ago(60_000), NOW)).toBe('1 minute ago');
    expect(relativeTime(ago(5 * 60_000), NOW)).toBe('5 minutes ago');
    expect(relativeTime(ago(59 * 60_000 + 59_999), NOW)).toBe('59 minutes ago');
  });

  it('uses whole hours between an hour and a day', () => {
    expect(relativeTime(ago(60 * 60_000), NOW)).toBe('1 hour ago');
    expect(relativeTime(ago(7 * 3_600_000), NOW)).toBe('7 hours ago');
    expect(relativeTime(ago(23 * 3_600_000 + 59 * 60_000), NOW)).toBe('23 hours ago');
  });

  it('names yesterday and counts days up to a week', () => {
    expect(relativeTime(ago(24 * 3_600_000), NOW)).toBe('Yesterday');
    expect(relativeTime(ago(2 * 86_400_000), NOW)).toBe('2 days ago');
    expect(relativeTime(ago(6 * 86_400_000), NOW)).toBe('6 days ago');
  });

  it('falls back to an absolute short date after a week', () => {
    const weekAgo = NOW - 7 * 86_400_000;
    expect(relativeTime(ago(7 * 86_400_000), NOW)).toBe(mediumDate(weekAgo));
    const monthsAgo = NOW - 40 * 86_400_000;
    expect(relativeTime(new Date(monthsAgo).toISOString(), NOW)).toBe(mediumDate(monthsAgo));
  });

  it('falls back to an absolute short date for future clock skew', () => {
    const future = NOW + 5 * 60_000;
    expect(relativeTime(new Date(future).toISOString(), NOW)).toBe(mediumDate(future));
  });
});

describe('compactRelativeTime', () => {
  it('uses one unbroken token for minute, hour, and day summaries', () => {
    expect(compactRelativeTime(ago(21 * 60_000), NOW)).toBe('21m ago');
    expect(compactRelativeTime(ago(7 * 3_600_000), NOW)).toBe('7h ago');
    expect(compactRelativeTime(ago(2 * 86_400_000), NOW)).toBe('2d ago');
    expect(compactRelativeTime(ago(0), NOW)).toBe('now');
  });

  it('keeps absolute and missing fallbacks aligned with relativeTime', () => {
    const weekAgo = NOW - 7 * 86_400_000;
    expect(compactRelativeTime(ago(7 * 86_400_000), NOW)).toBe(mediumDate(weekAgo));
    expect(compactRelativeTime(null, NOW)).toBe('Not analyzed yet');
  });
});

describe('compactDuration', () => {
  it('marks missing values with a dash', () => {
    expect(compactDuration()).toBe('—');
    expect(compactDuration(undefined)).toBe('—');
  });

  it('keeps sub-second scans in milliseconds', () => {
    expect(compactDuration(0)).toBe('0ms');
    expect(compactDuration(640)).toBe('640ms');
    expect(compactDuration(999)).toBe('999ms');
  });

  it('shows tenths of a second under a minute', () => {
    expect(compactDuration(1_000)).toBe('1.0s');
    expect(compactDuration(4_200)).toBe('4.2s');
    expect(compactDuration(12_340)).toBe('12.3s');
  });

  it('splits minutes and seconds under an hour', () => {
    expect(compactDuration(60_000)).toBe('1m 0s');
    expect(compactDuration(134_000)).toBe('2m 14s');
    expect(compactDuration(2_820_000)).toBe('47m 0s');
  });

  it('uses hours and minutes from an hour up', () => {
    expect(compactDuration(3_600_000)).toBe('1h 0m');
    expect(compactDuration(3_780_000)).toBe('1h 3m');
    expect(compactDuration(86_400_000)).toBe('24h 0m');
  });
});

describe('elapsed', () => {
  it('returns a dash without a start time', () => {
    expect(elapsed(null, '2026-08-22T12:00:00Z')).toBe('—');
    expect(elapsed(undefined)).toBe('—');
  });

  it('formats scan elapsed time with compact durations', () => {
    expect(elapsed('2026-08-22T12:00:00Z', '2026-08-22T12:00:00.640Z')).toBe('640ms');
    expect(elapsed('2026-08-22T12:00:00Z', '2026-08-22T12:02:14Z')).toBe('2m 14s');
  });
});

describe('date', () => {
  it('keeps the not-analyzed fallback for tooltips', () => {
    expect(date(null)).toBe('Not analyzed yet');
    expect(date(undefined)).toBe('Not analyzed yet');
  });

  it('formats a full timestamp for title attributes', () => {
    expect(date('2026-08-22T12:00:00Z')).toBe(new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date('2026-08-22T12:00:00Z')));
  });
});

describe('shortPath', () => {
  it('keeps shallow paths whole — an ellipsis must not cost more than it saves', () => {
    expect(shortPath('C:\\code\\example')).toBe('C:\\code\\example');
    expect(shortPath('/home/user/proj')).toBe('/home/user/proj');
    expect(shortPath('proj')).toBe('proj');
  });

  it('replaces deep Windows paths with their last two segments', () => {
    expect(shortPath('C:\\Users\\sanpa\\OneDrive\\Desktop\\Claire\\claire-core\\src\\Suremed_agent\\complete_prod')).toBe('…\\Suremed_agent\\complete_prod');
  });

  it('handles forward-slash paths and drive-rooted edge cases', () => {
    expect(shortPath('/a/b/c/d')).toBe('…/c/d');
    expect(shortPath('\\\\server\\share\\deep\\tree\\leaf')).toBe('…\\tree\\leaf');
    expect(shortPath('')).toBe('');
  });
});

describe('scanStateDisplay', () => {
  it('maps tones explicitly — warnings are amber, not whatever a string-includes check guessed', () => {
    expect(scanStateDisplay('completed')).toEqual({ label: 'Completed', variant: 'success' });
    expect(scanStateDisplay('completed_with_warnings')).toEqual({ label: 'Completed with warnings', variant: 'warning' });
    expect(scanStateDisplay('failed')).toEqual({ label: 'Failed', variant: 'danger' });
    expect(scanStateDisplay('cancelled')).toEqual({ label: 'Cancelled', variant: 'danger' });
    expect(scanStateDisplay('running')).toEqual({ label: 'Running', variant: 'accent' });
    expect(scanStateDisplay('queued')).toEqual({ label: 'Queued', variant: 'accent' });
  });

  it('falls back sanely for missing and unknown states', () => {
    expect(scanStateDisplay(null)).toEqual({ label: 'Ready', variant: 'outline' });
    expect(scanStateDisplay(undefined)).toEqual({ label: 'Ready', variant: 'outline' });
    expect(scanStateDisplay('some_new_state')).toEqual({ label: 'Some new state', variant: 'outline' });
  });
});

describe('shortFindingLocation', () => {
  const base = { id: 'f', analyzer_id: 'sonarqube', severity: 'high', message: 'm' };
  it('collapses deep paths to the last two segments and keeps the line suffix', () => {
    expect(shortFindingLocation({ ...base, relative_path: 'src/components/deep/nested/Widget.tsx', start_line: 12 } as never)).toBe('…/nested/Widget.tsx:12');
  });
  it('keeps shallow paths and column suffixes whole', () => {
    expect(shortFindingLocation({ ...base, relative_path: 'src/main.py', start_line: 4, start_column: 7 } as never)).toBe('src/main.py:4:7');
  });
  it('passes project-level findings through untouched', () => {
    expect(shortFindingLocation(base as never)).toBe('Project-level finding');
  });
});

describe('analyzerName', () => {
  it('maps every shipped analyzer id to a compact display name', () => {
    expect(analyzerName('sonarqube')).toBe('SonarQube');
    expect(analyzerName('gitleaks-secrets')).toBe('Gitleaks');
    expect(analyzerName('osv-dependencies')).toBe('OSV');
    expect(analyzerName('container-trivy')).toBe('Trivy');
    expect(analyzerName('iac-checkov')).toBe('Checkov');
    expect(analyzerName('license-scan')).toBe('License Scanner');
    expect(analyzerName('secrets')).toBe('Secrets');
    expect(analyzerName('pentest')).toBe('Pentest');
    expect(analyzerName('todo')).toBe('Todo Scanner');
  });
  it('maps the bare short ids the backend sometimes reports alongside the catalog ids', () => {
    expect(analyzerName('gitleaks')).toBe('Gitleaks');
    expect(analyzerName('osv')).toBe('OSV');
    expect(analyzerName('trivy')).toBe('Trivy');
    expect(analyzerName('checkov')).toBe('Checkov');
    expect(analyzerName('biome')).toBe('Biome');
    expect(analyzerName('semgrep')).toBe('Semgrep');
  });
  it('falls back to the raw id for unknown engines', () => {
    expect(analyzerName('future-thing')).toBe('future-thing');
  });
});

describe('SEVERITY_LABELS', () => {
  it('capitalizes every severity so chips and verdict cards agree on casing', () => {
    expect(SEVERITY_LABELS).toEqual({ critical: 'Critical', high: 'High', medium: 'Medium', low: 'Low', info: 'Info' });
  });
});

describe('ruleDocsUrl', () => {
  const base = { analyzer_id: 'ruff', message: 'm' };
  it('prefers the documentation_url the backend already recorded', () => {
    expect(ruleDocsUrl({ ...base, rule_id: 'F401', documentation_url: 'https://example.com/rule' })).toBe('https://example.com/rule');
  });
  it('deep-links SonarQube language-prefixed rules to their RSPEC page', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'sonarqube', rule_id: 'typescript:S3776' })).toBe('https://rules.sonarsource.com/typescript/RSPEC-3776/');
    expect(ruleDocsUrl({ ...base, analyzer_id: 'sonarqube', rule_id: 'python:S110' })).toBe('https://rules.sonarsource.com/python/RSPEC-110/');
  });
  it('falls back to the rules index when a matched SonarQube rule carries no RSPEC number', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'sonarqube', rule_id: 'python:NoSonar' })).toBe('https://rules.sonarsource.com/');
  });
  it('returns nothing for SonarQube rules outside the known language prefixes', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'sonarqube', rule_id: 'S3776' })).toBeUndefined();
    expect(ruleDocsUrl({ ...base, analyzer_id: 'sonarqube', rule_id: 'ruby:S123' })).toBeUndefined();
  });
  it('links Biome rules by lowercased rule id', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'biome', rule_id: 'noUnusedVariables' })).toBe('https://biomejs.dev/linter/rules/nounusedvariables/');
  });
  it('links Semgrep rules through the registry search', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'semgrep', rule_id: 'python/lang/correctness' })).toBe('https://semgrep.dev/r?q=python%2Flang%2Fcorrectness');
  });
  it('returns nothing without a rule id or for analyzers without a public rules index', () => {
    expect(ruleDocsUrl({ ...base, analyzer_id: 'biome' })).toBeUndefined();
    expect(ruleDocsUrl({ ...base, rule_id: 'F401' })).toBeUndefined();
  });
  it('accepts plain http(s) documentation URLs the backend recorded', () => {
    expect(ruleDocsUrl({ ...base, rule_id: 'F401', documentation_url: 'http://example.com/rule' })).toBe('http://example.com/rule');
  });
  it('never passes a non-http(s) stored URL through, falling back to the safe synthesized link instead', () => {
    const evil = { ...base, analyzer_id: 'semgrep', rule_id: 'python/lang/correctness' };
    expect(ruleDocsUrl({ ...evil, documentation_url: 'javascript:alert(1)' })).toBe('https://semgrep.dev/r?q=python%2Flang%2Fcorrectness');
    expect(ruleDocsUrl({ ...evil, documentation_url: 'data:text/html,<script>alert(1)</script>' })).toBe('https://semgrep.dev/r?q=python%2Flang%2Fcorrectness');
    expect(ruleDocsUrl({ ...evil, documentation_url: 'file:///etc/passwd' })).toBe('https://semgrep.dev/r?q=python%2Flang%2Fcorrectness');
  });
  it('treats malformed or credential-carrying stored URLs as absent', () => {
    expect(ruleDocsUrl({ ...base, rule_id: 'F401', documentation_url: 'javascript:alert(1)' })).toBeUndefined();
    expect(ruleDocsUrl({ ...base, rule_id: 'F401', documentation_url: 'not a url' })).toBeUndefined();
    expect(ruleDocsUrl({ ...base, rule_id: 'F401', documentation_url: 'https://user:pass@example.com/rule' })).toBeUndefined();
  });
});

describe('findingFixSuggestion', () => {
  it('returns the replacement text verbatim when metadata carries one', () => {
    expect(findingFixSuggestion({ metadata: { fix_suggestion: '  yaml.safe_load(data)\n' } })).toBe('  yaml.safe_load(data)\n');
  });
  it('reads absent, wrong-typed, or whitespace-only metadata as no suggestion', () => {
    expect(findingFixSuggestion({})).toBeUndefined();
    expect(findingFixSuggestion({ metadata: {} })).toBeUndefined();
    expect(findingFixSuggestion({ metadata: { fix_suggestion: 42 } })).toBeUndefined();
    expect(findingFixSuggestion({ metadata: { fix_suggestion: ['x'] } })).toBeUndefined();
    expect(findingFixSuggestion({ metadata: { fix_suggestion: '   ' } })).toBeUndefined();
  });
});

describe('friendlyFindingTitle', () => {
  it('does not split a synthesized title at a dot inside a file name or version', () => {
    expect(friendlyFindingTitle({ rule_id: 'license.manifest', title: 'license.manifest', message: 'package.json declares GPL-3.0' })).toBe('package.json declares GPL-3.0');
    expect(friendlyFindingTitle({ rule_id: 'x', title: 'x', message: 'Uses v1.2 API. Upgrade it.' })).toBe('Uses v1.2 API');
  });
  it('keeps a real title untouched', () => {
    expect(friendlyFindingTitle({ title: 'Unused import', rule_id: 'F401', message: 'Imported but unused.' })).toBe('Unused import');
  });
  it('synthesizes a heading from the message when the title just echoes the rule id', () => {
    expect(friendlyFindingTitle({ title: 'typescript:S3776', rule_id: 'typescript:S3776', message: 'Cognitive Complexity of functions should not be too high. Refactor it.' })).toBe('Cognitive Complexity of functions should not be too high');
  });
  it('cuts at a colon clause as well as a sentence', () => {
    expect(friendlyFindingTitle({ rule_id: 'PY041', message: 'Avoid mutable default arguments: found in helper()' })).toBe('Avoid mutable default arguments');
  });
  it('caps the synthesized heading near 80 characters', () => {
    const long = 'x'.repeat(120) + '. tail';
    const heading = friendlyFindingTitle({ rule_id: 'LONG', message: long });
    expect(heading.length).toBe(80);
    expect(heading.endsWith('…')).toBe(true);
  });
  it('falls back to the rule id when the message has no usable clause, and to Finding with nothing at all', () => {
    expect(friendlyFindingTitle({ rule_id: 'S101', message: '' })).toBe('S101');
    expect(friendlyFindingTitle({ rule_id: 'S101', message: 'Exists' })).toBe('Exists');
    expect(friendlyFindingTitle({ message: 'Orphan finding' })).toBe('Finding');
    expect(friendlyFindingTitle({})).toBe('Finding');
  });
});

describe('formatBytes', () => {
  it('formats bytes, kilobytes, megabytes, and gigabytes accurately', () => {
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1024)).toBe('1.0 KB');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(1048576)).toBe('1.0 MB');
    expect(formatBytes(52428800)).toBe('50.0 MB');
    expect(formatBytes(1073741824)).toBe('1.0 GB');
    expect(formatBytes(7301444403)).toBe('6.8 GB');
  });
});

/* Loop 145. The report page rendered analyzer failures verbatim, which put two
   internal UUIDs, a Java object dump and a duplicated path in front of the
   reader. The untouched text is still available on `title`; this is about what
   lands on screen. */
describe('humanizeAnalyzerError', () => {
  const SONAR = "sonarqube: SonarQube compute task FAILED: Fail to process issues of component 'bluntcode:e02dcf05-e6c9-3a0b-aec0-09bd5c6c0831:web/src/lib/hackingTests.ts' (Visit of Component {key=bluntcode:e02dcf05-e6c9-3a0b-aec0-09bd5c6c0831:web/src/lib/hackingTests.ts,type=FILE} failed)";

  it('strips the internal component key and keeps the file path', () => {
    const out = humanizeAnalyzerError(SONAR);
    expect(out).toContain('web/src/lib/hackingTests.ts');
    expect(out).toContain('Fail to process issues');
  });

  it('removes every internal UUID — those keys are not in the reader\'s repo', () => {
    expect(humanizeAnalyzerError(SONAR)).not.toMatch(/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}/i);
  });

  it('drops a repeated analyzer id after the display name', () => {
    expect(humanizeAnalyzerError('ruff: ruff: No pinned managed artifact is configured.')).toBe('Ruff: No pinned managed artifact is configured.');
    expect(humanizeAnalyzerError('gitleaks-secrets: gitleaks-secrets: failed')).not.toMatch(/gitleaks-secrets/i);
  });

  it('drops the Java object dump', () => {
    const out = humanizeAnalyzerError(SONAR);
    expect(out).not.toContain('Visit of Component');
    expect(out).not.toContain('{key=');
    expect(out).not.toContain('type=FILE');
  });

  it('collapses to one sentence on one line', () => {
    const out = humanizeAnalyzerError(SONAR);
    expect(out).not.toMatch(/\s{2,}/);
    expect(out.endsWith('.')).toBe(true);
    expect(out.split('.').filter((s) => s.trim()).length).toBeLessThanOrEqual(3);
  });

  it('promotes a raw analyzer id to its display name', () => {
    expect(humanizeAnalyzerError('gitleaks-secrets: found 3 leaks')).toContain('Gitleaks');
    expect(humanizeAnalyzerError('ruff: E501 line too long')).toContain('Ruff');
  });

  it('leaves a short human message essentially alone', () => {
    expect(humanizeAnalyzerError('semgrep exited 7: ')).toBe('semgrep exited 7.');
  });

  it('never returns an empty string for a non-empty input', () => {
    // An input made entirely of the patterns we strip must still say
    // *something* — falling back to the raw text beats rendering a blank chip.
    for (const raw of [':::', '(Visit of Component {key=x,type=FILE} failed)', 'bluntcode:e02dcf05-e6c9-3a0b-aec0-09bd5c6c0831:src/a.ts']) {
      expect(humanizeAnalyzerError(raw).length).toBeGreaterThan(0);
    }
  });

  it('has nothing to say about empty input', () => {
    expect(humanizeAnalyzerError('')).toBe('');
    expect(humanizeAnalyzerError('   ')).toBe('');
  });
});
