import { useState } from 'react';
import {
  ChevronRight,
  CircleCheck,
  CircleDashed,
  CirclePause,
  FolderOpen,
  FolderGit2,
  Pin,
  ShieldCheck,
  Info,
  LoaderCircle,
  Plus,
  Search,
  ArrowDownWideNarrow,
  X,
} from 'lucide-react';
import { isTerminalScanState } from '../lib/scanEvents';
import { date } from '../lib/format';
import type { Workspace } from '../types';
import { Button } from './Controls';
import type { Open } from './ui';

function outcome(w: Workspace) {
  const s = w.latest_scan;
  if (w.root_missing) return { icon: Info, label: 'Folder unavailable', action: 'Manage', tone: 'warn' };
  if (!s) return { icon: CircleDashed, label: 'Not checked', action: 'Check', tone: 'muted' };
  if (!isTerminalScanState(s.state))
    return { icon: LoaderCircle, label: 'Checking…', action: 'View', tone: 'live' };
  if (s.state === 'completed_with_warnings')
    return { icon: Info, label: 'Partial results', action: 'Review', tone: 'warn' };
  if (s.state !== 'completed')
    return {
      icon: CirclePause,
      label: s.state === 'failed' ? 'Couldn’t finish' : s.state === 'cancelled' ? 'Cancelled' : 'Interrupted',
      action: 'Retry',
      tone: 'muted',
    };
  const count = s.total_findings;
  if (count == null || s.kind === 'diff')
    return {
      icon: Info,
      label: s.kind === 'diff' ? 'Changes checked' : 'Check complete',
      action: 'View',
      tone: 'live',
    };
  if (count === 0)
    return {
      icon: CircleCheck,
      label: s.profile === 'local' ? 'No local issues' : 'No issues found',
      action: 'Recheck',
      tone: 'ok',
    };
  return {
    icon: Info,
    label: count + (count === 1 ? ' issue' : ' issues'),
    action: 'Review',
    tone: s.critical_count || s.high_count ? 'danger' : 'warn',
  };
}
function spark(points: number[]) {
  if (points.length < 2) return <span aria-label="No trend yet">—</span>;
  if (new Set(points).size === 1) return <span>Unchanged</span>;
  const peak = Math.max(1, ...points);
  const line = points
    .map((n, i) => [2 + (80 * i) / (points.length - 1), 23 - (19 * n) / peak].join(','))
    .join(' ');
  return (
    <svg
      className="spark"
      viewBox="0 0 84 28"
      role="img"
      aria-label={'Recent issue counts ' + points.join(', ')}
    >
      <title>{points.join(' → ')}</title>
      <polyline points={line} />
    </svg>
  );
}
const orders = { recent: 'Last checked', name: 'Name', issues: 'Most issues' };
function bucket(w: Workspace) {
  const s = w.latest_scan;
  if (w.root_missing || (s && isTerminalScanState(s.state) && s.state !== 'completed')) return 'incomplete';
  if (s?.state === 'completed' && (s.total_findings ?? 0) > 0) return 'review';
  return 'other';
}
export function Projects({
  pins,
  togglePin,
  items,
  open,
  choose,
  start,
  busy,
}: {
  pins: string[];
  togglePin: (id: string) => void;
  busy: boolean;
  items: Workspace[];
  open: Open;
  choose: (id: string) => void;
  start: (w: Workspace) => void;
}) {
  const [q, search] = useState(''),
    [order, sort] = useState('recent');
  const [scope, setScope] = useState('all');
  const needle = q.trim().toLowerCase();
  const counts = { all: 0, review: 0, incomplete: 0, other: 0 };
  const visible = items.filter((w) => {
    if (needle && !(w.name + ' ' + w.root_path).toLowerCase().includes(needle)) return false;
    const status = bucket(w);
    counts.all++;
    counts[status]++;
    return scope === 'all' || status === scope;
  });
  const stamp = (w: Workspace) => w.latest_scan?.started_at || w.last_scan_at || '';
  visible.sort((a, b) =>
    order === 'name'
      ? a.name.localeCompare(b.name)
      : order === 'issues'
        ? (b.latest_scan?.total_findings ?? -1) - (a.latest_scan?.total_findings ?? -1)
        : stamp(b).localeCompare(stamp(a)),
  );
  const trend = items.some((w) => new Set(w.trend).size > 1);
  if (!items.length)
    return (
      <section className="empty intro">
        <span className="folder-tile">
          <FolderGit2 />
        </span>
        <h1>Open a project</h1>
        <p className="bodycopy">Choose a folder to check its files on this computer.</p>
        <Button variant="primary" onClick={() => open('add')}>
          <FolderOpen />
          Open folder
        </Button>
        <p className="assurance">
          <ShieldCheck />
          Local scans work offline and leave your files unchanged.
        </p>
      </section>
    );
  return (
    <section className="library">
      <div className="heading">
        <h1>Projects</h1>
        <Button variant="primary" onClick={() => open('add')}>
          <Plus />
          Add project
        </Button>
      </div>
      <div className="tools library-tools">
        <div className="finder">
          <Search />
          <input
            id="project-search"
            type="search"
            placeholder="Find a project"
            aria-label="Find a project"
            value={q}
            onChange={(e) => search(e.target.value)}
          />
          {q ? (
            <button aria-label="Clear search" onClick={() => search('')}>
              <X />
            </button>
          ) : (
            <kbd>Ctrl K</kbd>
          )}
        </div>
        <div className="switcher project-filters" role="group" aria-label="Project status">
          {Object.entries({ all: 'All', review: 'Needs review', incomplete: 'Incomplete' }).map(
            ([value, label]) => (
              <button key={value} aria-pressed={scope === value} onClick={() => setScope(value)}>
                {label}{' '}
                <span>
                  {counts[value as keyof typeof counts]}
                </span>
              </button>
            ),
          )}
        </div>
        <label className="sort" title="Sort projects">
          <ArrowDownWideNarrow aria-hidden />
          <select aria-label="Sort projects" value={order} onChange={(event) => sort(event.target.value)}>
            {Object.entries(orders).map(([value, label]) => (
              <option key={value} value={value}>{label}</option>
            ))}
          </select>
        </label>
      </div>
      {visible.length ? (
        <div className={'library-list' + (trend ? ' with-trend' : '')}>
          <div className="project-grid column-key" aria-hidden>
            <span>Project</span>
            <span />
            <span>Latest result</span>
            {trend && <span className="trend">Issue trend</span>}
            <span className="checked">Last checked</span>
            <span />
          </div>
          {visible.map((w) => {
            const { label, action, tone, icon: Icon } = outcome(w);
            const time = stamp(w);
            const pinned = pins.includes(w.id);
            return (
              <div className="project-grid project-row" key={w.id}>
                <button className="project-name" title={w.root_path} onClick={() => choose(w.id)}>
                  <span className="folder-tile">
                    <FolderGit2 />
                  </span>
                  <span className="ellipsis">
                    {w.name}
                    <small>{w.root_path}</small>
                  </span>
                </button>
                <button
                  className="icon pin"
                  aria-pressed={pinned}
                  aria-label={'Pin ' + w.name}
                  title={pinned ? 'Unpin project' : 'Pin project'}
                  onClick={() => togglePin(w.id)}
                >
                  <Pin />
                </button>
                <span className={'result ' + tone}>
                  <Icon />
                  {label}
                </span>
                {trend && <span className="trend">{spark(w.trend ?? [])}</span>}
                <time className="checked" dateTime={time}>
                  {time ? date(time) : '—'}
                </time>
                <Button
                  disabled={busy}
                  className="next-action"
                  variant="plain"
                  aria-label={action + ' ' + w.name}
                  onClick={() =>
                    ['Manage', 'Check', 'Retry', 'Recheck'].includes(action) ? start(w) : choose(w.id)
                  }
                >
                  {action}
                  <ChevronRight />
                </Button>
              </div>
            );
          })}
        </div>
      ) : (
        <div className="empty">
          <h2>No projects found</h2>
          <Button
            onClick={() => {
              search('');
              setScope('all');
            }}
          >
            Reset filters
          </Button>
        </div>
      )}
    </section>
  );
}
