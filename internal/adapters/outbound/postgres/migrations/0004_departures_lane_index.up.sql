-- ADR 0018 (LaneClosed cancels the lane's future departures): ListScheduledByLane
-- reads the SCHEDULED departures of one lane by departs_at, so the index serves
-- exactly that scan instead of a sequential read of every departure.
CREATE INDEX IF NOT EXISTS idx_departures_lane_state_departs ON departures (lane_id, state, departs_at);
