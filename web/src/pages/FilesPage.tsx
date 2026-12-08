import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent as ReactKeyboardEvent } from 'react';
import { FileCode, FileJson, FileText, FileBraces, Braces, Palette, Database, Container, Settings2, ScrollText, Code2, FileSpreadsheet, Search, Plus, X, RotateCcw, Save, FolderCog } from 'lucide-react';
import { api } from '../api';
import type { PathOverride, TreeNode } from '../types';
import type { Route } from '../lib/router';
import type { Notice } from '../lib/notice';
import { message } from '../lib/notice';
import { useLoad } from '../hooks/useLoad';
import { useDebouncedValue } from '../hooks/useDebouncedValue';
import { Empty, ErrorPanel } from '../components/ui';
import { MagnifierIcon } from '../components/icons';
import { SkeletonLines } from '../components/skeletons';
import { PageHeader, TitleName } from '../components/PageHeader';
import { Button } from '../components/ui/button';
import { PathCopy } from '../components/PathCopy';
import { languageColor } from '../lib/format';

interface RuleDraft { uid: number; rule_type: 'include' | 'exclude'; pattern: string; enabled?: boolean }

/** Session-wide identity for rule rows, so keys and edits survive reordering and duplicate patterns. */
let ruleUid = 0;
function nextRuleUid() { ruleUid += 1; return ruleUid; }

const LANG_LABELS: Record<string, string> = {
  python: 'Python', javascript: 'JavaScript', typescript: 'TypeScript', go: 'Go', java: 'Java', kotlin: 'Kotlin', csharp: 'C#', c: 'C', cpp: 'C++', ruby: 'Ruby', php: 'PHP', rust: 'Rust', swift: 'Swift', scala: 'Scala', dart: 'Dart', elixir: 'Elixir', 'objective-c': 'ObjC', vue: 'Vue', svelte: 'Svelte', html: 'HTML', css: 'CSS', scss: 'SCSS', less: 'Less', json: 'JSON', yaml: 'YAML', toml: 'TOML', xml: 'XML', sql: 'SQL', graphql: 'GraphQL', shell: 'Shell', powershell: 'PS', batch: 'Batch', markdown: 'MD', dockerfile: 'Dockerfile', env: 'Env', ini: 'INI', properties: 'Properties', terraform: 'Terraform', text: 'Text', certificate: 'Certificate',
};

/** Client-side mirror of the backend's extension→language table
 *  (internal/discovery/discovery.go): same canonical names, same extensions.
 *  The server now sends `language` on tree nodes; this fallback keeps the rail
 *  and filter honest for responses (or cached payloads) that predate it. */
const EXTENSION_LANGUAGES: Record<string, string> = {
  py: 'python', pyi: 'python',
  ts: 'typescript', tsx: 'typescript', mts: 'typescript', cts: 'typescript',
  js: 'javascript', jsx: 'javascript', mjs: 'javascript', cjs: 'javascript',
  go: 'go', java: 'java',
  kt: 'kotlin', kts: 'kotlin',
  cs: 'csharp',
  c: 'c', h: 'c',
  cpp: 'cpp', hpp: 'cpp', cc: 'cpp',
  rb: 'ruby', php: 'php', rs: 'rust', swift: 'swift', scala: 'scala',
  m: 'objective-c', mm: 'objective-c',
  vue: 'vue', svelte: 'svelte',
  tf: 'terraform', tfvars: 'terraform', hcl: 'terraform',
  css: 'css', scss: 'scss', less: 'less',
  html: 'html', htm: 'html',
  json: 'json', jsonc: 'json',
  yaml: 'yaml', yml: 'yaml',
  toml: 'toml', xml: 'xml', sql: 'sql', graphql: 'graphql',
  sh: 'shell', bash: 'shell', zsh: 'shell',
  ps1: 'powershell', bat: 'batch', cmd: 'batch',
  md: 'markdown', markdown: 'markdown', txt: 'text',
  ini: 'ini', cfg: 'ini', conf: 'ini', properties: 'properties',
  env: 'env',
  pem: 'certificate', key: 'certificate', pub: 'certificate',
};

/** Friendly words for the tree's excluded_reason enum (internal/discovery skip
 *  reasons): why the walk kept this path out of scans. Unmapped reasons fall
 *  back to plain-space humanization, like HistoryPage's SKIP_LABELS. */
const EXCLUDED_LABELS: Record<string, string> = {
  excluded_user: 'your rules',
  excluded_default: 'default rules',
  generated_content: 'generated file',
};

function excludedLabel(reason: string) { return EXCLUDED_LABELS[reason] ?? reason.replaceAll('_', ' '); }

/** Language of a tree node, mirroring discovery's rules: the API's `language`
 *  wins, then the extension, then the basename cases (Dockerfile, .env*,
 *  LICENSE files) whose "extension" is the whole name or absent. Lowercase. */
function resolveLanguage(node: TreeNode): string {
  if (node.language) return node.language.toLowerCase();
  const base = node.name.toLowerCase();
  const dot = base.lastIndexOf('.');
  const ext = dot > 0 ? base.slice(dot + 1) : '';
  if (ext && EXTENSION_LANGUAGES[ext]) return EXTENSION_LANGUAGES[ext];
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
  if (base === '.env' || base.startsWith('.env.')) return 'env';
  if (/^(?:license|licence|copying|notice)(?:[._-].*)?$/.test(base)) return 'text';
  return '';
}

/** Whether a directory could still hold the language: an unloaded branch counts
 *  as "maybe", so the filter only hides folders whose loaded contents disprove
 *  them — a deep link never lands on an empty tree. */
function subtreeMayHoldLanguage(node: TreeNode, lang: string, children: Record<string, TreeNode[]>): boolean {
  for (const child of children[node.path] ?? node.children ?? []) {
    if (child.type !== 'directory') { if (resolveLanguage(child) === lang) return true; continue; }
    if ((children[child.path] ?? child.children) === undefined) return true;
    if (subtreeMayHoldLanguage(child, lang, children)) return true;
  }
  return false;
}

/** Language-filter visibility for one row: files match by resolved language;
 *  directories stay up while unexplored and, once loaded, only if the language
 *  may live inside them. */
