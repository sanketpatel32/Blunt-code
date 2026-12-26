-- One short-lived reservation across all local MCP processes. Claims survive
-- scan retention but never workspace deletion.
CREATE TABLE IF NOT EXISTS agent_claims (
  workspace_id TEXT NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
  fingerprint TEXT NOT NULL,
  owner TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  PRIMARY KEY(workspace_id, fingerprint)
);
