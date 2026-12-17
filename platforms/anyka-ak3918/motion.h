#pragma once
/* Motion detection of the 1080p (no motor): the pure grid logic of the 2K (src/features/motion/motion_grid.h: presence, the position of the motion from the centre of
 * the picture as an angle, the heading, 8 directions) fed by frame differencing of a SMALL LUMA PLANE. The plane comes from the HAL below: on the camera the 320 x 180
 * NV12 "TD" channel the platform already opens and streams (vi.c, vi_td_luma via td_src.c: DQBUF or, failing that, read in place; only the Y plane is read, no extra channel, no vendor library); on the host a fake.
 *
 * CPU: 5 frames a second, each frame reads every second pixel of the plane (14 400 byte reads for 320 x 180), about 0.1 % of the ARM926 at 400 MHz even if the buffer is
 * uncached (about 1 % in that worst case, measured nowhere yet: docs/hardware-test-checklists.md). Off (the default), the thread sleeps and reads nothing.
 *
 * FRAME: the TD channel is cropped from the full sensor like the encoder and follows the sensor flip / mirror (image_orient.c turns the sensor readout), so the plane is
 * the PICTURE the user sees: angles and directions are in the picture, ceiling mount included. A change of the orientation or of the day / night mode (the IR cut, the
 * exposure) changes the whole picture: the HAL `signature` tells it and the detection is masked for 3 s with a fresh reference.
 *
 * SETTINGS: motion.enabled (default 0, off like every feature but SSH and RTSP; verified on a camera when on: docs/porting/lsc-1080p/motion.md) and motion.sensitivity 1..10 (default 5), saved in
 * /etc/config/akam/motion ONLY when the user changes them (never periodically); the detection state lives in RAM. */
#include <stdint.h>

#define AK1080_MOTION_FILE "/etc/config/akam/motion"
#define AK1080_MOTION_FPS 5

/* The hardware seam (stubbed on the host). */
typedef struct {
    /* The current luma plane of the picture: 0 and the pointer, width, height and stride in bytes (valid until the next call); -1 when there is none (the stream is not running,
     * the channel does not answer). The plane may be refreshed by DMA while it is read: a torn frame is a global change to the logic, never a false motion. */
    int (*luma)(const uint8_t **y, unsigned *w, unsigned *h, unsigned *stride);
    /* Anything that changes the whole picture at once, as one number (orientation bits, night mode...): a change masks the detection. NULL = none. */
    unsigned (*signature)(void);
    /* Where the plane comes from, for the diagnostics: "dqbuf", "peek", ... NULL = "none". */
    const char *(*src_mode)(void);
    /* 1 while something disturbs the picture for a moment without changing the signature (the night light probe: the IR LEDs go dark with the filter still in the night
     * position, and the auto exposure settles for seconds). The detection is muted while it answers 1 and for SIG_MASK_MS after, with a fresh reference. NULL = never. */
    int (*muted)(void);
} ak1080_motion_hw_t;

struct ak1080_motion_info {
    int enabled, valid, active;
    int dir;                 /* MG_DIR_* in 8 steps (0 none, 1 down, 2 up, 3 left, 4 right, 5 up-right, 6 down-right, 7 down-left, 8 up-left), in the picture */
    int heading;             /* 0..359 (0 up, 90 right, clockwise), -1 none / too slow */
    int angle;               /* where the motion is from the centre of the picture, same convention, -1 at the centre / no motion */
    int dist;                /* 0 (centre) .. 100 (border), -1 no motion */
    int x, y;                /* the centroid, percent of the picture (0..100, -1 when not active) */
    int cells;
    /* diagnostics (RAM only, since the detection was enabled): frames fed to the logic, how many of them differed from the one before (sampled hash), frames per second
     * (over the last 2 s, 0 when none for 2 s), and the source mode. docs/porting/lsc-1080p/motion.md */
    unsigned long frames, frames_changed;
    int fps;
    const char *src_mode;
};

/* Loads the saved settings from `path` (NULL = AK1080_MOTION_FILE; absent or invalid = on, sensitivity 5) and sets the HAL. Before anything else; idempotent. */
void ak1080_motion_init(const ak1080_motion_hw_t *hw, const char *path);
/* The detection thread (5 fps while enabled, a 500 ms sleep while off). 0, or -1. ak1080_motion_stop joins it. */
int ak1080_motion_start(void);
void ak1080_motion_stop(void);
/* One frame at now_ms (what the thread does each period; the tests call it with their own clock). */
void ak1080_motion_step(int64_t now_ms);

/* The user settings. persist 1 = saved (only when the value changed); 0 = RAM only. -1 on a bad value or a failed save. */
int ak1080_motion_set_enabled(int on, int persist);
int ak1080_motion_set_sensitivity(int s, int persist);
int ak1080_motion_get_sensitivity(void);
void ak1080_motion_info(struct ak1080_motion_info *out);
/* Told of every change of active / direction and, at most twice a second, of a heading / angle / distance moved by 15 or more (never blocks, runs on the detection thread). */
void ak1080_motion_set_notify(void (*fn)(const struct ak1080_motion_info *i));

/* The camera HAL (motion_hw.c): the TD channel plane (vi.c) and the orientation / night signature. */
extern const ak1080_motion_hw_t ak1080_motion_hw_cam;
