#!/usr/bin/env bash
# Build the release kit of the card-less 2K from the sources alone, with NO vendor file (run by make_release.sh in CI;
# also runnable by hand):
#
#   tools/release/build_kit_2k.sh VERSION OUT_DIR [--model ID]
#
# Steps: fetch the pinned uClibc toolchain (sha256-checked) -> link stubs of the camera's libraries from
# platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt (names only) -> build akamd and its helpers against them
# -> REFUSE unless akamd is byte for byte the golden of tests/golden/rot2k_app.golden (the golden was made with the real
# libraries, so a stub link that differs in one byte stops the release) -> dropbear (zig) -> the pinned busybox
# (downloaded, sha256-checked) -> make_kit_2k.sh -> verify_kit.sh. OUT_DIR then holds akam-kit-<model>-VERSION.tar.xz.
# Nothing is written to dist/rot2k-app (it may hold your real build): the build goes to build/rot2k-kit/.
# The image of the camera is NOT built here: the user's own appfs, with their own vendor libraries, is assembled on
# their machine (make 2k-appfs, the assistant).
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
PLAT="$ROOT/platforms/anyka-ak3918av130"
die() { echo "build_kit_2k: error: $*" >&2; exit 1; }
log() { echo "build_kit_2k: $*"; }

MODEL=lsc-rotatable-2k-ak3918av130
POS=()
while [ $# -gt 0 ]; do
    case "$1" in
        --model) [ $# -ge 2 ] || die "--model needs an id"; MODEL=$2; shift ;;
        -h | --help) sed -n '2,/^set -euo/p' "$0" | sed '$d;s/^# \{0,1\}//'; exit 0 ;;
        -*) die "unknown option: $1" ;;
        *) POS+=("$1") ;;
    esac
    shift
done
[ "${#POS[@]}" = 2 ] || die "usage: $0 VERSION OUT_DIR [--model ID]"
VERSION=${POS[0]} OUT=${POS[1]}
case "$OUT" in /*) ;; *) OUT="$PWD/$OUT" ;; esac
for t in make sha256sum curl tar bzip2; do command -v "$t" >/dev/null 2>&1 || die "required tool '$t' not found"; done

log "uClibc toolchain"
bash "$PLAT/toolchain/fetch_toolchain.sh" >/dev/null

BUILD="$ROOT/build/rot2k-kit"
APPDIST="$BUILD/app-dist"
rm -rf "$BUILD"
mkdir -p "$BUILD"
log "link stubs"
bash "$PLAT/toolchain/make_stubs.sh" "$BUILD/stubs" >/dev/null
log "akamd and helpers against the stubs"
make -C "$PLAT" poc3-dist SMOLRTSP="$ROOT/third_party/smolrtsp" OUT="$BUILD/out" PUBLISH_DIR="$APPDIST" \
    VENDOR="$BUILD/stubs" CAMERA_LIBC="$BUILD/stubs/libuClibc-1.0.31.so" CAMERA_LIBC_STUB=1 >/dev/null
want="$(sed -n 's/^rtsp=//p' "$ROOT/tests/golden/rot2k_app.golden" | head -1)"
got="$(sha256sum "$APPDIST/akamd" | cut -d' ' -f1)"
[ "$got" = "$want" ] || die "akamd sha256 $got differs from tests/golden/rot2k_app.golden ($want): the stub link does not reproduce the real build, or the golden is stale (update it in a reviewed commit)"
for k in sntp:akam-sntp mic:akam-mic led:akam-led; do
    w="$(sed -n "s/^${k%%:*}=//p" "$ROOT/tests/golden/rot2k_app.golden" | head -1)"
    g="$(sha256sum "$APPDIST/${k#*:}" | cut -d' ' -f1)"
    [ "$g" = "$w" ] || die "${k#*:} sha256 $g differs from the golden ($w)"
done
log "akamd and the helpers match the golden"

log "dropbear"
rm -rf "$ROOT/dist/dropbear"
bash "$ROOT/tools/dropbear/build_dropbear.sh" >/dev/null

# The pinned static busybox (open source, built by a third party): same pin as build_appfs.sh and build_card.sh.
BB_NAME=busybox-1.36.1-ak3918-armv5te-static
BB_SHA256=367d142bf8d25751e4d8c63442ee99779865a10e2073a28b28795510a3091290
BB_URL=https://github.com/alex-so-3/lsc-ak3918-yyos-root/releases/download/busybox-v1.36.1/$BB_NAME
BB="$ROOT/tools/.cache/rot2k/$BB_NAME"
if ! { [ -f "$BB" ] && [ "$(sha256sum "$BB" | cut -d' ' -f1)" = "$BB_SHA256" ]; }; then
    log "busybox: downloading"
    mkdir -p "$(dirname "$BB")"
    curl -fsSL --proto '=https' --tlsv1.2 --retry 3 -o "$BB.part" "$BB_URL" || { rm -f "$BB.part"; die "busybox download failed"; }
    [ "$(sha256sum "$BB.part" | cut -d' ' -f1)" = "$BB_SHA256" ] || { rm -f "$BB.part"; die "busybox sha256 mismatch (expected $BB_SHA256)"; }
    mv "$BB.part" "$BB"
fi

log "kit"
mkdir -p "$OUT"
AKAM_KIT_VERSION="$VERSION" bash "$HERE/make_kit_2k.sh" --model "$MODEL" --out "$OUT" --app-dist "$APPDIST" --busybox "$BB"
vopt=(); [ "${AKAM_KIT_ALLOW_DIRTY:-0}" != 1 ] || vopt=(--allow-test-kit)
bash "$HERE/verify_kit.sh" "${vopt[@]}" --expect-model "$MODEL" "$OUT/akam-kit-$MODEL-$VERSION.tar.xz" >/dev/null || die "verify_kit.sh refused the kit"
log "done: $OUT/akam-kit-$MODEL-$VERSION.tar.xz"
