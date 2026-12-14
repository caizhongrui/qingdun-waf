-- events.db / schema 1. Independent file and independent writer.
PRAGMA foreign_keys = ON;
PRAGMA recursive_triggers = ON;
BEGIN IMMEDIATE;

-- Only selected HTTP decisions have detail rows. No raw URI, headers or bodies.
CREATE TABLE decisions (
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
          OR (outcome='bad_gateway' AND local_status IS 502 AND sent_status IS 502 AND origin_status IS NULL)
          OR (outcome='timeout' AND local_status IS 504 AND sent_status IS 504 AND origin_status IS NULL)
          OR (outcome='aborted' AND local_status IS NULL)))
       OR (action='cancel' AND outcome='aborted' AND origin_status IS NULL AND local_status IS NULL AND sent_status IS NULL)
       OR (action NOT IN ('forward','cancel') AND outcome='local' AND origin_status IS NULL
           AND local_status IS NOT NULL AND sent_status IS local_status))
) STRICT;
CREATE INDEX decisions_time ON decisions(started_ms DESC,request_id DESC);
CREATE INDEX decisions_site_time ON decisions(site_id,started_ms DESC,request_id DESC);
CREATE INDEX decisions_revision ON decisions(rev,site_id,route_id,started_ms DESC);
CREATE INDEX decisions_denials ON decisions(site_id,action,started_ms DESC) WHERE advice='deny';

CREATE TABLE findings (
    request_id TEXT NOT NULL REFERENCES decisions ON DELETE CASCADE,
    ordinal INTEGER NOT NULL CHECK(ordinal>=0),
    category TEXT NOT NULL CHECK(category IN ('content','method','input','rate','origin','other')),
    reason_code TEXT NOT NULL,
    rule_id INTEGER CHECK(rule_id>0),
    phase INTEGER CHECK(phase IN (1,2)),
    field_source TEXT CHECK(field_source IN ('json','form','query')),
    field_alias TEXT,
    PRIMARY KEY(request_id,ordinal),
    CHECK((field_alias IS NULL)=(field_source IS NULL)),
    CHECK(category NOT IN ('content','method') OR rule_id IS NOT NULL)
) STRICT;
CREATE INDEX findings_by_rule ON findings(rule_id,request_id);

-- A selected grant is not proof of a prevented false positive.
CREATE TABLE decision_grants (
    request_id TEXT NOT NULL REFERENCES decisions ON DELETE CASCADE,
    grant_id TEXT NOT NULL,
    effect TEXT NOT NULL CHECK(effect IN ('selected','applied')),
    PRIMARY KEY(request_id,grant_id)
) STRICT;
CREATE INDEX grants_by_id ON decision_grants(grant_id,request_id);

-- Per-process cumulative snapshots, never increments retried by adding a delta twice.
CREATE TABLE minute_stats (
    minute_ms INTEGER NOT NULL CHECK(minute_ms%60000=0),
    writer_id TEXT NOT NULL,
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    route_id TEXT NOT NULL,
    policy_hash TEXT NOT NULL,
    sample_no INTEGER NOT NULL CHECK(sample_no>0),
    total INTEGER NOT NULL CHECK(total>=0),
    partial INTEGER NOT NULL CHECK(partial>=0),
    not_run INTEGER NOT NULL CHECK(not_run>=0),
    would_block INTEGER NOT NULL CHECK(would_block>=0),
    blocked INTEGER NOT NULL CHECK(blocked>=0),
    would_limit INTEGER NOT NULL CHECK(would_limit BETWEEN 0 AND total),
    limited INTEGER NOT NULL CHECK(limited BETWEEN 0 AND not_run),
    rejected INTEGER NOT NULL CHECK(rejected>=0),
    errors INTEGER NOT NULL CHECK(errors>=0),
    forwarded INTEGER NOT NULL CHECK(forwarded>=0),
    origin_403 INTEGER NOT NULL CHECK(origin_403 BETWEEN 0 AND forwarded),
    PRIMARY KEY(minute_ms,writer_id,rev,site_id,route_id,policy_hash),
    CHECK(partial+not_run+blocked+forwarded<=total),
    CHECK(would_block<=total-partial-not_run-blocked),
    CHECK(limited+rejected+errors<=partial+not_run)
) STRICT;
CREATE INDEX stats_site_time ON minute_stats(site_id,minute_ms DESC);

CREATE TABLE loss_windows (
    window_id TEXT PRIMARY KEY,
    first_ms INTEGER NOT NULL,
    last_ms INTEGER NOT NULL CHECK(last_ms>=first_ms),
    reason_code TEXT NOT NULL,
    dropped INTEGER CHECK(dropped>=0),
    stream TEXT NOT NULL CHECK(stream IN ('details','stats','both'))
) STRICT;
CREATE INDEX losses_time ON loss_windows(last_ms);
PRAGMA application_id = 1463895621;
PRAGMA user_version = 1;
COMMIT;
