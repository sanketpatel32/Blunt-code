export type AnalyzerCategory = 'lint' | 'style' | 'security' | 'pentest' | 'secrets' | 'maintainability' | 'dependencies' | 'container' | 'iac' | 'license' | 'hacking';

export type AnalyzerMeta = {
  id: string;
  displayName: string;
  category: AnalyzerCategory;
  languages: string[];
  severityDefault: 'critical' | 'high' | 'medium' | 'low' | 'info';
  icon: string;
  docUrl: string;
  enabledByProfile: Array<'local' | 'quick' | 'standard' | 'deep' | 'pentest'>;
  description: string;
};

/** Languages discovery currently classifies — must stay in sync with internal/discovery/discovery.go and internal/analyzers/analyzer.go. */
export const ALL_LANGUAGES = ['python', 'javascript', 'typescript', 'go', 'java', 'kotlin', 'csharp', 'c', 'cpp', 'ruby', 'php', 'rust', 'swift', 'scala', 'dart', 'elixir', 'haskell', 'clojure', 'erlang', 'fsharp', 'lua', 'zig', 'ocaml', 'perl', 'objective-c', 'vue', 'svelte', 'html', 'css', 'scss', 'json', 'yaml', 'toml', 'xml', 'sql', 'graphql', 'shell', 'powershell', 'batch', 'markdown', 'dockerfile', 'env', 'terraform', 'certificate', 'r', 'julia', 'astro', 'solidity', 'groovy', 'less', 'text', 'ini', 'properties'] as const;

export type SupportedLanguage = typeof ALL_LANGUAGES[number];

export const LANGUAGE_FAMILIES: Record<string, readonly string[]> = {
  Systems: ['c', 'cpp', 'rust', 'go', 'java', 'csharp', 'scala', 'kotlin', 'swift', 'objective-c', 'zig'] as const,
  Web: ['javascript', 'typescript', 'html', 'css', 'scss', 'vue', 'svelte', 'php', 'ruby', 'graphql'] as const,
  Mobile: ['swift', 'kotlin', 'dart', 'objective-c', 'java'] as const,
  Script: ['python', 'ruby', 'php', 'shell', 'elixir', 'powershell', 'batch', 'lua', 'perl'] as const,
  Data: ['json', 'yaml', 'toml', 'xml', 'sql', 'markdown', 'dockerfile', 'env', 'terraform'] as const,
  Functional: ['haskell', 'clojure', 'erlang', 'fsharp', 'elixir', 'ocaml', 'scala'] as const,
};

