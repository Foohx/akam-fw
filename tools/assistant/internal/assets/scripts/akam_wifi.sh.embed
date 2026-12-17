#!/bin/sh
# akam_wifi.sh -- list, add, update and remove the Wi-Fi networks of an installed camera (1080p and Rotatable 2K),
# run on the camera (BusyBox sh) from its RAM by the assistant ("akam wifi add|list|remove"), never installed.
#
# Usage (every secret and every SSID comes on standard input: nothing sensitive is ever a command-line argument):
#   sh akam_wifi.sh list        read-only: the networks of the file, the connected one, and the pending change if any
#   sh akam_wifi.sh add         stdin: line 1 SSID in hex (2..64 hex digits), line 2 the SSID as text, line 3 the 64-hex-digit PSK
#                               (the assistant derives it from the passphrase: PBKDF2-HMAC-SHA1, 4096 rounds, salt = SSID)
#   sh akam_wifi.sh remove      stdin: lines 1 and 2 as above. Refuses the network in use and the last network
#   sh akam_wifi.sh remove-force  same, but the network in use may go while another one is known
#   sh akam_wifi.sh confirm     the PC reached the camera again: keep the change (stops the dead-man)
#   sh akam_wifi.sh watch       internal: the dead-man timer (detached by add/remove)
#
# add keeps every network that is there. A NEW network gets a priority LOWER or EQUAL to the lowest one already known,
# so the camera keeps its current network while it is in range and moves to the new one by itself when the old router
# goes away. The SSID of an EXISTING block is updated (new password, same priority): the "my router changed its
# password" case. The SSID is written in hex and the key as a raw 64-hex-digit psk= line, NEVER quoted: wpa_supplicant cuts
# a line at a '#' outside quotes, so a clear passphrase holding " and # could make the file unparsable (and wpa_supplicant
# exits on a reload). The clear password never reaches the camera nor its flash. Nothing but hex digits is written from
# the input.
#
# Safety:
# - the file is rewritten as a temp file of the SAME directory (mode 0600), checked (blocks balanced, expected number
#   of networks, the new SSID there or gone, never empty) BEFORE it is moved into place; sync before and after the mv.
#   One flash write per change (/config and /etc/config are flash); the dead-man revert is a second one, rare.
# - wpa_supplicant is told to reload with SIGHUP. A conf it cannot parse makes it EXIT, so every change arms a DEAD-MAN:
#   the old file(s) are kept in RAM ($TMP/akam_wifi.pend) and restored by a detached timer (default 90 s) unless the
#   assistant proves from the PC that the camera is reachable and runs `confirm`. A reload that kills wpa_supplicant
#   reverts at once, and the revert STARTS wpa_supplicant (and udhcpc if it was running) again with the command lines
#   seen in `ps` before the change. A reboot inside the window keeps the new file (the boot starts everything itself).
# - one change at a time: a lock directory with its owner's pid (stale when that pid is gone); confirm and the timer's
#   revert take it too, so they cannot interleave. The timer is started with setsid when there is one and ignores HUP.
# - the 2K runs wpa_supplicant on a rendered copy (-c /tmp/wpa.conf, country/freq_list keys kept): the same edit is
#   applied to that copy, so the change is live at once and the source (/config/akam/wpa.conf, or the card's
#   akam/wpa.conf) is what survives the reboot.
# - the file content is never printed: `list` prints the SSID text (never a password), nothing else.
#
# Result lines (stdout): WIFI=added | updated | removed | unchanged  (then DEADMAN=<seconds> when a timer was armed)
#   WIFI=BAD_SSID | BAD_PASSWORD | BAD_INPUT   exit 2, nothing changed
#   WIFI=NO_CONF                               exit 1 (no Wi-Fi file to edit)
#   WIFI=UNKNOWN_SSID | REFUSED_CURRENT | REFUSED_UNKNOWN | REFUSED_LAST   exit 3, nothing changed
#     (REFUSED_UNKNOWN: the camera cannot tell which network it uses: the 2K has neither iwconfig nor iw)
#   WIFI=BUSY                                  exit 4 (a change runs or waits for its confirmation)
#   WIFI=WRITE_FAILED                          exit 1, nothing changed
#   WIFI=REVERTED                              exit 5 (the reload killed wpa_supplicant: the old file is back)
# list: CONF=<kind> / CURRENT=<ssid | none | unknown> / NET=<ssid value as written in the file> PRIORITY=<n> / PENDING=yes
#
# Paths are prefixed by $AKAM_ROOT (empty on the camera) for the host test. Test hooks: AKAM_WIFI_CONF (the file),
# AKAM_TMP_DIR, AKAM_WIFI_DEADMAN (s, 90), AKAM_WIFI_CUR (the connected SSID, "" = none), AKAM_PROC (the /proc to read), AKAM_MOUNTS, AKAM_KILL, AKAM_WIFI_ALIVE (s, 3), AKAM_WIFI_LOCKWAIT (s, 10).
# BusyBox 1.30 ash/sed/grep only (no awk, tr, od, mktemp).

