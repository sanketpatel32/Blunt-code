import { useEffect, useState } from 'react';
import {
  ChevronLeft,
  History,
  Settings,
  Ellipsis,
  RefreshCw,
  Play,
  GitPullRequest,
  FolderOpen,
} from 'lucide-react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import { href, parseRoute, type Route } from '../lib/router';
import { isTerminalScanState, stageLabels } from '../lib/scanEvents';
import type { Scan, Workspace } from '../types';
import { Projects } from './Projects';
import { Button } from './Controls';
import { Panels } from './Panels';
import { Blank, Pending, type Panel } from './ui';
import { Review } from './Review';
import { useTask } from './useTask';

const destination: Partial<Record<Route['page'], Panel>> = {
  settings: 'settings',
  files: 'files',
  cli: 'cli',
  tools: 'tools',
  about: 'about',
  history: 'history',
  pentest: 'security',
  pulls: 'pulls',
  rules: 'advanced',
};
export function Workbench() {
  const [route, navigate] = useState(() => parseRoute());
  const [panel, open] = useState<Panel | null>(destination[route.page] ?? null);
  const [target, setTarget] = useState<string>();
  const projects = useLoad(api.workspaces, []);
  const items = projects.data ?? [];
  const requested = route.page === 'scan' ? route.id : undefined;
  const direct = useLoad(async (signal) => (requested ? api.scan(requested, { signal }) : null), [requested]);
  const id = requested
    ? direct.data?.workspace_id
    : (route.id ?? (route.page === 'pentest' || route.page === 'rules' ? items[0]?.id : undefined));
  const current = items.find((p) => p.id === id);
  const modalProject = target ? items.find((p) => p.id === target) : current;
  const managing = panel === 'project' ? modalProject?.id : undefined;
  const info = useLoad(async (signal) => (managing ? api.workspace(managing, { signal }) : null), [managing]);
  const recent = useLoad(
    async (signal) => (id && !requested ? api.scansPage(id, 1, 1, { signal }) : null),
    [id, requested],
  );
  const latest = recent.data?.items[0]?.id ?? current?.latest_scan?.id;
  const detail = useLoad(
    async (signal) => (!requested && latest ? api.scan(latest, { signal }) : null),
    [requested, latest],
  );
  const data = requested ? direct : detail;
  const scan = data.data ?? undefined;
  const running = !!scan && !isTerminalScanState(scan.state);
  const polling = running
    ? data
    : !id && items.some((w) => w.latest_scan && !isTerminalScanState(w.latest_scan.state))
      ? projects
      : null;
  const refresh = polling?.reload,
    waiting = polling?.loading;
  useEffect(() => {
    if (!refresh || waiting) return;
    const timer = setInterval(() => void refresh(), 2000);
    return () => clearInterval(timer);
  }, [refresh, waiting]);
  useEffect(() => {
    const pop = () => {
      const r = parseRoute();
      navigate(r);
      setTarget(undefined);
      open(destination[r.page] ?? null);
    };
    const key = (e: KeyboardEvent) => {
      if (document.querySelector('dialog[open]') || !(e.metaKey || e.ctrlKey)) return;
      if (e.key.toLowerCase() === 'k') {
        e.preventDefault();
        const input = document.querySelector<HTMLInputElement>('#project-search');
        if (input) {
          input.focus();
          input.select();
        } else open(items.length ? 'projects' : 'add');
      }
      if (e.key === ',') {
        e.preventDefault();
        open('settings');
      }
    };
    window.addEventListener('popstate', pop);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('popstate', pop);
      window.removeEventListener('keydown', key);
    };
  }, [items.length]);
  function go(next: Route) {
    history.pushState({}, '', href(next));
    navigate(next);
    open(null);
    setTarget(undefined);
    void projects.reload();
    if (next.page === 'workspace' && next.id === id) void recent.reload();
  }
  const choose = (next: string) => go(next ? { page: 'workspace', id: next } : { page: 'start' });
  function close() {
    if (destination[route.page]) {
      const next: Route = id ? { page: 'workspace', id } : { page: 'start' };
      history.replaceState({}, '', href(next));
      navigate(next);
    }
    setTarget(undefined);
    open(null);
  }
  const view = (next: string) => go({ page: 'scan', id: next });
  const quick = useTask();
  function start(w: Workspace) {
    const last = w.latest_scan;
    if (
      !w.root_missing &&
      last?.state === 'completed' &&
      last.total_findings === 0 &&
      last.profile === 'local' &&
      last.kind !== 'diff'
    ) {
      void quick.run(async () => {
        const plan = await api.scanPlan(w.id, 'local');
        if (
          plan.selected_files &&
          plan.analyzers?.some((a) => a.planned) &&
          !plan.analyzers.some((a) => a.planned && (a.network === 'outbound' || !a.ready))
        ) {
          view((await api.startScan(w.id, 'local')).id);
        } else {
          setTarget(w.id);
          open('check');
        }
      });
    } else {
      setTarget(w.id);
      open(w.root_missing ? 'project' : 'check');
    }
  }
  const pending =
    !projects.data || projects.error
      ? projects
      : requested && !direct.data
        ? direct
        : !current && id && projects.loading
          ? projects
          : id && !requested && !recent.data
            ? recent
            : latest && !requested && !detail.data
              ? detail
              : null;
  const home = !requested && !id && route.page !== 'not-found';
  return (
    <div className="window">
      <header className="toolbar">
        {home ? (
          <div className="wordmark">
            <img src="/workbench.svg" alt="" />
            Blunt Code
          </div>
        ) : (
          <>
            <Button className="back-home" variant="plain" onClick={() => choose('')}>
              <ChevronLeft />
              Projects
            </Button>
            {current && (
              <>
                <span className="separator" />
                <button className="current" title={current.root_path} onClick={() => open('project')}>
                  <span className="ellipsis">{current.name}</span>
                  <Ellipsis />
                </button>
              </>
            )}
          </>
        )}
        <nav aria-label="App">
          {current && (
            <>
              <Button variant="plain" aria-label="History" title="History" onClick={() => open('history')}>
                <History />
                <span className="wide-label">History</span>
              </Button>
              {!running && !current.root_missing && (
                <>
                  <Button onClick={() => open('pulls')} title="Scan a pull request">
                    <GitPullRequest /> Scan PR
                  </Button>
                  <Button variant="primary" onClick={() => open('check')}>
                    <Play /> Scan<span className="wide-label">project</span>
                  </Button>
                </>
              )}
            </>
          )}
          <Button
            variant="plain"
            className="icon"
            aria-label="Settings"
            title="Settings (Ctrl+,)"
            onClick={() => open('settings')}
          >
            <Settings />
          </Button>
        </nav>
      </header>
      <main key={route.page + ':' + (id ?? '') + ':' + (requested ?? '')}>
        {pending ? (
          <div className="empty">
            <Pending resource={pending} />
          </div>
        ) : home ? (
          <>
            {quick.feedback}
            <Projects busy={quick.busy} items={items} {...{ open, choose, start }} />
          </>
        ) : !current || route.page === 'not-found' ? (
          <Blank title="Project unavailable">
            <Button onClick={() => choose('')}>View projects</Button>
          </Blank>
        ) : !scan ? (
          <Blank title={current.root_missing ? 'Folder unavailable' : 'Ready to scan'}>
            {current.root_missing && (
              <Button onClick={() => start(current)}>
                <FolderOpen /> Manage project
              </Button>
            )}
          </Blank>
        ) : running ? (
          <Progress scan={scan} reload={data.reload} />
        ) : (
          <Review
            key={scan.id + (route.q ?? '')}
            scan={scan}
            open={open}
            query={route.q}
            root={current.root_path}
            blocked={!!panel}
            missing={!!current.root_missing}
          />
        )}
      </main>
      {panel && (
        <Panels
          {...{
            panel,
            projects: items,
            current: info.data ?? modalProject,
            scan: target ? modalProject?.latest_scan : scan,
            open,
            view,
            choose,
            close,
          }}
          refresh={() => {
            void projects.reload();
            void recent.reload();
          }}
        />
      )}
    </div>
  );
}
function Progress({ scan, reload }: { scan: Scan; reload: () => void }) {
  const { busy, run, feedback } = useTask();
  return (
    <div className="empty">
      <RefreshCw className="spin" />
      <h1>{stageLabels[scan.state] ?? 'Checking files…'}</h1>
      <progress aria-label="Check in progress" />
      <Button
        loading={busy}
        onClick={() =>
          run(async () => {
            await api.cancelScan(scan.id);
            reload();
          })
        }
      >
        Cancel check
      </Button>
      {feedback}
    </div>
  );
}
