import { useState } from 'react';
import { CalendarDays } from 'lucide-react';
import { ApiError, api } from '../api';
import type { CompareResult, Finding, Scan } from '../types';
import type { Route } from '../lib/router';
import { analyzerName, count, findingLocation, preciseDate } from '../lib/format';
import { useLoad } from '../hooks/useLoad';
import { Empty, ErrorPanel } from './ui';
import { SkeletonLines } from './skeletons';

/** Rows shown when a section opens; additional rows mount in bounded chunks so
 *  a diff with thousands of findings never creates thousands of DOM nodes. */
const SECTION_VISIBLE_LIMIT = 10;
const SECTION_CHUNK_SIZE = 100;

interface CompareSide { current: Scan; previous: Scan; comparison: CompareResult }

/** Stamp a scan sorts by: when it produced results, falling back to when it started. */
function scanStamp(scan: Scan) {
  const time = new Date(scan.finished_at ?? scan.started_at ?? '').getTime();
  return Number.isNaN(time) ? 0 : time;
}

function nonEmpty(value?: string | null): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed : undefined;
}

/** Backend diff rows are analyzer findings: several analyzers emit `title: ""`.
 *  Nullish coalescing does not catch that, so rows rendered as blank text. Use
 *  the first meaningful human label, then the rule id, then the message. */
export function compareFindingTitle(finding: Finding): string {
  const title = nonEmpty(finding.title);
  if (title) return title;
  const rule = nonEmpty(finding.rule_id);
  if (rule) return rule;
  const message = nonEmpty(finding.message);
  if (message) {
    const firstLine = message.split('\n', 1)[0] ?? message;
    return firstLine.length > 140 ? `${firstLine.slice(0, 139)}…` : firstLine;
  }
  return 'Finding';
}

function scanCount(scan: Scan): string {
  const total = scan.total_findings;
  if (typeof total !== 'number') return 'uncounted findings';
  return `${count(total)} ${total === 1 ? 'finding' : 'findings'}`;
}

function shortScanId(scan: Scan): string {
  return scan.id.length > 10 ? `#${scan.id.slice(0, 8)}` : `#${scan.id}`;
}

function scanComparisonLine(scan: Scan): string {
  return `${preciseDate(scan.finished_at ?? scan.started_at)} · ${shortScanId(scan)} · ${scanCount(scan)}${scan.profile ? ` · ${scan.profile}` : ''}`;
}

/** Comparison of two scans, rendered above the history table. Accepts the ids
 *  in EITHER order (deep links can carry ?compare=&with= either way): both
 *  scans are loaded, sorted newest-first, and the diff is requested as
 *  (newer, older) so "new" and "fixed" read correctly. */
