-- Nginx owns the upstream. Do not invent an origin or an application status.
-- Keep child foreign keys pointing at the original table name during rebuild.
PRAGMA foreign_keys = OFF;
PRAGMA legacy_alter_table = ON;
BEGIN IMMEDIATE;
CREATE TABLE new_decisions (
    request_id TEXT PRIMARY KEY,
    started_ms INTEGER NOT NULL,
    duration_us INTEGER NOT NULL CHECK(duration_us>=0),
    rev INTEGER NOT NULL CHECK(rev>0),
    site_id TEXT,
    route_id TEXT,
    method TEXT NOT NULL,
    media_type TEXT,
    client_tag TEXT,
    edge_ref TEXT,
    policy_hash TEXT CHECK(length(policy_hash)=64),
    exception_set_hash TEXT CHECK(length(exception_set_hash)=64),
    rule_mode TEXT CHECK(rule_mode IN ('observe','block')),
    rate_mode TEXT CHECK(rate_mode IN ('off','observe','block')),
    hard_check TEXT NOT NULL CHECK(hard_check IN ('not_run','passed','rejected','failed')),
    rate_result TEXT NOT NULL CHECK(rate_result IN ('not_run','off','within','would_limit','limited')),
    coverage TEXT NOT NULL CHECK(coverage IN ('not_run','partial','complete')),
    stage TEXT NOT NULL CHECK(stage IN ('ingress','rate','input','headers','body','evaluation','upstream')),
    advice TEXT NOT NULL CHECK(advice IN ('none','allow','deny')),
    interrupt_rule INTEGER CHECK(interrupt_rule>0),
    score INTEGER CHECK(score>=0),
    action TEXT NOT NULL CHECK(action IN ('reject','limit','block','error','forward','cancel','redirect')),
    local_status INTEGER CHECK(local_status BETWEEN 100 AND 599),
    origin_status INTEGER CHECK(origin_status BETWEEN 100 AND 599),
    sent_status INTEGER CHECK(sent_status BETWEEN 100 AND 599),
    outcome TEXT NOT NULL CHECK(outcome IN ('local','upstream','bad_gateway','timeout','aborted')),
    reason_code TEXT NOT NULL,
    CHECK(route_id IS NULL OR site_id IS NOT NULL),
    CHECK((coverage='complete')=(advice<>'none')),
    CHECK(coverage<>'complete' OR hard_check='passed'),
    CHECK(rate_result<>'would_limit' OR rate_mode IS 'observe'),
    CHECK((rate_result='limited')=(action='limit')),
    CHECK(action<>'limit' OR (rate_mode IS 'block' AND local_status IS 429 AND coverage='not_run')),
    CHECK(action<>'block' OR (rule_mode IS 'block' AND advice='deny' AND local_status IS 403)),
    CHECK(action<>'error' OR (hard_check='failed' AND local_status IS 503)),
    CHECK(action<>'reject' OR (hard_check='rejected' AND local_status BETWEEN 400 AND 499)),
    CHECK(action<>'redirect' OR local_status IN (301,302,307,308)),
    CHECK(action<>'forward' OR (coverage='complete' AND site_id IS NOT NULL
          AND route_id IS NOT NULL AND policy_hash IS NOT NULL AND rule_mode IS NOT NULL
          AND (advice='allow' OR rule_mode='observe'))),
    CHECK((action='forward' AND (
             (outcome='upstream' AND origin_status IS NOT NULL AND sent_status IS origin_status AND local_status IS NULL)
          OR (outcome='local' AND reason_code='nginx_allow' AND local_status IS 204
              AND sent_status IS 204 AND origin_status IS NULL)
          OR (outcome='bad_gateway' AND local_status IS 502 AND sent_status IS 502 AND origin_status IS NULL)
          OR (outcome='timeout' AND local_status IS 504 AND sent_status IS 504 AND origin_status IS NULL)
          OR (outcome='aborted' AND local_status IS NULL)))
       OR (action='cancel' AND outcome='aborted' AND origin_status IS NULL AND local_status IS NULL AND sent_status IS NULL)
       OR (action NOT IN ('forward','cancel') AND outcome='local' AND origin_status IS NULL
           AND local_status IS NOT NULL AND sent_status IS local_status))
) STRICT;
INSERT INTO new_decisions SELECT * FROM decisions;
DROP TABLE decisions;
ALTER TABLE new_decisions RENAME TO decisions;
CREATE INDEX decisions_time ON decisions(started_ms DESC,request_id DESC);
CREATE INDEX decisions_site_time ON decisions(site_id,started_ms DESC,request_id DESC);
CREATE INDEX decisions_revision ON decisions(rev,site_id,route_id,started_ms DESC);
CREATE INDEX decisions_denials ON decisions(site_id,action,started_ms DESC) WHERE advice='deny';
CREATE TEMP TABLE check_links (n INTEGER CHECK(n=0));
INSERT INTO check_links SELECT count(*) FROM pragma_foreign_key_check;
DROP TABLE check_links;
PRAGMA user_version = 3;
COMMIT;
PRAGMA legacy_alter_table = OFF;
PRAGMA foreign_keys = ON;
