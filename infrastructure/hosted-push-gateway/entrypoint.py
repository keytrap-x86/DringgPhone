"""Bounded bootstrap and supervision. Secret values and native CLI output are never printed."""

import ipaddress
import os
import re
import shutil
import signal
import subprocess
import sys
import threading
import time
from pathlib import Path

from config_worker import AsteriskControl, ConfigurationWorker
from crypto import load_key
from registry import Registry
from renderer import write_generation


def write_private(path, text):
    descriptor = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(descriptor, "w") as destination:
        destination.write(text)


def private_local_net(value):
    """Only a canonical RFC1918 IPv4 bridge subnet may enter native configuration."""
    try:
        network = ipaddress.IPv4Network(value, strict=True)
        private_ranges = (ipaddress.IPv4Network("10.0.0.0/8"), ipaddress.IPv4Network("172.16.0.0/12"),
                          ipaddress.IPv4Network("192.168.0.0/16"))
        if str(network) != value or network.prefixlen > 30 or not any(network.subnet_of(parent) for parent in private_ranges):
            raise ValueError()
    except (ValueError, TypeError):
        raise ValueError("A canonical private IPv4 bridge subnet is required") from None
    return str(network)


def configuration(directory, public_address, certificate, private_key):
    address = ipaddress.ip_address(public_address)
    if not address.is_global or address.version != 4:
        raise ValueError("A public IPv4 address is required")
    local_net = private_local_net(os.environ.get("DG_GATEWAY_LOCAL_NET", "172.31.84.0/24"))
    for value in (certificate, private_key):
        if not re.fullmatch(r"/[A-Za-z0-9/_.-]+", value) or not Path(value).is_file():
            raise ValueError("TLS files unavailable")
    module_directories = [Path("/usr/lib/asterisk/modules"), *Path("/usr/lib").glob("*/asterisk/modules")]
    modules = next((path for path in module_directories if (path / "res_pjsip.so").is_file()), None)
    if modules is None:
        raise ValueError("Packaged SIP modules unavailable")
    directory.mkdir(mode=0o700)
    write_private(directory / "asterisk.conf", f"""[directories]
astetcdir => {directory}
astmoddir => {modules}
astvarlibdir => /run/dringg/lib
astdbdir => /run/dringg/lib
astkeydir => /run/secrets
astdatadir => /usr/share/asterisk
astagidir => /opt/dringg/hosted
astspooldir => /run/dringg/spool
astrundir => /run/dringg/asterisk
astlogdir => /run/dringg/log
[options]
verbose = 0
debug = 0
nocolor = yes
maxcalls = 8
""")
    write_private(directory / "pjsip.conf", f"""[global]
type=global
endpoint_identifier_order=auth_username,username,ip
user_agent=DringgPhone-Hosted-Gateway
[phone-tls]
type=transport
protocol=tls
bind=0.0.0.0:5061
cert_file={certificate}
priv_key_file={private_key}
method=tlsv1_2
verify_client=no
require_client_cert=no
allow_reload=no
external_signaling_address={address}
external_media_address={address}
local_net={local_net}
[trunk-udp]
type=transport
protocol=udp
bind=0.0.0.0:5080
allow_reload=no
external_signaling_address={address}
external_media_address={address}
local_net={local_net}
[trunk-tcp]
type=transport
protocol=tcp
bind=0.0.0.0:5080
allow_reload=no
external_signaling_address={address}
external_media_address={address}
local_net={local_net}
[trunk-tls]
type=transport
protocol=tls
bind=0.0.0.0:5081
cert_file={certificate}
priv_key_file={private_key}
ca_list_file=/etc/ssl/certs/ca-certificates.crt
method=tlsv1_2
verify_server=yes
verify_client=no
require_client_cert=no
allow_reload=no
external_signaling_address={address}
external_media_address={address}
local_net={local_net}
#include /run/dringg/generated/current/pjsip.conf
""")
    write_private(directory / "extensions.conf", "[general]\nstatic=yes\nwriteprotect=yes\n#include /run/dringg/generated/current/extensions.conf\n")
    # Eight Asterisk channels need at most sixteen RTP/RTCP ports. Keep headroom without 1,000 Docker proxies.
    write_private(directory / "rtp.conf", "[general]\nrtpstart=20000\nrtpend=20031\nicesupport=no\nstrictrtp=yes\n")
    write_private(directory / "logger.conf", "[general]\n[logfiles]\nconsole => error,warning\n")
    write_private(directory / "manager.conf", "[general]\nenabled=no\n")
    write_private(directory / "http.conf", "[general]\nenabled=no\n")
    write_private(directory / "modules.conf", (Path(__file__).parent / "asterisk/modules.conf").read_text())


def main():
    os.umask(0o077)
    root = Path("/run/dringg")
    children, registry = [], None
    stop = threading.Event()
    signal.signal(signal.SIGTERM, lambda *_: stop.set())
    signal.signal(signal.SIGINT, lambda *_: stop.set())
    try:
        for name in ("lib", "spool", "asterisk", "log"):
            (root / name).mkdir(mode=0o700)
        configuration(root / "etc", os.environ["DG_GATEWAY_PUBLIC_ADDRESS"], os.environ["DG_TLS_CERT_FILE"], os.environ["DG_TLS_KEY_FILE"])
        registry = Registry(os.environ["DG_GATEWAY_DATABASE"], load_key(os.environ["DG_GATEWAY_KEY_FILE"]),
                            sip_host=os.environ["DG_GATEWAY_SIP_HOST"])
        registry.reset_configuration_applied()
        generated = root / "generated"
        initial_snapshot = registry.render_snapshot()
        write_generation(initial_snapshot, generated)
        control = AsteriskControl()
        # Native diagnostics are intentionally not forwarded to container logs. They can contain private SIP fields.
        children.append(subprocess.Popen(["asterisk", "-f", "-C", str(root / "etc/asterisk.conf")], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        deadline = time.monotonic() + 15
        while True:
            try:
                control.command("core show uptime")
                control.command("pjsip show registrations")
                control.verify_endpoints(initial_snapshot)
                break
            except Exception:
                if time.monotonic() >= deadline or children[0].poll() is not None:
                    raise RuntimeError("SIP engine unavailable") from None
                time.sleep(0.25)
        worker = ConfigurationWorker(registry, generated, control)
        # The initial generation is already loaded during Asterisk startup.
        registry.mark_configuration_applied(initial_snapshot["generation"])
        worker.record_applied(initial_snapshot)
        threading.Thread(target=worker.run, args=(stop,), daemon=True).start()
        children.append(subprocess.Popen([sys.executable, str(Path(__file__).parent / "server.py")],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        # HTTP stays loopback-only; only the host's TLS proxy may reach the published relay port.
        children.append(subprocess.Popen(["socat", "TCP-LISTEN:8081,bind=0.0.0.0,reuseaddr,fork,max-children=16", "TCP:127.0.0.1:8080"],
                                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
        print("DringgPhone gateway processes started; upstream registrations are checked separately.", flush=True)
        while not stop.wait(1):
            if any(process.poll() is not None for process in children):
                raise RuntimeError("Gateway child stopped")
        return 0
    except Exception:
        print("DringgPhone gateway startup or runtime unavailable.", file=sys.stderr, flush=True)
        return 1
    finally:
        stop.set()
        for process in reversed(children):
            if process.poll() is None:
                process.terminate()
        for process in reversed(children):
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=2)
        if registry is not None:
            registry.close()


if __name__ == "__main__":
    raise SystemExit(main())
