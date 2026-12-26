import { useTask } from './useTask';
import { useState, type ReactNode } from 'react';
import { FolderOpen, Plus, Globe } from 'lucide-react';
import { api } from '../api';
import { openSigned } from '../session';
import { useLoad } from '../hooks/useLoad';
import type { Workspace, Scan } from '../types';
import { date } from '../lib/format';
import { isTerminalScanState } from '../lib/scanEvents';
import { CopyText, Pending, Sheet, Row, type Open, type Panel } from './ui';
import { Preferences } from './Preferences';
import { CheckSetup, ProfileDescription } from './CheckSetup';

type Context = {
  projects: Workspace[];
  current?: Workspace;
  scan?: Scan;
  panel: Panel;
  open: Open;
  view: (id: string) => void;
  choose: (id: string) => void;
  close: () => void;
  refresh: () => void;
};
export function Panels(ctx: Context) {
  const { projects, current: w, scan, panel, open, view, choose, close, refresh } = ctx;
  const [profile, setProfile] = useState(panel === 'security' ? 'pentest' : scan?.profile || 'local');
  const [path, setPath] = useState(''),
    [name, setName] = useState(w?.name ?? ''),
    [q, search] = useState('');
  const { busy, run, feedback } = useTask();
  const sheet = (title: string, body: ReactNode, parent?: Panel) => (
    <Sheet title={title} close={close} back={parent ? () => open(parent) : undefined}>
      {body}
      {feedback}
    </Sheet>
  );
  const link = (label: string, key: Panel) => <Row onClick={() => open(key)}>{label}</Row>;
  if (panel === 'projects')
    return sheet(
      'Projects',
      <>
        {projects.length > 6 && (
          <input
            type="search"
            placeholder="Find project"
            aria-label="Find project"
            value={q}
            onChange={(e) => search(e.target.value)}
          />
        )}
        {projects
          .filter((p) => p.name.toLowerCase().includes(q.toLowerCase()))
          .map((p) => (
            <Row key={p.id} selected={p.id === w?.id} onClick={() => choose(p.id)}>
              <span title={p.root_path}>
                {p.name}
                {projects.some((v) => v.id !== p.id && v.name === p.name) && (
                  <span className="desc">{p.root_path}</span>
                )}
              </span>
            </Row>
          ))}
        <div className="actions">
          <button className="text" onClick={() => open('add')}>
            <Plus />
            Add folder
          </button>
          {w && (
            <button className="small" onClick={() => open('project')}>
              Manage
            </button>
          )}
        </div>
      </>,
    );
  if (panel === 'add')
    return sheet(
      'Open a folder',
      <form
        className="new-project"
        onSubmit={(e) => {
          e.preventDefault();
          void run(async () => {
            const next = await api.createWorkspace({ root_path: path.trim() });
            choose(next.id);
          });
        }}
      >
        <button
          type="button"
          className="small"
          disabled={busy}
          onClick={() =>
            run(async () => {
              const result = await api.selectFolder();
              if (result.path) setPath(result.path);
            })
          }
        >
          <FolderOpen />
          Browse folders
        </button>
        <p>
          <input
            aria-label="Folder path"
            value={path}
            onChange={(e) => setPath(e.target.value)}
            placeholder="Or paste a folder path"
            required
          />
        </p>
        <button className="small check" disabled={busy || !path.trim()}>
          Add project
        </button>
      </form>,
      w ? 'projects' : undefined,
    );
  if (panel === 'ci' && scan)
    return (
      <Sheet wide title="Automate checks" close={close}>
        <Automation scan={scan} />
      </Sheet>
    );
  if (panel === 'export' && scan)
    return sheet(
      'Export report',
      <>
        {(['html', 'json', 'csv', 'sarif', 'md'] as const).map((f) => (
          <Row
            key={f}
            disabled={busy}
            onClick={() =>
              run(() => openSigned(f === 'md' ? api.markdownUrl(scan.id) : api.exportUrl(scan.id, f)))
            }
          >
            {f === 'md' ? 'Markdown' : f.toUpperCase()}
          </Row>
        ))}
      </>,
    );
  if (w) {
    if (panel === 'project')
      return sheet(
        'Manage project',
        <>
          <p className="muted">{w.root_path}</p>
          {link('Rename', 'rename')}
          {link('Files and folders', 'files')}
          {link('File patterns', 'patterns')}
          {link('Dismissed issues', 'dismissed')}
          {w.pr_repository && link('Pull requests', 'pulls')}
          {link('Remove project…', 'remove')}
        </>,
        'projects',
      );
    if (panel === 'rename')
      return sheet(
        'Rename project',
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void run(async () => {
              await api.updateWorkspace(w.id, { name: name.trim() });
              refresh();
              close();
            });
          }}
        >
          <input value={name} aria-label="Project name" onChange={(e) => setName(e.target.value)} />
          <button className="small" disabled={!name.trim() || busy}>
            Save
          </button>
        </form>,
        'project',
      );
    if (panel === 'remove')
      return sheet(
        'Remove this project?',
        <>
          <p>This deletes its saved results and settings. Your source files stay on disk.</p>
          <div className="actions">
            <button onClick={close}>Cancel</button>
            <button
              className="small"
              disabled={busy}
              onClick={() =>
                run(async () => {
                  await api.deleteWorkspace(w.id);
                  choose('');
                })
              }
            >
              Remove
            </button>
          </div>
        </>,
        'project',
      );
    if (panel === 'patterns') return sheet('File patterns', <Patterns id={w.id} close={close} />, 'project');
    if (panel === 'comparison' && scan) return sheet('Compare checks', <Comparison scan={scan} />, 'history');
    if (panel === 'history')
      return sheet(
        'History',
        <>
          {scan?.state.startsWith('completed') && (
            <button className="text" onClick={() => open('comparison')}>
              Compare with an earlier check
            </button>
          )}
          <HistoryList id={w.id} view={view} selected={scan?.id} />
        </>,
      );
    if (panel === 'dismissed') return sheet('Dismissed issues', <Dismissed id={w.id} />, 'project');
    if (panel === 'pulls') return sheet('Scan pull request', <Pulls id={w.id} view={view} />);
    if (['check', 'files', 'security', 'profiles', 'setup', 'advanced'].includes(panel))
      return <CheckSetup {...{ w, open, close, panel, view, profile, setProfile }} />;
  }
  return <Preferences {...{ open, panel, close }} />;
}

