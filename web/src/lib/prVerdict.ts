/** Badge label and tone per diff-scan verdict, shared by the PR inbox and the PR report. */
export const VERDICT_DISPLAY: Record<string, { label: string; variant: 'success' | 'warning' | 'danger' }> = {
  pass: { label: 'Pass', variant: 'success' },
  warn: { label: 'Warn', variant: 'warning' },
  block: { label: 'Block', variant: 'danger' },
  incomplete: { label: 'Incomplete', variant: 'warning' },
};
