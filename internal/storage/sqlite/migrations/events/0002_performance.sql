BEGIN IMMEDIATE;
CREATE TABLE timings (
 request_id TEXT PRIMARY KEY REFERENCES decisions ON DELETE CASCADE,
 inspect_us INTEGER NOT NULL CHECK(inspect_us>=0),
 body_bytes INTEGER NOT NULL,
 findings_json TEXT NOT NULL CHECK(json_valid(findings_json))
) STRICT;
PRAGMA user_version=2;
COMMIT;
