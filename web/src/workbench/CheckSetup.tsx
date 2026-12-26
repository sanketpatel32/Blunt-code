import { useTask } from './useTask';
import { useState } from 'react';
import { Folder, FolderGit2, File, SlidersHorizontal, Wrench, Globe, ShieldCheck, Play } from 'lucide-react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import type { Workspace, PathOverride, TreeNode } from '../types';
import { formatBytes } from '../lib/format';
import { Pending, Row, Sheet, Toggle, type Open, type Panel } from './ui';

const profiles: Record<string, [string, string]> = {
  local: ['Local', 'Built-in checks only. No tool downloads.'],
  quick: ['Quick', 'Run matching linters for everyday changes.'],
  standard: ['Standard', 'Check code with the tools that match this project.'],
  deep: ['Deep', 'Run all enabled checks that apply to these files.'],
  pentest: ['Security', 'Run security checks on files without probing a live site.'],
};
export function ProfileDescription({ profile }: { profile: string }) {
  return <p className="muted">{profiles[profile]?.[1]}</p>;
}
type Setup = {
  w: Workspace;
  open: Open;
  close: () => void;
  panel: Panel;
  view: (id: string) => void;
  profile: string;
  setProfile: (p: string) => void;
};
export function CheckSetup({ w, open, close, panel, view, profile, setProfile }: Setup) {
  const [jobs, setJobs] = useState(''),
    [incremental, setIncremental] = useState(false);
  const plan = useLoad((signal) => api.scanPlan(w.id, profile, { signal }), [w.id, profile, panel]);
  const { busy, run, feedback } = useTask();
  const back = () => open('check');
  if (panel === 'files')
    return (
      <Sheet title="Files" close={close} back={back}>
        <Files id={w.id} done={back} />
      </Sheet>
    );
  if (panel === 'advanced')
    return (
      <Sheet title="Check options" close={close} back={back}>
        <Toggle value={incremental} change={setIncremental}>
          Reuse unchanged results
        </Toggle>
        <label className="row">
          Parallel jobs
          <input
            type="number"
            min={1}
            max={32}
            value={jobs}
            placeholder="Auto"
            onChange={(e) => setJobs(e.target.value)}
          />
        </label>
        <button
          className="small"
          onClick={back}
          disabled={!!jobs && (!Number.isInteger(+jobs) || +jobs > 32 || +jobs < 1)}
        >
          Done
        </button>
      </Sheet>
    );
  const p = plan.data;
  const checks = p?.analyzers?.filter((a) => a.planned) ?? [];
  const network = checks.filter((c) => c.network === 'outbound');
  const downloads = checks.filter((c) => !c.ready && c.managed_tool);
  const disclosure =
    p &&
    Array.isArray(p.analyzers) &&
    checks.length > 0 &&
    (network.length || downloads.length ? (
      <div className="notice warning" role="status">
        <Globe />
        <div>
          {!!downloads.length && (
            <p>
              May download {downloads.map((c) => c.display_name).join(', ')}
              {p.setup?.download_bytes ? ' (about ' + formatBytes(p.setup.download_bytes) + ')' : ''}.
            </p>
          )}
          {!!network.length && <p>Network access · {network.map((c) => c.display_name).join(', ')}</p>}
        </div>
      </div>
    ) : (
      <div className="notice" role="status">
        <ShieldCheck />
        No planned tool needs external network access.
      </div>
    ));
  if (panel === 'setup')
    return (
      <Sheet title="What will run" close={close} back={back}>
        {!p ? (
          <Pending resource={plan} />
        ) : (
          checks.map((c) => (
            <Row key={c.id} value={c.ready ? 'Ready' : c.managed_tool ? 'Download' : 'Unavailable'}>
              <span>
                {c.display_name}
                {c.network_note && <span className="desc">{c.network_note}</span>}
              </span>
            </Row>
          ))
        )}
        {disclosure}
      </Sheet>
    );
  return (
    <Sheet title="Scan project" close={close}>
      <div className="plan-name">
        <FolderGit2 />
        {w.name} <small>{w.root_path}</small>
      </div>
      <div className="switcher profiles">
        {Object.entries(profiles).map(([key, [label]]) => (
          <button key={key} aria-pressed={key === profile} onClick={() => setProfile(key)}>
            {label}
          </button>
        ))}
      </div>
      <ProfileDescription profile={profile} />
      <div className="settings-group">
        <Row onClick={() => open('files')} value={p ? p.selected_files + ' selected' : '…'}>
          <File />
          Files
        </Row>
        <Row onClick={() => open('setup')} value={p ? checks.length + ' planned' : '…'}>
          <Wrench />
          Tools
        </Row>
        <Row onClick={() => open('advanced')}>
          <SlidersHorizontal />
          Options
        </Row>
      </div>
      {!p ? (
        <Pending resource={plan} />
      ) : (
        <>
          {disclosure}
          {p.selected_files > 0 && !checks.length && (
            <p>No matching checks. Choose a different profile or adjust Files.</p>
          )}
          {p.selected_files === 0 && <p>No supported files selected.</p>}
          {w.root_missing && <p>Restore the project folder to continue.</p>}
        </>
      )}
      <div className="actions">
        <button className="text" onClick={close}>
          Cancel
        </button>
        <button
          className="small check"
          disabled={
            !p?.selected_files ||
            !checks.length ||
            busy ||
            w.root_missing ||
            (!!jobs && (!Number.isInteger(+jobs) || +jobs < 1 || +jobs > 32))
          }
          onClick={() =>
            run(async () => {
              const s = await api.startScan(w.id, profile, undefined, {
                jobs: jobs ? +jobs : undefined,
                incremental,
              });
              view(s.id);
            })
          }
        >
          <Play />
          {busy ? 'Starting…' : 'Start scan'}
        </button>
      </div>
      {feedback}
    </Sheet>
  );
}
function Files({ id, done }: { id: string; done: () => void }) {
  const [path, setPath] = useState('');
  const saved = useLoad((signal) => api.pathOverrides(id, { signal }), [id]);
  const tree = useLoad(() => api.tree(id, path || undefined), [id, path]);
  const [draft, setDraft] = useState<PathOverride[]>();
  const items = draft ?? saved.data ?? [];
  const { busy, run, feedback } = useTask();
  function included(n: TreeNode) {
    const rule = items
      .filter((o) => o.relative_path === n.path || n.path.startsWith(o.relative_path + '/'))
      .sort((a, b) => b.relative_path.length - a.relative_path.length)[0];
    return rule ? rule.mode === 'include' : n.included !== false;
  }
  function toggle(n: TreeNode) {
    setDraft([
      ...items.filter((o) => o.relative_path !== n.path && !o.relative_path.startsWith(n.path + '/')),
      { relative_path: n.path, mode: included(n) ? 'exclude' : 'include' },
    ]);
  }
  return (
    <>
      {path && (
        <button className="text" onClick={() => setPath(path.split('/').slice(0, -1).join('/'))}>
          ← {path}
        </button>
      )}
      {!saved.data ? (
        <Pending resource={saved} />
      ) : !tree.data ? (
        <Pending resource={tree} />
      ) : (
        tree.data.map((n) => (
          <div key={n.path} className="row">
            <input type="checkbox" aria-label={n.name} checked={included(n)} onChange={() => toggle(n)} />
            {n.type === 'directory' ? (
              <button className="inline" onClick={() => setPath(n.path)}>
                <Folder />
                {n.name}
              </button>
            ) : (
              <span className="inline">
                <File />
                {n.name}
              </span>
            )}
          </div>
        ))
      )}
      <div className="actions">
        <button className="text" disabled={!draft} onClick={() => setDraft(undefined)}>
          Reset
        </button>
        <button
          className="small check"
          disabled={busy || !draft}
          onClick={() =>
            run(async () => {
              await api.savePathOverrides(id, items);
              done();
            })
          }
        >
          Save selection
        </button>
      </div>
      {feedback}
    </>
  );
}
