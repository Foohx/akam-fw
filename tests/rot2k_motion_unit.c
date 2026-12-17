/* Host unit test of the motion detection (src/features/motion/motion_grid.c, firmware motion.c) and of its use by the tracker's lost-target search (track_logic.c, TL_SEARCH_MOTION).
 *  - the grid: noise, a moving blob gives the centroid and a direction (left / right / up / down) with hysteresis, the direction survives a short stop, masks (head moving, global change),
 *  - frame differencing on luma planes: a moving square, brightness steps (day / night, exposure) and size changes / restarts never make a false motion,
 *  - angles: the position of the motion from the centre (pos_angle / pos_dist, the picture aspect corrected), the heading and the 8 directions of 8 movements, the 4-way view for the tracker,
 *    wraparound 359 / 0, the centre and the no-motion cases, and both sources (vendor statistics in the sensor frame, luma planes in the picture frame) in the four orientations,
 *  - the four orientations (none, flip, mirror, ceiling): the vendor grid in the SENSOR frame is converted to the PICTURE frame, the same physical motion gives the right picture direction,
 *    and the tracker's look / steer moves the same PHYSICAL way (the motor sign follows the orientation-aware invert flags); an orientation change in the middle of a motion makes no false motion,
 *  - the search itself: one short look toward the exit direction, a passer-by gets one look and goes home early, a cooldown, no search without evidence, the steer toward new motion, no move near a soft limit.
 * Build: tests/rot2k_motion_test.sh. Prints "rot2k motion unit: N failed". */
#define _GNU_SOURCE
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "motion.h"
#include "motion_grid.h"
#include "orient.h"
#include "ptz.h"
#include "track_logic.h"

static int fails;
#define CHECK(c, msg) do { if (c) printf("  ok   - %s\n", msg); else { printf("  FAIL - %s (line %d)\n", msg, __LINE__); fails++; } } while (0)

void a2k_log(const char *fmt, ...) { (void)fmt; }
static a2k_ptz_info_t g_pi;
void a2k_ptz_info(a2k_ptz_info_t *o) { *o = g_pi; }

#define FW 320
#define FH 192

/* ---------------------------------------------------------------- the grid */
static void blob(uint8_t *act, int cx, int cy, int r)
{
    memset(act, 0, MG_N);
    for (int y = cy - r; y <= cy + r; y++)
        for (int x = cx - r; x <= cx + r; x++)
            if (x >= 0 && x < MG_W && y >= 0 && y < MG_H) act[y * MG_W + x] = 255;
}

static int run_blob(mg_t *m, int64_t *T, int x0, int y0, int dx, int dy, int n)
{
    uint8_t a[MG_N];
    for (int i = 0; i < n; i++) {
        blob(a, x0 + dx * i, y0 + dy * i, 1);
        mg_feed_cells(m, *T, a);
        *T += 200;
    }
    return mg_get(m)->dir;
}

static void grid_cases(void)
{
    mg_t m;
    int64_t T = 1000;
    uint8_t a[MG_N];
    printf("== the grid: presence, centroid, direction\n");
    mg_init(&m, NULL);
    memset(a, 0, sizeof a);
    a[5] = 255;
    mg_feed_cells(&m, T, a);
    CHECK(!mg_get(&m)->active, "one isolated cell is noise");
    CHECK(run_blob(&m, &T, 4, 8, 1, 0, 6) == MG_DIR_RIGHT && mg_get(&m)->active, "a blob moving right: active, direction right");
    CHECK(mg_get(&m)->cx > 500 * 0 && mg_get(&m)->x1 >= mg_get(&m)->x0 && mg_get(&m)->cells == 9, "centroid and bounding box of the 3x3 blob");
    CHECK(mg_get(&m)->cx == (9 * 1000 + 500) / MG_W, "centroid x is the cell centre in permille");
    mg_init(&m, NULL); T = 1000;
    CHECK(run_blob(&m, &T, 18, 8, -1, 0, 6) == MG_DIR_LEFT, "a blob moving left: direction left");
    mg_init(&m, NULL); T = 1000;
    CHECK(run_blob(&m, &T, 10, 4, 0, 1, 6) == MG_DIR_DOWN, "a blob moving down: direction down");
    mg_init(&m, NULL); T = 1000;
    CHECK(run_blob(&m, &T, 10, 11, 0, -1, 6) == MG_DIR_UP, "a blob moving up: direction up");
    mg_init(&m, NULL); T = 1000;
    CHECK(run_blob(&m, &T, 10, 8, 0, 0, 8) == MG_DIR_NONE && mg_get(&m)->active, "a blob that does not move: motion yes, direction none");
    /* hysteresis: a slow drift keeps the direction once set, jitter does not flip it */
    mg_init(&m, NULL); T = 1000;
    (void)run_blob(&m, &T, 4, 8, 1, 0, 6);
    blob(a, 11, 8, 1); mg_feed_cells(&m, T, a); T += 200;
    blob(a, 11, 8, 1); mg_feed_cells(&m, T, a); T += 200;
    CHECK(mg_get(&m)->dir == MG_DIR_RIGHT || mg_get(&m)->dir == MG_DIR_NONE, "after the blob stops the direction never turns around");
    blob(a, 12, 9, 1); mg_feed_cells(&m, T, a); T += 200;
    CHECK(mg_get(&m)->dir != MG_DIR_LEFT, "jitter of one cell does not flip it");
    /* the direction is held after the motion ends (the tracker reads it at the loss), then dropped */
    mg_init(&m, NULL); T = 1000;
    (void)run_blob(&m, &T, 4, 8, 1, 0, 6);
    memset(a, 0, sizeof a);
    mg_feed_cells(&m, T, a);
    CHECK(!mg_get(&m)->active && mg_get(&m)->dir == MG_DIR_RIGHT && mg_get(&m)->last_dir == MG_DIR_RIGHT, "motion ended: no activity, direction held for a moment");
    T += 1500; mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->dir == MG_DIR_NONE && mg_get(&m)->last_dir == MG_DIR_RIGHT && mg_get(&m)->dir_ms > 0, "1.5 s later the direction is none, the last one is remembered");
    /* masks */
    mg_init(&m, NULL); T = 1000;
    mg_mask(&m, T, 700);
    blob(a, 8, 8, 2);
    mg_feed_cells(&m, T + 200, a);
    CHECK(!mg_get(&m)->active && mg_get(&m)->masked, "head moving (mask): the blob is ignored");
    mg_feed_cells(&m, T + 900, a);
    CHECK(mg_get(&m)->active && !mg_get(&m)->masked, "after the mask the same blob counts");
    mg_init(&m, NULL); T = 1000;
    (void)run_blob(&m, &T, 4, 8, 1, 0, 3);
    mg_mask(&m, T, 700);
    T += 800;
    (void)run_blob(&m, &T, 9, 8, 0, 0, 1);
    CHECK(mg_get(&m)->dir == MG_DIR_NONE, "a mask forgets the history: no direction from the positions before it");
    mg_init(&m, NULL); T = 1000;
    memset(a, 255, sizeof a);
    mg_feed_cells(&m, T, a);
    CHECK(!mg_get(&m)->active && mg_get(&m)->masked, "every cell moving at once = a global change: no motion");
    blob(a, 8, 8, 2);
    mg_feed_cells(&m, T + 1000, a);
    CHECK(!mg_get(&m)->active, "... and it stays masked for 2 s");
    mg_feed_cells(&m, T + 2500, a);
    CHECK(mg_get(&m)->active, "... then real motion counts again");
}

