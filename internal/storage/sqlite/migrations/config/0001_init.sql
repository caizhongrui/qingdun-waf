-- config.db / schema 1. Run once on a new, dedicated connection.
PRAGMA foreign_keys = ON;
PRAGMA recursive_triggers = ON;
BEGIN IMMEDIATE;

-- Durable receipts for accepted writes. No raw request, secrets or session data.
CREATE TABLE commands (
    command_id TEXT PRIMARY KEY,
    actor TEXT NOT NULL,
    verb TEXT NOT NULL,
    payload_hash TEXT NOT NULL CHECK(length(payload_hash)=64),
    result_ref TEXT NOT NULL,
    accepted_ms INTEGER NOT NULL
) STRICT;

CREATE TABLE certificates (
    cert_id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK(kind IN ('server','ca')),
    fingerprint TEXT NOT NULL CHECK(length(fingerprint)=64),
    cert_ref TEXT NOT NULL,
    key_ref TEXT,
    not_before_ms INTEGER NOT NULL,
    not_after_ms INTEGER NOT NULL CHECK(not_after_ms>not_before_ms),
    CHECK((kind='server')=(key_ref IS NOT NULL))
) STRICT;
CREATE INDEX cert_expiry ON certificates(not_after_ms);

CREATE TABLE rule_bundles (
    bundle_id TEXT PRIMARY KEY,
    engine_version TEXT NOT NULL,
    crs_version TEXT NOT NULL,
    config_version TEXT NOT NULL,
    manifest_hash TEXT NOT NULL UNIQUE CHECK(length(manifest_hash)=64),
    mapping_hash TEXT NOT NULL CHECK(length(mapping_hash)=64),
    artifact_ref TEXT NOT NULL
) STRICT;
CREATE TABLE rule_catalog (
    bundle_id TEXT NOT NULL REFERENCES rule_bundles,
    rule_id INTEGER NOT NULL CHECK(rule_id>0),
    role TEXT NOT NULL CHECK(role IN ('init','content','method','score','guard','control')),
    excludable INTEGER NOT NULL CHECK(excludable IN (0,1)),
    PRIMARY KEY(bundle_id,rule_id),
    CHECK(excludable=0 OR role='content')
) STRICT;

CREATE TABLE revisions (
    rev INTEGER PRIMARY KEY CHECK(rev>0),
    parent_rev INTEGER REFERENCES revisions CHECK(parent_rev<rev),
    action TEXT NOT NULL CHECK(action IN ('publish','rollback','recover','revoke')),
    source_rev INTEGER REFERENCES revisions CHECK(source_rev<rev),
    bundle_id TEXT NOT NULL REFERENCES rule_bundles,
    config_hash TEXT NOT NULL CHECK(length(config_hash)=64),
    created_ms INTEGER NOT NULL,
    CHECK((action IN ('rollback','recover'))=(source_rev IS NOT NULL)),
    UNIQUE(rev,bundle_id)
) STRICT;
CREATE TABLE drafts (
    draft_id TEXT PRIMARY KEY,
    base_rev INTEGER REFERENCES revisions,
    base_epoch INTEGER NOT NULL CHECK(base_epoch>=0),
    edit_no INTEGER NOT NULL CHECK(edit_no>0),
    editor TEXT NOT NULL,
    document TEXT NOT NULL CHECK(json_valid(document) AND json_type(document)='object'),
    updated_ms INTEGER NOT NULL
) STRICT;
CREATE INDEX drafts_by_editor ON drafts(editor,updated_ms DESC);

-- A release is the immutable seal of a candidate. Runtime revision lives in RAM.
CREATE TABLE releases (
    rev INTEGER PRIMARY KEY REFERENCES revisions,
    command_id TEXT NOT NULL UNIQUE REFERENCES commands,
    auth_epoch INTEGER NOT NULL CHECK(auth_epoch>=0),
    check_hash TEXT NOT NULL CHECK(length(check_hash)=64),
    committed_ms INTEGER NOT NULL
) STRICT;
CREATE TABLE node_state (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    target_rev INTEGER REFERENCES releases,
    stable_rev INTEGER REFERENCES releases,
    CHECK(stable_rev IS NULL OR (target_rev IS NOT NULL AND stable_rev<=target_rev))
) STRICT;
INSERT INTO node_state(singleton) VALUES(1);

