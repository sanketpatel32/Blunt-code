import type { FindingFilter, SortState } from '../pages/report/ReportView';

export type QueryField = 'severity' | 'analyzer' | 'rule' | 'path' | 'status' | 'category';
export type QueryOp = '=' | '!=' | 'contains' | 'startsWith';
export type QueryLogic = 'AND' | 'OR';
export type QueryRow = { id: string; field: QueryField; op: QueryOp; value: string };
export type QueryGroup = { logic: QueryLogic; rows: QueryRow[] };

export const QUERY_FIELDS: QueryField[] = ['severity', 'analyzer', 'rule', 'path', 'status', 'category'];
export const QUERY_OPS: QueryOp[] = ['=', '!=', 'contains', 'startsWith'];
export const FIELD_LABELS: Record<QueryField, string> = {
  severity: 'Severity',
  analyzer: 'Analyzer',
  rule: 'Rule',
  // `path` is the FindingFilter key the search page uses for its workspace
  // scope. Labelling it "Path" promised a file-path filter the backend does
  // not have; the row actually matches one workspace id exactly.
  path: 'Workspace',
  status: 'Status',
  category: 'Category',
};
export const OP_LABELS: Record<QueryOp, string> = {
  '=': '=',
  '!=': '≠',
  contains: 'contains',
  startsWith: 'starts with',
};

let idSeq = 0;
export function nextRowId(): string {
  idSeq += 1;
  return `qr-${Date.now()}-${idSeq}`;
}

export function filterToQueryGroup(filter: FindingFilter): QueryGroup {
  const rows: QueryRow[] = [];
  const push = (field: QueryField, value: string) => {
    if (!value) return;
    // split comma for severity multi? keep as multiple rows with OR? use single row for now
    if (field === 'severity' && value.includes(',')) {
      for (const v of value.split(',').map((s) => s.trim()).filter(Boolean)) {
        rows.push({ id: nextRowId(), field, op: '=', value: v });
      }
      return;
    }
    rows.push({ id: nextRowId(), field, op: '=', value });
  };
  push('severity', filter.severity);
  push('category', filter.category);
  push('analyzer', filter.analyzer);
  push('rule', filter.rule);
  push('path', filter.path);
  push('status', filter.status);
  // Free-text search is deliberately not represented as a condition. It is
  // not a path-contains predicate, and pretending otherwise used to make the
  // builder silently narrow a broad text search into only a path/workspace
  // value.
  if (!rows.length) return { logic: 'AND', rows: [{ id: nextRowId(), field: 'severity', op: '=', value: '' }] };
  // A severity csv is the backend's IN-list. When it is the only structured
  // constraint, splitting it into OR rows preserves that meaning exactly. If
  // other fields are present the flat AND/OR builder still cannot express the
  // grouped combination, and querySupportIssues will say so instead of
  // pretending the severity rows are simultaneously required.
  const logic: QueryLogic = rows.filter((row) => row.field === 'severity').length > 1 ? 'OR' : 'AND';
  return { logic, rows };
}

function emptyFilter(): FindingFilter {
  return { severity: '', category: '', analyzer: '', rule: '', path: '', status: '', q: '' };
}

/** Human-readable reasons a visual query cannot be serialized exactly into
 *  the search API's flat filter parameters. Blank rows are inert. The search
 *  backend can express exact severity, analyzer, and workspace constraints;
 *  it cannot express negation, substring matching, rule/status/category
 *  constraints, or arbitrary OR combinations across different fields. */
export function querySupportIssues(group: QueryGroup): string[] {
  const rows = group.rows.filter((row) => row.value.trim());
  const issues: string[] = [];
  const supportedFields = new Set<QueryField>(['severity', 'analyzer', 'path']);

  group.rows.forEach((row, index) => {
    if (!row.value.trim()) return;
    const position = `Condition ${index + 1}`;
    if (!supportedFields.has(row.field)) {
      issues.push(`${position}: ${FIELD_LABELS[row.field]} is not searchable as a structured filter.`);
    } else if (row.op !== '=') {
      issues.push(`${position}: ${FIELD_LABELS[row.field]} only supports exact matching.`);
    }
  });

  const activeSupported = rows.filter((row) => supportedFields.has(row.field) && row.op === '=');
  const fields = new Set(activeSupported.map((row) => row.field));
  if (group.logic === 'OR' && activeSupported.length > 1) {
    if (fields.size !== 1 || !fields.has('severity')) {
      issues.push('OR queries can only be shared exactly when every condition is a Severity exact match.');
    }
  }
  if (group.logic === 'AND' && activeSupported.filter((row) => row.field === 'severity').length > 1) {
    issues.push('Several severity conditions cannot all be required with AND. Use OR, or keep one severity row.');
  }
  for (const field of ['analyzer', 'path'] as const) {
    if (activeSupported.filter((row) => row.field === field).length > 1) {
      issues.push(`Only one ${FIELD_LABELS[field]} condition can be applied.`);
    }
  }

  return [...new Set(issues)];
}

export function queryGroupToFilter(group: QueryGroup): FindingFilter {
  const f = emptyFilter();
  // Never partially serialize an unsupported visual query: a filter missing
  // the row the user just wrote is broader than the query they see, which is
  // worse than refusing to apply it.
  if (querySupportIssues(group).length) return f;
  const severities: string[] = [];
  for (const row of group.rows) {
    if (!row.value.trim()) continue;
    switch (row.field) {
      case 'severity':
        severities.push(row.value);
        break;
      case 'analyzer':
        f.analyzer = row.value;
        break;
      case 'path':
        // In this app FindingFilter.path is the workspace-scoping key (see
        // SearchPage.applyFilter), not a file-path contains filter.
        f.path = row.value;
        break;
      case 'category':
      case 'rule':
      case 'status':
        break;
    }
  }
  if (severities.length) f.severity = severities.join(',');
  return f;
}

export function buildUrlSearchFromFilter(filters: FindingFilter, sort?: SortState, page?: number): string {
  const sp = new URLSearchParams();
  for (const k of ['severity', 'category', 'rule', 'status'] as const) if (filters[k]) sp.set(k, filters[k]);
  if (filters.analyzer) sp.set('analyzer', filters.analyzer);
  // FindingFilter.path is the builder's workspace constraint, while the
  // search route deliberately persists that constraint under the shorter
  // `workspace` key (see SearchPage's URL sync). Copying `path=` produced a
  // link that silently reopened without the workspace filter.
  if (filters.path) sp.set('workspace', filters.path);
  if (filters.q) sp.set('q', filters.q);
  if (sort && (sort.key !== 'severity' || sort.dir !== 'asc')) {
    sp.set('sort', sort.key);
    sp.set('order', sort.dir);
  }
  if (page && page !== 1) sp.set('page', String(page));
  return sp.toString();
}

export function buildUrlSearch(group: QueryGroup, sort?: SortState, page?: number): string {
  return buildUrlSearchFromFilter(queryGroupToFilter(group), sort, page);
}

export function previewSql(group: QueryGroup): string {
  if (!group.rows.length) return '— no conditions —';
  const parts = group.rows.map((r) => {
    const v = r.value ? `'${r.value.replace(/'/g, "\\'")}'` : "''";
    if (r.op === '=') return `${r.field} = ${v}`;
    if (r.op === '!=') return `${r.field} != ${v}`;
    if (r.op === 'contains') return `${r.field} CONTAINS ${v}`;
    return `${r.field} STARTS_WITH ${v}`;
  });
  return parts.join(` ${group.logic} `);
}

// Legacy alias for share button consumers
export { buildUrlSearch as buildUrlSearchFromGroup };
