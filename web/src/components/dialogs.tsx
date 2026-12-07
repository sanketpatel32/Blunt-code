import { useEffect, useRef, useState, type FormEvent } from 'react';
import { api, ApiError, type CreatedWorkspace } from '../api';
import type { Finding, SourcePreview } from '../types';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { findingLocation } from '../lib/format';
import { copyToClipboard } from '../lib/clipboard';
import { useLoad } from '../hooks/useLoad';
import { useDialogA11y } from '../hooks/useDialogA11y';
import { ErrorPanel, Loading } from './ui';
import { Button } from './ui/button';
import { Input } from './ui/input';
import { TEMPLATE_STORAGE_KEY } from './WorkspaceTemplates';

export function AddWorkspaceDialog({ onClose, onCreated, notify }: { onClose: () => void; onCreated: (workspace: CreatedWorkspace) => void; notify: (n: Notice) => void }) {
  const [path, setPath] = useState('');
  const [name, setName] = useState(() => {
    // One-shot prefill: a template's suggested name seeds the dialog exactly
    // once, then the stored key is consumed so a stale suggestion never
    // resurfaces (or suppresses folder-derived naming) in a later session.
    try {
      const raw = localStorage.getItem(TEMPLATE_STORAGE_KEY);
      if (raw) {
        localStorage.removeItem(TEMPLATE_STORAGE_KEY);
        const p = JSON.parse(raw) as { name?: string };
        if (p.name) return p.name;
      }
    } catch { /* ignore */ }
    return '';
  });
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const pickerGeneration = useRef(0);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  useEffect(() => {
    const onTemplate = (e: Event) => {
      const ce = e as CustomEvent<{ name?: string }>;
      if (ce.detail?.name) {
        setName((cur) => cur || ce.detail.name!);
        // The event consumed the suggestion; drop the stored copy so it stays one-shot.
        try { localStorage.removeItem(TEMPLATE_STORAGE_KEY); } catch { /* ignore */ }
      }
    };
    window.addEventListener('bluntcode:use-template', onTemplate as EventListener);
    return () => window.removeEventListener('bluntcode:use-template', onTemplate as EventListener);
  }, []);
  const pathInputRef = useRef<HTMLInputElement>(null);
  const { dialogRef } = useDialogA11y({ onClose, busy, autoFocusRef: pathInputRef });
  const invalidatePicker = () => {
    // Typing or submitting a manual path wins over a picker that is still open;
    // otherwise a late picker result could overwrite the user's newer input.
    pickerGeneration.current += 1;
    setPicking(false);
  };
  const pick = async () => {
    // Folder picking is separate from form submission: a blocked or slow picker
    // must never turn the submit into "Adding…" or lock Cancel/Escape behind it.
    if (picking || busy) return;
    const generation = ++pickerGeneration.current;
    setPicking(true);
    try {
      const result = await api.selectFolder();
      if (!mounted.current || generation !== pickerGeneration.current || result.cancelled || !result.path) return;
      const folder = result.path;
      setPath(folder);
      setName((current) => current || folder.split(/[\\/]/).filter(Boolean).pop() || 'Workspace');
    } catch (e) {
      if (mounted.current && generation === pickerGeneration.current) notify({ kind: 'error', text: message(e) });
    } finally {
      if (mounted.current && generation === pickerGeneration.current) setPicking(false);
    }
  };
  /** Path problems show under the field (and keep focus there) instead of a toast in the corner. */
  const [pathError, setPathError] = useState('');
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    invalidatePicker();
    const value = normalizeFolderPath(path);
    if (!value) return;
    const local = folderPathProblem(value);
    if (local) { setPathError(local); pathInputRef.current?.focus(); return; }
    setBusy(true);
    try {
      onCreated(await api.createWorkspace({ root_path: value, name: name.trim() || undefined }));
    } catch (e) {
      if (e instanceof ApiError && e.code === 'INVALID_PATH') { setPathError(e.message); pathInputRef.current?.focus(); }
      else notify({ kind: 'error', text: message(e) });
    } finally { setBusy(false); }
  };
  return (
    <dialog ref={dialogRef} className="modal-dialog" aria-labelledby="add-workspace-title"><form onSubmit={(event) => void submit(event)}><header><h2 id="add-workspace-title">Add workspace</h2><Button variant="ghost" size="icon" type="button" onClick={onClose} disabled={busy} aria-label="Close">×</Button></header><p>Choose a project folder. Blunt Code keeps a reference and never changes your source files.</p><label htmlFor="add-workspace-path">Folder path</label><div className="picker-row flex gap-2"><Input id="add-workspace-path" ref={pathInputRef} value={path} onChange={(event) => { invalidatePicker(); setPath(event.target.value); if (pathError) setPathError(''); }} placeholder="C:\Projects\my-app" required className="flex-1" aria-invalid={pathError ? true : undefined} aria-describedby={pathError ? 'add-workspace-path-error' : undefined} /><Button type="button" variant="outline" onClick={() => void pick()} disabled={busy || picking}>{picking ? 'Browsing…' : 'Browse…'}</Button></div>{pathError && <p id="add-workspace-path-error" className="field-error" role="alert">{pathError}</p>}<label>Workspace name <Input value={name} onChange={(event) => setName(event.target.value)} placeholder="Optional" /></label><footer className="flex justify-end gap-2"><Button type="button" variant="outline" onClick={onClose} disabled={busy}>Cancel</Button><Button type="submit" disabled={busy || !path.trim()}>{busy ? 'Adding…' : 'Add workspace'}</Button></footer></form></dialog>);
}

