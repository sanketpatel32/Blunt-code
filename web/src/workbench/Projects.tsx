import { useState } from 'react';
import * as Menu from '@radix-ui/react-dropdown-menu';
import {
  Check,
  ChevronRight,
  CircleCheck,
  CircleDashed,
  CirclePause,
  FolderOpen,
  Info,
  LoaderCircle,
  Plus,
  Search,
  SlidersHorizontal,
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
  return { icon: Info, label: count + (count === 1 ? ' issue' : ' issues'), action: 'Review', tone: 'warn' };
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
export function FolderArt({ big = false }: { big?: boolean }) {
  return (
    <span className={'folder-art' + (big ? ' large' : '')} aria-hidden>
      <i />
      <b />
      <span>‹ ›</span>
    </span>
  );
}
export function Projects({
  items,
  open,
  choose,
  start,
  busy,
}: {
  busy: boolean;
  items: Workspace[];
  open: Open;
  choose: (id: string) => void;
  start: (w: Workspace) => void;
}) {
  const [q, search] = useState(''),
    [order, sort] = useState('recent');
  const visible = items.filter((w) =>
    (w.name + ' ' + w.root_path).toLowerCase().includes(q.toLowerCase().trim()),
  );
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
        <FolderArt big />
        <h1>Open a project</h1>
        <Button variant="primary" onClick={() => open('add')}>
          <FolderOpen />
          Open folder
        </Button>
      </section>
    );
  return (
    <section className="library">
      <div className="heading">
        <h1>Projects</h1>
        <div className="tools">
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
          <Menu.Root modal={false}>
            <Menu.Trigger className="sort" aria-label="Sort projects" title="Sort projects">
              <SlidersHorizontal />
            </Menu.Trigger>
            <Menu.Portal>
              <Menu.Content className="sort-menu" align="end" sideOffset={6} collisionPadding={10}>
                <Menu.RadioGroup value={order} onValueChange={sort}>
                  {Object.entries({ recent: 'Last checked', name: 'Name', issues: 'Most issues' }).map(
                    ([value, label]) => (
                      <Menu.RadioItem key={value} value={value}>
                        {label}
                        <Menu.ItemIndicator>
                          <Check />
                        </Menu.ItemIndicator>
                      </Menu.RadioItem>
                    ),
                  )}
                </Menu.RadioGroup>
              </Menu.Content>
            </Menu.Portal>
          </Menu.Root>
          <Button variant="primary" onClick={() => open('add')}>
            <Plus />
            Add project
          </Button>
        </div>
      </div>
      {visible.length ? (
        <div className={'library-list' + (trend ? ' with-trend' : '')}>
          <div className="project-grid column-key" aria-hidden>
            <span>Name</span>
            <span>Latest result</span>
            {trend && <span className="trend">Issue trend</span>}
            <span className="checked">Last checked</span>
            <span />
          </div>
          {visible.map((w) => {
            const { label, action, tone, icon: Icon } = outcome(w);
            const time = stamp(w);
            const duplicate = items.some((p) => p.id !== w.id && p.name === w.name);
            const parent = w.root_path?.replaceAll('\\', '/').split('/').slice(0, -1).join('/');
            return (
              <div className="project-grid project-row" key={w.id}>
                <button className="project-name" title={w.root_path} onClick={() => choose(w.id)}>
                  <FolderArt />
                  <span className="ellipsis">
                    {w.name}
                    {duplicate && <small>{parent}</small>}
                  </span>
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
          <Button onClick={() => search('')}>Clear search</Button>
        </div>
      )}
    </section>
  );
}