function languageVisible(node: TreeNode, lang: string, children: Record<string, TreeNode[]>): boolean {
  if (node.type !== 'directory') return resolveLanguage(node) === lang;
  return (children[node.path] ?? node.children) === undefined || subtreeMayHoldLanguage(node, lang, children);
}

/** The ?lang= param of a query string, for URL-owned filter state. */
function urlLang(search: string) { try { return new URLSearchParams(search).get('lang') ?? ''; } catch { return ''; } }

function languageIcon(lang?: string) {
  if (!lang) return null;
  const props = { size: 14, className: 'shrink-0 text-[var(--color-ink-faint)]', 'aria-hidden': true } as const;
  switch (lang) {
    case 'python': return <Code2 {...props} />;
    case 'javascript': case 'typescript': return <FileCode {...props} />;
    case 'go': case 'java': case 'kotlin': case 'csharp': case 'c': case 'cpp': case 'rust': case 'swift': case 'scala': case 'dart': case 'elixir': case 'objective-c': return <FileBraces {...props} />;
    case 'ruby': case 'php': return <FileCode {...props} />;
    case 'json': return <FileJson {...props} />;
    case 'yaml': case 'toml': case 'xml': return <FileSpreadsheet {...props} />;
    case 'html': return <Braces {...props} />;
    case 'css': case 'scss': return <Palette {...props} />;
    case 'sql': return <Database {...props} />;
    case 'dockerfile': return <Container {...props} />;
    case 'shell': case 'powershell': case 'batch': return <ScrollText {...props} />;
    case 'markdown': case 'text': return <FileText {...props} />;
    case 'env': return <Settings2 {...props} />;
    default: return <FileCode {...props} />;
  }
}

