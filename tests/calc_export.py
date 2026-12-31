"""Isolate LibreOffice exports for the build and the independent probes."""
from pathlib import Path
import os
import signal
import subprocess
import tempfile

BUILD = Path(__file__).resolve().parents[1] / "build"


def export(files, fmt, output, *, timeout=100):
    # Calc locks the output filename independently of its user profile.
    # An interrupted run must never reuse a lock or publish a partial batch.
    output.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(dir=BUILD, prefix="calc-") as work:
        profile = Path(work).resolve() / "profile"
        out = profile.parent / "out"
        out.mkdir()
        env = dict(os.environ, LD_PRELOAD=str((BUILD / "lo_local.so").resolve()),
                   SAL_USE_VCLPLUGIN="svp")
        args = ["libreoffice", "-env:UserInstallation="+profile.as_uri(),
                "--headless", "--convert-to", fmt, "--outdir", out, *files]
        with subprocess.Popen(args, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              text=True, start_new_session=True) as proc:
            try:
                stdout, stderr = proc.communicate(timeout=timeout)
            except subprocess.TimeoutExpired:
                # Stop the launcher and its worker before deleting their directory.
                os.killpg(proc.pid, signal.SIGKILL)
                proc.communicate()
                raise
        results = [out / (f.stem+"."+fmt) for f in files]
        signature = {"pdf": b"%PDF-", "xlsx": b"PK\x03\x04"}[fmt]
        for path in results:
            assert proc.returncode == 0 and path.is_file(), (path, stdout, stderr)
            with path.open("rb") as f:
                assert f.read(len(signature)) == signature, path
        for path in results:
            path.replace(output / path.name)
    return [output / path.name for path in results]
