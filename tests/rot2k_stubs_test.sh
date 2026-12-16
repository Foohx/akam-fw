#!/usr/bin/env bash
# The 2K akamd links against STUBS of the camera's libraries (platforms/anyka-ak3918av130/toolchain/make_stubs.sh, from the
# versioned symbol list) in CI, where no vendor file exists. This test rebuilds akamd and the helpers that way and compares
# them with tests/golden/rot2k_app.golden, which was made with the REAL libraries: any difference fails. It also checks the
# list and the stubs hold nothing but interface names. Skipped when the pinned uClibc toolchain is not fetched
# (platforms/anyka-ak3918av130/toolchain/fetch_toolchain.sh) or third_party/smolrtsp is not checked out.
# Group "rot2k".
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
LIST=$REPO/platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt
TC=$REPO/tools/.toolchain/armv5-eabi--uclibc--stable-2018.11-1

PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   - $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL - $1"; }
check() { local d=$1; shift; if "$@"; then ok "$d"; else ko "$d"; fi; }

echo "== the symbol list holds only interface names"
check "every line is a comment, a lib line or 'kind bind vis size name'" \
    bash -c "! grep -vE '^(#.*|lib [A-Za-z0-9_.+-]+ [A-Za-z0-9_.+-]+|  [FONTfon] [GW] [DP] [0-9]+ [A-Za-z_][A-Za-z0-9_.]*)\$' '$LIST'"
check "the list is small" bash -c "[ \$(wc -c <'$LIST') -lt 200000 ]"
check "the 14 link libraries and the libc are listed" bash -c "[ \$(grep -c '^lib ' '$LIST') = 15 ]"

if [ ! -x "$TC/bin/arm-linux-gcc" ]; then
    echo "skip: the 2K uClibc toolchain is not fetched (platforms/anyka-ak3918av130/toolchain/fetch_toolchain.sh)"
    echo "rot2k_stubs_test: $PASS passed, $FAIL failed"
    [ "$FAIL" = 0 ]
    exit
fi
if [ ! -d "$REPO/third_party/smolrtsp/build/_deps" ]; then
    echo "skip: third_party/smolrtsp is not checked out (tools/build/bootstrap.sh)"
    echo "rot2k_stubs_test: $PASS passed, $FAIL failed"
    [ "$FAIL" = 0 ]
    exit
fi

echo "== the stubs"
STUBS=$(mktemp -d "${TMPDIR:-/tmp}/akam-stubs.XXXXXX")
trap 'rm -rf "$STUBS"' EXIT
bash "$REPO/platforms/anyka-ak3918av130/toolchain/make_stubs.sh" "$STUBS" >/dev/null
check "a stub holds no code beyond one instruction per function (tiny files)" bash -c "[ \$(wc -c <'$STUBS/libuClibc-1.0.31.so') -lt 100000 ]"
check "a stub library has no soname when the real one has none" bash -c "! '$TC/bin/arm-linux-readelf' -d '$STUBS/libplat_vi.so' | grep -q SONAME"
check "the libc stub has the soname libc.so.0" bash -c "'$TC/bin/arm-linux-readelf' -d '$STUBS/libuClibc-1.0.31.so' | grep -q 'soname: \[libc.so.0\]'"

echo "== akamd and the helpers linked against the stubs are the golden bytes"
check "tools/ci/repro_check_rot2k.sh --stubs: identical to the golden" bash "$REPO/tools/ci/repro_check_rot2k.sh" --stubs

echo
echo "rot2k_stubs_test: $PASS passed, $FAIL failed"
[ "$FAIL" = 0 ]
