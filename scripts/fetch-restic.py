#!/usr/bin/env python3
import argparse
import bz2
import hashlib
import io
import os
import pathlib
import shutil
import tarfile
import urllib.request
import zipfile

RESTIC_VERSION = "0.20.0"
RESTIC_RELEASE_URL = f"https://github.com/restic/restic/releases/download/v{RESTIC_VERSION}"
REST_SERVER_VERSION = "0.15.0"
REST_SERVER_RELEASE_URL = f"https://github.com/restic/rest-server/releases/download/v{REST_SERVER_VERSION}"

RESTIC_ASSETS = {
    ("windows", "amd64"): (
        f"restic_{RESTIC_VERSION}_windows_amd64.zip",
        "bba9061c3dce081701ab353ec8cb73a78be73b71a538aad560f2d1067602b7fe",
    ),
    ("linux", "amd64"): (
        f"restic_{RESTIC_VERSION}_linux_amd64.bz2",
        "0ccd9fa7885074a24603b051e01bf9bd8b5e45d6a1791e9d9887e9e9372107f7",
    ),
    ("linux", "arm64"): (
        f"restic_{RESTIC_VERSION}_linux_arm64.bz2",
        "1188daded239bccb5952a01d2ad33e77a0d3dc34f9d9fc1e7fdda618d44938ef",
    ),
    ("darwin", "amd64"): (
        f"restic_{RESTIC_VERSION}_darwin_amd64.bz2",
        "21f0070ef2bc6f3da2e33c070628e3e026e5237ba5fcddb1f9e0e8cabdd809d5",
    ),
    ("darwin", "arm64"): (
        f"restic_{RESTIC_VERSION}_darwin_arm64.bz2",
        "0962c515acd9fb6937a658e9d8505200f72a6a0c6a2d334c0290b8002377dfb7",
    ),
}


def download(url):
    with urllib.request.urlopen(url, timeout=120) as response:
        return response.read()


def write_binary(destination, data):
    destination = pathlib.Path(destination)
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_bytes(data)
    if os.name != "nt":
        destination.chmod(0o755)
    print(f"Installed {destination}")


def fetch_restic(os_name, arch, destination):
    key = (os_name, arch)
    if key not in RESTIC_ASSETS:
        raise SystemExit(f"unsupported Restic platform: {os_name}/{arch}")
    asset, expected_sha256 = RESTIC_ASSETS[key]
    archive = download(f"{RESTIC_RELEASE_URL}/{asset}")
    actual_sha256 = hashlib.sha256(archive).hexdigest()
    if actual_sha256 != expected_sha256:
        raise SystemExit(f"Restic checksum mismatch for {asset}: expected {expected_sha256}, got {actual_sha256}")
    if os_name == "windows":
        with zipfile.ZipFile(io.BytesIO(archive)) as bundle:
            candidates = [name for name in bundle.namelist() if name.lower().endswith(".exe")]
            if len(candidates) != 1:
                raise SystemExit(f"expected one Restic executable in archive, found {candidates}")
            binary = bundle.read(candidates[0])
    else:
        binary = bz2.decompress(archive)
    write_binary(destination, binary)


def fetch_rest_server(os_name, arch):
    asset = f"rest-server_{REST_SERVER_VERSION}_{os_name}_{arch}.tar.gz"
    sums = download(f"{REST_SERVER_RELEASE_URL}/SHA256SUMS").decode("utf-8")
    expected = None
    for line in sums.splitlines():
        fields = line.split()
        if len(fields) >= 2 and fields[-1].lstrip("*") == asset:
            expected = fields[0]
            break
    if not expected:
        raise SystemExit(f"rest-server checksum is missing for {asset}")
    archive = download(f"{REST_SERVER_RELEASE_URL}/{asset}")
    actual = hashlib.sha256(archive).hexdigest()
    if actual != expected:
        raise SystemExit(f"rest-server checksum mismatch for {asset}: expected {expected}, got {actual}")

    executable = "rest-server.exe" if os_name == "windows" else "rest-server"
    with tarfile.open(fileobj=io.BytesIO(archive), mode="r:gz") as bundle:
        candidates = [member for member in bundle.getmembers()
                      if member.isfile() and pathlib.PurePosixPath(member.name).name == executable]
        if len(candidates) != 1:
            raise SystemExit(f"expected one {executable} in archive, found {[item.name for item in candidates]}")
        stream = bundle.extractfile(candidates[0])
        if stream is None:
            raise SystemExit(f"cannot read {executable} from archive")
        binary = stream.read()
    destination = pathlib.Path("internal/restserver/bin") / executable
    write_binary(destination, binary)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--os", required=True, choices=("windows", "linux", "darwin"))
    parser.add_argument("--arch", required=True, choices=("amd64", "arm64"))
    args = parser.parse_args()

    local_filename = "restic.exe" if args.os == "windows" else "restic"
    fetch_restic(args.os, args.arch, pathlib.Path("internal/restic/bin") / local_filename)

    for arch in ("amd64", "arm64"):
        destination = pathlib.Path("internal/restic/bin/remote") / f"linux-{arch}" / "restic"
        if args.os == "linux" and args.arch == arch:
            destination.parent.mkdir(parents=True, exist_ok=True)
            shutil.copyfile(pathlib.Path("internal/restic/bin/restic"), destination)
        else:
            fetch_restic("linux", arch, destination)

    fetch_rest_server(args.os, args.arch)


if __name__ == "__main__":
    main()