ROOT=${AKAM_ROOT:-}
TMPD=${AKAM_TMP_DIR:-$ROOT/tmp}
DEADMAN=${AKAM_WIFI_DEADMAN:-90}
ALIVE=${AKAM_WIFI_ALIVE:-3}
LOCKWAIT=${AKAM_WIFI_LOCKWAIT:-10}
PROC=${AKAM_PROC:-$ROOT/proc}
MOUNTS=${AKAM_MOUNTS:-$PROC/mounts}
KILL=${AKAM_KILL:-kill}
IFACE=wlan0
PEND=$TMPD/akam_wifi.pend
LOCK=$TMPD/akam_wifi.lock
TAB=$(printf '\t')
CR=$(printf '\r')
umask 077

usage() {
    echo "usage: sh akam_wifi.sh list|add|remove|remove-force|confirm   (SSID and password on standard input)" >&2
    exit 2
}
word() { echo "WIFI=$1"; }
die() { # die EXIT WORD
    word "$2"
    exit "$1"
}

# ---------------------------------------------------------------- where the files are
# cardless: is /mnt/sdcard the RAM tree of a card-less 2K (akam_flash_boot.sh builds /tmp/akamsd and bind-mounts it there, its
# files are symlinks to /config/akam)? Same test as that script (`busybox` is a symlink there), plus: the mount is a tmpfs, or
# the card's wpa.conf is itself a symlink. A real SD card is a block device (vfat) with regular files.
cardless() {
    sd=$ROOT/mnt/sdcard
    [ -L "$sd/busybox" ] && return 0
    [ -L "$sd/akam/wpa.conf" ] && return 0
    grep -q "^[^ ]* /mnt/sdcard tmpfs " "$MOUNTS" 2>/dev/null
}

# src_conf: the file that survives a reboot. A REAL card's akam/wpa.conf wins on a 2K booted from a card (as akam_net.sh does);
# on a card-less 2K the card path is only a RAM copy (symlink), the persistent file is /config/akam/wpa.conf (jffs2); then the
# 1080p one. The RAM copy follows by itself (it is a symlink to the persistent file, which is replaced by rename).
src_conf() {
    if [ -n "${AKAM_WIFI_CONF:-}" ]; then
        echo "$AKAM_WIFI_CONF"
        return 0
    fi
    if ! cardless && [ -f "$ROOT/mnt/sdcard/akam/wpa.conf" ]; then
        echo "$ROOT/mnt/sdcard/akam/wpa.conf"
        return 0
    fi
    for f in "$ROOT/config/akam/wpa.conf" "$ROOT/etc/config/wpa_supplicant.conf"; do
        [ -f "$f" ] && {
            echo "$f"
            return 0
        }
    done
    return 1
}

