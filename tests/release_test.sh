#!/usr/bin/env bash
# Tests for tools/release/{gather_release,make_release,build_kit_2k}.sh (firmware and assistant components) on synthetic fixtures:
# the kit is built from stub binaries (as in kit_test.sh), the assistant files and the source tarball are fake. Nothing here
# touches hardware, the network (gh is a fake) or the repository tree.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
MAKEKIT=$REPO/tools/release/make_kit.sh
GATHER=$REPO/tools/release/gather_release.sh
MAKEREL=$REPO/tools/release/make_release.sh

for t in tar xz gzip sha256sum git; do
    command -v "$t" >/dev/null || { echo "missing tool: $t"; exit 1; }
done

WORK=$(mktemp -d)
trap '[ -n "${KEEP:-}" ] || rm -rf "$WORK"' EXIT
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   - $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL - $1"; }
check() {
    local d=$1
    shift
    if "$@"; then ok "$d"; else ko "$d"; fi
}
quiet() { "$@" >/dev/null 2>&1; }
# fails_with <pattern> <cmd...>: the command must fail and its output must match the pattern.
fails_with() {
    local pat=$1 rc=0
    shift
    "$@" >"$WORK/last.out" 2>&1 || rc=$?
    [ "$rc" != 0 ] && grep -qE -e "$pat" "$WORK/last.out"
}

# --- a stub kit (test grade) --------------------------------------------------------------
S=$WORK/stub
mkdir -p "$S/smol/build/_deps" "$S/db"
printf '#!/bin/sh\necho stub\n' >"$S/akamd"
cp "$S/akamd" "$S/flash_tool"
cp "$S/akamd" "$S/db/dropbearmulti"
printf 'Dropbear stub licence\n' >"$S/db/LICENSE.dropbear"
printf 'smolrtsp stub licence\n' >"$S/smol/LICENSE"
for d in slice99 metalang99 datatype99 interface99; do
    mkdir -p "$S/smol/build/_deps/$d-src"
    printf '%s stub licence\n' "$d" >"$S/smol/build/_deps/$d-src/LICENSE"
done
printf 'musl stub\n' >"$S/COPYRIGHT"
printf 'zig stub\n' >"$S/ZIGLICENSE"
printf '#!/bin/sh\nexit 0\n' >"$S/gate_ok"
chmod 755 "$S"/akamd "$S"/flash_tool "$S/db/dropbearmulti" "$S"/gate_ok

V=9.9.9
MODEL=lsc-indoor-1080p-ak3918
KIT=$WORK/kit
(
    export AKAM_KIT_NO_BUILD=1 AKAM_KIT_ALLOW_DIRTY=1 AKAM_KIT_VERSION=$V SOURCE_DATE_EPOCH=1700000000
    export AK_RTSP_BIN=$S/akamd FLASH_TOOL_BIN=$S/flash_tool DROPBEAR_MULTI=$S/db/dropbearmulti
    export SMOLRTSP_DIR=$S/smol MUSL_COPYRIGHT=$S/COPYRIGHT ZIG_LICENSE=$S/ZIGLICENSE AKAM_KIT_CHECK_TIME32=$S/gate_ok
    bash "$MAKEKIT" --out "$KIT" >"$WORK/kit.log" 2>&1
) || { cat "$WORK/kit.log"; echo "cannot build the stub kit"; exit 1; }

# --- fake assistant files and source tarball -------------------------------------------------
ASS=$WORK/ass
mkdir -p "$ASS"
for t in linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64; do
    case $t in
        windows-*) printf 'fake %s\n' "$t" >"$ASS/akam-$t.exe"; printf 'fake zip %s\n' "$t" >"$ASS/akam-$t.zip" ;;
        *) printf 'fake %s\n' "$t" >"$ASS/akam-$t"; printf 'fake tgz %s\n' "$t" >"$ASS/akam-$t.tar.gz" ;;
    esac