function HistoryList({ id, view, selected }: { id: string; view: (id: string) => void; selected?: string }) {
  const [page, set] = useState(1);
  const list = useLoad((signal) => api.scansPage(id, page, 25, { signal }), [page, id]);
  if (!list.data) return <Pending resource={list} />;
  return (
    <>
      {!list.data.total && <p>No checks yet.</p>}
      {list.data.items.map((s) => (
        <Row
          key={s.id}
          selected={selected === s.id}
          onClick={() => view(s.id)}
          value={
            s.state === 'completed'
              ? s.total_findings == null
                ? 'Completed'
                : s.total_findings === 0
                  ? 'No issues'
                  : s.total_findings === 1
                    ? '1 issue'
                    : s.total_findings + ' issues'
              : s.state === 'completed_with_warnings'
                ? 'Incomplete'
                : isTerminalScanState(s.state)
                  ? s.state
                  : 'In progress'
          }
        >
          <span>
            {date(s.started_at)}
            <span className="desc">{s.profile === 'pentest' ? 'Security' : s.profile}</span>
          </span>
        </Row>
      ))}
      {(page > 1 || list.data.has_next) && (
        <div className="actions">
          <button className="small" disabled={page === 1} onClick={() => set(page - 1)}>
            Previous
          </button>
          <button className="small" disabled={!list.data.has_next} onClick={() => set(page + 1)}>
            Next
          </button>
        </div>
      )}
    </>
  );
}
function Dismissed({ id }: { id: string }) {
  const list = useLoad((signal) => api.suppressions(id, { signal }), [id]);
  const { busy, run, feedback } = useTask();
  if (!list.data) return <Pending resource={list} />;
  return (
    <>
      {!list.data.length && <p>No dismissed issues.</p>}
      {list.data.map((s) => (
        <Row
          key={s.fingerprint}
          disabled={busy}
          value="Restore"
          onClick={() =>
            run(async () => {
              await api.removeSuppression(id, s.fingerprint);
              await list.reload();
            })
          }
        >
          {s.reason || s.fingerprint.slice(0, 12)}
        </Row>
      ))}
      {feedback}
    </>
  );
}
function Pulls({ id, view }: { id: string; view: (s: string) => void }) {
  const [input, setInput] = useState('');
  const [profile, setProfile] = useState('local');
  const prs = useLoad((signal) => api.pullRequests(id, undefined, { signal }), [id]);
  const { busy, run, feedback } = useTask();
  const unavailable = prs.error?.startsWith('WORKSPACE_REMOTE_UNSUPPORTED:')
    ? 'Open a Git project with a supported origin to scan a PR.'
    : prs.error?.startsWith('OFFLINE:')
      ? 'Turn off offline mode in Settings to scan a PR.'
      : '';
  const ref = input.trim().replace(/^#(?=\d+$)/, '');
  if (unavailable) return <p>{unavailable}</p>;
  return (
    <>
      <form
        className="pr-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (!busy && ref) void run(async () => view((await api.startPRScan(id, ref, profile)).id));
        }}
      >
        <label htmlFor="pr-number">PR number or URL</label>
        <input
          id="pr-number"
          placeholder="#123"
          autoComplete="off"
          disabled={busy}
          value={input}
          onChange={(e) => setInput(e.target.value)}
        />
        <div className="switcher" role="group" aria-label="PR scan type">
          {['local', 'quick', 'standard', 'deep'].map((key) => (
            <button
              type="button"
              key={key}
              disabled={busy}
              aria-pressed={profile === key}
              onClick={() => setProfile(key)}
            >
              {key[0].toUpperCase() + key.slice(1)}
            </button>
          ))}
        </div>
        <ProfileDescription profile={profile} />
        <div className="notice warning">
          <Globe />
          <span>
            All PR scans fetch code from the remote, including Local.
            {profile !== 'local' && ' Tools may download and contact external services.'}
          </span>
        </div>
        <small>Review starts with introduced issues. No comment is posted.</small>
        {feedback}
        <div className="actions">
          <button className="small check" disabled={busy || !ref}>
            {busy ? 'Starting…' : 'Scan PR'}
          </button>
        </div>
      </form>
      {prs.error ? (
        <p>
          Couldn’t list open requests. Enter a number or URL above, or{' '}
          <button className="text" onClick={prs.reload}>
            retry
          </button>
          .
        </p>
      ) : !prs.data ? (
        <Pending resource={prs} />
      ) : !prs.data.items?.length ? (
        <p>No open pull requests.</p>
      ) : (
        prs.data.items.map((p) => (
          <Row
            key={p.number}
            disabled={busy}
            selected={ref === String(p.number)}
            onClick={() => setInput('#' + p.number)}
          >
            #{p.number} {p.title}
          </Row>
        ))
      )}
    </>
  );
}

