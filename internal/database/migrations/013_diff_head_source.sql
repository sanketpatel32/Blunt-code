-- Diff previews need the original head source kind after refs resolve: disk
-- for worktree, unavailable for index, and cat-file for pinned revisions.
ALTER TABLE scans ADD COLUMN head_source TEXT;
