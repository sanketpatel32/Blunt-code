import { useRef, useState } from 'react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import { useDialogA11y } from '../hooks/useDialogA11y';
import { formatBytes } from '../lib/format';
import { Button } from './ui/button';

/** Backend machine codes are for logs, not the decision dialog. Keep the
 *  guidance next to Retry so a 503 does not read like a user-caused failure. */
export function scanReviewErrorText(error: string): string {
  if (error.startsWith('SCAN_UNAVAILABLE:')) {
    return 'Scan service is unavailable right now. Try again in a moment, or restart Blunt Code if it does not recover.';
  }
  return error;
}

export function ScanReviewDialog({ workspaceId, workspaceName, profile, confirmLabel, busy, onCancel, onConfirm }: {
  workspaceId: string; workspaceName?: string; profile: string; confirmLabel: string; busy: boolean;
  onCancel: () => void; onConfirm: (opts: { incremental: boolean }) => void;
}) {
  const [incremental, setIncremental] = useState(false);
  const cancelRef = useRef<HTMLButtonElement>(null);
  const { dialogRef } = useDialogA11y({ onClose: onCancel, busy, autoFocusRef: cancelRef });
  const review = useLoad((signal) => api.scanPlan(workspaceId, profile, { signal }), [workspaceId, profile]);
  const plan = review.data;
  const validPlan = plan && Array.isArray(plan.analyzers) && typeof plan.selected_files === 'number';
  const planned = validPlan ? plan.analyzers.filter((row) => row.planned) : [];
  const setupRows = planned.filter((row) => !row.ready && Boolean(row.managed_tool));
  const setup = validPlan ? plan.setup : undefined;
  const setupBytes = setup?.download_bytes ?? 0;
  const setupSize = setupBytes > 0
    ? `${setup?.estimated ? 'about ' : ''}${formatBytes(setupBytes)} of downloads${setup?.estimated ? ' (estimate; some tools fetch extra dependencies)' : ''}`
    : 'an unknown amount of downloads';
  const setupNames = setupRows.map((row) => row.display_name).join(', ');
  return (
    <dialog ref={dialogRef} role="dialog" className="modal-dialog scan-review-dialog" aria-labelledby="scan-review-title" aria-describedby="scan-review-description">
      <div className="confirmation-dialog scan-review-content">
        <header>
          <div>
            <h2 id="scan-review-title">Run {profile} scan?</h2>
            <p id="scan-review-description">{workspaceName ? <>on <strong className="break-all">{workspaceName}</strong> — </> : null}Review current inputs, analyzer readiness, and network use. Files are rediscovered when the scan starts; this review does not modify your project.</p>
          </div>
          <Button variant="ghost" size="icon" type="button" onClick={onCancel} disabled={busy} aria-label="Close">×</Button>
        </header>
        {review.loading ? <p role="status">Reviewing workspace inputs…</p> : review.error || !validPlan ? <div role="alert" className="availability-note">
          <p>{review.error ? scanReviewErrorText(review.error) : 'The server did not return a scan plan.'}</p>
          <Button variant="outline" type="button" onClick={() => void review.reload()}>Retry review</Button>
        </div> : <>
          <p><strong>{plan.selected_files}</strong> selected source files, {plan.candidate_files} candidates, {plan.dependency_inputs?.length ?? 0} dependency inputs</p>
          <p className="text-xs text-[var(--color-ink-soft)]">{plan.exclusions?.length ?? 0} exclusion patterns, {Object.values(plan.skip_counts ?? {}).reduce((sum, count) => sum + count, 0)} skipped entries</p>
          {!!plan.frameworks?.length && <p><strong>Detected</strong> {plan.frameworks.join(' / ')}</p>}
          <div className="scan-review-list" role="group" aria-label="Analyzer plan">
            {planned.map((row) => <section key={row.id} className="scan-review-row">
              <header><strong>{row.display_name}</strong><span>{row.planned ? row.ready ? 'Ready' : 'Setup required' : 'Skipped'}</span></header>
              <p>{row.reason}{row.planned && row.detail ? ` · ${row.detail}` : ''}</p>
              {row.planned && <p>Network: {row.network === 'none' ? 'No outbound requests during analysis' : row.network === 'loopback-only' ? 'Local server on this computer' : 'May contact external services'}{row.network_note ? ` · ${row.network_note}` : ''}</p>}
            </section>)}
          </div>
          {planned.length < plan.analyzers.length && <details>
            <summary>Skipped checks ({plan.analyzers.length - planned.length})</summary>
            {plan.analyzers.filter((row) => !row.planned).map((row) => <p key={row.id}>{row.display_name} - {row.reason}</p>)}
          </details>}
          {setup && setup.tools > 0 && setupRows.length > 0 && <p className="availability-note"><strong>First run setup:</strong> {setupNames} {setupRows.length === 1 ? 'needs' : 'need'} managed tools; expect {setupSize}. This can take several minutes.</p>}
          {profile === 'local' && <p>Only built-in static security and secret checks run. No tool downloads.</p>}
          <label className="scan-review-incremental">
            <input type="checkbox" checked={incremental} onChange={(event) => setIncremental(event.target.checked)} />
            <span>Incremental — re-scan only files changed since the last completed scan (falls back to a full scan when there is none)</span>
          </label>
          {planned.length === 0 && <p role="alert">No analyzers have applicable inputs for this profile. Choose another profile or update file selection.</p>}
        </>}
        <footer>
          <Button ref={cancelRef} variant="outline" type="button" onClick={onCancel} disabled={busy}>Cancel</Button>
          <Button type="button" onClick={() => onConfirm({ incremental })} disabled={busy || review.loading || !!review.error || !validPlan || planned.length === 0}>{busy ? 'Starting…' : confirmLabel}</Button>
        </footer>
      </div>
    </dialog>
  );
}
