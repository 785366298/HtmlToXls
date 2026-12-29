"""Fetch the official Linux x86_64 Zig toolchain. Exit 75 only for network failure."""
from pathlib import Path
import hashlib
import json
import re
import shutil
import subprocess
import tarfile
import tempfile

TOOLS = Path("tools")
VERSION = "0.13.0"
BASE = f"zig-linux-x86_64-{VERSION}"
INDEX = TOOLS/"index.json"
ARCHIVE = TOOLS/(BASE+".tar.xz")
BINARY = TOOLS/BASE/"zig"


def download(url, path, limit):
    tmp = path.with_suffix(path.suffix+".part")
    try:
        outcome = subprocess.run(["curl", "-q", "--fail", "--silent", "--show-error",
                                  "--proto", "=https", "--connect-timeout", "12",
                                  "--max-time", str(limit), "-o", tmp, url])
        if outcome.returncode in (5, 6, 7, 28):
            raise SystemExit(75)
        outcome.check_returncode()
        tmp.replace(path)
    finally:
        tmp.unlink(missing_ok=True)


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1048576), b""):
            h.update(block)
    return h.hexdigest()


def prepare():
    TOOLS.mkdir(exist_ok=True)
    if not INDEX.is_file():
        download("https://ziglang.org/download/index.json", INDEX, 30)
    metadata = json.loads(INDEX.read_bytes())[VERSION]["x86_64-linux"]
    url = f"https://ziglang.org/download/{VERSION}/{ARCHIVE.name}"
    if metadata["tarball"] != url or not re.fullmatch("[a-f0-9]{64}", metadata["shasum"]):
        raise SystemExit("Zig 官方索引的下载地址或摘要有误")
    if not ARCHIVE.is_file():
        download(url, ARCHIVE, 360)
    if digest(ARCHIVE) != metadata["shasum"]:
        raise SystemExit("Zig SHA-256 校验失败，已停止")
    stamp = BINARY.parent/".verified"
    if not (BINARY.is_file() and stamp.is_file() and stamp.read_text() == metadata["shasum"]):
        with tempfile.TemporaryDirectory(dir=TOOLS) as d:
            with tarfile.open(ARCHIVE, "r:xz") as tar:
                tar.extractall(d, filter="data")
            if BINARY.parent.exists():
                shutil.rmtree(BINARY.parent)
            (Path(d)/BASE).rename(BINARY.parent)
        stamp.write_text(metadata["shasum"])
    if subprocess.check_output([BINARY, "version"], text=True).strip() != VERSION:
        raise SystemExit("Zig 版本不符")
    print("Zig", VERSION, "SHA-256", metadata["shasum"])


if __name__ == "__main__":
    prepare()