function Comparison({ scan }: { scan: Scan }) {
  const list = useLoad((signal) => api.scans(scan.workspace_id, { signal }), [scan.workspace_id]);
  const [base, choose] = useState('');
  const diff = useLoad(async () => (base ? api.compareScans(scan.id, base) : null), [scan.id, base]);
  const earlier = list.data?.filter(
    (s) =>
      s.state.startsWith('completed') &&
      s.id !== scan.id &&
      s.started_at &&
      scan.started_at &&
      Date.parse(s.started_at) < Date.parse(scan.started_at),
  );
  if (!earlier) return <Pending resource={list} />;
  if (!earlier.length) return <p>No earlier completed checks.</p>;
  if (!base)
    return (
      <>
        {earlier.map((s) => (
          <Row key={s.id} value={s.profile} onClick={() => choose(s.id)}>
            {date(s.started_at)}
          </Row>
        ))}
      </>
    );
  const result = diff.data;
  return (
    <>
      <button className="text" onClick={() => choose('')}>
        Change comparison
      </button>
      {!result ? (
        <Pending resource={diff} />
      ) : !result.available ? (
        <p>{result.reason || 'These checks can’t be compared.'}</p>
      ) : (
        <>
          <p>
            {date(earlier.find((s) => s.id === base)?.started_at)} → {date(scan.started_at)}
          </p>
          <Row value={result.summary?.new}>New</Row>
          <Row value={result.summary?.persistent}>Still present</Row>
          <Row value={result.summary?.fixed}>Fixed</Row>
          {!!result.not_evaluated?.length && (
            <p>{result.not_evaluated.length} tools didn’t finish. Their results are excluded.</p>
          )}
        </>
      )}
    </>
  );
}

