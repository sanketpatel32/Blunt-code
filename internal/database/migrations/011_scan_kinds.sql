-- Diff scans need their own retention and visibility rules without changing
-- the meaning of existing scan history: every row written before this migration
-- is a full workspace scan.
ALTER TABLE scans ADD COLUMN kind TEXT NOT NULL DEFAULT 'full' CHECK(kind IN ('full', 'diff', 'diff_base'));
ALTER TABLE scans ADD COLUMN base_scan_id TEXT;
ALTER TABLE scans ADD COLUMN diff_key TEXT;
UPDATE scans SET kind = 'full';
