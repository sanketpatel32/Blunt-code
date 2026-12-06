-- Diff scans persist their PR/local provenance, verdict, summary, and per-finding
-- classification separately from the analyzer output itself. Values stay NULL
-- on full scans.
ALTER TABLE scans ADD COLUMN head_sha TEXT;
ALTER TABLE scans ADD COLUMN base_sha TEXT;
ALTER TABLE scans ADD COLUMN diff_source TEXT;
ALTER TABLE scans ADD COLUMN diff_verdict TEXT;
ALTER TABLE scans ADD COLUMN diff_summary_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE scans ADD COLUMN pr_meta_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE findings ADD COLUMN diff_class TEXT;
ALTER TABLE findings ADD COLUMN matched_base_fingerprint TEXT;