export function FilesPage({ id, go, notify }: { id: string; go?: (r: Route) => void; notify: (n: Notice) => void }) {
  const workspace = useLoad((signal) => api.workspace(id, { signal }), [id]);
  // The address bar owns the language filter (?lang=<lang>): the workspace
  // page's donut drills through with it. The search string is re-read every
  // render — the app re-renders this page on pushState navigation and popstate —
  // and mirrored into state by the effect, so Back/Forward move the filter too.
  const routeSearch = window.location.search;
  const [query, setQuery] = useState('');
  const [lang, setLang] = useState(() => urlLang(routeSearch));
  useEffect(() => { setLang(urlLang(routeSearch)); }, [routeSearch]);
  /** Chip clicks drive state and address bar together: replaceState rewrites
   *  just the lang param, so a cleared filter can't silently re-apply on reload
   *  and a chosen one survives it. */
  const setLangFilter = useCallback((next: string) => {
    setLang(next);
    try {
      const url = new URL(window.location.href);
      if (next) url.searchParams.set('lang', next); else url.searchParams.delete('lang');
      window.history.replaceState({}, '', url);
    } catch { /* the filter still applies; only the address bar misses the rewrite */ }
  }, []);
  /** Typing stays instant while the tree is only re-filtered once input settles; clearing applies immediately. */
  const debouncedQuery = useDebouncedValue(query, query ? 200 : 0);
  const debouncedLang = useDebouncedValue(lang, 0);
  const [nodes, setNodes] = useState<TreeNode[]>([]);
  const [treeError, setTreeError] = useState<string>();
  const [loadingTree, setLoadingTree] = useState(true);
  const [rules, setRules] = useState<{ rules: RuleDraft[] }>({ rules: [] });
  const [overrides, setOverrides] = useState<PathOverride[]>([]);
  /** True while the working copy (rules + overrides) differs from the saved one: gates Save and the "Unsaved changes" hint. */
  const [dirty, setDirty] = useState(false);
  const [treeKey, setTreeKey] = useState(0);
  /** Bumped by Collapse all; FileTree watches it and folds every open folder without dropping loaded children. */
  const [collapseSignal, setCollapseSignal] = useState(0);
  /** Languages actually present in the loaded tree (grows as folders expand); the filter rail only offers these. */
  const [loadedMeta, setLoadedMeta] = useState<{ paths: number; langs: Record<string, number> }>({ paths: 0, langs: {} });
  const searchRef = useRef<HTMLInputElement>(null);
  const loadTree = useCallback(async () => { setLoadingTree(true); try { setNodes(await api.tree(id)); setTreeError(undefined); } catch (e) { setTreeError(message(e)); } finally { setLoadingTree(false); } }, [id]);
  /** The workspace probe gates everything else: a bad id fails once here instead
   *  of fanning out into tree/rules/overrides 404s with stacked error surfaces.
   *  The ref pins this to one boot round per workspace id — an identity change
   *  in a callback prop must never re-run it and drop the FileTree's cache. */
  /** One fetch of the saved selection (rules + path overrides). Boot and Reset
   *  share it, so Reset restores the saved state instead of wiping the working
   *  copy to empty — Reset-then-Save can no longer erase a saved selection. */
  const loadSavedSelection = useCallback(async () => {
    const [savedRules, savedOverrides] = await Promise.all([api.rules(id), api.pathOverrides(id)]);
    setRules({ rules: (savedRules as { rules: Array<Omit<RuleDraft, 'uid'>> }).rules.map((rule) => ({ ...rule, uid: nextRuleUid() })) });
    setOverrides(savedOverrides);
    setDirty(false);
  }, [id]);
  /** Working-copy setters mark the selection dirty; only a successful save or a Reset back to the saved state clears it. */
  const setWorkingOverrides = useCallback((items: PathOverride[]) => { setOverrides(items); setDirty(true); }, []);
  const setWorkingRules = useCallback((items: RuleDraft[]) => { setRules({ rules: items }); setDirty(true); }, []);
  const bootedFor = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (workspace.loading || workspace.error || bootedFor.current === id) return;
    bootedFor.current = id;
    void loadTree();
    void loadSavedSelection().catch((e) => notify({ kind: 'error', text: message(e) }));
  }, [id, loadTree, loadSavedSelection, notify, workspace.loading, workspace.error]);
  /** Empty pattern rows are unfinished drafts, not rules — the server rightly rejects them, so they never leave the client. */
  const save = async () => { try { await api.saveRules(id, rules.rules.filter((rule) => rule.pattern.trim() !== '').map(({ uid: _uid, pattern, ...rule }) => ({ ...rule, pattern: pattern.trim() }))); await api.savePathOverrides(id, overrides); await loadTree(); setTreeKey((value) => value + 1); setDirty(false); notify({ kind: 'info', text: 'File selection saved for this workspace.' }); } catch (e) { notify({ kind: 'error', text: message(e) }); } };
  /** "/" jumps to the search box from anywhere on this page — unless the user is already typing in a field. */
  useEffect(() => {
    function jumpToSearch(event: KeyboardEvent) {
      if (event.key !== '/' || event.ctrlKey || event.metaKey || event.altKey) return;
      const active = document.activeElement;
      const tag = active?.tagName.toLowerCase();
      if (tag === 'input' || tag === 'textarea' || tag === 'select' || (active instanceof HTMLElement && active.isContentEditable)) return;
      event.preventDefault();
      searchRef.current?.focus();
    }
    window.addEventListener('keydown', jumpToSearch);
    return () => window.removeEventListener('keydown', jumpToSearch);
  }, []);
  const langEntries = useMemo(() => Object.entries(loadedMeta.langs).sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])), [loadedMeta]);
  const selectedCount = overrides.filter((o) => o.mode === 'include').length;
  const langDistinct = langEntries.length;
  /** Save/Reset need a workspace and a tree behind them; a failed load leaves nothing to save. */
  const selectionReady = !workspace.loading && !workspace.error && !loadingTree && !treeError;
  const invalidRuleCount = rules.rules.filter((rule) => ruleDraftError(rules.rules, rule)).length;

  return (
    <div className="page workspace-page">
      {/* No workspace sub-nav: the app rail lists this workspace's pages while
          you are inside it. */}
      <div className="workspace-page-body">
        <PageHeader
          title={workspace.data?.name ? <><TitleName>{workspace.data.name}</TitleName> — Files</> : 'Workspace files'}
          meta={workspace.data?.root_path ? <span className="workspace-root"><PathCopy path={workspace.data.root_path} /></span> : undefined}
          actions={
            <div className="files-toolbar flex items-center gap-2">
              {dirty && <span role="status" className="text-xs text-[var(--color-ink-faint)]">{invalidRuleCount ? `${invalidRuleCount} invalid ${invalidRuleCount === 1 ? "pattern" : "patterns"}` : "Unsaved changes"}</span>}
              <Button variant="ghost" size="sm" disabled={!selectionReady} onClick={() => { void loadSavedSelection().then(() => notify({ kind: 'info', text: 'Restored the saved selection.' })).catch((e) => notify({ kind: 'error', text: message(e) })); }} className="gap-1.5 text-xs">
                <RotateCcw size={14} aria-hidden />Reset
              </Button>
              <Button variant="default" size="sm" disabled={!selectionReady || !dirty || invalidRuleCount > 0} onClick={save} className="gap-1.5 text-xs">
                <Save size={14} aria-hidden />Save selection
              </Button>
            </div>
          }
        />
    {langEntries.length > 1 && <LanguageMixBar entries={langEntries} />}
    <section className="file-layout"><div className="tree-panel"><div className="tree-panel-head"><div><h2 className="tree-panel-title">Workspace files</h2></div>{/* No count badge in this head. It used to read "35 top-level" here, and "35 paths loaded" sat 340px below it — two different numbers (entries in the root listing vs paths currently expanded into the tree) that coincide on first load and then diverge the moment you open a folder. Seeing the same figure twice, in two different treatments, read as a rendering bug. The loaded count is the one that changes and therefore the one worth watching, so it is the only one that stayed. */}</div><div className="tree-panel-controls"><label className="search file-search"><span className="sr-only">Search paths</span><span className="file-search-wrap"><Search size={14} className="file-search-icon" aria-hidden /><input ref={searchRef} value={query} onChange={(event) => setQuery(event.target.value)} onKeyDown={(event) => { if (event.key === 'Escape') { setQuery(''); event.currentTarget.blur(); } }} placeholder="src or package.json" className="file-search-input" /><kbd className="kbd-hint">/</kbd></span></label><fieldset className="tree-toolbar chip-group chip-rail" aria-label="Filter by language">
          <button type="button" className="chip" aria-pressed={lang === ''} onClick={() => setLangFilter('')}>All languages</button>
          {langEntries.map(([l, count]) => {
            const label = LANG_LABELS[l] ?? l;
            return <button key={l} type="button" className="chip" aria-pressed={lang === l} onClick={() => setLangFilter(l)}>{label}<small className="chip-count">{count}</small></button>;
          })}
        {lang && <button type="button" className="text-button" onClick={() => setLangFilter('')}>Clear filter</button>}{!loadingTree && !treeError && <button type="button" className="button ghost tree-collapse-btn" onClick={() => setCollapseSignal((value) => value + 1)}>Collapse all</button>}</fieldset><div className="tree-scroll">{workspace.error ? <ErrorPanel error={workspace.error} retry={workspace.reload} actions={go && workspace.error.includes('NOT_FOUND') && <button type="button" className="button secondary" onClick={() => go({ page: 'workspaces' })}>Back to Workspaces</button>} /> : loadingTree ? <SkeletonLines lines={6} /> : treeError ? <ErrorPanel error={treeError} retry={loadTree} /> : <FileTree key={treeKey} nodes={nodes} query={debouncedQuery} lang={debouncedLang} workspaceId={id} overrides={overrides} onOverrides={setWorkingOverrides} collapseSignal={collapseSignal} onLoadedMeta={setLoadedMeta} hasScans={Boolean(workspace.data?.last_scan_at)} />}</div><div className="tree-summary-bar"><span className="tabular-nums" title="Saved include/exclude choices for this workspace">{selectedCount} saved path {selectedCount === 1 ? 'choice' : 'choices'}</span><span aria-hidden>·</span><span className="tabular-nums">{langDistinct} {langDistinct === 1 ? 'language' : 'languages'}</span></div></div></div><RuleEditor rules={rules.rules} setRules={setWorkingRules} /></section>
      </div>
    </div>
  );
}

/** Per-row slice of tree state. The top-level FileTree owns all of it so search can walk every loaded level. */
interface TreeState {
  overrides: PathOverride[];
  onOverrides: (items: PathOverride[]) => void;
  children: Record<string, TreeNode[]>;
  expanded: Set<string>;
  loading: Set<string>;
  failed: Set<string>;
  needle: string;
  langFilter: string;
  matches: Set<string>;
  ancestors: Set<string>;
  toggle: (node: TreeNode) => void;
  retry: (node: TreeNode) => void;
  activePath: string;
  activate: (path: string) => void;
  keyDown: (event: ReactKeyboardEvent, node: TreeNode, parentPath?: string) => void;
}

