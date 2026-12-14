-- Nginx owns the upstream. Do not invent an origin or an application status.
-- Keep child foreign keys pointing at the original table name during rebuild.
PRAGMA foreign_keys = OFF;
PRAGMA legacy_alter_table = ON;
BEGIN IMMEDIATE;
CREATE TABLE new_sites (
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    listener_id TEXT NOT NULL,
    host TEXT NOT NULL COLLATE NOCASE,
    origin_id TEXT,
    cert_id TEXT REFERENCES certificates,
    CHECK(origin_id IS NOT NULL OR (listener_id='proxy' AND cert_id IS NULL)),
    PRIMARY KEY(rev,site_id),
    UNIQUE(rev,listener_id,host),
    FOREIGN KEY(rev,listener_id) REFERENCES listeners,
    FOREIGN KEY(rev,origin_id) REFERENCES origins
) STRICT;
INSERT INTO new_sites SELECT * FROM sites;
DROP TABLE sites;
ALTER TABLE new_sites RENAME TO sites;
CREATE TRIGGER sites_seal BEFORE INSERT ON sites
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER sites_no_update BEFORE UPDATE ON sites
BEGIN SELECT RAISE(ABORT,'immutable sites'); END;
CREATE TRIGGER sites_no_delete BEFORE DELETE ON sites
BEGIN SELECT RAISE(ABORT,'immutable sites'); END;

CREATE TEMP TABLE check_links (n INTEGER CHECK(n=0));
INSERT INTO check_links SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE check_links;
PRAGMA user_version = 7;
COMMIT;
PRAGMA legacy_alter_table = OFF;
PRAGMA foreign_keys = ON;
