#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
mkdir -p build tools
export TMPDIR="$PWD/build" HOME="$PWD/build"
export XDG_CACHE_HOME="$PWD/build/cache" XDG_CONFIG_HOME="$PWD/build/config"
export ZIG_GLOBAL_CACHE_DIR="$PWD/build/zig-global" ZIG_LOCAL_CACHE_DIR="$PWD/build/zig-local"
export PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
export LC_ALL=C.UTF-8

core=(html2xls_core.c biff8.c)
flags=(-std=c11 -Wall -Wextra -Werror -pedantic)
echo '[1/4] C11 核心测试（AddressSanitizer + UndefinedBehaviorSanitizer）'
gcc "${flags[@]}" -O1 -I. -no-pie -fno-omit-frame-pointer -fsanitize=address,undefined \
    -fno-sanitize-recover=all tests/test_core.c "${core[@]}" -o build/test_core
# LeakSanitizer cannot enumerate processes inside this build sandbox.
ASAN_OPTIONS=detect_leaks=0 ./build/test_core
gcc "${flags[@]}" -O2 -I. tests/allocations.c "${core[@]}" \
    -Wl,--wrap=malloc,--wrap=calloc,--wrap=realloc,--wrap=free -o build/test_allocations
./build/test_allocations | tee build/allocations.txt
gcc "${flags[@]}" -O2 -I. -fshort-wchar -Wno-unused-parameter -Wno-cast-function-type \
    tests/winmock.c "${core[@]}" -o build/test_windows
./build/test_windows

echo '[2/4] 内部测试程序、异常输入、LibreOffice 读回和压力测试'
gcc "${flags[@]}" -O2 cli.c "${core[@]}" -o build/html2xls_cli
python3 tests/run.py

echo '[3/4] HtmlToXls v1.1.6 Windows x86_64 GUI'
if python3 scripts/zig.py; then
    compiler='Zig 0.13.0'
    python3 scripts/resources.py
    # Pass the subsystem and CRT-free entry to the linker explicitly.
    # With Zig 0.13, -static alone still pulls in the MinGW UCRT.
    tools/zig-linux-x86_64-0.13.0/zig cc -target x86_64-windows-gnu -std=c11 \
        -O2 -Wall -Wextra -Werror -s -static -nostdlib -ffreestanding -fno-builtin \
        -DHTX_FREESTANDING -DHTX_ZIG -Wl,--subsystem,windows -Wl,-e,win_entry \
        "${core[@]}" main_win32.c win_runtime.c build/html2xls.res \
        -luser32 -lgdi32 -lshell32 -lcomdlg32 -lkernel32 -o build/HtmlToXls.exe
else
    rc=$?
    if [[ "$rc" != 75 || "${REQUIRE_ZIG:-0}" == 1 ]]; then
        echo '无法准备已校验的 Zig 0.13.0，构建停止。' >&2
        exit "$rc"
    fi
    compiler='Clang + LLD（离线，未运行 Zig）'
    echo "Zig 官方下载网络不可用，改用 $compiler" >&2
    python3 scripts/offline_win.py
fi

echo '[4/4] 验证 PE 架构、子系统、DLL、图标、版本和 DPI 清单'
python3 scripts/check_pe.py
python3 tests/pe_versions.py
mv -f build/HtmlToXls.exe HtmlToXls.exe
printf '%s\n' "$compiler" > build/windows-compiler.txt
sha256sum HtmlToXls.exe build/synthetic.xls > build/checksums.txt
sha256sum -c build/checksums.txt
echo "构建与测试通过，Windows 编译器为 $compiler"