CREATE TABLE audit_log (
    audit_id INTEGER PRIMARY KEY,
    command_id TEXT REFERENCES commands,
    actor TEXT NOT NULL,
    step TEXT NOT NULL CHECK(step IN ('accepted','committed','confirmed','failed','recovery')),
    from_rev INTEGER REFERENCES revisions,
    to_rev INTEGER REFERENCES revisions,
    reason_code TEXT NOT NULL,
    summary TEXT NOT NULL CHECK(length(summary)<=512),
    at_ms INTEGER NOT NULL
) STRICT;
CREATE INDEX audit_by_time ON audit_log(at_ms DESC,audit_id DESC);
CREATE INDEX audit_by_command ON audit_log(command_id,step);
CREATE UNIQUE INDEX one_confirmation ON audit_log(to_rev) WHERE step='confirmed';

CREATE TABLE listeners (
    rev INTEGER NOT NULL REFERENCES revisions,
    listener_id TEXT NOT NULL,
    bind_ip TEXT NOT NULL,
    port INTEGER NOT NULL CHECK(port BETWEEN 1 AND 65535),
    mode TEXT NOT NULL CHECK(mode IN ('direct','proxy')),
    tls_cert_id TEXT REFERENCES certificates,
    trusted_peers TEXT NOT NULL DEFAULT '[]'
        CHECK(json_valid(trusted_peers) AND json_type(trusted_peers)='array'),
    PRIMARY KEY(rev,listener_id),
    UNIQUE(rev,bind_ip,port),
    CHECK((mode='direct' AND tls_cert_id IS NULL AND json_array_length(trusted_peers)=0)
        OR (mode='proxy' AND json_array_length(trusted_peers)>0))
) STRICT;
CREATE TABLE origins (
    rev INTEGER NOT NULL REFERENCES revisions,
    origin_id TEXT NOT NULL,
    scheme TEXT NOT NULL CHECK(scheme IN ('http','https')),
    host TEXT NOT NULL,
    port INTEGER NOT NULL CHECK(port BETWEEN 1 AND 65535),
    host_override TEXT,
    tls_name TEXT,
    ca_cert_id TEXT REFERENCES certificates,
    health_path TEXT CHECK(substr(health_path,1,1)='/'),
    PRIMARY KEY(rev,origin_id),
    CHECK((scheme='http' AND tls_name IS NULL AND ca_cert_id IS NULL)
       OR (scheme='https' AND tls_name IS NOT NULL))
) STRICT;
CREATE TABLE sites (
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    listener_id TEXT NOT NULL,
    host TEXT NOT NULL COLLATE NOCASE,
    origin_id TEXT NOT NULL,
    cert_id TEXT REFERENCES certificates,
    PRIMARY KEY(rev,site_id),
    UNIQUE(rev,listener_id,host),
    FOREIGN KEY(rev,listener_id) REFERENCES listeners,
    FOREIGN KEY(rev,origin_id) REFERENCES origins
) STRICT;
CREATE TABLE policies (
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    template_version TEXT NOT NULL,
    methods TEXT NOT NULL CHECK(json_valid(methods) AND json_array_length(methods)>0),
    media_types TEXT NOT NULL CHECK(json_valid(media_types) AND json_array_length(media_types)>0),
    max_body_bytes INTEGER NOT NULL CHECK(max_body_bytes BETWEEN 1 AND 1048576),
    rule_mode TEXT NOT NULL CHECK(rule_mode IN ('observe','block')),
    rate_mode TEXT NOT NULL CHECK(rate_mode IN ('off','observe','block')),
    rate_rps REAL,
    burst INTEGER,
    response_format TEXT NOT NULL CHECK(response_format IN ('html','json')),
    policy_hash TEXT NOT NULL CHECK(length(policy_hash)=64),
    PRIMARY KEY(rev,site_id),
    FOREIGN KEY(rev,site_id) REFERENCES sites,
    CHECK(CASE WHEN rate_mode='off' THEN rate_rps IS NULL AND burst IS NULL
          ELSE coalesce(rate_rps,0)>0 AND coalesce(burst,0)>0 END)
) STRICT;

