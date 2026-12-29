"""Create import libraries from the Win64 declarations in this repository."""
from pathlib import Path
import re
import subprocess
from resources import generate

out = Path("build/win")
out.mkdir(exist_ok=True, parents=True)
generate()
imports = {}
for line in Path("win_minimal.h").read_text().splitlines():
    entry = re.match(r"^([A-Z0-9]+)\([^,]+, (\w+), ", line)
    if entry:
        imports.setdefault(entry[1], []).append(entry[2])
libs = []
for dll, names in imports.items():
    definition = out/(dll+".def")
    definition.write_text("LIBRARY "+dll+".dll\nEXPORTS\n"+"\n".join(names)+"\n")
    lib = out/(dll+".lib")
    subprocess.run(["ld.lld", "-flavor", "link", "/lib", "/machine:x64",
                    "/def:"+str(definition), "/out:"+str(lib)], check=True)
    libs.append(lib)
objects = []
for source in ("html2xls_core", "biff8", "main_win32", "win_runtime"):
    obj = out/(source+".obj")
    subprocess.run(["clang", "--target=x86_64-windows-gnu", "-std=c11", "-O2", "-ffreestanding",
                    "-fno-builtin", "-fno-stack-protector", "-DHTX_FREESTANDING", "-Wall",
                    "-Wextra", "-Werror", "-c", source+".c", "-o", obj], check=True)
    objects.append(obj)
subprocess.run(["ld.lld", "-flavor", "link", "/entry:win_entry", "/machine:x64", "/nodefaultlib",
                "/subsystem:windows", "/dynamicbase", "/nxcompat", "/timestamp:0",
                "/out:build/HtmlToXls.exe", *objects, "build/html2xls.res", *libs], check=True)
