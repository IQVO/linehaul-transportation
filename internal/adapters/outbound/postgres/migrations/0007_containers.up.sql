-- ADR 0021: the Container aggregate and its manifest. active is true while the
-- container is OPEN or CLOSED: a package is in at most one such container.
CREATE TABLE containers (
    id              TEXT        PRIMARY KEY,
    node_id         TEXT        NOT NULL,
    kind            TEXT        NOT NULL CHECK (kind IN ('BAG', 'CAGE', 'PALLET')),
    station_node_id TEXT        NOT NULL,
    state           TEXT        NOT NULL CHECK (state IN ('OPEN', 'CLOSED')),
    closed_at       TIMESTAMPTZ,
    version         BIGINT      NOT NULL CHECK (version >= 1)
);

CREATE TABLE container_packages (
    container_id    TEXT    NOT NULL REFERENCES containers (id) ON DELETE CASCADE,
    position        INTEGER NOT NULL,
    tracking_number TEXT    NOT NULL,
    active          BOOLEAN NOT NULL,
    PRIMARY KEY (container_id, position)
);

CREATE UNIQUE INDEX container_packages_active_tracking_key ON container_packages (tracking_number) WHERE active;