# proc_argv NAME OUTFILE: find a process of $PROC whose argv[0] is NAME (a path ending in it) and that works on wlan0 (`-i wlan0`
# or `-iwlan0`). Sets CPID (empty when none) and writes its argv to OUTFILE, one argument per line, byte for byte (empty
# when `tr` is missing or the command line is empty: /proc/PID/cmdline is NUL separated, `ps` cuts at 80 columns and
# must never be used for this). The process is found with grep -a on the raw file, which needs no tr.
proc_argv() {
    pa_nm=$1
    pa_out=$2
    CPID=
    mkdir -p "$TMPD" 2>/dev/null
    : >"$pa_out"
    for pa_d in "$PROC"/[0-9]*; do
        [ -r "$pa_d/cmdline" ] || continue
        grep -qaE "^(.*/)?$pa_nm" "$pa_d/cmdline" 2>/dev/null || continue
        grep -qa "$IFACE" "$pa_d/cmdline" 2>/dev/null || continue
        CPID=${pa_d##*/}
        if [ -z "${AKAM_WIFI_NO_TR:-}" ] && command -v tr >/dev/null 2>&1; then
            tr '\0' '\n' <"$pa_d/cmdline" >"$pa_out.tmp" 2>/dev/null
            # the first argument must be the program itself and the interface an argument of its own
            IFS= read -r pa_a0 <"$pa_out.tmp"
            case $pa_a0 in
                "$pa_nm" | */"$pa_nm")
                    if grep -qx -e "-i$IFACE" "$pa_out.tmp" || { grep -qx -e '-i' "$pa_out.tmp" && grep -qx "$IFACE" "$pa_out.tmp"; }; then
                        mv -f "$pa_out.tmp" "$pa_out"
                        return 0
                    fi
                    ;;
            esac
            rm -f "$pa_out.tmp"
            CPID=
            continue
        fi
        # No tr: argv[0] is confirmed from the raw file read by the shell (which drops the NULs: "wpa_supplicant-Dnl80211-i..."):
        # the program name must be followed by an option or by the end. A process that cannot be confirmed is NOT taken (no signal).
        IFS= read -r pa_raw <"$pa_d/cmdline"
        case $pa_raw in
            "$pa_nm" | "$pa_nm"-* | */"$pa_nm" | */"$pa_nm"-*) return 0 ;; # known, its argv is not: nothing is restarted by this script
        esac
        CPID=
    done
    return 0
}

# wpa_info: WPID, WCONF (the -c file) and WARGV (the file holding its argv, empty when unknown) of the running wpa_supplicant
wpa_info() {
    WPID=
    WCONF=
    WARGV=
    proc_argv wpa_supplicant "$TMPD/akam_wifi.argv.wpa"
    [ -n "$CPID" ] || return 0
    WPID=$CPID
    [ -s "$TMPD/akam_wifi.argv.wpa" ] || return 0
    WARGV=$TMPD/akam_wifi.argv.wpa
    wi_prev=
    while IFS= read -r wi_a; do
        if [ "$wi_prev" = -c ]; then
            WCONF=$wi_a
            break
        fi
        case $wi_a in -c?*) WCONF=${wi_a#-c} ;; esac
        wi_prev=$wi_a
    done <"$WARGV"
}
# dhcp_info: DARGV, the file holding the argv of the udhcpc of wlan0 (empty when none or unknown)
dhcp_info() {
    DARGV=
    proc_argv udhcpc "$TMPD/akam_wifi.argv.dhcp"
    [ -n "$CPID" ] && [ -s "$TMPD/akam_wifi.argv.dhcp" ] && DARGV=$TMPD/akam_wifi.argv.dhcp
    return 0
}