export const ANALYZER_CATALOG: AnalyzerMeta[] = [
  { id: 'ruff', displayName: 'Ruff', category: 'lint', languages: ['python'], severityDefault: 'medium', icon: 'Lint', docUrl: 'https://docs.astral.sh/ruff/', enabledByProfile: ['quick', 'standard', 'deep', 'pentest'], description: 'Fast Python linter and formatter.' },
  { id: 'biome', displayName: 'Biome', category: 'style', languages: ['javascript', 'typescript', 'jsx', 'tsx'], severityDefault: 'low', icon: 'Palette', docUrl: 'https://biomejs.dev/', enabledByProfile: ['quick', 'standard', 'deep', 'pentest'], description: 'JS/TS formatter and linter.' },
  { id: 'semgrep', displayName: 'Semgrep', category: 'security', languages: ['python', 'javascript', 'typescript'], severityDefault: 'high', icon: 'Shield', docUrl: 'https://semgrep.dev/docs/', enabledByProfile: ['standard', 'deep', 'pentest'], description: 'Lightweight static analysis for security and correctness over the bundled rulepack.' },
  { id: 'structure', displayName: 'Project structure', category: 'maintainability', languages: ['go', 'javascript', 'typescript', 'json'], severityDefault: 'low', icon: 'Gauge', docUrl: 'https://github.com/sanketpatel32/Blunt-code/blob/main/docs/analyzers.md#project-structure', enabledByProfile: ['local', 'standard', 'deep', 'pentest'], description: 'Find import cycles, unreachable Go statements and potentially unused code or npm dependencies.' },
  { id: 'duplication', displayName: 'Duplicate code', category: 'maintainability', languages: ['python', 'javascript', 'typescript'], severityDefault: 'medium', icon: 'Gauge', docUrl: 'https://github.com/sanketpatel32/Blunt-code/blob/main/docs/analyzers.md#duplicate-code-and-complexity', enabledByProfile: ['deep', 'pentest'], description: 'Find repeated code blocks locally without a download.' },
  { id: 'gitleaks-secrets', displayName: 'Gitleaks', category: 'secrets', languages: [...ALL_LANGUAGES] as unknown as string[], severityDefault: 'critical', icon: 'ScanSearch', docUrl: 'https://github.com/gitleaks/gitleaks', enabledByProfile: ['standard', 'deep', 'pentest'], description: 'Directory-wide secrets scan; honors workspace .gitleaks.toml and .gitleaksignore.' },
  { id: 'osv-dependencies', displayName: 'OSV Scanner', category: 'dependencies', languages: ['python', 'javascript', 'typescript', 'go', 'java', 'csharp', 'php', 'ruby', 'rust'], severityDefault: 'high', icon: 'Bug', docUrl: 'https://google.github.io/osv-scanner/', enabledByProfile: ['deep', 'pentest'], description: 'Lockfile-aware dependency vulnerability scan against the OSV advisory database.' },
  { id: 'container-trivy', displayName: 'Trivy', category: 'container', languages: ['dockerfile', 'yaml', 'json', 'toml'], severityDefault: 'high', icon: 'Container', docUrl: 'https://trivy.dev/', enabledByProfile: ['deep', 'pentest'], description: 'Filesystem scan for dependency CVEs, secrets, and Dockerfile/IaC misconfigurations (deep).' },
  { id: 'iac-checkov', displayName: 'Checkov', category: 'iac', languages: ['yaml', 'json', 'dockerfile', 'terraform'], severityDefault: 'medium', icon: 'Blocks', docUrl: 'https://www.checkov.io/', enabledByProfile: ['deep', 'pentest'], description: 'Infrastructure-as-code policy scan: Terraform, Dockerfile, Kubernetes, CloudFormation (deep).' },
  { id: 'secrets', displayName: 'Secrets', category: 'secrets', languages: [...ALL_LANGUAGES] as unknown as string[], severityDefault: 'critical', icon: 'KeyRound', docUrl: 'https://docs.bluntcode.local/analyzers/secrets', enabledByProfile: ['local', 'standard', 'deep', 'pentest'], description: 'Built-in credential and secret detection.' },
  { id: 'pentest', displayName: 'Pentest Suite', category: 'pentest', languages: [...ALL_LANGUAGES] as unknown as string[], severityDefault: 'high', icon: 'ShieldAlert', docUrl: 'https://docs.bluntcode.local/analyzers/pentest', enabledByProfile: ['local', 'standard', 'deep', 'pentest'], description: 'In-process OWASP Top 10 vulnerability and penetration testing suite.' },
  { id: 'correctness', displayName: 'Source checks', category: 'lint', languages: [...ALL_LANGUAGES], severityDefault: 'medium', icon: 'FileCheck', docUrl: 'https://github.com/sanketpatel32/Blunt-code#analyzers-and-profiles', enabledByProfile: ['local','standard','deep','pentest'], description: 'Unresolved merge conflicts, duplicate JSON or YAML keys and invalid JSON manifests.' },
  { id: 'todo', displayName: 'Todo Scanner', category: 'maintainability', languages: [...ALL_LANGUAGES] as unknown as string[], severityDefault: 'info', icon: 'ListTodo', docUrl: 'https://docs.bluntcode.local/analyzers/todo', enabledByProfile: ['standard', 'deep', 'pentest'], description: 'Tracks TODO/FIXME and tech-debt markers.' },
  { id: 'license-scan', displayName: 'License Scanner', category: 'license', languages: ['json', 'toml', 'markdown', 'text'], severityDefault: 'info', icon: 'Scale', docUrl: 'https://docs.bluntcode.local/analyzers/license', enabledByProfile: ['standard', 'deep', 'pentest'], description: 'Built-in license detection: classifies LICENSE files and manifest declarations, flags copyleft and conflicts.' },
];

const catalogMap = new Map(ANALYZER_CATALOG.map((m) => [m.id, m]));

export function analyzerMeta(id: string): AnalyzerMeta | undefined {
  return catalogMap.get(id);
}

export function categoryColor(category: AnalyzerCategory): string {
  // Categorical tokens only — no ad-hoc hex. Hues are spaced so adjacent
  // categories stay distinguishable at 8px dot size and after dark inversion.
  const map: Record<AnalyzerCategory, string> = {
    lint: 'var(--color-cat-1)',
    style: 'var(--color-cat-5)',
    security: 'var(--color-cat-4)',
    pentest: 'var(--color-cat-11)',
    secrets: 'var(--color-cat-9)',
    maintainability: 'var(--color-cat-2)',
    dependencies: 'var(--color-cat-10)',
    container: 'var(--color-cat-12)',
    iac: 'var(--color-cat-13)',
    license: 'var(--color-cat-8)',
    hacking: 'var(--color-cat-3)',
  };
  return map[category] ?? 'var(--color-ink-faint)';
}

export const CATEGORY_LABELS: Record<AnalyzerCategory, string> = {
  lint: 'Lint',
  style: 'Style',
  security: 'Security',
  pentest: 'Pentest',
  secrets: 'Secrets',
  maintainability: 'Maintainability',
  dependencies: 'Dependencies',
  container: 'Container',
  iac: 'IaC',
  license: 'License',
  hacking: 'Hacking',
};

/** Labels for the finding categories stored on findings (analyzers.Finding.category) —
 *  a different vocabulary from the analyzer categories above; the Type rail chips
 *  show these so raw ids like "code_smell" never reach the screen. */
export const FINDING_CATEGORY_LABELS: Record<string, string> = {
  bug: 'Bug',
  vulnerability: 'Vulnerability',
  security: 'Security',
  correctness: 'Correctness',
  maintainability: 'Maintainability',
  code_smell: 'Code smell',
  performance: 'Performance',
  complexity: 'Complexity',
  duplication: 'Duplication',
  style: 'Style',
  other: 'Other',
};

export function findingCategoryLabel(category: string): string {
  return FINDING_CATEGORY_LABELS[category] ?? category;
}
