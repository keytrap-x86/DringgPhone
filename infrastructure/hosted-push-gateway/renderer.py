"""Render trusted registry generations into a private tmpfs; never restart Asterisk for provisioning."""

import fcntl
import json
import os
import re
import shutil
import tempfile
from pathlib import Path

from errors import require
from validation import ACCOUNT_ID, hostname, public_ip, text


def _value(value: str) -> str:
    text(value, 1024, empty=True)
    # Asterisk configuration delimiters, not a shell: line breaks/control bytes were rejected by text().
    # Native Asterisk parsing preserves literal backslashes; only its comment delimiter is escaped.
    return value.replace(";", "\\;")


def _host(value: str) -> str:
    value = hostname(value)
    return "[" + value + "]" if ":" in value else value


def _server(server: dict) -> str:
    require(server["transport"] in ("udp", "tcp", "tls"))
    require(type(server["port"]) is int and 1 <= server["port"] <= 65535)
    return "sip:" + _host(server["host"]) + ":" + str(server["port"]) + ";transport=" + server["transport"]


def render(snapshot: dict) -> dict:
    """Returns plaintext ONLY for immediate private runtime files. Caller must never log this result."""
    pjsip = ["; Generated registry configuration. Contains secrets; private tmpfs only.\n"]
    dialplan = ["; Generated tenant-scoped routes.\n", "[dringg-hosted-call-token]\nexten => s,1,Set(PJSIP_HEADER(add,X-Dringg-Call-Token)=${ARG1})\n same => n,Return()\n"]
    for account in snapshot["accounts"]:
        require(ACCOUNT_ID.fullmatch(account["id"]) is not None)
        suffix = account["id"][4:]
        revision = account["revision"]
        require(type(revision) is int and revision >= 1)
        enabled = account.get("desired_enabled", True)
        require(type(enabled) is bool)
        trunk, auth, aor = "dgt_" + suffix, "dga_" + suffix, "dgo_" + suffix
        incoming, outgoing = "dgh_in_" + suffix, "dgh_out_" + suffix
        provider = account["provider"]
        username = provider["username"]
        require(re.fullmatch(r"[A-Za-z0-9_.+%\-]{1,128}", username) is not None)
        transport = provider["transport"]
        require(transport in ("udp", "tcp", "tls"))
        expiry = provider["registration_expiry"]
        require(type(expiry) is int and 60 <= expiry <= 3600)
        media = {"no": "media_encryption=no", "optional": "media_encryption=sdes\nmedia_encryption_optimistic=yes",
                 "mandatory": "media_encryption=sdes\nmedia_encryption_optimistic=no"}[provider["srtp"]]
        source_addresses = set(provider["resolved_addresses"])
        if provider.get("outbound_proxy"):
            source_addresses.update(provider["outbound_proxy"]["resolved_addresses"])
        permits = "".join("permit=" + public_ip(address) + ("/128" if ":" in address else "/32") + "\n" for address in sorted(source_addresses))
        proxy = ""
        if provider.get("outbound_proxy"):
            proxy = "outbound_proxy=" + _value(_server(provider["outbound_proxy"]) + ";lr") + "\n"
        if enabled:
            pjsip.append(
                f"[{auth}]\ntype=auth\nauth_type=userpass\nusername={_value(provider['auth_username'])}\npassword={_value(provider['password'])}\n\n"
                f"[{aor}]\ntype=aor\ncontact={_value(_server(provider))}\n\n"
                f"[{trunk}]\ntype=endpoint\ncontext={incoming}\ntransport=trunk-{transport}\noutbound_auth={auth}\naors={aor}\n"
                f"from_domain={_host(provider['domain'])}\ndisallow=all\nallow=opus,g722,ulaw,alaw\n{media}\n"
                "direct_media=no\nrtp_symmetric=yes\nforce_rport=yes\nrewrite_contact=yes\nice_support=no\nallow_subscribe=no\n"
                "deny=0.0.0.0/0\ndeny=::/0\n" + permits + proxy + "\n"
            )
        require(type(account["activated"]) is bool)
        if enabled and account["activated"]:
            pjsip.append(
                f"[dgr_{suffix}_r{revision}]\ntype=registration\ntransport=trunk-{transport}\noutbound_auth={auth}\n"
                f"server_uri={_value(_server(provider))}\nclient_uri=sip:{username}@{_host(provider['domain'])}\n"
                f"contact_user=dgc_{suffix}\nline=yes\nendpoint={trunk}\nexpiration={expiry}\n"
                "retry_interval=60\nforbidden_retry_interval=300\nfatal_retry_interval=300\nmax_retries=10\nauth_rejection_permanent=yes\n" + proxy + "\n"
            )
        for device in account["devices"]:
            endpoint = device["endpoint"]
            require(re.fullmatch(r"dgp_[0-9a-f]{32}", endpoint) is not None)
            pjsip.append(
                f"[{endpoint}]\ntype=endpoint\ncontext={outgoing}\ntransport=phone-tls\nauth={endpoint}_auth\naors={endpoint}\n"
                "disallow=all\nallow=opus,g722,ulaw,alaw\nmedia_encryption=sdes\nmedia_encryption_optimistic=no\n"
                "direct_media=no\nrtp_symmetric=yes\nforce_rport=yes\nrewrite_contact=yes\nice_support=no\nallow_subscribe=no\n"
                "trust_id_inbound=no\nsend_pai=no\n\n"
                f"[{endpoint}_auth]\ntype=auth\nauth_type=userpass\nusername={endpoint}\npassword={_value(device['password'])}\n\n"
                f"[{endpoint}]\ntype=aor\nmax_contacts=1\nremove_existing=yes\nminimum_expiration=60\nmaximum_expiration=3600\nqualify_frequency=30\nqualify_timeout=3\n\n"
            )
        if not enabled:
            # Keep authenticated phone contacts available for a later explicit resume, but no SIP provider route.
            dialplan.append(f"[{incoming}]\nexten => s,1,Hangup(21)\n"
                            "exten => _[0-9a-zA-Z+*#]!,1,Hangup(21)\n\n"
                            f"[{outgoing}]\nexten => _[0-9a-zA-Z+*#]!,1,Hangup(21)\n\n")
            continue
        dialplan.append(
            f"[{incoming}]\nexten => s,1,AGI(/opt/dringg/hosted/call_worker.py,{account['id']})\n same => n,Hangup()\n"
            "exten => _[0-9a-zA-Z+*#]!,1,Goto(s,1)\n\n"
            f"[{outgoing}]\nexten => _[0-9a-zA-Z+*#]!,1,GotoIf($[\"${{CHANNEL(pjsip,secure)}}\" != \"1\"]?insecure)\n"
            " same => n,Set(DG_TARGET=${FILTER(0-9a-zA-Z+*#_.~\\x2d,${EXTEN})})\n"
            " same => n,GotoIf($[${LEN(${DG_TARGET})} != ${LEN(${EXTEN})}]?insecure)\n"
            " same => n,GotoIf($[${LEN(${DG_TARGET})} < 1 | ${LEN(${DG_TARGET})} > 128]?insecure)\n"
            f" same => n,Set(CALLERID(num)={username})\n"
            f" same => n,Dial(PJSIP/${{DG_TARGET}}@{trunk},120,iL(3600000))\n"
            " same => n,Hangup()\n same => n(insecure),Hangup(21)\n\n"
        )
    return {"pjsip.conf": "".join(pjsip), "extensions.conf": "".join(dialplan)}