/* ---------------------------------------------------------------- frame differencing */
static uint8_t g_y[FW * FH];
static void plane(int bg, int sq_x, int sq_y, int sq, int val)
{
    memset(g_y, bg, sizeof g_y);
    for (int y = sq_y; y < sq_y + sq && y < FH; y++)
        for (int x = sq_x; x < sq_x + sq && x < FW; x++)
            if (x >= 0 && y >= 0) g_y[y * FW + x] = (uint8_t)val;
}

static void diff_cases(void)
{
    mg_t m;
    int64_t T = 1000;
    printf("== frame differencing: a moving square, brightness steps, sizes\n");
    mg_init(&m, NULL);
    plane(90, 0, 0, 0, 0);
    mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200;
    for (int i = 0; i < 6; i++) { plane(90, 20 + i * 30, 70, 50, 200); mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200; }
    CHECK(mg_get(&m)->active && mg_get(&m)->dir == MG_DIR_RIGHT, "a bright square moving right across the plane: motion, direction right");
    CHECK(mg_get(&m)->cx > 300 && mg_get(&m)->cx < 800, "its centroid is in the picture where the square is");
    mg_init(&m, NULL); T = 1000;
    plane(90, 0, 0, 0, 0);
    for (int i = 0; i < 10; i++) { mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200; }
    CHECK(!mg_get(&m)->active, "a static scene: no motion");
    plane(140, 0, 0, 0, 0); /* a day / night or exposure step: every pixel changes */
    mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200;
    CHECK(!mg_get(&m)->active, "a brightness step of the whole picture: no motion");
    plane(140, 0, 0, 0, 0);
    mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200;
    CHECK(!mg_get(&m)->active, "... and the frame after it neither");
    /* a slow exposure drift of a few levels per frame is absorbed by the global shift */
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 12; i++) { plane(90 + i * 2, 0, 0, 0, 0); mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200; if (i > 1) CHECK(!mg_get(&m)->active, "a gentle exposure drift: no motion"); }
    /* a size change (resolution switch) and a restart: the first frame after is only a reference */
    mg_init(&m, NULL); T = 1000;
    plane(90, 0, 0, 0, 0);
    for (int i = 0; i < 3; i++) { mg_feed_diff(&m, T, g_y, FW, FH, FW); T += 200; }
    {
        static uint8_t big[640 * 384];
        memset(big, 200, sizeof big);
        mg_feed_diff(&m, T, big, 640, 384, 640); T += 200;
        CHECK(!mg_get(&m)->active, "the plane changes size: no false motion");
        mg_feed_diff(&m, T, big, 640, 384, 640);
        CHECK(!mg_get(&m)->active, "... and nothing after it");
    }
    mg_init(&m, NULL); T = 1000;
    plane(90, 0, 0, 0, 0);
    mg_feed_diff(&m, T, g_y, FW, FH, FW);
    mg_reset(&m);
    plane(90, 100, 60, 60, 220);
    mg_feed_diff(&m, T + 6000, g_y, FW, FH, FW);
    CHECK(!mg_get(&m)->active, "after mg_reset (a stream restart) the first frame is a reference, not a motion");
}

/* ---------------------------------------------------------------- the vendor statistics, the four orientations */
static uint32_t g_md[MG_N];
static int g_md_rc;
static int md_reader(void *buf, unsigned n) { (void)n; memcpy(buf, g_md, sizeof g_md); return g_md_rc; }

static void md_fill(int bx, int by, int on) /* a 3x3 blob in the SENSOR frame grid, background 1000 with a little noise */
{
    for (int i = 0; i < MG_N; i++) g_md[i] = 1000 + (uint32_t)((i * 7) % 5);
    if (on)
        for (int y = by - 1; y <= by + 1; y++)
            for (int x = bx - 1; x <= bx + 1; x++)
                if (x >= 0 && x < MG_W && y >= 0 && y < MG_H) g_md[y * MG_W + x] = 6000;
}

static int g_ev_n, g_last_dir, g_last_active;
static void notify(const struct a2k_motion_info *i) { g_ev_n++; g_last_dir = i->dir; g_last_active = i->active; }
static struct tl_mot g_mot;
static void sink(const struct tl_mot *m) { g_mot = *m; }

/* feed frames of the detection channel (the luma content is flat: the MD source decides) */
static void frames(int64_t *T, int n, int bx, int by, int dx, int dy, int on)
{
    static uint8_t y[FW * FH];
    memset(y, 100, sizeof y);
    for (int i = 0; i < n; i++) {
        md_fill(bx + dx * i, by + dy * i, on);
        a2k_orient_test_clock(*T);
        a2k_motion_test_clock(*T);
        a2k_motion_frame(y, FW, FH, FW);
        *T += 200;
    }
}

static void md_orient_cases(void)
{
    static const char *const nm[4] = { "none", "flip", "mirror", "ceiling" };
    printf("== the vendor statistics in the SENSOR frame, the four orientations\n");
    for (int o = 0; o < 4; o++) {
        int flip = o & 1, mirror = o >> 1, exp_h, exp_v;
        int64_t T = 100000;
        char msg[160];
        a2k_orient_test_reset();
        a2k_motion_test_reset();
        a2k_orient_test_clock(T);
        a2k_orient_set(flip, mirror);
        memset(&g_pi, 0, sizeof g_pi);
        g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
        a2k_motion_init(1, 5, A2K_MOTION_MD);
        a2k_motion_set_md_frame(0); /* the grid is in the sensor frame */
        a2k_motion_set_md_reader(md_reader);
        a2k_motion_set_sink(sink);
        a2k_motion_set_notify(notify);
        g_md_rc = 0;
        frames(&T, 25, 0, 0, 0, 0, 0);                 /* 5 s of a quiet scene: the orientation settled, the reference learned */
        g_ev_n = 0;
        frames(&T, 6, 4, 8, 1, 0, 1);                  /* physical motion toward the sensor's right */
        exp_h = mirror ? MG_DIR_LEFT : MG_DIR_RIGHT;
        snprintf(msg, sizeof msg, "%s: physical motion to the sensor right is %s in the picture", nm[o], mirror ? "left" : "right");
        CHECK(g_mot.active && g_mot.last_dir == exp_h, msg);
        {
            struct a2k_motion_info mi;
            a2k_motion_info(&mi);
            CHECK(mi.active && mi.dir == exp_h && mi.source == A2K_MOTION_MD, "state row: active, direction in the picture, source md");
            CHECK(strcmp(mg_dir_name(mi.dir), mirror ? "left" : "right") == 0 && g_last_active == 1 && g_ev_n >= 1, "the notification carries the picture direction");
        }
        frames(&T, 25, 0, 0, 0, 0, 0);
        frames(&T, 6, 10, 4, 0, 1, 1);                 /* physical motion toward the sensor's bottom */
        exp_v = flip ? MG_DIR_UP : MG_DIR_DOWN;
        snprintf(msg, sizeof msg, "%s: physical motion to the sensor bottom is %s in the picture", nm[o], flip ? "up" : "down");
        CHECK(g_mot.active && g_mot.last_dir == exp_v, msg);
        /* the centroid is in the picture frame too: a blob at the sensor's left edge */
        frames(&T, 25, 0, 0, 0, 0, 0);
        frames(&T, 4, 3, 8, 0, 0, 1);
        CHECK(mirror ? g_mot.cx > 700 : g_mot.cx < 300, "the centroid is mirrored with the picture");
    }
    /* the grid in the PICTURE frame (the default) is not converted */
    {
        int64_t T = 100000;
        a2k_orient_test_reset();
        a2k_motion_test_reset();
        a2k_orient_test_clock(T);
        a2k_orient_set(1, 1);
        a2k_motion_init(1, 5, A2K_MOTION_MD);
        a2k_motion_set_md_frame(1);
        a2k_motion_set_md_reader(md_reader);
        a2k_motion_set_sink(sink);
        frames(&T, 25, 0, 0, 0, 0, 0);
        frames(&T, 6, 4, 8, 1, 0, 1);
        CHECK(g_mot.active && g_mot.last_dir == MG_DIR_RIGHT, "ceiling, grid already in the picture frame: right stays right");
    }
}