# current_ssid: the SSID the camera is connected to (text), "none" when the interface is not associated, "unknown" when
# no tool can tell
current_ssid() {
    cs_=$(current_ssid_raw)
    # iwconfig and iw print non-printable bytes as \xNN: a name that cannot be matched exactly is "unknown"
    case $cs_ in *\\*) echo unknown ;; *) echo "$cs_" ;; esac
}
current_ssid_raw() {
    if [ "${AKAM_WIFI_CUR+x}" = x ]; then
        if [ -n "$AKAM_WIFI_CUR" ]; then echo "$AKAM_WIFI_CUR"; else echo none; fi
        return 0
    fi
    if command -v iwconfig >/dev/null 2>&1; then
        out=$(iwconfig "$IFACE" 2>/dev/null)
        if [ -n "$out" ]; then
            cs=$(printf '%s\n' "$out" | sed -n 's/.*ESSID:"\(.*\)".*/\1/p' | head -n 1)
            if [ -n "$cs" ]; then echo "$cs"; else echo none; fi
            return 0
        fi
    fi
    if command -v iw >/dev/null 2>&1; then
        out=$(iw dev "$IFACE" link 2>/dev/null)
        if [ -n "$out" ]; then
            cs=$(printf '%s\n' "$out" | sed -n 's/^[ ]*SSID: //p' | head -n 1)
            if [ -n "$cs" ]; then echo "$cs"; else echo none; fi
            return 0
        fi
    fi
    echo unknown
}

# ---------------------------------------------------------------- reading the file
lower() { printf '%s\n' "$1" | sed 'y/ABCDEF/abcdef/'; }
# trim: the value of a "key=value" line, no blanks around, no CR
trim() {
    printf '%s\n' "$1" | sed "s/^[ $TAB]*//; s/[ $TAB$CR]*\$//"
}
is_open() { # a lone "network={" line
    case $(trim "$1") in 'network={') return 0 ;; esac
    return 1
}
is_close() {
    [ "$(trim "$1")" = '}' ]
}

# balanced FILE: every network={ is closed by a lone } and no block is left open (nested opens are refused)
balanced() {
    bo=0
    bn=0
    while IFS= read -r l || [ -n "$l" ]; do
        if is_open "$l"; then
            [ "$bo" = 0 ] || return 1
            bo=1
            bn=$((bn + 1))
        elif is_close "$l"; then
            [ "$bo" = 1 ] && bo=0
        fi
    done <"$1"
    [ "$bo" = 0 ]
}

# ssid_of_line LINE: the value of an "ssid=" line, empty when it is another key
ssid_of_line() {
    sv=$(trim "$1")
    case $sv in ssid=*) printf '%s\n' "${sv#ssid=}" ;; esac
}

# matches VALUE: does a file's ssid value name the SSID of the request (hex, either case, or "text")
matches() {
    [ -n "$1" ] || return 1
    case $1 in
        \"*\") [ "$1" = "\"$RAW\"" ] ;;
        *) [ "$(lower "$1")" = "$HEX" ] ;;
    esac
}

# scan FILE: sets NNET (networks), MINPRIO (lowest priority, 0 when a block has none), NMATCH (blocks of the request SSID),
# MATCHPRIO (priority of the first one)
scan() {
    NNET=0
    MINPRIO=
    NMATCH=0
    MATCHPRIO=0
    inb=0
    bs=
    bp=0
    while IFS= read -r l || [ -n "$l" ]; do
        if [ "$inb" = 0 ]; then
            if is_open "$l"; then
                inb=1
                bs=
                bp=0
            fi
            continue
        fi
        if is_close "$l"; then
            inb=0
            NNET=$((NNET + 1))
            if [ -z "$MINPRIO" ] || [ "$bp" -lt "$MINPRIO" ]; then MINPRIO=$bp; fi
            if [ -n "$bs" ] && matches "$bs"; then
                [ "$NMATCH" != 0 ] || MATCHPRIO=$bp
                NMATCH=$((NMATCH + 1))
            fi
            continue
        fi
        v=$(ssid_of_line "$l")
        [ -z "$v" ] || bs=$v
        p=$(trim "$l")
        case $p in
            priority=*)
                p=${p#priority=}
                case $p in '' | *[!0-9]*) ;; *) bp=$p ;; esac
                ;;
        esac
    done <"$1"
    [ -n "$MINPRIO" ] || MINPRIO=0
}