-- A route ID can never be rebound to another path within the same site.
CREATE TABLE route_keys (
    site_id TEXT NOT NULL,
    route_id TEXT NOT NULL CHECK(route_id<>'' AND route_id<>'default'),
    path TEXT NOT NULL CHECK(substr(path,1,1)='/' AND instr(path,'?')=0 AND instr(path,'#')=0),
    PRIMARY KEY(site_id,route_id),
    UNIQUE(site_id,route_id,path)
) STRICT;
CREATE TABLE routes (
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    route_id TEXT NOT NULL,
    path TEXT NOT NULL,
    methods TEXT CHECK(methods IS NULL OR (json_valid(methods) AND json_array_length(methods)>0)),
    media_types TEXT CHECK(media_types IS NULL OR (json_valid(media_types) AND json_array_length(media_types)>0)),
    max_body_bytes INTEGER CHECK(max_body_bytes BETWEEN 1 AND 1048576),
    rule_mode TEXT CHECK(rule_mode='observe'),
    rate_mode TEXT CHECK(rate_mode IN ('off','observe','block')),
    rate_rps REAL,
    burst INTEGER,
    response_format TEXT CHECK(response_format IN ('html','json')),
    policy_hash TEXT NOT NULL CHECK(length(policy_hash)=64),
    PRIMARY KEY(rev,site_id,route_id),
    UNIQUE(rev,site_id,path),
    FOREIGN KEY(rev,site_id) REFERENCES policies,
    FOREIGN KEY(site_id,route_id,path) REFERENCES route_keys(site_id,route_id,path),
    CHECK(CASE WHEN rate_mode IS NULL OR rate_mode='off' THEN rate_rps IS NULL AND burst IS NULL
          ELSE coalesce(rate_rps,0)>0 AND coalesce(burst,0)>0 END)
) STRICT;
CREATE TRIGGER route_budget BEFORE INSERT ON routes
WHEN NEW.max_body_bytes > (SELECT max_body_bytes FROM policies
                          WHERE rev=NEW.rev AND site_id=NEW.site_id)
BEGIN SELECT RAISE(ABORT,'route body limit exceeds site'); END;

-- Evidence remains valid even when the independent events.db expires its rows.
CREATE TABLE review_cases (
    case_id TEXT PRIMARY KEY,
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    route_id TEXT,
    method TEXT NOT NULL,
    media_type TEXT,
    request_id TEXT NOT NULL,
    category TEXT NOT NULL CHECK(category IN ('content','method','rate','input','origin','other')),
    rule_id INTEGER,
    field_source TEXT,
    field_alias TEXT,
    group_hash TEXT NOT NULL CHECK(length(group_hash)=64),
    owner TEXT NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('open','needs_sample','false_positive','upheld','other')),
    evidence TEXT NOT NULL CHECK(length(evidence)<=512),
    hits INTEGER NOT NULL CHECK(hits>0),
    first_ms INTEGER NOT NULL,
    last_ms INTEGER NOT NULL CHECK(last_ms>=first_ms),
    edit_no INTEGER NOT NULL CHECK(edit_no>0),
    FOREIGN KEY(rev,site_id) REFERENCES sites,
    FOREIGN KEY(rev,site_id,route_id) REFERENCES routes
) STRICT;
CREATE UNIQUE INDEX open_case ON review_cases(group_hash) WHERE status IN ('open','needs_sample');
CREATE INDEX case_queue ON review_cases(status,last_ms DESC);
CREATE TRIGGER case_update BEFORE UPDATE ON review_cases
WHEN OLD.status NOT IN ('open','needs_sample') OR NEW.edit_no<>OLD.edit_no+1
  OR (OLD.case_id,OLD.rev,OLD.site_id,OLD.route_id,OLD.group_hash,OLD.request_id,OLD.category,
      OLD.method,OLD.media_type,OLD.rule_id,OLD.field_source,OLD.field_alias)
  IS NOT (NEW.case_id,NEW.rev,NEW.site_id,NEW.route_id,NEW.group_hash,NEW.request_id,NEW.category,
      NEW.method,NEW.media_type,NEW.rule_id,NEW.field_source,NEW.field_alias)
