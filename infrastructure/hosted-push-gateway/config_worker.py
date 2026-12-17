"""Apply registry generations through fixed, bounded local Asterisk commands. No provider data enters argv/logs."""

import json
import math
import re
import subprocess
import sys
import time
from pathlib import Path

from renderer import write_generation


class AsteriskControl:
    def __init__(self, configuration="/run/dringg/etc/asterisk.conf", run=subprocess.run, now=time.time):
        self.configuration, self.run = configuration, run
        self.now = now

    def command(self, command):
        if command not in {"module reload res_pjsip.so", "module reload res_pjsip_outbound_registration.so",
                           "dialplan reload", "pjsip show registrations", "pjsip show endpoints",
                           "database show registrar/contact", "core show uptime"} and not re.fullmatch(
                               r"pjsip send (?:unregister|register) dgr_[0-9a-f]{32}_r[1-9][0-9]{0,18}", command):
            raise ValueError("Unsupported Asterisk control operation")
        result = self.run(["asterisk", "-C", self.configuration, "-rx", command],
                          capture_output=True, text=True, timeout=5, check=False)
        output = result.stdout or ""
        maximum = {"database show registrar/contact": 262144, "pjsip show endpoints": 1048576}.get(command, 65536)
        if result.returncode or len(output) > maximum or any(marker in output.lower() for marker in
                ("no such command", "unable to connect", "error reloading", "does not support reload")):
            raise RuntimeError("Asterisk control unavailable")
        return output

    def reload(self):
        self.command("module reload res_pjsip.so")
        self.command("module reload res_pjsip_outbound_registration.so")
        self.command("dialplan reload")

    def unregister(self, account_id, revision):
        if (not isinstance(account_id, str) or not re.fullmatch(r"acc_[0-9a-f]{32}", account_id) or
                type(revision) is not int or not 1 <= revision <= 9223372036854775807):
            raise ValueError("Invalid generated registration identifier")
        self.command("pjsip send unregister dgr_" + account_id[4:] + "_r" + str(revision))

    def refresh_registration(self, account_id, revision):
        if (not isinstance(account_id, str) or not re.fullmatch(r"acc_[0-9a-f]{32}", account_id) or
                type(revision) is not int or not 1 <= revision <= 9223372036854775807):
            raise ValueError("Invalid generated registration identifier")
        self.command("pjsip send register dgr_" + account_id[4:] + "_r" + str(revision))

    def verify_endpoints(self, snapshot):
        # One fixed query for the whole bounded beta registry. Never query an auth object or print native output.
        expected = {"dgt_" + account["id"][4:] for account in snapshot["accounts"] if account.get("desired_enabled", True)}
        expected.update(device["endpoint"] for account in snapshot["accounts"] for device in account["devices"])
        actual = set()
        for line in self.command("pjsip show endpoints").splitlines():
            match = re.match(r"\s*Endpoint:\s+((?:dgp|dgt)_[0-9a-f]{32})(?:/|\s|$)", line)
            if match:
                actual.add(match[1])
        if actual != expected:
            raise RuntimeError("Asterisk configuration is not ready")

    def tls_contacts(self):
        # The contacts summary truncates URIs. AstDB provides the complete server-rewritten URI and expiry without
        # putting any URI or device token into a command argument. Consume it in memory only.
        endpoints = set()
        for line in self.command("database show registrar/contact").splitlines():
            match = re.fullmatch(r"\s*/registrar/contact/(dgp_[0-9a-f]{32});@[0-9a-f]{32}\s*:\s*(\{.*\})\s*", line)
            if not match:
                continue
            try:
                contact = json.loads(match[2])
                uri = contact["uri"]
                expiry = float(contact["expiration_time"])
                if contact.get("endpoint") != match[1] or not isinstance(uri, str) or len(uri) > 4096 or not math.isfinite(expiry) or expiry <= self.now():
                    continue
            except (ValueError, TypeError, KeyError):
                continue
            transports = re.findall(r";transport=([^;?&>]*)", uri, re.I)
            # rewrite_contact/res_pjsip_nat writes the actual received transport. A client-claimed sips: scheme
            # alone is not proof that the authenticated REGISTER arrived over TLS.
            if uri.lower().startswith(("sip:", "sips:")) and len(transports) == 1 and transports[0].lower() == "tls":
                endpoints.add(match[1])
        return endpoints

    def registrations(self):
        result = {}
        output = self.command("pjsip show registrations")
        for line in output.splitlines():
            match = re.match(r"\s*dgr_([0-9a-f]{32})_r([1-9][0-9]*)/\S+\s+\S+\s+(\S+)", line)
            if match:
                status = {"Registered": "registered", "Rejected": "failed"}.get(match[3], "pending")
                result[("acc_" + match[1], int(match[2]))] = status
        if not result and not any(marker in output for marker in ("No objects found", "Objects found:", "<Registration/")):
            raise RuntimeError("Asterisk registration state unavailable")
        return result


