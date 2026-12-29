from pathlib import Path
import re
import subprocess

p = subprocess.check_output(["objdump", "-p", "build/HtmlToXls.exe"], text=True)
Path("build/objdump.txt").write_text(p)
if not re.search(r"file format pei-x86-64\b", p):
    raise SystemExit("PE 架构不是 x86-64")
if not re.search(r"^Subsystem\s+00000002\s+\(Windows GUI\)", p, re.M):
    raise SystemExit("PE 子系统不是 Windows GUI")
dlls = {x.upper() for x in re.findall(r"DLL Name:\s*(\S+)", p)}
system = {"KERNEL32.DLL", "USER32.DLL", "GDI32.DLL", "COMDLG32.DLL", "SHELL32.DLL"}
if not dlls or not dlls <= system:
    raise SystemExit("DLL 检查失败 " + str(dlls-system))
for name in ("GetOpenFileNameW", "GetSaveFileNameW", "CreateThread", "DragQueryFileW",
             "CommandLineToArgvW", "MoveFileExW"):
    if name not in p:
        raise SystemExit("缺少 Windows 接口 "+name)
if "HtmlToXls v1.0".encode("utf-16le") not in Path("build/HtmlToXls.exe").read_bytes():
    raise SystemExit("缺少 v1.0 标题")
print("PASS objdump: pei-x86-64, Windows GUI,", ", ".join(sorted(dlls)))