type TreeVisibility = Pick<TreeState, 'children' | 'expanded' | 'needle' | 'langFilter' | 'matches' | 'ancestors'>;

function isTreeNodeOpen(node: TreeNode, state: TreeVisibility): boolean {
  return node.type === 'directory' && (state.expanded.has(node.path) || (state.needle !== '' && state.ancestors.has(node.path)));
}

function visibleLevelNodes(nodes: TreeNode[], state: TreeVisibility): TreeNode[] {
  let out = nodes;
  if (state.needle) out = out.filter((node) => state.matches.has(node.path) || state.ancestors.has(node.path));
  if (state.langFilter) out = out.filter((node) => languageVisible(node, state.langFilter, state.children));
  return out;
}

interface VisibleTreeNode {
  node: TreeNode;
  parentPath?: string;
  depth: number;
  /** Index in depth-first visible order; this is also the vertical row slot. */
  index: number;
  parentIndex?: number;
  /** Zero-based position among the visible siblings at this level. */
  siblingIndex: number;
  siblingCount: number;
  /** Exclusive flattened index where this row's visible descendant span ends. */
  subtreeEnd: number;
}

/** Depth-first order exactly as rendered; arrow keys move through this list. */
function flattenVisibleTree(nodes: TreeNode[], state: TreeVisibility): VisibleTreeNode[] {
  const out: VisibleTreeNode[] = [];
  const walk = (level: TreeNode[], parentPath: string | undefined, depth: number, parentIndex?: number) => {
    const visible = visibleLevelNodes(level, state);
    visible.forEach((node, siblingIndex) => {
      const index = out.length;
      const row: VisibleTreeNode = { node, parentPath, depth, index, parentIndex, siblingIndex, siblingCount: visible.length, subtreeEnd: index + 1 };
      out.push(row);
      if (isTreeNodeOpen(node, state)) walk(state.children[node.path] ?? [], node.path, depth + 1, index);
      row.subtreeEnd = out.length;
    });
  };
  walk(nodes, undefined, 1);
  return out;
}

function treeItemId(path: string) {
  return `tree-item-${encodeURIComponent(path)}`;
}

const TREE_ROW_HEIGHT_PX = 32;
const TREE_OVERSCAN_ROWS = 8;

function focusTreeItem(path: string): boolean {
  const item = document.getElementById(treeItemId(path));
  if (!item) return false;
  item.focus();
  item.scrollIntoView?.({ block: 'nearest', inline: 'nearest' });
  return true;
}

/** Windowed slice of the flattened tree. The page itself is the scrollport:
 *  rows are absolutely positioned in reserved height, so the long-standing
 *  "no inner scrollbar" files layout stays intact while only the rows near
 *  the viewport (plus the focused row and its ancestors) enter the DOM. */
function useTreeWindow(rowCount: number, treeRef: { current: HTMLUListElement | null }) {
  const viewportRows = useCallback(() => Math.ceil((window.innerHeight || 768) / TREE_ROW_HEIGHT_PX) + TREE_OVERSCAN_ROWS, []);
  const [range, setRange] = useState(() => ({ start: 0, end: Math.min(rowCount, viewportRows()) }));
  useEffect(() => {
    let frame = 0;
    const update = () => {
      frame = 0;
      setRange((current) => {
        if (!rowCount) return current.start === 0 && current.end === 0 ? current : { start: 0, end: 0 };
        const totalHeight = rowCount * TREE_ROW_HEIGHT_PX;
        const rect = treeRef.current?.getBoundingClientRect();
        const treeTop = (rect?.top ?? 0) + window.scrollY;
        const viewTop = window.scrollY;
        const viewBottom = viewTop + (window.innerHeight || 768);
        const visibleFrom = Math.max(viewTop, treeTop);
        const visibleTo = Math.min(viewBottom, treeTop + totalHeight);
        let start: number;
        let end: number;
        if (visibleFrom < visibleTo) {
          start = Math.floor((visibleFrom - treeTop) / TREE_ROW_HEIGHT_PX) - TREE_OVERSCAN_ROWS;
          end = Math.ceil((visibleTo - treeTop) / TREE_ROW_HEIGHT_PX) + TREE_OVERSCAN_ROWS;
        } else if (viewBottom <= treeTop) {
          // The tree is below the fold: keep its first viewport ready for Tab.
          start = 0;
          end = viewportRows();
        } else {
          // The tree is above the viewport; keep its tail warm for the reverse scroll.
          end = rowCount;
          start = rowCount - viewportRows();
        }
        start = Math.max(0, Math.min(start, rowCount - 1));
        end = Math.max(start + 1, Math.min(end, rowCount));
        return current.start === start && current.end === end ? current : { start, end };
      });
    };
    const schedule = () => {
      if (!frame) frame = window.requestAnimationFrame(update);
    };
    update();
    window.addEventListener('scroll', schedule, { passive: true });
    window.addEventListener('resize', schedule);
    return () => {
      if (frame) window.cancelAnimationFrame(frame);
      window.removeEventListener('scroll', schedule);
      window.removeEventListener('resize', schedule);
    };
  }, [rowCount, treeRef, viewportRows]);
  return range;
}

