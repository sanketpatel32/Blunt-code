import { useState } from 'react';
import { Bookmark, X } from 'lucide-react';
import type { FindingGroup, FindingPage } from '../types';
import { analyzerName } from '../lib/format';
import { priority } from './decisions';
import { priorities, clean, storageKey, presets, type Preset } from './filters';

type Props = {
  workspace: string;
  diff: boolean;
  params: URLSearchParams;
  facets?: FindingPage['facets'];
  selected?: FindingGroup;
  category?: string;
  apply: (params?: URLSearchParams) => void;
};

export function IssueFilters({ workspace, diff, params, facets, selected, category, apply }: Props) {
  const key = storageKey(workspace, diff);
  const [saved, setSaved] = useState(() => presets(key));
  const [name, setName] = useState('');
  const [notice, notify] = useState('');
  const picked = {
    analyzer: selected?.analyzer_id ?? params.get('analyzer') ?? '',
    category: (category && category !== '*' ? category : params.get('category')) ?? '',
  };
  function update(list: Preset[], message: string) {
    try {
      if (list.length) localStorage.setItem(key, JSON.stringify(list));
      else localStorage.removeItem(key);
      setSaved(list);
      setName('');
      notify(message);
    } catch {
      notify('Couldn’t update saved filters. Check local storage permissions.');
    }
  }
  function submit(form: HTMLFormElement, save: boolean) {
    const query = clean(new URLSearchParams(new FormData(form) as unknown as Record<string, string>), diff);
    if (!save) return apply(query);
    const label = name.trim();
    if (!label) return notify('Enter a filter name.');
    if (!query.size) return notify('Choose at least one filter.');
    if (saved.some((p) => p.name.toLowerCase() === label.toLowerCase()))
      return notify('Choose a different name.');
    if (saved.length >= 12) return notify('Remove a saved filter to make room for another.');
    update([...saved, { name: label, query: query.toString() }], 'Saved ' + label);
  }
  return (
    <>
      {!!saved.length && (
        <div className="saved-filters" role="group" aria-label="Saved filters">
          {saved.map((p) => (
            <div key={p.name}>
              <button onClick={() => apply(clean(new URLSearchParams(p.query), diff))}>
                <Bookmark />
                {p.name}
              </button>
              <button
                aria-label={'Remove filter ' + p.name}
                onClick={() =>
                  update(
                    saved.filter((item) => item !== p),
                    'Removed ' + p.name,
                  )
                }
              >
                <X />
              </button>
            </div>
          ))}
        </div>
      )}
      <form
        className="issue-filters"
        onSubmit={(e) => {
          e.preventDefault();
          submit(e.currentTarget, false);
        }}
      >
        <input
          type="search"
          aria-label="Search issues"
          name="q"
          placeholder="Search message, file or rule"
          defaultValue={params.get('q') ?? ''}
        />
        <div className="filter-grid">
          <label>
            Priority
            <select name="severity" defaultValue={selected?.severity ?? params.get('severity') ?? ''}>
              <option value="">All</option>
              {priorities.map((p) => (
                <option value={p} key={p}>
                  {priority(p)}
                </option>
              ))}
            </select>
          </label>
          {diff ? (
            <label>
              Change
              <select name="diff_class" defaultValue={params.get('diff_class') ?? ''}>
                <option value="">Introduced</option>
                <option value="related">Related</option>
                <option value="existing">Existing</option>
                <option value="fixed">Fixed</option>
                <option value="not_evaluated">Not evaluated</option>
              </select>
            </label>
          ) : (
            <label>
              Status
              <select name="status" defaultValue={params.get('status') || 'new,persistent'}>
                <option value="new,persistent">Active</option>
                <option value="new">New</option>
                <option value="persistent">Still present</option>
                <option value="suppressed">Dismissed</option>
              </select>
            </label>
          )}
          {(['analyzer', 'category'] as const).map((field) => (
            <label key={field}>
              {field === 'analyzer' ? 'Tool' : 'Category'}
              <select name={field} defaultValue={picked[field]}>
                <option value="">All</option>
                {[...new Set([...Object.keys(facets?.[field] ?? {}), picked[field]])]
                  .filter(Boolean)
                  .sort()
                  .map((v) => (
                    <option value={v} key={v}>
                      {field === 'analyzer' ? analyzerName(v) : priority(v.replaceAll('_', ' '))}
                    </option>
                  ))}
              </select>
            </label>
          ))}
          <label>
            File path contains
            <input name="path" placeholder="src/components/" defaultValue={params.get('path') ?? ''} />
          </label>
          <label>
            Rule ID
            <input
              name="rule"
              placeholder="Exact rule ID"
              defaultValue={selected?.rule_id ?? params.get('rule') ?? ''}
            />
          </label>
        </div>
        {((selected && !selected.rule_id) || params.has('missing_rule')) && (
          <label className="row">
            <input type="checkbox" name="missing_rule" value="true" defaultChecked />
            Only issues without a rule ID
          </label>
        )}
        <details className="save-filter">
          <summary>Save this filter</summary>
          <p className="muted">The name and filter values stay on this device for this project.</p>
          <div className="inline">
            <input
              aria-label="Filter name"
              placeholder="Filter name"
              maxLength={48}
              value={name}
              onKeyDown={(e) => {
                if (e.key !== 'Enter' || e.nativeEvent.isComposing) return;
                e.preventDefault();
                submit(e.currentTarget.form!, true);
              }}
              onChange={(e) => setName(e.target.value)}
            />
            <button type="button" className="small" onClick={(e) => submit(e.currentTarget.form!, true)}>
              Save
            </button>
          </div>
        </details>
        {notice && <p role="status">{notice}</p>}
        <div className="actions">
          <button type="button" className="text" onClick={() => apply()}>
            Clear
          </button>
          <button className="small check">Apply</button>
        </div>
      </form>
    </>
  );
}
