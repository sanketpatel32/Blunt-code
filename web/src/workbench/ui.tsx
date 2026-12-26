import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { Button } from './Controls';
import { ArrowLeft, Check, ChevronRight, Copy, X, CircleCheck, FolderOpen } from 'lucide-react';
import { copyToClipboard } from '../lib/clipboard';

export type Panel =
  | 'navigation'
  | 'projects'
  | 'add'
  | 'rename'
  | 'remove'
  | 'history'
  | 'files'
  | 'check'
  | 'profiles'
  | 'tools'
  | 'settings'
  | 'privacy'
  | 'storage'
  | 'about'
  | 'cli'
  | 'ci'
  | 'export'
  | 'pulls'
  | 'security'
  | 'project'
  | 'patterns'
  | 'dismissed'
  | 'setup'
  | 'advanced'
  | 'fixed'
  | 'comparison';
export type Open = (p: Panel | null) => void;

export function Sheet({
  title,
  close,
  back,
  children,
  wide = false,
}: {
  title: string;
  close: () => void;
  back?: () => void;
  children: ReactNode;
  wide?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const node = ref.current!;
    node.showModal();
    return () => node.close();
  }, []);
  useLayoutEffect(() => {
    const node = ref.current!;
    node.scrollTop = 0;
    node.querySelector<HTMLElement>('[data-focus],h1')?.focus({ preventScroll: true });
  }, [title]);
  return (
    <dialog
      className={wide ? 'wide' : ''}
      aria-label={title}
      ref={ref}
      onCancel={close}
      onClick={(e) => {
        if (e.target !== ref.current) return;
        const r = e.currentTarget.getBoundingClientRect();
        if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom) close();
      }}
    >
      <header className="tray">
        {back ? (
          <Button variant="plain" className="icon" aria-label="Back" onClick={back}>
            <ArrowLeft />
          </Button>
        ) : (
          <span />
        )}
        <h1 tabIndex={-1}>{title}</h1>
        <Button variant="plain" className="icon prev" aria-label="Close" onClick={close}>
          <X />
        </Button>
      </header>
      <div className="sheet-content" key={title}>
        {children}
      </div>
    </dialog>
  );
}
export function Row({
  children,
  value,
  onClick,
  selected,
  disabled,
}: {
  children: ReactNode;
  value?: ReactNode;
  onClick?: () => void;
  selected?: boolean;
  disabled?: boolean;
}) {
  const text = (
    <>
      <span className="inline">{children}</span>
      <span className="muted">{value}</span>
    </>
  );
  return onClick ? (
    <button type="button" className="row" onClick={onClick} disabled={disabled} aria-pressed={selected}>
      {text}
      {selected === undefined ? <ChevronRight /> : selected ? <Check /> : null}
    </button>
  ) : (
    <div className="row">{text}</div>
  );
}
export function Toggle({
  children,
  value,
  change,
  disabled,
}: {
  children: ReactNode;
  value: boolean;
  change: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <label className="row">
      <span className="inline">{children}</span>
      <button
        type="button"
        role="switch"
        data-slot="switch"
        disabled={disabled}
        aria-checked={value}
        onClick={() => change(!value)}
      >
        <span data-slot="switch-thumb" />
      </button>
    </label>
  );
}
export function CopyText({ value, label = 'Copy' }: { value: string | (() => string); label?: string }) {
  const [note, set] = useState('');
  return (
    <button
      className="text"
      onClick={async () => set((await copyToClipboard(typeof value === 'string' ? value : value())) ? 'Copied' : 'Select and copy manually')}
    >
      <Copy />
      <span aria-live="polite">{note || label}</span>
    </button>
  );
}
export function Failure({ error, retry }: { error: string; retry?: () => void }) {
  return (
    <div className="failure" role="alert">
      <span>Couldn’t finish this step.</span>
      {retry && (
        <button className="text" onClick={retry}>
          Try again
        </button>
      )}
      <details>
        <summary>Details</summary>
        <p>{error}</p>
      </details>
    </div>
  );
}
export function Pending({ resource }: { resource: { error?: string; reload: () => void } }) {
  return resource.error ? (
    <Failure error={resource.error} retry={resource.reload} />
  ) : (
    <p role="status" className="muted">
      Loading…
    </p>
  );
}
export function Blank({ title, children, success }: { title: string; children?: ReactNode; success?: boolean }) {
  return (
    <section className="empty">
      <div className={'state-art' + (success ? ' success' : '')}>{success ? <CircleCheck /> : <FolderOpen />}</div>
      <h1>{title}</h1>
      {children}
    </section>
  );
}
