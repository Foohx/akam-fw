#!/usr/bin/env bash
# Build LINK STUBS of the camera's shared libraries from the symbol list (toolchain/stubs/symbols.txt), with the pinned
# uClibc toolchain. A stub has the same file name, soname (or none), exported dynamic symbols (kind, binding, visibility,
# size of data objects) as the real library, and NOTHING else: every function is one `bx lr`, every data object is zeroed
# space. No file of the camera is read. They exist so that CI (which has no vendor file) can link akamd: the program is
# byte for byte the one linked against the real libraries (tools/ci/stub_check_rot2k.sh proves it against the golden).
# NEVER put a stub on a camera: it does nothing.
#   platforms/anyka-ak3918av130/toolchain/make_stubs.sh OUT_DIR
# OUT_DIR gets the libraries directly (use it as VENDOR) and libuClibc-1.0.31.so (use it as CAMERA_LIBC).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/../../.." && pwd)"
die() { echo "make_stubs: error: $*" >&2; exit 1; }
out="${1:-}"
[ -n "$out" ] || die "usage: $0 OUT_DIR"
list="${STUB_SYMBOLS:-$here/stubs/symbols.txt}"
TC="$root/tools/.toolchain/armv5-eabi--uclibc--stable-2018.11-1/bin"
[ -x "$TC/arm-linux-gcc" ] || die "toolchain missing: run fetch_toolchain.sh"
[ -f "$list" ] || die "symbol list missing: $list"
mkdir -p "$out"
work="$(mktemp -d "$out/.stubs.XXXXXX")"
trap 'rm -rf "$work"' EXIT

# One assembly file per library: `lib` lines start a file, symbol lines are appended to it.
LC_ALL=C awk -v dir="$work" '
    /^#/ || NF == 0 { next }
    $1 == "lib" { if (f) close(f); f = dir "/" $2 ".s"; print $2, $3 >> (dir "/index");
                  print "\t.text\n\t.arch armv5te\n\t.syntax unified\n\t.arm" > f; next }
    NF == 5 && f {
        k = $1; b = $2; v = $3; sz = $4; n = $5
        if (k ~ /[fon]/) {   # undefined reference: a data word that uses the symbol
            if (b == "W") print "\t.weak " n > f
            if (k != "n") print "\t.type " n "," (k == "f" ? "%function" : "%object") > f
            print "\t.data\n\t.word " n > f
            next }
        if (b == "W") print "\t.weak " n > f; else print "\t.globl " n > f
        if (v == "P") print "\t.protected " n > f
        if (k == "F") { print "\t.text\n\t.type " n ",%function\n\t.size " n "," sz "\n" n ":\n\tbx lr" > f }
        else if (k == "O") { print "\t.bss\n\t.balign 4\n\t.type " n ",%object\n\t.size " n "," sz "\n" n ":" > f; if (sz > 0) print "\t.space " sz > f }
        else if (k == "T") { print "\t.section .tbss,\"awT\",%nobits\n\t.balign 4\n\t.type " n ",%tls_object\n\t.size " n "," sz "\n" n ":" > f; if (sz > 0) print "\t.space " sz > f }
        else { print "\t.text\n" n ":" > f }
        next }
    { print "make_stubs: bad line: " $0 > "/dev/stderr"; exit 1 }' "$list"
[ -s "$work/index" ] || die "no library in $list"

while read -r name soname; do
    flags=()
    [ "$soname" = - ] || flags+=("-Wl,-soname,$soname")
    "$TC/arm-linux-gcc" -march=armv5te -mfloat-abi=soft -nostdlib -shared -Wl,--build-id=none -Wl,-z,noexecstack \
        "${flags[@]}" -o "$work/$name" "$work/$name.s"
    "$TC/arm-linux-strip" --strip-unneeded --remove-section=.comment "$work/$name"
    mv -f "$work/$name" "$out/$name"
done <"$work/index"
echo "make_stubs: $(wc -l <"$work/index") stub libraries in $out"
