BEGIN IMMEDIATE;
-- The trusted local operator is independent of site revisions and exports.
CREATE TABLE console_credential (
    singleton INTEGER PRIMARY KEY CHECK(singleton = 1),
    scheme TEXT NOT NULL CHECK(scheme='argon2id-v1'),
    salt BLOB NOT NULL CHECK(length(salt)=16),
    verifier BLOB NOT NULL CHECK(length(verifier)=32),
    updated_ms INTEGER NOT NULL
) STRICT;
PRAGMA user_version=4;
COMMIT;