BEGIN SELECT RAISE(ABORT,'closed case, stale edit or changed scope'); END;
CREATE TRIGGER case_keep BEFORE DELETE ON review_cases
BEGIN SELECT RAISE(ABORT,'retain case evidence'); END;

-- A mapping is registered only after verifying that its input is unambiguous.
CREATE TABLE field_bindings (
    rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    route_id TEXT NOT NULL,
    method TEXT NOT NULL,
    media_type TEXT NOT NULL,
    field_source TEXT NOT NULL CHECK(field_source IN ('json','form','query')),
    field_alias TEXT NOT NULL CHECK(length(field_alias) BETWEEN 1 AND 96),
    binding_hash TEXT NOT NULL CHECK(length(binding_hash)=64),
    PRIMARY KEY(rev,site_id,route_id,method,media_type,field_source,field_alias),
    FOREIGN KEY(rev,site_id,route_id) REFERENCES routes
) STRICT;
CREATE TRIGGER binding_allowed BEFORE INSERT ON field_bindings
WHEN NOT EXISTS (
    SELECT 1 FROM routes r JOIN policies p USING(rev,site_id)
    WHERE r.rev=NEW.rev AND r.site_id=NEW.site_id AND r.route_id=NEW.route_id
      AND NEW.method IN (SELECT value FROM json_each(coalesce(r.methods,p.methods)))
      AND (NEW.media_type IN (SELECT value FROM json_each(coalesce(r.media_types,p.media_types)))
           OR (NEW.media_type='none' AND NEW.field_source='query'))
)
BEGIN SELECT RAISE(ABORT,'field outside effective route'); END;

-- Only approved, tested authorizations enter this ledger.
CREATE TABLE grants (
    grant_id TEXT PRIMARY KEY,
    kind TEXT NOT NULL CHECK(kind IN ('exception','observation')),
    basis_rev INTEGER NOT NULL,
    site_id TEXT NOT NULL,
    route_id TEXT,
    owner TEXT NOT NULL,
    approver TEXT NOT NULL,
    reason TEXT NOT NULL CHECK(length(reason) BETWEEN 1 AND 256),
    starts_ms INTEGER NOT NULL,
    expires_ms INTEGER NOT NULL CHECK(expires_ms>starts_ms),
    case_id TEXT REFERENCES review_cases,
    bundle_id TEXT,
    rule_id INTEGER,
    method TEXT,
    media_type TEXT,
    field_source TEXT,
    field_alias TEXT,
    validation_hash TEXT CHECK(length(validation_hash)=64),
    FOREIGN KEY(basis_rev,site_id) REFERENCES sites,
    FOREIGN KEY(basis_rev,site_id,route_id) REFERENCES routes,
    FOREIGN KEY(basis_rev,bundle_id) REFERENCES revisions(rev,bundle_id),
    FOREIGN KEY(bundle_id,rule_id) REFERENCES rule_catalog,
    FOREIGN KEY(basis_rev,site_id,route_id,method,media_type,field_source,field_alias)
        REFERENCES field_bindings,
    CHECK((kind='exception' AND route_id IS NOT NULL AND case_id IS NOT NULL
            AND bundle_id IS NOT NULL AND rule_id IS NOT NULL AND method IS NOT NULL
            AND media_type IS NOT NULL AND field_source IS NOT NULL AND field_alias IS NOT NULL
            AND validation_hash IS NOT NULL)
       OR (kind='observation' AND case_id IS NULL AND bundle_id IS NULL AND rule_id IS NULL
            AND method IS NULL AND media_type IS NULL AND field_source IS NULL
            AND field_alias IS NULL AND validation_hash IS NULL))
) STRICT;
CREATE INDEX grant_scope ON grants(site_id,route_id,kind,expires_ms);
CREATE TRIGGER grant_evidence BEFORE INSERT ON grants
WHEN NEW.kind='exception' AND NOT EXISTS (
    SELECT 1 FROM review_cases c JOIN rule_catalog r ON r.bundle_id=NEW.bundle_id AND r.rule_id=c.rule_id
    WHERE c.case_id=NEW.case_id AND c.category='content' AND c.status='false_positive'
      AND c.rev=NEW.basis_rev AND c.site_id=NEW.site_id AND c.route_id=NEW.route_id
      AND c.rule_id=NEW.rule_id AND c.field_source=NEW.field_source AND c.field_alias=NEW.field_alias
      AND c.method=NEW.method AND c.media_type=NEW.media_type AND r.excludable=1
)
BEGIN SELECT RAISE(ABORT,'ineligible rule or mismatched case'); END;

