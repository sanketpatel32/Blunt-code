import { useEffect, useState } from 'react';
import type { Workspace } from '../types';
import { api } from '../api';
import type { Route } from '../lib/router';
import { useLoad } from './useLoad';

/** Resolve scan IDs to their workspace before constructing workspace links. */
export function useWorkspaceContext(route: Route) {
  const scoped = ['workspace', 'files', 'history', 'pulls', 'pentest', 'scan'].includes(route.page) && !!route.id;
  const scan = route.page === 'scan';
  // Remember only the project ID on utility pages. A reload should restore
  // the same navigation without persisting project names or paths.
  const utility = ['tools', 'settings', 'about', 'cli', 'rules'].includes(route.page);
  const [lastProject, setLastProject] = useState<Workspace>();
  const remembered = utility ? window.history.state?.projectId : undefined;
  const id = scoped ? route.id : !lastProject && typeof remembered === 'string' ? remembered : undefined;
  const state = useLoad(async (signal) => {
    if (!id) return undefined;
    const workspaceId = scan ? (await api.scan(id, { signal }))?.workspace_id : id;
    return workspaceId ? api.workspace(workspaceId, { signal }) : undefined;
  }, [id, scan]);
  const { data } = state;
  useEffect(() => {
    if (data?.id) setLastProject(data);
  }, [data]);
  useEffect(() => {
    const removed = (event: Event) => {
      const id = (event as CustomEvent<string>).detail;
      if (window.history.state?.projectId === id) {
        window.history.replaceState({ ...window.history.state, projectId: undefined }, '');
      }
      setLastProject((previous) => previous?.id === id ? undefined : previous);
    };
    window.addEventListener('blunt:workspace-removed', removed);
    return () => window.removeEventListener('blunt:workspace-removed', removed);
  }, []);
  useEffect(() => {
    if (utility && lastProject && lastProject.id !== remembered) {
      window.history.replaceState({ ...window.history.state, projectId: lastProject.id }, '');
    }
  }, [utility, remembered, lastProject, route.page]);
  // Global pages keep the project shortcuts without acquiring a project breadcrumb or filter.
  const railWorkspace = scoped
    ? data ?? (lastProject?.id === route.id ? lastProject : undefined)
    : data ?? lastProject;
  return { ...state, railWorkspace };
}

export type WorkspaceState = ReturnType<typeof useWorkspaceContext>;