done
printf 'licence\n' >"$ASS/LICENSE"
printf 'notices\n' >"$ASS/THIRD_PARTY_NOTICES.md"
printf 'stale assistant sums\n' >"$ASS/SHA256SUMS"
# A source tarball made like make_release.sh does it, so it carries the commit id (one file only).
HEADSHA=$(git -C "$REPO" rev-parse HEAD)
git -C "$REPO" archive --format=tar --prefix="akam-firmware-$V/" HEAD tests/release_test.sh | gzip -n >"$WORK/src.tar.gz"
export AKAM_EXPECT_COMMIT=$HEADSHA
KITFILE=akam-kit-$MODEL-$V.tar.xz

OUT=$WORK/out/firmware-v$V-test
AOUT=$WORK/out/assistant-v$V-test
GF() { bash "$GATHER" firmware "$V" --kit-dir "$KIT" --source "$WORK/src.tar.gz" "$@"; }
GA() { bash "$GATHER" assistant "$V" --assistant-dir "$ASS" "$@"; }

echo "== gather firmware (test grade, fixtures)"
check "gathers a test firmware release" bash -c "bash '$GATHER' firmware $V --kit-dir '$KIT' --source '$WORK/src.tar.gz' --out '$OUT' --grade test >'$WORK/g.out' 2>&1"
check "one SHA256SUMS, no .sig" bash -c "[ -f '$OUT/SHA256SUMS' ] && [ ! -e '$OUT/SHA256SUMS.sig' ] && [ \$(ls '$OUT' | grep -c '^SHA256SUMS') = 1 ]"
check "it lists the kit, the source, the licences and the marker (5 lines), and no assistant file" bash -c "
    cd '$OUT' && [ \$(wc -l <SHA256SUMS) = 5 ] && grep -q ' TEST_BUILD_NOT_PUBLISHABLE.txt\$' SHA256SUMS && grep -q ' $KITFILE\$' SHA256SUMS && grep -q ' akam-firmware-$V-src.tar.gz\$' SHA256SUMS &&
    grep -q ' LICENSE\$' SHA256SUMS && grep -q ' THIRD_PARTY_NOTICES.md\$' SHA256SUMS && ! grep -q ' akam-linux' SHA256SUMS"
check "it is sorted by name and in sha256sum format" bash -c "
    cd '$OUT' && sed 's/^[0-9a-f]*  //' SHA256SUMS | LC_ALL=C sort -c && grep -qE '^[0-9a-f]{64}  [^ ]+\$' SHA256SUMS && sha256sum -c --quiet SHA256SUMS"
check "test marker written, and no OUT.tmp left" bash -c "[ -s '$OUT/TEST_BUILD_NOT_PUBLISHABLE.txt' ] && [ ! -e '$OUT.tmp' ]"
check "outer SHA256SUMS lets verify_kit accept the kit" quiet bash "$REPO/tools/release/verify_kit.sh" --allow-test-kit "$OUT/$KITFILE"
check "regathering into the same directory works and is deterministic" bash -c "
    cp '$OUT/SHA256SUMS' '$WORK/sums.first' && bash '$GATHER' firmware $V --kit-dir '$KIT' --source '$WORK/src.tar.gz' --out '$OUT' --grade test >/dev/null 2>&1 && cmp -s '$WORK/sums.first' '$OUT/SHA256SUMS'"

echo "== gather assistant (test grade, fixtures)"
check "gathers a test assistant release" bash -c "bash '$GATHER' assistant $V --assistant-dir '$ASS' --out '$AOUT' --grade test >'$WORK/ga.out' 2>&1"
check "it lists the six targets, the licences and the marker (15 lines), no kit" bash -c "
    cd '$AOUT' && [ \$(wc -l <SHA256SUMS) = 15 ] && grep -q ' akam-windows-arm64.exe\$' SHA256SUMS && grep -q ' akam-darwin-amd64.tar.gz\$' SHA256SUMS &&
    grep -q ' THIRD_PARTY_NOTICES.md\$' SHA256SUMS && ! grep -q 'akam-kit' SHA256SUMS && sed 's/^[0-9a-f]*  //' SHA256SUMS | LC_ALL=C sort -c && sha256sum -c --quiet SHA256SUMS"