# ---------------------------------------------------------------- writing the file
# put_block PRIO: the block written for the request (hex SSID, raw hex key, key_mgmt)
put_block() {
    echo 'network={'
    echo "    ssid=$HEX"
    echo "    psk=$PW"
    echo '    key_mgmt=WPA-PSK'
    [ "$1" -gt 0 ] && echo "    priority=$1"
    echo '}'
}

# rewrite SRC DEST MODE PRIO: DEST = SRC with the request applied. MODE add (replace the blocks of the SSID by one new
# block, or append one), remove (drop the blocks of the SSID). Every other line is copied byte for byte.
rewrite() {
    inb=0
    done_=0
    blk=
    while IFS= read -r l || [ -n "$l" ]; do
        if [ "$inb" = 0 ]; then
            if is_open "$l"; then
                inb=1
                blk=$l
                bs=
                continue
            fi
            printf '%s\n' "$l"
            continue
        fi
        blk=$blk"
$l"
        if is_close "$l"; then
            inb=0
            if [ -n "$bs" ] && matches "$bs"; then
                if [ "$3" = add ] && [ "$done_" = 0 ]; then
                    put_block "$4"
                    done_=1
                fi
            else
                printf '%s\n' "$blk"
            fi
            continue
        fi
        v=$(ssid_of_line "$l")
        [ -z "$v" ] || bs=$v
    done <"$1" >"$2"
    [ "$3" = add ] && [ "$done_" = 0 ] && put_block "$4" >>"$2"
    return 0
}

# apply_one FILE MODE PRIO: rewrite FILE through a temp file of its directory, check it, move it into place (atomic)
apply_one() {
    scan "$1"
    if [ "$2" = add ]; then
        ex_net=$((NNET - NMATCH + 1))
        ex_match=1
    else
        ex_net=$((NNET - NMATCH))
        ex_match=0
    fi
    d=$(dirname "$1")
    t=$d/.akam_wifi.new.$$
    rm -f "$d"/.akam_wifi.new.* 2>/dev/null # leftovers of a power cut between write and rename
    if ! rewrite "$1" "$t" "$2" "$3" || ! chmod 600 "$t" || ! balanced "$t"; then
        rm -f "$t"
        return 1
    fi
    scan "$t"
    if [ "$NNET" != "$ex_net" ] || [ "$NMATCH" != "$ex_match" ]; then
        rm -f "$t"
        return 1
    fi
    sync
    mv -f "$t" "$1" || {
        rm -f "$t"
        return 1
    }
    sync
    return 0
}

# ---------------------------------------------------------------- reload, dead-man
reload() {
    wpa_info
    [ -n "$WPID" ] || return 0 # not running: the file is read at its next start
    $KILL -HUP "$WPID" 2>/dev/null
    return 0
}
# run_argv FILE FLAG...: run the command whose argv is in FILE (one argument per line, exactly as it was), in the background
# of its own (a restarted daemon must never keep the script waiting): FLAG is appended unless one of the FLAGs is already there
run_argv() {
    ra_f=$1
    ra_add=$2
    shift 2
    ra_have=0
    set -- "$ra_add" "$@" --
    ra_list=$*
    set --
    while IFS= read -r ra; do
        case " $ra_list " in *" $ra "*) ra_have=1 ;; esac
        set -- "$@" "$ra"
    done <"$ra_f"
    [ $# -gt 0 ] || return 1
    [ "$ra_have" = 1 ] || set -- "$@" "$ra_add"
    "$@" </dev/null >/dev/null 2>&1
}
# restart_wifi: after a revert, bring back what the change may have killed, with the exact argument lists saved before it:
# wpa_supplicant (-B appended when the list has none), then udhcpc when it ran and does not any more (-b appended when it
# has neither -b nor -B). A list that was not saved (it did not run, or its command line could not be read) restarts nothing.
restart_wifi() {
    [ -s "$PEND/wpa.argv" ] || return 0
    wpa_info
    if [ -z "$WPID" ]; then
        run_argv "$PEND/wpa.argv" -B -B
        sleep "$ALIVE"
    else
        $KILL -HUP "$WPID" 2>/dev/null
    fi
    if [ -s "$PEND/dhcp.argv" ]; then
        dhcp_info
        [ -n "$DARGV" ] || run_argv "$PEND/dhcp.argv" -b -b -B
    fi
    return 0
}
wpa_alive() {
    wpa_info
    [ -n "$WPID" ]
}

