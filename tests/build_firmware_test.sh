#!/usr/bin/env bash
# End-to-end test of firmware/lsc-indoor-1080p-ak3918/image/build_image.sh on the synthetic fixture,
# with stub akamd / dropbearmulti binaries. Nothing here touches hardware,
# the repository tree, or a real APP dump. Sizes in the reports are fixture
# sizes, NOT representative of the real free space.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
BUILD=$REPO/firmware/lsc-indoor-1080p-ak3918/image/build_image.sh
FIXTURE_SRC=$REPO/tests/fixtures/app_fake
TARGET=5242880

# shellcheck source=tools/lib/host.sh
. "$REPO/tools/lib/host.sh"

for t in mksquashfs unsquashfs sha256sum; do
    command -v "$t" >/dev/null || { echo "missing tool: $t"; exit 1; }
done

WORK=$(mktemp -d)
# The repository tracks no symlink: build the fixture's lib/libfake.so link in a throw-away copy.
FIXTURE=$WORK/app_fake
cp -a "$FIXTURE_SRC" "$FIXTURE"
ln -s libfake.so.1 "$FIXTURE/lib/libfake.so"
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

# Stub binaries (text, so nothing binary is stored in the repository).
mkdir -p "$WORK/stub"
printf '#!/bin/sh\necho stub akamd\n' >"$WORK/stub/akamd"
printf '#!/bin/sh\necho stub dropbearmulti\n' >"$WORK/stub/dropbearmulti"
printf 'Dropbear stub licence\n' >"$WORK/stub/LICENSE.dropbear"
chmod 755 "$WORK/stub/akamd" "$WORK/stub/dropbearmulti"
# Stub licence sources (the real build copies the pinned ones).
mkdir -p "$WORK/stub/smol/build/_deps"
printf 'smolrtsp stub licence\n' >"$WORK/stub/smol/LICENSE"
for d in slice99 metalang99 datatype99 interface99; do
    mkdir -p "$WORK/stub/smol/build/_deps/$d-src"
    printf '%s stub licence\n' "$d" >"$WORK/stub/smol/build/_deps/$d-src/LICENSE"
done
printf 'musl stub copyright\n' >"$WORK/stub/COPYRIGHT"
printf 'zig stub licence\n' >"$WORK/stub/ZIGLICENSE"
export AK_RTSP_BIN=$WORK/stub/akamd DROPBEAR_MULTI=$WORK/stub/dropbearmulti
# The stubs are not ARM ELF files: skip the time64 machine code gate (section 5b tests it).
export AKAM_ALLOW_UNCHECKED_TIME64=1
export SMOLRTSP_DIR=$WORK/stub/smol MUSL_COPYRIGHT=$WORK/stub/COPYRIGHT ZIG_LICENSE=$WORK/stub/ZIGLICENSE

# run_build <outdir> [VAR=val ...]: build from another cwd, as the flasher does.
run_build() {
    local out=$1
    shift
    mkdir -p "$out"
    (cd "$WORK" && env APP_EXTRACTED="${APP:-$FIXTURE}" FW_DIR="$out" "$@" bash "$BUILD") >"$out.log" 2>&1
}

# with_app <tree> <outdir> [VAR=val ...]: like run_build with another APP tree.
with_app() { APP=$1 run_build "${@:2}"; }