check "the stale assistant SHA256SUMS was not copied in" bash -c "! grep -q 'stale' '$AOUT/SHA256SUMS'"

echo "== gather refusals"
check "the family is required" fails_with 'family must be' bash "$GATHER" "$V" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_fam"
check "release grade refuses a test-grade kit" fails_with 'verify_kit|kit_grade|refused' GF --out "$WORK/o_rel"
check "release grade refuses a version that is not X.Y.Z" fails_with 'plain X.Y.Z' bash "$GATHER" firmware "v$V" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_v"
check "release grade without --stamped refuses a stamped version" fails_with 'plain X.Y.Z' bash "$GATHER" firmware "$V-pr.7" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_s1"
check "--stamped accepts X.Y.Z-pr.N (the kit check comes next: kits are for another version)" fails_with 'is not for version' bash "$GATHER" firmware 1.2.3-pr.7 --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_s2" --stamped
check "a stamped assistant build at release grade is gathered to the end (X.Y.Z-pr.N, 14 files listed, checksums verify)" bash -c "
    bash '$GATHER' assistant 1.2.3-pr.7 --assistant-dir '$ASS' --out '$WORK/o_s5' --stamped >'$WORK/s5.out' 2>&1 &&
    [ \$(wc -l <'$WORK/o_s5/SHA256SUMS') = 14 ] && (cd '$WORK/o_s5' && sha256sum -c --quiet SHA256SUMS)"
check "--stamped refuses a plain-looking junk version" fails_with 'stamped version must be' bash "$GATHER" firmware "v1.2.3" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_s3" --stamped
check "--stamped refuses X.Y.Z-" fails_with 'stamped version must be' bash "$GATHER" firmware "1.2.3-" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_s4" --stamped
check "wrong kit version: no tarball" fails_with 'is not for version' bash "$GATHER" firmware 1.2.3 --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/o_k" --grade test
check "firmware refuses --assistant-dir" fails_with 'assistant family' GF --assistant-dir "$ASS" --out "$WORK/o_fa" --grade test
check "assistant refuses --kit-dir" fails_with 'firmware family' GA --kit-dir "$KIT" --out "$WORK/o_af" --grade test
mkdir -p "$WORK/kit_odd"
cp "$KIT/$KITFILE" "$WORK/kit_odd/akam-kit-other-model-$V.tar.xz"
check "a kit whose top directory differs from its file name is refused" fails_with 'top directory' \
    bash "$GATHER" firmware "$V" --kit-dir "$WORK/kit_odd" --source "$WORK/src.tar.gz" --out "$WORK/o_km" --grade test
mkdir -p "$WORK/kit_old"
cp "$KIT/$KITFILE" "$WORK/kit_old/"
: >"$WORK/kit_old/notes.txt"
check "an unexpected file in the kit directory is refused" fails_with 'unexpected file' \
    bash "$GATHER" firmware "$V" --kit-dir "$WORK/kit_old" --source "$WORK/src.tar.gz" --out "$WORK/o_ko" --grade test
cp -a "$ASS" "$WORK/ass_few"
rm "$WORK/ass_few/akam-darwin-arm64" "$WORK/ass_few/akam-darwin-arm64.tar.gz"
check "release grade needs all six targets" fails_with 'missing assistant file' \
    bash "$GATHER" assistant "$V" --assistant-dir "$WORK/ass_few" --out "$WORK/o_f"
