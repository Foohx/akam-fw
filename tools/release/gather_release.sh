#!/usr/bin/env bash
# Gather one Akam release directory and check it (called by make_release.sh; testable on fake inputs).
# Two release components, each with its own version, tag and directory (dist/release/<family>-vX.Y.Z):
#
#   tools/release/gather_release.sh firmware X.Y.Z --kit-dir DIR --source FILE --out DIR [--grade release|test]  [--stamped]
#   tools/release/gather_release.sh assistant X.Y.Z --assistant-dir DIR --out DIR [--grade release|test]
# --stamped: a CI build of a pull request (make_release.sh --stamp): the version may be X.Y.Z-<suffix>, e.g. 0.1.0-pr.7. Without it a release grade needs plain X.Y.Z.
#
# firmware: DIR gets one kit per camera model akam-kit-<model>-X.Y.Z.tar.xz (from --kit-dir, at least one), the
# source tarball (--source, copied as akam-firmware-X.Y.Z-src.tar.gz), LICENSE and THIRD_PARTY_NOTICES.md (from
# the repository) and ONE SHA256SUMS (sorted by name, `sha256sum` format) covering every file. Every kit is
# re-checked with verify_kit.sh against that SHA256SUMS.
# assistant: DIR gets the assistant files (akam-<os>-<arch>[.exe], archives, LICENSE, THIRD_PARTY_NOTICES.md; from
# --assistant-dir) and ONE SHA256SUMS.
# Both refuse anything that looks like a camera image or dump. An existing DIR is replaced only if it holds
# nothing but known release file names (no subdirectory). It never publishes.
# Grade "release" (default) needs all six assistant targets and release-grade kits; grade "test" is lenient and
# adds TEST_BUILD_NOT_PUBLISHABLE.txt (listed in SHA256SUMS).
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT="$(cd "$HERE/../.." && pwd)"
MARKER=TEST_BUILD_NOT_PUBLISHABLE.txt
TARGETS="linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64"
MODEL_RE='[a-z0-9]+(-[a-z0-9]+)*'

die() { echo "gather_release: error: $*" >&2; exit 1; }
log() { echo "gather_release: $*"; }
# akam-kit-<model>-<version>.tar.xz; the model is 3 to 40 characters (ValidModel in the assistant, make_kit.sh).
is_kit_name() {
    printf '%s\n' "$1" | grep -qE "^akam-kit-$MODEL_RE-[0-9A-Za-z._+-]+\.tar\.xz$" || return 1
    local m
    m="$(printf '%s\n' "$1" | sed -E 's/^akam-kit-(.*)-[0-9A-Za-z._+]+\.tar\.xz$/\1/')"
    [ "${#m}" -ge 3 ] && [ "${#m}" -le 40 ]
}

# The raw binary and the archive file names of the six targets.
target_files() {
    local t
    for t in $TARGETS; do
        case $t in
            windows-*) echo "akam-$t.exe"; echo "akam-$t.zip" ;;
            *) echo "akam-$t"; echo "akam-$t.tar.gz" ;;
        esac
    done
}

