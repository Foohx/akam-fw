/* Host test of the detection thread's ending (detect.c with stubbed vendor calls): when detection ends on its
 * own, chn 16 is disabled; when the vendor refuses, it is drained (every frame got is released) until the app stops;
 * when the app itself is stopping, nothing is disabled. The picture channel is its own service: with the person inference off (the default) and the
 * picture channel requested, frames reach the callback and the NPU is never touched; with both off nothing starts at all.
 * Usage: rot2k_detect_thread_test ok|refused|stopping|frames|none */
#include <pthread.h>
#include <signal.h>
#include <stdarg.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>

#include "abi.h"
#include "cap.h"
#include "detect.h"
#include "ptz.h"
#include "track_run.h"
#include "zlive.h"
#include "mqtt_bind.h"

volatile sig_atomic_t a2k_stop;
static int g_disable_rc, g_disable_n, g_get_n, g_rel_n, g_deinit_n, g_npu_init_n, g_svp2_n, g_good_frames, g_cb_n;
static uint8_t g_pic[A2K_DET_W * A2K_DET_H * 3 / 2];
static void frame_cb(const uint8_t *y, unsigned w, unsigned h, unsigned stride) { (void)y; (void)w; (void)h; (void)stride; g_cb_n++; }

void a2k_log(const char *fmt, ...) { (void)fmt; }
int a2k_snap_request(int64_t now_ms) { (void)now_ms; return 0; }
void a2k_mqtt_detection(const a2k_det_t *d, const char *status, int64_t epoch) { (void)d; (void)status; (void)epoch; }
void a2k_leds_person(int present) { (void)present; }
void a2k_mqtt_detections(const char *json) { (void)json; }
int a2k_ptz_privacy_active(void) { return 0; }
a2k_track_t *a2k_track_run_get(void) { return NULL; }
int a2k_track_enabled(a2k_track_t *t) { (void)t; return 0; }
void a2k_ptz_info(a2k_ptz_info_t *o) { memset(o, 0, sizeof *o); }
int a2k_zlive_applies(int st) { (void)st; return 1; }
void a2k_zlive_get(a2k_zones_t *o, unsigned *g) { memset(o, 0, sizeof *o); if (g) *g = 1; }
void a2k_track_feed(int64_t now_ms, int64_t cap_ms, const struct tl_box *b, int n, int fw, int fh) { (void)now_ms; (void)cap_ms; (void)b; (void)n; (void)fw; (void)fh; }
void a2k_set_step(const char *s) { (void)s; }
void a2k_mem_report(const char *t) { (void)t; }
long a2k_mem_avail_kb(void) { return 100000; }
int ak_npu_init(void) { g_npu_init_n++; return 1; } /* fails: detection ends at once */
int ak_npu_deinit(void) { g_deinit_n++; return 0; }
void ak_npu_reset_hw(void) {}
int ak_svp2_create_chn(int h, const struct svp2_attr *a, const struct svp2_conf *c) { (void)h; (void)a; (void)c; g_svp2_n++; return 1; }
int ak_svp2_destroy_chn(int h) { (void)h; return 0; }
int ak_svp2_process(int h, const struct svp2_input *i, struct svp2_output *o) { (void)h; (void)i; (void)o; g_svp2_n++; return 1; }
int ak_svp2_release(struct svp2_output *o) { (void)o; return 0; }
int ak_mem_dma_vaddr2paddr(const void *v, uint32_t *p) { (void)v; (void)p; return 1; }
int ak_vi_disable_chn(int chn) { g_disable_n += chn == A2K_DET_CHN; return g_disable_rc; }
int ak_vi_get_frame(int chn, struct vi_frame *f)
{
    g_get_n += chn == A2K_DET_CHN;
    if (g_good_frames) {
        f->data = (uint32_t)(uintptr_t)g_pic;
        f->len = sizeof g_pic;
    }
    return 0;
}
int ak_vi_release_frame(int chn, struct vi_frame *f) { (void)f; g_rel_n += chn == A2K_DET_CHN; return 0; }

static int fails;
static void chk(int ok, const char *what)
{
    printf("%s - %s\n", ok ? "ok  " : "FAIL", what);
    if (!ok)
        fails++;
}