echo "== 1. nominal build (xz, the default)"
O=$WORK/o1
check "build exits 0" run_build "$O" SOURCE_DATE_EPOCH=1700000000
IMG=$(find "$O" -maxdepth 1 -name 'ak_rtsp_firmware_*.squashfs' | head -1)
check "image found by flasher pattern" test -n "$IMG"
check "image is exactly $TARGET bytes" test "$(stat -c %s "$IMG")" = "$TARGET"
check "name matches ak_rtsp_firmware_YYYYMMDD_HHMMSS.squashfs" bash -c "basename '$IMG' | grep -Eq '^ak_rtsp_firmware_[0-9]{8}_[0-9]{6}\.squashfs\$'"
check "sha256 file valid" bash -c "cd '$O' && sha256sum -c '$(basename "$IMG").sha256' >/dev/null"
check "unsquashfs -s: xz" bash -c "unsquashfs -s '$IMG' | grep -qi '^Compression xz'"
check "xz default: no BCJ filter (like stock)" bash -c "! unsquashfs -s '$IMG' | grep -qi 'filter'"
check "unsquashfs -s: block 131072" bash -c "unsquashfs -s '$IMG' | grep -q '^Block size 131072'"
check "report says fixture/free space" grep -q 'free in mtd7' "$O/build_report.txt"
echo "--- resource report (fixture; not representative of the real APP) ---"
cat "$O/build_report.txt"
echo "---"
unsquashfs -no-xattrs -d "$WORK/x1" "$IMG" >/dev/null 2>&1 || true
X=$WORK/x1
check "bin/anyka_ipc removed" test ! -e "$X/bin/anyka_ipc"
check "bin/akamd present, 755" test "$(stat -c %a "$X/bin/akamd")" = 755
check "bin/dropbearmulti present, 755" test "$(stat -c %a "$X/bin/dropbearmulti")" = 755
check "bin/dropbear -> dropbearmulti" test "$(readlink "$X/bin/dropbear")" = dropbearmulti
check "bin/dropbearkey -> dropbearmulti" test "$(readlink "$X/bin/dropbearkey")" = dropbearmulti
check "sbin/akam_ssh.sh 755" test "$(stat -c %a "$X/sbin/akam_ssh.sh")" = 755
check "sbin/akam_lockdown.sh 755" test "$(stat -c %a "$X/sbin/akam_lockdown.sh")" = 755
check "sbin/akam_rtsp_auth.sh 755" test "$(stat -c %a "$X/sbin/akam_rtsp_auth.sh")" = 755
check "sbin/akam_hostname.sh 755" test "$(stat -c %a "$X/sbin/akam_hostname.sh")" = 755
check "sbin/akam_debug.sh 755" test "$(stat -c %a "$X/sbin/akam_debug.sh")" = 755
check "sbin/akam_onvif.sh 755" test "$(stat -c %a "$X/sbin/akam_onvif.sh")" = 755
check "sbin/akam_net.sh 755" test "$(stat -c %a "$X/sbin/akam_net.sh")" = 755
check "sbin/akam_ntp.sh 755" test "$(stat -c %a "$X/sbin/akam_ntp.sh")" = 755
check "sbin/akam_mqtt.sh 755" test "$(stat -c %a "$X/sbin/akam_mqtt.sh")" = 755
check "drop_caches.sh slowed to 60 s, still valid, mode kept" bash -c "grep -q '^[[:space:]]*sleep 60\$' '$X/sbin/drop_caches.sh' && ! grep -q 'sleep 5\$' '$X/sbin/drop_caches.sh' && sh -n '$X/sbin/drop_caches.sh' && test \"\$(stat -c %a '$X/sbin/drop_caches.sh')\" = 755"
check "main.sh runs the kernel log filter with klogd as fallback, still valid, mode kept" bash -c "grep -q '^{ _k=0; while .*/usr/bin/akamd klog; .*-ge 128.*klogd -n; } & #' '$X/sbin/main.sh' && ! grep -q '^klogd -n &' '$X/sbin/main.sh' && grep -q '^syslogd ' '$X/sbin/main.sh' && sh -n '$X/sbin/main.sh' && test \"\$(stat -c %a '$X/sbin/main.sh')\" = 755"
check "ethernet.sh: DHCP hostname patched, valid shell" bash -c "grep -q 'akam_hostname.sh show' '$X/sbin/ethernet.sh' && ! grep -q IPCamera '$X/sbin/ethernet.sh' && sh -n '$X/sbin/ethernet.sh'"
check "sbin/akam_run.sh 755" test "$(stat -c %a "$X/sbin/akam_run.sh")" = 755
check "LICENSE.dropbear shipped" test -s "$X/local/akam/LICENSE.dropbear"
for l in musl smolrtsp slice99 metalang99 datatype99 interface99; do
    check "LICENSE.$l shipped, 644, listed in MANIFEST" bash -c "[ -s '$X/local/akam/LICENSE.$l' ] && [ \$(stat -c %a '$X/local/akam/LICENSE.$l') = 644 ] && grep -q '^licence: LICENSE.$l ' '$X/local/akam/MANIFEST.txt'"
