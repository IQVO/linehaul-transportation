-- ADR 0021: scans refused as misroutes. A row is written once. The columns of
-- the other scan path (container or load) are empty.
CREATE TABLE misroutes (
    id                            TEXT        PRIMARY KEY,
    tracking_number               TEXT        NOT NULL,
    node_id                       TEXT        NOT NULL,
    station_node_id               TEXT        NOT NULL,
    container_id                  TEXT        NOT NULL,
    container_station_node_id     TEXT        NOT NULL,
    load_id                       TEXT        NOT NULL,
    departure_id                  TEXT        NOT NULL,
    departure_destination_node_id TEXT        NOT NULL,
    planned_departure_id          TEXT        NOT NULL,
    detected_at                   TIMESTAMPTZ NOT NULL
);
