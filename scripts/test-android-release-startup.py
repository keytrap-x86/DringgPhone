#!/usr/bin/env python3
"""Black-box startup regression for an installed, minified, disposable Android smoke APK."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import time
import uuid
import xml.etree.ElementTree as ET


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--adb", default=os.environ.get("ADB", str(Path.home() / "Library/Android/sdk/platform-tools/adb")))
    parser.add_argument("--serial", help="ADB serial when more than one device is connected")
    args = parser.parse_args()
    package = "org.dringg.phone.smoke"
    adb = [args.adb] + (["-s", args.serial] if args.serial else [])
    remote = f"/data/local/tmp/dringg-startup-{uuid.uuid4().hex}.xml"

    def run(*command):
        return subprocess.run(adb + list(command), check=True, capture_output=True, text=True, timeout=30).stdout

    def snapshot():
        run("shell", "uiautomator", "dump", remote)
        root = ET.fromstring(run("exec-out", "cat", remote))
        if not any(node.get("package") == package for node in root.iter("node")):
            raise AssertionError("Smoke package is not visible; refusing UI interaction")
        return root

    def scroll_up(root):
        bounds = next(root.iter("node")).get("bounds", "")
        x1, y1, x2, y2 = map(int, re.findall(r"\d+", bounds))
        run("shell", "input", "swipe", str((x1 + x2) // 2), str(int(y2 * 0.7)),
            str((x1 + x2) // 2), str(int(y2 * 0.25)), "250")

    def tap_named(names):
        for _ in range(8):
            root = snapshot()
            for node in root.iter("node"):
                if node.get("package") != package:
                    continue
                if node.get("text") not in names and node.get("content-desc") not in names:
                    continue
                x1, y1, x2, y2 = map(int, re.findall(r"\d+", node.get("bounds", "")))
                if x2 > x1 and y2 > y1:
                    run("shell", "input", "tap", str((x1 + x2) // 2), str((y1 + y2) // 2))
                    time.sleep(0.2)
                    return
            scroll_up(root)
        raise AssertionError("Smoke UI navigation failed")

    try:
        for _ in range(2):
            run("shell", "am", "force-stop", package)
            launch = run("shell", "am", "start", "-W", "-n", f"{package}/org.dringg.phone.MainActivity")
            if "Error" in launch or "Exception" in launch:
                raise AssertionError("Smoke activity launch failed")
            tap_named({"Settings", "Réglages", "Paramètres"})
            tap_named({"About", "À propos"})
            tap_named({"Diagnostics", "Diagnostic"})
            deadline = time.monotonic() + 20
            while True:
                root = snapshot()
                report = next((node.get("text", "") for node in root.iter("node")
                               if node.get("package") == package and node.get("text", "").startswith("Dringg Phone diagnostics")), "")
                ready = re.search(r"^Engine: (Engine ready|Moteur prêt);", report, re.MULTILINE)
                if ready and "TLS: on (certificates verified)" in report:
                    if "Accounts:\n  none\n" not in report:
                        raise AssertionError("Smoke fixture must have zero saved accounts")
                    if "startup failure:" in report or "engine started (" not in report:
                        raise AssertionError("Smoke startup evidence is inconsistent")
                    break
                if time.monotonic() >= deadline:
                    # The report can contain account/server information; never print it on failure.
                    raise AssertionError("Minified native engine did not become ready with TLS enabled")
                if not report:
                    scroll_up(root)
                time.sleep(0.5)
        print(json.dumps({"package": package, "cold_starts": 2, "engine": "running", "tls_verified": True, "saved_accounts": 0}))
    finally:
        for cmd in (("shell", "rm", "-f", remote), ("shell", "am", "force-stop", package)):
            try:
                subprocess.run(adb + list(cmd), check=False, capture_output=True, text=True, timeout=15)
            except (OSError, subprocess.SubprocessError):
                pass


if __name__ == "__main__":
    main()