# take_lock: mkdir is the atomic step, the owner's pid goes into $LOCK/pid; a lock whose owner is gone is stale. A lock
# directory without a pid yet (its owner is between mkdir and echo) gets a short grace. 1 = held by a live process.
take_lock() {
    mkdir -p "$TMPD" 2>/dev/null
    if mkdir "$LOCK" 2>/dev/null; then
        echo $$ >"$LOCK/pid"
        return 0
    fi
    w=0
    while :; do
        lp=
        [ -r "$LOCK/pid" ] && IFS= read -r lp <"$LOCK/pid"
        if [ -n "$lp" ]; then
            kill -0 "$lp" 2>/dev/null && return 1
            break
        fi
        [ "$w" -lt 2 ] || break
        [ -d "$LOCK" ] || break
        sleep 1
        w=$((w + 1))
    done
    # Breaking a stale lock: only ONE breaker at a time (the break directory is the atomic mutex), who judges again inside it,
    # so a second breaker can never remove the fresh lock the first one just made. The lock that was judged is remembered by its
    # inode: a different one (or one with a live owner) is a new lock and is left alone.
    id0=$(ls -di "$LOCK" 2>/dev/null)
    if ! mkdir "$LOCK.break" 2>/dev/null; then
        # held by another breaker, or left by a breaker that died: a pid that is gone, or none after the grace, means dead
        bw=0
        bp=
        while :; do
            [ -r "$LOCK.break/pid" ] && IFS= read -r bp <"$LOCK.break/pid"
            [ -z "$bp" ] || break
            [ -d "$LOCK.break" ] || break
            [ "$bw" -lt 2 ] || break
            sleep 1
            bw=$((bw + 1))
        done
        if [ -d "$LOCK.break" ] && { [ -z "$bp" ] || ! kill -0 "$bp" 2>/dev/null; }; then rm -rf "$LOCK.break"; fi
        return 1
    fi
    echo $$ >"$LOCK.break/pid"
    if [ -d "$LOCK" ]; then
        iw_=0
        while :; do
            lp=
            [ -r "$LOCK/pid" ] && IFS= read -r lp <"$LOCK/pid"
            [ -z "$lp" ] || break
            [ "$iw_" -lt 2 ] || break # same grace as before the mutex: the owner may be between mkdir and echo
            sleep 1
            iw_=$((iw_ + 1))
        done
        if [ "$(ls -di "$LOCK" 2>/dev/null)" != "$id0" ] || { [ -n "$lp" ] && kill -0 "$lp" 2>/dev/null; }; then
            rm -rf "$LOCK.break"
            return 1 # taken again meanwhile (another lock, or its owner shows up alive)
        fi
    fi
    rm -rf "$LOCK"
    if mkdir "$LOCK" 2>/dev/null; then
        echo $$ >"$LOCK/pid"
        rm -rf "$LOCK.break"
        return 0
    fi
    rm -rf "$LOCK.break"
    return 1
}
# wait_lock: take_lock, waiting up to LOCKWAIT seconds (confirm and the timer must not give up while a change finishes)
wait_lock() {
    wl_=0
    while ! take_lock; do
        [ "$wl_" -lt "$LOCKWAIT" ] || return 1
        sleep 1
        wl_=$((wl_ + 1))
    done
}
drop_lock() { rm -rf "$LOCK"; }

