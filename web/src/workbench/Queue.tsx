import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useHotkeys } from '@tanstack/react-hotkeys';
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  Download,
  FileCode2,
  ListFilter,
  Flag,
  SkipForward,
  ArrowUpRight,
  X,
  GitPullRequest,
  RotateCcw,
} from 'lucide-react';
import type { Finding, FindingPage, Scan, Report } from '../types';
import { findingLocation, analyzerName } from '../lib/format';
import { editorUrl } from '../lib/editorUrl';
import {
  folder,
  issueGroups,
  issueTitle,
  labels,
  priority,
  sensitive,
  useDecisions,
  type Decision,
} from './decisions';
import { Button } from './Controls';
import { CopyText, Sheet, type Open } from './ui';

type Props = {
  scan: Scan;
  report: Report;
  list: FindingPage;
  filtered: boolean;
  page: number;
  initialDetail?: 'first' | 'last';
  missing: boolean;
  blocked: boolean;
  root?: string;
  open: Open;
  filter: () => void;
  clear: () => void;
  turn: (page: number, detail?: 'first' | 'last') => void;
  details: ReactNode;
  context: string;
  advice: (issue: Finding) => ReactNode;
  evidence: (issue: Finding) => ReactNode;
};
function filename(row: Finding) {
  return row.relative_path?.split(/[\\/]/).pop() || analyzerName(row.analyzer_id);
}
const icons = { fix: Flag, clear: Check, skip: SkipForward };