static void md_health_cases(void)
{
    int64_t T = 100000;
    struct a2k_motion_info mi;
    printf("== the vendor source: unusable statistics fall back to frame differencing\n");
    a2k_orient_test_reset();
    a2k_motion_test_reset();
    a2k_orient_test_clock(T);
    memset(&g_pi, 0, sizeof g_pi);
    g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
    a2k_motion_init(1, 5, A2K_MOTION_MD);
    a2k_motion_set_md_reader(md_reader);
    a2k_motion_set_sink(sink);
    memset(g_md, 0, sizeof g_md);
    g_md_rc = 0;
    {
        static uint8_t y[FW * FH];
        memset(y, 100, sizeof y);
        for (int i = 0; i < 130; i++) { a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200; }
    }
    CHECK(strcmp(a2k_motion_source_name(), "md>diff") == 0, "statistics all zero for 100 frames: md is unusable, the source reads md>diff");
    {   /* diff keeps working: a moving square on the luma plane */
        static uint8_t y[FW * FH];
        for (int i = 0; i < 6; i++) {
            memset(y, 90, sizeof y);
            for (int yy = 70; yy < 120; yy++) for (int xx = 20 + i * 30; xx < 70 + i * 30; xx++) y[yy * FW + xx] = 210;
            a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
        }
        a2k_motion_info(&mi);
        CHECK(mi.active && mi.dir == MG_DIR_RIGHT && mi.source == A2K_MOTION_DIFF, "... and the diff source sees the square move right");
    }
    a2k_motion_set_enabled(0);
    a2k_motion_info(&mi);
    CHECK(!mi.enabled && !mi.active && mi.dir == 0 && mi.x == -1, "motion.enabled 0: the state falls back to inactive");
    a2k_motion_set_enabled(1);
    a2k_motion_set_sensitivity(99);
    CHECK(a2k_motion_get_sensitivity() == 10, "the sensitivity is clamped to 1..10");
}

/* ---------------------------------------------------------------- an orientation change in the middle of a motion, the head moving, a restart (diff source) */
static void diff_wiring_cases(void)
{
    int64_t T = 100000;
    static uint8_t y[FW * FH];
    struct a2k_motion_info mi;
    printf("== the diff source in the app: orientation change, head moving, stream restart\n");
    a2k_orient_test_reset();
    a2k_motion_test_reset();
    a2k_orient_test_clock(T);
    memset(&g_pi, 0, sizeof g_pi);
    g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
    a2k_motion_init(1, 5, A2K_MOTION_DIFF);
    a2k_motion_set_sink(sink);
    for (int i = 0; i < 8; i++) {   /* a square walks right */
        memset(y, 90, sizeof y);
        for (int yy = 70; yy < 120; yy++) for (int xx = 10 + i * 30; xx < 60 + i * 30; xx++) y[yy * FW + xx] = 210;
        a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
    }
    a2k_motion_info(&mi);
    CHECK(mi.active && mi.dir == MG_DIR_RIGHT, "before the change: right");
    /* the user turns the mirror on: the picture is mirrored, the same physical walk now goes left, with a jump of the square */
    a2k_orient_set(0, 1);
    for (int i = 0; i < 8; i++) {
        int x0 = FW - (10 + i * 30) - 50;
        memset(y, 90, sizeof y);
        for (int yy = 70; yy < 120; yy++) for (int xx = x0 < 0 ? 0 : x0; xx < x0 + 50 && xx < FW; xx++) y[yy * FW + xx] = 210;
        a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
        a2k_motion_info(&mi);
        CHECK(!mi.active && !g_mot.active && mi.dir == 0, "frames right after an orientation change: no motion, no direction");
        if (i == 6) break;
    }
    T += 3500;
    for (int i = 0; i < 8; i++) {
        int x0 = 250 - i * 30;
        memset(y, 90, sizeof y);
        for (int yy = 70; yy < 120; yy++) for (int xx = x0 < 0 ? 0 : x0; xx < x0 + 50 && xx < FW; xx++) y[yy * FW + xx] = 210;
        a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
    }
    a2k_motion_info(&mi);
    CHECK(mi.active && mi.dir == MG_DIR_LEFT, "after the settle window the mirrored picture's motion is read as left");
    /* the head moves: the position counters change, everything shifts, nothing counts */
    for (int i = 0; i < 5; i++) {
        memset(y, 90, sizeof y);
        for (int yy = 0; yy < FH; yy++) for (int xx = 0; xx < FW; xx++) y[yy * FW + xx] = (uint8_t)(60 + ((xx + i * 25) / 20 % 2) * 120);
        g_pi.pan += 40;
        a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
        CHECK(!g_mot.active, "the head is moving: the shifting picture is no motion");
    }
    /* a stream restart: a long gap, then another content */
    T += 5000;
    memset(y, 150, sizeof y);
    a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW);
    a2k_motion_info(&mi);
    CHECK(!mi.active, "after a gap in the frames (restart) the first frame is only a reference");
}

