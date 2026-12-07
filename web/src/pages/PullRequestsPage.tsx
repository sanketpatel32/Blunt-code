import { useEffect, useId, useState, type FormEvent } from 'react';
import { GitPullRequest, RefreshCw, WifiOff, KeyRound } from 'lucide-react';
import { api } from '../api';
import type { ListedPR, ListedPRScan, PRList } from '../types';
import { href, type Route } from '../lib/router';
import { navigateFromLink } from '../lib/navigation';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { preciseDate, relativeTime, scanStateDisplay } from '../lib/format';
import { isActiveScanState } from '../lib/scanEvents';
import { forgeText, safeForgeUrl } from '../lib/forgeText';
import { VERDICT_DISPLAY } from '../lib/prVerdict';
import { useLoad } from '../hooks/useLoad';
import { Empty, ErrorPanel } from '../components/ui';
import { SkeletonTable } from '../components/skeletons';
import { PageHeader, TitleName } from '../components/PageHeader';
import { DataTableShell } from '../components/DataTableShell';
import { Badge } from '../components/ui/badge';
import { Button } from '../components/ui/button';
import { Input } from '../components/ui/input';

type Filter = 'all' | 'mine' | 'review';
const FILTER_LABELS: Record<Filter, string> = { all: 'All', mine: 'Mine', review: 'Review requested' };
/** '' sends no profile, so the base commit's .bluntcode.yml (or the workspace default) decides. */
const PROFILES = [['', 'Repo default'], ['quick', 'quick'], ['standard', 'standard'], ['deep', 'deep']] as const;

const STALE_TEXT: Record<string, string> = {
  head_moved: 'New commits were pushed after this scan. Rescan to check them.',
  base_moved: 'The base branch moved after this scan. Rescan against the new base.',
  unverified: 'Blunt Code could not read the base branch to confirm this result is current. Rescan to be sure.',
};

/** useLoad errors arrive as "CODE: message". */
function errorCode(error: string) {
  return /^([A-Z_]+):/.exec(error)?.[1] ?? '';
}

export function PullRequestsPage({ workspaceId, go, notify }: { workspaceId: string; go: (r: Route) => void; notify: (n: Notice) => void }) {
  const workspace = useLoad((signal) => api.workspace(workspaceId, { signal }), [workspaceId]);
  const [filter, setFilter] = useState<Filter>('all');
  const list = useLoad((signal) => api.pullRequests(workspaceId, filter === 'all' ? undefined : filter, { signal }), [workspaceId, filter]);
  // Remembered across filter switches so the filter bar does not blink out
  // while a filtered list loads.
  const [hasIdentity, setHasIdentity] = useState(false);
  useEffect(() => { if (list.data) setHasIdentity(list.data.identity_available === true); }, [list.data]);
  useEffect(() => {
    if (list.error && errorCode(list.error) === 'IDENTITY_UNAVAILABLE') { setHasIdentity(false); setFilter('all'); }
  }, [list.error]);
  const [profile, setProfile] = useState('');
  const [startingPR, setStartingPR] = useState<string>();
  async function scan(pr: string) {
    setStartingPR(pr);
    try {
      const started = await api.startPRScan(workspaceId, pr, profile || undefined);
      go({ page: 'scan', id: started.id });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setStartingPR(undefined);
    }
  }
  const name = workspace.data?.name;
  const repository = list.data?.repository ?? workspace.data?.pr_repository;
  return <div className="page workspace-page pr-inbox">
    <div className="workspace-page-body">
      <PageHeader
        title={name ? <><TitleName>{name}</TitleName> — Pull requests</> : 'Pull requests'}
        meta={repository ? <code className="pr-inbox-repo">{repository}</code> : undefined}
        actions={<Button variant="outline" size="sm" onClick={() => void list.reload()} disabled={list.loading}><RefreshCw aria-hidden="true" />Refresh</Button>}
      />
      <PasteBox scanning={startingPR} profile={profile} onProfile={setProfile} onScan={(pr) => void scan(pr)} />
      {hasIdentity && <fieldset className="segmented pr-inbox-filters" aria-label="Show pull requests">
        {(Object.keys(FILTER_LABELS) as Filter[]).map((value) => <button key={value} type="button" aria-pressed={filter === value} onClick={() => setFilter(value)}>{FILTER_LABELS[value]}</button>)}
      </fieldset>}
      <InboxBody list={list} filter={filter} go={go} onScan={(pr) => void scan(pr)} startingPR={startingPR} />
    </div>
  </div>;
}

