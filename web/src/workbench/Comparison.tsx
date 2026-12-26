import { useState } from 'react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import { analyzerName, preciseDate, findingLocation } from '../lib/format';
import type { CompareResult, Finding, Scan } from '../types';
import { issueTitle, priority, sensitive } from './decisions';
import { CopyText, Pending } from './ui';

const groups = { new: 'New', persistent: 'Still present', fixed: 'Fixed' };
type Group = keyof typeof groups;
const keys = Object.keys(groups) as Group[];
const pageSize = 25;

function describe(scan: Scan) {
  return (
    preciseDate(scan.finished_at || scan.started_at) +
    ' · ' +
    priority(scan.profile || 'Project') +
    (scan.state === 'completed_with_warnings' ? ' · Incomplete' : '')
  );
}

export function Comparison({ scan, fixed }: { scan: Scan; fixed: boolean }) {
  const [base, choose] = useState('');
  const history = useLoad((signal) => api.scans(scan.workspace_id, { signal }), [scan.workspace_id]);
  const diff = useLoad(() => api.compareScans(scan.id, base), [scan.id, base]);
  const previous = diff.data?.previous_scan_id;
  const earlier = history.data?.filter(
    (s) =>
      s.state.startsWith('completed') &&
      s.id !== scan.id &&
      Date.parse(s.finished_at || s.started_at || '') < Date.parse(scan.finished_at || scan.started_at || ''),
  );
  const prior = history.data?.find((s) => s.id === previous);
  return (
    <>
      <p className="muted">Current check · {describe(scan)}</p>
      {earlier ? (
        <label>
          Compare with
          <select value={base} onChange={(e) => choose(e.target.value)}>
            <option value="">
              {!base && prior ? 'Previous · ' + describe(prior) : 'Previous completed check'}
            </option>
            {earlier
              .filter((s) => base || s.id !== previous)
              .map((s) => (
                <option key={s.id} value={s.id}>
                  {describe(s)}
                </option>
              ))}
          </select>
        </label>
      ) : (
        <Pending resource={history} />
      )}
      {!diff.data ? (
        <Pending resource={diff} />
      ) : !diff.data.available ? (
        <p>{diff.data.reason || 'No comparable check yet.'}</p>
      ) : (
        <>
          {prior &&
            (scan.profile !== prior.profile || (scan.kind === 'diff') !== (prior.kind === 'diff')) && (
              <p role="status">
                These scans use different checks. A new result may reflect a change in coverage.
              </p>
            )}
          <Changes key={base} result={diff.data} fixed={fixed} />
        </>
      )}
    </>
  );
}

// The clipboard gets rule identifiers and locations only, never analyzer messages or source.
function checklist(items: Finding[]) {
  return items
    .map((f) => {
      const rule = sensitive(f) ? 'Possible secret' : f.rule_id || analyzerName(f.analyzer_id);
      return ('- [' + priority(f.severity) + '] ' + rule + ' — ' + findingLocation(f)).replace(
        /[\r\n]/g,
        ' ',
      );
    })
    .join('\n');
}

function Changes({ result, fixed }: { result: CompareResult; fixed: boolean }) {
  const [group, select] = useState<Group>(() =>
    fixed ? 'fixed' : (keys.find((k) => result[k]?.length) ?? 'new'),
  );
  const [query, search] = useState('');
  const [page, turn] = useState(0);
  const q = query.trim().toLowerCase();
  const rows = result[group] ?? [];
  const matches = q
    ? rows.filter((f) =>
        [findingLocation(f), issueTitle(f), analyzerName(f.analyzer_id), sensitive(f) ? '' : f.rule_id]
          .join(' ')
          .toLowerCase()
          .includes(q),
      )
    : rows;
  const start = page * pageSize;
  return (
    <section className="changes" aria-label="Issue changes">
      {!!result.not_evaluated?.length && (
        <p role="status">
          Excluded from fixes because they didn’t finish: {result.not_evaluated.map(analyzerName).join(', ')}.
        </p>
      )}
      <div className="change-groups" role="group" aria-label="Change type">
        {keys.map((k) => (
          <button
            key={k}
            aria-pressed={k === group}
            onClick={() => {
              select(k);
              turn(0);
            }}
          >
            <strong>{(result[k]?.length ?? 0).toLocaleString()}</strong>
            {groups[k]}
          </button>
        ))}
      </div>
      <input
        type="search"
        aria-label="Search comparison"
        placeholder="Search file, rule or tool"
        value={query}
        onChange={(e) => {
          search(e.target.value);
          turn(0);
        }}
      />
      <div className="pair">
        <span role="status" className="muted">
          {matches.length
            ? start + 1 + '–' + Math.min(start + pageSize, matches.length) + ' of ' + matches.length
            : q
              ? 'No matches'
              : 'No issues in this group'}
        </span>
        {!!matches.length && (
          <CopyText key={group + query} label="Copy list" value={() => checklist(matches)} />
        )}
      </div>
      {group === 'fixed' && !!matches.length && (
        <small className="muted">Locations refer to the earlier check.</small>
      )}
      {matches.slice(start, start + pageSize).map((f) => (
        <div className="change-line" key={f.id}>
          <span className={'rule-priority ' + f.severity}>{priority(f.severity)}</span>
          <div>
            <strong>{issueTitle(f)}</strong>
            <div className="change-path">{findingLocation(f)}</div>
            <small className="muted">
              {analyzerName(f.analyzer_id)}
              {!sensitive(f) && f.rule_id ? ' · ' + f.rule_id : ''}
            </small>
          </div>
        </div>
      ))}
      {matches.length > pageSize && (
        <div className="actions">
          <button className="small" disabled={!page} onClick={() => turn(page - 1)}>
            Previous
          </button>
          <button
            className="small"
            disabled={start + pageSize >= matches.length}
            onClick={() => turn(page + 1)}
          >
            Next
          </button>
        </div>
      )}
    </section>
  );
}
