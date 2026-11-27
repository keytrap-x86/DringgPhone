#!/usr/bin/env python3
"""Compile GPUI's pinned Windows release shaders with Microsoft FXC in isolated Wine."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import struct
import urllib.request
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SDK_VERSION = "10.0.26100.7175"
SDK_URL = f"https://api.nuget.org/v3-flatcontainer/microsoft.windows.sdk.cpp/{SDK_VERSION}/microsoft.windows.sdk.cpp.{SDK_VERSION}.nupkg"
SDK_SHA256 = "49a5cf3dac64864d939a11412345052f9a1279ab425f1f36109bab879a1d7044"
COMPILER_SHA256 = {
    "fxc.exe": "ced7c1f95e4dffb614971826625e70da6d24aff1b4f2a3ae5952939c9547d7e6",
    "d3dcompiler_47.dll": "0ee310378d86b20eee9c87b7cb85e2205e5c2360298e48fe77029b56f691418c",
}
SOURCE_SHA256 = {
    "shaders.hlsl": "16045fea900725fcd9cc349266207078c7fe774507d38ed0b5832a320c7c55c5",
    "alpha_correction.hlsl": "d37b106f1266b40a0e17478455dfaac1205214f597e23fbd0a26455c49806bf4",
}
UBUNTU_DIGEST = "sha256:73b999393d07f2bf65a40373778a44dc9a6d54ad7718d29247d8ff9413c4d6a8"
MODULES = ["quad", "shadow", "path_rasterization", "path_sprite", "underline",
           "monochrome_sprite", "subpixel_sprite", "polychrome_sprite"]


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def require_hash(path, expected):
    actual = sha256(path)
    if actual != expected:
        raise RuntimeError(f"Checksum mismatch for {path}: expected {expected}, got {actual}")


def sdk_tools(cache):
    package = cache / f"microsoft.windows.sdk.cpp.{SDK_VERSION}.nupkg"
    if not package.exists():
        temporary = package.with_suffix(".download")
        urllib.request.urlretrieve(SDK_URL, temporary)
        require_hash(temporary, SDK_SHA256)
        temporary.replace(package)
    require_hash(package, SDK_SHA256)
    with zipfile.ZipFile(package) as archive:
        for name, expected in COMPILER_SHA256.items():
            source = f"c/bin/10.0.26100.0/x64/{name}"
            destination = cache / name
            destination.write_bytes(archive.read(source))
            require_hash(destination, expected)
    provenance = {"package": "Microsoft.Windows.SDK.CPP", "version": SDK_VERSION,
                  "url": SDK_URL, "packageSha256": SDK_SHA256, "compilerFiles": COMPILER_SHA256}
    (cache / "provenance.json").write_text(json.dumps(provenance, indent=2) + "\n")
    return provenance


def default_source():
    cargo = Path(os.environ.get("CARGO_HOME", str(Path.home() / ".cargo")))
    matches = sorted((cargo / "registry/src").glob("*/gpui-pre-windows-0.3.12/src"))
    if len(matches) != 1:
        raise RuntimeError("Pass --source-dir for the gpui-pre-windows 0.3.12 src directory")
    return matches[0]


def compile_shaders(source, output, cache, image):
    tool = ROOT / "build/windows-tools/wine-fxc"
    tool.mkdir(parents=True, exist_ok=True)
    (tool / "Dockerfile").write_text(
        f"FROM ubuntu:24.04@{UBUNTU_DIGEST}\n"
        "RUN apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends wine64=9.0~repack-4build3 && rm -rf /var/lib/apt/lists/*\n")
    subprocess.run(["docker", "build", "--platform", "linux/amd64", "--tag", image, str(tool)], check=True)
    script = tool / "compile.sh"
    script.write_text("""#!/bin/sh
set -eu
export WINEPREFIX=/tmp/dringg-fxc-wine
export WINEARCH=win64
export WINEDEBUG=-all
export XDG_CACHE_HOME=/tmp/cache
export WINEDLLOVERRIDES='d3dcompiler_47=n;mscoree,mshtml='
mkdir -p /tmp/cache
for module in quad shadow path_rasterization path_sprite underline monochrome_sprite subpixel_sprite polychrome_sprite; do
  upper=$(printf '%s' "$module" | tr '[:lower:]' '[:upper:]')
  for stage in vertex fragment; do
    case "$stage" in vertex) profile=vs_4_1; suffix=vs; part=VERTEX;; fragment) profile=ps_4_1; suffix=ps; part=FRAGMENT;; esac
    echo "Compiling ${module}_${stage} ${profile}"
    /usr/lib/wine/wine64 /fxc/fxc.exe /T "$profile" /E "${module}_${stage}" /Fh "Z:/shader-output/${module}_${suffix}.h" /Fo "Z:/shader-output/${module}_${suffix}.cso" /Vn "${upper}_${part}_BYTES" /O3 'Z:/shader-source/shaders.hlsl'
  done