/* ---------------------------------------------------------------- the IR-off probe of the day / night engine (issue #17) */
static int g_probe_busy;
static int probe_busy(void) { return g_probe_busy; }
static int probe_run(int quiet, int sens, int *events)
{
    int64_t T = 900000;
    static uint8_t y[FW * FH];
    struct a2k_motion_info mi;
    int active = 0;
    a2k_orient_test_reset();
    a2k_motion_test_reset();
    a2k_orient_test_clock(T);
    memset(&g_pi, 0, sizeof g_pi);
    g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
    a2k_motion_init(1, sens, A2K_MOTION_DIFF);
    a2k_motion_set_sink(sink);
    memset(&g_mot, 0, sizeof g_mot);
    a2k_motion_set_quiet(quiet ? probe_busy : NULL);
    g_probe_busy = 0;
    *events = 0;
    /* a night scene: far background 70, the IR-lit near region (left 30 %, top 60 %) 190; the probe darkens it in one frame, the AE brings it part way up,
     * the IR coming back is another step. The mode (night) does not change: no orientation / signature change reaches the detector. */
    static const int dark[] = { 80, 85, 95, 110, 130, 150 };
    for (int i = 0; i < 45; i++) {
        int near;
        if (i < 15) near = 190;
        else if (i < 35) near = i - 15 < 6 ? dark[i - 15] : 150;
        else near = i - 35 < 3 ? 170 + (i - 35) * 10 : 190;
        g_probe_busy = i >= 15; /* a2k_night_probe_busy: the probe, then A2K_NIGHT_BUSY_MS after it; here until the end of the replay */
        if (i >= 35 + 3 + 10) g_probe_busy = 0;
        memset(y, 70, sizeof y);
        for (int yy = 0; yy < FH * 6 / 10; yy++) for (int xx = 0; xx < FW * 3 / 10; xx++) y[yy * FW + xx] = (uint8_t)near;
        a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
        a2k_motion_info(&mi);
        if (mi.active || g_mot.active) active++;
    }
    *events = active;
    return active;
}
static void probe_cases(void)
{
    int ev;
    printf("== the IR-off probe of the day / night engine\n");
    CHECK(probe_run(0, 5, &ev) > 0, "without the mute a probe (the IR-lit part goes dark, comes back) raises false motion");
    CHECK(probe_run(0, 10, &ev) > 0, "... also at the highest sensitivity");
    for (int s = 1; s <= 10; s++) {
        int n = probe_run(1, s, &ev);
        CHECK(n == 0, "muted during the probe: no motion (every sensitivity 1..10)");
    }
    /* a real motion after the probe is still seen */
    {
        int64_t T = 5000000;
        static uint8_t y[FW * FH];
        int seen = 0;
        a2k_orient_test_reset(); a2k_motion_test_reset(); a2k_orient_test_clock(T);
        a2k_motion_init(1, 5, A2K_MOTION_DIFF);
        a2k_motion_set_sink(sink);
        memset(&g_mot, 0, sizeof g_mot);
        a2k_motion_set_quiet(probe_busy);
        g_probe_busy = 1;
        for (int i = 0; i < 10; i++) { memset(y, 90, sizeof y); a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200; }
        g_probe_busy = 0;
        for (int i = 0; i < 20; i++) { memset(y, 90, sizeof y); a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200; }
        for (int i = 0; i < 10; i++) {
            memset(y, 90, sizeof y);
            for (int yy = 70; yy < 120; yy++) for (int xx = 10 + i * 30; xx < 60 + i * 30; xx++) y[yy * FW + xx] = 210;
            a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
            if (g_mot.active) seen++;
        }
        CHECK(seen > 0, "a real motion after the probe and its settle time is detected");
    }
    a2k_motion_set_quiet(NULL);
}

/* ---------------------------------------------------------------- the search */
static struct tl_ptz ptz(int pan, int tilt)
{
    struct tl_ptz p;
    memset(&p, 0, sizeof p);
    p.pan = pan; p.tilt = tilt; p.pan_min = 300; p.pan_max = 3650; p.tilt_min = 300; p.tilt_max = 2100; p.tilt_home = 1300;
    return p;
}

struct run {
    tl_t t;
    struct tl_cfg c;
    struct tl_ptz p;
    int64_t T;
    struct tl_mot mot;
    int moves, pan_dir, tilt_dir, first_pan, first_tilt, homes;
    int64_t first_ms;
    int was;
};

static void run_init(struct run *r, int search, int flip, int mirror)
{
    memset(r, 0, sizeof *r);
    tl_cfg_defaults(&r->c);
    r->c.motion = TL_MOTION_CONT;
    r->c.invert_pan = a2k_orient_invert_pan(1, mirror);
    r->c.invert_tilt = a2k_orient_invert_tilt(0, flip);
    r->c.tilt_enable = 1;
    r->c.return_home = 1;
    r->c.search_mode = search ? TL_SEARCH_MOTION : TL_SEARCH_LEGACY;
    tl_init(&r->t, &r->c);
    r->p = ptz(1275, 1300);
    r->T = 1000;
    r->mot.valid = 1;
}

/* one tick; the fake head stays where it is (the policy only needs the pose); counts the moves (a start = the previous tick had no velocity command) */
static struct tl_out step(struct run *r, const struct tl_box *b)
{
    struct tl_out o;
    r->p.cap_ms = r->T - 100;
    tl_set_motion(&r->t, &r->mot);
    tl_update(&r->t, r->T, b, b ? 1 : 0, FW, FH, &r->p, &o);
    /* a move = a velocity command of the SEARCH (the follow and the prediction of the gap are not searches) */
    if (o.kind == TL_VEL && (o.pan_dir || o.tilt_dir) && strcmp(r->t.dbg.why, "vel") && strcmp(r->t.dbg.why, "predict")) {
        if (!r->was) { r->moves++; if (!r->first_ms) { r->first_ms = r->T; r->first_pan = o.pan_dir; r->first_tilt = o.tilt_dir; } }
        r->was = 1;
    } else {
        r->was = 0;
    }
    if (o.kind == TL_HOME) r->homes++;
    r->p.has_cap = 1; r->p.cap_pan = r->p.pan; r->p.cap_tilt = r->p.tilt;
    r->T += 200;
    return o;
}

/* the person is followed for `follow_ms` walking to an edge, then lost; the run goes on for `after_ms`. edge: 0 right, 1 left, 2 top */
static void walk_off(struct run *r, int edge, int follow_ms, int after_ms)
{
    int n = follow_ms / 200;
    for (int i = 0; i < n; i++) {
        int k = i * 100 / (n > 1 ? n - 1 : 1), cx = 160 + (edge == 0 ? k * 135 / 100 : edge == 1 ? -k * 135 / 100 : 0);
        struct tl_box b = { cx - 22, 48, cx + 22, 150, 0, 0 };
        if (edge == 2) { b.x1 = 140; b.x2 = 190; b.y1 = 0; b.y2 = 90 + (k > 50 ? 0 : 0); }
        if (edge == 0) { b.x2 = i == n - 1 ? FW - 1 : b.x2 > FW - 1 ? FW - 1 : b.x2; }
        if (edge == 1) { b.x1 = i == n - 1 ? 0 : b.x1 < 0 ? 0 : b.x1; }
        (void)step(r, &b);
    }
    r->moves = 0; r->first_ms = 0; r->homes = 0; r->was = 0;
    for (int i = 0; i < after_ms / 200; i++) (void)step(r, NULL);
}

