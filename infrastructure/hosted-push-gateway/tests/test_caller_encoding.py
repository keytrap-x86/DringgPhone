import io
import os
import unittest
from unittest.mock import patch

from call_worker import AgiChannel, AgiError, CallerCancelled, recovered_caller_name


def header(display, uri=b"sip:1234@provider.example", quoted=True):
    name = b'"' + display + b'"' if quoted else display
    return name + b" <" + uri + b">;tag=fixture"


class CallerEncodingTests(unittest.TestCase):
    def channel(self, responses):
        read_fd, write_fd = os.pipe()
        os.write(write_fd, responses)
        os.close(write_fd)
        self.addCleanup(os.close, read_fd)
        output = io.StringIO()
        return AgiChannel(input_fd=read_fd, output=output), output

    def test_quoted_and_unquoted_legacy_names_recover_only_the_exact_current_identity(self):
        raw = b"Eug\xe8ne"
        for quoted in (True, False):
            self.assertEqual("Eugène", recovered_caller_name(header(raw, quoted=quoted), "Eug�ne", "0"))
        self.assertIsNone(recovered_caller_name(header(raw), "Custom � identity", "0"))

    def test_whole_valid_utf8_and_already_replaced_utf8_are_not_guessed(self):
        for name in ("Eugène", "東京", "Eug�ne"):
            self.assertIsNone(recovered_caller_name(header(name.encode()), name, "0"))
        channel, output = self.channel(b"")
        environment = {"agi_calleridname": "Eugène", "agi_callingpres": "0"}
        channel.recover_caller_name(environment)
        self.assertEqual("", output.getvalue())

    def test_legacy_uses_one_cp1252_encoding_including_smart_quotes_and_coincidental_utf8_pairs(self):
        raw = b"Eug\xe8ne \x93mobile\x94"
        self.assertEqual("Eugène “mobile”", recovered_caller_name(header(raw), raw.decode("utf-8", "replace"), "0"))
        raw = b"Legacy \xc3\xa8 \xe8"
        self.assertEqual("Legacy Ã¨ è", recovered_caller_name(header(raw), raw.decode("utf-8", "replace"), "0"))

    def test_privacy_anonymous_and_missing_presentation_are_unchanged(self):
        raw = header(b"Eug\xe8ne")
        for presentation in ("", "32", "64", "96", "128", "-1", "invalid", None):
            self.assertIsNone(recovered_caller_name(raw, "Eug�ne", presentation))
        for uri in (b"sip:anonymous@anonymous.invalid", b"sip:%61nonymous@provider.example", b"sip:123@anonymous.invalid"):
            self.assertIsNone(recovered_caller_name(header(b"Eug\xe8ne", uri), "Eug�ne", "0"))
        channel, output = self.channel(b"")
        environment = {"agi_calleridname": "Eug�ne", "agi_callingpres": "32"}
        channel.recover_caller_name(environment)
        self.assertEqual("", output.getvalue())

    def test_oversized_truncated_escaped_or_injected_headers_are_skipped(self):
        raw = b"A" * 77 + b"\xe8"
        self.assertIsNone(recovered_caller_name(header(raw), raw.decode("utf-8", "replace"), "0"))
        raw = b"A" * 76 + b"\xe8"
        self.assertEqual("A" * 76 + "è", recovered_caller_name(header(raw), raw.decode("utf-8", "replace"), "0"))
        for raw in (b'"Eug\xe8ne \\"mobile\\"" <sip:123@provider.example>',
                    b'"Eug\xe8ne" <sip:123@provider.example>\r\nSET VARIABLE attacker value',
                    b'"Eug\xe8ne <sip:123@provider.example>', b"x" * 4097):
            self.assertIsNone(recovered_caller_name(raw, "Eug�ne", "0"))

    def test_raw_header_recovery_sets_only_fixed_name_and_updates_metadata_after_ack(self):
        channel, output = self.channel(b"200 result=1 (" + header(b"Eug\xe8ne") + b")\n200 result=1\n")
        environment = {"agi_calleridname": "Eug�ne", "agi_callerid": "+331234", "agi_callingpres": "0"}
        channel.recover_caller_name(environment)
        self.assertEqual("Eugène", environment["agi_calleridname"])
        self.assertEqual("+331234", environment["agi_callerid"])
        self.assertEqual("0", environment["agi_callingpres"])
        self.assertEqual('GET FULL VARIABLE "${PJSIP_HEADER(read,From)}"\nSET VARIABLE "CALLERID(name)" "Eugène"\n', output.getvalue())

    def test_missing_header_and_identity_mismatch_never_send_a_set_command(self):
        for response in (b"200 result=0\n", b"200 result=1 (" + header(b"Other\xe8") + b")\n"):
            channel, output = self.channel(response)
            environment = {"agi_calleridname": "Eug�ne", "agi_callingpres": "0"}
            channel.recover_caller_name(environment)
            self.assertEqual("Eug�ne", environment["agi_calleridname"])
            self.assertNotIn("SET VARIABLE", output.getvalue())

    def test_malformed_response_hangup_and_failed_set_propagate_without_protocol_retries(self):
        cases = ((b"520 invalid response\n", AgiError), (b"200 result=-1\n", CallerCancelled),
                 (b"200 result=1 (" + header(b"Eug\xe8ne") + b")\n200 result=0\n", AgiError))
        for response, error in cases:
            channel, output = self.channel(response)
            environment = {"agi_calleridname": "Eug�ne", "agi_callingpres": "0"}
            with self.assertRaises(error):
                channel.recover_caller_name(environment)
            self.assertEqual("Eug�ne", environment["agi_calleridname"])
            self.assertEqual(1, output.getvalue().count("GET FULL VARIABLE"))

    def test_raw_read_timeout_is_not_swallowed_or_followed_by_another_command(self):
        channel, output = self.channel(b"")
        times = iter((0.0, 1.0, 6.0))
        channel._monotonic = lambda: next(times)
        environment = {"agi_calleridname": "Eug�ne", "agi_callingpres": "0"}
        with patch("call_worker.select.select", return_value=([], [], [])):
            with self.assertRaises(AgiError):
                channel.recover_caller_name(environment)
        self.assertEqual(1, len(output.getvalue().splitlines()))


if __name__ == "__main__":
    unittest.main()
