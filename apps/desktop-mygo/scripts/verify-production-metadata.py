#!/usr/bin/env python3
"""Prove production SDK linker metadata without executing or changing the app.

With -trimpath, Go omits -ldflags from BuildInfo. Relink the frozen project with
explicit SDK metadata and compare every file-backed Mach-O section instead.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path, PurePosixPath
import re
import struct
import subprocess

TAGS = "release,mygo_nodownload,mygo_noinspector,mygo_nodownload,mygo_noinspector"
CPU = {"arm64": 0x0100000C, "amd64": 0x01000007}
ZERO_FILL = {1, 12, 18}  # S_ZEROFILL, S_GB_ZEROFILL, S_THREAD_LOCAL_ZEROFILL


def require(value, message):
    if not value:
        raise ValueError(message)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def regular(path):
    require(path.is_file() and not path.is_symlink(), "Expected a regular file: " + str(path))
    require(path.stat().st_size <= 512 * 1024 * 1024, "Input exceeds verification limit")
    return path.read_bytes()


def file_backed_sections(path, arch):
    data = regular(path)
    require(len(data) >= 32, "Truncated Mach-O header")
    magic, cpu, _, kind, count, size, _, _ = struct.unpack_from("<8I", data)
    require(magic == 0xFEEDFACF and cpu == CPU[arch] and kind == 2, "Expected a thin executable of the requested CPU")
    end = 32 + size
    require(end <= len(data) and count <= size // 8, "Invalid Mach-O command bounds")
    offset, sections = 32, {}
    for _ in range(count):
        require(offset + 8 <= end, "Truncated Mach-O command")
        cmd, length = struct.unpack_from("<II", data, offset)
        require(length >= 8 and offset + length <= end, "Invalid Mach-O command length")
        if cmd == 0x19:  # LC_SEGMENT_64
            require(length >= 72, "Truncated Mach-O segment")
            segment = struct.unpack_from("<II16sQQQQiiII", data, offset)
            require(72 + 80 * segment[9] <= length, "Invalid Mach-O section count")
            segment_name = segment[2].rstrip(b"\0").decode("ascii")
            require(segment[5] + segment[6] <= len(data), "Invalid segment file bounds")
            for i in range(segment[9]):
                fields = struct.unpack_from("<16s16sQQ8I", data, offset + 72 + i * 80)
                name, owner = (v.rstrip(b"\0").decode("ascii") for v in fields[:2])
                address, section_size, file_offset, align, _, _, flags, *reserved = fields[2:]
                require(owner == segment_name, "Section belongs to a different segment")
                if flags & 0xFF in ZERO_FILL:
                    continue
                require(file_offset + section_size <= len(data), "Section exceeds executable bounds")
                if section_size:
                    require(file_offset >= end and file_offset >= segment[5] and file_offset + section_size <= segment[5] + segment[6], "Section exceeds segment file bounds")
                key = owner + "/" + name
                require(key not in sections, "Duplicate Mach-O section")
                sections[key] = {"address": address, "size": section_size, "offset": file_offset,
                                 "align": align, "flags": flags, "reserved": reserved,
                                 "sha256": digest(data[file_offset:file_offset + section_size])}
        offset += length
    require(offset == end and sections, "Invalid or empty Mach-O section table")
    return sections


def update_metadata(config, arch):
    """The two linker values of a profile's `updates` section, as MyGo v0.10.0 computes them; none without the section."""
    updates = config.get("updates")
    if updates is None:
        return {}
    require(isinstance(updates, dict) and "privateKey" not in updates, "The profile must not name the update signing key")
    key = updates.get("publicKey", "")
    require(re.fullmatch(r"[A-Za-z0-9+/]{43}=", key), "updates.publicKey is not the public key of mygo keygen")
    github, url, prefix = updates.get("github", ""), updates.get("url", ""), updates.get("tagPrefix", "") or "v"
    require(bool(github) != bool(url), "updates needs either github or url")
    name = "update-darwin-" + arch + ".json"
    if github:
        require(re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*", github), "updates.github is not owner/name")
        require(re.fullmatch(r"[A-Za-z0-9._-]+", prefix), "Unsupported updates.tagPrefix")
        if prefix == "v":
            feed = "https://github.com/" + github + "/releases/latest/download/" + name
        else:
            feed = "https://github.com/" + github + "/releases/download/" + prefix + "{version}/" + name
    else:
        require(re.fullmatch(r"https://[A-Za-z0-9._~/-]+", url), "Unsupported updates.url")
        feed = url.rstrip("/") + "/" + name
    return {"packageUpdateFeed": feed, "packageUpdateKey": key}


def verify(out, arch):
    require(out.is_absolute() and out.resolve() == out and out.is_dir(), "Release output must be an absolute, non-symlinked directory")
    module = Path(__file__).resolve().parents[1]
    source = out / (".source-" + arch)
    require(source.is_dir() and not source.is_symlink(), "Missing frozen project")
    manifest_bytes = regular(out / ("effective-build-source-" + arch + ".json"))
    manifest = json.loads(manifest_bytes)
    require(isinstance(manifest, dict) and manifest, "Invalid frozen-source manifest")
    for name, expected_hash in manifest.items():
        rel = PurePosixPath(name)
        require(not rel.is_absolute() and ".." not in rel.parts and isinstance(expected_hash, str), "Invalid frozen-source entry")
        path = source / name
        require(path.resolve().is_relative_to(source) and digest(regular(path)) == expected_hash, "Frozen source changed: " + name)
    config = json.loads(regular(source / "mygo.json"))
    require(config["identifier"] == "org.dringg.phone.mygo" and config["name"] == "DringgPhone", "Expected the production MyGo profile")
    require(re.fullmatch(r"[0-9A-Za-z.+-]+", config["version"]), "Invalid package version")
    require(config["urlSchemes"] == ["sip", "sips", "tel"], "Unexpected production URL schemes")
    metadata = {"packageName": config["name"], "packageVersion": config["version"],
                "packageIdentifier": config["identifier"], "packageURLSchemes": ",".join(config["urlSchemes"])}
    # A profile with `updates` makes `mygo build` link the update feed and public key too (cmd/mygo/updates.go, updateFlags):
    # the proof then also establishes which feed and key the delivered executable trusts.
    metadata.update(update_metadata(config, arch))
    metadata["production"] = "1"
    expected = out / ("expected-sdk-metadata-" + arch)
    if expected.exists() or expected.is_symlink():
        regular(expected)
    executable = out / ("macos-" + arch) / "Dringg Phone.app/Contents/MacOS/DringgPhone"
    ldflags = "-s -w " + " ".join("-X github.com/egoist/mygo." + name + "=" + value for name, value in metadata.items())
    command = ["go", "-C", str(source), "build", "-trimpath", "-tags=" + TAGS,
               "-ldflags", ldflags, "-o", str(expected), "."]
    environment = {"GOTOOLCHAIN": "go1.27.4", "CGO_ENABLED": "0", "GOOS": "darwin", "GOARCH": arch,
                   "GOAMD64": "v1", "GOWORK": "off", "GOFLAGS": "-mod=readonly", "GOCACHE": str(module / ".local/go-build")}
    proof_path = out / ("SDK-METADATA-PROOF-" + arch + ".json")
    cached = False
    if proof_path.is_file() and not proof_path.is_symlink() and expected.is_file() and not expected.is_symlink():
        previous = json.loads(regular(proof_path))
        cached = (previous.get("command") == command and previous.get("environment") == environment and
                  previous.get("sdk_metadata") == metadata and previous.get("expected_executable_path") == str(expected) and
                  previous.get("expected_executable_sha256") == digest(regular(expected)))
        # Older independent proofs are accepted only after the same frozen tree,
        # explicit command/metadata and expected binary digest have been checked.
        if "frozen_source_manifest_sha256" in previous:
            cached = cached and previous["frozen_source_manifest_sha256"] == digest(manifest_bytes)
    before = digest(regular(executable))
    if not cached:
        log = out / ("expected-sdk-link-" + arch + ".log")
        invocation = [str(module / "scripts/env.sh"), "env"] + [k + "=" + v for k, v in environment.items()] + command
        with log.open("wb") as stream:
            offline = dict(os.environ, DRINGG_GO_ONLINE="", GOPROXY="off", GOSUMDB="off")
            subprocess.run(invocation, stdout=stream, stderr=subprocess.STDOUT, check=True, timeout=240, env=offline)
    sections = file_backed_sections(executable, arch)
    expected_sections = file_backed_sections(expected, arch)
    require(sections == expected_sections, "Production metadata proof failed: file-backed sections differ")
    require(digest(regular(executable)) == before, "Signed executable changed during verification")
    proof = {"production_executable_path": str(executable), "production_executable_sha256": before,
             "expected_executable_path": str(expected), "expected_executable_sha256": digest(regular(expected)),
             "all_allocated_sections_identical": True, "all_file_backed_sections_identical": True,
             "section_count": len(sections), "section_evidence": sections,
             "sdk_metadata": metadata, "command": command, "environment": environment,
             "frozen_source_manifest_sha256": digest(manifest_bytes), "frozen_source_file_count": len(manifest),
             "verified_existing_expected_binary": cached, "application_executed": False,
             "method": "Relink frozen source with explicit SDK production metadata; compare every file-backed Mach-O section. Signing/load-command headers and zero-fill storage are excluded; neither executable is run."}
    temporary = proof_path.with_suffix(".json.new")
    require(not temporary.exists(), "Pending proof write already exists")
    temporary.write_text(json.dumps(proof, indent=2, sort_keys=True) + "\n")
    temporary.replace(proof_path)
    return proof


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("release_output", type=Path)
    parser.add_argument("architecture", choices=CPU)
    args = parser.parse_args()
    result = verify(args.release_output, args.architecture)
    print(json.dumps({"ok": True, "architecture": args.architecture, "sections": result["section_count"],
                      "production_executable_sha256": result["production_executable_sha256"]}))


if __name__ == "__main__":
    main()