function PasteBox({ scanning, profile, onProfile, onScan }: { scanning?: string; profile: string; onProfile: (p: string) => void; onScan: (pr: string) => void }) {
  const inputId = useId();
  const hintId = useId();
  const [value, setValue] = useState('');
  // Local busy state: only a scan started FROM this form locks it — a scan
  // started on a table row no longer freezes the paste box (and vice versa).
  const [pending, setPending] = useState<string>();
  const busy = pending !== undefined && pending === scanning;
  const submit = (event: FormEvent) => {
    event.preventDefault();
    const pr = value.trim();
    if (pr) { setPending(pr); onScan(pr); }
  };
  return <form className="pr-paste" onSubmit={submit} aria-label="Scan a pull request">
    <label htmlFor={inputId} className="pr-paste-label">Pull request number or URL</label>
    <div className="pr-paste-row">
      <Input id={inputId} value={value} onChange={(event) => setValue(event.target.value)} placeholder="123 or https://github.com/owner/repo/pull/123" autoComplete="off" spellCheck={false} aria-describedby={hintId} className="pr-paste-input" />
      <Button type="submit" disabled={busy || !value.trim()}>{busy ? 'Starting…' : 'Scan'}</Button>
    </div>
    <div className="pr-paste-foot">
      <fieldset className="segmented profile-picker" aria-label="Scan profile"><span className="profile-picker-label">Profile</span>{PROFILES.map(([id, label]) => <button key={id || 'default'} type="button" aria-pressed={profile === id} onClick={() => onProfile(id)}>{label}</button>)}</fieldset>
      <p id={hintId} className="muted pr-paste-hint">The PR is fetched into an app-owned copy and scanned as untrusted code. Your checkout is not touched.</p>
    </div>
  </form>;
}

function InboxBody({ list, filter, go, onScan, startingPR }: { list: { data?: PRList; error?: string; loading: boolean; reload: () => Promise<void> }; filter: Filter; go: (r: Route) => void; onScan: (pr: string) => void; startingPR?: string }) {
  if (list.loading && !list.data) return <SkeletonTable rows={5} cols={6} />;
  if (list.error && !list.data) {
    const code = errorCode(list.error);
    const detail = list.error.slice(code ? code.length + 2 : 0);
    const settings = <Button variant="outline" size="sm" onClick={() => go({ page: 'settings' })}>Open Settings</Button>;
    if (code === 'OFFLINE') return <Empty title="Offline mode is on" icon={<WifiOff />} action={settings}>Listing pull requests needs GitHub or Bitbucket. Turn off offline mode in Settings to load them.</Empty>;
    if (code === 'INTEGRATION_CREDENTIAL_REJECTED' || code === 'INTEGRATION_REPOSITORY_INACCESSIBLE') {
      return <Empty title={code === 'INTEGRATION_CREDENTIAL_REJECTED' ? 'The forge rejected the credential' : 'Blunt Code cannot read this repository'} icon={<KeyRound />} action={settings}>{detail} Add or test a token in Settings → Integrations.</Empty>;
    }
    if (code === 'WORKSPACE_REMOTE_UNSUPPORTED') return <Empty title="No GitHub or Bitbucket remote" icon={<GitPullRequest />}>{detail}</Empty>;
    return <ErrorPanel error={list.error} retry={list.reload} />;
  }
  const data = list.data;
  const [query, setQuery] = useState('');
  const allItems = data?.items ?? [];
  // Client-side text filter over the already-fetched page: matches the PR
  // number, title, author, or either branch name.
  const needle = query.trim().toLowerCase();
  const items = needle
    ? allItems.filter((pr) => [`#${pr.number}`, pr.title, pr.author, pr.head_branch, pr.base_branch].some((field) => (field ?? '').toLowerCase().includes(needle)))
    : allItems;
  const omitted = data?.omitted ?? 0;
  const omittedNote = omitted > 0 ? <p className="muted pr-inbox-omitted" role="note">{omitted} open pull {omitted === 1 ? 'request' : 'requests'} could not be read (for example, the source fork was deleted) and {omitted === 1 ? 'is' : 'are'} not listed.</p> : null;
  if (!allItems.length) {
    return <>{omittedNote}<Empty title={filter === 'all' ? 'No open pull requests' : filter === 'mine' ? 'No open pull requests by you' : 'No reviews requested from you'} icon={<GitPullRequest />}>{filter === 'all' ? 'When someone opens a pull request on this repository, it shows up here. You can still paste a number or URL above.' : 'Switch to All to see every open pull request.'}</Empty></>;
  }
  return <>
    {omittedNote}
    <div className="pr-inbox-search">
      <Input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Filter by title, number, author, or branch" aria-label="Filter pull requests" className="pr-inbox-search-input" />
      {needle && <span className="muted pr-inbox-search-count">{items.length} of {allItems.length}</span>}
    </div>
    {!items.length && <Empty title="No pull requests match" icon={<GitPullRequest />} action={<Button variant="outline" size="sm" onClick={() => setQuery('')}>Clear filter</Button>}>Nothing in this list matches “{query.trim()}”.</Empty>}
    {items.length > 0 && <DataTableShell label="Pull requests table" className="pr-inbox-table overflow-x-auto rounded-[var(--radius-card)] border border-[var(--color-rule-faint)] bg-[var(--color-surface)] shadow-[var(--shadow-card)]">
      <table className="table-dense rtable">
        <caption className="sr-only">Open pull requests{data?.repository ? ` in ${data.repository}` : ''}</caption>
        <thead className="bg-[var(--color-surface-muted)]"><tr>
          <th scope="col">#</th><th scope="col">Title</th><th scope="col">Author</th><th scope="col">Updated</th><th scope="col">Verdict</th><th scope="col"><span className="sr-only">Scan</span></th>
        </tr></thead>
        <tbody>{items.map((pr) => <PRRow key={pr.number} pr={pr} go={go} onScan={onScan} starting={startingPR === String(pr.number)} />)}</tbody>
      </table>
    </DataTableShell>}
  </>;
}

