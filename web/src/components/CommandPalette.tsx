import { Search, X } from 'lucide-react';
import { Fragment, useEffect, useMemo, useRef, useState } from 'react';
import { useDialogA11y } from '../hooks/useDialogA11y';

export type Command = {
  id: string;
  label: string;
  keywords?: string;
  hint?: string;
  icon?: React.ReactNode;
  group?: string;
  run: () => void;
};

/** True when every character of query appears in haystack in order, gaps
 *  allowed: the fuzzy fallback that lets "sttngs" find "Settings". */
function isSubsequence(query: string, haystack: string): boolean {
  let at = 0;
  for (const char of query) {
    at = haystack.indexOf(char, at);
    if (at === -1) return false;
    at += 1;
  }
  return true;
}

/** Exact/substring matches first, subsequence (fuzzy) matches after; all
 *  case-insensitive and ranked within their tier by input order. */
export function filterCommands(commands: Command[], query: string): Command[] {
  const q = query.trim().toLowerCase();
  if (!q) return commands;
  const starts: Command[] = [];
  const includes: Command[] = [];
  const fuzzy: Command[] = [];
  for (const command of commands) {
    const haystack = `${command.label} ${command.keywords ?? ''}`.toLowerCase();
    if (command.label.toLowerCase().startsWith(q)) starts.push(command);
    else if (haystack.includes(q)) includes.push(command);
    else if (isSubsequence(q, haystack)) fuzzy.push(command);
  }
  return [...starts, ...includes, ...fuzzy];
}

export function CommandPalette({ open, onClose, commands }: { open: boolean; onClose: () => void; commands: Command[] }) {
  const [query, setQuery] = useState('');
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const { dialogRef } = useDialogA11y({ onClose, autoFocusRef: inputRef, open });
  const results = useMemo(() => filterCommands(commands, query), [commands, query]);
  useEffect(() => { if (open) { setQuery(''); setActiveIndex(0); } }, [open]);
  useEffect(() => { if (activeIndex >= results.length) setActiveIndex(Math.max(0, results.length - 1)); }, [results.length, activeIndex]);
  useEffect(() => {
    const options = listRef.current?.querySelectorAll<HTMLElement>('[role="option"]');
    const active = options?.[Math.min(activeIndex, Math.max(0, options.length - 1))];
    active?.scrollIntoView?.({ block: 'nearest' });
  }, [activeIndex, results]);
  if (!open) return null;
  const run = (command: Command) => {
    onClose(); command.run();
  };
  const onKeyDown = (event: React.KeyboardEvent) => {
    if (event.nativeEvent.isComposing || !results.length) return;
    if (event.key === 'ArrowDown') { event.preventDefault(); setActiveIndex((i) => Math.min(i + 1, results.length - 1)); }
    else if (event.key === 'ArrowUp') { event.preventDefault(); setActiveIndex((i) => Math.max(i - 1, 0)); }
    else if (event.key === 'Enter') { event.preventDefault(); if (results[activeIndex]) run(results[activeIndex]); }
  };
  return (
    <dialog ref={dialogRef} aria-label="Command palette" className="modal-dialog command-palette">
      <div className="palette-search">
        <Search size={18} aria-hidden="true" />
        <input ref={inputRef} value={query} onChange={(event) => { setQuery(event.target.value); setActiveIndex(0); }}
          onKeyDown={onKeyDown} placeholder="Find a command or project" role="combobox"
          aria-expanded="true" aria-controls="command-palette-list"
          aria-activedescendant={results[activeIndex] ? 'command-option-' + results[activeIndex].id : undefined}
          aria-label="Search commands" spellCheck={false} autoComplete="off" />
        <button type="button" aria-label="Close command palette" onClick={onClose}><X size={16} aria-hidden="true" /></button>
      </div>
      <div id="command-palette-list" ref={listRef} role="listbox" aria-label="Commands">
        {results.map((command, idx) => (
          <Fragment key={command.id}>
            {!query.trim() && command.group && command.group !== results[idx - 1]?.group &&
              <div className="palette-group-title" role="presentation">{command.group}</div>}
            <div id={'command-option-' + command.id} role="option" className="palette-option"
              data-active={idx === activeIndex} aria-selected={idx === activeIndex}
              onMouseMove={() => setActiveIndex(idx)} onMouseDown={(event) => event.preventDefault()} onClick={() => run(command)}>
              {command.icon && <span aria-hidden="true" className="palette-icon">{command.icon}</span>}
              <span className="palette-label" title={command.label}>{command.label}</span>
              {command.hint && <kbd>{command.hint}</kbd>}
            </div>
          </Fragment>
        ))}
        {!results.length && <p className="palette-empty" aria-live="polite">No matching command. Try another search.</p>}
      </div>
      <footer><span><kbd>↑</kbd><kbd>↓</kbd> Navigate</span><span><kbd>Enter</kbd> Select</span><span><kbd>Esc</kbd> Close</span></footer>
    </dialog>
  );
}
