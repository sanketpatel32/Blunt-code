import { useId, useState } from 'react';
import { api } from '../../api';
import type { AnalyzerRun, DiffAnalyzerCoverage, DiffClass, DiffSummary, Scan } from '../../types';
import type { Route } from '../../lib/router';
import type { Notice } from '../../lib/notice';
import { message } from '../../lib/notice';
import { analyzerName, count } from '../../lib/format';
import { forgeText, safeForgeUrl } from '../../lib/forgeText';
import { useLoad } from '../../hooks/useLoad';
import { ErrorPanel } from '../../components/ui';
import { SkeletonLines } from '../../components/skeletons';
import { Badge } from '../../components/ui/badge';
import { Button } from '../../components/ui/button';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../../components/ui/tabs';
import { VERDICT_DISPLAY } from '../../lib/prVerdict';
import { ReportView } from './ReportView';
import { PRCommentPanel } from './PRCommentPanel';

const VERDICT_COPY: Record<string, string> = {
  pass: 'No introduced or related findings remain.',
  warn: 'Introduced or related findings remain, but none trips the block threshold.',
  block: 'Introduced findings trip the block threshold.',
  incomplete: 'Part of the change was not fully analyzed, so this result cannot vouch for it. See coverage below.',
};

const TIERS: Array<{ id: DiffClass; label: string }> = [
  { id: 'introduced', label: 'Introduced' },
  { id: 'related', label: 'Related' },
  { id: 'fixed', label: 'Fixed' },
];

/** "3 of 4 analyzers succeeded" for one side; analyzers with no inputs on that side do not count. */
function sideCoverage(analyzers?: DiffAnalyzerCoverage[] | null) {
  const applicable = (analyzers ?? []).filter((analyzer) => analyzer.applicable);
  const failed = applicable.filter((analyzer) => analyzer.outcome !== 'succeeded');
  return { applicable: applicable.length, succeeded: applicable.length - failed.length, failed };
}

function shortSha(sha?: string) {
  return sha ? sha.slice(0, 12) : '';
}

/**
 * The PR-scan report: verdict and coverage first, then one findings tier at a
 * time. Every forge string (URL, repo) goes through forgeText/safeForgeUrl and
 * renders as plain text; nothing from the PR is interpreted as markup.
 */
export function PRReport({ scan, notify, go, runs, onCountsChanged }: { scan: Scan; notify: (n: Notice) => void; go?: (r: Route) => void; runs?: AnalyzerRun[]; onCountsChanged?: () => void }) {
  const summary = useLoad((signal) => api.diffSummary(scan.id, { signal }), [scan.id]);
  const [tier, setTier] = useState<DiffClass>('introduced');
  const [showExisting, setShowExisting] = useState(false);
  const [rescanning, setRescanning] = useState(false);
  const existingId = useId();
  const meta = scan.pr_meta;
  const prUrl = safeForgeUrl(meta?.pr_url);
  const deep = scan.profile === 'deep';
  async function rescanDeep() {
    if (!meta?.pr_number || rescanning) return;
    setRescanning(true);
    try {
      const next = await api.startPRScan(scan.workspace_id, String(meta.pr_number), 'deep');
      go?.({ page: 'scan', id: next.id });
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setRescanning(false);
    }
  }
  const toggleExisting = (on: boolean) => {
    setShowExisting(on);
    if (!on && tier === 'existing') setTier('introduced');
  };
  const tiers = showExisting ? [...TIERS, { id: 'existing' as const, label: 'Existing' }] : TIERS;
  return <section className="pr-report" aria-label={meta ? 'Pull request report' : 'Diff report'}>
    <PRSummary summary={summary.data} loading={summary.loading} error={summary.error} retry={summary.reload} scan={scan} prUrl={prUrl} />
    <PRCommentPanel scan={scan} />
    {!deep && <p className="inline-warning pr-report-deps" role="note">
      <span>Dependency CVEs not checked — use deep</span>
      {meta?.pr_number && scan.workspace_id && <Button size="sm" variant="outline" onClick={() => void rescanDeep()} disabled={rescanning}>{rescanning ? 'Starting…' : 'Rescan with deep'}</Button>}
    </p>}
    <Tabs value={tier} onValueChange={(value) => setTier(value as DiffClass)} className="pr-report-tiers">
      <div className="pr-report-tiers-head">
        <TabsList aria-label="Finding tiers">
          {tiers.map(({ id, label }) => <TabsTrigger key={id} value={id}>{label}{summary.data?.counts ? <span className="chip-count">{count(summary.data.counts[id] ?? 0)}</span> : null}</TabsTrigger>)}
        </TabsList>
        <label className="pr-report-existing" htmlFor={existingId}>
          <input id={existingId} type="checkbox" checked={showExisting} onChange={(event) => toggleExisting(event.target.checked)} />
          Show existing
        </label>
      </div>
      {tiers.map(({ id }) => <TabsContent key={id} value={id}>
        <ReportView scanId={scan.id} diffClass={id} notify={notify} go={go} runs={runs} onCountsChanged={onCountsChanged} />
      </TabsContent>)}
    </Tabs>
  </section>;
}