# arm_pending SRC [RUN]: keep the old files in RAM
arm_pending() {
    rm -rf "$PEND"
    mkdir -p "$PEND" || return 1
    cp -p "$1" "$PEND/src.bak" || return 1
    printf '%s\n' "$1" >"$PEND/src.path"
    [ -z "$WARGV" ] || cp "$WARGV" "$PEND/wpa.argv"
    dhcp_info
    [ -z "$DARGV" ] || cp "$DARGV" "$PEND/dhcp.argv"
    if [ -n "${2:-}" ]; then
        cp -p "$2" "$PEND/run.bak" || return 1
        printf '%s\n' "$2" >"$PEND/run.path"
    fi
    return 0
}

# restore_one BAK PATHFILE: put the old bytes back (atomic, same directory)
restore_one() {
    [ -f "$1" ] || return 0
    rp=
    IFS= read -r rp <"$2"
    [ -n "$rp" ] || return 1
    rt=$(dirname "$rp")/.akam_wifi.rst.$$
    if cp -p "$1" "$rt" && sync && mv -f "$rt" "$rp"; then
        sync
        return 0
    fi
    rm -f "$rt"
    return 1
}
revert() {
    [ -d "$PEND" ] || return 0
    restore_one "$PEND/src.bak" "$PEND/src.path"
    restore_one "$PEND/run.bak" "$PEND/run.path"
    restart_wifi # reads the saved command lines from $PEND
    rm -rf "$PEND"
}

# ---------------------------------------------------------------- input
read_ssid() {
    HEX=
    RAW=
    IFS= read -r HEX || true
    IFS= read -r RAW || true
    HEX=${HEX%"$CR"}
    RAW=${RAW%"$CR"}
    case $HEX in '' | *[!0-9a-fA-F]*) die 2 BAD_SSID ;; esac
    n=${#HEX}
    [ "$n" -ge 2 ] && [ "$n" -le 64 ] && [ $((n % 2)) = 0 ] || die 2 BAD_SSID
    HEX=$(lower "$HEX")
    case $RAW in *"$TAB"* | *"$CR"* | *\"*) RAW=$HEX ;; esac # a text that cannot be compared: only the hex form matches
}
# read_password: the PSK, exactly 64 hex digits (the assistant derives it from the passphrase); nothing else is accepted,
# so no quote, '#', backslash or newline can ever reach the file
read_password() {
    PW=
    IFS= read -r PW || true
    PW=${PW%"$CR"}
    case $PW in '' | *[!0-9a-fA-F]*) die 2 BAD_PASSWORD ;; esac
    [ "${#PW}" = 64 ] || die 2 BAD_PASSWORD
    PW=$(lower "$PW")
    return 0
}

# ---------------------------------------------------------------- commands
cmd_list() {
    SRC=$(src_conf) || die 1 NO_CONF
    echo "CONF=$SRC"
    echo "CURRENT=$(current_ssid)"
    inb=0
    bs=
    bp=0
    while IFS= read -r l || [ -n "$l" ]; do
        if [ "$inb" = 0 ]; then
            if is_open "$l"; then
                inb=1
                bs=
                bp=0
            fi
            continue
        fi
        if is_close "$l"; then
            inb=0
            [ -z "$bs" ] || echo "NET=$bs PRIORITY=$bp"
            continue
        fi
        v=$(ssid_of_line "$l")
        [ -z "$v" ] || bs=$v
        p=$(trim "$l")
        case $p in
            priority=*)
                p=${p#priority=}
                case $p in '' | *[!0-9]*) ;; *) bp=$p ;; esac
                ;;
        esac
    done <"$SRC"
    [ ! -d "$PEND" ] || echo "PENDING=yes"
    return 0
}