done
check "LICENSE.zig shipped, 644, listed in MANIFEST" bash -c "[ -s '$X/local/akam/LICENSE.zig' ] && [ \$(stat -c %a '$X/local/akam/LICENSE.zig') = 644 ] && grep -q '^licence: LICENSE.zig ' '$X/local/akam/MANIFEST.txt'"
check "LICENSE.akam is the repo LICENSE" cmp -s "$REPO/LICENSE" "$X/local/akam/LICENSE.akam"
check "THIRD_PARTY_NOTICES.md shipped (flasher MIT notice)" cmp -s "$REPO/THIRD_PARTY_NOTICES.md" "$X/local/akam/THIRD_PARTY_NOTICES.md"
if run_build "$WORK/o_nozig" ZIG_LICENSE="$WORK/nonexistent"; then ko "build fails without Zig LICENSE"; else ok "build fails without Zig LICENSE"; fi
if run_build "$WORK/o_nomusl" MUSL_COPYRIGHT="$WORK/nonexistent"; then ko "build fails without musl COPYRIGHT"; else ok "build fails without musl COPYRIGHT"; fi
if run_build "$WORK/o_nosmol" SMOLRTSP_DIR="$WORK/nonexistent"; then ko "build fails without SmolRTSP licences"; else ok "build fails without SmolRTSP licences"; fi
check "MANIFEST has akamd sha256" grep -q "^akamd_sha256=$(sha256sum "$WORK/stub/akamd" | cut -d' ' -f1)" "$X/local/akam/MANIFEST.txt"
check "fixture symlink preserved" test "$(readlink "$X/lib/libfake.so")" = libfake.so.1
check "ini has a single akam_run.sh entry" bash -c "[ \$(grep -c '^\[process_' '$X/local/_ht_process.ini') = 1 ] && grep -q 'akam_run.sh' '$X/local/_ht_process.ini'"
check "service.sh: no active telnetd/ftpd launch" bash -c "! grep -v '^[[:space:]]*:[[:space:]]*# AKAM-DISABLED' '$X/sbin/service.sh' | grep -vE '^[[:space:]]*#' | grep -Eq 'telnetd|ftpd'"
check "service.sh: disabled markers present" grep -q 'AKAM-DISABLED:' "$X/sbin/service.sh"
check "service.sh: valid shell" sh -n "$X/sbin/service.sh"
check "service.sh: SD hook guarded" grep -q 'AKAM_MAINTENANCE' "$X/sbin/service.sh"
check "no private key / host key in image" bash -c "! grep -rlE 'PRIVATE KEY' '$X' && [ -z \"\$(find '$X' -name '*_host_key*' -o -name 'authorized_keys*')\" ]"
check "fixture tree not modified" test ! -e "$FIXTURE/sbin/akam_ssh.sh"
check "no temp dirs left in /tmp by the build" bash -c "! ls /tmp/rt_check >/dev/null 2>&1"

echo "== 2. reproducible content"
run_build "$WORK/o2" SOURCE_DATE_EPOCH=1700000000 || true
s1=$(grep '^squashfs sha256' "$O/build_report.txt" | awk '{print $3}')
s2=$(grep '^squashfs sha256' "$WORK/o2/build_report.txt" | awk '{print $3}')
check "same SOURCE_DATE_EPOCH -> same squashfs sha256" test -n "$s1" -a "$s1" = "$s2"

echo "== 3. gzip (opt-in)"
check "gzip build exits 0" run_build "$WORK/o3" AKAM_SQUASHFS_COMP=gzip
IMGX=$(find "$WORK/o3" -name 'ak_rtsp_firmware_*.squashfs' | head -1)
check "gzip image is exactly $TARGET bytes" test "$(stat -c %s "$IMGX")" = "$TARGET"
check "gzip recorded" bash -c "unsquashfs -s '$IMGX' | grep -qi '^Compression gzip'"

echo "== 4. size guard (oversize, nothing padded)"
cp -a "$FIXTURE" "$WORK/big"
head -c 5500000 /dev/urandom >"$WORK/big/lib/blob.bin"
if APP=$WORK/big run_build "$WORK/o4"; then ko "oversize image refused"; else ok "oversize image refused"; fi
check "oversize: message" grep -q 'larger than' "$WORK/o4.log"
check "oversize: no padded image written" test -z "$(find "$WORK/o4" -name 'ak_rtsp_firmware_*' | head -1)"
head -c 5150000 /dev/urandom >"$WORK/big/lib/blob.bin"
if APP=$WORK/big run_build "$WORK/o4b"; then ko "tight image (< 1 block free) refused"; else ok "tight image (< 1 block free) refused"; fi
check "tight accepted with AKAM_ALLOW_TIGHT=1" with_app "$WORK/big" "$WORK/o4c" AKAM_ALLOW_TIGHT=1