static void search_cases(void)
{
    struct run r, l;
    printf("== the lost-target search\n");
    /* legacy for reference: it does its exit search AND the later scans / sweeps / home; the motion search: one look */
    run_init(&l, 0, 0, 0); walk_off(&l, 0, 6000, 60000);
    run_init(&r, 1, 0, 0); walk_off(&r, 0, 6000, 60000);
    CHECK(r.moves >= 1 && r.moves <= 2, "a person who left through the right edge: one short look (at most two moves), then nothing");
    CHECK(l.moves > r.moves, "the legacy policy moves more in the same minute");
    CHECK(r.first_ms > 0 && r.first_pan != 0 && r.first_tilt == 0, "the look is a pan toward the exit side");
    /* passer-by: followed briefly, left by the edge: one look and home early */
    run_init(&r, 1, 0, 0); walk_off(&r, 0, 2000, 20000);
    CHECK(r.moves == 1 && r.homes >= 1, "passer-by (followed 2 s): one look, then home within the 20 s");
    run_init(&l, 0, 0, 0); walk_off(&l, 0, 2000, 20000);
    CHECK(l.homes == 0, "(legacy waits the 30 s return delay: no home yet)");
    /* no evidence: lost in the middle of the picture, no motion on the grid: nothing moves at all */
    run_init(&r, 1, 0, 0);
    for (int i = 0; i < 25; i++) { struct tl_box b = { 138, 48, 182, 150, 0, 0 }; (void)step(&r, &b); }
    r.moves = 0;
    for (int i = 0; i < 100; i++) (void)step(&r, NULL);
    CHECK(r.moves == 0, "lost in the middle of the picture, nothing moves on the grid: no search");
    /* the motion appears after the loss at the left: steer toward it (one bounded move) */
    run_init(&r, 1, 0, 0);
    for (int i = 0; i < 25; i++) { struct tl_box b = { 138, 48, 182, 150, 0, 0 }; (void)step(&r, &b); }
    r.moves = 0;
    for (int i = 0; i < 8; i++) (void)step(&r, NULL);
    r.mot.active = 1; r.mot.cx = 100; r.mot.cy = 500; r.mot.last_active_ms = r.T; r.mot.valid = 1;
    for (int i = 0; i < 8; i++) { r.mot.last_active_ms = r.T; (void)step(&r, NULL); }
    CHECK(r.moves >= 1 && r.moves <= 2 && r.first_pan != 0, "motion appears after the loss: a steer toward it (one bounded move, two at most)");
    /* never two bursts inside the cooldown */
    run_init(&r, 1, 0, 0); walk_off(&r, 0, 6000, 6000);
    {
        int m1 = r.moves;
        r.moves = 0;
        for (int i = 0; i < 12; i++) { struct tl_box b = { 138, 48, 182, 150, 0, 0 }; (void)step(&r, &b); }
        for (int i = 0; i < 4; i++) { struct tl_box b = { 270, 48, 319, 150, 0, 0 }; (void)step(&r, &b); }
        r.homes = 0; r.moves = 0; r.was = 0;
        for (int i = 0; i < 30; i++) (void)step(&r, NULL);
        CHECK(m1 >= 1 && r.moves == 0, "a second loss 15 s after the first look: inside the 30 s cooldown, no look");
    }
    /* soft limit: a look toward a limit does not start within 300 steps of it */
    run_init(&r, 1, 0, 0);
    r.p.pan = 1275;
    r.p.pan_min = 300; r.p.pan_max = 1275 + 200; /* the left exit turns the head toward the high counters with the 2K binding (invert_pan) */
    walk_off(&r, 1, 6000, 8000); /* the exit is on the left, the limit is 200 steps away */
    CHECK(r.moves == 0, "no look toward a soft limit closer than the look's travel");
    /* the tilt: exit through the top edge */
    run_init(&r, 1, 0, 0);
    walk_off(&r, 2, 6000, 20000);
    CHECK(r.moves <= 2, "an exit through the top: at most two moves");
    /* the same bound for every legacy-only knob: search_mode motion never starts the full-range sweep or a scan */
    run_init(&r, 1, 0, 0); walk_off(&r, 0, 6000, 120000);
    CHECK(r.moves <= 2, "two minutes after the loss: still at most two moves (no sweep of the range)");
}

/* the same PHYSICAL exit gives the same motor direction in the four orientations, for the look and for the steer */
static void orient_search_cases(void)
{
    int pan_phys[4], tilt_phys[4], steer_phys[4];
    printf("== the search in the four orientations: the same physical way\n");
    for (int o = 0; o < 4; o++) {
        int flip = o & 1, mirror = o >> 1;
        struct run r;
        /* a person leaves through the PHYSICAL right of the sensor: the picture right when not mirrored, the picture left when mirrored */
        run_init(&r, 1, flip, mirror);
        walk_off(&r, mirror ? 1 : 0, 6000, 8000);
        pan_phys[o] = r.first_pan;
        /* a person leaves through the physical top of the sensor: the picture top when not flipped, the bottom when flipped (the bottom exit is not provable by the box alone, so the
         * picture-top exit is used and the expectation is mirrored: with flip the picture top is the physical bottom) */
        run_init(&r, 1, flip, mirror);
        walk_off(&r, 2, 6000, 8000);
        tilt_phys[o] = r.first_tilt * (flip ? -1 : 1);
        /* the steer: motion appears at the physical right of the sensor = picture right (not mirrored) / picture left (mirrored) */
        run_init(&r, 1, flip, mirror);
        for (int i = 0; i < 25; i++) { struct tl_box b = { 138, 48, 182, 150, 0, 0 }; (void)step(&r, &b); }
        r.moves = 0; r.first_ms = 0;
        for (int i = 0; i < 8; i++) (void)step(&r, NULL);
        r.mot.active = 1; r.mot.cx = mirror ? 100 : 900; r.mot.cy = 500; r.mot.valid = 1;
        for (int i = 0; i < 8; i++) { r.mot.last_active_ms = r.T; (void)step(&r, NULL); }
        steer_phys[o] = r.first_pan;
    }
    CHECK(pan_phys[0] != 0 && pan_phys[0] == pan_phys[1] && pan_phys[0] == pan_phys[2] && pan_phys[0] == pan_phys[3], "look toward the physical right: the same motor pan direction (none, flip, mirror, ceiling)");
    CHECK(tilt_phys[0] != 0 && tilt_phys[0] == tilt_phys[1] && tilt_phys[0] == tilt_phys[2] && tilt_phys[0] == tilt_phys[3], "look toward the physical top: the same motor tilt direction in all four");
    CHECK(steer_phys[0] != 0 && steer_phys[0] == steer_phys[1] && steer_phys[0] == steer_phys[2] && steer_phys[0] == steer_phys[3], "steer toward motion at the physical right: the same motor direction in all four");
    CHECK(steer_phys[0] == pan_phys[0], "look and steer toward the same physical side agree");
    {   /* sanity: in the picture, the look goes the way the person left: right exit = same sign as the tracker's pan toward a target on the right */
        struct run r;
        struct tl_box b = { 260, 48, 304, 150, 0, 0 };
        struct tl_out o;
        run_init(&r, 1, 0, 0);
        for (int i = 0; i < 6; i++) o = step(&r, &b);
        CHECK(o.kind == TL_VEL && o.pan_dir == pan_phys[0], "the look has the sign of the tracker's own follow toward a person at the right");
    }
}

/* ---------------------------------------------------------------- angles: position, heading, 8 directions */
#include <math.h>