function FileTree({ nodes, query, lang, workspaceId, overrides, onOverrides, collapseSignal = 0, onLoadedMeta, hasScans = false }: { nodes: TreeNode[]; query: string; lang?: string; workspaceId: string; overrides: PathOverride[]; onOverrides: (items: PathOverride[]) => void; collapseSignal?: number; onLoadedMeta?: (meta: { paths: number; langs: Record<string, number> }) => void; hasScans?: boolean }) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [children, setChildren] = useState<Record<string, TreeNode[]>>({});
  const [loading, setLoading] = useState<Set<string>>(new Set());
  const [failed, setFailed] = useState<Set<string>>(new Set());
  const [focusedPath, setFocusedPath] = useState('');
  const needle = query.trim().toLowerCase();
  const langFilter = (lang ?? '').trim().toLowerCase();
  // Collapse all folds every open folder on demand without unmounting (so
  // already-fetched children stay cached and re-expand instantly).
  useEffect(() => { if (collapseSignal > 0) setExpanded(new Set()); }, [collapseSignal]);
  const loadChildren = useCallback(async (path: string) => {
    setLoading((old) => new Set(old).add(path));
    setFailed((old) => { const next = new Set(old); next.delete(path); return next; });
    try {
      const loaded = await api.tree(workspaceId, path);
      setChildren((old) => ({ ...old, [path]: loaded }));
    } catch {
      setFailed((old) => new Set(old).add(path)); // Surfaced inline on the row with a retry instead of silently dropping the folder.
    } finally {
      setLoading((old) => { const next = new Set(old); next.delete(path); return next; });
    }
  }, [workspaceId]);
  function toggle(node: TreeNode) {
    if (node.type !== 'directory') return;
    setExpanded((old) => { const next = new Set(old); if (next.has(node.path)) next.delete(node.path); else next.add(node.path); return next; });
    if (!expanded.has(node.path) && children[node.path] === undefined) void loadChildren(node.path);
  }
  const retry = useCallback((node: TreeNode) => { setExpanded((old) => new Set(old).add(node.path)); void loadChildren(node.path); }, [loadChildren]);
  /** One recursive walk over every loaded node: `matches` hits the query, `ancestors` lead to a hit. */
  const { matches, ancestors } = useMemo(() => {
    const result = { matches: new Set<string>(), ancestors: new Set<string>() };
    if (!needle) return result;
    const walk = (level: TreeNode[]): boolean => {
      let hit = false;
      for (const node of level) {
        const descendant = walk(children[node.path] ?? []);
        if (node.path.toLowerCase().includes(needle)) { result.matches.add(node.path); hit = true; }
        if (descendant) { result.ancestors.add(node.path); hit = true; }
      }
      return hit;
    };
    walk(nodes);
    return result;
  }, [needle, nodes, children]);
  const anyVisible = useMemo(() => {
    if (needle) return nodes.some((node) => matches.has(node.path) || ancestors.has(node.path));
    if (langFilter) return nodes.some((node) => languageVisible(node, langFilter, children));
    return nodes.length > 0;
  }, [needle, nodes, matches, ancestors, langFilter, children]);
  const visibility = useMemo<TreeVisibility>(() => ({ children, expanded, needle, langFilter, matches, ancestors }), [children, expanded, needle, langFilter, matches, ancestors]);
  const visibleRows = useMemo(() => flattenVisibleTree(nodes, visibility), [nodes, visibility]);
  // Roving tabindex: exactly one rendered treeitem is a Tab stop. If the active
  // row disappears behind a filter/collapse, the first visible row takes over.
  const treeRef = useRef<HTMLUListElement | null>(null);
  const focusedIndex = visibleRows.findIndex((row) => row.node.path === focusedPath);
  const activeIndex = visibleRows.length ? (focusedIndex >= 0 ? focusedIndex : 0) : -1;
  const activePath = activeIndex >= 0 ? visibleRows[activeIndex]!.node.path : '';
  const pendingFocusPath = useRef('');
  const activate = useCallback((path: string) => {
    setFocusedPath(path);
    pendingFocusPath.current = focusTreeItem(path) ? '' : path;
  }, []);
  // Keyboard movement can target a row outside the current window. That row is
  // pinned into the next render below, then this layout effect completes the
  // focus/scroll handoff once it exists.
  useLayoutEffect(() => {
    if (pendingFocusPath.current && focusTreeItem(pendingFocusPath.current)) pendingFocusPath.current = '';
  });
  const windowRange = useTreeWindow(visibleRows.length, treeRef);
  const renderedRowIndexes = useMemo(() => {
    if (!visibleRows.length) return [];
    const start = Math.max(0, Math.min(windowRange.start, visibleRows.length - 1));
    const end = Math.max(start + 1, Math.min(windowRange.end, visibleRows.length));
    const base = new Set<number>();
    for (let index = start; index < end; index += 1) base.add(index);
    if (activeIndex >= 0) base.add(activeIndex);
    const rendered = new Set<number>();
    const addWithAncestors = (rowIndex: number) => {
      let current: number | undefined = rowIndex;
      while (current !== undefined && !rendered.has(current)) {
        rendered.add(current);
        current = visibleRows[current]?.parentIndex;
      }
    };
    for (const rowIndex of base) addWithAncestors(rowIndex);
    return [...rendered].sort((a, b) => a - b);
  }, [activeIndex, visibleRows, windowRange]);
  const renderRowsByParent = useMemo(() => {
    const map = new Map<number | undefined, number[]>();
    for (const rowIndex of renderedRowIndexes) {
      const siblings = map.get(visibleRows[rowIndex]?.parentIndex) ?? [];
      siblings.push(rowIndex);
      map.set(visibleRows[rowIndex]?.parentIndex, siblings);
    }
    return map;
  }, [renderedRowIndexes, visibleRows]);
  const keyDown = (event: ReactKeyboardEvent, node: TreeNode, parentPath?: string) => {
    const keys = ['ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft', 'Home', 'End', 'Enter', ' '];
    if (!keys.includes(event.key)) return;
    // Nested treeitems bubble through their ancestors; only the innermost row interprets the key.
    event.stopPropagation();
    if (event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return;
    const index = visibleRows.findIndex((row) => row.node.path === node.path);
    const open = isTreeNodeOpen(node, visibility);
    const moveTo = (path: string) => {
      event.preventDefault();
      activate(path);
    };
    switch (event.key) {
      case 'ArrowDown':
        if (index >= 0 && index < visibleRows.length - 1) moveTo(visibleRows[index + 1]!.node.path);
        return;
      case 'ArrowUp':
        if (index > 0) moveTo(visibleRows[index - 1]!.node.path);
        return;
      case 'Home':
        if (visibleRows[0]) moveTo(visibleRows[0].node.path);
        return;
      case 'End':
        if (visibleRows.length) moveTo(visibleRows[visibleRows.length - 1]!.node.path);
        return;
      case 'ArrowRight':
        if (node.type !== 'directory') return; // leave native scrolling alone at the boundary
        event.preventDefault();
        if (!open) toggle(node);
        else {
          const firstChild = visibleRows.find((row) => row.parentPath === node.path);
          if (firstChild) activate(firstChild.node.path);
        }
        return;
      case 'ArrowLeft':
        if (node.type === 'directory' && open) {
          event.preventDefault();
          toggle(node);
        } else if (parentPath) {
          event.preventDefault();
          activate(parentPath);
        }
        return;
      case 'Enter':
      case ' ':
        // Native child controls (the expander and checkbox) keep their own
        // activation. The row-level keys are for the roving treeitem itself.
        if (event.target !== event.currentTarget) return;
        event.preventDefault();
        if (event.key === 'Enter' && node.type === 'directory') toggle(node);
        else toggleNode(node, overrides, onOverrides);
        return;
    }
  };
  const state: TreeState = { overrides, onOverrides, children, expanded, loading, failed, needle, langFilter, matches, ancestors, activePath, toggle, retry, activate, keyDown };
  /** Loaded rows across every fetched folder; the honest size of what search covers. Also feeds the language rail. */
  const loaded = useMemo(() => {
    const langs: Record<string, number> = {};
    let count = 0;
    const walk = (level: TreeNode[]) => { for (const node of level) { count += 1; if (node.type === 'file') { const resolved = resolveLanguage(node); if (resolved) langs[resolved] = (langs[resolved] ?? 0) + 1; } walk(children[node.path] ?? []); } };
    walk(nodes);
    return { count, langs, key: `${count}:${Object.keys(langs).sort().map((l) => `${l}=${langs[l]}`).join(',')}` };
  }, [nodes, children]);
  const reportedKey = useRef('');
  useEffect(() => {
    if (!onLoadedMeta || reportedKey.current === loaded.key) return;
    reportedKey.current = loaded.key;
    onLoadedMeta({ paths: loaded.count, langs: loaded.langs });
  }, [loaded, onLoadedMeta]);
  /** A language filter can only prune what has loaded, so engaging it fans out
   *  one level: top-level folders expand and fetch, then visibility rules hide
   *  every branch the loaded contents prove empty. The attempted-ref guard keeps
   *  this from re-firing: loadChildren bumps the loading/failed set identities
   *  on every call, and those sets feed this effect's deps. */
  const fanoutAttempted = useRef<Set<string>>(new Set());
  useEffect(() => {
    if (!langFilter) return;
    const pending = nodes.filter((node) => node.type === 'directory' && children[node.path] === undefined && !failed.has(node.path) && !fanoutAttempted.current.has(node.path));
    if (!pending.length) return;
    for (const node of pending) fanoutAttempted.current.add(node.path);
    setExpanded((old) => { const next = new Set(old); for (const node of pending) next.add(node.path); return next; });
    for (const node of pending) void loadChildren(node.path);
  }, [langFilter, nodes, children, failed, loadChildren]);
  /** Bulk-action targets: whole top-level subtrees when unfiltered (prefix overrides cover unloaded children too),
   *  exactly the query hits while searching, and the loaded files of one language under a language filter. */
  const bulkTargets = useMemo(() => {
    if (needle) return [...matches].sort();
    if (langFilter) {
      const out: string[] = [];
      const walk = (level: TreeNode[]) => { for (const node of level) { if (node.type === 'file' && resolveLanguage(node) === langFilter) out.push(node.path); walk(children[node.path] ?? []); } };
      walk(nodes);
      return out.sort();
    }
    return nodes.map((node) => node.path);
  }, [needle, matches, langFilter, nodes, children]);
  const bulkSelected = useMemo(() => bulkTargets.filter((path) => pathEffective(path, overrides, true)).length, [bulkTargets, overrides]);
  return <>
    <BulkBar targets={bulkTargets} selected={bulkSelected} overrides={overrides} onOverrides={onOverrides} filtered={needle !== '' || langFilter !== ''} />
    <p className="tree-loaded-count">{loaded.count} {loaded.count === 1 ? 'path' : 'paths'} loaded{langFilter ? ` · filtered by ${LANG_LABELS[langFilter] ?? langFilter}` : ''}</p>
    {needle && <div className="tree-search-meta" aria-live="polite"><p><strong>{matches.size}</strong> {matches.size === 1 ? 'matching path' : 'matching paths'}</p><p>Searching loaded folders; expand more to include their contents</p></div>}
    {/* Empty-state copy must match why it's empty: "no matching paths" only
        applies when a search or language filter is actually on — otherwise it
        tells the user to undo something they never did. */}
    {anyVisible ? <TreeLevel rows={visibleRows} childrenByParent={renderRowsByParent} state={state} root listRef={treeRef} totalHeight={visibleRows.length * TREE_ROW_HEIGHT_PX} /> : (needle || langFilter) ? <Empty title="No matching paths" icon={<MagnifierIcon />}>Try a shorter search or clear the language filter.</Empty> : <Empty title="No files discovered yet" icon={<MagnifierIcon />}>{hasScans ? 'The last scan selected no files — check the workspace path and exclusion rules.' : 'Run a scan to populate the file tree.'}</Empty>}
  </>;
}

