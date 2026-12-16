#!/usr/bin/env bash
# Build the assets of one Akam release component into ONE directory (run by CI; also runnable by hand).
#
#   tools/release/make_release.sh firmware  [--stamp S] [--out DIR] [--test]
#   tools/release/make_release.sh assistant [--stamp S] [--out DIR] [--test]
#
# Two components, each with its own version, tag and release (release-please decides both, from the Conventional Commits):
#   firmware   tag firmware-vX.Y.Z. Version file: tools/release/firmware_version. Assets built here: one kit per
#              native-app or card-less appfs camera model (akam-kit-<model>-X.Y.Z.tar.xz, make_kit.sh, or build_kit_2k.sh
#              for the 2K), the source tarball akam-firmware-X.Y.Z-src.tar.gz, LICENSE, THIRD_PARTY_NOTICES.md and
#              SHA256SUMS. The 2K links stubs of the camera's libraries (names only, no vendor file) and must reproduce
#              tests/golden/rot2k_app.golden byte for byte.
#   assistant  tag assistant-vX.Y.Z. Version file: tools/assistant/version.txt (the bash wizard ./akam follows it).
#              Assets: the six binaries and archives akam-<os>-<arch>[.exe|.tar.gz|.zip], LICENSE,
#              THIRD_PARTY_NOTICES.md and SHA256SUMS.
# The version is written WITHOUT the "v" everywhere except the tag (kit name, MANIFEST akam_version, `akam version`).
#
# Release build (default): refuses a dirty tree, a version file that is not plain X.Y.Z and the build overrides
# (AKAM_ALLOW_ANY_GO, AKAM_STRIP, ZIG, AKAM_TARGETS, ...). Output: dist/release/<family>-vX.Y.Z/.
# --stamp S: a CI build of a pull request or a branch: everything is stamped S (for example 0.1.0-pr.abc1234) instead of
#            the version file; the output is dist/release/<family>-vS/. Same checks otherwise.
# --test:    development run: dirty tree allowed, stamped X.Y.Z-test, kit_grade=test, the directory holds
#            TEST_BUILD_NOT_PUBLISHABLE.txt.
# Nothing here tags, signs or uploads: the release workflow (.github/workflows/release.yml) does that.
#
# Environment: SOURCE_DATE_EPOCH (default: commit date), and whatever make_kit.sh / build_assistant.sh read.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
die() { echo "make_release: error: $*" >&2; exit 1; }
log() { echo "make_release: $*"; }
# native_app_model FILE: true when the registry file is a native-app model: no `kind` line, or only `kind=native-app`.
# Anything else (decloud-overlay, an unknown or malformed kind, CRLF or spaces around '=') fails closed.
native_app_model() {
    ! sed 's/\r$//' "$1" | grep -iE '^[[:space:]]*kind[[:space:]]*=' | grep -vE '^[[:space:]]*kind[[:space:]]*=[[:space:]]*native-app[[:space:]]*$' >/dev/null
}
# cardless_appfs_model FILE: true when the registry file says exactly `kind=cardless-appfs` (the 2K), same strictness.
cardless_appfs_model() {
    sed 's/\r$//' "$1" | grep -qE '^kind=cardless-appfs$' \
        && ! sed 's/\r$//' "$1" | grep -iE '^[[:space:]]*kind[[:space:]]*=' | grep -vE '^kind=cardless-appfs$' >/dev/null
}

FAMILY="" OUT="" TEST=0 STAMP_ARG=""
USAGE="usage: $0 firmware|assistant [--stamp S] [--out DIR] [--test]"
while [ $# -gt 0 ]; do
    case "$1" in
        --out) [ $# -ge 2 ] || die "--out needs a directory"; OUT=$2; shift ;;
        --stamp) [ $# -ge 2 ] || die "--stamp needs a version string"; STAMP_ARG=$2; shift ;;
        --test) TEST=1 ;;
        -h | --help) sed -n '2,/^set -euo/p' "$0" | sed '$d;s/^# \{0,1\}//'; exit 0 ;;
        -*) die "unknown option: $1" ;;
        *) [ -z "$FAMILY" ] || die "one family only"; FAMILY=$1 ;;
    esac
    shift
done
[ -n "$FAMILY" ] || die "$USAGE"
case "$FAMILY" in firmware | assistant) ;; *) die "the first argument is the release component: firmware or assistant (got '$FAMILY')" ;; esac
[ -z "$STAMP_ARG" ] || [ "$TEST" = 0 ] || die "--stamp and --test exclude each other"
case "$STAMP_ARG" in *[!A-Za-z0-9._+-]*) die "bad --stamp '$STAMP_ARG'" ;; esac

case "$FAMILY" in
    firmware) VERSION_FILE="$ROOT/tools/release/firmware_version" ;;
    assistant) VERSION_FILE="$ROOT/tools/assistant/version.txt" ;;
esac
VERSION="$(head -1 "$VERSION_FILE" 2>/dev/null | tr -d '[:space:]')"
printf '%s\n' "$VERSION" | grep -qE '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' \
    || die "$VERSION_FILE does not hold a plain X.Y.Z version (it is managed by release-please; got '$VERSION')"
