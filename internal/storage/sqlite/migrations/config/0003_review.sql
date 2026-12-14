BEGIN IMMEDIATE;
-- Preserve the selected finding even after event retention has expired.
CREATE TABLE review_targets (
 case_id TEXT PRIMARY KEY REFERENCES review_cases,
 rule_key TEXT NOT NULL,
 reason_code TEXT NOT NULL
) STRICT;
CREATE TRIGGER ban_audit AFTER INSERT ON bans
BEGIN
 INSERT INTO audit_log(actor,step,reason_code,summary,at_ms)
 VALUES(CASE WHEN NEW.automatic=1 THEN 'system' ELSE 'local' END,'accepted','ban', NEW.site_id||' · '||NEW.id,NEW.start_ms);
END;
CREATE TRIGGER unban_audit AFTER UPDATE OF ended_ms ON bans
WHEN NEW.ended_ms>0 AND OLD.ended_ms=0
BEGIN
 INSERT INTO audit_log(actor,step,reason_code,summary,at_ms)
 VALUES('local','accepted','unban',NEW.site_id||' · '||NEW.id,NEW.ended_ms);
END;
PRAGMA user_version=3;
COMMIT;
