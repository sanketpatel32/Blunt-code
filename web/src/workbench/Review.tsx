import { Queue } from './Queue';
import { sensitive, priority, issueTitle as title } from './decisions';
import { useTask } from './useTask';
import { useEffect, useState } from 'react';
import * as Tabs from '@radix-ui/react-tabs';
import { Button } from './Controls';
import {
  Info,
  LockKeyhole,
  Download,
  ArrowUpRight,
  CircleCheck,
  CodeXml,
  LayoutDashboard,
  ListChecks,
  TriangleAlert,
  Workflow,
  Wrench,
  ChevronLeft,
  ChevronRight,
  ListFilter,
  X,
} from 'lucide-react';
import { api, type CloudAIPreview } from '../api';
import { useLoad } from '../hooks/useLoad';
import { date, findingFixSuggestion, findingLocation, analyzerName } from '../lib/format';
import type { Finding, FindingGroup, Scan } from '../types';
import { Blank, Pending, Row, Sheet, type Open } from './ui';

const priorities = ['critical', 'high', 'medium', 'low', 'info'] as const;
const when = (s: Scan) => {
  const files = s.snapshot?.selected_file_count;
  const tools = s.analyzer_runs?.filter((a) => a.status === 'succeeded').length;
  return [
    files != null ? files + (files === 1 ? ' file' : ' files') : '',
    tools ? tools + (tools === 1 ? ' tool' : ' tools') : '',
    date(s.finished_at ?? s.started_at),
  ]
    .filter(Boolean)
    .join(' · ');
};
const stop: Record<string, string> = {
  failed: 'The check couldn’t finish',
  interrupted: 'The check was interrupted',
  cancelled: 'Check cancelled',
};
type ReviewProps = {
  scan: Scan;
  open: Open;
  query?: string;
  missing: boolean;
  root?: string;
  blocked?: boolean;
};
export function Review(props: ReviewProps) {
  const { scan, open, missing } = props;
  if (stop[scan.state])
    return (
      <Blank title={stop[scan.state]}>
        <p className="bodycopy">
          {missing ? 'The project folder is unavailable.' : 'Previous results are in History.'}
        </p>
        <button className="small" onClick={() => open('history')}>
          View history
        </button>
        {scan.error_summary && (
          <details>
            <summary>Details</summary>
            {scan.error_summary}
          </details>
        )}
      </Blank>
    );
  return <Results {...props} key={scan.id} />;
}
function ruleLabel(group: FindingGroup) {
  const label = title({ ...group, id: '', message: '' });
  return label === 'Review this line' ? analyzerName(group.analyzer_id) : label;
}