for bad in app.squashfs mtd7.bin firmware.img mtdblock3 dump.dump rootfs.sqfs; do
    cp -a "$ASS" "$WORK/ass_bad"
    : >"$WORK/ass_bad/$bad"
    check "assistant dir with $bad is refused" fails_with 'forbidden' \
        bash "$GATHER" assistant "$V" --assistant-dir "$WORK/ass_bad" --out "$WORK/o_b" --grade test
    rm -rf "$WORK/ass_bad"
done
cp -a "$ASS" "$WORK/ass_x"
: >"$WORK/ass_x/notes.txt"
check "an unexpected assistant file is refused" fails_with 'unexpected file' \
    bash "$GATHER" assistant "$V" --assistant-dir "$WORK/ass_x" --out "$WORK/o_x" --grade test
mkdir -p "$WORK/srcfx/akam-firmware-$V/pkg/testdata"
: >"$WORK/srcfx/akam-firmware-$V/pkg/testdata/tiny.sqfs"
tar -C "$WORK/srcfx" -czf "$WORK/src_fx.tar.gz" "akam-firmware-$V"
check "a tiny test fixture under testdata/ in the source is accepted" quiet bash "$GATHER" firmware "$V" --kit-dir "$KIT" --source "$WORK/src_fx.tar.gz" --out "$WORK/o_fx" --grade test
mkdir -p "$WORK/srcbad/akam-firmware-$V"
: >"$WORK/srcbad/akam-firmware-$V/app_dump.squashfs"
tar -C "$WORK/srcbad" -czf "$WORK/src_bad.tar.gz" "akam-firmware-$V"
check "a source tarball holding an image is refused" fails_with 'forbidden entry' \
    bash "$GATHER" firmware "$V" --kit-dir "$KIT" --source "$WORK/src_bad.tar.gz" --out "$WORK/o_s" --grade test
mkdir -p "$WORK/precious"
printf 'keep\n' >"$WORK/precious/file"
check "an unrelated non-empty output directory is not cleared" fails_with 'not empty' GF --out "$WORK/precious" --grade test
check "  ... and is left alone" test -f "$WORK/precious/file"

echo "== gather: replacing an existing directory"
mkdir -p "$WORK/rep/sub"
check "a directory with a subdirectory is not replaced" fails_with 'subdirectory' GF --out "$WORK/rep" --grade test
rmdir "$WORK/rep/sub"
: >"$WORK/rep/SHA256SUMS.sig"
check "a stray SHA256SUMS.sig (an old signed release directory) is not a release file: refused" fails_with 'not a release file' GF --out "$WORK/rep" --grade test
rm "$WORK/rep/SHA256SUMS.sig"
: >"$WORK/rep/akam-kit-old-model-0.0.1.tar.xz"
check "a directory of known release names is replaced" quiet bash "$GATHER" firmware "$V" --kit-dir "$KIT" --source "$WORK/src.tar.gz" --out "$WORK/rep" --grade test
printf 'not a tarball\n' >"$WORK/notatar.tar.gz"
check "an unreadable source tarball is refused" fails_with 'cannot list' \
    bash "$GATHER" firmware "$V" --kit-dir "$KIT" --source "$WORK/notatar.tar.gz" --out "$WORK/o_n" --grade test

