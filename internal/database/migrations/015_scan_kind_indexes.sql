-- Scan views filter on kind='full', but kind sits after the large
-- snapshot_json column, so without an index every filtered row walks its
-- overflow chain. The global index serves RecentScans and the summary counts
-- in started_at order; the workspace index keeps per-workspace history on a
-- covering index instead of letting the planner pick the global one.
CREATE INDEX IF NOT EXISTS idx_scans_kind_started ON scans(kind, started_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS idx_scans_workspace_kind_started ON scans(workspace_id, kind, started_at DESC, id DESC);