function TreeLevel({ rows, childrenByParent, state, root = false, parentIndex, listRef, totalHeight = 0 }: { rows: VisibleTreeNode[]; childrenByParent: Map<number | undefined, number[]>; state: TreeState; root?: boolean; parentIndex?: number; listRef?: { current: HTMLUListElement | null }; totalHeight?: number }) {
  const rowIndexes = childrenByParent.get(parentIndex) ?? [];
  return <ul ref={root ? listRef : undefined} style={{ height: totalHeight }} className={root ? 'file-tree' : 'tree-children'} role={root ? 'tree' : 'group'} aria-label={root ? 'Workspace file tree' : undefined}>{rowIndexes.map((rowIndex) => {
    const row = rows[rowIndex]!;
    const node = row.node;
    const open = isTreeNodeOpen(node, state);
    const nodeLang = node.type === 'file' ? resolveLanguage(node) : '';
    const included = nodeIncluded(node, state.overrides);
    const partial = isPartial(node, state);
    const childIndexes = childrenByParent.get(row.index) ?? [];
    return <li
      key={node.path}
      id={treeItemId(node.path)}
      className={row.siblingIndex === row.siblingCount - 1 ? 'tree-item tree-item-last' : 'tree-item'}
      style={{ top: (row.index - (row.parentIndex ?? 0)) * TREE_ROW_HEIGHT_PX }}
      role="treeitem"
      aria-label={node.name}
      aria-checked={partial ? 'mixed' : included}
      aria-expanded={node.type === 'directory' ? open : undefined}
      aria-level={row.depth}
      aria-posinset={row.siblingIndex + 1}
      aria-setsize={row.siblingCount}
      tabIndex={state.activePath === node.path ? 0 : -1}
      onClick={(event) => { event.stopPropagation(); state.activate(node.path); }}
      onKeyDown={(event) => state.keyDown(event, node, row.parentPath)}
    ><div className="tree-row"><button type="button" tabIndex={-1} className="tree-toggle" aria-label={open ? `Collapse ${node.name}` : `Expand ${node.name}`} aria-expanded={node.type === 'directory' ? open : undefined} disabled={node.type !== 'directory'} onClick={() => state.toggle(node)}>{state.loading.has(node.path) ? <span className="spinner" aria-hidden="true" /> : node.type === 'directory' ? (open ? '−' : '+') : '·'}</button><input type="checkbox" tabIndex={-1} checked={included} ref={(input) => { if (input) input.indeterminate = partial; }} onChange={() => toggleNode(node, state.overrides, state.onOverrides)} aria-label={`Include ${node.path}`} /><span className="flex items-center gap-1.5 min-w-0"><span aria-hidden="true">{nodeLang ? languageIcon(nodeLang) : null}</span><span className="tree-name" title={node.name}><span className="tree-name-text"><HighlightedName name={node.name} needle={state.needle} /></span>{nodeLang && <small className="tree-lang-badge">{LANG_LABELS[nodeLang] ?? nodeLang}</small>}</span>{state.needle && !node.name.toLowerCase().includes(state.needle) && <PathMatchHint path={node.path} needle={state.needle} />}</span>{node.excluded_reason && <small className="tree-excluded">Excluded: {excludedLabel(node.excluded_reason)}</small>}{state.failed.has(node.path) && <span className="tree-load-error">Could not load<button type="button" tabIndex={-1} className="text-button" onClick={() => state.retry(node)}>Retry</button></span>}</div>{childIndexes.length > 0 && <TreeLevel rows={rows} childrenByParent={childrenByParent} state={state} parentIndex={row.index} totalHeight={(row.subtreeEnd - row.index - 1) * TREE_ROW_HEIGHT_PX} />}</li>;
  })}</ul>;
}

