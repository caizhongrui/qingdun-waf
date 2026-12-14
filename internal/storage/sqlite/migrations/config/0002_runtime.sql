BEGIN IMMEDIATE;
-- Preserve the complete UI declaration including custom rules, bindings and IP policy.
CREATE TABLE documents (
 rev INTEGER PRIMARY KEY REFERENCES revisions,
 label TEXT NOT NULL,
 reason TEXT NOT NULL,
 document TEXT NOT NULL CHECK(json_valid(document))
) STRICT;
CREATE TRIGGER documents_seal BEFORE INSERT ON documents WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER documents_no_update BEFORE UPDATE ON documents BEGIN SELECT RAISE(ABORT,'immutable documents'); END;
CREATE TRIGGER documents_no_delete BEFORE DELETE ON documents BEGIN SELECT RAISE(ABORT,'immutable documents'); END;
CREATE TABLE bans (
 id TEXT PRIMARY KEY,site_id TEXT NOT NULL,network TEXT NOT NULL,
 reason TEXT NOT NULL,automatic INTEGER NOT NULL,start_ms INTEGER NOT NULL,
 until_ms INTEGER NOT NULL,ended_ms INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX ban_expiry ON bans(until_ms);
PRAGMA user_version=2;
COMMIT;
