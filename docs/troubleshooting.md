# Troubleshooting

> Both cameras. Sections are for the 1080p unless the title says otherwise; the 2K's own symptoms are in [Rotatable 2K](#rotatable-2k) at the end. `akam` is the Go program.

**What this page is for:** something does not work (no network, no video, a password refused, a card problem)
and you want the fix. Look for your symptom in the headings below.

Words used here: **RTSP** is the protocol the camera uses to send its video (port 554); **ONVIF** is a standard
that NVRs (network video recorders) and apps use to find a camera; **MQTT** is a messaging protocol used by home
automation; **UART** is the serial port on the camera's board used for recovery.

Real problems met while installing and using Akam, with their fixes. Start with `akam doctor`
(checks the tools on your PC) and `akam status` (shows which step is done, todo or blocked). The
program keeps a log in `~/.local/state/akam/` (it never contains your Wi-Fi password).

Back to the [README](../README.md) or the [documentation index](README.md).

## Finding the camera's IP address

The camera gets its address by DHCP. Options:

- look at your router's list of clients; the Wi-Fi chip's maker shows up as **AltoBeam**;
- use the wizard's `find-camera` step (`akam step find-camera`);
- reserve a fixed address for the camera in your router, so it never changes
  ([network hardening](using_akam.md#network-hardening)).

In this documentation the address is always written `<camera-ip>`.

## "No medium found" with a USB card reader

The reader is detected but the card cannot be read (`No medium found`, an empty `lsblk` size).
Cheap readers often fail like this. Unplug and replug the reader, try another USB port, then another
reader (or a built-in SD slot). Check with `lsblk` that the card shows a size before going on. The SD
tool only accepts whole removable USB or SD disks, never a partition or a system disk.

## A multi-line paste ate a prompt

Pasting several lines into a terminal can feed the next line to a prompt before you read it. Paste
**one command at a time**. The wizard's confirmations are a red yes/no whose default is No, and it
refuses destructive actions without a real terminal, so a wrong or missing answer means nothing was
written: run the step again. When you run `tools/sd/sd_card.sh` by hand it still asks for a typed
`ERASE <device>`, and on the camera `install_with_flash_tool.sh` asks for `YES` alone on its line.

## The camera has no network after removing the card

A camera that was never paired with the vendor app has no `/etc/config/wpa_supplicant.conf`. With the
toolkit card in, the card brings the Wi-Fi up; without it the camera boots with no network, and
`akam step verify` times out after the power cycle ("the camera is not on the network"). The
wizard creates that file from the card's Wi-Fi settings during `flash` and `verify` (and never asks you
to remove the card before), so this mostly happens after a manual install or when the card holds a
password the wizard cannot copy (it contains a `"`, a `\` or a line break, or is not 8 to 63 characters).

Fix: put the card back, power-cycle, wait two minutes, and either run `akam step verify` again, or on
the camera (telnet 24, or SSH) run the same script the wizard uses:

```sh
sh /tmp/sd/preflight_check.sh --ensure-wifi     # or /mnt/preflight_check.sh; prints WIFI=CREATED or the reason
```

By hand (replace the two values; the file must be only readable by root):

```sh
umask 077
cat > /etc/config/wpa_supplicant.conf <<'EOF'
ctrl_interface=/var/run/wpa_supplicant
update_config=1
network={
    ssid="YOUR_WIFI_NAME"
    psk="YOUR_WIFI_PASSWORD"
    key_mgmt=WPA-PSK
}
EOF
chmod 600 /etc/config/wpa_supplicant.conf
sync
```

Then power-cycle without the card. Also check your router: the camera's address may have changed.

## Changing your Wi-Fi router

**Before the change (the camera is still online).** From your computer:

```sh
akam wifi list              # the saved networks, the connected one (never a password)
akam wifi add               # asks the new network name and its password (not shown), then "Add it? [y/N]"
```

`akam wifi add` keeps the current network and adds the new one with the same or a lower priority, so the camera keeps
using the old router while it is there and moves to the new one **by itself** when the old one is switched off. Both
cameras: the 1080p edits `/etc/config/wpa_supplicant.conf`, the 2K edits `/config/akam/wpa.conf` (and its running copy).
Nothing else changes (the 2K band and country stay as they are). In the assistant: Camera options > Network > Wi-Fi.

- Use the 2.4 GHz name of the new router (the 1080p has no 5 GHz; the 2K uses 2.4 GHz unless you set the band).
- The password is typed without echo, or read from the first line of a file with `--password-file FILE` (the file must be
  mode 600). It never goes in a command line, a log or the saved state; `--ssid NAME` gives the name without the question.
  A password is 8 to 63 printable ASCII characters (or 64 hexadecimal digits). Your computer turns it into the WPA key
  (the standard 4096-round derivation, salted with the network name) and only that key is sent and written, as a raw
  `psk=` line: the clear password never reaches the camera or its flash, and no character in it can break the file.
- **A safety net on the camera.** Every change is a dead-man: the camera keeps the old Wi-Fi file in its RAM, and puts it
  back by itself after about 90 seconds unless this computer reaches the camera again and confirms. So a wrong password
  for the network the camera is *using* (`akam wifi add --ssid THAT_NAME`, which changes its password) cannot cut the
  camera off: it comes back to the old settings. A new name is only *tried* when the camera needs it, which is when the
  old router is gone, so type the password carefully (or use the same name and password on the new router, below).
- `akam wifi remove NAME` removes a saved network. It refuses the network in use, and the last network. To remove the
  network in use while another is saved: `akam wifi remove NAME --force`.
- The file is written once per change (one flash write), as a temporary file moved into place, mode 600.

**After the change (the old router is already gone and the camera is offline).** The camera cannot be reached, so the
fix is on the router: give the new router the **same network name and the same password** as the old one (same
encryption: WPA2-PSK), at 2.4 GHz. The camera reconnects by itself within a few minutes, with another IP address
(look at your router's list, or `akam find-camera`). If you cannot do that, the camera needs its card to be set up again
(a card for an offline camera is a separate feature, see issue #24).

## VLC shows a black screen

VLC sometimes shows a black screen while the camera is fine (a VLC run of 25 minutes without a drop was
validated on hardware, so a persistent black screen is worth investigating). To tell a camera problem
from a VLC one, check with `ffplay`:

```bash
ffplay -rtsp_transport tcp rtsp://<camera-ip>:554/
```

If `ffplay` works, the camera is fine and the problem is in VLC: see the next sections.

## VLC shows the first image and then freezes (UDP)

By default VLC asks for the RTP video over UDP. The RTSP connection (TCP) works, so the player starts and shows
the first frame, but the video packets are sent from the camera to a UDP port of your PC, and a firewall on the PC
that blocks incoming UDP drops them: the picture freezes or stays black. Use TCP, which only needs the outgoing
connection: `vlc --rtsp-tcp rtsp://<camera-ip>:554/` (or Tools, Preferences, Input / Codecs, "RTP over RTSP (TCP)"),
`ffplay -rtsp_transport tcp ...`, and go2rtc over TCP. Or allow incoming UDP from the camera on the PC.

## VLC goes black or stops when its window is on another workspace

Symptom: the picture is fine, you switch to another Hyprland (or other Wayland) workspace, and when
you come back VLC shows a black screen and stays stopped; the log says `buffer deadlock prevented`.

Cause: while the window is not visible, the compositor stops sending frame callbacks. VLC's video
output then blocks, VLC stops reading the network, and the camera drops the stalled client after 15
seconds **by design** (a client that does not read must not hold the only RTSP slot).

Fix: keep the VLC window visible (a second monitor, a floating or pinned window), or put a relay in
front of the camera (go2rtc or MediaMTX) and open the relay's stream in VLC. The relay keeps reading
from the camera whatever the player does.

## The stream stops after about 13 minutes (VLC, live555)

Players that send RTCP receiver reports over the same TCP connection (VLC and anything built on
live555) were dropped after about 13 minutes by older images. This is fixed in the firmware (the
interleaved RTCP input is now read and discarded properly): update your camera with `akam update`
(or `akam flash`) using an image built from a current kit.

## Only one viewer works at a time

The camera serves **one RTSP client at a time**. A second client is answered at once with
`RTSP/1.0 503 Service Unavailable` (with `Retry-After: 10`) and disconnected; the first viewer is not
disturbed and the video does not stutter. Before this change the second client connected and then waited in
silence until the first one left. Players show it as "server busy" or "503"; retry when the first viewer is gone.
A client that stays silent before PLAY is dropped after 20 s (60 s at most to reach PLAY), so a player
that cannot connect right after another one only has to wait that long.
To watch from several places, or to record and watch together, put a relay in front of the camera
(go2rtc is the recommended one; MediaMTX also works): the relay is the only client of the camera and serves as many viewers as you
need.

## Talk (two-way audio) does not work

`akam talk` and the go2rtc / Home Assistant microphone button use the ONVIF audio backchannel on port 554.
The camera offers it only with the video password on (`akam rtsp-auth status`), audio out enabled and
`audio.talk_enable=1`; otherwise it answers `551 Option not supported` and clients fall back to plain
video. A second client gets `503` while another one is connected (the same single-client limit as above: let
go2rtc be the only client). The full list of causes, the counters to read (`audio.talk_*`) and the
configuration examples are in [two-way audio](two_way_audio.md).

## Video settings (`akam video`): bitrate, frame rate, key frames

- The values are saved in `/etc/config/akam/video` on the camera (mode 0600; removed again when every value is back to its default) and read **once, when the video service (`akamd`) starts**: the hardware encoder cannot be changed while it runs. `akam video bitrate 900` therefore says "applies at the next restart of the video service" and asks whether to restart it now (default No). Yes only runs `kill the akamd pid`: the camera's own wrapper starts it again within a few seconds; nothing else is touched (the hardware watchdog `/usr/bin/watchdog` never). If you answer No, the new values apply at the next reboot.
- `akam video` shows the saved values and warns "saved but not running yet" while they differ from what the running encoder uses.
- Allowed values: bitrate 500 to 3000 kbit/s (it is a ceiling for the variable-bitrate encoder, not a fixed rate: a still scene stays well under it), fps 10, 15, 20 or 25 (the frame rates for which the sensor timing was checked on a real camera: it delivered exactly that rate over RTSP with no encoder error; 30 was tested too and is refused because the picture came out dark, grainy and nearly grey), key frame interval 1 to 4 seconds (shorter = quicker start of a viewer and faster recovery after a lost packet, bigger stream). A bad line in the file is ignored with a line in the log and that value stays at its default.
- What a higher frame rate costs (20 or 25 fps): the longest exposure is one frame time, so it gets shorter (25 fps: 40 ms instead of 66 ms at 15 fps). In daylight the picture is the same as at 15 fps, but in dim light it gets darker and grainier, and night mode starts earlier. With a bitrate cap, each frame gets fewer bits at the same cap: raise the cap (`akam video bitrate N`) if the Wi-Fi allows it, or the picture gets softer. Night mode always runs at 10 fps, whatever is configured. If dim scenes look worse than before, go back to `akam video fps 15`.
- Resolution (always 1920x1080) cannot be changed in this version; flip, mirror and ceiling mount are picture settings (`akam picture flip on`, `mirror on`, `ceiling on`; flip and mirror were checked on both cameras, ceiling mount not yet); ONVIF clients are told the configured bitrate, frame rate and GOP length (the key frame interval).
- If the picture is wrong after a change (no video, a reboot loop): remove the file over SSH (`rm /etc/config/akam/video`) and restart `akamd`, or run `akam video bitrate 1536 fps 15 gop 2`.

## The picture is softer than before, or too grainy (sharpness)

Since the sharpness default changed, the 1080p camera runs with `isp.sharpness` -15 on every ISO level of its ISP sharpening. The stock
sharpening amplifies the sensor noise, so the stream was grainy and heavy (about 8 KB per P frame on a still scene against 1.8 KB now).
- Too soft for your taste: `akam picture sharpness -5` (closer to stock) or `akam picture sharpness 0` for the camera's own sharpening.
  Values below -15 get softer quickly (-25 is already too soft on a knitted texture). The value is saved on the camera.
- A camera that saved a picture setting before this change keeps its saved `sharpness=0` (the stock picture) until you run
  `akam picture sharpness -15` or `akam picture reset` (reset sets sharpness -15, the rest 0).
- Over SSH on the camera, until the next restart: `printf 'SET img.sharp_all 0\n' | nc -w 2 127.0.0.1 8091` puts the slider back on the unused manual entry only (the stock behaviour).

## The picture lost fine detail, or pulses at every key frame (denoise)

The 1080p camera runs with `isp.denoise` 2: for each light level it uses the 3D noise-reduction tables of the level 2 steps higher
(stronger temporal denoising). In the A/B on two cameras this lowered the sharpness pulse at each key frame and the loss over a GOP,
for 3 to 7 % less static detail.
- Want the camera's own tables back: `akam picture denoise 0` (saved). `akam picture denoise 1` is a lighter step, up to 4.
- `akam picture` shows `Denoise ...`; `akam picture reset` puts sharpness -15 and denoise 2 back.
- A camera that saved picture values before this update has no `denoise` line and gets 2; an explicit 0 stays 0.
- If `GET isp.denoise` answers 0 while you expect 2, the camera refused the table at start-up (the log has
  `[control] denoise 2 not applied (live table not as decoded)`): the stock tables run, the picture is the one of the previous release.
  Send the output of `printf 'SET img.dump nr\n' | nc -w 2 127.0.0.1 8091` (SSH, loopback) with the report.
- Over SSH, until the next restart: `printf 'SET img.nr3d_bias 0\n' | nc -w 2 127.0.0.1 8091`.

## VLC cannot open the stream, or hardware decoding fails

- Missing plugins (seen on Arch): install `vlc-plugin-live555` (RTSP) and `vlc-plugin-ffmpeg`
  (H.264 decoding).
- Hardware decoding errors or garbage picture: turn it off with

  ```bash
  vlc --rtsp-tcp --avcodec-hw=none rtsp://<camera-ip>:554/
  ```

- The camera serves **one RTSP client at a time** (see above): close the other viewer first.

## 401 Unauthorized, or a password prompt on the stream

The stream is protected by a password when you (or the wizard, at your request) switched on the RTSP
login. Check it:

```bash
akam rtsp-auth status
```

- **`401 Unauthorized`, or the player asks for credentials:** use
  `rtsp://<user>:<password>@<camera-ip>:554/`. VLC may also ask in a dialog; ffplay and ffmpeg want the
  credentials in the address.
- **Still 401 with the right password:** special characters in the password must be URL-encoded in the
  address: `@` is `%40`, `:` is `%3A`, `/` is `%2F`, `?` is `%3F`, `#` is `%23`, `%` is `%25`, a space is
  `%20`. The quickest test is a password with letters and digits only
  (`akam rtsp-auth set`). The user name takes letters, digits and `. _ @ + -`.
- **Several wrong tries in a row:** the camera slows the answers down (up to 2 seconds) and closes the
  connection after 5 failures; wait a minute, then try again with the right password.
- **Forgot the password:** the wizard cannot show it (root can read `/etc/config/akam/credentials` over
  SSH, but do not rely on it). `akam rtsp-auth disable` removes it (and the stored copy),
  `akam rtsp-auth set` sets a new one.
- **`not ONVIF-ready` in `status`:** the camera has the RTSP login but not the clear-text copy that ONVIF needs
  (set by an older image or by hand); run `akam rtsp-auth set` again.
- **`INVALID` in `status`:** the credentials file is damaged. The camera then refuses every request
  until you run `akam rtsp-auth set` or `disable`.
- **A player that was working stops after you changed the password:** expected; it is disconnected and
  must log in again with the new one.
- **`rtsp-auth` says the command is missing:** your image is older than this feature; flash a new one
  (`akam update`). Without it the stream is open, as before.
- Frigate and go2rtc: put the credentials in the stream URL as above (URL-encoded).

## A transfer from the camera hangs or fails

During the backup the camera listens and your PC connects to it (the PC never needs an inbound
connection, so its firewall is not the cause). Check that the PC and the camera are on the same network,
that the router's "AP isolation" or "client isolation" is off, and that the camera still answers
(`ping <camera-ip>`). The wizard retries each file three times and checks size and hash. If it still
fails, the dumps are on the card: copy them by hand and pass the folder with `--backup-dir`
([manual backup](manual/backup-sd.md#9-copy-to-the-pc-and-verify-there)).

## `nc` stays waiting on a Telnet session

When driving the maintenance Telnet by hand (`nc <camera-ip> 24`), `nc` does not exit by itself: it
waits for the camera to close the connection. That is normal. Press `Ctrl+C` once you have the
output you wanted. Telnet is only open while a maintenance card is in the camera
([maintenance flag](manual/ssh-and-lockdown.md#7-maintenance-flag)); with no card it is closed on
purpose.

## GitHub error 5xx while downloading (bootstrap or `get-kit`)

A `502` or `503` from GitHub is temporary. The bootstrap already retries by itself; if it still
fails, wait a few minutes and run the step again (`akam step get-kit`). With no network, use a kit
you already have (`akam get-kit --kit FILE`) or run the bootstrap offline
(`bash tools/build/bootstrap.sh --offline`).

## Downloads behind a proxy

`get-kit` and the SD toolkit download read `HTTPS_PROXY` (or `https_proxy`) and `NO_PROXY` (or
`no_proxy`). Use an HTTP proxy that supports CONNECT, for example
`HTTPS_PROXY=http://proxy.example:3128 akam get-kit`. SOCKS proxies are not supported; use an HTTP
CONNECT proxy via `HTTPS_PROXY`. Localhost and loopback addresses are never sent through the proxy.

## An ONVIF app does not find the camera

ONVIF is off unless you turned it on, and it needs the video password (this arrived in the same release as the
`akam onvif` command; an older image has no ONVIF). Check:

```bash
akam onvif status      # "enabled, port 80", "password: set", "state: ..."
akam onvif enable      # if it says disabled (set the password first: akam rtsp-auth set)
```

If it is enabled and the app still lists nothing, discovery is the usual culprit: it uses UDP multicast
(`239.255.255.250:3702`), which many Wi-Fi access points, guest networks and VLANs filter, and a firewall on the
PC or the NVR can drop the reply. Put the app and the camera on the same subnet, allow UDP 3702 on the app's
machine, then add the camera by hand with its address: `<camera-ip>`, port 80 (or the port you chose), and the
video user name and password. Adding by address does not need discovery. A "not authorized" answer means the
user name or password is wrong, or the app's clock is more than 5 minutes off the camera's while the camera
clock is set. With ONVIF on, 80/tcp and 3702/udp are expected to be open on the camera (`akam step verify` checks it);
without it only 22 and 554 are (8091 too, on an image from before it was closed or after `akam control-port open`; 8092 once an API key exists).

**ONVIF login fails** (ODM or an NVR says "not authorized", or the camera is found but the device is refused):

- Run `akam rtsp-auth set` again, even if a password exists: ONVIF checks the clear-text copy
  `/etc/config/akam/credentials`, which older setups do not have. `akam rtsp-auth status` must say `ONVIF-ready`.
- `akam onvif status` should show the state `on:<port>`. `no_password` means the copy is missing or invalid;
  `error:port_in_use` means another service holds the port (pick another with `akam onvif enable 8080`).
- Use the same user name and password as the video stream. If the camera clock is set (NTP) and the app's clock
  differs by more than 5 minutes, the WS-Security login is refused: fix the clock on either side.
- With the video password off, ONVIF reads are open but reboot, time and name changes are always refused.
- The device address to add by hand is `http://<camera-ip>/onvif/device_service` (add `:PORT` for a port other than
  80). ONVIF was validated on one camera with ONVIF Device Manager ([testing status](testing-status.md)): please report what your app does.

**Check the whole ONVIF surface from a PC** (Python 3, standard library only, no install): replays what ONVIF Device
Manager does on first contact (WS-Discovery, Device, Media and Imaging calls, the refusal of a request without a
password) and prints one line per call with its time:

```bash
python3 -I tools/hw_tests/onvif_check.py 192.0.2.10 viewer --rtsp --no-imaging
```

It asks for the video password without echo. `--rtsp` also does an RTSP DESCRIBE with Digest login on the stream URI
and expects `200` and an H264 video line; `--yes-imaging` changes the brightness for 5 s and restores it (RAM only),
`--no-imaging` skips that, `--no-discovery` skips the multicast probe. Without a password the camera answers HTTP 401
with an empty body and a `WWW-Authenticate` header: that is the expected refusal, shown as `ok`. If the tool prints
"the camera clock is not set", run `akam ntp set`: the camera has no battery clock and boots in the past.
A call that now and then takes about 1 s while most take 25 to 75 ms is Wi-Fi round-trip jitter (compare with
`ping 192.0.2.10`), not a slow ONVIF server.


## The router still shows the old camera name

The camera announces its name (`akam-XXXX`, or the one set with `akam_hostname.sh set NAME`) only when
it asks the router for an address, and it is deliberately not restarted live. After a change, power-cycle
the camera; the router lists the new name after its next DHCP lease (some routers cache the old name
until the lease expires: release it in the router, or wait). `ssh root@<camera-ip> akam_hostname.sh
status` shows the effective, configured and kernel names.

## SSH says "REMOTE HOST IDENTIFICATION HAS CHANGED"

The camera keeps its SSH host key in the CONFIG partition. If CONFIG was erased (factory reset, a
restore), the camera made a new key. If you know why, remove the old entry:

```bash
ssh-keygen -R <camera-ip>
```

A CONFIG wipe also removes your key from the camera, so you need the first-boot card again. Details:
[host key change after a CONFIG wipe](manual/ssh-and-lockdown.md#host-key-change-after-a-config-wipe).

## OpenSSH warns "not using a post-quantum key exchange algorithm"

Newer OpenSSH versions print this when the server (Dropbear on the camera) does not offer a
post-quantum key exchange. The connection still works and is still encrypted. It is harmless on a
LAN; ignore it. The wizard hides it (`ssh -o LogLevel=ERROR`, real errors are still shown); to hide it in
your own ssh commands add `-o LogLevel=ERROR`.

## Speaker output: test the camera speaker by ear

`akamd` drives the camera speaker and has a built-in beep to check it (mono, 8 kHz, route 4, gain 2, the sequence of the stock firmware).
The route and amplifier are switched on at start, then off again after 2 seconds of silence, and on during a beep and for 2 seconds
after. From your PC the assistant does it through the camera's signed API (the camera's own text port 8091 is closed to the network;
the API key of this PC is made once, see [the API key](#this-pc-has-no-api-key-for-this-camera--the-camera-refused-this-pcs-api-key)). No
confirmation is asked. These commands work on both cameras (on a 2K the speaker is off until `audio on`):

```bash
akam audio                  # 1. Is it running? volume, speaker on/off, talk on/off, underruns and drops
akam audio volume 30        # 2. Volume 0 to 100 (saved on the camera)
akam audio beep             #    A short 1 kHz tone (about 1 s); fails with "audio out is not running" when the speaker is off
akam audio off              # 3. Speaker off (at once, and it stays off after a reboot)
akam audio on               #    Speaker on; the camera says when it only starts after a reboot
akam audio talk off         #    Soft switch of the network talk (ONVIF backchannel); `on` to allow it again
akam audio mic off          #    Microphone off: never opened, no audio track in the stream (needs a reboot); `mic on` undoes it
```

The hardware gain, the route (source), the amplifier mode and the volume sweeps below are developer
experiments with no assistant command (1080p). Run them over SSH on the camera (`ssh root@<cam>`), where port 8091
accepts writes; reads (`GET`, `LIST`) work from the PC with `nc` only after `akam control-port open`. The answer starts with `OK` or `ERR`.

```bash
# On the camera, in an SSH session:
printf 'LIST\n' | nc -w 2 127.0.0.1 8091 | grep audio.out_

# Silence or a click only? Check the [audio_out] log lines for "failed", raise the gain, then replay.
#    Source 4 is the stock route and the default; 6 is an experiment, put 4 back if it changes nothing.
printf 'SET audio.out_gain 5\nSET audio.out_test 1\n' | nc -w 3 127.0.0.1 8091
printf 'SET audio.out_source 6\nSET audio.out_test 1\n' | nc -w 3 127.0.0.1 8091

# Levels: hardware gain 0..5 at volume 100, then software volume 100, 50, 25, 10, 0
for g in 0 1 2 3 4 5; do printf 'SET audio.out_volume 100\nSET audio.out_gain %s\nSET audio.out_test 1\n' "$g" | nc -w 2 127.0.0.1 8091; sleep 3; done
for v in 100 50 25 10 0; do printf 'SET audio.out_gain 2\nSET audio.out_volume %s\nSET audio.out_test 1\n' "$v" | nc -w 2 127.0.0.1 8091; sleep 3; done

# Amplifier hiss: hold your ear near the speaker in a quiet room
printf 'SET audio.out_amp on\n'   | nc -w 2 127.0.0.1 8091   # amplifier always on: listen for hiss
printf 'SET audio.out_amp auto\n' | nc -w 2 127.0.0.1 8091   # default: route and amplifier off 2 s after the last sound
```

What to note: the combination that is audible (source, gain), the comfortable gain and volume, hiss with
`on`, any pop when the amplifier switches, and whether the video and microphone of the RTSP stream stay
normal while a beep plays (the beep itself is heard on the stream, about a second late).

To see what the camera did, read the log lines on port 8091 over SSH (`nc 127.0.0.1 8091` on the camera, then wait; the log
stream goes to loopback peers) or the serial console: lines starting with `[audio_out]` show the device calls and every error.

- **`audio.out_state=disabled_crash`:** the previous start crashed while opening the speaker, so audio out
  stays off to avoid a reboot loop. Over SSH: `rm /etc/config/akam/audio_out.trying`, then restart `akamd`
  (or reboot) to try again. Send the log lines to the project if it happens twice.
- **A `SET_SPEAKER(0)` line in the log:** the stock firmware never switches the speaker off, only the route
  (`SET_SOURCES 0`), so a refused `SET_SPEAKER(0)` is logged once and is harmless; the muted route is
  what silences the speaker.
- **`audio.out_state=error`:** a device call failed; the `[audio_out]` lines say which. Video and microphone
  carry on. If it failed at start, the old silence path is used; if it failed later, the speaker stays
  silent until `akamd` restarts.
- **Saved settings:** `audio.out_volume`, `audio.out_gain` and `audio.out_source` are saved like `enable`
  (only when the value changes), so the last tuning survives a restart. `audio.out_amp` is not saved.
- **Turn it off:** `akam audio off` silences it at once and the choice is saved in
  `/etc/config/akam/audio_out` (`enable=0`), so it stays off after a restart. `akam audio on` turns it back
  on; when `akamd` started with it off, the wizard says the speaker only starts after the camera is rebooted.
- **`audio out is not running`** (from `akam audio beep`): it was disabled or failed at boot; see
  `akam audio` (state) and the `[audio_out]` log lines.
- **Sound over the network:** `akam talk test`, `akam talk` and `akam say FILE` send sound to this speaker
  through the RTSP port ([two-way audio](two_way_audio.md)). A client that streams G.711 silence does not
  switch the amplifier on: the amp follows sound above about -56 dBFS.

## No sound on the stream, or the sound came back late

The microphone capture is supervised: after 5 read errors in a row the camera closes the device and opens it again
after 1, 2, 4, 8, 16, 32, then 60 seconds (it used to give up until the next reboot). The log shows
`[audio] capture down, retrying` and then `capture recovered`. Sound returns by itself; players that dropped the
audio track during the gap may need a reconnect.

The microphone is off by default (opt-in, like on the Rotatable 2K). To use it: `akam audio mic on`, then power
cycle the camera. A camera that already had `mic_enable` saved keeps its value. With the microphone off the capture device is never opened and the stream has **no audio track**
(video only), which every player accepts; a track that never carries data makes some players wait for it.
`akam audio` shows `Microphone: on` or `off`; `akam audio mic on` and a reboot switch it on. The setting is
`mic_enable` in `/etc/config/akam/audio_out`, saved like the speaker settings.

## The camera clock is wrong (1970 or the build date)

The camera has no battery clock: it starts in the past after every power cut. Nothing sets it unless you ask:
`akam ntp set ntp.example.net` (you choose the server: there is no default one; your router's address works, up to 3 servers) makes it ask those servers at start-up
and every 6 hours (UDP 123, outgoing only); `akam ntp status` shows the clock and `akam ntp off` removes the
setting. If `akam ntp status` still shows a year near 1970, the camera cannot reach the server (outgoing UDP 123 is blocked, or the name does not resolve): try your router's address or an IPv4 address. Without a clock the WS-Security time window of ONVIF logins is not checked (the replay cache still is) and
the RTCP sender reports carry a wrong date; the video itself is not affected. `sys.time_set` in `akam settings` (2K) or `GET sys.time_set` on the camera's own port 8091 is
`1` once the year is 2024 or later. The helper is `/usr/sbin/akam_ntp.sh`, it logs to `/tmp/akam_ntp.log`.

## Port 8091 does not answer, or refuses SET ("read-only mode")

The text port 8091 of the 1080p is **closed to the network**: it listens on the camera's own
loopback only (`nc 127.0.0.1 8091` over SSH still works). A monitoring tool that read it from the LAN needs
`akam control-port open` (it asks first; the video service restarts to apply it). Over the network it stays read-only: `SET`,
`SAVE` and `RESET` answer `ERR read-only mode, see akam_debug.sh`, by design, the port has no password. The assistant's
`debug` command is gone; the PC tuning tool can still use the on-camera `/usr/sbin/akam_debug.sh on [MINUTES]` (over SSH) once
the port is open. For everyday settings use `akam led`, `audio`, `picture`, `video` or the options screens: they go through
the signed API (port 8092) and need the API key of this PC.

## "this PC has no API key for this camera" / "the camera refused this PC's API key"

The settings of the 1080p go through its signed API. The assistant makes the key once, over SSH (an admin key named
`assistant`, the secret kept in the state folder, never printed): at the end of an install, at the first settings command of an
existing install (it asks, default No), or with `akam api-key`. If the camera forgot it (CONFIG partition wiped, key revoked) or
another PC took the name, `akam api-key replace` revokes the old key and makes a new one. Without a terminal the commands refuse and
name `akam api-key`; `--yes` answers the question. An update never touches keys. An older image has the API
but not the audio and white-balance rows: those show as n/a until `akam update`.

## The camera restarted itself, or the stream came back after a gap

Over SSH (`ssh root@<camera>`):

```sh
cat /tmp/akam_respawn        # count=<short runs in a row> total=<exits since boot> last_rc=<code> last_run=<s>
cat /tmp/akam_wrapper.log    # one line per exit of akamd (also in syslog: logread | grep akam_wrapper)
```

`total` is how many times `akamd` ended since the camera booted (the files are in RAM, they restart at 0 after a
reboot). `count` is the number of runs shorter than 10 minutes in a row: it sets the wait before the next start
(0, 2, 5, 10, then 30 seconds), and a run of 10 minutes or more resets it. A camera stuck in a loop therefore shows a
large `count` and the wrapper log gives the exit code of each run. Exit code 70 means the software watchdog stopped
`akamd` because the encoder produced no frame for 30 s or one of its threads stopped answering; the line it wrote
is on the serial console (`[swdog] ...`). Other codes are crashes or start-up failures (read the log above it).

Lines lost by the console tee (a console that cannot keep up): `akamd ctl GET log.dropped` on the camera, or
`GET log.dropped` on port 8091. It only counts lost log lines; a growing number is harmless for the video.

## The system log (`/var/log/messages`)

The camera keeps its syslog in RAM: up to 4 files of 200 KB (`/var/log/messages`, `messages.0` to `messages.2`),
read with `logread` or `cat`. The vendor kernel drivers are very chatty (a line for every LED write, bursts of
identical encoder errors while the Wi-Fi is bad), so the stock `klogd` filled these files in about five minutes.
The image therefore starts `akamd klog` (shown as `akam_klog` in `ps`) instead of `klogd -n`:

- the LED driver trace (`gpio_led_set value=...`) is dropped;
- a kernel message that repeats is written once, then counted: you get one line such as
  `kern.err kernel: message repeated 599 times since the last report: [1234]:[venc_encode_tasklet_process:...] ...`
  per message and per minute. Numbers are ignored when comparing, so `sh (101): drop_caches: 3` and
  `sh (102): drop_caches: 3` are the same message;
- everything else is forwarded unchanged with its original priority (`kern.err` stays `kern.err`).

If a signal kills it, it is restarted (up to 5 crashes in a row; a run longer than a minute resets the count and a plain `kill` is not counted); if it cannot start or keeps crashing, the stock `klogd -n` runs instead (`./akam`'s `akam_hwcheck.sh` warns about it). Check with
`ps | grep klog`. Kernel messages are also still on the serial console and in `dmesg`, unfiltered.

## The camera falls off the Wi-Fi and does not come back

`akam_net.sh` checks `wpa_supplicant`, `udhcpc` and the IPv4 address of `wlan0` every 30 seconds and restarts what is
missing, waiting longer between attempts (30 s up to 5 min). Its log: `cat /tmp/akam_net.log` (also in syslog). It
does nothing at all if `/etc/config/wpa_supplicant.conf` does not exist. `/usr/sbin/akam_net.sh status` says whether
it runs. If the router was off for a while the camera should be back within about five minutes after the router is
up; if not, send that log.

## The picture is late

Both cameras log, every 10 seconds, a line such as `stream0: frame age at send avg 5 ms max 20 ms` and the unsent backlog. The encoder never
queues old frames: a client that cannot keep up is skipped to the next key frame instead of falling further behind. How to read it:

- Where the log is: over SSH on the camera, the app log (`/tmp/akam2k_main.log` on a 2K, `logread` on a 1080p).
- **Frame age at send** small (a few ms to a few tens of ms): the camera is not the cause. The delay is the network, your player's buffer or
  your restreamer. Start the player with its low-latency options (for ffplay: `-fflags nobuffer -flags low_delay -framedrop`, TCP).
- `client ... frames behind` or `backlog standing too long` in the log: the Wi-Fi link cannot carry the bitrate. A short freeze to the next
  key frame is expected there; lower the bitrate or the frame rate (`akam video bitrate 1024 fps 10`), or move the camera or the access point.
- A delay that keeps growing is not expected: report it with the log.

Details and measurements: [video latency](porting/lsc-rotatable-2k/video-latency.md).

## Updating an installation older than 0.1.0

Cameras installed before 0.1.0 (by the scripts, the bash wizard or by hand) report no Akam version, and their program is still called
`akam2k_rtsp` (2K) or `ak_rtsp` (1080p) instead of `akamd`. `akam update` says "Installation older than 0.1.0 detected" and what it
implies. Nothing about the camera has to be redone: the update is the same, with one extra step on the 2K.

**Rotatable 2K (card-less).** The assistant has no record of the image on the camera, and `update` stopped with "this assistant has no
record of the image on the camera". Now it offers to **adopt** it: it reads `mtd3` back over SSH (read only, the whole partition,
twice, both reads must be identical), checks that it is a squashfs of the right size with the Akam boot script (`/akam/akam_flash_boot.sh`)
and a camera program, and shows its sha256 (and the matching file if one is in `~/akam-rot2k-flashed-images`, `dist/rot2k-appfs` or
`--image-dir`). The question is "Use this image as the one on the camera?" (default No; `--yes` answers yes). A yes only records the
image on this PC; the update then goes on with every usual gate (a fresh dump of `mtd3` must equal it byte for byte before any write,
the rehearsal, the typed confirmation) and keeps it as the rollback source. It refuses, and writes nothing, when the two reads differ,
when `mtd3` is the camera's original appfs (equal to your backup: do the first install instead), or when it is not an Akam image.
`--current-image FILE` still works and skips the reading. If there is no API key (made by the scripts, not by the assistant), the update
lists the checks it skips and asks to continue; give `--api-key-file FILE` to run them.

**1080p.** `akam update` detects it by the program name on the camera (one read-only `ls` over SSH: `/usr/bin/ak_rtsp` or `/usr/bin/camyn`
instead of `/usr/bin/akamd`) and says "Installation older than 0.1.0 detected" once, with what to do. The SSH update from an older image
works as before: build the image with the bash wizard (`./akam step image`) until the Go builder is validated, and run
`./akam update --image FILE`; the same checks apply. The old names, `kit_format` 1 kits and the `ak_rtsp` link stay supported.

**An API key made by the scripts.** Cameras set up before 0.1.0 have a key the assistant does not know ("No API key for this camera").
Bring it in with `akam --camera NAME api-key import FILE` (also `key-2k import FILE`; FILE holds one line, `KEYID:SECRET`, 8 and 64
lower-case hex digits). The assistant first checks it with one signed read-only call (`GET /info`); a key the camera refuses, or
cannot check (API closed), is not stored. A good key is kept like one the assistant made (`api_key` in the camera's state folder, 0600);
the secret is never printed or logged, and your file is left untouched. An existing key is replaced only after a yes (`--yes` answers it).
To see the key again: `akam --camera NAME api-key show` asks first (default No; `--yes` skips the question) and prints it on the screen
only, never in `akam.log`.

## Rotatable 2K

Symptoms of the 2K. Everything above that is not about the 1080p's single RTSP client, the text port 8091 or the bash wizard applies here too.

- **The camera has no SSH or no Wi-Fi after the flash.** `seed-2k` was not run before `appfs-flash`: the card-less camera has no Wi-Fi settings and
  no key. Insert the first-install card (it overrides the flash), boot, run `seed-2k`, then remove the card and power cycle.
- **`akam` says it has no API key, or the camera refused it** (any settings command). The 2K's key is made by `akam key-2k` (not `api-key`) after the first
  card-less boot; the key stays on this PC. Details of the key and its refusal: [the 1080p section above](#this-pc-has-no-api-key-for-this-camera--the-camera-refused-this-pcs-api-key) applies, with `key-2k` in place of `api-key`.
  By hand, over SSH: `sh /appfs/akam/akam_api_key.sh new --scope admin --name NAME` (card-less) or `/mnt/sdcard/akam/...` with the card in.
- **Port 8092 does not answer.** Nothing listens until a key exists; check with `ss -ltn` on the camera.
- **A 1080p command is refused ("not yet supported for this model").** `backup`, `restore`, `verify`, `image`, `flash`, `get-kit`, `config`, `key` and
  `control-port` are 1080p only; the 2K has `backup-2k`, `prepare-2k-sd`, `seed-2k`, `appfs-build`, `appfs-flash`, `update`. See the [install guide](install.md).
- **The settings did not change.** Some settings are queued (Wi-Fi, name) or need the app restarted (`killall akamd` over SSH, the supervisor restarts it in a few
  seconds; it gives up after 5 exits in 10 minutes). The assistant says which; it never restarts or power-cycles the camera.
- **No sound from the speaker.** It is off by default: `akam audio on`, then `akam audio beep`. If `audio.out_state` says `disabled_crash`, see the end of
  [using the 2K, section 7](porting/lsc-rotatable-2k/using-the-2k.md#7-speaker-two-way-audio-and-picture-settings).
- **A flash was interrupted, or the camera does not boot.** Do not power cycle in the middle of a flash. With the first-install or rescue card inserted the
  camera starts from the card as long as the appfs still mounts; a half-written `mtd3` needs a UART or a CH341A:
  [2K recovery](porting/lsc-rotatable-2k/README.md#recovery), [UART recovery](porting/lsc-rotatable-2k/uart-recovery.md).
- **A root telnet answers on port 23.** An Akam card without `akam/no_telnet` is in the camera: remove it or create that empty file on it.

## Still stuck

Run `akam status`, read the end of the log in `~/.local/state/akam/`, and open an issue on the
project's repository with the step name and the (redacted) log. Never attach your backup or keys. For
a camera that no longer boots, see [recovery](manual/flash-and-restore.md#5-restore).
