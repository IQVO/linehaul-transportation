DROP INDEX IF EXISTS idx_expected_volumes_failed;
ALTER TABLE expected_volumes
    DROP COLUMN IF EXISTS failed_at,
    DROP COLUMN IF EXISTS failed_reason,
    DROP COLUMN IF EXISTS failed_on;
