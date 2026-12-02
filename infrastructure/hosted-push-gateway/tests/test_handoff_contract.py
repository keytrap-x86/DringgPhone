"""The shared handoff contract fixture (tests/handoff_contract.json, read by the Android and iOS decoder tests) must be what
the current gateway code answers. Regenerate with: python tests/handoff_contract_capture.py --write"""

import unittest

from tests.handoff_contract_capture import FIXTURE, capture, render


class HandoffContractFixtureTests(unittest.TestCase):
    def test_checked_in_fixture_matches_the_gateway(self):
        self.assertEqual(FIXTURE.read_text(encoding="utf-8"), render(capture()),
                         "gateway answers changed: run tests/handoff_contract_capture.py --write and re-run the client tests")


if __name__ == "__main__":
    unittest.main()