CREATE TABLE grant_revocations (
    epoch INTEGER PRIMARY KEY,
    grant_id TEXT NOT NULL UNIQUE REFERENCES grants,
    command_id TEXT NOT NULL REFERENCES commands,
    revoked_ms INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK(length(reason) BETWEEN 1 AND 256)
) STRICT;
CREATE TRIGGER epoch_order AFTER INSERT ON grant_revocations
WHEN NEW.epoch<=0 OR NEW.epoch<>(SELECT max(epoch) FROM grant_revocations)
BEGIN SELECT RAISE(ABORT,'epoch must increase'); END;

CREATE TABLE revision_grants (
    rev INTEGER NOT NULL REFERENCES revisions,
    grant_id TEXT NOT NULL REFERENCES grants,
    PRIMARY KEY(rev,grant_id)
) STRICT;
CREATE INDEX grant_history ON revision_grants(grant_id,rev);
CREATE TRIGGER grant_compatible BEFORE INSERT ON revision_grants
WHEN NOT EXISTS (
    SELECT 1 FROM grants g JOIN revisions v ON v.rev=NEW.rev
      JOIN policies p ON p.rev=v.rev AND p.site_id=g.site_id
      LEFT JOIN routes r ON r.rev=v.rev AND r.site_id=g.site_id AND r.route_id=g.route_id
    WHERE g.grant_id=NEW.grant_id AND (g.route_id IS NULL OR r.route_id IS NOT NULL)
      AND NOT EXISTS (SELECT 1 FROM grant_revocations WHERE grant_id=g.grant_id)
      AND ((g.kind='observation' AND coalesce(r.rule_mode,p.rule_mode)='block')
      OR (g.kind='exception' AND g.bundle_id=v.bundle_id AND EXISTS (
         SELECT 1 FROM field_bindings b JOIN field_bindings n
         USING (site_id,route_id,method,media_type,field_source,field_alias,binding_hash)
         WHERE b.rev=g.basis_rev AND n.rev=v.rev AND b.site_id=g.site_id AND b.route_id=g.route_id
           AND b.method=g.method AND b.media_type=g.media_type AND b.field_source=g.field_source
           AND b.field_alias=g.field_alias)))
)
BEGIN SELECT RAISE(ABORT,'authorization revoked or incompatible'); END;

CREATE TRIGGER grant_overlap BEFORE INSERT ON revision_grants
WHEN EXISTS (
    SELECT 1 FROM revision_grants m JOIN grants g ON g.grant_id=m.grant_id
      JOIN grants n ON n.grant_id=NEW.grant_id
    WHERE m.rev=NEW.rev AND g.kind=n.kind AND g.site_id=n.site_id AND g.route_id IS n.route_id
      AND g.rule_id IS n.rule_id AND g.method IS n.method AND g.media_type IS n.media_type
      AND g.field_source IS n.field_source AND g.field_alias IS n.field_alias
      AND g.starts_ms<n.expires_ms AND n.starts_ms<g.expires_ms
)
BEGIN SELECT RAISE(ABORT,'overlapping grant interval'); END;