/** Tri-state for a directory: mixed effective states across the loaded subtree read as partial.
 *  An explicit override on the node itself is a decision, never partial; unloaded depths keep the server flag. */
function isPartial(node: TreeNode, state: TreeState): boolean {
  if (node.type !== 'directory') return false;
  if (state.overrides.some((item) => node.path === item.relative_path)) return false;
  const kids = state.children[node.path] ?? node.children ?? [];
  if (kids.length) {
    const seen = new Set<boolean>();
    const walk = (current: TreeNode) => {
      seen.add(nodeIncluded(current, state.overrides));
      for (const child of state.children[current.path] ?? current.children ?? []) walk(child);
    };
    walk(node);
    if (seen.size > 1) return true;
    return Boolean(node.partial); // uniform locally — unloaded depths still report through the server flag
  }
  return Boolean(node.partial);
}

function HighlightedName({ name, needle }: { name: string; needle: string }) {
  if (!needle) return <>{name}</>;
  const index = name.toLowerCase().indexOf(needle);
  if (index < 0) return <>{name}</>;
  return <>{name.slice(0, index)}<mark className="tree-hit">{name.slice(index, index + needle.length)}</mark>{name.slice(index + needle.length)}</>;
}

/** Search matches the whole path while names highlight alone; when the hit lives
 *  outside the name, echo the path tail around it (capped window, full path on
 *  hover) so the reason for the match is visible on the row itself. */
function PathMatchHint({ path, needle }: { path: string; needle: string }) {
  const index = path.toLowerCase().indexOf(needle);
  if (index < 0) return null;
  const end = index + needle.length;
  const start = Math.max(0, index - 12);
  const stop = Math.max(end, Math.min(path.length, start + 48));
  return (
    <small className="shrink-0 font-mono text-xs text-[var(--color-ink-faint)]" title={path}>
      {start > 0 ? '…' : ''}{path.slice(start, index)}<mark className="tree-hit">{path.slice(index, end)}</mark>{path.slice(end, stop)}{stop < path.length ? '…' : ''}
    </small>
  );
}

function nodeIncluded(node: TreeNode, overrides: PathOverride[]) { return pathEffective(node.path, overrides, node.included ?? !node.excluded_reason); }

/** Effective state of any path: longest matching override wins, otherwise the server/default fallback. */
function pathEffective(path: string, overrides: PathOverride[], fallback: boolean) {
  const matching = overrides.filter((item) => path === item.relative_path || path.startsWith(`${item.relative_path}/`)).sort((a, b) => b.relative_path.length - a.relative_path.length)[0];
  return matching ? matching.mode === 'include' : fallback;
}

/** Drop exact duplicates (last wins) and entries a same-mode ancestor already covers — keeps the override list shippable. */
function pruneOverrides(items: PathOverride[]): PathOverride[] {
  const byPath = new Map<string, PathOverride>();
  for (const item of items) byPath.set(item.relative_path, item);
  return [...byPath.values()].filter((item) => {
    const parts = item.relative_path.split('/');
    for (let i = parts.length - 1; i >= 1; i -= 1) {
      if (byPath.get(parts.slice(0, i).join('/'))?.mode === item.mode) return false;
    }
    return true;
  });
}

function toggleNode(node: TreeNode, overrides: PathOverride[], onOverrides: (items: PathOverride[]) => void) { const next = !nodeIncluded(node, overrides); onOverrides(pruneOverrides([...overrides.filter((item) => item.relative_path !== node.path), { relative_path: node.path, mode: next ? 'include' : 'exclude' }])); }

