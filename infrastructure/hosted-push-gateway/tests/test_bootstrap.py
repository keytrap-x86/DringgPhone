import configparser
import re
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

from entrypoint import configuration


class BootstrapResourceTests(unittest.TestCase):
    def test_media_capacity_and_published_ipv4_ports_match_channel_limit(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            fake_lib = root / "usr/lib"
            modules = fake_lib / "test-architecture/asterisk/modules"
            modules.mkdir(parents=True)
            (modules / "res_pjsip.so").write_bytes(b"unit-test placeholder")
            certificate, key = root / "chain.pem", root / "key.pem"
            certificate.touch();key.touch()
            def filesystem_path(value):
                return fake_lib if value == "/usr/lib" else Path(value)
            with patch("entrypoint.Path", side_effect=filesystem_path):
                configuration(root / "etc", "8.8.8.8", str(certificate), str(key))
            rtp = configparser.ConfigParser()
            rtp.read(root / "etc/rtp.conf")
            start, end = rtp.getint("general", "rtpstart"), rtp.getint("general", "rtpend")
            native = (root / "etc/asterisk.conf").read_text()
            channels = int(re.search(r"^maxcalls\s*=\s*(\d+)$", native, re.M)[1])
            self.assertGreaterEqual(end - start + 1, 2 * channels)
            self.assertLessEqual(end - start + 1, 4 * channels, "Published UDP proxies must stay bounded on the small host")
            compose = (Path(__file__).resolve().parents[1] / "compose.yml").read_text()
            published = re.search(r"'0\.0\.0\.0:(\d+)-(\d+):(\d+)-(\d+)/udp'", compose)
            self.assertIsNotNone(published)
            self.assertEqual((start, end, start, end), tuple(map(int, published.groups())))
            for line in compose.splitlines():
                if re.search(r"/tcp'|/udp'", line):
                    self.assertRegex(line, r"'(?:(?:0\.0\.0\.0)|(?:127\.0\.0\.1)):", "Host bindings must be explicitly IPv4")
            self.assertIn("restart: 'no'", compose, "The gateway must wait for its systemd firewall dependency at boot")


if __name__ == "__main__":
    unittest.main()
