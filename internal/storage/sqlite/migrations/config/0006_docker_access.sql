BEGIN IMMEDIATE;
-- Service maintenance must survive site edits, rollbacks and restarts.
CREATE TABLE docker_access (
    service TEXT PRIMARY KEY CHECK(length(service) BETWEEN 1 AND 63),
    paused INTEGER NOT NULL CHECK(paused IN (0,1)),
    revision INTEGER NOT NULL CHECK(revision>0)
) STRICT;
PRAGMA user_version=6;
COMMIT;
