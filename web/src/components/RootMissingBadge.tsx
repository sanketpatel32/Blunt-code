import { rootProblemLabel, rootProblemDescription, type RootFields } from '../lib/workspacePaths';

/** Warning pill shown beside a workspace name when its folder is gone; renders nothing for healthy workspaces. */
export function RootMissingBadge({ workspace, className = '' }: { workspace: RootFields; className?: string }) {
  if (!workspace.root_missing && workspace.root_problem !== 'probe_timeout') return null;
  return <span className={`root-missing-badge ${className}`.trim()} title={rootProblemDescription(workspace)}>{rootProblemLabel(workspace)}</span>;
}