def _is_tmpfs(path: Path) -> bool:
    """Linux deployment guard; macOS unit tests explicitly disable it in an isolated temporary directory."""
    try:
        mounts = Path("/proc/mounts").read_text().splitlines()
    except OSError:
        return False
    candidates = []
    for line in mounts:
        columns = line.split()
        if len(columns) >= 3:
            mount = columns[1].replace("\\040", " ")
            if path == Path(mount) or Path(mount) in path.parents:
                candidates.append((len(mount), columns[2]))
    return bool(candidates) and max(candidates)[1] == "tmpfs"


def write_generation(snapshot: dict, directory: str, *, reload_callback=None, require_tmpfs=True) -> int:
    root = Path(directory).absolute()
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    info = root.stat(follow_symlinks=False)
    require(root.is_dir() and not root.is_symlink() and info.st_uid == os.getuid() and not info.st_mode & 0o077, "unsafe_runtime_directory", 503)
    require(not require_tmpfs or _is_tmpfs(root), "runtime_directory_must_be_tmpfs", 503)
    require(type(snapshot["generation"]) is int and snapshot["generation"] >= 0)
    lock = os.open(root / ".render.lock", os.O_RDWR | os.O_CREAT | os.O_NOFOLLOW, 0o600)
    with os.fdopen(lock, "r+b") as locked:
        fcntl.flock(locked, fcntl.LOCK_EX)
        current = root / "current"
        old_target = os.readlink(current) if current.is_symlink() else None
        if old_target:
            require(re.fullmatch(r"generation-[A-Za-z0-9_-]+", old_target) is not None, "unsafe_runtime_generation", 503)
            previous = json.loads((root / old_target / "revision.json").read_text())["generation"]
            require(snapshot["generation"] >= previous, "stale_configuration", 409)
        generated = Path(tempfile.mkdtemp(prefix="generation-", dir=root))
        next_link = None
        try:
            files = render(snapshot)
            files["revision.json"] = json.dumps({"generation": snapshot["generation"]})
            for name, value in files.items():
                fd = os.open(generated / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
                with os.fdopen(fd, "w") as target:
                    target.write(value)
                    target.flush()
                    os.fsync(target.fileno())
            next_link = root / (".next-" + generated.name)
            os.symlink(generated.name, next_link)
            os.replace(next_link, current)
            try:
                if reload_callback is not None:
                    reload_callback()
            except Exception:
                if old_target is not None:
                    os.symlink(old_target, next_link)
                    os.replace(next_link, current)
                else:
                    current.unlink()
                raise
            for entry in root.iterdir():
                if entry.is_dir() and not entry.is_symlink() and entry.name.startswith("generation-") and entry != generated:
                    shutil.rmtree(entry)
            return snapshot["generation"]
        except Exception:
            if next_link is not None:
                next_link.unlink(missing_ok=True)
            if not current.is_symlink() or os.readlink(current) != generated.name:
                shutil.rmtree(generated)
            raise
