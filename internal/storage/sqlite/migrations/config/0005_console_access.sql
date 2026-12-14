BEGIN IMMEDIATE;
-- Independent of site releases, restores, and site IP policies.
CREATE TABLE console_access (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
    entries TEXT NOT NULL CHECK(json_valid(entries) AND json_type(entries)='array'),
    revision INTEGER NOT NULL CHECK(revision>=0),
    CHECK(enabled=0 OR json_array_length(entries)>0)
) STRICT;
INSERT INTO console_access VALUES(1,0,'[]',0);
PRAGMA user_version=5;
COMMIT;