export function ConfirmationDialog({ title, description, confirmLabel, busy, onCancel, onConfirm, tone = 'destructive' }: { title: string; description: string; confirmLabel: string; busy: boolean; onCancel: () => void; onConfirm: () => void; /** destructive (default) for irreversible actions; primary for safe starts like running a scan. */ tone?: 'destructive' | 'primary' }) {
  const cancelRef = useRef<HTMLButtonElement>(null);
  const { dialogRef } = useDialogA11y({ onClose: onCancel, busy, autoFocusRef: cancelRef });
  return (
    <dialog ref={dialogRef} className="modal-dialog" aria-labelledby="confirmation-title"><div className="confirmation-dialog"><header><h2 id="confirmation-title">{title}</h2><Button variant="ghost" size="icon" type="button" onClick={onCancel} disabled={busy} aria-label="Close">×</Button></header><p>{description}</p><footer className="flex justify-end gap-2"><Button ref={cancelRef} type="button" variant="outline" onClick={onCancel} disabled={busy}>Cancel</Button><Button type="button" variant={tone === 'primary' ? 'default' : 'destructive'} onClick={onConfirm} disabled={busy}>{busy ? 'Working…' : confirmLabel}</Button></footer></div></dialog>);
}

/** Upper bound on the optional suppression note; mirrors the backend's maxSuppressionReasonLength. */
export const SUPPRESSION_REASON_MAX = 500;

/** Client-side check for the one mistake the server cannot fix: a relative
 *  path means nothing to the app, which runs from its own folder. Absolute
 *  Windows (C:\\, \\\\server\\share), POSIX (/…) and home (~) paths pass. */