/* the reference: a compass angle in degrees from a picture vector (x right, y down, in picture units), by libm */
static double ref_angle(double x, double y)
{
    double a = atan2(x, -y) * 180.0 / M_PI;
    return a < 0 ? a + 360.0 : a;
}
static int ang_close(int got, double want, double tol)
{
    double d = fabs((double)got - want);
    if (d > 180.0) d = 360.0 - d;
    return got >= 0 && got < 360 && d <= tol;
}

static void box(uint8_t *act, int x0, int y0, int x1, int y1)
{
    memset(act, 0, MG_N);
    for (int y = y0; y <= y1; y++)
        for (int x = x0; x <= x1; x++) act[y * MG_W + x] = 255;
}

/* the 8 directions: name, a step in cells (square cells: aspect 3 : 2), heading, the 8-way constant */
static const struct { const char *name; int dx, dy, head, dir8; } K8[8] = {
    { "up", 0, -1, 0, MG_DIR_UP }, { "up-right", 1, -1, 45, MG_DIR_UPRIGHT }, { "right", 1, 0, 90, MG_DIR_RIGHT }, { "down-right", 1, 1, 135, MG_DIR_DOWNRIGHT },
    { "down", 0, 1, 180, MG_DIR_DOWN }, { "down-left", -1, 1, 225, MG_DIR_DOWNLEFT }, { "left", -1, 0, 270, MG_DIR_LEFT }, { "up-left", -1, -1, 315, MG_DIR_UPLEFT } };

static void angle_math_cases(void)
{
    printf("== angles: the integer atan2, the 8 steps, the 4-way view\n");
    CHECK(mg_angle(0, -5) == 0 && mg_angle(5, 0) == 90 && mg_angle(0, 5) == 180 && mg_angle(-5, 0) == 270, "the four axes: 0 up, 90 right, 180 down, 270 left");
    CHECK(mg_angle(7, -7) == 45 && mg_angle(7, 7) == 135 && mg_angle(-7, 7) == 225 && mg_angle(-7, -7) == 315, "the four diagonals");
    CHECK(mg_angle(0, 0) == -1, "the null vector has no angle");
    CHECK(mg_angle(-1, -100) == 359 && mg_angle(1, -100) == 1 && mg_angle(0, -100) == 0, "wraparound: just left of up is 359, just right is 1, up is 0");
    {
        int worst = 0;
        for (int a = 0; a < 360; a++) {
            int x = (int)lround(sin(a * M_PI / 180.0) * 5000), y = (int)lround(-cos(a * M_PI / 180.0) * 5000), g = mg_angle(x, y), d = abs(g - a);
            if (d > 180) d = 360 - d;
            if (d > worst) worst = d;
        }
        CHECK(worst <= 1, "every degree 0..359 comes back within 1 degree");
    }
    CHECK(mg_dir8(0) == MG_DIR_UP && mg_dir8(359) == MG_DIR_UP && mg_dir8(22) == MG_DIR_UP && mg_dir8(23) == MG_DIR_UPRIGHT && mg_dir8(338) == MG_DIR_UP && mg_dir8(337) == MG_DIR_UPLEFT, "the 8 sectors wrap around north");
    CHECK(mg_dir8(-1) == MG_DIR_NONE && mg_dir8(90) == MG_DIR_RIGHT && mg_dir8(180) == MG_DIR_DOWN && mg_dir8(270) == MG_DIR_LEFT, "none for no heading, the axes");
    CHECK(mg_dir4(MG_DIR_UP, 0) == MG_DIR_UP && mg_dir4(MG_DIR_RIGHT, 90) == MG_DIR_RIGHT && mg_dir4(MG_DIR_DOWN, 180) == MG_DIR_DOWN && mg_dir4(MG_DIR_LEFT, 270) == MG_DIR_LEFT, "the cardinal directions map to the tracker's constants");
    CHECK(mg_dir4(MG_DIR_UPRIGHT, 30) == MG_DIR_UP && mg_dir4(MG_DIR_UPRIGHT, 60) == MG_DIR_RIGHT && mg_dir4(MG_DIR_DOWNRIGHT, 120) == MG_DIR_RIGHT && mg_dir4(MG_DIR_DOWNRIGHT, 150) == MG_DIR_DOWN, "a diagonal goes to the dominant axis (right side)");
    CHECK(mg_dir4(MG_DIR_DOWNLEFT, 210) == MG_DIR_DOWN && mg_dir4(MG_DIR_DOWNLEFT, 240) == MG_DIR_LEFT && mg_dir4(MG_DIR_UPLEFT, 300) == MG_DIR_LEFT && mg_dir4(MG_DIR_UPLEFT, 330) == MG_DIR_UP && mg_dir4(MG_DIR_NONE, -1) == MG_DIR_NONE, "... and the left side, none stays none");
    CHECK((int)MG_DIR_DOWN == (int)TL_EXIT_DOWN && (int)MG_DIR_UP == (int)TL_EXIT_UP && (int)MG_DIR_LEFT == (int)TL_EXIT_LEFT && (int)MG_DIR_RIGHT == (int)TL_EXIT_RIGHT, "the first four constants are the tracker's TL_EXIT_*");
    CHECK(strcmp(mg_dir_name(MG_DIR_DOWNLEFT), "down-left") == 0 && strcmp(mg_dir_name(MG_DIR_UPRIGHT), "up-right") == 0 && strcmp(mg_dir_name(MG_DIR_NONE), "none") == 0, "the names");
}

