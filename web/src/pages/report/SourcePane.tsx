import { useEffect, useId, useRef, useState } from 'react';
import { api, type CloudAIPreview } from '../../api';
import type { Finding } from '../../types';
import { message } from '../../lib/notice';
import { SEVERITY_LABELS, analyzerName, findingFixSuggestion, findingLocation, friendlyFindingTitle, ruleDocsUrl } from '../../lib/format';
import { copyToClipboard } from '../../lib/clipboard';
import { useLoad } from '../../hooks/useLoad';
import { SkeletonLines } from '../../components/skeletons';
import { CommentsPanel } from '../../components/CommentsPanel';

/** Friendly copy for the preview endpoint's error codes; anything else keeps the
 *  server message. useLoad hands errors over as strings ("CODE: message"), so the
 *  codes are matched by prefix rather than a code field. */
function previewErrorText(error: unknown): string {
  const text = typeof error === 'string' ? error : message(error);
  if (text.startsWith('SOURCE_FILE_TOO_LARGE')) return 'This source file is larger than 1 MB, so Blunt Code will not load it into the preview. Open it in your editor instead.';
  if (text.startsWith('SOURCE_FILE_NOT_FOUND')) return 'The file moved or was deleted after this scan ran, so there is nothing to preview yet.';
  if (text.startsWith('SOURCE_PATH_UNAVAILABLE')) return 'No source preview is available for this finding — it was reported at the project level.';
  if (text.startsWith('SOURCE_NOT_A_FILE')) return 'Only source files can be previewed.';
  if (text.startsWith('FINDING_NOT_FOUND')) return 'This finding is no longer in the report, so there is nothing to preview.';
  if (text.startsWith('SOURCE_UNAVAILABLE')) return 'The pinned source for this scan is no longer available. Pull request content lives in the app-owned store and is removed when old scans are pruned. Rescan to view it.';
  return text;
}

/** vscode://file link for a finding, or undefined when the workspace root or
 *  file path is unknown. Windows roots keep their drive letter (C:/…). */
