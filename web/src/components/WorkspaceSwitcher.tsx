import { useT } from '../lib/i18n';
import { useState } from 'react';
import { Check, ChevronsUpDown, FolderPlus, Layers, LoaderCircle } from 'lucide-react';
import { api } from '../api';
import { useLoad } from '../hooks/useLoad';
import type { Route } from '../lib/router';
import type { Workspace } from '../types';
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from './ui/dropdown-menu';

type Props = {
  current?: Workspace;
  onSelect: (route: Route) => void;
  onAdd?: () => void;
  busy?: boolean;
};

function ProjectAvatar({ project }: { project?: Workspace }) {
  if (!project) return <span className="project-avatar" aria-hidden="true"><Layers size={17} /></span>;
  const name = project.name || project.root_path?.split(/[\\/]/).pop() || 'Project';
  const words = name.split(/[\s._-]+/).filter(Boolean);
  const initials = words.length > 1 ? Array.from(words[0])[0] + Array.from(words[words.length - 1])[0] : Array.from(name).slice(0, 2).join('');
  const tone = Array.from(name).reduce((hash, char) => (hash * 31 + char.charCodeAt(0)) >>> 0, 0) % 6;
  return <span className="project-avatar" aria-hidden="true" data-tone={tone}>{initials.toUpperCase()}</span>;
}

// Mount on demand so the full workspace list is fresh after adds, renames and removals.
function ProjectChoices({ current, onSelect }: Pick<Props, 'current' | 'onSelect'>) {
  const projects = useLoad(api.workspaces, []);
  if (projects.loading) return <p className="project-menu-note" role="status">Loading workspaces…</p>;
  if (projects.error) return <DropdownMenuItem onSelect={(event) => { event.preventDefault(); void projects.reload(); }}>Couldn’t load workspaces. Retry</DropdownMenuItem>;
  if (!projects.data?.length) return <p className="project-menu-note">Choose a folder to get started.</p>;
  return <div className="project-choices">
    {projects.data.map((project) => {
      const active = current?.id === project.id;
      return <DropdownMenuItem key={project.id} textValue={project.name || project.root_path || 'Untitled workspace'}
        className="project-choice" aria-current={active ? 'page' : undefined}
        title={project.root_path} onSelect={() => onSelect({ page: 'workspace', id: project.id })}>
        <ProjectAvatar project={project} />
        <span className="project-identity"><strong>{project.name || project.root_path || 'Untitled workspace'}</strong><small dir="auto">{project.root_path?.split(/[\\/]/).slice(-2).join(' / ')}</small></span>
        {active && <Check className="project-current" size={16} aria-label="Current workspace" />}
      </DropdownMenuItem>;
    })}
  </div>;
}

export function WorkspaceSwitcher({ current, onSelect, onAdd, busy }: Props) {
  const { t } = useT();
  const name = current ? current.name || current.root_path || 'Untitled workspace' : t('nav.open');
  const [open, setOpen] = useState(false);
  return <DropdownMenu open={open} onOpenChange={setOpen}>
    <DropdownMenuTrigger asChild>
      <button className="project-switch" type="button" aria-label={'Switch workspace or add a folder — ' + name}
        title={name} aria-busy={busy} disabled={busy}
        // Open after release so an asynchronously positioned menu cannot
        // receive the trigger's pointer-up as a project selection.
        onPointerDown={(event) => { if (event.button === 0) event.preventDefault(); }}
        onClick={() => setOpen(true)}>
        <ProjectAvatar project={current} />
        <span className="project-identity"><strong>{name}</strong>{(busy || !current) && <small>{busy ? 'Opening folder picker…' : 'Switch or add'}</small>}</span>
        {busy ? <LoaderCircle className="animate-spin" size={15} /> : <ChevronsUpDown size={15} aria-hidden="true" />}
      </button>
    </DropdownMenuTrigger>
    <DropdownMenuContent side="bottom" align="start" sideOffset={8} collisionPadding={10}
      className="project-menu" aria-label="Switch workspace">
      <p className="project-menu-note">Workspaces</p>
      <ProjectChoices current={current} onSelect={onSelect} />
      <DropdownMenuSeparator />
      <DropdownMenuItem className="project-choice project-add" onSelect={onAdd}>
        <FolderPlus size={17} aria-hidden="true" />{t('common.addWorkspace')}
      </DropdownMenuItem>
    </DropdownMenuContent>
  </DropdownMenu>;
}
