# Using Akam day to day

> Both cameras. `akam` is the Go program (rename the download, see [assistant](assistant.md)); the commands below work on the
> 1080p and, unless a row says otherwise, on the 2K too (through its signed API, with the API key made by `akam key-2k`).
> What differs on a 2K (ports, pan/tilt, tracking, the settings file) is in the box below and in
> [using the 2K](porting/lsc-rotatable-2k/using-the-2k.md).

This page is for when Akam already runs on your camera: every setting and command, the ports that are open,
how to watch the stream, how to update, and the security notes. Not installed yet? Start with the
[install guide](install.md) and the [compatible cameras](compatible-cameras.md) page.

| | 1080p | 2K |
|---|---|---|
| Streams | `/stream0` (one client at a time; `/stream1` is the same picture) | `/stream0` 2304x1296 and `/stream1` 640x360, several clients |
| Text port 8091 | on the camera itself; `control-port open` opens it to the LAN | none |
| ONVIF port | 80 | 8000 (with pan/tilt) |
| Pan/tilt, presets, patrol, tracking, button, person detection | no | yes: [using the 2K](porting/lsc-rotatable-2k/using-the-2k.md) |
| Not on a 2K | | `backup`, `restore`, `verify`, `image`, `flash`, `get-kit`, `config`, `key`, `control-port` (see [assistant](assistant.md#camera-type)) |
| Update | `akam update` over SSH | `akam update` (card-less flow, rehearsal, typed confirmation) |

## What Akam offers

The complete list of features, ports, defaults and test status is on the [features](features.md) page. In short: RTSP
video (and, opt-in, the microphone) on port 554 (one client at a time), two-way audio, day/night and LED settings, a text port
on 8091 (1080p, closed to the network unless you opt in), optional ONVIF-compatible services (not certified), optional MQTT with Home Assistant
discovery, opt-in NTP, SSH with a key only. For several viewers, put
[go2rtc](https://github.com/AlexxIT/go2rtc) or MediaMTX in front of the camera.

## Open ports

| Port | Service | When |
|---|---|---|
| 22/tcp | SSH (Dropbear, public key only) | always |
| 554/tcp | RTSP video, audio and the talk backchannel | always |
| 8091/tcp | text metrics and control (1080p only) | only after `akam control-port open`; otherwise the camera itself only (127.0.0.1) |
| 8092/tcp | signed HTTP API (the assistant uses it) | only while an API key exists |
| 80/tcp (or the port you chose) | ONVIF device, media and imaging services | only after `akam onvif enable` |
| 3702/udp | ONVIF WS-Discovery (multicast) | only after `akam onvif enable` |

Telnet (23, 24) and FTP (21) are closed. UDP 123 is used outgoing only, and only if you set an NTP server.
Never expose any of these to the Internet.

## Several cameras

Each camera has its own name, progress, log and folders. Switch with `akam --camera NAME`, or press
`c` in the menu (list, "New camera", "Register an existing Akam camera"). `akam cameras` lists them,
`akam rename-camera NEW` renames the current one. A camera that already runs Akam (flashed by
hand, or by an earlier version) is recorded without redoing anything:

```bash
akam --camera kitchen --ip 192.0.2.50 [--backup-dir DIR] register
```

## Configs: global, local, copy

> Go assistant only (the bash wizard has no configs; its commands are unchanged). Host-tested only: not run on a real camera.

A **config** is a copy of the settings of a camera, kept on **this computer**, that you can use again on another camera. It holds:

- the **settings** of the Options screen that the camera keeps across a reboot: video (bitrate, frame rate, key frame interval), picture, LED and IR, audio, ONVIF on or off and its port, time sync (NTP), MQTT (broker, port, user, topic and options), the video password on or off and its user name;
- the **SSH key choice**: shared (`~/.ssh/akam`), a key of its own for the camera (`~/.ssh/akam-<name>`), or a custom key file;
- optionally, in a separate private file: the **video password**, the **MQTT password**, and the **Wi-Fi** name and password (to prepare the card of a new camera without typing them again).

It never holds the camera's host name (that is the camera's identity) nor `night.mode` and the white balance (the 1080p keeps both across a reboot, but a config does not carry them), and nothing is ever synchronised: a config is applied only when you ask, and a camera keeps its own settings.

| Config | Where it is | What it is for |
|---|---|---|
| **Global** | `profiles/global.conf` (+ `global.secrets`) in the state folder | the default template: offered when you set up a new camera, and applied on request |
| **Local** | `camera.conf` (+ `camera.secrets`) in the camera's own state folder | what was last read from, or applied to, that camera. Nothing is applied from the global config unless you ask, so the camera simply keeps these |
| **Copy** | nothing new | take the settings of another camera, live if it answers, else its local config |

`akam status` and the camera chooser say where the settings of a camera came from (`local (from global)`, `local (from camera kitchen)`, `local`), and the Options screen shows it in its title (`settings: local (from global)`).

### Wi-Fi and passwords: kept for you, shown only when you ask

The assistant keeps, **for each camera, the passwords you choose**, so you can read them again: the video (RTSP and ONVIF) password with its user name, the MQTT password with its broker and user, and the Wi-Fi name and password you typed to prepare a card. They are recorded when you set them (`rtsp-auth set`, `mqtt set`, `config apply`, the card steps) and kept in `camera.secrets` of that camera's state folder. Passwords you type when you save a global config (a question, default No, with the warning "They are stored on this computer in a private file; anyone with access to your account can read it") go in `global.secrets`.

These files are mode 600 (restricted to your account on Windows), in clear text, and never the settings file, the state file, the log or a command line. No normal output prints them: `config show` says `set` or `not set`. To read them, ask explicitly:

```bash
./akam config show --reveal              # this camera (or --camera NAME)
./akam config show --reveal --all        # every camera registered on this computer
./akam config show --reveal --global     # the global config's Wi-Fi and passwords
./akam config show --reveal --yes        # no question (for a script; without it, no terminal means nothing is shown)
```

It warns that the secrets go **on the screen only**, asks "Show them? [y/N]" (default No), then prints for each camera: name, model, address, Wi-Fi name and password, video user and password, MQTT broker, user and password, the API key of this PC for a 2K (its id and secret), and the SSH key choice (never the private key). What is shown is never written to the akam log. In the terminal menu: Configs > "Show the passwords and Wi-Fi kept on this computer". A password that was not set through the assistant (or on another computer) is shown as `(not kept)`. Setting a new password on a camera replaces the kept one, switching the video password or MQTT off removes it, and a kept password belongs to its user (or broker and user): when you save a config with another user or broker the old one is not reused. The same works for the 2K (its stream password and MQTT login chosen with the options or at install, and the Wi-Fi of its first-install card are kept too), including from the Configs row of the menu.

Delete them at any time:

```bash
akam config forget-secrets --global        # the global config's passwords and Wi-Fi
akam --camera kitchen config forget-secrets  # one camera's
```

The Wi-Fi is only ever used to prepare the card of a new camera. It is never applied to a running camera (there is no command for that).

### What to do

```bash
akam config save-global                 # read this camera now into the global config (asks before replacing one)
akam config save-global --from kitchen    # ... or from another camera (live if it answers, else its saved config)
akam config show --global               # what the global config holds (passwords: set / not set; --reveal shows them)
akam config apply --global              # compare with this camera, show the differences, ask, then apply
akam config apply --from kitchen          # copy the settings of camera kitchen to the current camera
akam config apply --global --only video,picture
akam config save-local                  # record this camera's settings as its local config
akam config show                        # this camera's local config
```

`config apply` reads the camera, shows only what would change (passwords masked), asks one yes/no (default No), then sends the changes the way the Options screens do and tells for each one whether it was applied, failed, or needs a video restart (asked separately, default No). Details:

- A password cannot be read back from a camera, so it is sent only together with the setting that needs it (turning the video password on, changing its user, a new MQTT broker); `--include-secrets` sends the saved ones again. A password that the config does not hold is asked.
- Taking the video password off, and changing the SSH key, each ask their own question (default No). The key change is the same flow as `akam key use ...`: the new key is added, proven with a second login, and only then remembered.
- `--only` takes `video,picture,led,audio,onvif,ntp,mqtt,auth,key`.
- A failed item does not stop the others; the exit status is 1 if any failed. What the camera could not be read for (an older image, a helper that did not answer) is listed and left out of the comparison, never treated as "off"; when the camera's API does not answer, nothing is compared, saved or recorded (and a source camera is then replaced by its last saved config, with a warning).
- The result is recorded as the camera's local config **before** the video restart question (the port is down for a moment after a restart), and a read that got nothing never overwrites the record.
- Copying from another camera reads it over SSH with its own key and its remembered host key; a changed host key, a host name that is not the one this computer knows, or an unknown host key stop the live read (it says why and uses the last saved config).

In the full-screen assistant, **Configs** on the home screen (key `9`) does all of this from a menu, and **Edit the global config** is a form like the Options screen that needs no camera.

### A new camera

When you set up a new camera and you have saved configs, the assistant asks once, before the card step: **Use a config for this camera?** (the global config, a copy from another camera, or keep the camera's defaults). The Wi-Fi and the SSH key of that config are then offered for the card (each one a yes/no, default No), and its settings are applied after the verify step, with the differences shown and a yes/no like any apply. A `no` leaves it pending: `akam config apply --global` later.

## Command reference

`akam help` is the full text. Run `akam` with no command for the menu.

| Command | What it does |
|---|---|
| `doctor`, `get-kit`, `build` | check this PC, download and verify the prebuilt kit, or build from source |
| `prepare-backup-sd`, `find-camera`, `backup`, `image`, `prepare-flash-sd`, `flash`, `verify` | the installation steps, in order |
| `update`, `restore` | flash a newer image over SSH, or put your original APP back. Go assistant: `update [--version X.Y.Z \| --kit FILE \| --image FILE \| --stock]` ([choose your firmware](wizard_guide.md#choosing-your-firmware-go-assistant-only)) |
| `releases` | Go assistant: the Akam versions published on GitHub, newest first (`--include-prereleases`) |
| `wipe-sd` | erase a card that holds your Wi-Fi password |
| `status`, `step NAME` | show every step; run one step again |
| `cameras`, `rename-camera NEW`, `register` | work with several cameras |
| `hostname [NAME]` | the camera's network name |
| `rtsp-auth [set\|disable\|status]` | the Digest password on the stream (also needed by ONVIF and talk) |
| `led [show \| status on\|off\|auto] [ir auto\|off]` | front LED and infrared LEDs |
| `audio [show \| volume N \| beep \| on \| off \| talk on\|off \| mic on\|off]` | speaker and microphone |
| `picture [show \| brightness\|contrast\|saturation\|sharpness\|denoise\|nr2\|wdr N \| wb \| night \| flip\|mirror\|ceiling on\|off \| reset]` | the image |
| `video [show \| bitrate N \| fps N \| gop N]` | encoder settings |
| `onvif [enable [PORT] \| disable \| status]` | ONVIF, off by default |
| `mqtt [set \| test \| status \| disable \| forget]` | publish the camera to an MQTT broker and Home Assistant, off by default ([MQTT](mqtt.md)) |
| `ntp [status \| set SERVER... \| off]` | time synchronisation, off by default |
| `control-port [status \| open \| close]` | the text port 8091 is closed to the network; `open` (asks first, default No) opens it for monitoring tools, `close` shuts it again. Applies when the video service restarts |
| `api-key [status \| replace]` | the API key of this PC for the camera (made over SSH, once; the assistant asks at the end of an install and at the first settings command). `debug` was removed: nothing on the network writes through 8091 any more |
| `key [show \| use-shared \| use-new \| use FILE.pub]` | which SSH key opens this camera, and change it over SSH: the shared key `~/.ssh/akam`, a key for this camera only `~/.ssh/akam-<name>`, or any ed25519 key. Assistant only; adds the new key, checks it with a second login, saves it for this camera, then asks (default No) whether to remove the old one ([details](manual/ssh-and-lockdown.md#change-the-key-over-ssh)) |
| `config [show \| save-global \| save-local \| apply \| edit-global \| forget-secrets]` | the settings of a camera saved on this computer: a global template, a local config per camera, copy from another camera; chosen passwords and Wi-Fi are kept per camera and shown only by `config show --reveal`. Assistant only; see [Configs](#configs-global-local-copy) |
| `changes [--setting S] [--source S] [--since D] [--format text\|json\|csv]` | the change log of a camera: who changed which setting and when (assistant, install, SD card, or outside: Home Assistant, the API, the button). Read-only; passwords only ever show as "changed" ([the screens](assistant.md#the-screens-of-the-menu)) |
| `assistant-settings [show \| set KEY VALUE \| reset KEY]` | the assistant's own settings: `poll` (look for the cameras when the home screen opens), `poll_timeout_ms`, `poll_parallel`, `colors`, `update_check` (daily look for a newer firmware: `ask`, `on`, `off`). Nothing is sent online unless `update_check` is `on` |
| `talk [SECONDS \| test]`, `say FILE` | speak or play a sound through the camera speaker |

## Update, change the name, add a video password

All of this works over the network, with no card, on a camera set up by the assistant (or registered). Settings go through the camera's signed API; an update and key changes use SSH:

| I want to... | Command |
|---|---|
| flash a newer image | `akam update` (`--image FILE` for a specific one). Go assistant: it asks "Which firmware?" (the latest release by default, an older one, a kit or an image you have, or the stock firmware), or `akam update --version X.Y.Z`, `akam releases` to list ([details](wizard_guide.md#choosing-your-firmware-go-assistant-only)) |
| change the camera's network name (what your router lists) | `akam hostname [NAME]` (default: the camera's name), applied at the next power cycle |
| ask for a user and password on the stream (off by default) | `akam rtsp-auth set` (also `status`, `disable`) |
| turn the front LED off or make it a status light, or keep the infrared LEDs dark at night | `akam led` shows both; `akam led status on\|off\|auto`, `akam led ir auto\|off` |
| talk through the camera speaker from this computer, or play a sound file on it | `akam talk` (microphone, Ctrl-C stops), `akam talk test`, `akam say FILE`; needs the video password ([two-way audio](two_way_audio.md)) |
| check or change the speaker volume, play a beep, switch the speaker, talk or the microphone on or off | `akam audio` shows the settings; `akam audio volume 0-100`, `beep`, `on`, `off`, `talk on\|off`, `mic on\|off` (saved on the camera; `mic off` removes the audio track from the stream and needs a reboot) |
| publish the camera to Home Assistant or another MQTT broker, and take a few commands from it (off by default; the camera connects out, no new port) | `akam mqtt set` (asks the broker, the password is not shown), then `mqtt test`; also `status`, `disable`, `forget` ([MQTT and Home Assistant](mqtt.md)) |
| give the camera the right time (it has no clock of its own); off by default, no traffic unless you ask | `akam ntp set ntp.example.net` (you name 1 to 3 servers, there is no default one; also `status`, `off`) |
| turn the picture upside down, swap left and right, or mount the camera on the ceiling (flip and mirror were checked on both cameras; ceiling mount not yet) | `akam picture flip on\|off`, `mirror on\|off`, `ceiling on\|off` (live, saved on the camera) |
| change brightness, contrast, saturation, sharpness, white balance or day/night mode | `akam picture` shows them; `akam picture brightness N` (also `contrast`, `saturation`, `sharpness`, N from -50 to 50; sharpness is -15 by default, 0 is the stock sharpening), `wb conf\|manual` (on the 2K only `conf`: a fixed white balance is refused there), `night auto\|day\|night`, `reset` (the four numbers, `wb` and `night` are saved on the camera and applied at every start; reset sets sharpness back to -15 and denoise to 2; on the 2K brightness, contrast and sharpness (0 to 100, 50 = the camera's own) and the mains frequency are saved on the camera too, written only when you change them; `nr2 N` (0 to 4, spatial noise reduction for a grainy backlit scene, 0 = the camera's own) and `wdr N` (0 to 100, backlight strength, 90 = the camera's own, lower = more contrast against a bright window; on the 1080p below 90 it also flattens the day gamma toe that lifts the dark part of the picture, 0 = flat, not validated on a camera), applied live and saved on both cameras; `denoise N`, N from 0 to 4, is the 1080p 3D noise-reduction level, 2 by default, 0 is the stock tables) |
| lower the bitrate or frame rate, or change the key frame interval of the video | `akam video` shows them; `akam video bitrate N` (500 to 3000 kbit/s, default 1536), `fps 10\|15\|20\|25` (default 15; higher rates make dim light darker and grainier and start night mode earlier, see [troubleshooting](troubleshooting.md)), `gop N` (key frame every N seconds, 1 to 4, default 2). Saved on the camera and applied when the video service restarts (it offers to restart it for you; the stream stops for a few seconds). Resolution is not available (flip and mirror: `picture`) |
| make the camera visible to ONVIF apps (NVRs, ONVIF Device Manager); off by default | `akam onvif enable [PORT]` (asks first; needs the video password), `akam onvif status`, `akam onvif disable` ([ONVIF](onvif.md)) |
| go back to the original firmware | `akam restore` (from your backup; no guarantee, see [risks](../README.md#safety-and-recovery)). Go assistant: also `akam update --stock`, or "Stock firmware (from your backup)" in the firmware list; the same gates, never tested on a real camera |

The LED settings are saved on the camera. `status auto` makes the LED blink while the camera starts or
has no Wi-Fi, blink slowly while someone watches the video, and stay solid otherwise; the default `on`
leaves the LED as it always was. `ir off` still switches the image to night mode but never lights the
infrared LEDs .

`update` and `restore` write the camera's flash and ask the same red yes/no. The video password is a
Digest login (works with VLC, ffmpeg, go2rtc and Frigate); it does not encrypt the video. `akam
rtsp-auth set` stores the password on the camera twice: as a hash for the Digest login, and in clear text in
a file only root can read (`/etc/config/akam/credentials`), because the ONVIF login (see [ONVIF](onvif.md)) cannot work
from a hash. `akam rtsp-auth status` says `ONVIF-ready` when that copy is there; `disable` removes both. Put it in the address: `rtsp://<user>:<password>@<camera-ip>:554/`, with
special characters URL-encoded ([401 errors](troubleshooting.md#401-unauthorized-or-a-password-prompt-on-the-stream)).

## Watching the stream

```bash
ffplay -rtsp_transport tcp rtsp://<camera-ip>:554/
```

Any path works. The camera serves **one RTSP client at a time** (port 554; port 8091 is separate and takes up to 4, see below): to serve several viewers or to record and
watch together, put [go2rtc](https://github.com/AlexxIT/go2rtc) or
[MediaMTX](https://github.com/bluenviron/mediamtx) in front of it. In VLC, if hardware decoding fails,
use `vlc --rtsp-tcp --avcodec-hw=none rtsp://<camera-ip>:554/`; a VLC window on a hidden Wayland
workspace pauses the stream ([why and what to do](troubleshooting.md#vlc-goes-black-or-stops-when-its-window-is-on-another-workspace)).

**Two-way audio:** the RTSP port also accepts the standard ONVIF audio backchannel, so go2rtc, Frigate
and Home Assistant's WebRTC card can talk through the camera speaker, as can `akam talk`. It is offered
only when the video password is on. See [two-way audio](two_way_audio.md) (including configuration
examples and the one-client limit).

**Web GUI and on-screen display:** `http://<camera-ip>:8080/` serves a small settings page (LED and night, picture, video, OSD, audio, motion, plus live state). It starts only
when `/etc/config/akam/webui_pass` exists (0600, one line, set over SSH), logs in as `admin` with that password, and is plain HTTP like the signed API: LAN/VPN only. The OSD
settings (`osd.enabled`, `osd.text`, `osd.text_position`, `osd.tz`) burn a date/time and optional custom text into the stream in hardware; they are also in Home Assistant over
MQTT ([details](porting/lsc-1080p/control-api.md), [MQTT](mqtt.md)).

Port 8091 (`LIST`, `GET`: exposure, day/night, image, LEDs, state, system and stream metrics) is a plain text
protocol with no password, so it is **closed to the network by default**: it listens on the camera's own loopback only
(the SSH helper scripts use it there). `akam control-port open` opens it to your LAN for monitoring tools; it then accepts
up to **4 clients at once**, one of them reserved for the camera itself (a LAN peer can use 3 and is dropped after 2
minutes of silence) and is **read-only from the network**: anyone on your LAN can read the state, nobody can change it.
Your settings (`akam led`, `audio`, `picture`, `video`, the options screens) go through the signed API on port 8092 and are
saved on the camera ([details](../specs/control-port.md)).

## Security notes

- **Never expose ports 554, 8091, 8092 or 22 to the Internet:** no port forwarding, UPnP or DMZ. Use a VPN into
  your LAN ([network hardening](#network-hardening)).
- The stream is open unless you set a password, and anyone on your network can occupy its single RTSP client
  slot (a second client gets `503 Service Unavailable` at once; several viewers: restream with go2rtc, see
  [troubleshooting](troubleshooting.md#only-one-viewer-works-at-a-time)): keep untrusted devices (guest
  Wi-Fi, IoT) off the camera's network.
- Port 8091 is closed to the network unless you opted in (`akam control-port open`); even then it is read-only. Its log
  stream (`LOG` lines: client addresses, auth failures) is sent only to the camera itself or while the on-camera
  debug mode (`akam_debug.sh`, for the PC tuning tool) is on, and the Wi-Fi name and MAC address read as `hidden` for other
  machines (the IP address stays readable).
- The API key of the assistant (`api_key` in its state folder for the camera, 0600) is an admin key: keep it private. It
  opens port 8092 on the camera; revoke it on the camera with `/usr/bin/akamd --api-key revoke assistant --force`.
- A card with a file named `AKAM_MAINTENANCE` is root access to the camera
  ([details](manual/ssh-and-lockdown.md#7-maintenance-flag)). Never publish your backup, images or keys.
- **Firmware updates from a card are not signed.** With the `AKAM_MAINTENANCE` flag on the card, the stock
  `tf_update.sh` flashes any `*.bin` it finds, with no signature or hash check; without the flag it never runs
  (checked by `tests/lockdown_test.sh`). There is no network update. Treat the flag as physical access.
- **Saved configs and kept passwords:** the video password, the MQTT password and the Wi-Fi you choose are kept per camera in `camera.secrets` (and, if you say yes when saving the global config, in `global.secrets`) in the state folder: a private file in clear text, so anyone with access to your account can read it. They are shown only by `./akam config show --reveal`, never in the log. `./akam config forget-secrets` deletes them.
- **A backup holds secrets:** the CONFIG partition has your Wi-Fi password and the ONVIF password in clear text.
  The wizard creates the backup folder private to your user (0700, files 0600): keep copies private too and
  never upload them ([details](manual/backup-uart.md#never-publish-the-dump)).

## Network hardening

- **No port forwarding** from your router to the camera, for any port. Reach it remotely, if you must, through a VPN
  into your LAN.
- **DHCP reservation** so that the camera keeps its address for your recorder and your SSH configuration.
- **IoT VLAN or isolated Wi-Fi network** if your equipment supports it: let your recorder or viewer reach 554, your
  admin PC reach 22 and 8092, and nothing else.
- **Block outbound traffic** from the camera at the router. It needs only DHCP, and NTP (UDP 123 to your server) if you
  enabled it. It has no cloud code and should not talk to any cloud.
- Keep the private key `~/.ssh/akam` private, use a passphrase, and consider one key per camera.

## Licences

Akam is MIT ([LICENSE](../LICENSE), [THIRD_PARTY_NOTICES.md](../THIRD_PARTY_NOTICES.md)). The image carries the
Dropbear licence text. Your built images contain your camera's stock files, so they are **not distributable**: never
publish them, your backups or any key. See [legal](legal.md).