-- All validation, sealing, deployment intent and audit use the same writer transaction.
CREATE TRIGGER verify_release BEFORE INSERT ON releases
BEGIN
  SELECT CASE WHEN NOT EXISTS (
      SELECT 1 FROM revisions v CROSS JOIN node_state s
      WHERE v.rev=NEW.rev AND s.singleton=1 AND v.parent_rev IS s.target_rev
        AND (s.target_rev IS s.stable_rev OR v.action='recover')
        AND (v.source_rev IS NULL OR EXISTS (SELECT 1 FROM releases WHERE rev=v.source_rev))
        AND (v.action<>'recover' OR v.source_rev=s.stable_rev)
        AND NEW.auth_epoch=(SELECT coalesce(max(epoch),0) FROM grant_revocations)
  ) THEN RAISE(ABORT,'stale base, pending release or changed epoch') END;
  SELECT CASE WHEN EXISTS (
    SELECT 1 FROM sites s JOIN listeners l USING(rev,listener_id)
      LEFT JOIN policies p USING(rev,site_id)
    WHERE s.rev=NEW.rev AND (p.rev IS NULL OR (l.mode='direct')<>(s.cert_id IS NOT NULL))
  ) THEN RAISE(ABORT,'site policy or TLS binding missing or invalid') END;
  SELECT CASE WHEN EXISTS (
    SELECT 1 FROM sites s JOIN policies p USING(rev,site_id) JOIN revisions v USING(rev)
    WHERE s.rev=NEW.rev AND p.rule_mode='block' AND v.action<>'recover'
      AND NOT EXISTS (SELECT 1 FROM sites old WHERE old.rev=v.parent_rev
                      AND old.site_id=s.site_id AND old.host=s.host)
  ) THEN RAISE(ABORT,'new site requires observation') END;
  SELECT CASE WHEN
    EXISTS (SELECT 1 FROM listeners l JOIN certificates c ON c.cert_id=l.tls_cert_id
            WHERE l.rev=NEW.rev AND c.kind<>'server')
    OR EXISTS (SELECT 1 FROM sites s JOIN certificates c ON c.cert_id=s.cert_id
               WHERE s.rev=NEW.rev AND c.kind<>'server')
    OR EXISTS (SELECT 1 FROM origins o JOIN certificates c ON c.cert_id=o.ca_cert_id
               WHERE o.rev=NEW.rev AND c.kind<>'ca')
    THEN RAISE(ABORT,'wrong certificate purpose') END;
  SELECT CASE WHEN EXISTS (
    SELECT 1 FROM revision_grants m JOIN grants g USING(grant_id)
    WHERE m.rev=NEW.rev AND (g.expires_ms<=NEW.committed_ms
        OR EXISTS (SELECT 1 FROM grant_revocations x WHERE x.grant_id=g.grant_id))
  ) THEN RAISE(ABORT,'authorization expired or revoked') END;
END;
CREATE TRIGGER set_target AFTER INSERT ON releases
BEGIN
  UPDATE node_state SET target_rev=NEW.rev WHERE singleton=1;
  INSERT INTO audit_log(command_id,actor,step,from_rev,to_rev,reason_code,summary,at_ms)
    SELECT c.command_id,c.actor,'committed',v.parent_rev,v.rev,v.action,v.config_hash,NEW.committed_ms
    FROM revisions v JOIN commands c ON c.command_id=NEW.command_id WHERE v.rev=NEW.rev;
END;
CREATE TRIGGER keep_state BEFORE DELETE ON node_state
BEGIN SELECT RAISE(ABORT,'node state required'); END;
CREATE TRIGGER catalog_frozen BEFORE INSERT ON rule_catalog
WHEN EXISTS (SELECT 1 FROM revisions WHERE bundle_id=NEW.bundle_id)
BEGIN SELECT RAISE(ABORT,'catalog already in use'); END;

