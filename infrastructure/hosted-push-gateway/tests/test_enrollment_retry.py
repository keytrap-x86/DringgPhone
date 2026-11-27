"""Enrollment has no daily device quota; short-term abuse limits remain retryable and persistent."""
import hashlib
import http.client
import json
import os
import unittest
from dataclasses import replace
from unittest.mock import patch

import test_api as http_fixtures
import test_enrollment as fixtures
from enrollment import DeviceEnrollment, EnrollmentLimits
from errors import GatewayError
from server import Api, RateLimiter


class EnrollmentRetryTests(unittest.TestCase):
    setUp = fixtures.EnrollmentTest.setUp
    tearDown = fixtures.EnrollmentTest.tearDown
    open_registry = fixtures.EnrollmentTest.open_registry
    identity = fixtures.EnrollmentTest.identity
    proof = fixtures.EnrollmentTest.proof
    enroll = fixtures.EnrollmentTest.enroll
    count = fixtures.EnrollmentTest.count

    def test_exhausted_legacy_daily_counters_survive_restart_but_do_not_block_enrollment(self):
        peer = self.enrollment._peer("203.0.113.10")
        start = self.now // 86400 * 86400
        rows = [(hashlib.sha256(label + group + str(start).encode()).digest(), count, start + 86400)
                for label, group, count in ((b"create-peer", peer, 10), (b"create-global", b"", 10))]
        with self.registry._transaction():
            self.registry._db.executemany("INSERT INTO enrollment_rates VALUES(?,?,?)", rows)
        self.registry.close(); self.registry = self.open_registry()
        upgraded = DeviceEnrollment(self.registry)
        result, bearer, _, _, _, proof = self.enroll(enrollment=upgraded)
        self.assertEqual(result, upgraded.complete(proof, peer="203.0.113.10"))
        self.assertEqual(1, self.count("installations"))
        self.assertEqual(result["installation_id"], self.registry.authenticate(bearer).installation_id)
        for bucket, count, expires in rows:
            self.assertEqual((count, expires), tuple(self.registry._db.execute("SELECT count,expires FROM enrollment_rates WHERE bucket=?", (bucket,)).fetchone()))
        self.assertEqual((5, 20, 2), (upgraded.limits.begin_per_peer, upgraded.limits.complete_per_peer, upgraded.limits.challenges_per_peer))

    def test_more_than_ten_devices_can_enroll_from_same_peer_in_one_day(self):
        start_day = self.now // 86400
        for index in range(12):
            if index and index % 5 == 0:
                self.now += 601  # Respect the unchanged five-begins-per-ten-minute abuse limit.
            self.enroll()
        self.assertEqual(start_day, self.now // 86400)
        self.assertEqual(12, self.count("installations"))
        self.assertEqual(12, self.count("enrollment_keys"))

    def test_begin_and_complete_fixed_windows_report_their_exact_reset(self):
        single_begin = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), begin_per_peer=1))
        single_begin.begin(self.identity()[2], peer="203.0.113.1")
        with self.assertRaises(GatewayError) as begin:
            single_begin.begin(self.identity()[2], peer="203.0.113.1")
        self.assertEqual(600 - self.now % 600, begin.exception.retry_after)
        single_complete = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), complete_per_peer=1))
        _, _, _, _, _, proof = self.enroll(peer="203.0.113.2", enrollment=single_complete)
        with self.assertRaises(GatewayError) as complete:
            single_complete.complete(proof, peer="203.0.113.2")
        self.assertEqual(600 - self.now % 600, complete.exception.retry_after)

    def test_pending_slot_retry_uses_earliest_challenge_expiry(self):
        limited = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), challenges_per_peer=1))
        limited.begin(self.identity()[2], peer="203.0.113.1")
        self.now += 7
        with self.assertRaises(GatewayError) as pending:
            limited.begin(self.identity()[2], peer="203.0.113.1")
        self.assertEqual(113, pending.exception.retry_after)
        self.now += pending.exception.retry_after
        self.assertGreater(limited.begin(self.identity()[2], peer="203.0.113.1")["expires_at"], self.now)

    def test_obsolete_daily_quota_environment_setting_has_no_effect(self):
        for value in ("1", "0", "not-a-number"):
            with patch.dict(os.environ, {"DG_GATEWAY_ENROLL_CREATIONS_PER_PEER": value}):
                limits = Api(self.registry).enrollment.limits
                self.assertFalse(hasattr(limits, "creations_per_peer"))
                self.assertFalse(hasattr(limits, "creations_global"))
                self.assertEqual((5, 20, 2), (limits.begin_per_peer, limits.complete_per_peer, limits.challenges_per_peer))

    def test_sliding_request_budget_retry_is_ceiled_to_next_available_slot(self):
        now = [100.25]
        limiter = RateLimiter(clock=lambda: now[0])
        limiter.check("synthetic", 1)
        now[0] += 59.2
        with self.assertRaises(GatewayError) as limited:
            limiter.check("synthetic", 1)
        self.assertEqual(1, limited.exception.retry_after)
        now[0] = 160.25
        limiter.check("synthetic", 1)