# Names that must never be shipped: camera images, dumps and keys.
forbidden_name() {
    case "$(basename "$1")" in
        *.squashfs | *.sqfs | *.bin | *.img | *.dump | *.jffs2 | *.ko | mtd* | *mtdblock* | *.pem | id_rsa* | id_ed25519* | *_host_key*) return 0 ;;
    esac
    return 1
}
refuse_images_in_tar() { # $1 tarball, $2 tar compression flag: no entry may look like an image or dump
    local f=$1 flag=$2 l list
    list="$(tar "-t${flag}f" "$f")" || die "cannot list $(basename "$f") (damaged or not a tar archive)"
    while IFS= read -r l; do
        l="${l%/}"
        # Tiny synthetic test fixtures of the source tree (testdata/, tests/fixtures/) are not camera images.
        if [ "$flag" = z ]; then case "$l" in */testdata/* | */tests/fixtures/*) continue ;; esac; fi
        if forbidden_name "$l"; then die "$(basename "$f") contains a forbidden entry (camera image, dump or key): $l"; fi
    done <<<"$list"
}

check_sums_dir() { # every SHA256SUMS line matches; the file set equals the (name-sorted) list
    local d=$1 have want
    (cd "$d" && sha256sum -c --quiet SHA256SUMS >/dev/null) || die "SHA256SUMS check failed in $d"
    have="$(cd "$d" && LC_ALL=C find . -maxdepth 1 -type f ! -name 'SHA256SUMS*' -printf '%f\n' | LC_ALL=C sort)"
    want="$(sed 's/^[0-9a-f]*  //' "$d/SHA256SUMS")"
    [ "$have" = "$want" ] || die "files and SHA256SUMS differ in $d (or the list is not sorted)"
}
write_sums() { (cd "$1" && LC_ALL=C find . -maxdepth 1 -type f ! -name 'SHA256SUMS*' -printf '%f\n' | LC_ALL=C sort | xargs sha256sum >SHA256SUMS); }

# The kit files of a directory, one per line (names only).
kit_files() { (cd "$1" && LC_ALL=C find . -maxdepth 1 -type f -name 'akam-kit-*.tar.xz' -printf '%f\n' | LC_ALL=C sort); }

# --- gather mode -------------------------------------------------------------------------------
KITDIR="" ASSDIR="" SOURCE="" OUT="" GRADE=release STAMPED=0
[ $# -ge 2 ] || die "usage: $0 firmware|assistant X.Y.Z (--kit-dir DIR --source FILE | --assistant-dir DIR) --out DIR [--grade release|test] [--stamped]"
case "$1" in -h | --help) sed -n '2,/^set -euo/p' "$0" | sed '$d;s/^# \{0,1\}//'; exit 0 ;; esac
FAM=$1
VERSION=$2
shift 2
case "$FAM" in firmware | assistant) ;; *) die "family must be firmware or assistant, got '$FAM'" ;; esac
while [ $# -gt 0 ]; do
    case "$1" in
        --kit-dir | --assistant-dir | --source | --out | --grade) [ $# -ge 2 ] || die "$1 needs a value" ;;
    esac
    case "$1" in
        --kit-dir) KITDIR=$2; shift ;;
        --assistant-dir) ASSDIR=$2; shift ;;
        --source) SOURCE=$2; shift ;;
        --out) OUT=${2%/}; shift ;;
        --grade) GRADE=$2; shift ;;
        --stamped) STAMPED=1 ;;
        *) die "unknown argument: $1" ;;
    esac
    shift
done
[ -n "$OUT" ] || die "--out is required"
case "$GRADE" in release | test) ;; *) die "--grade must be release or test" ;; esac
case "$VERSION" in
    '' | *[!A-Za-z0-9._+-]*) die "bad version '$VERSION'" ;;
esac
if [ "$GRADE" = release ]; then
    # --stamped (a CI build of a pull request, make_release.sh --stamp): X.Y.Z-<suffix> is accepted. Without it, plain X.Y.Z only.
    if [ "$STAMPED" = 1 ]; then
        printf '%s\n' "$VERSION" | grep -qE '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-[A-Za-z0-9][A-Za-z0-9.]*$' || die "stamped version must be X.Y.Z-<suffix> (for example 0.1.0-pr.7), got '$VERSION'"
    else
        printf '%s\n' "$VERSION" | grep -qE '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$' || die "release version must be plain X.Y.Z, got '$VERSION'"
    fi
fi
for t in tar xz gzip sha256sum; do command -v "$t" >/dev/null 2>&1 || die "required tool '$t' not found"; done

# Files this family may hold (a whitelist for an existing output directory).
if [ "$FAM" = firmware ]; then
    [ -d "$KITDIR" ] || die "--kit-dir is not a directory"
    [ -f "$SOURCE" ] || die "--source is not a file"
    [ -z "$ASSDIR" ] || die "--assistant-dir is for the assistant family"
    mapfile -t KITS < <(kit_files "$KITDIR")
    [ "${#KITS[@]}" -gt 0 ] || die "no akam-kit-<model>-$VERSION.tar.xz in $KITDIR (the kits must be built with AKAM_KIT_VERSION=$VERSION)"
    for k in "${KITS[@]}"; do
        is_kit_name "$k" || die "bad kit file name '$k' (akam-kit-<model>-X.Y.Z.tar.xz)"
        case "$k" in *"-$VERSION.tar.xz") ;; *) die "kit $k is not for version $VERSION" ;; esac
        m="${k#akam-kit-}"
        m="${m%-"$VERSION".tar.xz}"
        printf '%s\n' "$m" | grep -qE "^$MODEL_RE\$" || die "bad model id in $k"
        [ "$(tar -tJf "$KITDIR/$k" | head -1 | cut -d/ -f1)" = "akam-kit-$m-$VERSION" ] || die "kit top directory of $k is not akam-kit-$m-$VERSION"
        [ "$(tar -xJOf "$KITDIR/$k" "akam-kit-$m-$VERSION/MANIFEST.txt" | sed -n 's/^model=//p')" = "$m" ] || die "the MANIFEST of $k does not say model=$m"
        refuse_images_in_tar "$KITDIR/$k" J
    done
    while IFS= read -r f; do
        case "$f" in SHA256SUMS) continue ;; esac
        is_kit_name "$f" || die "unexpected file in the kit directory: $f"
    done < <(cd "$KITDIR" && LC_ALL=C find . -mindepth 1 -maxdepth 1 -printf '%f\n' | LC_ALL=C sort)
    refuse_images_in_tar "$SOURCE" z
    { [ -f "$ROOT/LICENSE" ] && [ -f "$ROOT/THIRD_PARTY_NOTICES.md" ]; } || die "LICENSE or THIRD_PARTY_NOTICES.md missing in the repository"
    KNOWN=(LICENSE THIRD_PARTY_NOTICES.md SHA256SUMS "$MARKER")
else
    [ -d "$ASSDIR" ] || die "--assistant-dir is not a directory"
    { [ -z "$KITDIR" ] && [ -z "$SOURCE" ]; } || die "--kit-dir and --source are for the firmware family"
    # Assistant files: a whitelist. Anything else (an image, a dump, a stray file) stops the run.
    mapfile -t WANT < <(target_files; echo LICENSE; echo THIRD_PARTY_NOTICES.md)
    ASSFILES=()
    while IFS= read -r f; do
        if forbidden_name "$f"; then die "forbidden file in the assistant directory (camera image, dump or key): $f"; fi
        case "$f" in SHA256SUMS) continue ;; esac
        ok=0
        for w in "${WANT[@]}"; do [ "$f" = "$w" ] && ok=1; done
        [ "$ok" = 1 ] || die "unexpected file in the assistant directory: $f"
        ASSFILES+=("$f")
    done < <(cd "$ASSDIR" && LC_ALL=C find . -mindepth 1 -maxdepth 1 -printf '%f\n' | LC_ALL=C sort)
    if [ "$GRADE" = release ]; then
        for w in "${WANT[@]}"; do
            [ -f "$ASSDIR/$w" ] || die "missing assistant file $w (a release builds all six targets)"
        done
    fi
    [ "${#ASSFILES[@]}" -gt 0 ] || die "no assistant file found"
    KNOWN=("${WANT[@]}" SHA256SUMS "$MARKER")
fi

# An existing output directory is replaced only when it is a previous release directory:
# every entry a known release file name, no subdirectory.
if [ -e "$OUT" ]; then
    [ -d "$OUT" ] || die "$OUT exists and is not a directory"
    if [ -n "$(ls -A "$OUT")" ]; then
        while IFS= read -r e; do
            [ ! -d "$OUT/$e" ] || die "$OUT is not empty and contains a subdirectory ($e): refusing to replace it"
            ok=0
            case "$e" in akam-kit-*.tar.xz | akam-firmware-*-src.tar.gz) ok=1 ;; esac
            for w in "${KNOWN[@]}"; do [ "$e" = "$w" ] && ok=1; done
            [ "$ok" = 1 ] || die "$OUT is not empty and contains '$e', which is not a release file: refusing to replace it"
        done < <(ls -A "$OUT")
    fi
fi

NEW="$OUT.tmp"
[ ! -e "$NEW" ] || { case "$NEW" in *.tmp) rm -rf "$NEW" ;; esac; }
mkdir -p "$NEW"
trap 'rm -rf "$NEW"' EXIT
if [ "$FAM" = firmware ]; then
    for k in "${KITS[@]}"; do cp "$KITDIR/$k" "$NEW/"; done
    cp "$SOURCE" "$NEW/akam-firmware-$VERSION-src.tar.gz"
    cp "$ROOT/LICENSE" "$ROOT/THIRD_PARTY_NOTICES.md" "$NEW/"
else
    for f in "${ASSFILES[@]}"; do cp "$ASSDIR/$f" "$NEW/"; done
fi
if [ "$GRADE" = test ]; then
    printf 'TEST BUILD: made with make_release.sh --test (dirty tree allowed, stub inputs possible).\nNever publish.\n' >"$NEW/$MARKER"
fi
for f in "$NEW"/*; do
    if forbidden_name "$f"; then die "forbidden file in the release directory: $f"; fi
done

write_sums "$NEW"
check_sums_dir "$NEW"
if [ "$FAM" = firmware ]; then
    VK=()
    [ "$GRADE" = release ] || VK+=(--allow-test-kit)
    for k in "${KITS[@]}"; do
        bash "$HERE/verify_kit.sh" "${VK[@]+"${VK[@]}"}" "$NEW/$k" >/dev/null || die "verify_kit.sh refused the gathered kit (see: verify_kit.sh $NEW/$k)"
    done
fi

# All checks passed: swap the directory in.
if [ -e "$OUT" ]; then
    rm -rf "$OUT.old"
    mv "$OUT" "$OUT.old"
fi
mv "$NEW" "$OUT"
rm -rf "$OUT.old"
trap - EXIT
log "wrote $(wc -l <"$OUT/SHA256SUMS" | tr -d ' ') files and one SHA256SUMS in $OUT ($FAM $VERSION)"
cat "$OUT/SHA256SUMS"
