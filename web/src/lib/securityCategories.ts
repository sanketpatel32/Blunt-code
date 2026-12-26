import type { Finding } from '../types';

export type OwaspId = `A0${number}` | 'A10';

export const OWASP_TOP10: Array<{ id: OwaspId; title: string; cwe: string[]; categoryHints: string[] }> = [
  { id: 'A01', title: 'Broken Access Control', cwe: ['CWE-284','CWE-862'], categoryHints: ['access','authz','idor','rbac'] },
  { id: 'A02', title: 'Cryptographic Failures', cwe: ['CWE-310','CWE-327'], categoryHints: ['crypto','crypt','secrets','hardcoded'] },
  { id: 'A03', title: 'Injection', cwe: ['CWE-20','CWE-89','CWE-78'], categoryHints: ['injection','sqli','xss','command'] },
  { id: 'A04', title: 'Insecure Design', cwe: ['CWE-657','CWE-799'], categoryHints: ['design','threat'] },
  { id: 'A05', title: 'Security Misconfiguration', cwe: ['CWE-16','CWE-611'], categoryHints: ['misconfig','config','dockerfile','yaml'] },
  { id: 'A06', title: 'Vulnerable and Outdated Components', cwe: ['CWE-937','CWE-1104'], categoryHints: ['dependencies','vulnerable','outdated'] },
  { id: 'A07', title: 'Identification and Authentication Failures', cwe: ['CWE-287','CWE-384'], categoryHints: ['authentication','auth bypass','session','jwt'] },
  { id: 'A08', title: 'Software and Data Integrity Failures', cwe: ['CWE-829','CWE-502'], categoryHints: ['integrity','deserialization','supply'] },
  { id: 'A09', title: 'Security Logging and Monitoring Failures', cwe: ['CWE-117','CWE-223'], categoryHints: ['logging','monitoring','log injection'] },
  { id: 'A10', title: 'Server-Side Request Forgery (SSRF)', cwe: ['CWE-918'], categoryHints: ['ssrf','server-side request'] },
];

/** Code-quality categories and the TODO tracker never classify as an OWASP
 *  risk: a FIXME comment is tech debt, not a "Security Logging and
 *  Monitoring Failure", and counting them swamped A09. */
const NON_SECURITY_CATEGORIES = new Set(['maintainability', 'code_smell', 'performance', 'complexity', 'duplication', 'style']);
export function isSecurityRelevant(f: Finding): boolean {
  return f.analyzer_id !== 'todo' && !NON_SECURITY_CATEGORIES.has(f.category);
}

const hintPatterns = new Map(OWASP_TOP10.map((o) => [o.id, o.categoryHints.map((h) => new RegExp(`\\b${h.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}`))]));

// heuristic mapping finding -> owasp id; hints match at word starts so
// "auth" does not fire on "author" or "request" on every HTTP mention.
export function mapFindingToOwasp(f: Finding): OwaspId | null {
  if (!isSecurityRelevant(f)) return null;
  const hay = `${f.category} ${f.rule_id ?? ''} ${f.title ?? ''} ${f.message}`.toLowerCase();
  for (const o of OWASP_TOP10) {
    if (hintPatterns.get(o.id)!.some((pattern) => pattern.test(hay))) return o.id as OwaspId;
  }
  // fallback by analyzer/category
  if (f.category === 'secrets' || hay.includes('secret') || hay.includes('hardcoded')) return 'A02';
  if (f.category === 'dependencies' || hay.includes('depend')) return 'A06';
  if (f.category === 'container' || f.category === 'iac') return 'A05';
  if (hay.includes('injection') || hay.includes('xss') || hay.includes('sqli')) return 'A03';
  if (/\bauth(n|z)?\b/.test(hay)) return 'A07';
  // no match
  return null;
}

export function isSecurityFinding(f: Finding) {
  const cat = (f.category || '').toLowerCase();
  const rule = (f.rule_id || '').toLowerCase();
  const analyzer = (f.analyzer_id || '').toLowerCase();
  return (
    cat === 'pentest' ||
    cat === 'security' ||
    cat === 'vulnerability' ||
    analyzer === 'pentest' ||
    analyzer === 'semgrep' ||
    analyzer === 'gitleaks-secrets' ||
    analyzer === 'secrets' ||
    rule.includes('sqli') ||
    rule.includes('xss') ||
    rule.includes('ssrf') ||
    rule.includes('jwt') ||
    rule.includes('rce') ||
    rule.includes('secret')
  );
}