for t in git tar gzip sha256sum; do command -v "$t" >/dev/null 2>&1 || die "required tool '$t' not found"; done
git -C "$ROOT" rev-parse HEAD >/dev/null 2>&1 || die "not a git checkout"

STAMP="${STAMP_ARG:-$VERSION}"
STAMPED=()   # a CI build of a pull request: gather_release.sh accepts X.Y.Z-<suffix>
[ -z "$STAMP_ARG" ] || STAMPED=(--stamped)
GRADE="release"
if [ "$TEST" = 1 ]; then
    GRADE="test"
    STAMP="$VERSION-test"
    export AKAM_KIT_ALLOW_DIRTY=1 AKAM_ALLOW_DIRTY=1
    log "TEST mode: everything is stamped $STAMP and is not a release"
else
    [ -z "$(git -C "$ROOT" status --porcelain)" ] || die "the working tree is not clean (commit or remove changes; --test for a development run)"
    # ZIG is exported by tools/build/env.sh: the pinned Zig is fine, any other one is an override.
    if [ -n "${ZIG:-}" ]; then
        zv="$(sed -n 's/^ZIG_VERSION=//p' "$ROOT/tools/build/deps.lock" 2>/dev/null | head -1)" || zv=""
        pz="$ROOT/tools/.toolchain/zig-$zv-x86_64-linux/zig"
        { [ -n "$zv" ] && [ -e "$pz" ] && [ "$(readlink -f -- "$ZIG")" = "$(readlink -f -- "$pz")" ]; } \
            || die "ZIG is set to a Zig other than the pinned one ($ZIG): unset it for a release"
    fi
    for v in AKAM_ALLOW_ANY_GO AKAM_STRIP AKAM_TARGETS AKAM_KIT_NO_BUILD AKAM_KIT_ALLOW_DIRTY AKAM_ALLOW_DIRTY \
        AKAM_KIT_CHECK_TIME32 SKIP_SOURCE_PROOFS AKAM_ROT2K_BUSYBOX_SHA256_TEST_ONLY AK_RTSP_BIN FLASH_TOOL_BIN DROPBEAR_MULTI; do
        [ -z "${!v:-}" ] || die "$v is set: build overrides are for test builds, never for a release (unset it)"
    done
fi
if [ -z "$OUT" ]; then
    OUT="$ROOT/dist/release/$FAMILY-v$STAMP"
else
    case "$OUT" in /*) ;; *) OUT="$PWD/$OUT" ;; esac
    OUT="${OUT%/}"
fi

EPOCH="${SOURCE_DATE_EPOCH:-$(git -C "$ROOT" log -1 --format=%ct)}"
export SOURCE_DATE_EPOCH="$EPOCH"
mkdir -p "$ROOT/dist" "$(dirname "$OUT")"
WORK="$(mktemp -d "$ROOT/dist/.release-work.XXXXXX")"
trap 'chmod -R u+w "$WORK" 2>/dev/null; rm -rf "$WORK"' EXIT

if [ "$FAMILY" = firmware ]; then
    mkdir -p "$WORK/kit"
    n=0
    for f in "$HERE"/models/*.txt; do
        [ -f "$f" ] || continue
        # a decloud-overlay model keeps the stock app (no kit); a card-less appfs model (the 2K) is built from the sources
        # against link stubs of the camera's libraries (build_kit_2k.sh: no vendor file, proved identical to the golden)
        m="$(basename "$f" .txt)"
        if native_app_model "$f"; then
            log "kit $m $STAMP"
            AKAM_KIT_VERSION="$STAMP" bash "$HERE/make_kit.sh" --model "$m" --out "$WORK/kit.$m"
        elif cardless_appfs_model "$f"; then
            log "kit $m $STAMP (card-less appfs, link stubs)"
            bash "$HERE/build_kit_2k.sh" --model "$m" "$STAMP" "$WORK/kit.$m"
        else
            continue
        fi
        cp "$WORK/kit.$m/akam-kit-$m-$STAMP.tar.xz" "$WORK/kit/"
        n=$((n + 1))
    done
    [ "$n" -gt 0 ] || die "no native-app model in tools/release/models/"
    log "source tarball (HEAD $(git -C "$ROOT" rev-parse --short HEAD))"
    git -C "$ROOT" archive --format=tar --prefix="akam-firmware-$STAMP/" HEAD | gzip -n -9 >"$WORK/source.tar.gz"
    bash "$HERE/gather_release.sh" firmware "$STAMP" --kit-dir "$WORK/kit" --source "$WORK/source.tar.gz" --out "$OUT" --grade "$GRADE" "${STAMPED[@]}"
else
    log "assistant $STAMP"
    AKAM_VERSION="$STAMP" bash "$HERE/build_assistant.sh" --out "$WORK/assistant"
    bash "$HERE/gather_release.sh" assistant "$STAMP" --assistant-dir "$WORK/assistant" --out "$OUT" --grade "$GRADE" "${STAMPED[@]}"
fi
log "done: $OUT"
