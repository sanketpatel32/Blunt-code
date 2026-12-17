import { useT } from '../lib/i18n';
import { useRef, useState } from 'react';
import { ScanLine } from 'lucide-react';
import { ApiError, api } from '../api';
import type { Workspace } from '../types';
import type { Route } from '../lib/router';
import { message, type Notice } from '../lib/notice';
import { Button } from './ui/button';
import { ScanReviewDialog } from './ScanReviewDialog';

type Props = {
  workspace: Workspace;
  go: (route: Route) => void;
  notify: (notice: Notice) => void;
} & ({ kind: 'local' } | { kind: 'review'; profile: string });

export function StartCheck(props: Props) {
  const { t } = useT();
  const { workspace, go, notify } = props;
  const [review, setReview] = useState(false);
  const [busy, setBusy] = useState(false);
  const pending = useRef(false);
  const disabled = busy || workspace.root_missing;

  async function start(options?: { incremental: boolean }) {
    if (pending.current || disabled) return;
    pending.current = true;
    setBusy(true);
    try {
      const profile = props.kind === 'local' ? 'local' : props.profile;
      const scan = await api.startScan(workspace.id, profile, undefined, options);
      go({ page: 'scan', id: scan.id });
    } catch (error) {
      if (error instanceof ApiError && error.code === 'SCAN_ALREADY_ACTIVE' && typeof error.details?.scan_id === 'string') {
        go({ page: 'scan', id: error.details.scan_id });
      } else {
        notify({ kind: 'error', text: message(error) });
      }
    } finally {
      pending.current = false;
      setBusy(false);
    }
  }

  if (props.kind === 'local') return (
    <button type="button" className="button primary studio-check" title={t('project.check')} aria-label={t('project.check')}
      aria-busy={busy} disabled={disabled} onClick={() => void start()}>
      <ScanLine size={18} aria-hidden="true" />
      <span>{t(busy ? 'project.starting' : 'project.check')}</span>
    </button>
  );

  return <>
    <Button disabled={disabled} onClick={() => setReview(true)}>Run scan</Button>
    {review && <ScanReviewDialog workspaceId={workspace.id} workspaceName={workspace.name}
      profile={props.profile} confirmLabel={'Run ' + props.profile + ' scan'} busy={busy}
      onCancel={() => setReview(false)} onConfirm={options => void start(options)} />}
  </>;
}
