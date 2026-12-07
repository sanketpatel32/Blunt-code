import { useState } from 'react';
import { ApiError, api } from '../../api';
import type { PRCommentResult, Scan } from '../../types';
import { message } from '../../lib/notice';
import { safeForgeUrl } from '../../lib/forgeText';
import { Button } from '../../components/ui/button';

/**
 * Preview, then post, the PR summary comment. The server renders the body
 * from the stored scan; the UI only echoes the preview's hash back, so what
 * is posted is exactly what was shown. Nothing posts without a click.
 */
export function PRCommentPanel({ scan }: { scan: Scan }) {
  const [preview, setPreview] = useState<PRCommentResult | null>(null);
  const [posted, setPosted] = useState<PRCommentResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [needsConfirm, setNeedsConfirm] = useState(false);
  const meta = scan.pr_meta;
  if (!meta?.pr_number || (scan.state !== 'completed' && scan.state !== 'completed_with_warnings')) return null;
  const prUrl = safeForgeUrl(meta.pr_url);

  const loadPreview = async () => {
    setBusy(true);
    setError('');
    setNeedsConfirm(false);
    setPosted(null);
    try {
      setPreview(await api.prComment(scan.id, { dry_run: true }));
    } catch (e) {
      setError(message(e));
    } finally {
      setBusy(false);
    }
  };
  const post = async (confirmNew: boolean) => {
    if (!preview) return;
    setBusy(true);
    setError('');
    try {
      const result = await api.prComment(scan.id, { body_sha256: preview.body_sha256, ...(confirmNew ? { confirm_new: true } : {}) });
      setPosted(result);
      setPreview(null);
      setNeedsConfirm(false);
    } catch (e) {
      const code = e instanceof ApiError ? e.code : '';
      if (code === 'COMMENT_CONFIRMATION_REQUIRED') {
        setNeedsConfirm(true);
        setError("Couldn't confirm the earlier post — check the PR. Post anyway creates a new comment.");
      } else if (code === 'PR_SCAN_STALE') {
        setPreview(null);
        setError('The pull request changed since this scan. Rescan before posting.');
      } else if (code === 'COMMENT_BODY_CHANGED') {
        setPreview(null);
        setError('The comment changed since the preview. Preview it again.');
      } else {
        setError(message(e));
      }
    } finally {
      setBusy(false);
    }
  };

  return <div className="local-ai-panel pr-comment-panel" aria-live="polite">
    <div>
      <strong>Summary comment</strong>
      <p>Posts the verdict, tier counts and up to 20 Introduced rows (severity, rule, analyzer, location) to the pull request. No finding messages or code. Posting again updates the same comment.</p>
    </div>
    {!preview && <Button size="sm" variant="outline" className="justify-self-start" disabled={busy} onClick={() => void loadPreview()}>{busy ? 'Preparing…' : posted ? 'Preview again' : 'Preview summary comment'}</Button>}
    {preview && <div className="cloud-ai-preview">
      <pre aria-label="Comment preview">{preview.body}</pre>
      <span className="cloud-ai-hash">body_sha256 {preview.body_sha256}</span>
      <div className="cloud-ai-actions">
        <Button size="sm" disabled={busy} onClick={() => void post(false)}>{busy ? 'Posting…' : 'Post summary'}</Button>
        {needsConfirm && <Button size="sm" variant="outline" disabled={busy} onClick={() => void post(true)}>Post anyway</Button>}
        <Button size="sm" variant="ghost" disabled={busy} onClick={() => { setPreview(null); setNeedsConfirm(false); setError(''); }}>Cancel</Button>
      </div>
    </div>}
    {posted && <p role="status">Summary comment {posted.action === 'updated' ? 'updated' : 'posted'}{prUrl ? <> on <a href={prUrl} target="_blank" rel="noreferrer noopener">#{meta.pr_number}</a></> : null}.</p>}
    {error && <p className="local-ai-error" role="alert">{error}</p>}
  </div>;
}
