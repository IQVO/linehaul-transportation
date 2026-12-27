DROP TABLE IF EXISTS load_containers;

-- The previous schema has no LOADED state. The packages of a loaded container
-- stay on their load.
DELETE FROM containers WHERE state = 'LOADED';
ALTER TABLE containers
    DROP CONSTRAINT containers_state_check,
    ADD CONSTRAINT containers_state_check CHECK (state IN ('OPEN', 'CLOSED'));