export function editorUrl(root: string | undefined, finding: Finding): string | undefined {
  if (!root || !finding.relative_path) return undefined;
  const base = root.replace(/\\/g, '/').replace(/\/+$/, '');
  const rel = finding.relative_path.replace(/\\/g, '/').replace(/^\/+/, '');
  const path = `${base}/${rel}`.replace(/^\/*/, '/');
  const line = finding.start_line ? `:${finding.start_line}` : '';
  return `vscode://file${encodeURI(path)}${line}`;
}

/**
 * Finding detail for the analysis layout: what the problem is (title, rule,
 * message, remediation) first, then the code with the highlighted range, then
 * the triage actions. On very wide screens it docks beside the list; below
 * 100rem it is a drawer over the right edge so every table column stays
 * visible; on phones it is a full-height sheet (see styles.css "Source pane").
 */
export function SourcePane({
  scanId,
  scanKind,
  finding,
  workspaceId,
  onClose,
  onPrev,
  onNext,
  hasPrev,
  hasNext,
  onSuppress,
  onRestore,
  workspaceRoot,
}: {
  scanId: string;
  /** Diff scans are the only rows with a pinned source side safe for G2. */
  scanKind?: string;
  finding: Finding;
  workspaceId: string;
  onClose: () => void;
  onPrev: () => void;
  onNext: () => void;
  hasPrev: boolean;
  hasNext: boolean;
  onSuppress: (finding: Finding) => void;
  onRestore: (finding: Finding) => void;
  /** Absolute workspace folder, when known, for the "Open in editor" link. */
  workspaceRoot?: string;
}) {
  const preview = useLoad((signal) => api.findingPreview(scanId, finding.id, { signal }), [scanId, finding.id]);
  const settings = useLoad(api.settings, []);
  const cloudConfirmID = useId();
  const [copied, setCopied] = useState(false);
  const [aiCopied, setAICopied] = useState(false);
  const [aiBusy, setAIBusy] = useState(false);
  const [aiError, setAIError] = useState('');
  const [aiResult, setAIResult] = useState<{ text: string } | null>(null);
  const [cloudBusy, setCloudBusy] = useState(false);
  const [cloudError, setCloudError] = useState('');
  const [cloudPreview, setCloudPreview] = useState<CloudAIPreview | null>(null);
  const [cloudConfirmed, setCloudConfirmed] = useState(false);
  const [cloudResult, setCloudResult] = useState<{ text: string } | null>(null);
  const [cloudCopied, setCloudCopied] = useState(false);
  const aiRequestSeq = useRef(0);
  const [commentsOpen, setCommentsOpen] = useState(false);
  const [editorLaunchRequested, setEditorLaunchRequested] = useState(false);
  const [copyFailed, setCopyFailed] = useState(false);
  const paneRef = useRef<HTMLElement>(null);
  // Opening the detail pane is a workflow shift, not a background update: move
  // focus to the named pane so its controls are the next Tab stops. When the
  // selection changes from inside the pane (Prev/Next), focus stays put.
  useEffect(() => {
    const pane = paneRef.current;
    if (!pane || pane.contains(document.activeElement)) return;
    const active = document.activeElement instanceof Element ? document.activeElement : null;
    if (!active || active === document.body || active.closest('.findings-table')) pane.focus();
  }, [finding.id]);
  useEffect(() => { setCommentsOpen(false); setEditorLaunchRequested(false); setCopyFailed(false); }, [finding.id]);
  useEffect(() => {
    aiRequestSeq.current += 1;
    setAIResult(null);
    setAIError('');
    setAIBusy(false);
    setAICopied(false);
    setCloudPreview(null);
    setCloudConfirmed(false);
    setCloudResult(null);
    setCloudError('');
    setCloudBusy(false);
    setCloudCopied(false);
  }, [finding.id, scanId]);
  useEffect(() => {
    if (!copied) return;
    const timer = window.setTimeout(() => setCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [copied]);
  useEffect(() => {
    if (!aiCopied) return;
    const timer = window.setTimeout(() => setAICopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [aiCopied]);
  useEffect(() => {
    if (!cloudCopied) return;
    const timer = window.setTimeout(() => setCloudCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [cloudCopied]);
  /** Esc closes the pane wherever focus sits; arrows walk findings while focus is inside the pane.
   *  An open dialog (suppress, notes…) owns Escape though — closing the pane underneath it would
   *  dismiss the wrong layer, so skip and let the dialog's handler (which ignores events a pane
   *  has already handled) win instead. */
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      const target = event.target instanceof Element ? event.target : null;
      const active = document.activeElement instanceof Element ? document.activeElement : null;
      if (target?.closest('dialog') || active?.closest('dialog')) return;
      event.preventDefault();
      onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);
  const copyLocation = async () => {
    if (await copyToClipboard(findingLocation(finding))) {
      setCopied(true);
      setCopyFailed(false);
    } else {
      setCopyFailed(true);
    }
  };
  const pinnedDiffScan = scanKind === 'diff';
  const localAIConfigured = pinnedDiffScan && settings.data?.local_ai_enabled === true && Boolean(settings.data.local_ai_endpoint && settings.data.local_ai_model);
  const cloudAIConfigured = pinnedDiffScan && settings.data?.cloud_ai_enabled === true && Boolean(settings.data.cloud_ai_endpoint && settings.data.cloud_ai_model && settings.data.cloud_ai_key_configured);
  const requestLocalAI = async () => {
    const requestSeq = ++aiRequestSeq.current;
    setAIBusy(true);
    setAIError('');
    setAIResult(null);
    try {
      const result = await api.findingLocalAI(scanId, finding.id);
      if (requestSeq === aiRequestSeq.current) setAIResult({ text: result.text });
    } catch (error) {
      if (requestSeq === aiRequestSeq.current) setAIError(message(error));
    } finally {
      if (requestSeq === aiRequestSeq.current) setAIBusy(false);
    }
  };
  const requestCloudPreview = async () => {
    const requestSeq = ++aiRequestSeq.current;
    setCloudBusy(true);
    setCloudError('');
    setCloudPreview(null);
    setCloudConfirmed(false);
    setCloudResult(null);
    try {
      const preview = await api.cloudAIPreview(scanId, finding.id);
      if (requestSeq === aiRequestSeq.current) setCloudPreview(preview);
    } catch (error) {
      if (requestSeq === aiRequestSeq.current) setCloudError(message(error));
    } finally {
      if (requestSeq === aiRequestSeq.current) setCloudBusy(false);
    }
  };
  const sendCloudAI = async () => {
    if (!cloudPreview || !cloudConfirmed) return;
    const requestSeq = ++aiRequestSeq.current;
    setCloudBusy(true);
    setCloudError('');
    try {
      const result = await api.cloudAISend(scanId, finding.id, cloudPreview.payload_sha256, cloudPreview.confirmation_sha256);
      if (requestSeq === aiRequestSeq.current) {
        setCloudResult({ text: result.text });
        setCloudPreview(null);
        setCloudConfirmed(false);
      }
    } catch (error) {
      if (requestSeq === aiRequestSeq.current) setCloudError(message(error));
    } finally {
      if (requestSeq === aiRequestSeq.current) setCloudBusy(false);
    }
  };
  const copyCloudAI = async () => {
    if (!cloudResult) return;
    if (await copyToClipboard(cloudResult.text)) setCloudCopied(true);
    else setCloudError('Could not copy the cloud AI remediation.');
  };

  const copyLocalAI = async () => {
    if (!aiResult) return;
    if (await copyToClipboard(aiResult.text)) setAICopied(true);
    else setAIError('Could not copy the local AI remediation.');
  };
  const data = preview.data;
  const suppressed = finding.status === 'suppressed';
  const canSuppress = Boolean(workspaceId && finding.fingerprint);
  // When the backend could only echo the rule id back as the title, the heading
  // is synthesized from the message so it reads like a sentence, not an id.
  const title = friendlyFindingTitle(finding);
  const docsUrl = ruleDocsUrl(finding);
  // Semgrep's machine replacement text, shown read-only next to the prose
  // remediation so the two never collapse into one ambiguous blob again.
  const fixSuggestion = findingFixSuggestion(finding);
  const openUrl = editorUrl(workspaceRoot, finding);
  return <>
  {/* biome-ignore lint/a11y/noStaticElementInteractions lint/a11y/useKeyWithClickEvents: phone-only (CSS) dimmer behind the full-height sheet; tapping it closes the sheet, keyboard users close with Esc or the × button. */}
  <div className="source-pane-backdrop" aria-hidden="true" onClick={onClose} />
  <aside ref={paneRef} className="source-pane pane-fade" aria-label={`Source for ${title}`} tabIndex={-1}>
    <div className="source-pane-head">
      <button type="button" className="icon-button" onClick={onPrev} disabled={!hasPrev} aria-label="Previous finding" title="Previous finding (↑ in the list)">↑</button>
      <button type="button" className="icon-button" onClick={onNext} disabled={!hasNext} aria-label="Next finding" title="Next finding (↓ in the list)">↓</button>
      <code title={findingLocation(finding)}>{findingLocation(finding)}</code>
      <span className={`severity ${finding.severity}`}>{SEVERITY_LABELS[finding.severity] ?? finding.severity}</span>
      <button type="button" className="icon-button" onClick={onClose} aria-label="Close source pane" title="Close (Esc)">×</button>
    </div>
    <div className="source-pane-scroll">
      <div className="source-pane-context">
        <div className="context-row"><strong>{title}</strong>{finding.rule_id && finding.rule_id !== title && <code>{finding.rule_id}</code>}<span className="badge">{analyzerName(finding.analyzer_id)}</span>{finding.status && <span className={`status-text${suppressed ? ' suppressed' : ''}`}>{finding.status}</span>}</div>
        <p className="pane-message">{finding.message}</p>
        <p className="remediation">{finding.remediation || 'No remediation provided for this rule.'}</p>
        {fixSuggestion && <div className="fix-suggestion">
          <span className="fix-suggestion-label">Suggested replacement — review it before editing; nothing is applied for you.</span>
          <pre><code>{fixSuggestion}</code></pre>
        </div>}
        <div className="local-ai-panel" aria-live="polite">
          <div>
            <strong>Local AI remediation</strong>
            <p>Explicit request only. Sends the rule, title, and redacted context of up to 20 lines before and after the finding to your configured loopback model; the response is never applied or executed.</p>
          </div>
          {localAIConfigured ? (
            <button type="button" className="button secondary" disabled={aiBusy} onClick={() => void requestLocalAI()}>{aiBusy ? 'Asking local model…' : 'Get local AI remediation'}</button>
          ) : (
            <span className="muted" role="note">{!pinnedDiffScan ? 'Local AI needs a pinned diff scan.' : settings.loading ? 'Loading local AI settings…' : 'Local AI is off in Settings.'}</span>
          )}
          {aiError && <p className="local-ai-error" role="alert">{aiError}</p>}
          {aiResult && <div className="local-ai-result">
            <div className="local-ai-result-head">
              <span>Read-only suggestion — review before editing.</span>
              <button type="button" className="text-button" onClick={() => void copyLocalAI()}>{aiCopied ? 'Copied' : 'Copy suggestion'}</button>
            </div>
            <pre><code>{aiResult.text}</code></pre>
          </div>}
        </div>
        <div className="local-ai-panel cloud-ai-panel" aria-live="polite">
          <div>
            <strong>Cloud AI remediation</strong>
            <p>Explicit two-step request only. First inspect the exact redacted payload and SHA256; nothing reaches the provider until you confirm that preview. The response is never applied or executed.</p>
          </div>
          {cloudAIConfigured ? (
            <button type="button" className="button secondary" disabled={cloudBusy} onClick={() => void requestCloudPreview()}>{cloudBusy && !cloudPreview ? 'Preparing payload…' : cloudPreview ? 'Refresh payload preview' : 'Review cloud AI payload'}</button>
          ) : (
            <span className="muted" role="note">{!pinnedDiffScan ? 'Cloud AI needs a pinned diff scan.' : settings.loading ? 'Loading cloud AI settings…' : 'Cloud AI is off or missing a key in Settings.'}</span>
          )}
          {cloudError && <p className="local-ai-error" role="alert">{cloudError}</p>}
          {cloudPreview && <div className="cloud-ai-preview">
            <strong>Exact redacted provider payload (authorization headers excluded)</strong>
            <div className="cloud-ai-destination">
              <span className="cloud-ai-detail">Provider: <code>{cloudPreview.provider}</code></span>
              <span className="cloud-ai-detail">Destination: <code>{cloudPreview.endpoint}</code></span>
              <span className="cloud-ai-detail">Model: <code>{cloudPreview.model}</code></span>
              <span className="cloud-ai-detail">Scan profile: <code>{cloudPreview.scan_profile}</code></span>
            </div>
            <pre><code>{cloudPreview.payload}</code></pre>
            <span className="cloud-ai-hash">Payload SHA256: <code>{cloudPreview.payload_sha256}</code></span>
            <span className="cloud-ai-hash">Confirmation SHA256: <code>{cloudPreview.confirmation_sha256}</code></span>
            <div className="cloud-ai-confirm">
              <input id={cloudConfirmID} type="checkbox" checked={cloudConfirmed} onChange={(event) => setCloudConfirmed(event.target.checked)} disabled={cloudBusy} />
              <label htmlFor={cloudConfirmID}>I reviewed this exact payload and both SHA256 values for this finding and destination.</label>
            </div>
            <button type="button" className="button secondary" disabled={!cloudConfirmed || cloudBusy} onClick={() => void sendCloudAI()}>{cloudBusy ? 'Sending confirmed payload…' : 'Send confirmed payload'}</button>
          </div>}
          {cloudResult && <div className="local-ai-result">
            <div className="local-ai-result-head">
              <span>Read-only cloud suggestion — review before editing.</span>
              <button type="button" className="text-button" onClick={() => void copyCloudAI()}>{cloudCopied ? 'Copied' : 'Copy suggestion'}</button>
            </div>
            <pre><code>{cloudResult.text}</code></pre>
          </div>}
        </div>
        {docsUrl && <a href={docsUrl} target="_blank" rel="noreferrer" title="Opens the rule's documentation">Rule docs</a>}
      </div>
      <div className="source-pane-body">
        {preview.loading ? <SkeletonLines lines={8} /> : preview.error ? <div className="source-pane-error" role="note"><strong>Preview unavailable</strong>{previewErrorText(preview.error)}</div> : data ? <>
          <p className="source-provenance" role="note">{data.note ?? (pinnedDiffScan ? 'Source pinned to the commit this scan read.' : 'Current source near this finding.')}</p>
          <pre className="code-preview">{data.lines.map((line) => <code key={line.number} className={line.number >= (data.highlight_start_line ?? 0) && line.number <= (data.highlight_end_line ?? 0) ? 'highlight' : ''}><span aria-hidden="true">{line.number}</span>{line.text || ' '}</code>)}</pre>
        </> : null}
      </div>
    </div>
    <div className="source-pane-foot">
      {openUrl && <a className="button secondary open-in-editor" href={openUrl} title="Opens this line in VS Code" onClick={() => setEditorLaunchRequested(true)}>Open in editor</a>}
      <button type="button" className={`button secondary copy-location${copied ? ' copied' : ''}`} onClick={() => void copyLocation()}>{copied ? 'Copied' : 'Copy location'}</button>
      {canSuppress && (suppressed
        ? <button type="button" className="text-button restore-finding" onClick={() => onRestore(finding)}>Restore</button>
        : <button type="button" className="text-button suppress-finding" onClick={() => onSuppress(finding)}>Suppress…</button>)}
      <button type="button" className="text-button" aria-expanded={commentsOpen} onClick={() => setCommentsOpen((open) => !open)}>{commentsOpen ? 'Hide notes' : 'Notes'}</button>
      {editorLaunchRequested && openUrl && <span className="source-action-status" role="status">VS Code launch requested. If nothing opens, use Copy location.</span>}
      {copyFailed && <span className="source-action-status" role="alert">Copy failed. Select the location text above and copy it manually.</span>}
    </div>
    {commentsOpen && <div className="source-pane-comments"><CommentsPanel key={`${workspaceId}:${finding.fingerprint ?? finding.id}`} workspaceId={workspaceId} fingerprint={finding.fingerprint ?? finding.id ?? 'unknown'} title={findingLocation(finding)} /></div>}
  </aside>
  </>;
}
