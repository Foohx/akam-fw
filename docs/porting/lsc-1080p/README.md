# LSC Indoor 1080p (`lsc-indoor-1080p-ak3918`)

Entry page of this camera. The 2K has the same page with the same sections: [LSC Rotatable 2K](../lsc-rotatable-2k/README.md).
Source of the model definition: [`firmware/lsc-indoor-1080p-ak3918`](../../../firmware/lsc-indoor-1080p-ak3918) and
[`platforms/anyka-ak3918`](../../../platforms/anyka-ak3918).

Status: **validated on 2 units** (article `3215672.3`, label `SI D26228`). The revision `3215672.1` is [community-tested](#revision-32156721-community-tested). The revision `3215672.2` is untested.

Photos: to come, see [docs/images/cameras/lsc-indoor-1080p-ak3918](../../images/cameras/lsc-indoor-1080p-ak3918/README.md).

## Hardware

| Item | Value |
|---|---|
| SoC, sensor | Anyka AK3918AV130, GalaxyCore GC20C3 (2 MP) |
| Board | `IPC280KG2-GNA-MAIN-V1.0` (circular PCB) |
| Flash | 8 MiB SPI NOR, 8 partitions ([flash map](../../how-it-works.md#flash-map)) |
| Motor, speaker | no motor; microphone and speaker; front status LED, IR LEDs and IR-cut filter |
| Features compiled in | system, light, API, ONVIF; PTZ, button, scene, patrol and tracking are off (`firmware/lsc-indoor-1080p-ak3918/model.mk`) |

## Revision 3215672.1 (community-tested)

Tested by the contributor thnow (pull request #4), not reproduced by the maintainer. Reported: install, SSH update, cold
boot, Wi-Fi, SSH key, RTSP with authentication and Frigate, NTP, offline operation, day/night manual and automatic
overnight, IR.

| Item | Value |
|---|---|
| Kernel | `4.4.302-cip94` |
| Sensor | GalaxyCore GC20C3 |
| SoC | reported as AK3918AV130 by the reporter |
| APP partition | 5 MiB |
| Stock APP sha256 | `598151647ab7c4ba7e3df9495d092251a1929c1c61d7b87fd1fabd2e533fe1d2` |

Difference from the validated `3215672.3`: the IR LEDs are registered with the Linux LED class
(`/sys/class/leds/irled`), which Akam now uses when it exists, and the stock `sbin/service.sh` can be group-writable
(the image build now removes that permission before its checks). Registry record: `reported` in
`tools/release/models/lsc-indoor-1080p-ak3918.txt`.

## Stock firmware findings

- Stock application `anyka_ipc` (cloud app), telnet and FTP started by the stock scripts, Linux 4.4.302-cip94, squashfs xz
  with 128 KiB blocks, BusyBox 1.30.1: fingerprints in [compatible cameras](../../compatible-cameras.md) and in
  `tools/release/models/lsc-indoor-1080p-ak3918.txt`.
- Boot chain and what the stock scripts do: [how it works](../../how-it-works.md), [what runs on the camera](on-camera.md).
- How to get your own stock dump: [back up by microSD](../../manual/backup-sd.md) or [by UART](../../manual/backup-uart.md),
  and [stock capture](../../manual/stock-capture.md).
- Findings on other models stay in the per-camera docs; no vendor file is stored in this repository.

## What runs on the camera

One application, `akamd`, started by the stock watchdog in place of `anyka_ipc`: video, audio, RTSP, ONVIF, MQTT, control
ports, signed API, day/night and LEDs. Key-only SSH. Stock boot chain, U-Boot, kernel and drivers kept.
Full table: [on the camera](on-camera.md). Settings and API: [control API](control-api.md), [features](../../features.md).

## Install

1. Read [compatible cameras](../../compatible-cameras.md) and the risks in the [README](../../../README.md#safety-and-recovery).
2. Run `akam` ([install guide](../../install.md)): backup of all 8 partitions, image built from your backup plus the verified kit (SHA256SUMS), flash
   by SSH or by the maintenance shell, verification. [What each step does](../../wizard_guide.md#what-the-wizard-does), [assistant](../../assistant.md).
3. Manual route: [back up](../../manual/backup-sd.md), [build the image](../../manual/build.md),
   [flash and restore](../../manual/flash-and-restore.md).

## Update

`akam update` flashes a new image over SSH with no card, read-back verified ([using Akam](../../using_akam.md)).

## Recovery

- `akam restore` writes your stock APP backup back. It was **never rehearsed on hardware**: no guarantee
  ([testing status](../../testing-status.md)).
- Manual restore and the SPI programmer path: [flash and restore](../../manual/flash-and-restore.md).
- Problems: [troubleshooting](../../troubleshooting.md).

## Known limits

- One RTSP client at a time (a second gets 503): put go2rtc or MediaMTX in front.
- One stream only (`/stream1` is the same picture as `/stream0`, on purpose), no snapshots, no recording to microSD.
- Motion detection with an angle (`motion.enabled`, off by default like the 2K, enabled when the image is prepared or through the API; verified on a camera 2026-12-09; position, heading, 8 directions): [motion.md](motion.md) says how it works, its CPU cost and what is still to check.
- Flip, mirror and ceiling mount (`image.flip`, `image.mirror`, `image.ceiling`) are new: flip and mirror were checked live on a 1080p on 2026-11-24 (ceiling, day/night switch, restart and Home Assistant not yet): [how they work](../../../specs/video-and-streaming.md#57-flip-and-mirror-reverse-engineering-of-2026-11-23-not-yet-hardware-validated-on-the-1080p), checks O1080-1 to O1080-11 of the [hardware checklist](../../hardware-test-checklists.md#1080p-picture-orientation-flip-mirror-ceiling-mount).
- MQTT and the signed API are host-tested only; the encoder watchdog and the Wi-Fi supervisor were never triggered on hardware.
- Details per feature: [features](../../features.md), [testing status](../../testing-status.md).
