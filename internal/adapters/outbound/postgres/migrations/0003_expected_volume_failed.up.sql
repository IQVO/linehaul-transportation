-- ADR 0017 (policy RetryFailedBooking): a FAILED expected volume remembers the
-- departure it failed on, why and when, so a seat that appears later can
-- re-seat it (BookingMoved from the failed departure) in FIFO order.
ALTER TABLE expected_volumes
    ADD COLUMN failed_on     TEXT,
    ADD COLUMN failed_reason TEXT,
    ADD COLUMN failed_at     TIMESTAMPTZ;

-- Backfill of the rows that failed before this migration. failed_on is the
-- departure order-sourcing planned (departure_id): wrong for a row that was
-- moved before it failed, in which case order-sourcing ignores the from-mismatch
-- of the later BookingMoved silently (ADR 0017). The reason and the time were
-- never stored: they stay NULL and such rows are retried first.
UPDATE expected_volumes SET failed_on = departure_id WHERE state = 'FAILED';

-- The retry lists the FAILED rows of one node, oldest failure first (rows with
-- no failed_at first), so the index serves exactly that scan.
CREATE INDEX idx_expected_volumes_failed ON expected_volumes (node_id, failed_at NULLS FIRST, assignment_id) WHERE state = 'FAILED';
