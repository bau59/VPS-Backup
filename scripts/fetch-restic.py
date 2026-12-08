#!/usr/bin/env python3
import argparse
import bz2
import hashlib
import io
import os
import pathlib
import urllib.request
import zipfile

VERSION = "0.20.0"
RELEASE_URL = f"https://github.com/restic/restic/releases/download/v{VERSION}"

ASSETS = {
    ("windows", "amd64"): (
        f"restic_{VERSION}_windows_amd64.zip",
        "bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe",
    ),
    ("linux", "amd64"): (
        f"restic_{VERSION}_linux_amd64.bz2",
        "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7",
    ),
    ("linux", "arm64"): (
        f"restic_{VERSION}_linux_arm64.bz2",
        "1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef",
    ),
    ("darwin", "amd64"): (
        f"restic_{VERSION}_darwin_amd64.bz2",
        "21f0070ef2bc6f3da2e33c070628e3e026e5237ba5fcddb1f9e0e8cabdd809d5",
    ),
    ("darwin", "arm64"): (
        f"restic_{VERSION}_darwin_arm64.bz2",
        "0962c515acd9fb6937a658e9d8505200f72a6a0c6a2d334c0290b8002377dfb7",
    ),
}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--os", required=True, choices=("windows", "linux", "darwin"))
    parser.add_argument("--arch", required=True, choices=("amd64", "arm64"))
    args = parser.parse_args()

    key = (args.os, args.arch)
    if key not in ASSETS:
        raise SystemExit(f"unsupported Restic platform: {args.os}/{args.arch}")

    asset, expected_sha256 = ASSETS[key]
    url = f"{RELEASE_URL}/{asset}"
    print(f"Downloading Restic {VERSION}: {asset}")
    with urllib.request.urlopen(url, timeout=120) as response:
        archive = response.read()

    actual_sha256 = hashlib.sha256(archive).hexdigest()
    if actual_sha256 != expected_sha256:
        raise SystemExit(
            f"Restic checksum mismatch: expected {expected_sha256}, got {actual_sha256}"
        )

    if args.os == "windows":
        with zipfile.ZipFile(io.BytesIO(archive)) as bundle:
            candidates = [name for name in bundle.namelist() if name.lower().endswith(".exe")]
            if len(candidates) != 1:
                raise SystemExit(f"expected one Restic executable in archive, found {candidates}")
            binary = bundle.read(candidates[0])
        filename = "restic.exe"
    else:
        binary = bz2.decompress(archive)
        filename = "restic"

    destination = pathlib.Path("internal/restic/bin") / filename
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_bytes(binary)
    if args.os != "windows":
        destination.chmod(0o755)
    print(f"Verified Restic {VERSION} installed at {destination}")


if __name__ == "__main__":
    main()
