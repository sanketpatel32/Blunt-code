import { describe, expect, it } from 'vitest';
import { buildUrlSearch, filterToQueryGroup, queryGroupToFilter, querySupportIssues, type QueryGroup } from './queryBuilder';

function group(rows: QueryGroup['rows'], logic: QueryGroup['logic'] = 'AND'): QueryGroup {
  return { logic, rows };
}

describe('query builder serialization', () => {
  it('refuses to serialize a negated severity instead of silently degrading it to q', () => {
    const severeNotHigh = group([{ id: '1', field: 'severity', op: '!=', value: 'high' }]);

    expect(querySupportIssues(severeNotHigh).join(' ')).toMatch(/only supports exact matching/);
    expect(queryGroupToFilter(severeNotHigh)).toMatchObject({ severity: '', q: '' });
    expect(buildUrlSearch(severeNotHigh)).toBe('');
  });

  it('serializes exact severity, analyzer, and workspace constraints without inventing query text', () => {
    const exact = group([
      { id: '1', field: 'severity', op: '=', value: 'high' },
      { id: '2', field: 'analyzer', op: '=', value: 'semgrep' },
      { id: '3', field: 'path', op: '=', value: 'workspace-1' },
    ]);

    expect(querySupportIssues(exact)).toEqual([]);
    expect(queryGroupToFilter(exact)).toMatchObject({ severity: 'high', analyzer: 'semgrep', path: 'workspace-1', q: '' });
    expect(buildUrlSearch(exact)).toContain('severity=high');
    expect(buildUrlSearch(exact)).toContain('analyzer=semgrep');
    expect(buildUrlSearch(exact)).toContain('workspace=workspace-1');
    expect(buildUrlSearch(exact)).not.toContain('path=');
    expect(buildUrlSearch(exact)).not.toContain('q=');
  });

  it('accepts multi-severity OR because severity csv is an exact IN query', () => {
    const either = group([
      { id: '1', field: 'severity', op: '=', value: 'critical' },
      { id: '2', field: 'severity', op: '=', value: 'high' },
    ], 'OR');

    expect(querySupportIssues(either)).toEqual([]);
    expect(queryGroupToFilter(either).severity).toBe('critical,high');
  });

  it('rejects cross-field OR and unstructured fields the backend cannot express', () => {
    const mixed = group([
      { id: '1', field: 'severity', op: '=', value: 'high' },
      { id: '2', field: 'analyzer', op: '=', value: 'semgrep' },
    ], 'OR');
    const rule = group([{ id: '1', field: 'rule', op: '=', value: 'aws.key' }]);

    expect(querySupportIssues(mixed).join(' ')).toMatch(/OR queries/);
    expect(querySupportIssues(rule).join(' ')).toMatch(/Rule is not searchable/);
  });

  it('does not misrepresent the free-text filter as a path-contains condition', () => {
    const seeded = filterToQueryGroup({ severity: '', category: '', analyzer: '', rule: '', path: '', status: '', q: 'high' });

    expect(seeded.rows).toHaveLength(1);
    expect(seeded.rows[0]).toMatchObject({ field: 'severity', op: '=', value: '' });
  });

  it('reports the original row number when an earlier blank row is inert', () => {
    const numbered = group([
      { id: 'blank', field: 'severity', op: '=', value: '' },
      { id: 'bad', field: 'severity', op: '!=', value: 'high' },
    ]);

    expect(querySupportIssues(numbered)[0]).toMatch(/^Condition 2:/);
  });

  it('seeds a severity csv as OR rows so the existing multi-select remains exact', () => {
    const seeded = filterToQueryGroup({ severity: 'critical,high', category: '', analyzer: '', rule: '', path: '', status: '', q: '' });

    expect(seeded.logic).toBe('OR');
    expect(querySupportIssues(seeded)).toEqual([]);
    expect(queryGroupToFilter(seeded).severity).toBe('critical,high');
  });
});
