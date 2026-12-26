-- Older clients only recorded a fingerprint. Their existing leases still
-- expire normally. New leases also reserve the file across profiles.
ALTER TABLE agent_claims ADD COLUMN relative_path TEXT;
CREATE UNIQUE INDEX idx_agent_claim_file ON agent_claims(workspace_id, relative_path);