done
""")
    name = f"dringg-fxc-shaders-{os.getpid()}"
    command = ["docker", "run", "--rm", "--name", name, "--platform", "linux/amd64",
               "--network", "none", "--read-only", "--pids-limit", "256", "--memory", "2g", "--cpus", "2",
               "--mount", "type=tmpfs,destination=/tmp,tmpfs-size=1073741824"]
    for origin, destination, readonly in [(cache, "/fxc", True), (source, "/shader-source", True),
                                          (output, "/shader-output", False), (script, "/tool/compile.sh", True)]:
        command += ["--mount", f"type=bind,src={origin},dst={destination}" + (",readonly" if readonly else "")]
    command += ["--entrypoint", "/bin/sh", image, "/tool/compile.sh"]
    log = output / "fxc-compilation.log"
    try:
        with log.open("w") as stream:
            result = subprocess.run(command, stdout=stream, stderr=subprocess.STDOUT, timeout=180)
        if result.returncode:
            print("\n".join(log.read_text().splitlines()[-40:]))
            result.check_returncode()
    finally:
        subprocess.run(["docker", "rm", "--force", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def generate_bindings(source, output, provenance):
    shaders, bindings = [], []
    for module in MODULES:
        for stage, suffix, profile, shader_type in [("vertex", "vs", "vs_4_1", 1), ("fragment", "ps", "ps_4_1", 0)]:
            name = f"{module.upper()}_{stage.upper()}_BYTES"
            header, binary = output / f"{module}_{suffix}.h", output / f"{module}_{suffix}.cso"
            data = binary.read_bytes()
            if len(data) < 32 or data[:4] != b"DXBC" or struct.unpack_from("<I", data, 24)[0] != len(data):
                raise RuntimeError(f"Invalid DXBC container: {binary}")
            chunks, version = struct.unpack_from("<I", data, 28)[0], None
            if 32 + chunks * 4 > len(data):
                raise RuntimeError(f"Invalid DXBC chunk table: {binary}")
            for index in range(chunks):
                offset = struct.unpack_from("<I", data, 32 + index * 4)[0]
                if offset + 8 > len(data):
                    raise RuntimeError(f"Invalid DXBC chunk offset: {binary}")
                size = struct.unpack_from("<I", data, offset + 4)[0]
                if offset + 8 + size > len(data):
                    raise RuntimeError(f"Invalid DXBC chunk size: {binary}")
                if data[offset:offset + 4] in [b"SHDR", b"SHEX"]:
                    version = struct.unpack_from("<I", data, offset + 8)[0]
            if version != ((shader_type << 16) | 0x41):
                raise RuntimeError(f"Wrong shader model/type for {binary}: {version}")
            match = re.search(r"const BYTE\s+" + name + r"\[\]\s*=\s*\{([^}]+)\}", header.read_text(), re.S)
            if not match:
                raise RuntimeError(f"FXC header array absent: {header}")
            numbers = [int(value) for value in re.findall(r"\d+", match[1])]
            if bytes(numbers) != data:
                raise RuntimeError(f"FXC header does not match binary: {header}")
            rows = ["    " + ", ".join(map(str, numbers[index:index + 16])) + "," for index in range(0, len(numbers), 16)]
            bindings.append(f"const {name}: &[u8] = &[\n" + "\n".join(rows) + "\n];\n")
            shaders.append({"module": module, "stage": stage, "entryPoint": f"{module}_{stage}", "profile": profile,
                            "constant": name, "bytes": len(data), "sha256": sha256(binary),
                            "headerSha256": sha256(header), "dxbcShaderVersion": hex(version)})
    rust = output / "shaders_bytes.rs"
    rust.write_text("\n".join(bindings))
    manifest = {"crate": "gpui-pre-windows", "crateVersion": "0.3.12",
                "sourceFiles": {name: sha256(source / name) for name in SOURCE_SHA256},
                "shaderFileSha256": sha256(rust),
                "compiler": {"name": "Microsoft FXC Direct3D Shader Compiler10.1", "sdk": provenance,
                             "options": ["/O3"], "nativeD3dCompilerRequired": True},
                "container": {"base": "ubuntu:24.04", "baseDigest": UBUNTU_DIGEST, "wine": "9.0~repack-4build3",
                              "network": "none", "readOnlySource": True, "readOnlyCompiler": True,
                              "readOnlyRootfs": True, "privateWinePrefix": "ephemeral tmpfs"},
                "shaderCount": len(shaders), "shaderBytesTotal": sum(shader["bytes"] for shader in shaders),
                "shaders": shaders, "windowsApplicationRuntimeExecuted": False}
    (output / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    return manifest


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source-dir", type=Path)
    parser.add_argument("--output", type=Path, default=ROOT / "build/windows-cross/gpui-shaders")
    parser.add_argument("--image", default="dringg-fxc:local")
    parser.add_argument("--verify-only", action="store_true", help="validate existing FXC outputs without Docker/downloads")
    args = parser.parse_args()
    source = (args.source_dir or default_source()).resolve()
    output = args.output.resolve()
    cache = ROOT / "build/windows-tools/fxc"
    cache.mkdir(parents=True, exist_ok=True)
    output.mkdir(parents=True, exist_ok=True)
    for name, expected in SOURCE_SHA256.items():
        require_hash(source / name, expected)
    if args.verify_only:
        provenance = json.loads((cache / "provenance.json").read_text())
        for name, expected in COMPILER_SHA256.items():
            require_hash(cache / name, expected)
    else:
        provenance = sdk_tools(cache)
        compile_shaders(source, output, cache, args.image)
    manifest = generate_bindings(source, output, provenance)
    print(json.dumps({"shaderCount": manifest["shaderCount"], "shaderBytesTotal": manifest["shaderBytesTotal"],
                      "shaderFileSha256": manifest["shaderFileSha256"], "output": str(output)}, indent=2))


if __name__ == "__main__":
    main()