int main(int argc, char **argv)
{
    struct a2k_detect_cfg c;
    const char *mode = argc > 1 ? argv[1] : "";

    a2k_detect_defaults(&c);
    chk(c.enabled == 0, "default: person detection is off (every feature is off by default but SSH and RTSP)");
    chk(c.frames == 0, "default: the picture channel is off until a consumer asks for it");
    /* the decision main.c takes: with the defaults (person inference off, motion off) the scene check alone keeps the picture channel running, so the boot
     * proof that spares the motor a calibration stays available */
    chk(a2k_detect_frames_needed(&c, 1, 0) == 1, "defaults + scene check (the default): the picture channel is needed");
    chk(a2k_detect_frames_needed(&c, 0, 1) == 1, "defaults + motion: the picture channel is needed");
    chk(a2k_detect_frames_needed(&c, 0, 0) == 0, "nothing asks for pictures: the channel stays off");
    c.enabled = 1;
    chk(a2k_detect_frames_needed(&c, 0, 0) == 1, "person inference: the picture channel is needed");
    c.enabled = 0;
    if (strcmp(mode, "frames") == 0 || strcmp(mode, "none") == 0) {
        /* no person inference (the default): frames only, or nothing at all */
        a2k_detect_set_frame_cb(frame_cb);
        g_good_frames = 1;
        c.frames = strcmp(mode, "frames") == 0;
        chk(a2k_detect_start(&c) == 0, "started (or nothing to start)");
        usleep(700 * 1000);
        if (c.frames) {
            chk(a2k_detect_running() == 1 && a2k_detect_npu_wanted() == 0, "frames: the picture loop runs, the NPU inference is not wanted");
            chk(g_cb_n >= 2, "frames: the frame callback gets the frames (scene check, motion)");
        } else {
            chk(a2k_detect_running() == 0 && g_get_n == 0 && g_cb_n == 0, "none: both off, no thread, chn 16 never read");
        }
        chk(g_npu_init_n == 0 && g_svp2_n == 0 && g_deinit_n == 0, "the NPU is never initialised, no model, no inference");
        a2k_stop = 1;
        a2k_detect_stop();
        chk(g_get_n == g_rel_n, "every frame got is released");
        printf("rot2k detect thread (%s): %d failed\n", mode, fails);
        return fails != 0;
    }
    c.enabled = 1; /* these cases exercise the thread, so they turn it on like akam.conf detect=1 */
    g_disable_rc = strcmp(mode, "refused") == 0 ? -1 : 0;
    if (strcmp(mode, "stopping") == 0)
        a2k_stop = 1;
    chk(a2k_detect_start(&c) == 0, "thread started");
    if (strcmp(mode, "refused") == 0) {
        usleep(1200 * 1000); /* ~5 drain rounds at 5 Hz */
        chk(g_get_n >= 3, "refused: chn 16 is drained (frames got)");
        chk(g_get_n == g_rel_n, "refused: every frame got is released");
        a2k_stop = 1;
    } else if (strcmp(mode, "ok") == 0) {
        usleep(300 * 1000);
    } else {
        usleep(100 * 1000);
    }
    a2k_detect_stop(); /* joins: must return promptly even while draining */
    if (strcmp(mode, "ok") == 0) {
        chk(g_disable_n == 1, "ok: chn 16 disabled once after detection ended");
        chk(a2k_detect_chn_disabled() == 1, "ok: the teardown is told chn 16 is already off");
        chk(g_get_n == 0, "ok: no drain after a successful disable");
    } else if (strcmp(mode, "refused") == 0) {
        chk(g_disable_n == 1, "refused: disable tried once");
        chk(a2k_detect_chn_disabled() == 0, "refused: the teardown still disables chn 16");
        chk(g_get_n == g_rel_n, "refused: still balanced after the join");
    } else {
        chk(g_disable_n == 0 && g_get_n == 0, "stopping: chn 16 untouched when the app is stopping");
    }
    printf("rot2k detect thread (%s): %d failed\n", mode, fails);
    return fails != 0;
}