echo "== make_release refusals (throw-away repository)"
unset ZIG AKAM_ALLOW_ANY_GO AKAM_STRIP AKAM_TARGETS AKAM_KIT_NO_BUILD AKAM_KIT_ALLOW_DIRTY AKAM_ALLOW_DIRTY AKAM_KIT_CHECK_TIME32 AK_RTSP_BIN FLASH_TOOL_BIN DROPBEAR_MULTI
R=$WORK/repo
mkdir -p "$R/tools/release/models" "$R/tools/assistant"
cp "$MAKEREL" "$GATHER" "$REPO/tools/release/verify_kit.sh" "$R/tools/release/"
printf '1.0.0\n' >"$R/tools/release/firmware_version"
printf '1.0.0\n' >"$R/tools/assistant/version.txt"
printf 'supported_hardware_format=1\nmodel=test-model\nname=Test\nvalidated|x|-|-|-|-|-|-\n' >"$R/tools/release/models/test-model.txt"
git -C "$R" init -q
git -C "$R" add -A
git -C "$R" -c user.name=t -c user.email=t@example.invalid commit -q -m init
M=$R/tools/release/make_release.sh
check "no component: usage" fails_with 'usage' bash "$M"
check "an unknown component is refused" fails_with 'firmware or assistant' bash "$M" kit
check "--stamp and --test exclude each other" fails_with 'exclude each other' bash "$M" firmware --test --stamp 1.0.0-pr.1
check "a bad --stamp is refused" fails_with "bad --stamp" bash "$M" firmware --stamp 'a b'
printf '1.0\n' >"$R/tools/release/firmware_version"
git -C "$R" -c user.name=t -c user.email=t@example.invalid commit -q -a -m badver
check "a firmware version file that is not X.Y.Z stops the build" fails_with 'plain X.Y.Z' bash "$M" firmware --out "$WORK/r1"
printf '1.0.0\n' >"$R/tools/release/firmware_version"
git -C "$R" -c user.name=t -c user.email=t@example.invalid commit -q -a -m fixver
printf 'v2\n' >"$R/tools/assistant/version.txt"
git -C "$R" -c user.name=t -c user.email=t@example.invalid commit -q -a -m badver2
check "an assistant version file that is not X.Y.Z stops the build" fails_with 'plain X.Y.Z' bash "$M" assistant --out "$WORK/r1a"
printf '1.0.0\n' >"$R/tools/assistant/version.txt"
git -C "$R" -c user.name=t -c user.email=t@example.invalid commit -q -a -m fixver2
check "make_release passes --stamped for --stamp and not otherwise" bash -c "grep -q 'STAMPED=(--stamped)' '$M' && [ \$(grep -c '\"\${STAMPED\[@\]}\"' '$M') = 2 ]"
check "build overrides are refused in release mode" fails_with 'AKAM_ALLOW_ANY_GO is set' env AKAM_ALLOW_ANY_GO=1 bash "$M" firmware --out "$WORK/r1b"
check "a Zig other than the pinned one is refused in release mode" fails_with 'other than the pinned one' env ZIG=/nonexistent/zig bash "$M" firmware --out "$WORK/r1e"
printf 'x\n' >"$R/untracked"
check "a dirty tree stops a release build" fails_with 'not clean' bash "$M" firmware --out "$WORK/r2"
rm "$R/untracked"
check "nothing was written for the refused builds" bash -c "[ ! -e '$WORK/r1' ] && [ ! -e '$WORK/r2' ]"

echo "== the 2K kit is built from the sources (link stubs), nothing proprietary is tracked"
check "no vendor library and no camera libc in the repository" bash -c "! git -C '$REPO' ls-files | grep -E 'libuClibc|/vendor/'"
STUBLIST=$REPO/platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt
check "the stub symbol list holds only comments, lib lines and 'kind bind vis size name' lines" bash -c "! grep -vE '^(#.*|lib [A-Za-z0-9_.+-]+ [A-Za-z0-9_.+-]+|  [FONTfon] [GW] [DP] [0-9]+ [A-Za-z_][A-Za-z0-9_.]*)$' '$STUBLIST'"
check "the stub symbol list is small (names only, no embedded data)" bash -c "[ \$(wc -c <'$STUBLIST') -lt 200000 ]"
check "release_2k.sh is gone (the 2K kit is built by CI)" bash -c "[ ! -e '$REPO/tools/release/release_2k.sh' ]"
check "make_release.sh builds the cardless-appfs kit with build_kit_2k.sh" grep -q 'build_kit_2k.sh' "$M"

echo
echo "release_test: $PASS passed, $FAIL failed"
[ "$FAIL" = 0 ]
