import { useRef, useState } from 'react';
import { Check, Download, Search } from 'lucide-react';
import { api } from '../api';
import { ConfirmationDialog } from '../components/dialogs';
import { Empty, ErrorPanel, Loading } from '../components/ui';
import { useLoad } from '../hooks/useLoad';
import { languageColor, languageNames } from '../lib/format';
import type { Notice } from '../lib/notice';
import type { AnalyzerStatus } from '../types';

function languageSupport(rows: AnalyzerStatus[]) {
  const groups = new Map<string, AnalyzerStatus[]>();
  for (const row of rows) {
    // Repository-wide checks are independent of the chosen language.
    if (row.category === 'secrets' && row.managed_tool) continue;
    if (!row.registered || (!row.ready && !row.managed_tool)) continue;
    for (const language of row.languages ?? []) {
      const key = language.toLowerCase();
      if (!key) continue;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key)!.push(row);
    }
  }
  return Array.from(groups, ([key, entries]) => {
    const missing = new Set<string>();
    for (const entry of entries) {
      if (!entry.ready && entry.managed_tool) missing.add(entry.managed_tool);
    }
    const name = languageNames[key] ?? key[0]?.toUpperCase() + key.slice(1);
    return {key, name, missing: [...missing], builtIn: entries.every(entry => !entry.managed_tool)};
  }).sort((a,b) => a.name.localeCompare(b.name));
}


export function ToolsPage({notify}: {notify: (n:Notice) => void}) {
  const inventory = useLoad(api.analyzers, []);
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState('All');
  const [selected, setSelected] = useState<string[]>([]);
  const [pending, setPending] = useState(false);
  const [busy, setBusy] = useState(false);
  const installing = useRef(false);
  const languages = languageSupport(inventory.data ?? []);
  const chosen = languages.filter(lang => selected.includes(lang.key) && lang.missing.length);
  const downloads = new Set(chosen.flatMap(lang => lang.missing));
  const needle = query.trim().toLowerCase();
  const visible = languages.filter(({key,name,missing}) =>
    (key.includes(needle) || name.toLowerCase().includes(needle)) &&
    (filter === 'All' || (filter === 'Ready' ? !missing.length : missing.length > 0)));

  async function install() {
    if (!pending || installing.current) return;
    installing.current = true;
    setBusy(true);
    setPending(false);
    try {
      // Install shared dependencies once, then refresh every affected language.
      for (const id of downloads) await api.toolAction(id, 'install');
      setSelected([]);
      notify({kind:'success', text: 'Language support installed.'});
    } catch {
      notify({kind:'error', text: 'Installation did not finish. Retry the remaining languages.'});
    } finally {
      await inventory.reload();
      installing.current = false;
      setBusy(false);
    }
  }

  return <div className="page language-tools">
    <div className="language-heading">
      <h1>Language tools</h1>
      <button className="button primary" disabled={!chosen.length || busy || !!inventory.error} onClick={() => setPending(true)}>
        <Download size={15}/>{busy ? 'Installing…' : chosen.length ? 'Install (' + chosen.length + ')' : 'Install'}
      </button>
    </div>
    <div className="language-controls">
      <label><Search size={16} aria-hidden="true"/>
        <input type="search" aria-label="Find a language" placeholder="Find a language" value={query} onChange={event => setQuery(event.target.value)}/>
      </label>
      <div className="segmented" role="group" aria-label="Installation status">
        {['All','Ready','Available'].map(option => <button type="button" key={option} aria-pressed={filter === option} onClick={() => setFilter(option)}>{option}</button>)}
      </div>
    </div>
    {!!chosen.length && <div className="install-selection">
      <span role="status">{chosen.length} selected · {downloads.size} {downloads.size === 1 ? 'download' : 'downloads'}</span>
      <button className="text-button" type="button" disabled={busy} onClick={() => setSelected([])}>Clear selection</button>
    </div>}
    {inventory.error ? <ErrorPanel error={inventory.error} retry={inventory.reload}/> :
      inventory.loading && !inventory.data ? <Loading/> :
      !languages.length ? <Empty title="Nothing to set up">No language support is available.</Empty> :
      !visible.length ? <Empty title="No matching languages" action={<button className="text-button" onClick={() => { setFilter('All'); setQuery(''); }}>Clear filters</button>}>Try a different language or status.</Empty> :
      <ul className="language-catalog" aria-label="Language coverage">
        {visible.map(lang => <li key={lang.key}>
          <label>
            {lang.missing.length > 0 && <input type="checkbox" disabled={busy} checked={selected.includes(lang.key)}
              onChange={event => setSelected(event.target.checked ? [...selected,lang.key] : selected.filter(key => key !== lang.key))}/>}
            <i aria-hidden="true" style={{borderColor:languageColor(lang.key)}}>{lang.name.length <= 3 ? lang.name : lang.name.slice(0,2)}</i>
            <span>{lang.name}</span>
            {!lang.missing.length && <small><Check size={15}/>{lang.builtIn ? 'Built in' : 'Ready'}</small>}
          </label>
        </li>)}
      </ul>}
    {pending && <ConfirmationDialog title="Install language support?"
      description={'Download optional checks for ' + chosen.map(lang => lang.name).join(', ') + '? Downloads can be large. Shared checks are installed once.'}
      confirmLabel="Install" tone="primary" busy={!!busy} onCancel={() => setPending(false)} onConfirm={() => void install()}/>}
  </div>;
}
