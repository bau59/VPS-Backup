import os
import pathlib
import subprocess

expected = os.environ["EXPECTED_VERSION"]
binary = pathlib.Path(os.environ["APP_BINARY"]).resolve()
actual = subprocess.check_output(
    [str(binary), "--version"], text=True, timeout=30
).strip()
if actual != expected:
    raise SystemExit(f"Executable version {actual!r} does not match {expected!r}")
print(f"Verified executable version: {actual}")
