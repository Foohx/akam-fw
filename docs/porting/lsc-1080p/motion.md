# Motion detection on the 1080p (`platforms/anyka-ak3918`)

Where the motion is (an angle from the centre of the picture), where it goes (a heading and 8 directions), in the picture you see. The same shared logic as the
Rotatable 2K ([`src/features/motion/motion_grid.c`](../../../src/features/motion/motion_grid.c), see [the 2K description](../lsc-rotatable-2k/tracking.md#motion-detection-and-the-motion-aware-search)),
fed by a small luma plane. **Off by default (`motion.enabled` 0, like the 2K; enabled when the image is prepared or through the API). Checked on a camera on 2026-12-09:
the TD plane is live in `dqbuf` mode at 5 fps, no false motion over 10 minutes or across flip / mirror, correct positions and angles for a person walking, CPU unchanged. The remaining
checks are in [the checklist](../../hardware-test-checklists.md#1080p-motion-detection-off-by-default-verified-on-a-camera-2026-12-09-remaining-checks-open); turn it on or off with `motion.enabled` (saved only when you change it).**

## Where the picture comes from

The 1080p program drives the kernel directly (no vendor library, so no `ak_vpss_md_get_stat` and no vendor motion statistics; the platform has no ioctl for them). What it already has is the
third video channel `video-0-2` ("TD"): `vi.c` sets it up like the stock program (320 x 180 NV12, 2 buffers, cropped from the full sensor like the encoder), maps its buffers and starts it,
and nothing reads it. The sub channel snapshot (`vi_grab_sub_frame`) shows how that driver behaves: its `DQBUF` always answers EAGAIN, so the snapshot reads the buffer in place.
The first version of the motion code did the same on the TD channel (buffer 0, never dequeued, never requeued).

**Observed on the 1080p, 2026-11-27 (first run on hardware):** with a person moving in front of the camera for a minute, `motion.active` went to 1 only twice. The plane was almost never refreshed: either the
driver stops writing a buffer nobody dequeues and requeues (the V4L2 contract: a queued buffer is written once, then handed to the application), or the mapping is CPU-cached and stale. `/proc/PID/mem` cannot read the
device mapping (EIO), so the diagnosis has to come from inside `akamd`: hence the counters below.

## The plane source (`td_src.c`, wired in `vi.c`)

`vi_td_luma()` returns the Y plane (the first 320 x 180 bytes of the buffer) through `td_src.c`, which has two modes, decided at run time:

| `motion.src_mode` | What it does |
|---|---|
| `dqbuf` | The proper way. Each detection step polls the TD fd with a zero timeout (so a driver that ignores `O_NONBLOCK` cannot block the thread), `DQBUF`s the newest finished buffer (older ones are requeued at once), reads it in place, and `QBUF`s it back (QUERYBUF offset, exact NV12 length, like the first QBUF and the main / sub code) at the next step, so the driver always has a buffer to write into. No frame ready: no plane this step (the stall rule restarts the reference after 2 s). |
| `peek` | The fallback: the first 25 steps (about 5 s) all failed to dequeue (nothing ready, or a hard error). Then the buffers are read in place, BOTH of them: each step takes a sampled hash (about 1000 bytes) of each buffer and returns the one that changed last (buffer 0 while nothing changed, the one not read last when both changed). |
| `none` | Not decided yet (motion never enabled, or fewer than 25 steps so far). |

The choice is logged once (`[motion] TD source: dqbuf` or `peek (...)`, RAM log); nothing else is logged. TD is its own fd: the main / sub encode and the tunnel are untouched. The CPU cost is unchanged (a poll, at most one DQBUF / QBUF pair and about 2000 sampled bytes per step).

The channel follows the sensor flip / mirror (`image_orient.c` turns the sensor readout), so the plane is the picture the user sees: angles and directions need no conversion.

## What was added

| Part | File |
|---|---|
| detection state, thread (5 fps, 64 KiB stack, sleeps 500 ms while turned off), saved settings, notify | `platforms/anyka-ak3918/motion.c`, `motion.h` |
| the hardware seam `ak1080_motion_hw_t`: the plane, and a signature of what changes the whole picture (orientation bits, night flag; a change masks the detection for 3 s with a fresh reference) | `motion.h`; the camera side `motion_hw.c`, `vi_td_luma()` in `vi.c`; the host tests give their own fake |
| registry rows: `motion.enabled` (0), `motion.sensitivity` (1-10, 5), read-only `motion.active`, `motion.dir`, `motion.angle`, `motion.dist`, `motion.heading`, `motion.x`, `motion.y`, `motion.source`, and the diagnostics `motion.src_mode`, `motion.frames`, `motion.frames_changed`, `motion.fps` | `firmware/lsc-indoor-1080p-ak3918/settings.c` ([table](control-api.md)) |
| the `motion` event on `/events` (`active`, `dir`, `heading`, `angle`, `dist`, `x`, `y`) | `api_bind.c` |
| Home Assistant (MQTT discovery only): `Motion`, `Motion direction`, `Motion heading`, `Motion angle`, `Motion distance`; present only when the camera answers the keys, `unknown` while nothing moves | `src/net/mqtt/mqtt_ha.c` |
| the assistant: options `motion.enabled` / `motion.sensitivity` (Motion group) | `tools/assistant/internal/camopt/camopt.go` |

Settings are saved in `/etc/config/akam/motion` (`enabled=`, `sensitivity=`) **only when the user changes a value** (nothing is written periodically; the state is in RAM, like the 2K). There is no
install-time question for the 1080p: the image is flashed as a whole and options go through the API afterwards.

## CPU budget (an estimate, to be measured)

One detection frame reads every second pixel of the 320 x 180 plane: 14 400 byte reads and adds, plus 384 cell compares and a few hundred integer operations for the centroid, angle and heading; no floating
point, no allocation. At 5 frames per second that is about 72 thousand reads a second. On the ARM926 at 400 MHz that is well under 0.1 % of the CPU if the buffer is cached; if the buffer is mapped
uncached it is at most about 1 %, on a thread that is not on the video path (the encoder is hardware). While `motion.enabled` is 0 the thread wakes twice a second and reads nothing. Check MOT1080-3 measures it
with `sys.cpu_pct`.

## Reading the counters

Enable the detection (`motion.enabled` 1), move in front of the camera, read the rows twice a few seconds apart (they are zeroed each time the detection is enabled):

| Reading | Meaning |
|---|---|
| `src_mode` `dqbuf`, `fps` about 5, `frames_changed` grows about as fast as `frames` | The driver delivers live frames: the problem is solved, detection should follow the movement. |
| `src_mode` `dqbuf`, `fps` 0 / `frames` stuck | DQBUF answered once but frames stopped (the driver stops writing after the buffers are returned, or the TD channel runs at a lower rate): look at the TD channel setup. |
| `src_mode` `peek`, `frames_changed` grows with a moving scene (also in a still room, from sensor noise) | The buffers ARE refreshed without DQBUF; the earlier miss was the choice of buffer 0 (the live one was the other) or a stale cache the new buffer choice avoids. |
| `src_mode` `peek`, `frames` grows at 5 / s but `frames_changed` stays 0 or tiny | The plane is NOT refreshed: DQBUF refuses and the buffers are frozen (or the mapping is cached and stale): the next step is another mapping flag or the sub channel (640 x 360, which the snapshot proves is alive) decimated in software. |
| `src_mode` `none` with the detection on | Fewer than 25 steps so far (wait 5 s), or the TD channel is not mapped. |

`frames_changed` uses a sampled hash (about 1000 of the 57 600 bytes): a living sensor (noise) changes it every frame, a frozen buffer never. `fps` is the rate of frames fed over the last 2 s (at most the 5 of the detection loop).

## What must be verified on a camera (and why it may fail)

1. **The TD buffer is alive.** The first run showed it was almost never refreshed (buffer 0, no DQBUF). Read `motion.src_mode`, `motion.frames_changed` and `motion.fps` as above.
2. **Tearing and stale data.** In `peek` mode there is no `DQBUF`, so the ISP may write the buffer while it is read, and the mapping may be cached (stale lines). A torn frame is a global change to the logic (masked, never a false motion), but a persistent
   stale cache would blind it. If so, the fix is a different mapping flag or a `DQBUF` path: nothing in the logic changes.
3. **The real CPU cost** and that the video is untouched (frame rate, bitrate).
4. **The angles and directions** in the four orientations and across a day / night switch.
5. **Home Assistant** entities and the event.

Checks 1 and 2 passed on a camera (MOT1080-9); the others stay in the checklist. The default of `motion.enabled` is 0: the user turns it on when the image is prepared or through the API.
