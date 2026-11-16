import copy
import unittest
from tests.fixture_numeric_evidence import numeric_evidence, stable_startup


class NumericFixtureEvidenceTests(unittest.TestCase):
    def document(self):
        return {"version": 1, "pid": 123, "network_triggers": 1, "network_cause": 2, "path_change_mask": 4, "native_readout": 1, "native_status_complete": 1,
                "events": [[1, 5000, 1, 2, 1, 1, 2, 0, 0, 0]], "native_events": [1, 4990, 2, 1, 1, 2, 1, 0], "native_status": [[1, 2]]}

    def test_only_exact_current_process_numeric_schema_is_exported(self):
        document = self.document()
        self.assertEqual(document, numeric_evidence(document, 123))
        self.assertIsNone(numeric_evidence(document, 124))
        for key, value in (("token", "must-never-export"), ("version", True), ("pid", "123")):
            changed = copy.deepcopy(document)
            changed[key] = value
            self.assertIsNone(numeric_evidence(changed, 123))

    def test_strings_and_unbounded_rows_cannot_become_evidence(self):
        for key, value in (("events", [[1, 5000, 1, 2, 1, 1, "caller", 0, 0, 0]]),
                           ("native_events", ["token"] * 8), ("events", self.document()["events"] * 129),
                           ("native_status", [[1, "secret error text"]])):
            changed = self.document()
            changed[key] = value
            self.assertIsNone(numeric_evidence(changed, 123))

    def test_status_probe_and_native_exception_markers_remain_numeric(self):
        document = self.document()
        document["native_events"][2] = -1
        document["native_status"] = [[1, 3], [2, -100]]
        self.assertEqual(document, numeric_evidence(document, 123))

    def test_stable_incoming_requires_one_leg_no_recovery_until_ended_but_allows_later_recovery(self):
        document = self.document()
        self.assertFalse(stable_startup(document, 1, True))
        document["events"].append([2, 6000, 1, 2, 1, 1, 6, 0, 0, 0])
        document["events"].append([3, 7000, 1, 1, 1, 0, 1, 1, 2, 4])
        document["events"].append([4, 7100, 2, 2, 1, 1, 6, 1, 2, 4])
        self.assertTrue(stable_startup(document, 1, True))
        for attempts, complete in ((0, True), (2, True), (True, True), (1, False), (1, None)):
            self.assertFalse(stable_startup(document, attempts, complete))
        document["events"][1][7] = 1
        self.assertFalse(stable_startup(document, 1, True))
        document["events"][1][7] = 0
        document["events"].append([5, 5500, 1, 2, 1, 2, 2, 0, 0, 0])
        self.assertFalse(stable_startup(document, 1, True))
