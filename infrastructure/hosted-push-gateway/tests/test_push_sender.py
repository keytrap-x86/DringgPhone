import base64
import json
from pathlib import Path
import tempfile
import unittest
from urllib.parse import parse_qs

from push_sender import (
    CredentialError, DeliveryStatus, FCM_SCOPE, FcmSender, HttpResponse,
    OAUTH_URL, ServiceAccountTokenProvider,
)


CALL = "f2ed2c30-1234-4567-89ab-0123456789ab"
DEVICE = "Synthetic_FCM:Case-Sensitive.Token"


class FakeTokens:
    def __init__(self):
        self.invalidations = 0
        self.reads = 0

    def get_token(self, *, timeout=5):
        self.reads += 1
        return "synthetic-oauth-token"

    def invalidate(self):
        self.invalidations += 1


class FakeTransport:
    def __init__(self, *responses):
        self.responses = list(responses) or [HttpResponse(200, b'{}')]
        self.requests = []

    def post(self, url, headers, body, *, timeout):
        self.requests.append((url, dict(headers), body, timeout))
        result = self.responses.pop(0)
        if isinstance(result, Exception):
            raise result
        return result


class SenderTests(unittest.TestCase):
    def sender(self, transport, tokens=None, clock=lambda: 1000):
        return FcmSender("dringg-phone-tests", tokens or FakeTokens(), transport=transport, clock=clock)

    def test_data_only_high_priority_short_ttl_and_unchanged_device_token(self):
        transport = FakeTransport()
        result = self.sender(transport).send(DEVICE, CALL, "Alice", "+331234", 1000)
        self.assertEqual(DeliveryStatus.ACCEPTED, result.status)
        url, headers, body, timeout = transport.requests[0]
        self.assertEqual("https://fcm.googleapis.com/v1/projects/dringg-phone-tests/messages:send", url)
        self.assertGreater(timeout, 0)
        self.assertLessEqual(timeout, 5)
        self.assertEqual("Bearer synthetic-oauth-token", headers["Authorization"])
        message = json.loads(body)["message"]
        self.assertEqual(DEVICE, message["token"])
        self.assertEqual({"priority": "HIGH", "ttl": "30s"}, message["android"])
        self.assertEqual({"call_token": CALL, "caller_name": "Alice", "caller_number": "+331234", "ts": "1000"}, message["data"])
        self.assertNotIn("notification", message)
        self.assertNotIn(DEVICE, repr(result))
        self.assertNotIn("synthetic-oauth-token", repr(result))

    def test_timestamp_expiry_and_future_timestamp_do_not_send(self):
        for now, stamp in [(1030, 1000), (1000, 1006)]:
            transport = FakeTransport()
            tokens = FakeTokens()
            self.assertEqual(DeliveryStatus.EXPIRED, self.sender(transport, tokens, lambda: now).send(DEVICE, CALL, "A", "1", stamp).status)
            self.assertEqual([], transport.requests)
            self.assertEqual(0, tokens.reads)
        transport = FakeTransport()
        self.sender(transport, clock=lambda: 1010).send(DEVICE, CALL, "A", "1", 1000)
        self.assertEqual("20s", json.loads(transport.requests[0][2])["message"]["android"]["ttl"])

    def test_call_and_registration_identifiers_are_validated_before_authorization(self):
        transport = FakeTransport()
        sender = self.sender(transport)
        for device, call in [("a;other=value", CALL), ("a\nHeader", CALL), ("t" * 513, CALL), (DEVICE, CALL.upper()), (DEVICE, "bad")]:
            with self.assertRaises(ValueError):
                sender.send(device, call, "A", "1", 1000)
        self.assertEqual([], transport.requests)

    def test_caller_text_is_bounded_and_has_no_invisible_controls(self):
        transport = FakeTransport()
        self.sender(transport).send(DEVICE, CALL, "\u202eAlice\x00\n\tSmith\u2066", "😀" * 500, 1000)
        data = json.loads(transport.requests[0][2])["message"]["data"]
        self.assertEqual("Alice Smith", data["caller_name"])
        self.assertLessEqual(len(data["caller_number"]), 100)
        self.assertEqual(256, len(data["caller_number"].encode("utf-8")))

    def test_only_explicit_unregistered_404_marks_a_token_stale(self):
        unregistered = json.dumps({"error": {"details": [{"@type": "type.googleapis.com/google.firebase.fcm.v1.FcmError", "errorCode": "UNREGISTERED"}]}}).encode()
        for response, expected in [
            (HttpResponse(404, unregistered), DeliveryStatus.UNREGISTERED),
            (HttpResponse(400, unregistered), DeliveryStatus.FAILED),
            (HttpResponse(404, b'{"error":{"status":"NOT_FOUND"}}'), DeliveryStatus.FAILED),
            (HttpResponse(400, b'{"error":{"status":"INVALID_ARGUMENT"}}'), DeliveryStatus.FAILED),
            (HttpResponse(404, b'not json'), DeliveryStatus.FAILED),
            (HttpResponse(403, b'{}'), DeliveryStatus.FAILED),
        ]:
            self.assertEqual(expected, self.sender(FakeTransport(response)).send(DEVICE, CALL, "A", "1", 1000).status)

    def test_unauthorized_refreshes_once_and_all_other_retries_are_bounded(self):
        tokens = FakeTokens()
        transport = FakeTransport(HttpResponse(401, b'{}'), HttpResponse(200, b'{}'))
        self.assertEqual(DeliveryStatus.ACCEPTED, self.sender(transport, tokens).send(DEVICE, CALL, "A", "1", 1000).status)
        self.assertEqual(1, tokens.invalidations)
        self.assertEqual(2, len(transport.requests))
        for response in [HttpResponse(401, b'{}'), HttpResponse(429, b'{}'), HttpResponse(503, b'{}'), TimeoutError("synthetic token must not escape")]:
            transport = FakeTransport(response, response)
            result = self.sender(transport).send(DEVICE, CALL, "A", "1", 1000)
            self.assertEqual(DeliveryStatus.FAILED, result.status)
            self.assertLessEqual(len(transport.requests), 2)
            if not isinstance(response, HttpResponse) or response.status != 401:
                self.assertEqual(1, len(transport.requests))
            self.assertNotIn("synthetic token must not escape", repr(result))

    def test_authorization_and_http_share_one_five_second_budget(self):
        now = [0]
        class SlowTokens(FakeTokens):
            def get_token(self, *, timeout=5):
                now[0] += 3
                return super().get_token(timeout=timeout)
        class SlowTransport(FakeTransport):
            def post(self, url, headers, body, *, timeout):
                self_test.assertLessEqual(timeout, 2)
                now[0] += 2
                return super().post(url, headers, body, timeout=timeout)
        self_test = self
        transport = SlowTransport(HttpResponse(401, b'{}'))
        sender = FcmSender("dringg-phone-tests", SlowTokens(), transport=transport, clock=lambda: 1000, monotonic=lambda: now[0])
        self.assertEqual(DeliveryStatus.FAILED, sender.send(DEVICE, CALL, "A", "1", 1000).status)
        self.assertEqual(1, len(transport.requests))


class ServiceAccountTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        from cryptography.hazmat.primitives import serialization
        from cryptography.hazmat.primitives.asymmetric import rsa
        # Ephemeral local test key only; no Google account/key is created or contacted.
        cls.key = rsa.generate_private_key(public_exponent=65537, key_size=2048)
        cls.pem = cls.key.private_bytes(serialization.Encoding.PEM, serialization.PrivateFormat.PKCS8, serialization.NoEncryption()).decode()

    def configuration(self, directory, **changes):
        config = {"type": "service_account", "client_email": "test@dringg-phone-tests.iam.gserviceaccount.com", "private_key_id": "synthetic-key-id", "private_key": self.pem, "token_uri": OAUTH_URL}
        config.update(changes)
        path = Path(directory) / "synthetic-service-account.json"
        path.touch(mode=0o600)
        path.write_text(json.dumps(config))
        return path

    def test_signed_assertion_correct_scope_cache_expiry_and_no_secret_repr(self):
        from cryptography.hazmat.primitives import hashes
        from cryptography.hazmat.primitives.asymmetric import padding
        transport = FakeTransport(HttpResponse(200, b'{"access_token":"synthetic-access","expires_in":3600}'), HttpResponse(200, b'{"access_token":"synthetic-refreshed","expires_in":3600}'))
        monotonic = [0]
        with tempfile.TemporaryDirectory() as directory:
            provider = ServiceAccountTokenProvider(self.configuration(directory), transport=transport, clock=lambda: 1000, monotonic=lambda: monotonic[0])
            self.assertEqual("synthetic-access", provider.get_token())
            self.assertEqual("synthetic-access", provider.get_token())
            self.assertEqual(1, len(transport.requests))
            url, headers, body, timeout = transport.requests[0]
            self.assertEqual(OAUTH_URL, url)
            self.assertGreater(timeout, 0)
            self.assertLessEqual(timeout, 5)
            assertion = parse_qs(body.decode())["assertion"][0].encode()
            header, payload, signature = assertion.split(b".")
            decode = lambda part: base64.urlsafe_b64decode(part + b"=" * (-len(part) % 4))
            self.key.public_key().verify(decode(signature), header + b"." + payload, padding.PKCS1v15(), hashes.SHA256())
            claims = json.loads(decode(payload))
            self.assertEqual(FCM_SCOPE, claims["scope"])
            self.assertEqual(OAUTH_URL, claims["aud"])
            self.assertEqual(3600, claims["exp"] - claims["iat"])
            self.assertNotIn("synthetic-access", repr(provider))
            self.assertNotIn(self.pem, repr(provider))
            monotonic[0] = 3541
            self.assertEqual("synthetic-refreshed", provider.get_token())

    def test_untrusted_token_uri_and_bad_key_fail_without_credential_details(self):
        with tempfile.TemporaryDirectory() as directory:
            for change in [{"token_uri": "https://attacker.example/token"}, {"private_key": "sensitive-invalid-key"}]:
                with self.assertRaises(CredentialError) as caught:
                    ServiceAccountTokenProvider(self.configuration(directory, **change))
                self.assertNotIn("sensitive-invalid-key", str(caught.exception))
                self.assertNotIn("attacker.example", str(caught.exception))

    def test_bad_oauth_response_is_generic_and_never_cached(self):
        transport = FakeTransport(HttpResponse(400, b'{"error":"sensitive-oauth-response"}'), HttpResponse(200, b'{"access_token":"valid-synthetic-token","expires_in":3600}'))
        with tempfile.TemporaryDirectory() as directory:
            provider = ServiceAccountTokenProvider(self.configuration(directory), transport=transport)
            with self.assertRaises(CredentialError) as caught:
                provider.get_token()
            self.assertNotIn("sensitive-oauth-response", str(caught.exception))
            self.assertEqual("valid-synthetic-token", provider.get_token())

    def test_service_account_file_must_be_private_and_not_a_symlink(self):
        with tempfile.TemporaryDirectory() as directory:
            path = self.configuration(directory)
            path.chmod(0o644)
            with self.assertRaises(CredentialError):
                ServiceAccountTokenProvider(path)
            path.chmod(0o600)
            link = Path(directory) / "credential-link.json"
            link.symlink_to(path)
            with self.assertRaises(CredentialError):
                ServiceAccountTokenProvider(link)


if __name__ == "__main__":
    unittest.main()