type Pattern = { rule_type: 'include' | 'exclude'; pattern: string; enabled?: boolean };
function Patterns({ id, close }: { id: string; close: () => void }) {
  const saved = useLoad((signal) => api.rules(id, { signal }), [id]);
  const [draft, change] = useState<Pattern[]>();
  const { busy, run, feedback } = useTask();
  if (!saved.data) return <Pending resource={saved} />;
  const rules = draft ?? (saved.data.rules as Pattern[]);
  return (
    <>
      {rules.map((item, i) => (
        <div className="row" key={i}>
          <select
            aria-label={'Action ' + (i + 1)}
            value={item.rule_type}
            onChange={(e) =>
              change(
                rules.map((r, j) =>
                  i === j ? { ...r, rule_type: e.target.value as Pattern['rule_type'] } : r,
                ),
              )
            }
          >
            <option value="exclude">Exclude</option>
            <option value="include">Include</option>
          </select>
          <input
            aria-label={'Pattern ' + (i + 1)}
            placeholder="build/**"
            value={item.pattern}
            onChange={(e) => change(rules.map((r, j) => (i === j ? { ...r, pattern: e.target.value } : r)))}
          />
          <button
            className="icon"
            aria-label={'Remove pattern ' + (i + 1)}
            onClick={() => change(rules.filter((_, j) => j !== i))}
          >
            ×
          </button>
        </div>
      ))}
      <div className="actions">
        <button
          className="text"
          onClick={() => change([...rules, { rule_type: 'exclude', enabled: true, pattern: '' }])}
        >
          Add pattern
        </button>
        <button
          className="small check"
          disabled={!draft || busy || rules.some((r) => !r.pattern.trim())}
          onClick={() =>
            run(async () => {
              await api.saveRules(id, rules);
              close();
            })
          }
        >
          Save
        </button>
      </div>
      {feedback}
    </>
  );
}

function Automation({ scan }: { scan: Scan }) {
  const [github, select] = useState(true);
  const [baseline, setBaseline] = useState(false);
  const { run, busy, feedback } = useTask();
  const command =
    'bluntcode scan . --profile local --fail-on high+' + (baseline ? ' --baseline baseline.sarif' : '');
  const snippet = github
    ? `name: Blunt Code
on:
  push:
    branches: [main]
permissions:
  contents: read
jobs:
  check:
    runs-on: [self-hosted, windows]
    steps:
      - uses: actions/checkout@v4
      - run: ${command}`
    : `blunt-code:
  tags: [windows]
  rules:
    - if: '$CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH'
  script:
    - ${command}`;
  return (
    <>
      <div className="switcher">
        {['GitHub Actions', 'GitLab CI'].map((name, i) => (
          <button key={name} aria-pressed={github === (i === 0)} onClick={() => select(i === 0)}>
            {name}
          </button>
        ))}
      </div>
      <p>
        Use a trusted Windows runner with Blunt Code on its PATH. High and critical findings fail the check.
      </p>
      <label className="baseline">
        <input type="checkbox" checked={baseline} onChange={(e) => setBaseline(e.target.checked)} />
        Only fail on new issues
      </label>
      {baseline && (
        <>
          <p>
            Save the report as baseline.sarif in the project root. Review it for sensitive data before
            committing.
          </p>
          <button
            className="text"
            disabled={busy}
            onClick={() => run(() => openSigned(api.exportUrl(scan.id, 'sarif')))}
          >
            Download baseline
          </button>
          {feedback}
        </>
      )}
      <div className="pair workflow-actions">
        {' '}
        <code className="workflow-path">{github ? '.github/workflows/blunt.yml' : '.gitlab-ci.yml'}</code>
        <CopyText key={snippet} value={snippet} label="Copy workflow" />
      </div>{' '}
      <pre className="workflow" tabIndex={0}>
        {snippet}
      </pre>
    </>
  );
}
