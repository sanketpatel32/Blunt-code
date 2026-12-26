import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useHotkeys } from '@tanstack/react-hotkeys';
import {
  ArrowLeft,
  ArrowRight,
  Check,
  FileCode2,
  Flag,
  SkipForward,
  ArrowUpRight,
  RotateCcw,
  RotateCw,
} from 'lucide-react';
import type { Finding, FindingPage, Scan } from '../types';
import { findingLocation, findingFixSuggestion, analyzerName } from '../lib/format';
import { editorUrl } from '../lib/editorUrl';
import {
  folder,
  priority,
  issueGroups,
  issueTitle,
  labels,
  sensitive,
  useDecisions,
  type Decision,
} from './decisions';
import { Button } from './Controls';
import { CopyText, Sheet } from './ui';

type Props = {
  split: boolean;
  showTitle: boolean;
  scan: Scan;
  list: FindingPage;
  page: number;
  initialDetail?: 'first' | 'last';
  missing: boolean;
  blocked: boolean;
  root?: string;
  turn: (page: number, detail?: 'first' | 'last') => void;
  advice: (issue: Finding) => ReactNode;
  evidence: (issue: Finding) => ReactNode;
};
function filename(row: Finding) {
  return row.relative_path?.split(/[\\/]/).pop() || analyzerName(row.analyzer_id);
}
const icons = { fix: Flag, clear: Check, skip: SkipForward };