echo "== 5. refusals"
mkdir -p "$WORK/nosbin"
cp -a "$FIXTURE/bin" "$FIXTURE/local" "$WORK/nosbin/"
if APP=$WORK/nosbin run_build "$WORK/o5a"; then ko "tree without sbin/ refused"; else ok "tree without sbin/ refused"; fi
cp -a "$FIXTURE" "$WORK/key"
printf -- '-----BEGIN OPENSSH PRIVATE KEY-----\nxx\n-----END OPENSSH PRIVATE KEY-----\n' >"$WORK/key/lib/oops.txt"
if APP=$WORK/key run_build "$WORK/o5b"; then ko "planted private key refused"; else ok "planted private key refused"; fi
check "private key: message" grep -q 'private key' "$WORK/o5b.log"
cp -a "$FIXTURE" "$WORK/binkey"
printf 'xx-----BEGIN RSA PRIVATE KEY-----\000\001\002' >"$WORK/binkey/lib/libstring.so"
check "marker inside a binary (e.g. stock wpa_supplicant) is not a key" with_app "$WORK/binkey" "$WORK/o5d"
if AK_RTSP_BIN=$WORK/nonexistent run_build "$WORK/o5c"; then ko "missing akamd refused"; else ok "missing akamd refused"; fi
check "missing akamd: clear message" grep -q 'akamd binary not found' "$WORK/o5c.log"

echo "== 5b. time64 machine code gate on the installed binaries"
if AK_RTSP_BIN=$WORK/stub/akamd run_build "$WORK/o5e" AKAM_ALLOW_UNCHECKED_TIME64=0; then
    ko "stub binaries refused by the time64 gate"
else
    ok "stub binaries refused by the time64 gate"
fi
check "gate: clear message" grep -q 'time64 check failed on the installed binaries' "$WORK/o5e.log"
check "override: stub build accepted" with_app "$FIXTURE" "$WORK/o5f"
check "override warning recorded" grep -q 'time64 machine code check SKIPPED' "$WORK/o5f/build_report.txt"
RA=$REPO/build/lsc-indoor-1080p-ak3918/akamd
RD=$REPO/dist/dropbear/dropbearmulti
if host_arm_gdb >/dev/null 2>&1 && [ -f "$RA" ] && [ -f "$RD" ]; then
    check "real akamd + dropbearmulti pass the gate" \
        with_app "$FIXTURE" "$WORK/o5g" AK_RTSP_BIN="$RA" DROPBEAR_MULTI="$RD" AKAM_ALLOW_UNCHECKED_TIME64=0
    check "gate ran on the installed files" grep -q 'check_time32: .*bin/dropbearmulti: ok' "$WORK/o5g.log"
else
    echo "  skip - needs gdb, build/lsc-indoor-1080p-ak3918/akamd and dist/dropbear/dropbearmulti"
fi

echo "== 6. service.sh without telnet/ftp lines"
mkdir -p "$WORK/nosvc"
cp -a "$FIXTURE/." "$WORK/nosvc/"
printf '#!/bin/sh\necho nothing to see\n' >"$WORK/nosvc/sbin/service.sh"
if APP=$WORK/nosvc run_build "$WORK/o6a"; then ko "unpatchable service.sh is fatal"; else ok "unpatchable service.sh is fatal"; fi
check "unpatchable build with override" with_app "$WORK/nosvc" "$WORK/o6b" AKAM_ALLOW_UNPATCHED_SERVICE=1
check "override: loud warning in report" grep -q 'service.sh NOT patched' "$WORK/o6b/build_report.txt"

echo "== 6b. stock service.sh group/other-writable (some stock revisions, or a tree extracted by root)"
mkdir -p "$WORK/gwsvc"
cp -a "$FIXTURE/." "$WORK/gwsvc/"
chmod 777 "$WORK/gwsvc/sbin/service.sh"
check "group/other-writable stock service.sh: build exits 0" with_app "$WORK/gwsvc" "$WORK/o6c"
check "the patched service.sh is image-ready (755, not group/other-writable)" bash -c "[ \"\$(stat -c %a '$WORK/o6c/app_patched/sbin/service.sh')\" = 755 ]"

echo "== 7. stale app_patched/ is not reused by default"
mkdir -p "$WORK/o7/app_patched/sbin"
echo stale >"$WORK/o7/app_patched/sbin/stale.sh"
run_build "$WORK/o7" || true
check "stale file gone" test ! -e "$WORK/o7/app_patched/sbin/stale.sh"
check "patch applied" grep -q 'AKAM-DISABLED' "$WORK/o7/app_patched/sbin/service.sh"

echo
echo "passed: $PASS  failed: $FAIL"
[ "$FAIL" -eq 0 ]