function Results({ scan, open, query, missing, root, blocked }: ReviewProps) {
  const [params, setParams] = useState(() => new URLSearchParams(query));
  const [tab, setTab] = useState(query ? 'issues' : 'overview');
  const [returnTo, setReturnTo] = useState<FindingGroup>();
  const [selected, select] = useState<FindingGroup>();
  const [expanded, expand] = useState<string>();
  const [page, setPage] = useState(Math.max(1, Number(params.get('page')) || 1));
  const [initialDetail, setInitialDetail] = useState<'first' | 'last'>();
  const [dialog, setDialog] = useState<'filter' | 'evidence' | 'warnings' | null>(null);
  const summary = useLoad((signal) => api.reportSummary(scan.id, { signal }), [scan.id]);
  const diff = scan.kind === 'diff';
  const changes = useLoad(
    async (signal) => (diff ? api.diffSummary(scan.id, { signal }) : null),
    [scan.id, diff],
  );
  const status = params.get('status') || 'new,persistent';
  const filters = Object.fromEntries(
    [...params].filter(
      ([k, v]) => !!v && ['q', 'severity', 'path', 'rule', 'analyzer', 'category', 'diff_class'].includes(k),
    ),
  );
  const filtered = Object.keys(filters).length > 0 || status !== 'new,persistent';
  // A PR also stores unchanged and fixed rows. Never count those as introduced.
  const scope = diff ? { diff_class: 'introduced', ...filters } : filters;
  // Facets cover the entire active result, even when a single category spans many pages.
  const totals = useLoad(
    (signal) =>
      api.findings(scan.id, { ...scope, status, page: '1', page_size: '1', group_by: 'rule' }, { signal }),
    [scan.id, params],
  );
  const groups = totals.data?.groups;
  const queue = tab === 'queue';
  const data = useLoad(
    async (signal) =>
      queue || (expanded && (selected || !groups))
        ? api.findings(
            scan.id,
            {
              ...scope,
              ...(expanded && expanded !== '*' ? { category: expanded } : {}),
              ...(selected && {
                analyzer: selected.analyzer_id,
                severity: selected.severity,
                ...(selected.rule_id ? { rule: selected.rule_id } : { missing_rule: 'true' }),
              }),
              sort: 'severity',
              order: 'desc',
              status,
              page: String(page),
              page_size: '50',
            },
            { signal },
          )
        : null,
    [scan.id, params, page, expanded, selected, groups, queue],
  );
  const report = summary.data;
  const list = data.data;
  if (!report || !totals.data || totals.error || summary.error)
    return (
      <section className="empty">
        <Pending resource={!report || summary.error ? summary : totals} />
      </section>
    );
  const total = totals.data.total;
  const byCategory: Record<string, number> = Object.create(null);
  for (const group of groups ?? [])
    byCategory[group.category] = (byCategory[group.category] ?? 0) + group.count;
  const categories = Object.entries(groups ? byCategory : (totals.data.facets?.category ?? {}))
    .filter(([, n]) => n > 0)
    .sort(([a, x], [b, y]) => y - x || a.localeCompare(b));
  if (total && !categories.length) categories.push(['*', total]);
  const counts = report.status_counts;
  const mismatch =
    !filtered &&
    scan.kind !== 'diff' &&
    ((scan.total_findings != null && total !== scan.total_findings) ||
      (counts?.new != null && counts.persistent != null && counts.new + counts.persistent !== total));
  const partial =
    (diff && (!!changes.error || changes.loading)) ||
    !!changes.data?.incomplete ||
    scan.diff_verdict === 'incomplete' ||
    scan.state === 'completed_with_warnings' ||
    !!report.warnings?.length;
  const warning = missing
    ? 'Project folder unavailable'
    : mismatch
      ? 'Result counts disagree'
      : partial
        ? 'Some checks didn’t finish'
        : '';
  const close = () => setDialog(null);
  function reset(next = new URLSearchParams()) {
    const search = new URLSearchParams([...next].filter(([, v]) => !!v));
    history.replaceState(history.state, '', location.pathname + (search.size ? '?' + search : ''));
    setParams(search);
    expand(undefined);
    select(undefined);
    setPage(1);
    setInitialDetail(undefined);
    close();
  }
  const warnings = dialog === 'warnings' && (
    <Sheet title="Check details" close={close}>
      {missing && <p>These are saved results. Restore the project folder to check again.</p>}
      {mismatch && <p>The saved total differs from the issue list. Run another check to confirm.</p>}
      {changes.error && (
        <p>
          Couldn’t load the comparison.{' '}
          <button className="text" onClick={changes.reload}>
            Retry comparison
          </button>
        </p>
      )}
      {report.warnings?.map((s, i) => (
        <p key={i}>{s}</p>
      ))}
      {scan.analyzer_runs?.map((a, i) => (
        <Row key={i} value={a.status}>
          {analyzerName(a.analyzer_id)}
        </Row>
      ))}
    </Sheet>
  );
  const title = scan.pr_meta?.pr_number
    ? 'PR #' + scan.pr_meta.pr_number
    : scan.kind === 'diff'
      ? 'Changes'
      : scan.profile === 'pentest'
        ? 'Security scan'
        : priority(scan.profile || 'Project') + ' scan';
  const empty =
    scan.kind === 'diff'
      ? 'No new issues found'
      : scan.profile === 'local'
        ? 'No local issues found'
        : 'No active issues found';
  const severity = groups?.length
    ? Object.fromEntries(
        priorities.map((key) => [key, groups.reduce((n, g) => n + (g.severity === key ? g.count : 0), 0)]),
      )
    : diff
      ? undefined
      : report.severity_counts;
  const levels = priorities.filter((key) => severity?.[key] != null);
  const runs = scan.analyzer_runs ?? [];
  function switchTab(next: string) {
    setTab(next);
    expand(undefined);
    select(undefined);
    setPage(1);
    setInitialDetail(undefined);
    if (filtered && next !== 'issues' && next !== 'queue') reset();
  }
  function drill(fields: Record<string, string>) {
    switchTab('issues');
    reset(new URLSearchParams(fields));
    if (fields.category) expand(fields.category);
  }
  const filterHead = (
    <div className="heading list-heading">
      <div>
        <h1>{queue ? 'Review queue' : 'Issues'}</h1>
        {(diff || filtered) && (
          <div className="scan-stamp">
            {diff && title + ' · '}
            {filtered
              ? total.toLocaleString() +
                (total === 1 ? ' match · ' : ' matches · ') +
                Object.values(scope)
                  .concat(status === 'new,persistent' ? [] : [status])
                  .map((label) => priority(label.replaceAll('_', ' ')))
                  .join(' · ')
              : 'Introduced in these changes'}
          </div>
        )}
      </div>
      <div className="tools">
        {filtered && (
          <Button variant="plain" onClick={() => reset()}>
            <X />
            Clear filters
          </Button>
        )}
        <Button onClick={() => setDialog('filter')}>
          <ListFilter />
          Filter
        </Button>
      </div>
    </div>
  );
  const reviewList =
    !list || data.error ? (
      <Pending resource={data} />
    ) : !list.total ? (
      <p>No matching issues</p>
    ) : (
      <Queue
        split={queue}
        key={tab + page + ':' + params.toString()}
        showTitle={!selected}
        {...{ scan, list, page, initialDetail, missing, root }}
        turn={(next, detail) => {
          if (!detail) document.querySelector('main')?.scrollTo?.(0, 0);
          setInitialDetail(detail);
          setPage(next);
        }}
        blocked={!!blocked || !!dialog}
        advice={(issue) => <Advice scan={scan} issue={issue} />}
        evidence={(issue) => (
          <>
            <button
              className="tool issue-info"
              aria-label="Issue details"
              onClick={() => setDialog('evidence')}
            >
              <Info />
              Details
            </button>
            {dialog === 'evidence' && (
              <Evidence
                issue={issue}
                scan={scan}
                close={close}
                refresh={() => {
                  reset();
                  void totals.reload();
                  void summary.reload();
                }}
              />
            )}
          </>
        )}
      />
    );
  return (
    <Tabs.Root className="dashboard" value={tab} onValueChange={switchTab} activationMode="manual">
      <div className="dash-head">
        <Tabs.List aria-label="Scan results">
          <Tabs.Trigger value="overview">
            <LayoutDashboard />
            Overview
          </Tabs.Trigger>
          <Tabs.Trigger value="issues">
            <ListFilter />
            Issues
          </Tabs.Trigger>
          <Tabs.Trigger value="queue">
            <ListChecks />
            Review queue
          </Tabs.Trigger>
          <Tabs.Trigger value="tools">
            <Wrench />
            Tools
          </Tabs.Trigger>
        </Tabs.List>
        <div className="tools">
          <Button variant="plain" onClick={() => open('ci')} aria-label="Automate" title="Automate">
            <Workflow />
            <span className="wide-label">Automate</span>
          </Button>
          <Button variant="plain" onClick={() => open('export')} aria-label="Export" title="Export">
            <Download />
            <span className="wide-label">Export</span>
          </Button>
        </div>
      </div>
      {warning && (
        <div className="notice warning" role="status">
          <TriangleAlert />
          <strong>{warning}</strong>
          <span>{missing ? 'Showing saved results.' : 'Results may be incomplete.'}</span>
          <button className="text" onClick={() => setDialog('warnings')}>
            Check details
          </button>
        </div>
      )}
      <Tabs.Content value="overview">
        <div className="scan-stamp">
          {title} · {when(scan)}
        </div>
        <div className="heading overview-title">
          <h1>
            {!total
              ? warning
                ? 'Check results'
                : empty
              : total.toLocaleString() + (diff ? ' new' : '') + (total === 1 ? ' issue' : ' issues')}
          </h1>
          {!!total && (
            <Button variant="primary" onClick={() => switchTab('queue')}>
              <ListChecks />
              Review issues
            </Button>
          )}
        </div>
        {!total && !warning && (
          <div className="clean-result">
            <CircleCheck />
            <div>
              <h2>{diff ? 'No issues introduced' : 'Review complete'}</h2>
              <p className="muted">
                {scan.profile === 'local'
                  ? 'Local checks cover secrets, source mistakes and static security patterns.'
                  : 'No active issues were reported by the tools that ran.'}
              </p>
              <button className="text" onClick={() => switchTab('tools')}>
                View tool results <ChevronRight />
              </button>
            </div>
          </div>
        )}
        {!!total && (
          <>
            {!!levels.length && (
              <section className="priorities" aria-label="Issues by priority">
                <div className="spectrum" aria-hidden>
                  {levels
                    .filter((key) => severity?.[key])
                    .map((key) => (
                      <span key={key} className={key} style={{ flexGrow: severity?.[key] }} />
                    ))}
                </div>
                <div className="priority-list">
                  {levels.map((key) => (
                    <button
                      key={key}
                      disabled={!severity?.[key]}
                      className={'level ' + key}
                      onClick={() => drill({ severity: key })}
                    >
                      <span>{priority(key)}</span>
                      <strong>{severity?.[key]?.toLocaleString()}</strong>
                      <ChevronRight />
                    </button>
                  ))}
                </div>
              </section>
            )}
            <div className="breakdown">
              <section className="summary-card">
                <div className="pair">
                  <h2>Top issues</h2>
                  <button className="all-issues text" onClick={() => switchTab('issues')}>
                    {diff ? 'All new issues' : 'All issues'} <ArrowUpRight />
                  </button>
                </div>
                {groups?.length ? (
                  groups.slice(0, 5).map((g) => (
                    <button
                      key={JSON.stringify([g.category, g.analyzer_id, g.rule_id, g.severity])}
                      className="top-rule"
                      onClick={() => {
                        switchTab('issues');
                        expand(g.category);
                        select(g);
                        setReturnTo(g);
                      }}
                    >
                      <span className={'rule-priority ' + g.severity}>{priority(g.severity)}</span>
                      <span>{ruleLabel(g)}</span>
                      <strong>{g.count.toLocaleString()}</strong>
                      <ChevronRight />
                    </button>
                  ))
                ) : (
                  <p className="muted">Open All issues to inspect this report.</p>
                )}
              </section>
              <section className="summary-card">
                <div className="pair">
                  <h2>Categories</h2>
                </div>
                {categories.map(([key, count]) => (
                  <button
                    className="break-row"
                    key={key}
                    onClick={() => drill(key === '*' ? {} : { category: key })}
                  >
                    {key.includes('secur') || key.includes('secret') ? (
                      <LockKeyhole />
                    ) : key === 'correctness' ? (
                      <CircleCheck />
                    ) : (
                      <CodeXml />
                    )}
                    <span>{key === '*' ? 'All issues' : priority(key.replaceAll('_', ' '))}</span>
                    <strong>{count.toLocaleString()}</strong>
                    <ChevronRight />
                    <span className="bar">
                      <i style={{ width: Math.min(100, (count / total) * 100) + '%' }} />
                    </span>
                  </button>
                ))}
              </section>
            </div>
          </>
        )}
        <div className="result-actions">
          {!!counts?.suppressed && (
            <button className="text" onClick={() => open('dismissed')}>
              Dismissed ({counts.suppressed})
            </button>
          )}
          {diff &&
            changes.data &&
            (['related', 'existing', 'fixed', 'not_evaluated'] as const).map((key) =>
              changes.data?.counts[key] ? (
                <button
                  key={key}
                  className="text"
                  onClick={() => {
                    switchTab('issues');
                    reset(new URLSearchParams({ diff_class: key }));
                  }}
                >
                  {changes.data.counts[key].toLocaleString()} {key.replace('_', ' ')}
                </button>
              ) : null,
            )}
          {!diff && !!report.comparison?.fixed_count && (
            <button className="text" onClick={() => open('comparison')}>
              {report.comparison.fixed_count} fixed
            </button>
          )}
        </div>
      </Tabs.Content>
      <Tabs.Content value="tools" className="run-list">
        {!runs.length && <p>No tool details saved for this scan.</p>}
        {runs.map((run, i) => (
          <Row key={i} value={priority(run.status.replaceAll('_', ' '))}>
            {analyzerName(run.analyzer_id)} {run.version && <small>{run.version}</small>}
          </Row>
        ))}
        <button className="text" onClick={() => open('tools')}>
          Manage tools
        </button>
      </Tabs.Content>
      <Tabs.Content value="issues">
        {filterHead}
        {!total && <p>{filtered ? 'No matching issues' : warning || empty}</p>}
        {selected && expanded ? (
          <div className="locations-head">
            <button
              className="text"
              onClick={() => {
                select(undefined);
                setPage(1);
                setInitialDetail(undefined);
                requestAnimationFrame(() =>
                  document.querySelector<HTMLElement>('.rule-row[data-return]')?.focus(),
                );
              }}
            >
              <ChevronLeft /> {priority(expanded.replaceAll('_', ' '))}
            </button>
            <span>{ruleLabel(selected)}</span>
            <span className="location-count">{selected.count.toLocaleString()}</span>
          </div>
        ) : (
          categories.map(([key, count]) => (
            <section key={key} className="category">
              <button
                className="category-toggle"
                aria-expanded={expanded === key}
                onClick={() => {
                  expand(expanded === key ? undefined : key);
                  setPage(1);
                  setInitialDetail(undefined);
                }}
              >
                <ChevronRight />
                {key === '*' ? 'All issues' : priority(key.replaceAll('_', ' '))}
                <span>{count.toLocaleString()}</span>
              </button>
              {expanded === key &&
                groups
                  ?.filter((g) => g.category === key)
                  .map((g) => (
                    <button
                      key={JSON.stringify([g.analyzer_id, g.rule_id, g.severity])}
                      className="rule-row"
                      data-return={g === returnTo || undefined}
                      onClick={() => {
                        setReturnTo(g);
                        select(g);
                        requestAnimationFrame(() =>
                          document.querySelector<HTMLElement>('.locations-head button')?.focus(),
                        );
                      }}
                    >
                      <span className="rule-name">{ruleLabel(g)}</span>
                      <span className={'rule-priority ' + g.severity}>{priority(g.severity)}</span>
                      <span className="location-count">{g.count.toLocaleString()}</span>
                      <ChevronRight />
                    </button>
                  ))}
            </section>
          ))
        )}
        {expanded && (selected || !groups) && reviewList}
      </Tabs.Content>
      <Tabs.Content value="queue">
        {filterHead}
        {total ? reviewList : <p>{filtered ? 'No matching issues' : warning || empty}</p>}
      </Tabs.Content>
      {dialog === 'filter' && (
        <Sheet title="Filter issues" close={close}>
          <form
            onSubmit={(e) => {
              e.preventDefault();
              reset(new URLSearchParams(new FormData(e.currentTarget) as unknown as Record<string, string>));
            }}
          >
            <input
              type="search"
              aria-label="Search issues"
              name="q"
              placeholder="Search message, file or rule"
              defaultValue={params.get('q') ?? ''}
            />
            <label className="row">
              Priority
              <select name="severity" defaultValue={params.get('severity') ?? ''}>
                <option value="">All</option>
                {priorities.map((p) => (
                  <option value={p} key={p}>
                    {priority(p)}
                  </option>
                ))}
              </select>
            </label>
            {diff && (
              <label className="row">
                Change
                <select name="diff_class" defaultValue={params.get('diff_class') ?? ''}>
                  <option value="">Introduced</option>
                  <option value="related">Related</option>
                  <option value="existing">Existing</option>
                  <option value="fixed">Fixed</option>
                  <option value="not_evaluated">Not evaluated</option>
                </select>
              </label>
            )}
            {!diff && (
              <label className="row">
                Status
                <select name="status" defaultValue={status}>
                  <option value="new,persistent">Active</option>
                  <option value="new">New</option>
                  <option value="persistent">Still present</option>
                  <option value="suppressed">Dismissed</option>
                </select>
              </label>
            )}
            <div className="actions">
              <button type="button" className="text" onClick={() => reset()}>
                Clear
              </button>
              <button className="small check">Apply</button>
            </div>
          </form>
        </Sheet>
      )}
      {warnings}
    </Tabs.Root>
  );
}
function Advice({ issue, scan }: { issue: Finding; scan: Scan }) {
  const hidden = sensitive(issue);
  const [reveal, show] = useState(false);
  useEffect(() => {
    if (!reveal) return;
    const hide = () => show(false);
    const escape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') hide();
    };
    window.addEventListener('keydown', escape);
    document.addEventListener('visibilitychange', hide);
    window.addEventListener('blur', hide);
    const timer = setTimeout(hide, 30000);
    return () => {
      document.removeEventListener('visibilitychange', hide);
      window.removeEventListener('blur', hide);
      window.removeEventListener('keydown', escape);
      clearTimeout(timer);
    };
  }, [reveal]);
  const fix = hidden ? undefined : findingFixSuggestion(issue);
  const preview = useLoad(
    async (signal) =>
      issue.relative_path && (!hidden || reveal)
        ? api.findingPreview(scan.id, issue.id, { signal, mask: !hidden })
        : null,
    [scan.id, issue.id, reveal],
  );
  const lines = preview.data?.lines
    ?.filter((line) => {
      if (hidden) return line.number === issue.start_line;
      if (!issue.start_line) return true;
      if (issue.rule_id === 'merge-conflict')
        return (
          line.number >= issue.start_line &&
          line.number <= (preview.data?.highlight_end_line ?? issue.start_line)
        );
      return Math.abs(line.number - issue.start_line) <= 2;
    })
    .slice(0, issue.rule_id === 'merge-conflict' ? 20 : 5);
  if (hidden)
    return (
      <>
        <h1 tabIndex={-1}>Is this a real password or key?</h1>
        <p className="bodycopy">
          If it works, revoke it and move its replacement to a secret manager. Choose “Not a secret” for a
          dummy value.
        </p>
        {issue.relative_path && !!issue.start_line && (
          <div className="protected-line">
            <LockKeyhole />
            {reveal ? (
              <code>{preview.loading ? 'Loading…' : (lines?.[0]?.text ?? 'Line unavailable')}</code>
            ) : (
              <span aria-label="Line hidden">Line hidden</span>
            )}
            <button className="small" aria-pressed={reveal} onClick={() => show(!reveal)}>
              {reveal ? 'Hide' : 'Reveal line'}
            </button>
          </div>
        )}
        {!!issue.start_line && <small>Hides again after 30 seconds or when you leave this issue.</small>}
      </>
    );
  const label = title(issue);
  const firstLine = issue.rule_id === 'duplicate-json-key' ? issue.metadata?.first_line : undefined;
  const guide = issue.remediation?.trim();
  return (
    <>
      <h1 tabIndex={-1}>{label}</h1>
      {typeof firstLine === 'number' ? (
        <p className="bodycopy">
          This key already appears on line {firstLine}. Parsers may ignore one value.
        </p>
      ) : (
        issue.message && issue.message !== label && <p className="bodycopy">{issue.message}</p>
      )}

      {preview.loading && issue.relative_path && <small role="status">Loading source…</small>}
      {(!!lines?.length || fix) && (
        <div role="group" className="code" aria-label="Code" tabIndex={0}>
          {lines?.map((l) => (
            <div key={l.number} className={l.number === issue.start_line ? 'match' : undefined}>
              <b>{l.number}</b>
              <code>{l.text}</code>
            </div>
          ))}
          {fix && (
            <div className="fix">
              <b>+</b>
              <code>{fix}</code>
            </div>
          )}
        </div>
      )}
      {preview.data?.note && <small>{preview.data.note}</small>}
      {guide && guide !== label && guide !== issue.message && <p className="bodycopy">{guide}</p>}
      {(preview.error || (preview.data && !lines?.length)) && (
        <p className="muted">Source unavailable. Check the file location or run a fresh scan.</p>
      )}
    </>
  );
}
function Evidence({
  scan,
  issue,
  close,
  refresh,
}: {
  scan: Scan;
  issue: Finding;
  close: () => void;
  refresh: () => void;
}) {
  const { run, busy, feedback } = useTask();
  const [step, set] = useState<'details' | 'dismiss' | 'cloud'>('details');
  const [cloud, preview] = useState<CloudAIPreview>(),
    [advice, answer] = useState('');
  const settings = useLoad(api.settings, []);
  const fp = issue.fingerprint;
  const hidden = sensitive(issue);
  return (
    <Sheet
      title={
        step === 'details'
          ? 'Issue details'
          : step === 'dismiss'
            ? 'Dismiss this issue?'
            : 'Review before sending'
      }
      close={close}
      back={step === 'details' ? undefined : () => set('details')}
    >
      {step === 'details' ? (
        <>
          {issue.relative_path && <code className="full-location">{findingLocation(issue)}</code>}
          {!hidden && <p>{issue.message}</p>}
          <Row value={issue.rule_id}>{analyzerName(issue.analyzer_id)}</Row>
          <Row value={issue.status}>{priority(issue.severity)}</Row>
          {!hidden && settings.data?.local_ai_enabled && (
            <Row
              disabled={busy}
              onClick={() => run(async () => answer((await api.findingLocalAI(scan.id, issue.id)).text))}
            >
              Explain on this computer
            </Row>
          )}
          {!hidden && settings.data?.cloud_ai_enabled && !settings.data.offline && (
            <Row
              disabled={busy}
              onClick={() =>
                run(async () => {
                  preview(await api.cloudAIPreview(scan.id, issue.id));
                  set('cloud');
                })
              }
            >
              Preview cloud request
            </Row>
          )}
          {advice && <p>{advice}</p>}
          {fp && <Notes id={scan.workspace_id} fingerprint={fp} />}
          {fp && (
            <Row
              disabled={busy}
              onClick={() =>
                issue.status === 'suppressed'
                  ? run(async () => {
                      await api.removeSuppression(scan.workspace_id, fp);
                      refresh();
                    })
                  : set('dismiss')
              }
            >
              {issue.status === 'suppressed' ? 'Restore issue' : 'Dismiss…'}
            </Row>
          )}
        </>
      ) : step === 'dismiss' && fp ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            const reason = String(new FormData(e.currentTarget).get('reason'));
            void run(async () => {
              await api.addSuppression(scan.workspace_id, fp, reason);
              refresh();
            });
          }}
        >
          <p>Hides this issue across the project until you restore it.</p>
          <input name="reason" aria-label="Reason" placeholder="Optional reason" maxLength={500} />
          <div className="actions">
            <button type="button" onClick={close}>
              Cancel
            </button>
            <button className="small" disabled={busy}>
              Dismiss
            </button>
          </div>
        </form>
      ) : (
        cloud && (
          <>
            <p>
              {cloud.endpoint} · {cloud.model}
            </p>
            <pre>{cloud.payload}</pre>
            <button
              disabled={busy}
              className="small"
              onClick={() =>
                run(async () => {
                  answer(
                    (
                      await api.cloudAISend(
                        scan.id,
                        issue.id,
                        cloud.payload_sha256,
                        cloud.confirmation_sha256,
                      )
                    ).text,
                  );
                  set('details');
                })
              }
            >
              Send this request
            </button>
          </>
        )
      )}
      {feedback}
    </Sheet>
  );
}