# change MODE: add or remove (remove-force is remove with FORCE=1)
change() {
    mode=$1
    SRC=$(src_conf) || die 1 NO_CONF
    read_ssid
    if [ "$mode" = add ]; then read_password; fi
    take_lock || die 4 BUSY
    if [ -d "$PEND" ]; then
        drop_lock
        die 4 BUSY
    fi
    balanced "$SRC" || {
        drop_lock
        die 1 WRITE_FAILED
    }
    scan "$SRC"
    total=$NNET
    present=$NMATCH
    prio=0
    if [ "$mode" = add ]; then
        if [ "$present" -gt 0 ]; then
            prio=$MATCHPRIO
        elif [ "$MINPRIO" -gt 0 ]; then
            prio=$((MINPRIO - 1))
        fi
        res=added
        [ "$present" -gt 0 ] && res=updated
    else
        if [ "$present" = 0 ]; then
            drop_lock
            die 3 UNKNOWN_SSID
        fi
        if [ $((total - present)) -lt 1 ]; then
            drop_lock
            die 3 REFUSED_LAST
        fi
        cur=$(current_ssid)
        if [ "${FORCE:-0}" != 1 ] && [ "$cur" = unknown ]; then
            drop_lock
            die 3 REFUSED_UNKNOWN
        fi
        if [ "${FORCE:-0}" != 1 ] && [ "$cur" = "$RAW" ]; then
            drop_lock
            die 3 REFUSED_CURRENT
        fi
        res=removed
    fi
    wpa_info
    RUN=
    if [ -n "$WCONF" ] && [ -f "$WCONF" ] && ! [ "$WCONF" -ef "$SRC" ]; then RUN=$WCONF; fi
    arm_pending "$SRC" "$RUN" || {
        rm -rf "$PEND"
        drop_lock
        die 1 WRITE_FAILED
    }
    # the running copy first (RAM): when its edit fails nothing was written to flash
    if [ -n "$RUN" ] && ! apply_one "$RUN" "$mode" "$prio"; then
        rm -rf "$PEND"
        drop_lock
        die 1 WRITE_FAILED
    fi
    if ! apply_one "$SRC" "$mode" "$prio"; then
        revert
        drop_lock
        die 1 WRITE_FAILED
    fi
    reload
    # a conf wpa_supplicant cannot read makes it exit: look a few seconds later
    if [ -n "$WPID" ]; then # it ran before the change
        sleep "$ALIVE"
        if ! wpa_alive; then
            revert
            drop_lock
            die 5 REVERTED
        fi
    fi
    # the dead-man timer, detached: it survives the SSH session that dies with the link
    if command -v setsid >/dev/null 2>&1; then
        setsid sh "$0" watch </dev/null >/dev/null 2>&1 &
    else
        (
            trap '' HUP
            exec sh "$0" watch
        ) </dev/null >/dev/null 2>&1 &
    fi
    drop_lock
    word "$res"
    echo "DEADMAN=$DEADMAN"
    return 0
}

cmd_watch() {
    trap '' HUP
    i=0
    while [ "$i" -lt "$DEADMAN" ]; do
        [ -d "$PEND" ] || exit 0 # confirmed
        sleep 1
        i=$((i + 1))
    done
    [ -d "$PEND" ] || exit 0
    wait_lock || exit 0 # a confirm or another change holds it: it settles the matter
    revert
    drop_lock
    exit 0
}

cmd_confirm() {
    wait_lock || die 4 BUSY
    if [ -d "$PEND" ]; then
        rm -rf "$PEND"
        drop_lock
        word confirmed
    else
        drop_lock
        word nothing-pending
    fi
}

[ $# -eq 1 ] || usage
case $1 in
    list) cmd_list ;;
    add) change add ;;
    remove) change remove ;;
    remove-force)
        FORCE=1
        change remove
        ;;
    confirm) cmd_confirm ;;
    watch) cmd_watch ;;
    *) usage ;;
esac