function PRRow({ pr, go, onScan, starting }: { pr: ListedPR; go: (r: Route) => void; onScan: (pr: string) => void; starting: boolean }) {
  const title = forgeText(pr.title) || '(untitled)';
  const head = forgeText(pr.head_branch);
  const base = forgeText(pr.base_branch);
  const active = pr.scan ? isActiveScanState(pr.scan.state) : false;
  return <tr>
    <td data-label="#" className="pr-num tabular-nums">#{pr.number}</td>
    <td data-label="Title" className="pr-title-cell">
      {safeForgeUrl(pr.url)
        ? <a className="pr-title pr-title-link" href={safeForgeUrl(pr.url)} target="_blank" rel="noreferrer" title={title} aria-label={`${title} — open pull request #${pr.number} on the forge`}>{title}</a>
        : <span className="pr-title" title={title}>{title}</span>}
      <span className="pr-branches" title={`${head} → ${base}`}>{head} → {base}{pr.from_fork && <span className="tag pr-fork">fork</span>}</span>
    </td>
    <td data-label="Author" className="pr-author" title={forgeText(pr.author)}>{forgeText(pr.author) || '—'}</td>
    <td data-label="Updated" title={preciseDate(pr.updated_at)}>{relativeTime(pr.updated_at)}</td>
    <td data-label="Verdict"><VerdictCell scan={pr.scan} go={go} /></td>
    <td className="rtable-actions"><div className="table-actions">
      <Button size="sm" variant={pr.scan ? 'outline' : 'default'} disabled={starting || active} onClick={() => onScan(String(pr.number))} aria-label={`${pr.scan ? 'Rescan' : 'Scan'} pull request #${pr.number}`}>
        {starting ? 'Starting…' : active ? 'Scanning…' : pr.scan ? 'Rescan' : 'Scan'}
      </Button>
    </div></td>
  </tr>;
}

function VerdictCell({ scan, go }: { scan?: ListedPRScan; go: (r: Route) => void }) {
  if (!scan) return <span className="muted">Not scanned</span>;
  const route: Route = { page: 'scan', id: scan.id };
  const verdict = scan.verdict ? VERDICT_DISPLAY[scan.verdict] : undefined;
  const state = scanStateDisplay(scan.state);
  const label = verdict ? verdict.label : isActiveScanState(scan.state) ? 'Scanning' : state.label;
  return <a className="pr-verdict" href={href(route)} onClick={(event) => navigateFromLink(event, () => go(route))} title={scan.stale ? STALE_TEXT[scan.stale_reason ?? 'unverified'] : 'Open the PR report'}>
    <Badge variant={verdict?.variant ?? (isActiveScanState(scan.state) ? 'accent' : state.variant)}>{label}</Badge>
    {scan.stale && <Badge variant="outline" className="pr-stale">Stale</Badge>}
    <span className="sr-only">{scan.stale ? ` — ${STALE_TEXT[scan.stale_reason ?? 'unverified']}` : ''} Open the report</span>
  </a>;
}