export function normalizeFolderPath(value: string): string {
  // Windows Explorer's "Copy as path" includes surrounding quotes; they are
  // shell quoting, not part of the folder name.
  return value.trim().replace(/^["']|["']$/g, '');
}

export function folderPathProblem(value: string): string {
  const path = normalizeFolderPath(value);
  if (/^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\') || path.startsWith('/') || path === '~' || /^~[\\/]/.test(path)) return '';
  if (/^[A-Za-z]:$/.test(path)) return `Add a backslash to scan the whole drive (${path}\\), or pick a folder on it.`;
  return 'Use the full folder path, for example C:\\Projects\\my-app, or use Browse to pick it.';
}

/**
 * "Suppress this finding" dialog: records a fingerprint dismissal for the workspace.
 * A reason is required (capped at 500 characters) so the list explains itself
 * later; the quick picks fill it in one click. Confirming posts the
 * suppression and hands control back to the caller (which closes the dialog and
 * refreshes the findings list). Errors keep the dialog open so nothing is lost.
 */
export function SuppressFindingDialog({ workspaceId, finding, onClose, onSuppressed, notify }: { workspaceId: string; finding: Finding; onClose: () => void; onSuppressed: (reason: string) => void; notify: (n: Notice) => void }) {
  const [reason, setReason] = useState('');
  const [busy, setBusy] = useState(false);
  const [reasonMissing, setReasonMissing] = useState(false);
  const reasonRef = useRef<HTMLTextAreaElement>(null);
  const { dialogRef } = useDialogA11y({ onClose, busy, autoFocusRef: reasonRef });
  const name = finding.title ?? finding.rule_id ?? 'finding';
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (!finding.fingerprint) return;
    if (!reason.trim()) { setReasonMissing(true); reasonRef.current?.focus(); return; }
    setBusy(true);
    try {
      await api.addSuppression(workspaceId, finding.fingerprint, reason.trim());
      onSuppressed(reason.trim());
    } catch (e) {
      notify({ kind: 'error', text: message(e) });
      setBusy(false);
    }
  };
  return (
    <dialog ref={dialogRef} className="modal-dialog" aria-labelledby="suppress-finding-title"><form onSubmit={(event) => void submit(event)}><header><h2 id="suppress-finding-title">Suppress this finding?</h2><button type="button" className="icon-button" onClick={onClose} aria-label="Close">×</button></header><p className="suppress-finding-context"><strong>{name}</strong> <code>{findingLocation(finding)}</code></p><p id="suppress-finding-hint">Suppressing hides this finding, matched by its fingerprint, from this workspace’s counts, grade, reports, and CI gate — in this scan and all future ones.</p><label htmlFor="suppress-finding-reason">Reason<textarea id="suppress-finding-reason" ref={reasonRef} rows={3} maxLength={SUPPRESSION_REASON_MAX} value={reason} aria-required="true" onChange={(event) => { setReason(event.target.value); if (reasonMissing) setReasonMissing(false); }} placeholder="Why this finding is being hidden" aria-invalid={reasonMissing || undefined} aria-describedby={`suppress-finding-hint suppress-finding-count${reasonMissing ? ' suppress-finding-reason-error' : ''}`} /></label>{reasonMissing && <p id="suppress-finding-reason-error" className="field-error" role="alert">Add a reason, or pick one below, so the suppression explains itself later.</p>}<div className="reason-suggestions" role="group" aria-label="Common reasons">{['False positive', 'Safe by design', 'Documented in runbook', 'Third-party code', 'Tracked externally'].map((suggestion) => <button key={suggestion} type="button" className="text-button reason-suggestion" onClick={() => { setReason(suggestion); setReasonMissing(false); reasonRef.current?.focus(); }}>{suggestion}</button>)}</div><small id="suppress-finding-count" className="suppress-finding-count">{reason.length}/{SUPPRESSION_REASON_MAX} characters</small><footer><button type="button" className="button secondary" onClick={onClose} disabled={busy}>Cancel</button><button type="submit" className="button danger" disabled={busy || !finding.fingerprint}>{busy ? 'Suppressing…' : 'Suppress finding'}</button></footer><small className="muted">You can restore it anytime from the workspace’s Suppressions list.</small></form></dialog>);
}

export function FindingPreviewDialog({ scanId, finding, onClose }: { scanId: string; finding: Finding; onClose: () => void }) {
  const preview = useLoad((signal) => api.findingPreview(scanId, finding.id, { signal }), [scanId, finding.id]);
  const closeRef = useRef<HTMLButtonElement>(null);
  const { dialogRef } = useDialogA11y({ onClose, autoFocusRef: closeRef });
  const [copied, setCopied] = useState(false);
  const [fingerprintCopied, setFingerprintCopied] = useState(false);
  const copyTimer = useRef<number | undefined>(undefined);
  const fingerprintTimer = useRef<number | undefined>(undefined);
  useEffect(() => () => { window.clearTimeout(copyTimer.current); window.clearTimeout(fingerprintTimer.current); }, []);
  /** Copies the file:line:col location using the shared clipboard helper; the label confirms briefly instead of raising a toast. */
  const copyLocation = async () => {
    if (!(await copyToClipboard(findingLocation(finding)))) return;
    setCopied(true);
    window.clearTimeout(copyTimer.current);
    copyTimer.current = window.setTimeout(() => setCopied(false), 2000);
  };
  /** Copies the stable fingerprint so it can be pasted into suppression tooling or bug reports. */
  const copyFingerprint = async () => {
    if (!finding.fingerprint) return;
    if (!(await copyToClipboard(finding.fingerprint))) return;
    setFingerprintCopied(true);
    window.clearTimeout(fingerprintTimer.current);
    fingerprintTimer.current = window.setTimeout(() => setFingerprintCopied(false), 2000);
  };
  const data: SourcePreview | undefined = preview.data;
  return (
    <dialog ref={dialogRef} aria-labelledby="source-preview-title" className="modal-dialog code-preview-dialog"><div className="confirmation-dialog"><header><div><h2 id="source-preview-title">Source preview</h2><p className="code-preview-location"><code>{findingLocation(finding)}</code></p></div><button ref={closeRef} type="button" className="icon-button" onClick={onClose} aria-label="Close preview">×</button></header>{preview.loading ? <Loading inline /> : preview.error ? <ErrorPanel error={preview.error} retry={preview.reload} /> : data ? <><p>{data.note ?? 'Current source near this finding.'}</p><pre className="code-preview">{data.lines.map((line) => <code key={line.number} className={line.number >= (data.highlight_start_line ?? 0) && line.number <= (data.highlight_end_line ?? 0) ? 'highlight' : ''}><span aria-hidden="true">{line.number}</span>{line.text || ' '}</code>)}</pre></> : null}<footer>{finding.fingerprint && <button type="button" className={`button secondary copy-fingerprint${fingerprintCopied ? ' copied' : ''}`} onClick={() => void copyFingerprint()} title="The stable hash used for suppressions and baselines">{fingerprintCopied ? 'Copied' : 'Copy fingerprint'}</button>}<button type="button" className={`button secondary copy-location${copied ? ' copied' : ''}`} onClick={() => void copyLocation()}>{copied ? 'Copied' : 'Copy location'}</button><button type="button" className="button secondary" onClick={onClose}>Close</button></footer></div></dialog>);
}