export function Queue({
  scan,
  report,
  list,
  filtered,
  page,
  initialDetail,
  open,
  filter,
  clear,
  turn,
  root,
  missing,
  details,
  context,
  advice,
  evidence,
  blocked,
}: Props) {
  const groups = issueGroups(list.items ?? []);
  const rows = groups.flatMap((group) => group.items);
  const { marks, mark, last, undo, remember } = useDecisions(scan.id);
  const reviewed = rows.filter((row) => marks.has(row.id)).length;
  const [index, select] = useState(() =>
    initialDetail === 'last'
      ? Math.max(0, rows.length - 1)
      : initialDetail === 'first'
        ? 0
        : Math.max(
            0,
            rows.findIndex((row) => !marks.has(row.id)),
          ),
  );
  const completed = !!rows.length && reviewed === rows.length && !initialDetail;
  const [inspect, setInspect] = useState(!!initialDetail);
  const [collapsed, collapse] = useState<Set<string>>(() => new Set<string>());
  const [bulk, setBulk] = useState<Decision>();
  const [finished, finish] = useState(completed);
  const [pause, hold] = useState(false);
  const [hidden, hide] = useState(document.hidden);
  const editor = useRef<HTMLAnchorElement>(null);
  const issue = rows[index],
    group = groups.find((g) => g.items.includes(issue));
  const url = issue && !missing && scan.kind !== 'diff' ? editorUrl(root, issue) : undefined;

  const fixes = rows.filter((f) => marks.get(f.id) === 'fix');
  const later = rows.filter((f) => marks.get(f.id) === 'skip');
  const similar =
    group?.items.filter((f) => f.id !== issue.id && !marks.has(f.id) && folder(f) === folder(issue)) ?? [];
  const many = list.total > 50;
  const prior = page > 1;
  const more = Boolean(list.has_next || list.has_more || page * 50 < list.total);
  const nextOk = index + 1 < rows.length || more,
    prevOk = index > 0 || prior;
  const comparison = filtered ? undefined : report.comparison;
  const changes = !!comparison?.new_count || !!comparison?.fixed_count;
  const range = many ? 'Showing ' + ((page - 1) * 50 + 1) + '–' + ((page - 1) * 50 + rows.length) : '';
  const allSecrets = !filtered && !many && list.total === rows.length && rows.every(sensitive);
  const verdict = filtered
    ? list.total === 1
      ? '1 match'
      : list.total + ' matches'
    : allSecrets
      ? list.total === 1
        ? '1 possible secret'
        : list.total + ' possible secrets'
      : list.total === 1
        ? '1 issue to review'
        : list.total + ' issues to review';
  useEffect(() => {
    const changed = () => hide(document.hidden);
    document.addEventListener('visibilitychange', changed);
    return () => document.removeEventListener('visibilitychange', changed);
  }, []);
  useEffect(() => {
    if (!last || hidden || pause || blocked || bulk || !inspect) return;
    const id = setTimeout(() => remember(undefined), 5000);
    return () => clearTimeout(id);
  }, [last, hidden, pause, blocked, bulk, remember, inspect]);
  useEffect(() => {
    if (!issue) return;
    document.querySelector<HTMLElement>('.item[aria-current=true]')?.scrollIntoView?.({ block: 'nearest' });
    if (inspect) {
      const article = document.querySelector<HTMLElement>('.inspector');
      if (article?.parentElement) article.parentElement.scrollTop = 0;
      article?.focus({ preventScroll: true });
    }
  }, [issue, inspect, finished]);
  function change(n: number) {
    if (n < 0) {
      if (prior) turn(page - 1, 'last');
      return;
    }
    if (n >= rows.length) {
      if (more) turn(page + 1, 'first');
      return;
    }
    const parent = groups.find((g) => g.items.includes(rows[n]));
    if (parent && collapsed.has(parent.key)) {
      const next = new Set(collapsed);
      next.delete(parent.key);
      collapse(next);
    }
    select(n);
    setInspect(true);
    finish(false);
  }
  function decide(value: Decision, others: Finding[] = []) {
    if (!issue || finished) return;
    const next = mark([issue, ...others], value);
    const pending = [...rows.slice(index + 1), ...rows.slice(0, index)].find((f) => !next?.has(f.id));
    if (pending) change(rows.indexOf(pending));
    else {
      finish(true);
      setInspect(true);
    }
  }
  function revert() {
    const id = undo();
    if (id) change(rows.findIndex((f) => f.id === id));
  }
  function act(fn: () => void) {
    return (e: KeyboardEvent) => {
      if (
        e.repeat ||
        blocked ||
        bulk ||
        e.isComposing ||
        !issue ||
        (finished && inspect) ||
        (e.target instanceof Element && e.target.closest('input,textarea,select,[contenteditable=true]')) ||
        (!inspect && !['j', 'k'].includes(e.key.toLowerCase()))
      )
        return;
      fn();
    };
  }
  useHotkeys(
    [
      { hotkey: 'R', callback: act(() => decide('fix')) },
      { hotkey: 'N', callback: act(() => decide('clear')) },
      { hotkey: 'S', callback: act(() => decide('skip')) },
      { hotkey: 'J', callback: act(() => change(index + 1)) },
      { hotkey: 'K', callback: act(() => change(index - 1)) },
      { hotkey: 'E', callback: act(() => editor.current?.click()) },
    ],
    {
      ignoreInputs: true,
      enabled: !blocked && !bulk && (!finished || !inspect) && !!issue,
      ignoreDefaultPrevented: true,
    },
  );
  const action = (value: Decision, key: string, text: string) => {
    const Icon = icons[value];
    return (
      <button
        className="decision"
        aria-keyshortcuts={key}
        aria-pressed={issue && marks.get(issue.id) === value}
        onClick={() => decide(value)}
      >
        <Icon />
        {text}
        <kbd aria-hidden="true">{key}</kbd>
      </button>
    );
  };

  function close() {
    setInspect(false);
    hold(false);
    remember(undefined);
  }
  return (
    <div className="report">
      <div className="heading">
        <h1>{verdict}</h1>
        <div className="tools">
          <Button onClick={filtered ? clear : filter}>
            {filtered ? <X /> : <ListFilter />}
            {filtered ? 'Clear filters' : 'Filter'}
          </Button>
          <Button onClick={() => open('export')}>
            <Download />
            Export
          </Button>
          <Button onClick={() => open('ci')}>
            <GitPullRequest />
            Automate
          </Button>
        </div>
      </div>
      <div className="report-meta">
        <span>{context}</span>
        {changes && (
          <span>
            {comparison?.new_count ?? 0} new · {comparison?.fixed_count ?? 0} fixed
          </span>
        )}
        {details}
        {reviewed > 0 && (
          <button
            className="text"
            onClick={() => {
              finish(reviewed === rows.length);
              setInspect(true);
            }}
          >
            {reviewed === rows.length ? 'View summary' : reviewed + ' reviewed'}
          </button>
        )}
      </div>
      {many && (
        <div className="pages">
          <span>{range}</span>
          <Button disabled={!prior} onClick={() => turn(page - 1)}>
            <ArrowLeft />
            Previous
          </Button>
          <span>
            {page} / {Math.ceil(list.total / 50)}
          </span>
          <Button disabled={!more} onClick={() => turn(page + 1)}>
            Next
            <ArrowRight />
          </Button>
        </div>
      )}
      <div className="findings">
        {groups.map((g) => {
          const f = g.items[0],
            single = g.items.length === 1,
            expanded = !collapsed.has(g.key);
          const showLine = single || g.items.some((row) => row.start_line !== f.start_line);
          const showFolder = g.items.some((row) => folder(row) !== folder(f));
          return (
            <section className="group" key={g.key}>
              {!single && (
                <button
                  className="group-label"
                  aria-expanded={expanded}
                  onClick={() => {
                    const next = new Set(collapsed);
                    if (expanded) next.add(g.key);
                    else next.delete(g.key);
                    collapse(next);
                  }}
                >
                  <ChevronDown />
                  <span>{allSecrets && groups.length === 1 ? 'Affected files' : g.label}</span>
                  {groups.length > 1 && <span className="count">{g.items.length}</span>}
                  {!showLine && !!f.start_line && <span className="count">Line {f.start_line}</span>}
                  <span className={'level ' + f.severity}>{priority(f.severity)}</span>
                </button>
              )}
              {(expanded || single) &&
                g.items.map((row) => {
                  const decision = marks.get(row.id),
                    Icon = decision ? icons[decision] : null;
                  return (
                    <button
                      className="item"
                      key={row.id}
                      aria-current={inspect && row.id === issue?.id}
                      onClick={() => change(rows.indexOf(row))}
                    >
                      <FileCode2 />
                      <span className="row-copy">
                        {single && <span>{g.label}</span>}
                        <span className="filename" title={findingLocation(row)}>
                          {filename(row)}
                        </span>
                        {showFolder && folder(row) !== '.' && <small>{folder(row)}</small>}
                      </span>
                      {single && <span className={'level ' + row.severity}>{priority(row.severity)}</span>}
                      {showLine && (
                        <span className="line-no">{row.start_line ? 'Line ' + row.start_line : ''}</span>
                      )}
                      {Icon && decision && (
                        <span className="decision-state">
                          <Icon className={'row-state ' + decision} aria-label={labels[decision]} />
                          {labels[decision]}
                        </span>
                      )}
                      <ArrowRight className="indicator" />
                    </button>
                  );
                })}
            </section>
          );
        })}
        {!rows.length && <Button onClick={() => turn(1)}>First page</Button>}
      </div>
      {inspect && issue && (
        <Sheet title={finished ? (many ? 'Page reviewed' : 'Review complete') : 'Review issue'} close={close} wide>
          {finished ? (
            <section className="done">
              <Check />
              <h2>
                {fixes.length
                  ? fixes.length + (fixes.length === 1 ? ' issue to fix' : ' issues to fix')
                  : later.length
                    ? 'Skipped issues remain'
                    : 'Nothing marked for a fix'}
              </h2>
              <p>
                {rows.length - fixes.length - later.length} cleared · {later.length} skipped
              </p>
              {fixes.length > 0 && (
                <CopyText
                  label="Copy fix checklist"
                  value={fixes.map((f) => '- [ ] ' + issueTitle(f) + ' — ' + findingLocation(f)).join('\n')}
                />
              )}
              <div className="actions">
                <Button onClick={() => change(rows.indexOf(later[0] ?? fixes[0] ?? rows[0]))}>Review again</Button>
                {more ? (
                  <Button variant="primary" onClick={() => turn(page + 1)}>
                    Next page
                  </Button>
                ) : (
                  <Button variant="primary" onClick={close}>
                    Done
                  </Button>
                )}
              </div>
            </section>
          ) : (
            <article className="inspector" key={issue.id} tabIndex={-1}>
              <div className="byline">
                <FileCode2 />
                <span className="file-path" title={findingLocation(issue)}>
                  {issue.relative_path
                    ? findingLocation({ ...issue, relative_path: filename(issue) })
                    : findingLocation(issue)}
                </span>
                {evidence(issue)}
              </div>
              <div className="advice" key={String(!!bulk || blocked)}>
                {advice(issue)}
              </div>
              <div className="work-links">
                {url && (
                  <a ref={editor} href={url}>
                    <ArrowUpRight />
                    Open in VS Code <kbd>E</kbd>
                  </a>
                )}
                {issue.relative_path && <CopyText label="Copy location" value={findingLocation(issue)} />}
              </div>
              <div className="decisions">
                {action('fix', 'R', 'Needs a fix')}
                {action('clear', 'N', sensitive(issue) ? 'Not a secret' : 'Not an issue')}
                {action('skip', 'S', 'Skip')}
              </div>
              <div className="pager">
                {similar.length > 0 ? (
                  <button className="text" onClick={() => setBulk('fix')}>
                    Review {similar.length} similar
                  </button>
                ) : (
                  <span />
                )}
                <div className="inline">
                  <button
                    className="icon"
                    aria-label="Previous issue"
                    title="Previous (K)"
                    disabled={!prevOk}
                    onClick={() => change(index - 1)}
                  >
                    <ArrowLeft />
                  </button>
                  <span>
                    {(page - 1) * 50 + index + 1} of {list.total}
                  </span>
                  <button
                    className="icon"
                    aria-label="Next issue"
                    title="Next (J)"
                    disabled={!nextOk}
                    onClick={() => change(index + 1)}
                  >
                    <ArrowRight />
                  </button>
                </div>
              </div>
            </article>
          )}
          {last && (
            <div
              className="undo"
              onPointerEnter={() => hold(true)}
              onPointerLeave={() => hold(false)}
              onFocus={() => hold(true)}
              onBlur={() => hold(false)}
            >
              <span role="status">{last.message}</span>
              <button
                onClick={() => {
                  hold(false);
                  revert();
                }}
              >
                <RotateCcw />
                Undo
              </button>
            </div>
          )}
        </Sheet>
      )}
      {bulk && (
        <Sheet title={'Review ' + (similar.length + 1) + ' issues'} close={() => setBulk(undefined)}>
          <p>
            {issueTitle(issue)} · {folder(issue) === '.' ? 'Project root' : folder(issue)}
          </p>
          <label className="row">
            Mark as
            <select value={bulk} onChange={(e) => setBulk(e.target.value as Decision)}>
              {Object.entries(labels).map(([v, t]) => (
                <option key={v} value={v}>
                  {t}
                </option>
              ))}
            </select>
          </label>
          <p className="muted">Only this review changes. Future checks still report these issues.</p>
          <div className="batch-files">
            {[issue, ...similar].map((f) => (
              <div key={f.id}>{findingLocation(f)}</div>
            ))}
          </div>
          <div className="actions">
            <button className="text" onClick={() => setBulk(undefined)}>
              Cancel
            </button>
            <button
              className="small check"
              onClick={() => {
                decide(bulk, similar);
                setBulk(undefined);
              }}
            >
              Apply to {similar.length + 1}
            </button>
          </div>
        </Sheet>
      )}
    </div>
  );
}
