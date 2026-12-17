#!/usr/bin/env bash
# Host-side test of tools/flash_scripts/akam_wifi.sh (the script the assistant runs from the camera's RAM to list, add,
# update and remove Wi-Fi networks), in a fake root, for the 1080p layout and the 2K layout (rendered copy). It runs
# under the pinned BusyBox ash when the toolchain has it (the camera's shell), and under the host's sh.
# shellcheck disable=SC2016  # the bash -c scripts below are single-quoted on purpose
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
SCRIPT=$REPO/tools/flash_scripts/akam_wifi.sh
# shellcheck source=tools/build/deps.lock
. "$REPO/tools/build/deps.lock"

SHELLS=("sh")
BB=$REPO/tools/.toolchain/busybox-$BUSYBOX_VERSION-x86_64/busybox
if [ -x "$BB" ]; then SHELLS+=("$BB sh"); fi

WORK=$(mktemp -d)
trap 'chmod -R u+rwx "$WORK" 2>/dev/null; rm -rf "$WORK"' EXIT
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   - $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL - $1"; }
check() { local d=$1; shift; if "$@"; then ok "$d"; else ko "$d"; fi; }

SECRET=$(printf 'c3%.0s' $(seq 32)) # the PSK the assistant derives from the passphrase: 64 hex digits
ANOTHER=$(printf 'd4%.0s' $(seq 32))
OLD=old-router-pass
hex() { printf '%s' "$1" | od -An -v -tx1 | tr -d ' \n'; }

# A fake /proc (AKAM_PROC defaults to $R/proc): NUL-separated cmdline files, the wpa_supplicant one longer than 80 columns (what a
# `ps` would cut); a fake kill that records the signals; stub wpa_supplicant / udhcpc that log their arguments and "start".
LONGPID=/tmp/a_pid_file_with_a_name_long_enough_to_push_the_whole_line_far_past_eighty_columns.pid
wpa_up() { mkdir -p "$R/proc/123"; printf '%s\0' wpa_supplicant -Dnl80211 -i wlan0 -c "$RUNCONF" -B -P "$LONGPID" >"$R/proc/123/cmdline"; }
wpa_down() { rm -rf "$R/proc/123"; }
dhcp_up() { mkdir -p "$R/proc/124"; printf '%s\0' udhcpc -b -p /tmp/udhcpc.pid -i wlan0 -x 'hostname:my cam' >"$R/proc/124/cmdline"; }
dhcp_down() { rm -rf "$R/proc/124"; }
setup() { # name layout(1080p|2k)
    R=$WORK/$1
    rm -rf "$R"
    mkdir -p "$R/tmp" "$R/bin" "$R/proc/1"
    printf 'init\0' >"$R/proc/1/cmdline"
    printf '#!/bin/sh\nprintf "%%s\\n" "$@" >"%s/wpa.started"\nmkdir -p "%s/proc/123"\nprintf "%%s\\0" wpa_supplicant "$@" >"%s/proc/123/cmdline"\n' "$R" "$R" "$R" >"$R/bin/wpa_supplicant"
    printf '#!/bin/sh\nprintf "%%s\\n" "$@" >"%s/dhcp.started"\nmkdir -p "%s/proc/124"\nprintf "%%s\\0" udhcpc "$@" >"%s/proc/124/cmdline"\n' "$R" "$R" "$R" >"$R/bin/udhcpc"
    chmod +x "$R/bin/wpa_supplicant" "$R/bin/udhcpc"
    if [ "$2" = 1080p ]; then
        mkdir -p "$R/etc/config"
        CONF=$R/etc/config/wpa_supplicant.conf
        RUNCONF=$CONF
    else
        mkdir -p "$R/config/akam"
        CONF=$R/config/akam/wpa.conf
        RUNCONF=$R/tmp/wpa.conf
    fi
    printf 'ctrl_interface=/var/run/wpa_supplicant\nupdate_config=1\nnetwork={\n    ssid="OldNet"\n    psk="%s"\n    key_mgmt=WPA-PSK\n}\n' "$OLD" >"$CONF"
    chmod 600 "$CONF"
    if [ "$2" = 2k ]; then
        { cat "$CONF"; printf '\ncountry=FR\nfreq_list=5180 5200\n'; } >"$RUNCONF"
        chmod 600 "$RUNCONF"
    fi
    wpa_up
    dhcp_up
    printf '#!/bin/sh\necho "$*" >>"%s/kills"\nif [ -f "%s/diewhen" ] && grep -q "$(cat %s/diewhen)" "%s"; then rm -rf "%s/proc/123"; fi\n' "$R" "$R" "$R" "$RUNCONF" "$R" >"$R/bin/kill"
    chmod +x "$R/bin/kill"
}
# w CUR ARGS... : run the script with stdin from $IN; outputs in $WORK/out
w() {
    local cur=$1
    shift
    AKAM_ROOT=$R AKAM_KILL=$R/bin/kill AKAM_WIFI_CUR=$cur AKAM_WIFI_DEADMAN=${DM:-4} AKAM_WIFI_ALIVE=${AL:-0} AKAM_WIFI_LOCKWAIT=${LW:-2} AKAM_WIFI_NO_TR=${AKAM_WIFI_NO_TR:-} PATH="$R/bin:$PATH" \
        $SH "$SCRIPT" "$@" <"$WORK/in" >"$WORK/out" 2>"$WORK/err"
}
stdin_add() { printf '%s\n%s\n%s\n' "$(hex "$1")" "$1" "$2" >"$WORK/in"; }
stdin_ssid() { printf '%s\n%s\n' "$(hex "$1")" "$1" >"$WORK/in"; }
nets() { grep -c '^network={' "$1"; }