class EnrollmentRetryHttpTests(unittest.TestCase):
    setUp = http_fixtures.ApiTest.setUp
    tearDown = http_fixtures.ApiTest.tearDown
    request = http_fixtures.ApiTest.request

    def test_twelve_real_http_proofs_same_peer_day_ignore_both_exhausted_legacy_counters(self):
        now = [1700000000]
        self.registry.clock = lambda: now[0]
        start = now[0] // 86400 * 86400
        peer = self.server.api.enrollment._peer("127.0.0.1")
        rows = [(hashlib.sha256(label + group + str(start).encode()).digest(), 10, start + 86400)
                for label, group in ((b"create-peer", peer), (b"create-global", b""))]
        with self.registry._transaction():
            self.registry._db.executemany("INSERT INTO enrollment_rates VALUES(?,?,?)", rows)
        for index in range(12):
            if index and index % 5 == 0:
                now[0] += 601
            key, _, body = fixtures.EnrollmentTest.identity(self)
            status, challenge = self.request("POST", "/v1/enrollment/begin", body)
            self.assertEqual(201, status)
            proof = fixtures.EnrollmentTest.proof(self, key, body, challenge)
            status, result = self.request("POST", "/v1/enrollment/complete", proof)
            self.assertEqual(201, status)
        self.assertEqual(start, now[0] // 86400 * 86400)
        self.assertEqual(12, self.registry._db.execute("SELECT COUNT(*) FROM installations").fetchone()[0])
        self.assertEqual(12, self.registry._db.execute("SELECT COUNT(*) FROM enrollment_keys").fetchone()[0])
        self.assertEqual((201, result), self.request("POST", "/v1/enrollment/complete", proof))
        for bucket, count, expires in rows:
            self.assertEqual((count, expires), tuple(self.registry._db.execute("SELECT count,expires FROM enrollment_rates WHERE bucket=?", (bucket,)).fetchone()))

    def test_http_429_has_numeric_actual_retry_after_and_unchanged_error_body(self):
        now = [1700000000]
        self.registry.clock = lambda: now[0]
        self.server.api.enrollment = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), begin_per_peer=1))
        _, _, body = fixtures.EnrollmentTest.identity(self)
        self.assertEqual(201, self.request("POST", "/v1/enrollment/begin", body)[0])
        _, _, next_body = fixtures.EnrollmentTest.identity(self)
        connection = http.client.HTTPConnection("127.0.0.1", self.port, timeout=3)
        try:
            connection.request("POST", "/v1/enrollment/begin", json.dumps(next_body), {"Content-Type": "application/json"})
            response = connection.getresponse()
            self.assertEqual(429, response.status)
            retry = response.getheader("Retry-After")
            self.assertTrue(retry.isdecimal())
            self.assertEqual(600 - now[0] % 600, int(retry))
            self.assertEqual({"error": "rate_limited"}, json.loads(response.read()))
            self.assertEqual("no-store", response.getheader("Cache-Control"))
        finally:
            connection.close()
        now[0] += int(retry)
        self.assertEqual(201, self.request("POST", "/v1/enrollment/begin", next_body)[0])