export function Queue({
  split,
  showTitle,
  scan,
  list,
  page,
  initialDetail,
  turn,
  root,
  missing,
  advice,
  evidence,
  blocked,
}: Props) {
  const groups = issueGroups(list.items ?? []);
  const rows = split ? (list.items ?? []) : groups.flatMap((group) => group.items);
  const { marks, mark, last, canRedo, travel } = useDecisions(scan.id);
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
  const [inspect, setInspect] = useState(split || !!initialDetail);
  const [bulk, setBulk] = useState<Decision>();
  const [finished, finish] = useState(completed);
  const editor = useRef<HTMLAnchorElement>(null);
  const issue = rows[index],
    group = groups.find((g) => g.items.includes(issue));
  const url = issue && !missing && scan.kind !== 'diff' ? editorUrl(root, issue) : undefined;

  const fix = issue && !sensitive(issue) && findingFixSuggestion(issue);
  const fixes = rows.filter((f) => marks.get(f.id) === 'fix');
  const later = rows.filter((f) => marks.get(f.id) === 'skip');
  const similar =
    group?.items.filter((f) => f.id !== issue.id && !marks.has(f.id) && folder(f) === folder(issue)) ?? [];
  const many = list.total > 50;
  const prior = page > 1;
  const more = Boolean(list.has_next || list.has_more || page * 50 < list.total);
  const nextOk = index + 1 < rows.length || more,
    prevOk = index > 0 || prior;
  const range =
    (page - 1) * 50 + 1 + '–' + ((page - 1) * 50 + rows.length) + ' of ' + list.total.toLocaleString();
  useEffect(() => {
    if (!issue) return;
    document.querySelector<HTMLElement>('.item[aria-current=true]')?.scrollIntoView?.({ block: 'nearest' });
    if (inspect) {
      const article = document.querySelector<HTMLElement>('.inspector, .done');
      if (article?.parentElement) article.parentElement.scrollTop = 0;
      if (split && window.matchMedia?.('(max-width: 900px)').matches)
        document.querySelector('main')?.scrollTo?.(0, 0);
      article?.focus({ preventScroll: true });
    }
  }, [issue, inspect, finished, split]);
  function change(n: number) {
    if (n < 0) {
      if (prior) turn(page - 1, 'last');
      return;
    }
    if (n >= rows.length) {
      if (more) turn(page + 1, 'first');
      return;
    }
    select(n);
    setInspect(true);
    finish(false);
  }
  function decide(value: Decision, others: Finding[] = []) {
    if (!issue || finished) return;
    const next = mark([issue, ...others], value);
    if (next) advance(index, next);
  }
  function advance(from: number, next: Map<string, Decision>) {
    const pending = [...rows.slice(from + 1), ...rows.slice(0, from)].find((f) => !next.has(f.id));
    if (pending) change(rows.indexOf(pending));
    else {
      finish(true);
      setInspect(true);
    }
  }
  function revisit(redo: boolean) {
    const edit = travel(redo);
    if (!edit) return;
    const position = rows.findIndex(f => f.id === edit.id);
    if (redo) advance(position, edit.next);
    else change(position);
  }
  useHotkeys(
    [
      { hotkey: 'Control+Z', callback: (e) => { if (!e.repeat) revisit(false); } },
      { hotkey: 'Control+Shift+Z', callback: (e) => { if (!e.repeat) revisit(true); } },
    ],
    { ignoreInputs: true, enabled: !blocked && !bulk && inspect && (!!last || canRedo), ignoreDefaultPrevented: true },
  );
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
        className={value === 'fix' ? 'decision primary' : 'decision'}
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
    requestAnimationFrame(() => document.querySelectorAll<HTMLButtonElement>('.item')[index]?.focus());
  }
  const summary = finished ? (many ? 'Page reviewed' : 'Review complete') : 'Review issue';
  const position = 'Row ' + ((page - 1) * 50 + index + 1) + ' of ' + list.total;
  const undoButton = (last || canRedo) && (
    <div className="undo">
      <span role="status">{last?.message ?? 'Decision undone'}</span>
      {last && <button onClick={() => revisit(false)} aria-keyshortcuts="Control+z" title="Undo (Ctrl+Z)">
        <RotateCcw />Undo
      </button>}
      {canRedo && <button onClick={() => revisit(true)} aria-keyshortcuts="Control+Shift+z" title="Redo (Ctrl+Shift+Z)">
        <RotateCw />Redo
      </button>}
    </div>
  );
  return (
    <div className={split ? 'report split' + (inspect ? ' inspecting' : '') : 'report'}>
      {split && (
        <div className="review-head">
          <div>
            <span aria-live="polite">
              Reviewed {reviewed} of {rows.length} on this page
            </span>
            <progress value={reviewed} max={rows.length} aria-label="Reviewed on this page" />
          </div>
          {undoButton}
        </div>
      )}
      <div className="queue-list">
        {!split && reviewed > 0 && (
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
        <div className="findings">
          {rows.map((row, i) => {
            const decision = marks.get(row.id),
              Icon = decision ? icons[decision] : null;
            return (
              <button
                className="item"
                key={row.id}
                aria-current={inspect && row.id === issue?.id}
                onClick={() => change(i)}
              >
                {!split && <FileCode2 />}
                <span className="row-copy">
                  {showTitle && <span>{issueTitle(row)}</span>}
                  {split ? (
                    <small className="queue-path">{findingLocation(row)}</small>
                  ) : (
                    <>
                      <span className="filename" title={findingLocation(row)}>
                        {filename(row)}
                      </span>
                      {folder(row) !== '.' && <small>{folder(row)}</small>}
                    </>
                  )}
                </span>

                {split && <span className={'rule-priority ' + row.severity}>{priority(row.severity)}</span>}
                {!split && row.start_line != null && (
                  <span className="line-no">{row.start_line ? 'Line ' + row.start_line : ''}</span>
                )}
                {Icon && decision && (
                  <span className="decision-state">
                    <Icon className={'row-state ' + decision} aria-label={labels[decision]} />
                    {labels[decision]}
                  </span>
                )}
                {!decision && <ArrowRight className="indicator" />}
              </button>
            );
          })}
          {!rows.length && <Button onClick={() => turn(1)}>First page</Button>}
        </div>
        {(many || split) && (
          <div className="pages">
            <span>{split ? position + ' · Page ' + page + ' of ' + Math.ceil(list.total / 50) : range}</span>
            <Button aria-label="Previous page" disabled={!prior} onClick={() => turn(page - 1)}>
              <ArrowLeft />
              {!split && 'Previous'}
            </Button>
            <Button aria-label="Next page" disabled={!more} onClick={() => turn(page + 1)}>
              {!split && 'Next'}
              <ArrowRight />
            </Button>
          </div>
        )}
      </div>
      {inspect && issue && (
        <InspectorFrame split={split} close={close} title={summary} position={position}>
          {finished ? (
            <section className="done" tabIndex={-1}>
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
                <Button onClick={() => change(rows.indexOf(later[0] ?? fixes[0] ?? rows[0]))}>
                  Review again
                </Button>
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
                {split && (
                  <span className={'rule-priority detail-priority ' + issue.severity}>
                    {priority(issue.severity)}
                  </span>
                )}
                <FileCode2 />
                <span className="file-path" title={findingLocation(issue)}>
                  {!split && issue.relative_path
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
                {!sensitive(issue) &&
                  (fix ? (
                    <CopyText value={fix} label="Copy suggestion" />
                  ) : (
                    <CopyText
                      label="Copy issue"
                      value={[findingLocation(issue), issue.message, issue.remediation?.trim()]
                        .filter(Boolean)
                        .join('\n')}
                    />
                  ))}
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
                    className="move-issue"
                    aria-label="Previous issue"
                    title="Previous (K)"
                    disabled={!prevOk}
                    onClick={() => change(index - 1)}
                  >
                    <ArrowLeft />
                    <kbd aria-hidden>K</kbd>
                  </button>
                  <span>{position}</span>
                  <button
                    className="move-issue"
                    aria-label="Next issue"
                    title="Next (J)"
                    disabled={!nextOk}
                    onClick={() => change(index + 1)}
                  >
                    <kbd aria-hidden>J</kbd>
                    <ArrowRight />
                  </button>
                </div>
              </div>
              <small className="scope-note">Decisions stay in this tab. They don’t change your files.</small>
            </article>
          )}

          {!split && undoButton}
        </InspectorFrame>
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

function InspectorFrame({
  split,
  close,
  title,
  position,
  children,
}: {
  split: boolean;
  close: () => void;
  title: string;
  position: string;
  children: ReactNode;
}) {
  if (!split)
    return (
      <Sheet title={title} close={close} wide>
        {children}
      </Sheet>
    );
  return (
    <section className="inspect-pane" aria-label={title}>
      <div className="queue-back">
        <button className="text" onClick={close}>
          <ArrowLeft />
          Back to queue
        </button>
        {position}
      </div>
      {children}
    </section>
  );
}