for SH in "${SHELLS[@]}"; do
    echo "== $SH =="
    for LAY in 1080p 2k; do
        echo "-- layout $LAY --"
        setup a "$LAY"
        stdin_add "NewNet" "$SECRET"
        w OldNet add
        check "add: exit 0, WIFI=added, DEADMAN armed" bash -c 'grep -qx WIFI=added "$1" && grep -q ^DEADMAN= "$1"' _ "$WORK/out"
        check "add: two networks, the old block untouched" bash -c '[ "$(grep -c "^network={" "$1")" = 2 ] && grep -qx "    ssid=\"OldNet\"" "$1" && grep -q "psk=\"$2\"" "$1"' _ "$CONF" "$OLD"
        check "add: SSID in hex, raw psk (never quoted), key_mgmt, mode 0600" bash -c 'grep -qx "    ssid=$2" "$1" && grep -qx "    psk=$3" "$1" && grep -qx "    key_mgmt=WPA-PSK" "$1" && [ "$(stat -c %a "$1")" = 600 ]' _ "$CONF" "$(hex NewNet)" "$SECRET"
        check "add: first line global keys kept" grep -qx 'ctrl_interface=/var/run/wpa_supplicant' "$CONF"
        check "add: no password in stdout/stderr" bash -c '! grep -q "$1" "$2" "$3"' _ "$SECRET" "$WORK/out" "$WORK/err"
        check "add: wpa_supplicant told to reload (SIGHUP)" grep -q -- '-HUP 123' "$R/kills"
        check "add: no temp file left" bash -c '! ls -a "$(dirname "$1")" | grep -q akam_wifi' _ "$CONF"
        if [ "$LAY" = 2k ]; then
            check "2k: running copy edited too, global keys kept" bash -c 'grep -qx "    ssid=$2" "$1" && grep -qx "country=FR" "$1" && grep -qx "freq_list=5180 5200" "$1"' _ "$RUNCONF" "$(hex NewNet)"
        fi
        check "dead-man armed: pending dir holds the old file" test -f "$R/tmp/akam_wifi.pend/src.bak"
        w OldNet list
        check "list: both SSIDs, the connected one, pending" bash -c 'grep -qx "CURRENT=OldNet" "$1" && grep -q "NET=\"OldNet\" PRIORITY=0" "$1" && grep -q "NET=$2 PRIORITY=0" "$1" && grep -qx PENDING=yes "$1"' _ "$WORK/out" "$(hex NewNet)"
        check "list: no password" bash -c '! grep -q -e "$1" -e "$2" "$3"' _ "$SECRET" "$OLD" "$WORK/out"
        : >"$WORK/in"
        w OldNet confirm
        check "confirm: pending gone, the change stays" bash -c '[ ! -d "$1/tmp/akam_wifi.pend" ] && [ "$(grep -c "^network={" "$2")" = 2 ]' _ "$R" "$CONF"
        sleep 2
        check "confirmed: the timer does not revert" bash -c '[ "$(grep -c "^network={" "$1")" = 2 ]' _ "$CONF"

        # update of the same SSID: new password, same block count
        stdin_add "NewNet" "$ANOTHER"
        w OldNet add
        check "update: WIFI=updated, still 2 networks, new password only" bash -c 'grep -qx WIFI=updated "$1" && [ "$(grep -c "^network={" "$2")" = 2 ] && grep -q "$4" "$2" && ! grep -q "$3" "$2"' _ "$WORK/out" "$CONF" "$SECRET" "$ANOTHER"
        : >"$WORK/in"; w OldNet confirm

        # remove
        stdin_ssid "OldNet"
        w OldNet remove
        check "remove the connected network: refused, nothing changed" bash -c 'grep -qx WIFI=REFUSED_CURRENT "$1" && [ "$(grep -c "^network={" "$2")" = 2 ]' _ "$WORK/out" "$CONF"
        w unknown remove
        check "remove with an unknown current network: refused, REFUSED_UNKNOWN" grep -qx WIFI=REFUSED_UNKNOWN "$WORK/out"
        w NewNet remove
        check "remove another network: ok" bash -c 'grep -qx WIFI=removed "$1" && [ "$(grep -c "^network={" "$2")" = 1 ] && ! grep -q "OldNet" "$2"' _ "$WORK/out" "$CONF"
        : >"$WORK/in"; w NewNet confirm
        stdin_ssid "NewNet"
        w NewNet remove
        check "remove the last network: refused" grep -qx WIFI=REFUSED_LAST "$WORK/out"
        stdin_ssid "Nope"
        w NewNet remove
        check "remove an unknown SSID: UNKNOWN_SSID" grep -qx WIFI=UNKNOWN_SSID "$WORK/out"
        # force
        setup f "$LAY"
        stdin_add "NewNet" "$SECRET"; w OldNet add; : >"$WORK/in"; w OldNet confirm
        stdin_ssid "OldNet"
        w OldNet remove-force
        check "remove-force of the connected one with another known: ok" bash -c 'grep -qx WIFI=removed "$1" && [ "$(grep -c "^network={" "$2")" = 1 ]' _ "$WORK/out" "$CONF"
        : >"$WORK/in"; w NewNet confirm

        # priorities: a new network never outranks the known ones
        setup p "$LAY"
        printf 'network={\n  ssid="Hi"\n  psk="hhhhhhhh"\n  priority=5\n}\nnetwork={\n  ssid="Lo"\n  psk="llllllll"\n  priority=2\n}\n' >"$CONF"
        if [ "$LAY" = 2k ]; then cp "$CONF" "$RUNCONF"; fi
        stdin_add "NewNet" "$SECRET"; w OldNet add
        check "priority: lower than the lowest known (1)" grep -qx '    priority=1' "$CONF"
        setup p0 "$LAY"
        stdin_add "NewNet" "$SECRET"; w OldNet add
        check "priority: equal to a lowest priority of 0 (no priority line)" bash -c '! grep -q priority "$1"' _ "$CONF"

        # dead-man: not confirmed, the old bytes come back
        setup d "$LAY"
        cp "$CONF" "$WORK/before"
        [ "$LAY" = 2k ] && cp "$RUNCONF" "$WORK/before.run"
        stdin_add "NewNet" "$SECRET"; DM=2 w OldNet add
        check "dead-man: change is there before the window ends" grep -q "$(hex NewNet)" "$CONF"
        sleep 5
        check "dead-man: reverted, byte for byte (source)" cmp -s "$CONF" "$WORK/before"
        [ "$LAY" = 2k ] && check "dead-man: reverted, byte for byte (running copy)" cmp -s "$RUNCONF" "$WORK/before.run"
        check "dead-man: reload sent again, pending gone" bash -c '[ "$(grep -c -- "-HUP" "$1/kills")" -ge 2 ] && [ ! -d "$1/tmp/akam_wifi.pend" ]' _ "$R"

        # a reload that kills wpa_supplicant reverts at once
        setup k "$LAY"
        cp "$CONF" "$WORK/before"
        hex NewNet >"$R/diewhen"
        stdin_add "NewNet" "$SECRET"; w OldNet add
        check "reload kills wpa_supplicant: REVERTED (exit 5), old file back" bash -c 'grep -qx WIFI=REVERTED "$1"' _ "$WORK/out"
        check "reload kills wpa_supplicant: file restored" cmp -s "$CONF" "$WORK/before"
        check "REVERTED: wpa_supplicant is started again with the EXACT argv (line over 80 columns)" bash -c '[ "$(cat "$1/wpa.started")" = "$(printf "%s\n" -Dnl80211 -i wlan0 -c "$2" -B -P "$3")" ] && [ -d "$1/proc/123" ]' _ "$R" "$RUNCONF" "$LONGPID"
        check "REVERTED: udhcpc (it ran) is not started twice" bash -c '[ ! -f "$1/dhcp.started" ]' _ "$R"

        # the timer's revert also brings a dead wpa_supplicant (and udhcpc) back
        setup t "$LAY"
        stdin_add "NewNet" "$SECRET"; DM=3 AL=0 w OldNet add
        check "timer revert: the change was accepted" grep -qx WIFI=added "$WORK/out"
        wpa_down; dhcp_down; rm -f "$R/wpa.started" "$R/dhcp.started"
        sleep 5
        check "timer revert: wpa_supplicant and udhcpc started again with their arguments" bash -c '[ "$(cat "$1/wpa.started")" = "$(printf "%s\n" -Dnl80211 -i wlan0 -c "$2" -B -P "$3")" ] && [ "$(cat "$1/dhcp.started")" = "$(printf "%s\n" -b -p /tmp/udhcpc.pid -i wlan0 -x "hostname:my cam")" ]' _ "$R" "$RUNCONF" "$LONGPID"
    done

    echo "-- input checks and injection --"
    setup i 1080p
    cp "$CONF" "$WORK/before"
    bad() { # label SSID PASSWORD WORD
        stdin_add "$2" "$3"
        w OldNet add
        check "$1: $4, file untouched" bash -c 'grep -qx "WIFI=$2" "$1" && cmp -s "$3" "$4"' _ "$WORK/out" "$4" "$CONF" "$WORK/before"
    }
    bad "a clear passphrase is refused (only the 64-hex key is taken)" NewNet "abc\"d#efgh" BAD_PASSWORD
    bad "a clear passphrase of 8 letters" NewNet "password" BAD_PASSWORD
    bad "password too short" NewNet "short7!" BAD_PASSWORD
    bad "password of 64 non-hex characters" NewNet "$(printf 'z%.0s' $(seq 64))" BAD_PASSWORD
    bad "password too long (65)" NewNet "$(printf '1%.0s' $(seq 65))" BAD_PASSWORD
    bad "password with a tab" NewNet "$(printf 'abcd\tefgh')" BAD_PASSWORD
    bad "password with a CR in the middle" NewNet "$(printf 'abcd\refgh')" BAD_PASSWORD
    bad "password with UTF-8" NewNet "motdepasse-é-é" BAD_PASSWORD
    printf 'zz\nx\npassword1\n' >"$WORK/in"; w OldNet add
    check "SSID not hex: BAD_SSID" grep -qx WIFI=BAD_SSID "$WORK/out"
    printf '%s\nx\npassword1\n' "$(printf 'a%.0s' $(seq 66))" >"$WORK/in"; w OldNet add
    check "SSID of 33 bytes: BAD_SSID" grep -qx WIFI=BAD_SSID "$WORK/out"
    printf '0\nx\npassword1\n' >"$WORK/in"; w OldNet add
    check "odd hex length: BAD_SSID" grep -qx WIFI=BAD_SSID "$WORK/out"
    printf '\n\n\n' >"$WORK/in"; w OldNet add
    check "empty input: BAD_SSID" grep -qx WIFI=BAD_SSID "$WORK/out"
    check "nothing changed after all the refusals" cmp -s "$CONF" "$WORK/before"
    printf '%s\n%s\n%s\n%s\n' "$(hex NewNet)" NewNet "$SECRET" 'network={' >"$WORK/in"
    w OldNet add
    check "extra lines after the key are ignored: nothing injected" bash -c '[ "$(grep -c "^network={" "$1")" = 2 ] && [ "$(grep -c "^}$" "$1")" = 2 ] && grep -qx "    psk=$2" "$1"' _ "$CONF" "$SECRET"
    : >"$WORK/in"; w OldNet confirm
    setup i 1080p

    # awkward SSID with a valid key: written inert; a quote or # in a passphrase never reaches the file
    stdin_add 'My "odd" net\ $(reboot)' "$SECRET"
    w OldNet add
    check "quotes, backslash, \$ in the SSID: written as hex only, key raw" bash -c '[ "$(grep -c "^network={" "$1")" = 2 ] && grep -qx "    psk=$3" "$1" && grep -qx "    ssid=$2" "$1" && ! grep -q "odd" "$1"' _ "$CONF" "$(hex 'My "odd" net\ $(reboot)')" "$SECRET"
    check "the file stays balanced (2 opens, 2 lone closes)" bash -c '[ "$(grep -c "^}$" "$1")" = 2 ]' _ "$CONF"
    : >"$WORK/in"; w OldNet confirm
    # a 64-hex key is written raw
    setup r 1080p
    RAWKEY=$(printf 'ab%.0s' $(seq 32))
    stdin_add "HexKeyNet" "$RAWKEY"; w OldNet add
    check "64 hex digits: written as a raw key without quotes" grep -qx "    psk=$RAWKEY" "$CONF"
    # case-insensitive hex match, quoted existing SSID matched through the text
    : >"$WORK/in"; w OldNet confirm
    printf '%s\n%s\n%s\n' "$(hex OldNet | sed 'y/abcdef/ABCDEF/')" OldNet "$ANOTHER" >"$WORK/in"
    w NewNet add
    check "an existing quoted SSID is found through its text (updated, not duplicated)" bash -c 'grep -qx WIFI=updated "$1" && [ "$(grep -c "^network={" "$2")" = 2 ]' _ "$WORK/out" "$CONF"

    echo "-- restart details, locks, SSID detection --"
    # udhcpc without -b (and written -iwlan0) gets -b when the revert restarts it, so it cannot hang the script
    setup u 1080p
    dhcp_down
    mkdir -p "$R/proc/124"; printf '%s\0' udhcpc -iwlan0 -p /tmp/udhcpc.pid >"$R/proc/124/cmdline"
    stdin_add NewNet "$SECRET"; DM=3 w OldNet add
    wpa_down; dhcp_down; rm -f "$R/wpa.started" "$R/dhcp.started"
    sleep 5
    check "udhcpc restarted with -b appended, argv otherwise exact (-iwlan0 form recognised)" bash -c '[ "$(cat "$1/dhcp.started")" = "$(printf "%s\n" -iwlan0 -p /tmp/udhcpc.pid -b)" ]' _ "$R"
    check "wpa_supplicant restarted too (line without -B gets none appended here: it had -B)" test -s "$R/wpa.started"
    # a wpa_supplicant started without -B gets -B
    setup v 1080p
    mkdir -p "$R/proc/123"; printf '%s\0' wpa_supplicant -iwlan0 -c "$RUNCONF" >"$R/proc/123/cmdline"
    stdin_add NewNet "$SECRET"; DM=3 w OldNet add
    wpa_down; rm -f "$R/wpa.started"
    sleep 5
    check "wpa_supplicant without -B restarted with -B appended" bash -c '[ "$(cat "$1/wpa.started")" = "$(printf "%s\n" -iwlan0 -c "$2" -B)" ]' _ "$R" "$RUNCONF"
    # an empty command line (a kernel thread, or unreadable) is never restarted
    setup e 1080p
    : >"$R/proc/123/cmdline"
    stdin_add NewNet "$SECRET"; DM=3 w OldNet add
    rm -f "$R/wpa.started"; sleep 5
    check "an empty cmdline: nothing is restarted" bash -c '[ ! -f "$1/wpa.started" ]' _ "$R"
    # two breakers of one stale lock: exactly one change goes through
    setup b 1080p
    mkdir "$R/tmp/akam_wifi.lock"; echo 99999999 >"$R/tmp/akam_wifi.lock/pid"
    printf '%s\n%s\n%s\n' "$(hex NetA)" NetA "$SECRET" >"$WORK/inA"
    printf '%s\n%s\n%s\n' "$(hex NetB)" NetB "$ANOTHER" >"$WORK/inB"
    for x in A B; do
        (AKAM_ROOT=$R AKAM_KILL=$R/bin/kill AKAM_WIFI_CUR=OldNet AKAM_WIFI_DEADMAN=4 AKAM_WIFI_ALIVE=1 PATH="$R/bin:$PATH" $SH "$SCRIPT" add <"$WORK/in$x" >"$WORK/out$x" 2>&1) &
    done
    wait
    check "two breakers of a stale lock: one added, the other BUSY" bash -c 'cat "$1" "$2" | grep -c "^WIFI=added" | grep -qx 1 && cat "$1" "$2" | grep -qx WIFI=BUSY && [ "$(grep -c "^network={" "$3")" = 2 ]' _ "$WORK/outA" "$WORK/outB" "$CONF"
    check "no break directory left behind" bash -c '[ ! -d "$1/tmp/akam_wifi.lock.break" ]' _ "$R"
    : >"$WORK/in"; w OldNet confirm
    # break mutex held by a LIVE breaker: a second breaker is BUSY and never touches the (stale) lock
    setup m1 1080p
    stdin_add NetA "$SECRET"; w OldNet add # leaves a pending change for confirm
    rm -rf "$R/tmp/akam_wifi.lock"
    mkdir "$R/tmp/akam_wifi.lock" "$R/tmp/akam_wifi.lock.break"
    echo 99999999 >"$R/tmp/akam_wifi.lock/pid"
    sleep 30 &
    HOLD=$!
    echo "$HOLD" >"$R/tmp/akam_wifi.lock.break/pid"
    : >"$WORK/in"; LW=0 w OldNet confirm
    check "a live breaker holds the break mutex: BUSY, the stale lock is untouched, still pending" bash -c 'grep -qx WIFI=BUSY "$1" && [ "$(cat "$2/tmp/akam_wifi.lock/pid")" = 99999999 ] && [ -d "$2/tmp/akam_wifi.pend" ]' _ "$WORK/out" "$R"
    kill "$HOLD" 2>/dev/null; wait "$HOLD" 2>/dev/null
    # a break directory whose breaker died (pid gone) is cleaned, then the stale lock can be broken
    echo 99999999 >"$R/tmp/akam_wifi.lock.break/pid"
    LW=4 w OldNet confirm
    check "a dead breaker's directory is cleaned and the stale lock broken: confirmed" grep -qx WIFI=confirmed "$WORK/out"
    check "nothing is left behind (lock, break)" bash -c '[ ! -d "$1/tmp/akam_wifi.lock" ] && [ ! -d "$1/tmp/akam_wifi.lock.break" ]' _ "$R"
    # a break directory with NO pid (its breaker died between mkdir and echo) is cleaned after the grace
    setup m2 1080p
    stdin_add NetA "$SECRET"; w OldNet add
    rm -rf "$R/tmp/akam_wifi.lock"
    mkdir "$R/tmp/akam_wifi.lock" "$R/tmp/akam_wifi.lock.break"
    echo 99999999 >"$R/tmp/akam_wifi.lock/pid"
    : >"$WORK/in"; LW=8 w OldNet confirm
    check "a break directory without a pid is cleaned after the grace: confirmed" grep -qx WIFI=confirmed "$WORK/out"
    # a freshly taken lock whose pid is still empty is NOT stolen: its owner shows up (alive) during the grace
    setup m3 1080p
    stdin_add NetA "$SECRET"; w OldNet add
    rm -rf "$R/tmp/akam_wifi.lock"
    mkdir "$R/tmp/akam_wifi.lock"
    : >"$WORK/in"
    (AKAM_ROOT=$R AKAM_WIFI_LOCKWAIT=0 $SH "$SCRIPT" confirm <"$WORK/in" >"$WORK/out3" 2>&1) &
    BG=$!
    sleep 1
    sleep 30 &
    HOLD=$!
    echo "$HOLD" >"$R/tmp/akam_wifi.lock/pid"
    wait "$BG"
    check "an empty-pid lock whose owner appears alive: not stolen, BUSY" bash -c 'grep -qx WIFI=BUSY "$1" && [ "$(cat "$2/tmp/akam_wifi.lock/pid")" = "$3" ] && [ -d "$2/tmp/akam_wifi.pend" ]' _ "$WORK/out3" "$R" "$HOLD"
    kill "$HOLD" 2>/dev/null; wait "$HOLD" 2>/dev/null
    # without tr, an unverified process is never signalled; a confirmed one is
    setup n1 1080p
    rm -rf "$R/proc/123"; mkdir -p "$R/proc/123"
    printf '%s\0' sh -c 'wpa_supplicant -i wlan0' >"$R/proc/123/cmdline"
    stdin_add NetA "$SECRET"; AKAM_WIFI_NO_TR=1 w OldNet add
    check "no tr, argv[0] is sh: no signal sent to that process" bash -c '[ ! -s "$1/kills" ]' _ "$R"
    : >"$WORK/in"; w OldNet confirm
    setup n2 1080p
    stdin_add NetA "$SECRET"; AKAM_WIFI_NO_TR=1 w OldNet add
    check "no tr, argv[0] confirmed from the raw file: reloaded" grep -q -- '-HUP 123' "$R/kills"
    : >"$WORK/in"; w OldNet confirm

    # card-less 2K: /mnt/sdcard is the RAM tree (tmpfs), its wpa.conf a symlink to the persistent /config/akam/wpa.conf
    cardless() { # name: the tmpfs layout
        setup "$1" 2k
        mkdir -p "$R/mnt/sdcard/akam"
        ln -s "$CONF" "$R/mnt/sdcard/akam/wpa.conf"
        ln -s /appfs/akam/busybox "$R/mnt/sdcard/busybox"
        echo "tmpfs /mnt/sdcard tmpfs rw,relatime 0 0" >"$R/proc/mounts"
        cp "$CONF" "$WORK/cl.conf.before"
        cp "$RUNCONF" "$WORK/cl.run.before"
    }
    cardless c1
    stdin_add NetA "$SECRET"; DM=3 w OldNet add
    check "card-less 2K: the persistent /config/akam/wpa.conf is edited" grep -q "$(hex NetA)" "$CONF"
    check "card-less 2K: the RAM tree entry is still a symlink and shows the change" bash -c '[ -L "$1/mnt/sdcard/akam/wpa.conf" ] && grep -q "$2" "$1/mnt/sdcard/akam/wpa.conf"' _ "$R" "$(hex NetA)"
    check "card-less 2K: the running /tmp/wpa.conf has it too, with its band keys" bash -c 'grep -q "$2" "$1" && grep -qx "country=FR" "$1"' _ "$RUNCONF" "$(hex NetA)"
    sleep 5
    check "card-less 2K, unconfirmed: /config, the symlink and the running copy are back byte for byte" bash -c 'cmp -s "$1" "$3" && cmp -s "$2" "$4" && [ -L "$5/mnt/sdcard/akam/wpa.conf" ]' _ "$CONF" "$RUNCONF" "$WORK/cl.conf.before" "$WORK/cl.run.before" "$R"
    # a tmpfs mount with a plain (copied) file at the card path: the persistent file is still the source
    cardless c2
    rm "$R/mnt/sdcard/akam/wpa.conf"; rm "$R/mnt/sdcard/busybox"; cp "$CONF" "$R/mnt/sdcard/akam/wpa.conf"
    stdin_add NetA "$SECRET"; w OldNet add
    check "tmpfs /mnt/sdcard with a copied file: /config edited, the RAM copy not the source" bash -c 'grep -q "$2" "$1/config/akam/wpa.conf" && ! grep -q "$2" "$1/mnt/sdcard/akam/wpa.conf"' _ "$R" "$(hex NetA)"
    : >"$WORK/in"; w OldNet confirm
    # a REAL card (vfat on a block device): the card's file is the source, /config is left alone
    setup c3 2k
    mkdir -p "$R/mnt/sdcard/akam"
    cp "$CONF" "$R/mnt/sdcard/akam/wpa.conf"
    echo "/dev/mmcblk0p1 /mnt/sdcard vfat rw,relatime 0 0" >"$R/proc/mounts"
    cp "$R/mnt/sdcard/akam/wpa.conf" "$WORK/card.before"; cp "$CONF" "$WORK/cfg.before"; cp "$RUNCONF" "$WORK/run.before"
    stdin_add NetA "$SECRET"; DM=3 w OldNet add
    check "real card: the card's wpa.conf is edited, /config untouched, running copy edited" bash -c 'grep -q "$2" "$1/mnt/sdcard/akam/wpa.conf" && cmp -s "$1/config/akam/wpa.conf" "$3" && grep -q "$2" "$4"' _ "$R" "$(hex NetA)" "$WORK/cfg.before" "$RUNCONF"
    sleep 5
    check "real card, unconfirmed: the card file and the running copy are back" bash -c 'cmp -s "$1/mnt/sdcard/akam/wpa.conf" "$2" && cmp -s "$3" "$4"' _ "$R" "$WORK/card.before" "$RUNCONF" "$WORK/run.before"

    # a connected SSID that iwconfig printed with \xNN escapes cannot be matched: it counts as unknown (remove needs --force)
    setup x 1080p
    stdin_add NewNet "$SECRET"; w OldNet add; : >"$WORK/in"; w OldNet confirm
    stdin_ssid NewNet
    w 'New\xc3\xa9Net' remove
    check "an escaped current SSID is unknown: remove refused (REFUSED_UNKNOWN)" grep -qx WIFI=REFUSED_UNKNOWN "$WORK/out"
    w 'New\xc3\xa9Net' list
    check "list reports CURRENT=unknown for an escaped SSID" grep -qx CURRENT=unknown "$WORK/out"

    echo "-- misc --"
    setup m 1080p
    rm -f "$CONF"
    stdin_add NewNet "$SECRET"; w OldNet add
    check "no Wi-Fi file: NO_CONF" grep -qx WIFI=NO_CONF "$WORK/out"
    setup m 1080p
    printf 'network={\n ssid="x"\n psk="12345678"\n' >"$CONF"
    stdin_add NewNet "$SECRET"; w OldNet add
    check "an open network block: refused, file untouched" bash -c 'grep -qx WIFI=WRITE_FAILED "$1"' _ "$WORK/out"
    setup m 1080p
    stdin_add NewNet "$SECRET"; w OldNet add
    stdin_add Other "$SECRET"; w OldNet add
    check "a second change before the confirmation: BUSY" grep -qx WIFI=BUSY "$WORK/out"
    : >"$WORK/in"; w OldNet confirm
    # the lock: a second change while one runs is BUSY, and the lock records its owner
    setup l 1080p
    stdin_add NewNet "$SECRET"
    (AKAM_ROOT=$R AKAM_KILL=$R/bin/kill AKAM_WIFI_CUR=OldNet AKAM_WIFI_DEADMAN=4 AKAM_WIFI_ALIVE=2 $SH "$SCRIPT" add <"$WORK/in" >"$WORK/out1" 2>&1) &
    sleep 1
    check "the lock directory holds the pid of its owner" bash -c '[ -s "$1/tmp/akam_wifi.lock/pid" ]' _ "$R"
    stdin_add Other "$SECRET"; w OldNet add
    check "a concurrent add is BUSY (and changes nothing)" bash -c 'grep -qx WIFI=BUSY "$1" && [ "$(grep -c "^network={" "$2")" = 2 ]' _ "$WORK/out" "$CONF"
    wait
    check "the first add finished normally" grep -qx WIFI=added "$WORK/out1"
    check "the lock is released" bash -c '[ ! -d "$1/tmp/akam_wifi.lock" ]' _ "$R"
    # confirm waits for the lock a revert holds: a live owner makes it BUSY, nothing is confirmed
    sleep 30 &
    HOLD=$!
    mkdir "$R/tmp/akam_wifi.lock"; echo "$HOLD" >"$R/tmp/akam_wifi.lock/pid"
    : >"$WORK/in"; LW=1 w OldNet confirm
    check "confirm while the lock is held: BUSY, still pending" bash -c 'grep -qx WIFI=BUSY "$1" && [ -d "$2/tmp/akam_wifi.pend" ]' _ "$WORK/out" "$R"
    kill "$HOLD" 2>/dev/null; wait "$HOLD" 2>/dev/null
    w OldNet confirm
    check "confirm after the owner is gone (stale lock): confirmed" grep -qx WIFI=confirmed "$WORK/out"
    w OldNet bogus
    check "unknown command: usage, exit 2" bash -c '! AKAM_ROOT=$1 $2 "$3" bogus >/dev/null 2>&1' _ "$R" "$SH" "$SCRIPT"
    # CRLF conf
    setup c 1080p
    sed -i 's/$/\r/' "$CONF"
    stdin_add NewNet "$SECRET"; w OldNet add
    check "a CRLF file keeps working (2 networks)" bash -c '[ "$(grep -c "^network={" "$1")" = 2 ]' _ "$CONF"
    # no wpa_supplicant running: only the file changes
    setup n 1080p
    wpa_down
    stdin_add NewNet "$SECRET"; w OldNet add
    check "no wpa_supplicant: file written, no signal sent" bash -c '[ ! -s "$1/kills" ] && grep -q "$2" "$3"' _ "$R" "$(hex NewNet)" "$CONF"
done

echo "RESULT: $PASS passed, $FAIL failed"
[ "$FAIL" = 0 ]