-- Only the release trigger advances the target. Confirmation follows runtime read-back.
CREATE TRIGGER valid_state BEFORE UPDATE ON node_state
WHEN NEW.target_rev IS NOT (SELECT max(rev) FROM releases)
  OR (NEW.stable_rev IS NOT OLD.stable_rev AND NEW.stable_rev IS NOT OLD.target_rev)
BEGIN SELECT RAISE(ABORT,'invalid target or confirmation'); END;
CREATE TRIGGER record_confirmation AFTER UPDATE OF stable_rev ON node_state
WHEN OLD.stable_rev IS NOT NEW.stable_rev
BEGIN
  INSERT INTO audit_log(command_id,actor,step,from_rev,to_rev,reason_code,summary,at_ms)
    SELECT command_id,'system','confirmed',OLD.stable_rev,NEW.stable_rev,'runtime_verified','',
      CAST((julianday('now')-2440587.5)*86400000 AS INTEGER)
    FROM releases WHERE rev=NEW.stable_rev;
END;

-- Historical authorization membership alone cannot re-enable a withdrawn grant.
CREATE TRIGGER no_resurrection BEFORE INSERT ON revision_grants
WHEN EXISTS (
 SELECT 1 FROM revisions v WHERE v.rev=NEW.rev AND (
    (EXISTS (SELECT 1 FROM revision_grants WHERE grant_id=NEW.grant_id)
     AND NOT EXISTS (SELECT 1 FROM revision_grants WHERE rev=v.parent_rev AND grant_id=NEW.grant_id))
    OR (v.action IN ('rollback','recover') AND NOT EXISTS (
      SELECT 1 FROM revision_grants WHERE rev=v.source_rev AND grant_id=NEW.grant_id))
 ))
BEGIN SELECT RAISE(ABORT,'authorization no longer current'); END;