static void position_cases(void)
{
    mg_t m;
    uint8_t a[MG_N];
    int64_t T = 1000;
    printf("== angles: where the motion is, seen from the centre\n");
    mg_init(&m, NULL);
    CHECK(mg_get(&m)->pos_angle == -1 && mg_get(&m)->pos_dist == -1 && mg_get(&m)->heading == -1 && mg_get(&m)->dir == MG_DIR_NONE, "no motion yet: no position, no heading");
    box(a, 11, 7, 12, 8); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->active && mg_get(&m)->cx == 500 && mg_get(&m)->cy == 500 && mg_get(&m)->pos_dist == 0 && mg_get(&m)->pos_angle == -1, "motion at the centre: distance 0, no angle");
    memset(a, 0, sizeof a); mg_feed_cells(&m, T + 100, a);
    CHECK(!mg_get(&m)->active && mg_get(&m)->pos_angle == -1 && mg_get(&m)->pos_dist == -1, "a quiet frame: no position");
    {
        static const struct { const char *n; int x0, y0, x1, y1; } P[] = {
            { "top", 11, 0, 12, 1 }, { "right", 22, 7, 23, 8 }, { "bottom", 11, 14, 12, 15 }, { "left", 0, 7, 1, 8 },
            { "top-right corner", 22, 0, 23, 1 }, { "bottom-right corner", 22, 14, 23, 15 }, { "bottom-left corner", 0, 14, 1, 15 }, { "top-left corner", 0, 0, 1, 1 },
            { "just right of the top", 13, 0, 14, 1 }, { "just left of the top", 9, 0, 10, 1 } };
        for (unsigned i = 0; i < sizeof P / sizeof P[0]; i++) {
            char msg[120];
            double nx, ny;
            mg_init(&m, NULL);
            box(a, P[i].x0, P[i].y0, P[i].x1, P[i].y1); mg_feed_cells(&m, T, a);
            nx = (mg_get(&m)->cx - 500) * 16.0 / 1000.0; /* 16 : 9 picture units */
            ny = (mg_get(&m)->cy - 500) * 9.0 / 1000.0;
            snprintf(msg, sizeof msg, "%s: the angle is the true picture angle (16:9), got %d", P[i].n, mg_get(&m)->pos_angle);
            CHECK(ang_close(mg_get(&m)->pos_angle, ref_angle(nx, ny), 1.5), msg);
        }
    }
    mg_init(&m, NULL); box(a, 11, 0, 12, 1); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle == 0 && mg_get(&m)->pos_dist > 80 && mg_get(&m)->pos_dist <= 100, "top middle: angle 0 (up), near the border");
    mg_init(&m, NULL); box(a, 22, 7, 23, 8); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle == 90 && mg_get(&m)->pos_dist > 85, "right middle: angle 90");
    mg_init(&m, NULL); box(a, 11, 14, 12, 15); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle == 180, "bottom middle: angle 180");
    mg_init(&m, NULL); box(a, 0, 7, 1, 8); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle == 270, "left middle: angle 270");
    mg_init(&m, NULL); box(a, 22, 0, 23, 1); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle > 55 && mg_get(&m)->pos_angle < 70, "a 16:9 picture's top-right corner is about 60 degrees, not 45 (the aspect is corrected)");
    CHECK(mg_get(&m)->pos_dist >= 85 && mg_get(&m)->pos_dist <= 100, "the distance is the way to the border in percent (a corner blob is near 100)");
    mg_init(&m, NULL); mg_set_aspect(&m, 1, 1); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_angle > 40 && mg_get(&m)->pos_angle < 50, "... with a square aspect it is about 45");
    mg_init(&m, NULL); box(a, 14, 8, 15, 9); mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->pos_dist > 5 && mg_get(&m)->pos_dist < 35 && mg_get(&m)->pos_angle >= 0, "a small offset from the centre: small distance, an angle");
    memset(a, 0, sizeof a); mg_feed_cells(&m, T + 100, a);
    CHECK(mg_get(&m)->pos_angle == -1 && mg_get(&m)->pos_dist == -1, "the position is gone with the motion");
}

