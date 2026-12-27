-- ADR 0021: containers loaded whole onto a load. A container is loaded once.
CREATE TABLE load_containers (
    load_id      TEXT    NOT NULL REFERENCES loads (id) ON DELETE CASCADE,
    position     INTEGER NOT NULL,
    container_id TEXT    NOT NULL REFERENCES containers (id),
    PRIMARY KEY (load_id, position),
    CONSTRAINT load_containers_container_key UNIQUE (container_id)
);

ALTER TABLE containers
    DROP CONSTRAINT containers_state_check,
    ADD CONSTRAINT containers_state_check CHECK (state IN ('OPEN', 'CLOSED', 'LOADED'));