class ConfigurationWorker:
    def __init__(self, registry, directory, control=None, *, require_tmpfs=True):
        self.registry, self.directory = registry, Path(directory)
        self.control = control or AsteriskControl()
        self.require_tmpfs = require_tmpfs
        self.applied = None
        self._applied_accounts = {}

    @staticmethod
    def _account_markers(snapshot):
        return {
            account["id"]: (account["revision"], bool(account["activated"]), bool(account.get("desired_enabled", True)))
            for account in snapshot["accounts"]
        }

    def record_applied(self, snapshot):
        self.applied = snapshot["generation"]
        self._applied_accounts = self._account_markers(snapshot)

    def apply_once(self):
        state = self.registry.reconcile_state()
        changed = self.applied != state["generation"]
        if changed:
            snapshot = self.registry.render_snapshot()
            disabled = {account["id"] for account in snapshot["accounts"] if not account.get("desired_enabled", True)}
            if disabled:
                # Ask native to send Expires:0 before removing the config. Failure cannot keep Offline routes alive:
                # config deletion also initiates teardown, and later absence checks gate the public disabled state.
                try:
                    for account_id, revision in self.control.registrations():
                        if account_id in disabled:
                            try:
                                self.control.unregister(account_id, revision)
                            except Exception:
                                pass
                except Exception:
                    pass
            def reload_and_verify():
                self.control.reload()
                self.control.verify_endpoints(snapshot)
            write_generation(snapshot, self.directory, reload_callback=reload_and_verify, require_tmpfs=self.require_tmpfs)
            self.registry.mark_configuration_applied(snapshot["generation"])
            previous_accounts = self._applied_accounts
            current_accounts = self._account_markers(snapshot)
            self.applied = snapshot["generation"]
            self._applied_accounts = current_accounts
            # A fresh registration object must first get a server response; a reload isn't registration evidence.
            # Unchanged accounts keep their observed status across unrelated tenant/device reloads.
            pending_updates = [
                (account["id"], "pending", account["revision"])
                for account in snapshot["accounts"]
                if previous_accounts.get(account["id"]) != current_accounts[account["id"]]
            ]
            if pending_updates:
                self.registry.set_account_statuses(pending_updates)
            return
        accounts = state["accounts"]
        # Compile authenticated phone endpoints first. Only a real TLS REGISTER may activate provider registration;
        # a slow app or a live direct call must not lose its provider registration during enrollment.
        unactivated = [account for account in accounts if account.get("desired_enabled", True) and not account["activated"]]
        statuses = self.control.registrations()
        if unactivated:
            contacts = self.control.tls_contacts()
            activated = False
            for account in unactivated:
                # A late unregister from a removed revision must finish before a replacement registration uses
                # the same provider Contact. Do not race resume/update against the old object's teardown.
                if any(key[0] == account["id"] for key in statuses):
                    continue
                endpoint = next((device["endpoint"] for device in account["devices"] if device["endpoint"] in contacts), None)
                if endpoint is not None:
                    activated |= self.registry.activate_account(account["id"], expected_revision=account["revision"], verified_endpoint=endpoint)
            if activated:
                return
        # A direct desktop can have replaced a single-contact PBX binding before switching to its generated route.
        # Restore the gateway Contact only AFTER independent native TLS registration evidence for the desktop.
        # One fixed five-second command per step bounds handoff work; failed commands retain their durable receipt.
        refreshes = self.registry.pending_upstream_refreshes()
        if refreshes:
            contacts = self.control.tls_contacts()
            for receipt in refreshes:
                if ((receipt["account"], receipt["revision"]) in statuses and receipt["endpoint"] in contacts
                        and self.registry.upstream_refresh_allowed(receipt)):
                    self.control.refresh_registration(receipt["account"], receipt["revision"])
                    self.registry.acknowledge_upstream_refresh(receipt)
                    statuses[(receipt["account"], receipt["revision"])] = "pending"
                    break
        status_updates = []
        for account in accounts:
            revision = account["revision"]
            if not account.get("desired_enabled", True):
                # Stopped means an unregister is still in flight. Only complete local object removal is proof
                # that this gateway no longer owns an active registration task; it is not a remote PBX ACK.
                status = "pending" if any(key[0] == account["id"] for key in statuses) else "disabled"
            else:
                status = statuses.get((account["id"], revision), "pending")
            status_updates.append((account["id"], status, revision))
        if status_updates:
            self.registry.set_account_statuses(status_updates, observed=True)

    def run(self, stop):
        next_maintenance = 0.0
        next_dns_refresh = time.monotonic() + 300
        while not stop.is_set():
            try:
                now = time.monotonic()
                if now >= next_maintenance:
                    self.registry.maintenance()
                    next_maintenance = now + 60
                if now >= next_dns_refresh:
                    self.registry.refresh_provider_addresses()
                    next_dns_refresh = now + 300
                self.apply_once()
            except Exception as exc:
                # Neither native output nor exception messages are safe to log; private configs contain provider credentials.
                sys.stderr.write(f"dringg-config-worker: reconcile error ({type(exc).__name__})\n")
                sys.stderr.flush()
            stop.wait(2)
