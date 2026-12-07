-- A1 auto-poll, opt-in per workspace. Rows go with their workspace.
CREATE TABLE IF NOT EXISTS pr_watches (
  workspace_id TEXT PRIMARY KEY REFERENCES workspaces(id) ON DELETE CASCADE,
  enabled INTEGER NOT NULL CHECK(enabled IN (0, 1)),
  interval_minutes INTEGER NOT NULL CHECK(interval_minutes >= 5),
  updated_at TEXT NOT NULL
);