-- No UPDATE/DELETE for immutable facts. Draft changes are separate.
CREATE TRIGGER commands_no_update BEFORE UPDATE ON commands
BEGIN SELECT RAISE(ABORT,'immutable commands'); END;
CREATE TRIGGER commands_no_delete BEFORE DELETE ON commands
BEGIN SELECT RAISE(ABORT,'immutable commands'); END;
CREATE TRIGGER certificates_no_update BEFORE UPDATE ON certificates
BEGIN SELECT RAISE(ABORT,'immutable certificates'); END;
CREATE TRIGGER certificates_no_delete BEFORE DELETE ON certificates
BEGIN SELECT RAISE(ABORT,'immutable certificates'); END;
CREATE TRIGGER rule_bundles_no_update BEFORE UPDATE ON rule_bundles
BEGIN SELECT RAISE(ABORT,'immutable rule_bundles'); END;
CREATE TRIGGER rule_bundles_no_delete BEFORE DELETE ON rule_bundles
BEGIN SELECT RAISE(ABORT,'immutable rule_bundles'); END;
CREATE TRIGGER rule_catalog_no_update BEFORE UPDATE ON rule_catalog
BEGIN SELECT RAISE(ABORT,'immutable rule_catalog'); END;
CREATE TRIGGER rule_catalog_no_delete BEFORE DELETE ON rule_catalog
BEGIN SELECT RAISE(ABORT,'immutable rule_catalog'); END;
CREATE TRIGGER revisions_no_update BEFORE UPDATE ON revisions
BEGIN SELECT RAISE(ABORT,'immutable revisions'); END;
CREATE TRIGGER revisions_no_delete BEFORE DELETE ON revisions
BEGIN SELECT RAISE(ABORT,'immutable revisions'); END;
CREATE TRIGGER releases_no_update BEFORE UPDATE ON releases
BEGIN SELECT RAISE(ABORT,'immutable releases'); END;
CREATE TRIGGER releases_no_delete BEFORE DELETE ON releases
BEGIN SELECT RAISE(ABORT,'immutable releases'); END;
CREATE TRIGGER audit_log_no_update BEFORE UPDATE ON audit_log
BEGIN SELECT RAISE(ABORT,'immutable audit_log'); END;
CREATE TRIGGER audit_log_no_delete BEFORE DELETE ON audit_log
BEGIN SELECT RAISE(ABORT,'immutable audit_log'); END;
CREATE TRIGGER route_keys_no_update BEFORE UPDATE ON route_keys
BEGIN SELECT RAISE(ABORT,'immutable route_keys'); END;
CREATE TRIGGER route_keys_no_delete BEFORE DELETE ON route_keys
BEGIN SELECT RAISE(ABORT,'immutable route_keys'); END;
CREATE TRIGGER grants_no_update BEFORE UPDATE ON grants
BEGIN SELECT RAISE(ABORT,'immutable grants'); END;
CREATE TRIGGER grants_no_delete BEFORE DELETE ON grants
BEGIN SELECT RAISE(ABORT,'immutable grants'); END;
CREATE TRIGGER grant_revocations_no_update BEFORE UPDATE ON grant_revocations
BEGIN SELECT RAISE(ABORT,'immutable grant_revocations'); END;
CREATE TRIGGER grant_revocations_no_delete BEFORE DELETE ON grant_revocations
BEGIN SELECT RAISE(ABORT,'immutable grant_revocations'); END;
CREATE TRIGGER listeners_seal BEFORE INSERT ON listeners
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER listeners_no_update BEFORE UPDATE ON listeners
BEGIN SELECT RAISE(ABORT,'immutable listeners'); END;
CREATE TRIGGER listeners_no_delete BEFORE DELETE ON listeners
BEGIN SELECT RAISE(ABORT,'immutable listeners'); END;
CREATE TRIGGER origins_seal BEFORE INSERT ON origins
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER origins_no_update BEFORE UPDATE ON origins
BEGIN SELECT RAISE(ABORT,'immutable origins'); END;
CREATE TRIGGER origins_no_delete BEFORE DELETE ON origins
BEGIN SELECT RAISE(ABORT,'immutable origins'); END;
CREATE TRIGGER sites_seal BEFORE INSERT ON sites
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER sites_no_update BEFORE UPDATE ON sites
BEGIN SELECT RAISE(ABORT,'immutable sites'); END;
CREATE TRIGGER sites_no_delete BEFORE DELETE ON sites
BEGIN SELECT RAISE(ABORT,'immutable sites'); END;
CREATE TRIGGER policies_seal BEFORE INSERT ON policies
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER policies_no_update BEFORE UPDATE ON policies
BEGIN SELECT RAISE(ABORT,'immutable policies'); END;
CREATE TRIGGER policies_no_delete BEFORE DELETE ON policies
BEGIN SELECT RAISE(ABORT,'immutable policies'); END;
CREATE TRIGGER routes_seal BEFORE INSERT ON routes
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER routes_no_update BEFORE UPDATE ON routes
BEGIN SELECT RAISE(ABORT,'immutable routes'); END;
CREATE TRIGGER routes_no_delete BEFORE DELETE ON routes
BEGIN SELECT RAISE(ABORT,'immutable routes'); END;
CREATE TRIGGER field_bindings_seal BEFORE INSERT ON field_bindings
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER field_bindings_no_update BEFORE UPDATE ON field_bindings
BEGIN SELECT RAISE(ABORT,'immutable field_bindings'); END;
CREATE TRIGGER field_bindings_no_delete BEFORE DELETE ON field_bindings
BEGIN SELECT RAISE(ABORT,'immutable field_bindings'); END;
CREATE TRIGGER revision_grants_seal BEFORE INSERT ON revision_grants
WHEN EXISTS (SELECT 1 FROM releases WHERE rev=NEW.rev)
BEGIN SELECT RAISE(ABORT,'sealed revision'); END;
CREATE TRIGGER revision_grants_no_update BEFORE UPDATE ON revision_grants
BEGIN SELECT RAISE(ABORT,'immutable revision_grants'); END;
CREATE TRIGGER revision_grants_no_delete BEFORE DELETE ON revision_grants
BEGIN SELECT RAISE(ABORT,'immutable revision_grants'); END;

PRAGMA application_id = 1463895619;
PRAGMA user_version = 1;
COMMIT;
