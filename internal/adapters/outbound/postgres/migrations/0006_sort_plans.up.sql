-- ADR 0021: the SortPlan aggregate, one row per sortation center and local
-- date. The entries (station, departure, sort position) are replaced whole.
CREATE TABLE sort_plans (
    node_id   TEXT   NOT NULL,
    plan_date TEXT   NOT NULL,
    revision  BIGINT NOT NULL CHECK (revision >= 1),
    entries   JSONB  NOT NULL,
    PRIMARY KEY (node_id, plan_date)
);
