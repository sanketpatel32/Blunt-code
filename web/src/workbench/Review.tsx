import { Queue } from './Queue';
import { sensitive, priority, issueTitle as title } from './decisions';
import { useTask } from './useTask';
import { useEffect, useState } from 'react';
import { Info, LockKeyhole, Download, GitPullRequest } from 'lucide-react';
import { api, type CloudAIPreview } from '../api';
import { useLoad } from '../hooks/useLoad';
import { date, findingFixSuggestion, findingLocation, analyzerName } from '../lib/format';
import type { Finding, Scan } from '../types';
import { Blank, Pending, Row, Sheet, CopyText, type Open } from './ui';

const priorities = ['critical', 'high', 'medium', 'low', 'info'];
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
type ReviewProps = { scan: Scan; open: Open; query?: string; missing: boolean; root?: string; blocked?: boolean };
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
function Results({ scan, open, query, missing, root, blocked }: ReviewProps) {
  const [params, setParams] = useState(() => new URLSearchParams(query));
  const [page, setPage] = useState(Math.max(1, Number(params.get('page')) || 1));
  const [initialDetail, setInitialDetail] = useState<'first' | 'last'>();
  const [dialog, setDialog] = useState<'filter' | 'evidence' | 'warnings' | null>(null);
  const summary = useLoad((signal) => api.reportSummary(scan.id, { signal }), [scan.id]);
  const status = params.get('status') || 'new,persistent';
  const filters = Object.fromEntries(
    [...params].filter(
      ([k, v]) => !!v && ['q', 'severity', 'path', 'rule', 'analyzer', 'category', 'diff_class'].includes(k),
    ),
  );
  const filtered = Object.keys(filters).length > 0 || status !== 'new,persistent';
  const data = useLoad(
    (signal) =>
      api.findings(
        scan.id,
        { ...filters, sort: 'severity', order: 'desc', status, page: String(page), page_size: '50' },
        { signal },
      ),
    [scan.id, params, page, status],
  );
  const report = summary.data,
    list = data.data;
  if (!report || !list || data.error || summary.error)
    return (
      <section className="empty">
        <Pending resource={!report || summary.error ? summary : data} />
      </section>
    );
  const total = list.total;
  const counts = report.status_counts;
  const mismatch =
    !filtered &&
    scan.kind !== 'diff' &&
    ((scan.total_findings != null && total !== scan.total_findings) ||
      (counts?.new != null && counts.persistent != null && counts.new + counts.persistent !== total));
  const partial = scan.state === 'completed_with_warnings' || !!report.warnings?.length;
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
    setPage(1);
    setInitialDetail(undefined);
    close();
  }
  const warnings = dialog === 'warnings' && (
    <Sheet title="Check details" close={close}>
      {missing && <p>These are saved results. Restore the project folder to check again.</p>}
      {mismatch && <p>The saved total differs from the issue list. Run another check to confirm.</p>}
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
  const details = warning && (
    <button className="text" onClick={() => setDialog('warnings')}>
      <Info />
      {warning}
    </button>
  );
  if (!total && !filtered)
    return (
      <Blank
        success={!warning && scan.kind !== 'diff'}
        title={
          warning ||
          (scan.kind === 'diff'
            ? 'No issues listed for these changes'
            : scan.profile === 'local'
              ? 'No local issues found'
              : 'No active issues found')
        }
      >
        <p className="bodycopy">{when(scan)}</p>
        <div className="inline">
          {warning && (
            <button className="small" onClick={() => setDialog('warnings')}>
              Details
            </button>
          )}
          {!!counts?.suppressed && (
            <button className="text" onClick={() => open('dismissed')}>
              Dismissed ({counts.suppressed})
            </button>
          )}
          <button className="text" onClick={() => open('export')}>
            <Download />
            Export
          </button>
          <button className="text" onClick={() => open('ci')}>
            <GitPullRequest />
            Automate
          </button>
        </div>
        {warnings}
      </Blank>
    );
  if (!total)
    return (
      <Blank title="No matching issues">
        <button className="text" onClick={() => reset()}>
          Clear filters
        </button>
      </Blank>
    );
  return (
    <>
      <Queue
        key={page + ':' + params.toString()}
        {...{ scan, report, list, filtered, page, initialDetail, missing, root, open, details }}
        turn={(next, detail) => {
          setInitialDetail(detail);
          setPage(next);
        }}
        blocked={!!blocked || !!dialog}
        filter={() => setDialog('filter')}
        clear={() => reset()}
        context={when(scan)}
        advice={(issue) => <Advice scan={scan} issue={issue} />}
        evidence={(issue) => (
          <>
            <button className="tool issue-info" aria-label="Issue details" onClick={() => setDialog('evidence')}>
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
                  void data.reload();
                  void summary.reload();
                }}
              />
            )}
          </>
        )}
      />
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
            <label className="row">
              Status
              <select name="status" defaultValue={status}>
                <option value="new,persistent">Active</option>
                <option value="new">New</option>
                <option value="persistent">Still present</option>
                <option value="suppressed">Dismissed</option>
              </select>
            </label>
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
    </>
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
      issue.relative_path && (!hidden || reveal) ? api.findingPreview(scan.id, issue.id, { signal }) : null,
    [scan.id, issue.id, reveal],
  );
  const lines = preview.data?.lines
    ?.filter((l) => (issue.start_line ? l.number === issue.start_line : true))
    .slice(0, 4);
  if (hidden)
    return (
      <>
        <h1 tabIndex={-1}>Is this a real password or key?</h1>
        <p className="bodycopy">
          If it works, revoke it and move its replacement to a secret manager. Choose “Not a secret” for a dummy
          value.
        </p>
        {issue.relative_path && !!issue.start_line && (
          <div className="protected-line">
            <LockKeyhole />
            {reveal ? (
              <code>{preview.loading ? 'Loading…' : (lines?.[0]?.text ?? 'Line unavailable')}</code>
            ) : (
              <span aria-label="Line hidden">••••••••••••</span>
            )}
            <button className="small" aria-pressed={reveal} onClick={() => show(!reveal)}>
              {reveal ? 'Hide' : 'Reveal line'}
            </button>
          </div>
        )}
      </>
    );
  const label = title(issue);
  const guide = issue.remediation?.trim();
  const headline = guide && guide.length < 120 ? guide : label;
  const more = guide && guide !== headline ? guide : issue.message;
  return (
    <>
      <h1 tabIndex={-1}>{headline}</h1>
      {more && more !== headline && (more !== label || headline !== label) && <p className="bodycopy">{more}</p>}
      {(!!lines?.length || fix) && (
        <div role="group" className="code" aria-label="Code" tabIndex={0}>
          {lines?.map((l) => (
            <div key={l.number}>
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
      {preview.error && <p className="muted">Source unavailable</p>}
      {fix ? (
        <CopyText value={fix} label="Copy suggestion" />
      ) : (
        <CopyText
          label="Copy issue"
          value={[findingLocation(issue), issue.message, guide].filter(Boolean).join('\n')}
        />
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
        step === 'details' ? 'Issue details' : step === 'dismiss' ? 'Dismiss this issue?' : 'Review before sending'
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
                    (await api.cloudAISend(scan.id, issue.id, cloud.payload_sha256, cloud.confirmation_sha256))
                      .text,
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
