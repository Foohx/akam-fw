/* The 1080p motion detection against the IR light probe of night.c (issue #17). The probe darkens the IR LEDs while the filter stays in the night
 * position: the day / night signature does not change, the picture does. With a scene part lit by the IR LEDs (a near wall) the cells there
 * drop by far more than the sensitivity threshold while the whole-picture masks (more than 55 % of the cells, mean shift above 12 levels) do not
 * trip: without the mute this is a false motion. The real motion.c and motion_grid.c on a fake plane and a fake clock. */
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "motion.h"

#define W 320
#define H 180
static int g_pass, g_fail;
#define CHECK(c, ...) do { if (c) g_pass++; else { g_fail++; printf("FAIL line %d: ", __LINE__); printf(__VA_ARGS__); printf("\n"); } } while (0)

static uint8_t g_plane[W * H];
static int g_muted, g_events_active;

static int fake_luma(const uint8_t **y, unsigned *w, unsigned *h, unsigned *stride)
{
    *y = g_plane; *w = W; *h = H; *stride = W;
    return 0;
}
static unsigned fake_sig(void) { return 4; /* night, the same all along: the probe does not change it */ }
static const char *fake_src(void) { return "fake"; }
static int fake_muted(void) { return g_muted; }
static void on_motion(const struct ak1080_motion_info *i) { if (i->active) g_events_active++; }

/* a night scene: a far background at `bg`, the IR-lit near region (left 30 % of the width, 60 % of the height: 18 % of the picture) at `near` */
static void scene(int bg, int near)
{
    memset(g_plane, bg, sizeof g_plane);
    for (int y = 0; y < H * 6 / 10; y++)
        for (int x = 0; x < W * 3 / 10; x++) g_plane[y * W + x] = (uint8_t)near;
}

/* Replays a probe at 5 fps: IR on for 3 s, dark for `dark_frames`, IR back on again. The picture drops in one frame (the LEDs go dark) and the
 * auto exposure then brings it back up part of the way, the LEDs coming back is another step. Returns the number of frames that read as motion. */
static int run_probe(int use_mute, int sens)
{
    char path[] = "/dev/null";
    ak1080_motion_hw_t hw = { fake_luma, fake_sig, fake_src, use_mute ? fake_muted : NULL };
    int64_t t = 1000000;
    int active_frames = 0;
    ak1080_motion_init(&hw, path);
    ak1080_motion_set_sensitivity(sens, 0);
    ak1080_motion_set_enabled(1, 0);
    ak1080_motion_set_notify(on_motion);
    g_events_active = 0;
    g_muted = 0;
    for (int i = 0; i < 15; i++) { scene(70, 190); ak1080_motion_step(t); t += 200; } /* IR lit: the reference */
    g_muted = 1; /* the probe starts: ircut_ir_led_probe(1), the LEDs go dark at once */
    static const int near_levels[] = { 80, 85, 95, 110, 130, 150 }; /* the AE brings the near region back up */
    for (int i = 0; i < 20; i++) {
        int n = i < 6 ? near_levels[i] : 150;
        scene(70, n);
        ak1080_motion_step(t); t += 200;
        struct ak1080_motion_info mi; ak1080_motion_info(&mi);
        if (mi.active) active_frames++;
    }
    g_muted = 0; /* the probe ends: the LEDs come back, the near region jumps up again */
    for (int i = 0; i < 20; i++) {
        scene(70, i < 3 ? 170 + i * 10 : 190);
        ak1080_motion_step(t); t += 200;
        struct ak1080_motion_info mi; ak1080_motion_info(&mi);
        if (mi.active) active_frames++;
    }
    ak1080_motion_set_notify(NULL);
    ak1080_motion_set_enabled(0, 0);
    return active_frames;
}

int main(void)
{
    int bad_masks, good;
    /* 1. the whole-picture masks alone do NOT cover the probe (the finding of issue #17): motion is reported when nothing mutes the detector */
    bad_masks = run_probe(0, 5);
    CHECK(bad_masks > 0, "without the mute, a probe of the IR light raises false motion (%d frames)", bad_masks);
    bad_masks = run_probe(0, 10);
    CHECK(bad_masks > 0, "... also at the highest sensitivity (%d frames)", bad_masks);
    /* 2. muted during the probe and SIG_MASK_MS after: no motion at all, at any sensitivity */
    for (int s = 1; s <= 10; s++) {
        good = run_probe(1, s);
        CHECK(good == 0, "muted probe, sensitivity %d: no motion (%d frames)", s, good);
        CHECK(g_events_active == 0, "muted probe, sensitivity %d: no event (%d)", s, g_events_active);
    }
    /* 3. the mute does not blind the detector afterwards: a real motion after the probe is seen */
    {
        char path[] = "/dev/null";
        ak1080_motion_hw_t hw = { fake_luma, fake_sig, fake_src, fake_muted };
        int64_t t = 5000000;
        int seen = 0;
        ak1080_motion_init(&hw, path);
        ak1080_motion_set_enabled(1, 0);
        g_muted = 1;
        for (int i = 0; i < 10; i++) { scene(70, 190); ak1080_motion_step(t); t += 200; }
        g_muted = 0;
        for (int i = 0; i < 20; i++) { scene(70, 190); ak1080_motion_step(t); t += 200; } /* 4 s later: the mask (3 s) is over */
        for (int i = 0; i < 12; i++) {
            struct ak1080_motion_info mi;
            scene(70, 190);
            for (int y = 100; y < 150; y++) for (int x = 150 + i * 10; x < 200 + i * 10; x++) g_plane[y * W + x] = 230;
            ak1080_motion_step(t); t += 200;
            ak1080_motion_info(&mi);
            if (mi.active) seen++;
        }
        CHECK(seen > 0, "a real motion after the probe and its settle time is detected (%d frames)", seen);
        ak1080_motion_set_enabled(0, 0);
    }
    printf("ak1080_motion_probe_test: %d passed, %d failed\n", g_pass, g_fail);
    return g_fail ? 1 : 0;
}