function PRSummary({ summary, loading, error, retry, scan, prUrl }: { summary?: DiffSummary; loading: boolean; error?: string; retry: () => void; scan: Scan; prUrl?: string }) {
  const meta = scan.pr_meta;
  const prLabel = meta?.pr_number ? `#${meta.pr_number}` : 'Local diff scan';
  const repo = forgeText(meta?.pr_repo);
  const identity = <p className="pr-report-identity">
    {prUrl ? <a href={prUrl} target="_blank" rel="noreferrer noopener">{prLabel}{repo ? ` · ${repo}` : ''}</a> : <span>{prLabel}{repo ? ` · ${repo}` : ''}</span>}
    {meta?.head_sha && <span title={meta.head_sha}>head <code>{shortSha(meta.head_sha)}</code></span>}
    {meta?.base_tip_sha && <span title={meta.base_tip_sha}>base tip <code>{shortSha(meta.base_tip_sha)}</code></span>}
  </p>;
  if (loading && !summary) return <div className="pr-report-summary" aria-busy="true">{identity}<SkeletonLines lines={3} /></div>;
  if (error && !summary) return <div className="pr-report-summary">{identity}<ErrorPanel error={error} retry={retry} /></div>;
  if (!summary) return null;
  const verdict = VERDICT_DISPLAY[summary.verdict] ?? { label: summary.verdict, variant: 'warning' as const };
  const head = sideCoverage(summary.coverage?.head?.analyzers);
  const base = sideCoverage(summary.coverage?.base?.analyzers);
  const uncovered = (summary.coverage?.head?.uncovered?.length ?? 0) + (summary.coverage?.base?.uncovered?.length ?? 0);
  const gaps = [...head.failed.map((a) => ({ ...a, side: 'head' })), ...base.failed.map((a) => ({ ...a, side: 'base' }))];
  return <div className="pr-report-summary" data-verdict={summary.verdict}>
    {identity}
    <div className="pr-report-verdict">
      <Badge variant={verdict.variant} className="pr-report-verdict-badge">{verdict.label}</Badge>
      <p>{VERDICT_COPY[summary.verdict] ?? ''}</p>
    </div>
    <dl className="pr-report-coverage">
      <div><dt>Head</dt><dd>{head.applicable ? `${head.succeeded} of ${head.applicable} analyzers succeeded` : 'No analyzer had inputs'}</dd></div>
      <div><dt>Base</dt><dd>{base.applicable ? `${base.succeeded} of ${base.applicable} analyzers succeeded` : 'No analyzer had inputs'}</dd></div>
      {uncovered > 0 && <div><dt>Skipped inputs</dt><dd>{count(uncovered)} changed {uncovered === 1 ? 'file was' : 'files were'} not materialized</dd></div>}
      {(summary.counts?.not_evaluated ?? 0) > 0 && <div><dt>Not evaluated</dt><dd>{count(summary.counts.not_evaluated)} base {summary.counts.not_evaluated === 1 ? 'finding' : 'findings'} could not be re-checked</dd></div>}
    </dl>
    {gaps.length > 0 && <ul className="pr-report-gaps" aria-label="Analyzers that did not succeed">
      {gaps.map((gap) => <li key={`${gap.side}:${gap.analyzer_id}`}>{analyzerName(gap.analyzer_id)} <span className="muted">{gap.outcome} on {gap.side}</span></li>)}
    </ul>}
  </div>;
}
