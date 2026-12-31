#!/usr/bin/env bash
set -euo pipefail
cd -- "$(dirname -- "$0")"
mkdir -p build/{tmp,home,cache,readback}
export HOME="$PWD/build/home" TMPDIR="$PWD/build/tmp" GOCACHE="$PWD/build/cache"
export PATH="$PWD/tools/go/bin:$PATH"
export GOENV=off GOFLAGS=-buildvcs=false GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off
export CGO_ENABLED=0 GOOS=linux GOARCH=amd64
export PYTHONUTF8=1 PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1
unset PYTHONOPTIMIZE
[[ -x tools/go/bin/go ]] || { echo "缺少 tools/go/bin/go" >&2; exit 1; }
for tool in go python3 gcc libreoffice pdftotext pdftoppm objdump sha256sum; do
    command -v "$tool" >/dev/null || { echo "缺少 $tool" >&2; exit 1; }
done
release=v2.0.14
for doc in README.md TASK.md; do
    [[ -f "$doc" ]] || continue
    grep -Fq "# HtmlToXls $release" "$doc" && grep -Fq "${release#v}.0" "$doc" || {
        echo "$doc 的产品版本或数字版本不一致" >&2; exit 1
    }
done
go version
go vet ./...
go test -count=1 -timeout=120s -v ./... | tee build/linux-tests.txt
go build -trimpath -o build/html2xls_cli ./cmd/cli
gcc -Wall -Wextra -O2 -shared -fPIC tests/lo_local.c -o build/lo_local.so
python3 tests/verify.py | tee build/readback-tests.txt

export GOOS=windows
python3 tests/resources.py
{
    go version
    go env GOOS GOARCH CGO_ENABLED
    echo "go build -trimpath -ldflags '-s -w -H=windowsgui'"
} >build/windows-compiler.txt
go vet ./...
go build -trimpath -ldflags '-s -w -H=windowsgui' -o build/HtmlToXls.exe ./cmd/desktop
objdump -x build/HtmlToXls.exe >build/objdump.txt
grep -q 'file format pei-x86-64' build/objdump.txt
grep -Eq '^Subsystem[[:space:]]+00000002' build/objdump.txt
python3 tests/pe.py build/HtmlToXls.exe | tee build/pe-tests.txt
sha256sum build/HtmlToXls.exe | sed 's|  build/|  |' >build/HtmlToXls.sha256
cp build/HtmlToXls.exe build/HtmlToXls.publish
mv -f build/HtmlToXls.publish HtmlToXls.exe
sha256sum -c build/HtmlToXls.sha256
echo "HtmlToXls $release 全部检查通过"
