import io
import os
import threading
import tempfile
import unittest

from call_worker import AgiChannel, AgiError, CallerCancelled, Contact, IncomingCallWorker, main
from push_sender import DeliveryStatus, SendResult


ACCOUNT = "acc_" + "a" * 32
ENDPOINT_A = "dgp_" + "1" * 32
ENDPOINT_B = "dgp_" + "2" * 32
INSTALL_A = "ins_" + "3" * 32
INSTALL_B = "ins_" + "4" * 32
CALL = "f2ed2c30-1234-4567-89ab-0123456789ab"


class Clock:
    def __init__(self):
        self.seconds = 0

    def now(self):
        return self.seconds


class Registry:
    def __init__(self, clock):
        self.clock = clock
        self.calls = {}
        self.endpoints = [ENDPOINT_A, ENDPOINT_B]
        self.targets = [
            {"provider": "fcm", "installation_id": INSTALL_A, "gateway_username": ENDPOINT_A, "token": "SyntheticToken_A"},
            {"provider": "fcm", "installation_id": INSTALL_B, "gateway_username": ENDPOINT_B, "token": "SyntheticToken_B"},
        ]
        self.removed = []
        self.events = []
        self.enabled = True

    def account_call_enabled(self, account):
        return self.enabled

    def master_endpoint(self, account):
        return self.endpoints[0] if self.enabled and self.endpoints else None

    def master_mode(self, account):
        return "gateway"

    def push_target_allowed(self, account, installation, endpoint, token):
        return self.enabled and any(target["installation_id"] == installation and
                                    target["gateway_username"] == endpoint and target["token"] == token
                                    for target in self.targets)

    def push_targets(self, account):
        return self.targets

    def account_device_endpoints(self, account):
        return self.endpoints

    def create_call(self, account, name, number, ttl_seconds=60, call_token=None):
        call = {"call_token": call_token or CALL, "account_id": account, "state": "pending", "caller_name": name,
                "caller_number": number, "created_at": 1000, "expires_at": 1000 + ttl_seconds}
        self.calls[call["call_token"]] = call
        self.events.append("persisted")
        return dict(call)

    def get_call(self, token):
        return self.calls.get(token)

    def end_call(self, token, reason="cancelled"):
        call = self.calls[token]
        if call["state"] != "pending":
            return False
        call["state"] = reason
        self.events.append(reason)
        return True

    def remove_push_token(self, installation, expected_token):
        self.removed.append((installation, expected_token))
        return True


class Sender:
    def __init__(self, registry, results=None):
        self.registry = registry
        self.results = results or {}
        self.sent = []
        self.lock = threading.Lock()

    def send(self, token, call, name, number, ts):
        with self.lock:
            if call not in self.registry.calls:
                raise AssertionError("push preceded persistence")
            self.sent.append((token, call, name, number, ts))
        return SendResult(self.results.get(token, DeliveryStatus.ACCEPTED))


class Channel:
    def __init__(self, clock, frames=None, outcomes=None, cancel_at=None):
        self.clock = clock
        self.frames = frames or [[]]
        self.outcomes = outcomes or ["ANSWER"]
        self.cancel_at = cancel_at
        self.dials = []
        self.hangups = 0
        self.ringing = 0
        self.wait_error = None

    def cancelled(self):
        return self.cancel_at is not None and self.clock.seconds >= self.cancel_at

    def indicate_ringing(self):
        self.ringing += 1

    def tls_contacts(self, endpoints, *, timeout):
        if timeout > 5 or timeout <= 0:
            raise AssertionError("invalid command timeout")
        result = self.frames[0]
        if len(self.frames) > 1:
            self.frames.pop(0)
        return result

    def wait(self, seconds):
        self.clock.seconds += seconds
        if self.wait_error:
            raise self.wait_error

    def dial(self, endpoints, token, ring_seconds):
        self.dials.append((endpoints, token, ring_seconds))
        return self.outcomes.pop(0)

    def hangup(self):
        self.hangups += 1

    def decline_direct_master(self):
        self.hangups += 1