function Notes({ id, fingerprint }: { id: string; fingerprint: string }) {
  const notes = useLoad((signal) => api.findingNotes(id, fingerprint, { signal }), [id, fingerprint]);
  const [text, edit] = useState('');
  const { busy, run, feedback } = useTask();
  return (
    <details className="notes">
      <summary>Notes {notes.data?.length ? '(' + notes.data.length + ')' : ''}</summary>
      {!notes.data ? (
        <Pending resource={notes} />
      ) : (
        notes.data.map((note) => (
          <div key={note.id} className="row">
            <span>{note.text}</span>
            <button
              className="text"
              disabled={busy}
              onClick={() => {
                if (confirm('Delete this note?'))
                  void run(async () => {
                    await api.deleteFindingNote(id, fingerprint, note.id);
                    await notes.reload();
                  });
              }}
            >
              Delete
            </button>
          </div>
        ))
      )}
      <form
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => {
            await api.addFindingNote(id, fingerprint, text.trim());
            edit('');
            await notes.reload();
          });
        }}
      >
        <input
          aria-label="New note"
          placeholder="Add a note"
          value={text}
          onChange={(e) => edit(e.target.value)}
        />
        <button className="small" disabled={busy || !text.trim()}>
          Save note
        </button>
      </form>
      {feedback}
    </details>
  );
}