export function ComparePanel({ aId, bId, onClose, go }: { aId: string; bId: string; onClose?: () => void; go?: (route: Route) => void }) {
  const loaded = useLoad<CompareSide>(async () => {
    const [a, b] = await Promise.all([api.scan(aId), api.scan(bId)]);
    if (!a || !b) throw new ApiError('SCAN_NOT_FOUND', 'One of these scans could not be found.');
    const [current, previous] = scanStamp(a) >= scanStamp(b) ? [a, b] : [b, a];
    return { current, previous, comparison: await api.compareScans(current.id, previous.id) };
  }, [aId, bId]);

  if (loaded.loading) return <section className="compare-panel" aria-busy="true" aria-label="Scan comparison"><SkeletonLines lines={3} /></section>;
  if (loaded.error) {
    return (
      <div className="compare-panel">
        <ErrorPanel error={loaded.error} retry={loaded.reload} />
        {onClose && <p className="compare-panel-secondary"><button type="button" className="text-button" onClick={onClose}>Close comparison</button></p>}
      </div>
    );
  }
  const { current, previous, comparison } = loaded.data!;
  if (!comparison.available) {
    return (
      <div className="compare-panel">
        <Empty
          title="Comparison unavailable"
          action={onClose ? <button type="button" className="text-button" onClick={onClose}>Close comparison</button> : undefined}
        >
          These scans can't be compared (one has no previous completed scan).
        </Empty>
      </div>
    );
  }
  const summary = comparison.summary ?? {
    new: comparison.new?.length ?? 0,
    fixed: comparison.fixed?.length ?? 0,
    persistent: comparison.persistent?.length ?? 0,
  };
  const notEvaluated = comparison.not_evaluated ?? [];
  return (
    <section className="compare-panel" aria-label="Scan comparison">
      <header className="compare-panel-header">
        <div className="compare-panel-title"><h2>Scan comparison</h2>{onClose && <button type="button" className="text-button" onClick={onClose}>Close comparison</button>}</div>
        <p className="compare-headline">
          <span className="sr-only">Since {preciseDate(previous.finished_at ?? previous.started_at)}: </span>
          <span className="compare-stat" data-tone={summary.new > 0 ? 'danger' : undefined}><strong className="compare-count tabular-nums">{summary.new}</strong> new</span>
          <span className="sr-only">, </span>
          <span className="compare-stat" data-tone={summary.fixed > 0 ? 'ok' : undefined}><strong className="compare-count tabular-nums">{summary.fixed}</strong> fixed</span>
          <span className="sr-only">, </span>
          <span className="compare-stat"><strong className="compare-count tabular-nums">{summary.persistent}</strong> still present</span>
        </p>
        <p className="compare-sub">
          <CalendarDays aria-hidden="true" size={13} />
          <span title={`Scan ${previous.id}`}>{scanComparisonLine(previous)}</span>
          <span aria-hidden="true">→</span><span className="sr-only"> compared with </span>
          <span title={`Scan ${current.id}`}>{scanComparisonLine(current)}</span>
        </p>
        {notEvaluated.length > 0 && <p className="compare-note">Some analyzers did not finish in the newer scan, so their findings are not counted: {notEvaluated.join(', ')}.</p>}
      </header>
      <CompareSection label="New" items={comparison.new ?? []} moreNoun="new" targetScan={current} go={go} />
      <CompareSection label="Fixed" items={comparison.fixed ?? []} moreNoun="fixed" targetScan={previous} go={go} />
      <CompareSection label="Still present" items={comparison.persistent ?? []} moreNoun="still present" targetScan={current} go={go} />
    </section>
  );
}

/** One collapsible group of findings; hidden entirely when the diff has none (the headline already says 0). Section headings carry no count chips — the headline owns the numbers. */
function CompareSection({ label, items, moreNoun, targetScan, go }: { label: string; items: Finding[]; moreNoun: string; targetScan: Scan; go?: (route: Route) => void }) {
  const [open, setOpen] = useState(true);
  const [extraVisible, setExtraVisible] = useState(0);
  if (items.length === 0) return null;
  const visibleCount = Math.min(items.length, SECTION_VISIBLE_LIMIT + extraVisible);
  const visible = items.slice(0, visibleCount);
  const remaining = items.length - visibleCount;
  return (
    <section className="compare-section">
      <h3 className="compare-section-heading">
        <button type="button" className="compare-section-toggle" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
          <span className="disclose-arrow" aria-hidden="true">▸</span>
          {label}
        </button>
      </h3>
      {open && <>
        <ul className="what-changed-list">{visible.map((finding) => <CompareRow finding={finding} key={finding.id || finding.fingerprint} scan={targetScan} go={go} />)}</ul>
        {remaining > 0 && (
          <button type="button" className="what-changed-more-button" onClick={() => setExtraVisible((value) => value + SECTION_CHUNK_SIZE)}>
            Show {Math.min(SECTION_CHUNK_SIZE, remaining)} more {moreNoun} ({count(remaining)} remaining)
          </button>
        )}
      </>}
    </section>
  );
}

/** Same row pattern as ScanPage's WhatChanged (severity pill · title · path:line · tool badge), reusing its global row styles. */
function CompareRow({ finding, scan, go }: { finding: Finding; scan: Scan; go?: (route: Route) => void }) {
  const title = compareFindingTitle(finding);
  const body = <>
    <span className={`severity ${finding.severity}`}>{finding.severity}</span>
    <span className="what-changed-rule">{title}</span>
    <code>{findingLocation(finding)}</code>
    <span className="badge">{analyzerName(finding.analyzer_id)}</span>
  </>;
  if (!go) return <li className="what-changed-row">{body}</li>;
  const key = finding.id || finding.fingerprint;
  const q = key ? `finding=${encodeURIComponent(key)}` : undefined;
  return (
    <li>
      <button type="button" className="what-changed-row compare-row-open" aria-label={`Open finding: ${title}`} onClick={() => go({ page: 'scan', id: scan.id, q })}>
        {body}
      </button>
    </li>
  );
}