class WorkerTests(unittest.TestCase):
    def setup_worker(self, frames=None, outcomes=None, cancel_at=None, results=None):
        clock = Clock()
        registry = Registry(clock)
        channel = Channel(clock, frames, outcomes, cancel_at)
        sender = Sender(registry, results)
        worker = IncomingCallWorker(registry, sender, channel, monotonic=clock.now)
        return worker, registry, sender, channel, clock

    def test_persists_then_announces_and_dials_only_master(self):
        contacts = [Contact(ENDPOINT_B, "v2"), Contact(ENDPOINT_A, "v1")]
        worker, registry, sender, channel, _ = self.setup_worker([contacts])
        fanout = threading.Event()
        send, dial = sender.send, channel.dial
        def observed_send(*args):
            result = send(*args)
            if len(sender.sent) == 1:
                fanout.set()
            return result
        def ringing_dial(*args):
            self.assertTrue(fanout.wait(1), "The master gets the announcement while the call is pending")
            return dial(*args)
        sender.send, channel.dial = observed_send, ringing_dial
        result = worker.run(ACCOUNT, "Alice", "+33123")
        self.assertEqual("answered", result.state)
        self.assertEqual("answered", registry.calls[CALL]["state"])
        self.assertEqual({"SyntheticToken_A"}, {sent[0] for sent in sender.sent})
        self.assertTrue(all(sent[1] == CALL and sent[4] == 1000 for sent in sender.sent))
        self.assertEqual([([ENDPOINT_A], CALL, 45)], channel.dials)
        self.assertEqual(0, channel.hangups)
        self.assertNotIn(CALL, repr(result))

    def test_offline_account_never_creates_push_or_dial_work(self):
        worker, registry, sender, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1")]])
        registry.enabled = False
        self.assertEqual("disabled", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual({}, registry.calls)
        self.assertEqual([], sender.sent)
        self.assertEqual([], channel.dials)
        self.assertEqual(0, channel.ringing)
        self.assertEqual(1, channel.hangups)

    def test_queued_push_rechecks_pause_rotation_and_terminal_call(self):
        for change in ("paused", "rotated", "ended"):
            worker, registry, sender, _, _ = self.setup_worker()
            call = registry.create_call(ACCOUNT, "A", "1")
            target = dict(registry.targets[0])
            if change == "paused":
                registry.enabled = False
            elif change == "rotated":
                registry.targets[0]["token"] = "NewSyntheticToken"
            else:
                registry.end_call(CALL, "ended")
            worker._push(target, call)
            self.assertEqual([], sender.sent, change)

    def test_pause_during_native_contact_lookup_prevents_new_dial(self):
        worker, registry, _, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1")]])
        lookup = channel.tls_contacts
        def paused_lookup(*args, **kwargs):
            result = lookup(*args, **kwargs)
            registry.enabled = False
            return result
        channel.tls_contacts = paused_lookup
        self.assertEqual("cancelled", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual([], channel.dials)

    def test_revoked_device_during_lookup_is_removed_from_parallel_dial(self):
        worker, registry, _, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1"), Contact(ENDPOINT_B, "v1")]])
        lookup = channel.tls_contacts
        def revoked_lookup(*args, **kwargs):
            result = lookup(*args, **kwargs)
            registry.endpoints = [ENDPOINT_B]
            registry.targets = [registry.targets[1]]
            return result
        channel.tls_contacts = revoked_lookup
        self.assertEqual("answered", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual([([ENDPOINT_B], CALL, 45)], channel.dials)

    def test_desktop_appearing_during_phone_wake_prevents_phone_dial(self):
        worker, registry, _, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1")], [Contact(ENDPOINT_B, "v1")]])
        winner = [ENDPOINT_A]
        registry.master_endpoint = lambda account: winner[0]
        lookup = channel.tls_contacts
        def pc_connected(*args, **kwargs):
            result = lookup(*args, **kwargs)
            winner[0] = ENDPOINT_B
            return result
        channel.tls_contacts = pc_connected
        self.assertEqual("answered", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual([([ENDPOINT_B], CALL, 45)], channel.dials)

    def test_desktop_master_suppresses_phone_push_even_with_phone_contact(self):
        worker, registry, sender, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1"), Contact(ENDPOINT_B, "v1")]])
        registry.master_endpoint = lambda account: ENDPOINT_B
        sent = threading.Event()
        send, dial = sender.send, channel.dial
        def observed_send(*args):
            result = send(*args)
            sent.set()
            return result
        def ringing_dial(*args):
            self.assertTrue(sent.wait(1))
            return dial(*args)
        sender.send, channel.dial = observed_send, ringing_dial
        self.assertEqual("answered", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual(["SyntheticToken_B"], [item[0] for item in sender.sent])
        self.assertEqual([([ENDPOINT_B], CALL, 45)], channel.dials)

    def test_queued_phone_push_is_discarded_after_computer_becomes_master(self):
        worker, registry, sender, _, _ = self.setup_worker()
        call = registry.create_call(ACCOUNT, "A", "1")
        registry.master_endpoint = lambda account: ENDPOINT_B
        worker._push(dict(registry.targets[0]), call)
        self.assertEqual([], sender.sent)

    def test_direct_computer_appearing_while_waking_stops_hosted_leg(self):
        worker, registry, _, channel, _ = self.setup_worker([[Contact(ENDPOINT_A, "v1")]])
        direct = [False]
        registry.master_mode = lambda account: "direct" if direct[0] else "gateway"
        lookup = channel.tls_contacts
        def pc_registered(*args, **kwargs):
            direct[0] = True
            return lookup(*args, **kwargs)
        channel.tls_contacts = pc_registered
        self.assertEqual("ended", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual([], channel.dials)

    def test_cancellation_during_wait_clears_pending_and_never_dials(self):
        worker, registry, _, channel, clock = self.setup_worker(cancel_at=0.5)
        result = worker.run(ACCOUNT, "A", "1")
        self.assertEqual("cancelled", result.state)
        self.assertEqual("cancelled", registry.calls[CALL]["state"])
        self.assertEqual([], channel.dials)
        self.assertLessEqual(clock.seconds, 0.5)
        self.assertEqual(0, channel.hangups)

    def test_agi_hangup_exception_clears_call_before_sender_finishes(self):
        worker, registry, sender, channel, _ = self.setup_worker()
        started, ended = threading.Event(), threading.Event()
        def send(*args):
            started.set()
            if not ended.wait(2):
                raise AssertionError("pending call was not cancelled before fanout joined")
            return SendResult(DeliveryStatus.ACCEPTED)
        sender.send = send
        original_end = registry.end_call
        def end(token, reason="cancelled"):
            result = original_end(token, reason)
            if reason == "cancelled":
                ended.set()
            return result
        registry.end_call = end
        channel.wait_error = CallerCancelled()
        self.assertEqual("cancelled", worker.run(ACCOUNT, "A", "1").state)
        self.assertTrue(ended.is_set())

    def test_no_contact_expires_at_fifteen_seconds_and_releases_channel(self):
        worker, registry, _, channel, clock = self.setup_worker()
        self.assertEqual("expired", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual(15, clock.seconds)
        self.assertEqual("expired", registry.calls[CALL]["state"])
        self.assertEqual([], channel.dials)
        self.assertEqual(1, channel.hangups)

    def test_stale_contact_is_not_redialled_until_registration_changes(self):
        old = [Contact(ENDPOINT_A, "old")]
        new = [Contact(ENDPOINT_A, "new")]
        worker, _, _, channel, _ = self.setup_worker([old, old, old, new], ["CHANUNAVAIL", "ANSWER"])
        self.assertEqual("answered", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual(2, len(channel.dials))

    def test_duplicate_call_is_never_repushed_or_dialled_and_other_account_is_refused(self):
        worker, registry, sender, channel, _ = self.setup_worker()
        registry.create_call(ACCOUNT, "A", "1", call_token=CALL)
        self.assertEqual("duplicate", worker.run(ACCOUNT, "A", "1", call_token=CALL).state)
        self.assertEqual([], sender.sent)
        self.assertEqual([], channel.dials)
        with self.assertRaises(ValueError):
            worker.run("acc_" + "b" * 32, "A", "1", call_token=CALL)

    def test_only_unregistered_removes_token_with_compare_and_delete_contract(self):
        contacts = [[Contact(ENDPOINT_A, "v1")]]
        worker, registry, _, _, _ = self.setup_worker(contacts, results={"SyntheticToken_A": DeliveryStatus.UNREGISTERED, "SyntheticToken_B": DeliveryStatus.FAILED})
        worker.run(ACCOUNT, "A", "1")
        self.assertEqual([(INSTALL_A, "SyntheticToken_A")], registry.removed)

    def test_unexpected_endpoint_and_argument_injection_fail_closed(self):
        worker, registry, _, channel, _ = self.setup_worker([[Contact("dgp_" + "f" * 32, "v1")]])
        self.assertEqual("failed", worker.run(ACCOUNT, "A", "1").state)
        self.assertEqual([], channel.dials)
        worker, registry, _, channel, _ = self.setup_worker()
        for account in [ACCOUNT + "\nEXEC System bad", "../../account", "acc_not_hex"]:
            with self.assertRaises(ValueError):
                worker.run(account, "A", "1")
        registry.endpoints = [ENDPOINT_A + ",45,System(bad)"]
        with self.assertRaises(ValueError):
            worker.run(ACCOUNT, "A", "1")
        worker, registry, sender, _, _ = self.setup_worker()
        registry.targets[0]["gateway_username"] = "dgp_" + "f" * 32
        with self.assertRaises(ValueError):
            worker.run(ACCOUNT, "A", "1")
        self.assertEqual([], sender.sent)

    def test_real_registry_contract_preserves_rotated_token_on_late_unregistered(self):
        from registry import Registry as SqliteRegistry
        from validation import ProviderValidator
        clock = Clock()
        with tempfile.TemporaryDirectory() as directory:
            registry = SqliteRegistry(directory + "/registry.sqlite", b"\x42" * 32, sip_host="sip.example.com",
                                      clock=lambda: 1000, validator=ProviderValidator(resolver=lambda host, port: ["8.8.8.8"]))
            try:
                enrollment = registry.enroll(registry.create_invite())
                principal = registry.authenticate(enrollment["bearer"])
                account = registry.create_account(principal, {"provider": {"host": "pbx.example.com", "username": "1003", "password": "synthetic-password"}})
                registry.register_token(principal, "SyntheticOriginalToken")
                endpoint = account["gateway"]["username"]
                class RotatedTokenSender:
                    def send(self, token, call, *args):
                        self_test.assertIsNotNone(registry.get_call(call))
                        registry.register_token(principal, "SyntheticRotatedToken")
                        return SendResult(DeliveryStatus.UNREGISTERED)
                self_test = self
                channel = Channel(clock, [[Contact(endpoint, "current")]])
                result = IncomingCallWorker(registry, RotatedTokenSender(), channel, monotonic=clock.now).run(account["id"], "😀" * 100, "\x00Alice\nSmith")
                self.assertEqual("answered", result.state)
                self.assertEqual("answered", registry.get_call(result.call_token)["state"])
                self.assertLessEqual(len(registry.get_call(result.call_token)["caller_name"].encode()), 256)
                self.assertEqual("SyntheticRotatedToken", registry.push_targets(account["id"])[0]["token"])
            finally:
                registry.close()


class AgiTests(unittest.TestCase):
    def channel(self, responses):
        read_fd, write_fd = os.pipe()
        os.write(write_fd, responses.encode())
        os.close(write_fd)
        self.addCleanup(os.close, read_fd)
        output = io.StringIO()
        return AgiChannel(input_fd=read_fd, output=output), output

    def test_direct_master_releases_only_gateway_branch_with_no_answer_cause(self):
        channel, output = self.channel("200 result=-1\n")
        channel.decline_direct_master()
        self.assertEqual('EXEC Hangup "19"\n', output.getvalue())

    def test_contact_is_only_a_tls_eligibility_check_never_a_dial_argument(self):
        # Commas/options inside a registered Contact must never reach EXEC Dial.
        raw = f"PJSIP/{ENDPOINT_A}/sip:user@203.0.113.1:50123;transport=TLS;bad=,System(attacker)"
        channel, output = self.channel(f"200 result=1 ({raw})\n200 result=0\n200 result=1 (ANSWER)\n")
        contacts = channel.tls_contacts([ENDPOINT_A], timeout=5)
        self.assertEqual([ENDPOINT_A], [contact.endpoint for contact in contacts])
        self.assertEqual("ANSWER", channel.dial([ENDPOINT_A], CALL, 45))
        commands = output.getvalue()
        self.assertIn(f'GET FULL VARIABLE "${{PJSIP_DIAL_CONTACTS({ENDPOINT_A})}}"', commands)
        self.assertNotIn("attacker", commands)
        self.assertNotIn("203.0.113.1", commands)
        self.assertIn(f"PJSIP/{ENDPOINT_A},45,b(dringg-hosted-call-token^s^1({CALL}))", commands)
        self.assertNotIn("EXEC System", commands)

    def test_non_tls_or_mismatched_contact_is_never_eligible(self):
        for raw in [f"PJSIP/{ENDPOINT_A}/sip:u@203.0.113.1;transport=UDP", f"PJSIP/{ENDPOINT_A}/sips:u@203.0.113.1;transport=UDP", f"PJSIP/{ENDPOINT_B}/sip:u@203.0.113.1;transport=TLS", f"PJSIP/{ENDPOINT_A}/sip:u@203.0.113.1;transport=TLS&other"]:
            channel, _ = self.channel(f"200 result=1 ({raw})\n")
            self.assertEqual([], channel.tls_contacts([ENDPOINT_A], timeout=5))

    def test_agi_eof_and_negative_result_cancel_without_logging_response(self):
        for response in ["", "200 result=-1\n", "511 Command Not Permitted on a dead channel\n"]:
            channel, _ = self.channel(response)
            with self.assertRaises(CallerCancelled):
                channel.wait(0.25)
            self.assertTrue(channel.cancelled())

    def test_missing_agi_application_is_failure_rather_than_caller_cancellation(self):
        channel, _ = self.channel("200 result=-2\n")
        with self.assertRaises(AgiError):
            channel.indicate_ringing()
        self.assertFalse(channel.cancelled())

    def test_dial_and_cli_reject_untrusted_identifiers_before_writing_commands(self):
        channel, output = self.channel("")
        for endpoint, token in [(ENDPOINT_A + ",System(x)", CALL), (ENDPOINT_A, CALL + "\nEXEC System x")]:
            with self.assertRaises((ValueError, AgiError)):
                channel.dial([endpoint], token, 45)
        self.assertEqual("", output.getvalue())
        self.assertEqual(2, main([ACCOUNT, "unexpected-secret"]))
        self.assertEqual(2, main(["acc_invalid"]))


if __name__ == "__main__":
    unittest.main()
