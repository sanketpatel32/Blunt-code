import type { Route } from '../lib/router';
import { workspaceSections } from './workspaceSections';

export function WorkspaceContextSidebar({ id, current, onNavigate }: { id: string; current: Route; onNavigate: (route: Route) => void }) {
  const sections = workspaceSections(id);
  return <nav className="workspace-context" aria-label="Workspace sections">
    <p className="eyebrow">In this workspace</p>
    <ul>{sections.map((section) => {
      const active = isSameSection(current, section.route);
      return <li key={section.key}>
        <button type="button" className={`workspace-context-link${active ? ' active' : ''}`} aria-current={active ? 'page' : undefined} onClick={() => onNavigate(section.route)}><span aria-hidden="true" className="workspace-context-icon">{section.icon}</span><span className="workspace-context-label">{section.label}</span>{section.count !== undefined && <span className="workspace-context-hint">{section.count}</span>}</button>
      </li>;
    })}</ul>
  </nav>;
}

function isSameSection(a: Route, b: Route): boolean {
  return a.page === b.page && a.id === b.id && ['workspace', 'files', 'history', 'pulls', 'pentest'].includes(a.page);
}
