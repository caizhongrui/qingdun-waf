"""SQLite v1 contract tests. No real service, secrets or network traffic."""
import json
import sqlite3
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MIGRATIONS = ROOT / 'internal/storage/sqlite/migrations'
H = 'a' * 64
B = 'b' * 64


def create(name, path=':memory:'):
    db = sqlite3.connect(path, isolation_level=None)
    db.executescript((MIGRATIONS / name / '0001_init.sql').read_text(encoding='utf8'))
    return db


def insert(db, table, **values):
    cols = ','.join(values)
    slots = ','.join('?' for _ in values)
    db.execute(f'INSERT INTO {table}({cols}) VALUES({slots})', tuple(values.values()))


class SchemaTest(unittest.TestCase):
    def setUp(self):
        self.c = create('config')
        self.e = create('events')
        self.addCleanup(self.c.close)
        self.addCleanup(self.e.close)
        self.c.executescript(f"""
        INSERT INTO rule_bundles VALUES('b','3.8.1','4.25.2','test','{H}','{B}','bundle1');
        INSERT INTO rule_catalog VALUES('b',10002,'content',1),('b',949110,'score',0);
        INSERT INTO route_keys VALUES('a','post','/articles');
        """)

    def tearDown(self):
        for db in (self.c, self.e):
            self.assertEqual(db.execute('PRAGMA integrity_check').fetchone(), ('ok',))
            self.assertEqual(db.execute('PRAGMA foreign_key_check').fetchall(), [])

    def candidate(self, n, parent=None, action='publish', source=None, binding=H, block=False):
        c = self.c
        insert(c, 'revisions', rev=n, parent_rev=parent, action=action, source_rev=source,
               bundle_id='b', config_hash=H, created_ms=n)
        c.execute("INSERT INTO listeners VALUES(?,'l','127.0.0.1',9080,'proxy',NULL,?)",
                  (n, json.dumps(['127.0.0.1/32'])))
        insert(c, 'origins', rev=n, origin_id='o', scheme='http', host='127.0.0.1', port=8080)
        c.execute("INSERT INTO sites VALUES(?,'a','l','app.example.org','o',NULL)", (n,))
        insert(c, 'policies', rev=n, site_id='a', template_version='api1',
               methods='["GET","POST"]', media_types='["application/json"]',
               max_body_bytes=1024, rule_mode='block' if block else 'observe',
               rate_mode='block', rate_rps=5, burst=10, response_format='json', policy_hash=H)
        insert(c, 'routes', rev=n, site_id='a', route_id='post', path='/articles', policy_hash=B)
        c.execute("INSERT INTO field_bindings VALUES(?,'a','post','POST','application/json','json','body',?)",
                  (n, binding))

    def seal(self, n, epoch=0):
        self.c.execute("INSERT INTO commands VALUES(?,'operator','publish',?,?,?)",
                       (str(n), H, str(n), n))
        self.c.execute('INSERT INTO releases VALUES(?,?,?,?,?)', (n, str(n), epoch, H, n))

    def confirm(self, n):
        result = self.c.execute('UPDATE node_state SET stable_rev=? WHERE singleton=1 AND target_rev=? '
                                'AND stable_rev IS NOT target_rev', (n, n))
        self.assertEqual(result.rowcount, 1)

    def head(self):
        return self.c.execute('SELECT target_rev,stable_rev FROM node_state').fetchone()

    def approve(self, gid='E7', rule=10002, start=10, end=100):
        cid = 'case-' + gid
        insert(self.c, 'review_cases', case_id=cid, rev=1, site_id='a', route_id='post',
               method='POST', media_type='application/json', request_id='request1',
               category='content', rule_id=rule, field_source='json', field_alias='body',
               group_hash=H, owner='editor', status='false_positive', evidence='verified',
               hits=1, first_ms=1, last_ms=1, edit_no=1)
        insert(self.c, 'grants', grant_id=gid, kind='exception', basis_rev=1, site_id='a',
               route_id='post', owner='editor', approver='admin', reason='article review',
               starts_ms=start, expires_ms=end, case_id=cid, bundle_id='b', rule_id=rule,
               method='POST', media_type='application/json', field_source='json',
               field_alias='body', validation_hash=H)

    def test_identity_and_wal_reopen(self):
        with tempfile.TemporaryDirectory() as tmp:
            for name, tag in [('config', b'WAFC'), ('events', b'WAFE')]:
                path = Path(tmp) / (name + '.db')
                db = create(name, path)
                self.assertEqual(db.execute('PRAGMA journal_mode=WAL').fetchone(), ('wal',))
                db.close()
                db = sqlite3.connect(path)
                try:
                    self.assertEqual(db.execute('PRAGMA user_version').fetchone(), (1,))
                    self.assertEqual(db.execute('PRAGMA application_id').fetchone(),
                                     (int.from_bytes(tag, 'big'),))
                    self.assertEqual(db.execute('PRAGMA journal_mode').fetchone(), ('wal',))
                finally:
                    db.close()

    def test_same_revision_and_route_scope(self):
        self.candidate(1)
        c = self.c
        c.execute("INSERT INTO revisions VALUES(2,1,'publish',NULL,'b',?,2)", (H,))
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute("INSERT INTO sites VALUES(2,'a','l','other.example.org','o',NULL)")
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute("INSERT INTO sites VALUES(1,'z','l','APP.EXAMPLE.ORG','o',NULL)")
        c.execute("INSERT INTO route_keys VALUES('a','edit','/edit')")
        for extra in [dict(path='/other'), dict(max_body_bytes=1025), dict(methods='[]'),
                      dict(rule_mode='block'), dict(rate_mode='block')]:
            values = dict(rev=1, site_id='a', route_id='edit', path='/edit', policy_hash=H)
            with self.assertRaises(sqlite3.IntegrityError):
                insert(c, 'routes', **(values | extra))
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute("INSERT INTO field_bindings VALUES(1,'a','post','PUT','application/json','json','body',?)", (H,))

    def test_release_atomicity_and_sealing(self):
        c = self.c
        c.execute('BEGIN IMMEDIATE')
        self.candidate(1)
        self.seal(1)
        self.assertEqual(self.head(), (1, None))
        c.rollback()
        self.assertEqual(self.head(), (None, None))
        self.assertEqual(c.execute('SELECT count(*) FROM audit_log').fetchone(), (0,))
        self.candidate(1)
        self.seal(1)
        for sql in ["DELETE FROM releases", "DELETE FROM audit_log", "UPDATE policies SET rate_mode='off'",
                    "INSERT INTO origins(rev,origin_id,scheme,host,port) VALUES(1,'new','http','localhost',80)",
                    "INSERT OR REPLACE INTO revisions SELECT * FROM revisions"]:
            with self.assertRaises(sqlite3.IntegrityError):
                c.execute(sql)
        self.confirm(1)
        self.assertEqual(self.head(), (1, 1))
        self.assertEqual(c.execute('SELECT step FROM audit_log ORDER BY audit_id').fetchall(),
                         [('committed',), ('confirmed',)])

    def test_stale_release_and_idempotency(self):
        self.candidate(1)
        self.seal(1)
        self.candidate(2, 1)
        with self.assertRaises(sqlite3.IntegrityError):
            self.seal(2)  # confirmation pending
        self.confirm(1)
        self.candidate(3)
        with self.assertRaises(sqlite3.IntegrityError):
            self.seal(3)  # stale parent
        with self.assertRaises(sqlite3.IntegrityError):
            self.c.execute("INSERT INTO commands SELECT * FROM commands WHERE command_id='1'")
        self.assertEqual(self.head(), (1, 1))

    def test_first_site_must_observe(self):
        self.candidate(1, block=True)
        with self.assertRaisesRegex(sqlite3.IntegrityError, 'requires observation'):
            self.seal(1)
        self.assertEqual(self.head(), (None, None))

    def test_recovery_uses_stable_revision(self):
        self.candidate(1)
        self.seal(1)
        self.confirm(1)
        self.candidate(2, 1)
        self.seal(2)
        self.assertEqual(self.head(), (2, 1))
        self.candidate(3, 2, 'recover', 2)
        with self.assertRaises(sqlite3.IntegrityError):
            self.seal(3)
        self.candidate(4, 2, 'recover', 1)
        self.seal(4)
        self.confirm(4)
        self.assertEqual(self.head(), (4, 4))

    def test_minute_stats_monotonic_samples(self):
        sql = """
        INSERT INTO minute_stats VALUES(60000,'worker1',1,'a','post',?,?,?,0,0,0,0,0,0,0,0,?,0)
        ON CONFLICT DO UPDATE SET total=excluded.total,forwarded=excluded.forwarded,
            sample_no=excluded.sample_no WHERE excluded.sample_no>minute_stats.sample_no
        """
        for seq, total in [(1, 10), (2, 20), (2, 20), (1, 10)]:
            self.e.execute(sql, (H, seq, total, total))
        with self.assertRaises(sqlite3.IntegrityError):
            self.e.execute(sql, (H, 3, 1, 2))
        self.assertEqual(self.e.execute('SELECT sample_no,total FROM minute_stats').fetchall(), [(2, 20)])

    def test_exception_scope_time_and_role(self):
        self.candidate(1)
        self.seal(1)
        self.confirm(1)
        with self.assertRaises(sqlite3.IntegrityError):
            self.approve('score', rule=949110)
        self.approve()
        self.approve('overlap', start=99)
        self.approve('next', start=100, end=110)
        self.candidate(2, 1)
        self.c.execute("INSERT INTO revision_grants VALUES(2,'E7')")
        with self.assertRaises(sqlite3.IntegrityError):
            self.c.execute("INSERT INTO revision_grants VALUES(2,'overlap')")
        self.c.execute("INSERT INTO revision_grants VALUES(2,'next')")
        self.candidate(3, 1, binding=B)
        with self.assertRaises(sqlite3.IntegrityError):
            self.c.execute("INSERT INTO revision_grants VALUES(3,'E7')")
        with self.assertRaises(sqlite3.IntegrityError):
            self.c.execute("UPDATE review_cases SET status='open',edit_no=2")

    def test_revocation_survives_rollback(self):
        c = self.c
        self.candidate(1)
        self.seal(1)
        self.confirm(1)
        self.approve()
        self.candidate(2, 1)
        c.execute("INSERT INTO revision_grants VALUES(2,'E7')")
        self.seal(2)
        self.confirm(2)
        self.candidate(3, 2, 'revoke')
        c.execute('BEGIN IMMEDIATE')
        c.execute("INSERT INTO commands VALUES('revoke','admin','revoke',?,'3',3)", (H,))
        c.execute("INSERT INTO grant_revocations(grant_id,command_id,revoked_ms,reason) VALUES('E7','revoke',3,'fixed')")
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute("INSERT INTO releases VALUES(3,'revoke',0,?,3)", (H,))
        c.execute("INSERT INTO releases VALUES(3,'revoke',1,?,3)", (H,))
        c.commit()
        self.confirm(3)
        self.candidate(4, 3, 'rollback', 2)
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute("INSERT INTO revision_grants VALUES(4,'E7')")
        with self.assertRaises(sqlite3.IntegrityError):
            c.execute('DELETE FROM grant_revocations')
        self.seal(4, epoch=1)
        self.confirm(4)
        self.assertEqual(self.head(), (4, 4))

    def test_observation_does_not_edit_rate(self):
        self.candidate(1)
        self.seal(1)
        self.confirm(1)
        self.candidate(2, 1, block=True)
        insert(self.c, 'grants', grant_id='tmp', kind='observation', basis_rev=2, site_id='a',
               owner='ops', approver='ops', reason='review', starts_ms=1, expires_ms=10)
        self.c.execute("INSERT INTO revision_grants VALUES(2,'tmp')")
        self.seal(2)
        self.assertEqual(self.c.execute('SELECT rate_mode FROM policies WHERE rev=2').fetchone(), ('block',))

    @staticmethod
    def decision():
        return dict(request_id='request1', started_ms=1, duration_us=250, rev=1,
                    site_id='a', route_id='post', method='POST', media_type='application/json',
                    policy_hash=H, rule_mode='observe', rate_mode='block', hard_check='passed',
                    rate_result='within', coverage='complete', stage='evaluation', advice='deny',
                    interrupt_rule=949110, action='forward', sent_status=403, origin_status=403,
                    outcome='upstream', reason_code='would_block')

    def test_event_expiry_preserves_case(self):
        self.candidate(1)
        d = self.decision()
        e = self.e
        insert(e, 'decisions', **d)
        with self.assertRaises(sqlite3.IntegrityError):
            insert(e, 'decisions', **d)
        for ordinal in (1, 2):
            insert(e, 'findings', request_id='request1', ordinal=ordinal, category='content',
                   reason_code='review', rule_id=10001+ordinal)
        e.execute("INSERT INTO decision_grants VALUES('request1','temp','selected')")
        self.approve()
        e.execute('DELETE FROM decisions')
        for table in ('findings', 'decision_grants'):
            self.assertEqual(e.execute(f'SELECT count(*) FROM {table}').fetchone(), (0,))
        self.assertEqual(self.c.execute('SELECT count(*) FROM review_cases').fetchone(), (1,))

    def test_decision_consistency(self):
        d = self.decision()
        for change in [dict(coverage='partial', advice='none'), dict(rule_mode='block'),
                       dict(rate_result='limited'), dict(origin_status=None), dict(hard_check='failed')]:
            with self.assertRaises(sqlite3.IntegrityError):
                insert(self.e, 'decisions', **(d | change))
        d.update(coverage='not_run', stage='rate', hard_check='not_run', advice='none',
                 action='limit', interrupt_rule=None, outcome='local', rate_result='limited',
                 local_status=429, sent_status=429, origin_status=None, reason_code='limited')
        insert(self.e, 'decisions', **d)
        d.update(request_id='r2', stage='input', hard_check='rejected', rate_mode='observe',
                 rate_result='would_limit', action='reject', local_status=400, sent_status=400,
                 reason_code='invalid_input')
        insert(self.e, 'decisions', **d)


if __name__ == '__main__':
    unittest.main()