static void heading_cases(void)
{
    mg_t m;
    int64_t T;
    uint8_t a[MG_N];
    printf("== angles: the heading and the 8 directions, in the picture\n");
    for (int k = 0; k < 8; k++) {
        char msg[120];
        mg_init(&m, NULL);
        mg_set_aspect(&m, 3, 2); /* square cells: a step of one cell each way is 45 degrees */
        T = 1000;
        for (int i = 0; i < 6; i++) { blob(a, 12 + K8[k].dx * (i - 2), 8 + K8[k].dy * (i - 2), 1); mg_feed_cells(&m, T, a); T += 200; }
        snprintf(msg, sizeof msg, "moving %s: heading %d (got %d), direction %s", K8[k].name, K8[k].head, mg_get(&m)->heading, mg_dir_name(mg_get(&m)->dir));
        CHECK(mg_get(&m)->active && ang_close(mg_get(&m)->heading, K8[k].head, 2.0) && mg_get(&m)->dir == K8[k].dir8, msg);
        snprintf(msg, sizeof msg, "moving %s: the tracker's view is the dominant axis", K8[k].name);
        CHECK(mg_get(&m)->dir4 == mg_dir4(K8[k].dir8, K8[k].head) && mg_get(&m)->dir4 != MG_DIR_NONE && (K8[k].dx != 0 && K8[k].dy != 0 ? 1 : mg_get(&m)->dir4 == mg_dir4(K8[k].dir8, -1)), msg);
    }
    /* with the real 16:9 picture: a step of one cell each way is about 130 degrees (the cells are 0.67 wide and 0.56 high in picture units) */
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 6; i++) { blob(a, 12 + (i - 2), 8 + (i - 2), 1); mg_feed_cells(&m, T, a); T += 200; }
    CHECK(ang_close(mg_get(&m)->heading, ref_angle(1000.0 / 24 * 16, 1000.0 / 16 * 9), 2.0) && mg_get(&m)->dir == MG_DIR_DOWNRIGHT, "16:9: one cell right and one down is the true picture angle (about 130), down-right");
    /* wraparound: a motion going up with a slow drift (the blob widens by a cell every 4 frames on one side: a quarter of a cell per frame), the heading is on either side of 0 */
    for (int sgn = -1; sgn <= 1; sgn += 2) {
        mg_init(&m, NULL); T = 1000;
        for (int i = 0; i < 9; i++) {
            box(a, sgn < 0 ? 10 - i / 4 : 10, 12 - i, sgn < 0 ? 12 : 12 + i / 4, 14 - i);
            mg_feed_cells(&m, T, a); T += 200;
        }
        CHECK(mg_get(&m)->dir == MG_DIR_UP && (sgn < 0 ? mg_get(&m)->heading >= 340 && mg_get(&m)->heading <= 359 : mg_get(&m)->heading >= 1 && mg_get(&m)->heading <= 20),
              sgn < 0 ? "up with a drift left: heading 340..359, direction up" : "up with a drift right: heading 1..20, direction up");
    }
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 8; i++) { blob(a, 12, 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    CHECK(mg_get(&m)->active && mg_get(&m)->heading == -1 && mg_get(&m)->dir == MG_DIR_NONE && mg_get(&m)->dir4 == MG_DIR_NONE, "motion that does not move: active, no heading, direction none");
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 8; i++) { blob(a, 12 + (i >= 4 ? 1 : 0), 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    CHECK(mg_get(&m)->heading == -1, "a drift of one cell in 8 frames is too slow for a heading");
    /* hold: the heading stays 0.8 s after the motion stopped, then goes; the last one is remembered */
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 6; i++) { blob(a, 6 + i, 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    memset(a, 0, sizeof a); mg_feed_cells(&m, T, a);
    CHECK(!mg_get(&m)->active && mg_get(&m)->heading == 90 && mg_get(&m)->dir == MG_DIR_RIGHT && mg_get(&m)->dir4 == MG_DIR_RIGHT, "motion stopped: heading, direction and the tracker's view held");
    T += 1500; mg_feed_cells(&m, T, a);
    CHECK(mg_get(&m)->heading == -1 && mg_get(&m)->dir == MG_DIR_NONE && mg_get(&m)->dir4 == MG_DIR_NONE && mg_get(&m)->last_heading == 90 && mg_get(&m)->last_dir == MG_DIR_RIGHT && mg_get(&m)->last_dir4 == MG_DIR_RIGHT, "1.5 s later: none, the last ones remembered");
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 6; i++) { blob(a, 6 + i, 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    mg_mask(&m, T, 700);
    CHECK(mg_get(&m)->heading == -1 && mg_get(&m)->dir == MG_DIR_NONE && mg_get(&m)->pos_angle == -1, "a mask clears the heading and the position");
    mg_init(&m, NULL); T = 1000;
    for (int i = 0; i < 6; i++) { blob(a, 6 + i, 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    for (int i = 0; i < 6; i++) { blob(a, 11 - i, 8, 1); mg_feed_cells(&m, T, a); T += 200; }
    CHECK(mg_get(&m)->dir == MG_DIR_LEFT, "the object turns around: the direction follows");
    /* a heading wobbling around 22 degrees (the border of up and up-right): the direction settles and does not flicker */
    mg_init(&m, NULL); T = 1000;
    {
        int flips = 0, last = -1;
        for (int i = 0; i < 12; i++) {
            blob(a, 4 + (i * 4 + 2) / 10, 14 - i, 1); mg_feed_cells(&m, T, a); T += 200; /* 0.4 cell right per cell up */
            if (mg_get(&m)->dir != MG_DIR_NONE) { if (last != -1 && last != mg_get(&m)->dir) flips++; last = mg_get(&m)->dir; }
        }
        CHECK(last != -1 && flips <= 1 && (last == MG_DIR_UP || last == MG_DIR_UPRIGHT), "a heading near a sector boundary changes at most once, it does not flicker");
    }
}

/* the vendor statistics (the SENSOR frame) in the four orientations, 8 directions each: the heading and the direction are always the picture's */
static void md_angle_cases(void)
{
    static const char *const nm[4] = { "normal", "flip", "mirror", "flip+mirror" };
    printf("== angles: the vendor statistics in the SENSOR frame, 8 directions x four orientations\n");
    for (int o = 0; o < 4; o++) {
        int flip = o & 1, mirror = o >> 1;
        int64_t T = 100000;
        a2k_orient_test_reset();
        a2k_motion_test_reset();
        a2k_orient_test_clock(T);
        a2k_orient_set(flip, mirror);
        memset(&g_pi, 0, sizeof g_pi);
        g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
        a2k_motion_init(1, 5, A2K_MOTION_MD);
        a2k_motion_set_md_frame(0);
        a2k_motion_set_md_reader(md_reader);
        a2k_motion_set_sink(sink);
        a2k_motion_set_notify(notify);
        g_md_rc = 0;
        frames(&T, 25, 0, 0, 0, 0, 0);
        for (int k = 0; k < 8; k++) {
            int dx = K8[k].dx, dy = K8[k].dy;                                   /* the step in the sensor grid */
            int pdx = mirror ? -dx : dx, pdy = flip ? -dy : dy;                 /* the same step in the picture */
            double want = ref_angle(pdx * 1000.0 / 24 * 16, pdy * 1000.0 / 16 * 9);
            struct a2k_motion_info mi;
            char msg[160];
            int want4;
            frames(&T, 80, 0, 0, 0, 0, 0); /* the learned reference forgets the last blob (time constant 16 frames) */
            frames(&T, 6, 12 - 2 * dx, 8 - 2 * dy, dx, dy, 1);
            a2k_motion_info(&mi);
            snprintf(msg, sizeof msg, "%s: sensor step %s, picture heading %d (got %d), direction %s", nm[o], K8[k].name, (int)(want + 0.5) % 360, mi.heading, mg_dir_name(mi.dir));
            CHECK(mi.active && ang_close(mi.heading, want, 3.0) && mi.dir == mg_dir8((int)(want + 0.5) % 360), msg);
            if (pdx == 0) want4 = pdy < 0 ? TL_EXIT_UP : TL_EXIT_DOWN;
            else if (pdy == 0) want4 = pdx < 0 ? TL_EXIT_LEFT : TL_EXIT_RIGHT;
            else if (667 > 562) want4 = pdx < 0 ? TL_EXIT_LEFT : TL_EXIT_RIGHT; /* a cell is wider than high in the picture: the horizontal axis wins on the diagonals */
            else want4 = pdy < 0 ? TL_EXIT_UP : TL_EXIT_DOWN;
            snprintf(msg, sizeof msg, "%s: sensor step %s, the tracker gets the dominant axis", nm[o], K8[k].name);
            CHECK(g_mot.last_dir == want4, msg);
        }
        /* the position follows the picture too: a blob at the sensor's top-left is at the picture's corner given by flip / mirror */
        frames(&T, 80, 0, 0, 0, 0, 0);
        frames(&T, 2, 3, 2, 0, 0, 1); /* a still blob is learned as background within a few frames: read it while it is new */
        {
            struct a2k_motion_info mi;
            double want = ref_angle((mirror ? 1 : -1) * 6.0, (flip ? 1 : -1) * 3.5);
            a2k_motion_info(&mi);
            CHECK(mi.active && mi.dist > 50 && ang_close(mi.angle, want, 8.0), "the position angle is the picture's (the sensor's top-left corner moves with flip / mirror)");
        }
    }
}

/* the luma planes (the PICTURE frame, no conversion) in the four orientations, 8 directions each */
static void diff_angle_cases(void)
{
    static const char *const nm[4] = { "normal", "flip", "mirror", "flip+mirror" };
    static uint8_t y[FW * FH];
    printf("== angles: the luma planes (the PICTURE frame), 8 directions x four orientations\n");
    for (int o = 0; o < 4; o++)
        for (int k = 0; k < 8; k++) {
            int64_t T = 100000;
            struct a2k_motion_info mi;
            int sx = K8[k].dx * 20, sy = K8[k].dy * 21; /* picture px per frame on 320 x 192: 1.0 x 0.98 picture units, about 45 degrees on the diagonals */
            char msg[140];
            double want = ref_angle(sx * 16.0 / 320, sy * 9.0 / 192);
            a2k_orient_test_reset();
            a2k_motion_test_reset();
            a2k_orient_test_clock(T);
            a2k_orient_set(o & 1, o >> 1);
            memset(&g_pi, 0, sizeof g_pi);
            g_pi.known = 1; g_pi.pan = 1275; g_pi.tilt = 1300;
            a2k_motion_init(1, 5, A2K_MOTION_DIFF);
            a2k_motion_set_sink(sink);
            T += 4000; /* the orientation settle window is over */
            for (int i = 0; i < 7; i++) {
                int x0 = 135 + sx * (i - 3), y0 = 71 + sy * (i - 3);
                memset(y, 90, sizeof y);
                for (int yy = y0; yy < y0 + 50; yy++)
                    for (int xx = x0; xx < x0 + 50; xx++)
                        if (xx >= 0 && xx < FW && yy >= 0 && yy < FH) y[yy * FW + xx] = 210;
                a2k_orient_test_clock(T); a2k_motion_test_clock(T); a2k_motion_frame(y, FW, FH, FW); T += 200;
            }
            a2k_motion_info(&mi);
            snprintf(msg, sizeof msg, "diff, %s: a square moving %s, heading %d (got %d), direction %s", nm[o], K8[k].name, (int)(want + 0.5) % 360, mi.heading, mg_dir_name(mi.dir));
            CHECK(mi.active && ang_close(mi.heading, want, 8.0) && mi.dir == mg_dir8((int)(want + 0.5) % 360), msg);
        }
}

int main(void)
{
    grid_cases();
    diff_cases();
    md_orient_cases();
    md_health_cases();
    diff_wiring_cases();
    probe_cases();
    search_cases();
    orient_search_cases();
    angle_math_cases();
    position_cases();
    heading_cases();
    md_angle_cases();
    diff_angle_cases();
    printf("rot2k motion unit: %d failed\n", fails);
    return fails ? 1 : 0;
}
