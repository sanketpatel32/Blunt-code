-- P7 summary comments. One row per pull request (pr_key is the PR scan diff
-- key). A row is written as 'pending' before the forge POST and becomes
-- 'posted' with the host's comment ID once the reply is read. No foreign key
-- to scans: pruning a scan must not forget which comment this install owns.
CREATE TABLE IF NOT EXISTS pr_comments (
  pr_key TEXT PRIMARY KEY,
  state TEXT NOT NULL CHECK(state IN ('pending', 'posted')),
  comment_id TEXT,
  scan_id TEXT,
  updated_at TEXT NOT NULL
);
