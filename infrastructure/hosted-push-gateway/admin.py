"""Local administrator only. Secrets are written once into private files, never printed."""

import argparse
import os

from crypto import create_private_file, load_key
from registry import Registry
from renderer import write_generation


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--database", default=os.environ.get("DG_GATEWAY_DATABASE"))
    parser.add_argument("--key-file", default=os.environ.get("DG_GATEWAY_KEY_FILE"))
    parser.add_argument("--sip-host", default=os.environ.get("DG_GATEWAY_SIP_HOST"))
    commands = parser.add_subparsers(dest="command", required=True)
    keygen = commands.add_parser("keygen")
    keygen.add_argument("--output", required=True)
    invite = commands.add_parser("invite")
    invite.add_argument("--output", required=True)
    invite.add_argument("--tenant", default=None, help="Existing opaque tenant ID for explicitly pairing a second device")
    invite.add_argument("--ttl-seconds", type=int, default=3600)
    render = commands.add_parser("render")
    render.add_argument("--runtime-directory", required=True, help="Private Linux tmpfs directory, mode0700")
    args = parser.parse_args()
    if args.command == "keygen":
        create_private_file(args.output, os.urandom(32))
        print("Private key file created.")
        return
    if not all((args.database, args.key_file, args.sip_host)):
        parser.error("database, key-file and sip-host are required")
    registry = Registry(args.database, load_key(args.key_file), sip_host=args.sip_host)
    try:
        if args.command == "invite":
            # Reserve the output first: an accidental overwrite must not create an inaccessible new invitation.
            fd = os.open(args.output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            try:
                token = registry.create_invite(tenant_id=args.tenant, ttl_seconds=args.ttl_seconds)
                with os.fdopen(fd, "w") as target:
                    fd = None
                    target.write(token + "\n")
                    target.flush()
                    os.fsync(target.fileno())
            except BaseException:
                if fd is not None:
                    os.close(fd)
                os.unlink(args.output)
                raise
            print("Single-use invitation written to private file.")
        else:
            write_generation(registry.render_snapshot(), args.runtime_directory)
            print("Private runtime generation written. Asterisk application and registration remain unverified.")
    finally:
        registry.close()


if __name__ == "__main__":
    main()