/** Mass select/unselect for the currently shown paths: one click instead of one checkbox per row. */
function BulkBar({ targets, selected, overrides, onOverrides, filtered }: { targets: string[]; selected: number; overrides: PathOverride[]; onOverrides: (items: PathOverride[]) => void; filtered: boolean }) {
  if (!targets.length) return null;
  const allSelected = selected === targets.length;
  const apply = (mode: 'include' | 'exclude') => {
    const kept = overrides.filter((item) => !targets.includes(item.relative_path));
    onOverrides(pruneOverrides([...kept, ...targets.map((relative_path) => ({ relative_path, mode } as PathOverride))]));
  };
  const invert = () => {
    const kept = overrides.filter((item) => !targets.includes(item.relative_path));
    onOverrides(pruneOverrides([...kept, ...targets.map((relative_path) => ({ relative_path, mode: pathEffective(relative_path, overrides, true) ? 'exclude' : 'include' } as PathOverride))]));
  };
  return <div className="tree-bulkbar" role="toolbar" aria-label="Bulk selection">
    <span className="tree-bulkbar-count tabular-nums" aria-live="polite">{selected} of {targets.length} shown included{filtered ? '' : ' — folders cover their whole subtree'}</span>
    <span className="tree-bulkbar-actions">
      <button type="button" className="button secondary tree-bulkbar-btn" disabled={allSelected} onClick={() => apply('include')}>Select all</button>
      <button type="button" className="button secondary tree-bulkbar-btn" disabled={selected === 0} onClick={() => apply('exclude')}>Exclude all</button>
      <button type="button" className="button ghost tree-bulkbar-btn" onClick={invert}>Invert</button>
    </span>
  </div>;
}

/** Client-side validation for the subset the backend either rejects or treats
 *  as a silent non-match. The important silent case is an unterminated glob
 *  character class: filepath.Match returns an error, discovery ignores that
 *  error, and the rule simply never matches. */
function rulePatternError(pattern: string): string | undefined {
  const value = pattern.trim();
  if (!value) return 'Enter a path pattern or remove this row.';
  if (value.length > 512) return 'Patterns are limited to 512 characters.';
  if (/^[a-zA-Z]:/.test(value)) return 'Use a workspace-relative pattern, not a drive path.';
  if (value.split(/[/]+/).some((part) => part === '..')) return 'Patterns cannot contain directory traversal (..).';
  for (let i = 0; i < value.length; i += 1) {
    if (value[i].charCodeAt(0) === 92) { i += 1; continue; }
    if (value[i] !== '[') continue;
    let end = i + 1;
    if (value[end] === '^' || value[end] === '!') end += 1;
    if (value[end] === ']') end += 1;
    while (end < value.length && value[end] !== ']') {
      if (value[end].charCodeAt(0) === 92) end += 1;
      end += 1;
    }
    if (end >= value.length) return 'Close the character class with ] — otherwise this pattern never matches.';
    i = end;
  }
  return undefined;
}

function duplicateRuleError(rules: RuleDraft[], rule: RuleDraft): string | undefined {
  const pattern = rule.pattern.trim();
  if (!pattern) return undefined;
  return rules.some((other) => other.uid !== rule.uid && other.pattern.trim() === pattern) ? 'This pattern is already listed. Keep one include/exclude decision for it.' : undefined;
}

function ruleDraftError(rules: RuleDraft[], rule: RuleDraft): string | undefined {
  return rulePatternError(rule.pattern) ?? duplicateRuleError(rules, rule);
}

function RuleEditor({ rules, setRules }: { rules: RuleDraft[]; setRules: (next: RuleDraft[]) => void }) {
  function edit(uid: number, patch: Partial<RuleDraft>) { setRules(rules.map((rule) => rule.uid === uid ? { ...rule, ...patch } : rule)); }
  return <aside className="rule-editor"><header className="rule-editor-head"><div><h2>Include / exclude paths</h2></div></header><p className="muted rule-editor-desc">Path patterns apply to new files too. Include or exclude paths beyond the defaults.</p>{rules.length === 0 ? <div className="rule-empty-illustration"><FolderCog size={40} className="rule-empty-icon" aria-hidden /><p className="muted">No path patterns yet. Add one to include or exclude paths beyond the defaults.</p></div> : <div className="rule-list">{rules.map((rule) => <div className="rule" key={rule.uid}><div className="segmented" role="group" aria-label="Include or exclude"><button type="button" className={`segmented-btn${rule.rule_type === 'include' ? ' active' : ''}`} aria-pressed={rule.rule_type === 'include'} onClick={() => edit(rule.uid, { rule_type: 'include' })}>Include</button><button type="button" className={`segmented-btn${rule.rule_type === 'exclude' ? ' active' : ''}`} aria-pressed={rule.rule_type === 'exclude'} onClick={() => edit(rule.uid, { rule_type: 'exclude' })}>Exclude</button></div><input className="rule-pattern" value={rule.pattern} onChange={(event) => edit(rule.uid, { pattern: event.target.value })} placeholder="**/generated/**" aria-label="Path pattern" aria-invalid={Boolean(ruleDraftError(rules, rule))} aria-describedby={ruleDraftError(rules, rule) ? `rule-error-${rule.uid}` : undefined} />{ruleDraftError(rules, rule) && <p id={`rule-error-${rule.uid}`} className="rule-error" role="alert">{ruleDraftError(rules, rule)}</p>}<button type="button" className="icon-button rule-remove" onClick={() => setRules(rules.filter((item) => item.uid !== rule.uid))} aria-label="Remove path pattern"><X size={14} /></button></div>)}</div>}<button type="button" className="rule-add" onClick={() => setRules([...rules, { uid: nextRuleUid(), rule_type: 'exclude', pattern: '' }])}><Plus size={14} aria-hidden /> Add path pattern</button><p className="rule-help">Use glob patterns like <code>**/generated/**</code> or <code>src/legacy/**</code>. A pattern without a slash matches a file or folder name at any depth; a leading <code>/</code> anchors it at the workspace root. Include wins over exclude for the matched path.</p></aside>;
}

/** One stacked bar of the loaded files by language: the tree's composition at a
 *  glance on wide screens, with the same colours as the language chips. */
function LanguageMixBar({ entries }: { entries: [string, number][] }) {
  const total = entries.reduce((n, [, c]) => n + c, 0);
  if (!total) return null;
  const label = entries.map(([l, c]) => `${LANG_LABELS[l] ?? l} ${c}`).join(', ');
  return (
    <div className="files-langbar" role="img" aria-label={`Loaded files by language: ${label}`}>
      {entries.map(([l, c]) => <span key={l} style={{ flexGrow: c, background: languageColor(l) }} title={`${LANG_LABELS[l] ?? l}: ${c}`} />)}
    </div>
  );
}
