"""M18. A correct title, version string and manifest cannot mask a stale DWORD."""
from pathlib import Path
import subprocess
import sys
import tempfile

exe = Path("build/HtmlToXls.exe")
data = exe.read_bytes()
signature = bytes.fromhex("bd04effe 00000100")
assert data.count(signature)==1
fixed = data.index(signature)
with tempfile.TemporaryDirectory(dir=exe.parent) as directory:
    path = Path(directory)/exe.name
    for field,offset in (("FileVersion",12), ("ProductVersion",20)):
        changed = bytearray(data)
        changed[fixed+offset+2] ^= 1  # Change only the patch number in the LS DWORD.
        path.write_bytes(changed)
        result = subprocess.run([sys.executable,"scripts/check_pe.py",path],
                                text=True,capture_output=True,timeout=15)
        assert result.returncode==1 and f"VS_FIXEDFILEINFO {field} 数字版本" in result.stderr, result
print("PASS M18 单独改动文件或产品数字版本均被 PE 检查拒绝")
