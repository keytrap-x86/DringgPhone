import base64
import concurrent.futures
import hashlib
import os
import tempfile
import unittest
from dataclasses import replace
from pathlib import Path

from cryptography.hazmat.primitives import hashes, serialization
from cryptography.hazmat.primitives.asymmetric import ec

from enrollment import DeviceEnrollment, EnrollmentLimits, signing_payload
from errors import GatewayError
from registry import Limits, Registry
from validation import ProviderValidator


def encode(value):
    return base64.urlsafe_b64encode(value).decode().rstrip("=")


class EnrollmentTest(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory()
        self.database = str(Path(self.directory.name) / "registry.sqlite")
        self.storage_key = os.urandom(32)
        self.now = 1700000000
        self.registry = self.open_registry()
        self.enrollment = DeviceEnrollment(self.registry)

    def tearDown(self):
        self.registry.close()
        self.directory.cleanup()

    def open_registry(self, **kwargs):
        return Registry(self.database, self.storage_key, sip_host="phone.dringg.com", clock=lambda: self.now, **kwargs)

    def identity(self, *, key=None, bearer=None, **overrides):
        key = key or ec.generate_private_key(ec.SECP256R1())
        bearer = bearer or "dpi_" + encode(os.urandom(32))
        public = key.public_key().public_bytes(serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
        body = {"public_key": encode(public), "client_nonce": encode(os.urandom(32)),
                "bearer_hash": hashlib.sha256(bearer.encode()).hexdigest(), "installation_name": "Android"}
        body.update(overrides)
        return key, bearer, body

    def proof(self, key, body, challenge, **overrides):
        values = {"challenge_id": challenge["challenge_id"], "nonce": challenge["nonce"],
                  "key_fingerprint": hashlib.sha256(base64.urlsafe_b64decode(body["public_key"] + "==")).hexdigest(),
                  "client_nonce": body["client_nonce"], "bearer_hash": body["bearer_hash"]}
        values.update(overrides)
        return {"challenge_id": challenge["challenge_id"],
                "signature": encode(key.sign(signing_payload(**values), ec.ECDSA(hashes.SHA256())))}

    def enroll(self, *, peer="203.0.113.10", enrollment=None, identity=None):
        enrollment = enrollment or self.enrollment
        key, bearer, body = identity or self.identity()
        challenge = enrollment.begin(body, peer=peer)
        proof = self.proof(key, body, challenge)
        result = enrollment.complete(proof, peer=peer)
        return result, bearer, body, key, challenge, proof

    def count(self, table):
        return self.registry._db.execute("SELECT COUNT(*) FROM " + table).fetchone()[0]

    def error(self, status, action):
        with self.assertRaises(GatewayError) as caught:
            action()
        self.assertEqual(status, caught.exception.status)
        return caught.exception.code

    def test_payload_is_domain_separated_with_final_lf(self):
        self.assertEqual(b"DRINGGPHONE-DEVICE-ENROLLMENT-V1\nhttps://phone.dringg.com\ndge_a\nnonce\nfingerprint\nclient\nhash\n",
                         signing_payload("dge_a", "nonce", "fingerprint", "client", "hash"))

    def test_completed_lost_reply_and_new_challenge_reuse_same_installation_without_native_work(self):
        result, bearer, body, key, challenge, proof = self.enroll()
        self.assertEqual({"installation_id", "tenant_id"}, set(result))
        self.assertEqual(result, self.enrollment.complete(proof, peer="203.0.113.10"))
        fresh = dict(body, client_nonce=encode(os.urandom(32)))
        next_challenge = self.enrollment.begin(fresh, peer="203.0.113.10")
        self.assertEqual(result, self.enrollment.complete(self.proof(key, fresh, next_challenge), peer="203.0.113.10"))
        principal = self.registry.authenticate(bearer)
        self.assertEqual(result["installation_id"], principal.installation_id)
        self.assertEqual(result["tenant_id"], principal.tenant_id)
        self.assertEqual(1, self.count("tenants"))
        self.assertEqual(1, self.count("installations"))
        self.assertEqual(0, self.count("accounts"))
        self.assertEqual(0, self.count("devices"))
        self.assertEqual({"generation": 0, "accounts": []}, self.registry.render_snapshot())
        raw = b"".join(path.read_bytes() for path in Path(self.directory.name).iterdir() if path.is_file())
        self.assertNotIn(bearer.encode(), raw)

    def test_begin_retry_returns_same_challenge_and_does_not_consume_pending_slot(self):
        _, _, body = self.identity()
        first = self.enrollment.begin(body)
        self.assertEqual(first, self.enrollment.begin(body))
        self.assertEqual(1, self.count("enrollment_challenges"))

    def test_payload_tampering_and_wrong_key_cannot_create_installation(self):
        key, _, body = self.identity()
        challenge = self.enrollment.begin(body)
        self.error(401, lambda: self.enrollment.complete(self.proof(key, body, challenge, client_nonce=encode(os.urandom(32)))) )
        self.error(401, lambda: self.enrollment.complete(self.proof(ec.generate_private_key(ec.SECP256R1()), body, challenge)))
        self.assertEqual(0, self.count("installations"))
        self.assertEqual(0, self.count("tenants"))

    def test_invalid_proof_attempt_budget_commits_and_cannot_be_reset_by_reopening(self):
        key, _, body = self.identity()
        challenge = self.enrollment.begin(body)
        bad = self.proof(ec.generate_private_key(ec.SECP256R1()), body, challenge)
        for _ in range(5):
            self.error(401, lambda: self.enrollment.complete(bad))
        other = self.open_registry()
        try:
            second = DeviceEnrollment(other)
            self.error(401, lambda: second.complete(self.proof(key, body, challenge)))
        finally:
            other.close()
        self.assertEqual(0, self.count("installations"))

    def test_expired_challenge_and_expired_completed_retry_are_rejected(self):
        key, _, body = self.identity()
        challenge = self.enrollment.begin(body)
        self.now += 120
        self.error(401, lambda: self.enrollment.complete(self.proof(key, body, challenge)))
        _, _, _, _, _, proof = self.enroll()
        self.now += 300
        self.error(401, lambda: self.enrollment.complete(proof, peer="203.0.113.10"))
        self.assertEqual(0, self.count("enrollment_challenges"))

    def test_completed_retry_requires_identical_proof_not_just_valid_key(self):
        _, _, body, key, challenge, _ = self.enroll()
        self.error(401, lambda: self.enrollment.complete(self.proof(key, body, challenge), peer="203.0.113.10"))

    def test_same_key_cannot_replace_bearer_and_other_key_cannot_adopt_existing_bearer(self):
        result, bearer, _, key, _, _ = self.enroll()
        for identity in (self.identity(key=key), self.identity(bearer=bearer)):
            next_key, _, body = identity
            challenge = self.enrollment.begin(body, peer="203.0.113.11")
            self.assertEqual("enrollment_conflict", self.error(409, lambda: self.enrollment.complete(
                self.proof(next_key, body, challenge), peer="203.0.113.11")))
        self.assertEqual(result["installation_id"], self.registry.authenticate(bearer).installation_id)
        self.assertEqual(1, self.count("installations"))

    def test_logout_cascades_keymap_and_completed_proof_and_forbids_revoked_bearer_reenrollment(self):
        _, bearer, _, key, _, proof = self.enroll()
        self.registry.revoke_bearer(bearer)
        self.assertEqual(0, self.count("enrollment_keys"))
        self.assertEqual(0, self.count("enrollment_challenges"))
        self.error(401, lambda: self.registry.authenticate(bearer))
        self.error(401, lambda: self.enrollment.complete(proof, peer="203.0.113.10"))
        _, _, body = self.identity(key=key, bearer=bearer)
        challenge = self.enrollment.begin(body, peer="203.0.113.10")
        self.assertEqual("enrollment_revoked", self.error(403, lambda: self.enrollment.complete(
            self.proof(key, body, challenge), peer="203.0.113.10")))
        self.assertEqual(0, self.count("tenants"))
        self.assertEqual(0, self.count("installations"))

    def test_reenable_after_confirmed_disconnect_reuses_key_with_a_new_private_bearer(self):
        previous, old_bearer, _, key, _, _ = self.enroll()
        self.registry.revoke_bearer(old_bearer)
        current, bearer, _, _, _, _ = self.enroll(identity=self.identity(key=key))
        self.assertNotEqual(old_bearer, bearer)
        self.assertNotEqual(previous["installation_id"], current["installation_id"])
        self.assertEqual(current["installation_id"], self.registry.authenticate(bearer).installation_id)
        self.error(401, lambda: self.registry.authenticate(old_bearer))
        self.assertEqual(1, self.count("enrollment_keys"))
        self.assertEqual(1, self.count("installations"))

    def test_per_peer_outstanding_and_global_challenge_caps_recover_after_expiry(self):
        enrollment = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), challenges=2, challenges_per_peer=1))
        enrollment.begin(self.identity()[2], peer="203.0.113.10")
        self.error(429, lambda: enrollment.begin(self.identity()[2], peer="203.0.113.10"))
        enrollment.begin(self.identity()[2], peer="203.0.113.11")
        self.error(503, lambda: enrollment.begin(self.identity()[2], peer="203.0.113.12"))
        self.now += 120
        enrollment.begin(self.identity()[2], peer="203.0.113.12")
        self.assertEqual(1, self.count("enrollment_challenges"))

    def test_daily_creation_and_tenant_caps_are_persistent_across_connections(self):
        limits = replace(EnrollmentLimits(), creations_per_peer=1)
        self.enroll(enrollment=DeviceEnrollment(self.registry, limits=limits))
        other = self.open_registry()
        try:
            second = DeviceEnrollment(other, limits=limits)
            self.error(429, lambda: self.enroll(enrollment=second))
        finally:
            other.close()
        self.registry.limits = Limits(tenants=1)
        self.error(503, lambda: self.enroll(peer="203.0.113.11"))
        self.assertEqual(1, self.count("installations"))

    def test_global_daily_creation_cap_applies_across_different_peers(self):
        enrollment = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), creations_global=1))
        self.enroll(enrollment=enrollment)
        self.error(429, lambda: self.enroll(peer="203.0.113.11", enrollment=enrollment))
        self.assertEqual(1, self.count("installations"))
        self.now += 86400
        self.enroll(peer="203.0.113.11", enrollment=enrollment)
        self.assertEqual(2, self.count("installations"))

    def test_automatically_enrolled_bearer_uses_normal_owner_scoped_account_and_push_apis(self):
        self.registry.validator = ProviderValidator(resolver=lambda host, port: ["8.8.8.8"])
        _, owner_bearer, _, _, _, _ = self.enroll()
        _, outside_bearer, _, _, _, _ = self.enroll(peer="203.0.113.11")
        owner, outsider = self.registry.authenticate(owner_bearer), self.registry.authenticate(outside_bearer)
        account = self.registry.create_account(owner, {"provider": {
            "host": "sip.example.test", "username": "synthetic", "password": "synthetic-provider-password"}})
        self.registry.register_token(owner, "Synthetic:FCM-CaseSensitive")
        self.assertEqual(["Synthetic:FCM-CaseSensitive"], [target["token"] for target in self.registry.push_targets(account["id"])])
        self.error(404, lambda: self.registry.get_account(outsider, account["id"]))
        self.assertEqual([], self.registry.list_accounts(outsider))
        self.assertEqual(0, self.count("invites"), "Normal device enrollment must not require an invitation")

    def test_ipv6_addresses_share_a_rate_bucket_for_their_64_prefix(self):
        enrollment = DeviceEnrollment(self.registry, limits=replace(EnrollmentLimits(), begin_per_peer=1))
        enrollment.begin(self.identity()[2], peer="2001:db8::1")
        self.error(429, lambda: enrollment.begin(self.identity()[2], peer="2001:db8::2"))

    def test_malformed_or_oversized_keys_nonces_hashes_and_body_keys_are_rejected(self):
        _, _, good = self.identity()
        p384 = ec.generate_private_key(ec.SECP384R1()).public_key().public_bytes(
            serialization.Encoding.DER, serialization.PublicFormat.SubjectPublicKeyInfo)
        unknown_algorithm = base64.urlsafe_b64decode(good["public_key"] + "==").replace(
            bytes.fromhex("06072a8648ce3d0201"), bytes.fromhex("06072a8648ce3d0202"))
        for changes in ({"public_key": encode(p384)}, {"public_key": encode(unknown_algorithm)}, {"public_key": "a" * 173},
                        {"public_key": good["public_key"] + "="}, {"client_nonce": encode(os.urandom(31))},
                        {"bearer_hash": "A" * 64}, {"installation_name": "name\ncontrol"}, {"extra": "rejected"}):
            self.error(400, lambda changes=changes: self.enrollment.begin(dict(good, **changes)))
        self.assertEqual(0, self.count("enrollment_challenges"))

    def test_concurrent_completion_across_connections_creates_one_installation(self):
        key, bearer, body = self.identity()
        challenge = self.enrollment.begin(body)
        proof = self.proof(key, body, challenge)
        other = self.open_registry()
        try:
            second = DeviceEnrollment(other)
            with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
                futures = [pool.submit(enrollment.complete, proof) for enrollment in (self.enrollment, second)]
                results = [future.result() for future in futures]
            self.assertEqual(results[0], results[1])
            self.assertEqual(results[0]["installation_id"], self.registry.authenticate(bearer).installation_id)
            self.assertEqual(1, self.count("tenants"))
            self.assertEqual(1, self.count("installations"))
        finally:
            other.close()


if __name__ == "__main__":
    unittest.main()
