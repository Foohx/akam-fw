/* Motion detection of the 1080p, see motion.h. */
#include "motion.h"

#include <errno.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>

#include "cfg_file.h"
#include "motion_grid.h"
#include "td_src.h"

#define GAP_RESET_MS 2000    /* no plane this long: a stream restart, the reference is stale */
#define SIG_MASK_MS 3000     /* a change of the whole picture (orientation, day / night): the frames of both are in flight */
#define FPS_WIN_MS 2000      /* the window of motion.fps */
#define ANG_NOTIFY_MS 500
#define ANG_NOTIFY_DEG 15

static pthread_mutex_t g_mu = PTHREAD_MUTEX_INITIALIZER;
static mg_t g_mg;
static ak1080_motion_hw_t g_hw;
static const char *g_path = AK1080_MOTION_FILE;
static int g_enabled, g_sens = 5, g_ready;
static struct ak1080_motion_info g_info;
static void (*g_notify)(const struct ak1080_motion_info *i);
static int64_t g_last_plane, g_last_ang_ms;
static unsigned g_sig;
static unsigned long g_frames, g_changed;       /* diagnostics: frames fed, frames that differed from the previous one */
static uint32_t g_prev_hash;
static int g_have_hash, g_fps;
static int64_t g_win_start;
static unsigned g_win_frames;
static int g_have_sig;
static pthread_t g_th;
static volatile int g_run, g_started;

static int64_t clock_ms(void)
{
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts) != 0) return 0;
    return (int64_t)ts.tv_sec * 1000 + ts.tv_nsec / 1000000;
}

static void reset_diag(void)
{
    g_frames = g_changed = 0;
    g_have_hash = g_fps = 0;
    g_win_start = 0;
    g_win_frames = 0;
}

/* count one fed frame (under g_mu) */
static void count_frame(int64_t now, const uint8_t *y, unsigned h, unsigned stride)
{
    uint32_t hs = td_plane_hash(y, (size_t)stride * h);
    g_frames++;
    if (g_have_hash && hs != g_prev_hash) g_changed++;
    g_prev_hash = hs;
    g_have_hash = 1;
    if (!g_win_start) { g_win_start = now; g_win_frames = 0; } /* the window counts intervals: the frame that opens it is not one */
    else g_win_frames++;
    if (now - g_win_start >= FPS_WIN_MS) {
        g_fps = (int)(((int64_t)g_win_frames * 1000 + (now - g_win_start) / 2) / (now - g_win_start));
        g_win_start = now;
        g_win_frames = 0;
    }
}

static void reset_info(void)
{
    memset(&g_info, 0, sizeof g_info);
    g_info.enabled = g_enabled;
    g_info.dir = MG_DIR_NONE;
    g_info.heading = g_info.angle = g_info.dist = g_info.x = g_info.y = -1;
}

/* the saved file: "enabled=0|1\nsensitivity=1..10\n"; anything else is ignored */
static void load(const char *path)
{
    char buf[128], *save = NULL, *line;
    size_t n;
    FILE *f = fopen(path, "r");
    g_enabled = 0; /* off by default (every feature is off but SSH and RTSP); a saved "enabled=1" turns it on */
    g_sens = 5;
    if (!f) return;
    n = fread(buf, 1, sizeof buf - 1, f);
    fclose(f);
    buf[n] = '\0';
    for (line = strtok_r(buf, "\n", &save); line; line = strtok_r(NULL, "\n", &save)) {
        if (!strncmp(line, "enabled=", 8) && (line[8] == '0' || line[8] == '1') && !line[9]) g_enabled = line[8] == '1';
        else if (!strncmp(line, "sensitivity=", 12)) {
            char *end;
            long v = strtol(line + 12, &end, 10);
            if (end != line + 12 && !*end && v >= 1 && v <= 10) g_sens = (int)v;
        }
    }
}

static int save(void)
{
    char t[48];
    int n = snprintf(t, sizeof t, "enabled=%d\nsensitivity=%d\n", g_enabled, g_sens);
    return cfg_write_atomic(g_path, t, (size_t)n);
}

void ak1080_motion_init(const ak1080_motion_hw_t *hw, const char *path)
{
    struct mg_cfg c;
    pthread_mutex_lock(&g_mu);
    if (hw) g_hw = *hw; else memset(&g_hw, 0, sizeof g_hw);
    g_path = path ? path : AK1080_MOTION_FILE;
    load(g_path);
    mg_defaults(&c);
    c.sensitivity = g_sens;
    mg_init(&g_mg, &c); /* the picture aspect is 16 : 9 (the default) */
    g_last_plane = 0;
    g_last_ang_ms = 0;
    g_have_sig = 0;
    reset_diag();
    reset_info();
    g_ready = 1;
    pthread_mutex_unlock(&g_mu);
}

static int ang_delta(int a, int b)
{
    int d;
    if (a < 0 || b < 0) return a == b ? 0 : 360;
    d = abs(a - b) % 360;
    return d > 180 ? 360 - d : d;
}

void ak1080_motion_step(int64_t now)
{
    const uint8_t *y = NULL;
    unsigned w = 0, h = 0, stride = 0;
    struct ak1080_motion_info ni, old;
    const struct mg_state *st;
    int changed, enabled;
    if (!g_ready) return;
    pthread_mutex_lock(&g_mu);
    enabled = g_enabled;
    pthread_mutex_unlock(&g_mu);
    if (!enabled) return;
    if (!g_hw.luma || g_hw.luma(&y, &w, &h, &stride) != 0 || !y) { /* nothing to read: the state stays, the gap rule restarts the reference */
        pthread_mutex_lock(&g_mu);
        if (g_last_plane && now - g_last_plane > FPS_WIN_MS) g_info.fps = g_fps = 0;   /* no frame for a while: the last rate is stale */
        pthread_mutex_unlock(&g_mu);
        return;
    }
    pthread_mutex_lock(&g_mu);
    if (g_last_plane && now - g_last_plane > GAP_RESET_MS) mg_reset(&g_mg); /* a stream restart / a stall */
    g_last_plane = now;
    if (g_hw.signature) {
        unsigned s = g_hw.signature();
        if (g_have_sig && s != g_sig) {
            mg_mask(&g_mg, now, SIG_MASK_MS);
            g_mg.prev_ok = 0; /* the picture is another one: no difference with the old one */
        }
        g_sig = s;
        g_have_sig = 1;
    }
    if (g_hw.muted && g_hw.muted()) { /* a light probe: the mask is pushed forward each frame (so it ends SIG_MASK_MS after the probe) and the reference follows the dim picture */
        mg_mask(&g_mg, now, SIG_MASK_MS);
        g_mg.prev_ok = 0;
    }
    count_frame(now, y, h, stride);
    mg_feed_diff(&g_mg, now, y, w, h, stride);
    st = mg_get(&g_mg);
    memset(&ni, 0, sizeof ni);
    ni.enabled = 1;
    ni.valid = st->valid;
    ni.active = st->active;
    ni.dir = st->dir;
    ni.heading = st->heading;
    ni.angle = st->active ? st->pos_angle : -1;
    ni.dist = st->active ? st->pos_dist : -1;
    ni.x = st->active ? st->cx / 10 : -1;
    ni.y = st->active ? st->cy / 10 : -1;
    ni.cells = st->cells;
    ni.frames = g_frames;
    ni.frames_changed = g_changed;
    ni.fps = g_fps;
    old = g_info;
    g_info = ni;
    changed = old.active != ni.active || old.dir != ni.dir;
    if (!changed && ni.active && now - g_last_ang_ms >= ANG_NOTIFY_MS &&
        (ang_delta(old.heading, ni.heading) >= ANG_NOTIFY_DEG || ang_delta(old.angle, ni.angle) >= ANG_NOTIFY_DEG || abs(old.dist - ni.dist) >= ANG_NOTIFY_DEG)) changed = 1;
    if (changed) g_last_ang_ms = now;
    pthread_mutex_unlock(&g_mu);
    if (changed && g_notify) g_notify(&ni);
}

static void *run(void *arg)
{
    struct timespec ts;
    (void)arg;
    while (g_run) {
        int on;
        pthread_mutex_lock(&g_mu);
        on = g_enabled;
        pthread_mutex_unlock(&g_mu);
        if (on) ak1080_motion_step(clock_ms());
        ts.tv_sec = 0;
        ts.tv_nsec = (on ? 1000 / AK1080_MOTION_FPS : 500) * 1000000L;
        nanosleep(&ts, NULL);
    }
    return NULL;
}

int ak1080_motion_start(void)
{
    pthread_attr_t a;
    int rc;
    if (g_started) return 0;
    if (!g_ready) ak1080_motion_init(NULL, NULL);
    pthread_attr_init(&a);
    pthread_attr_setstacksize(&a, 64 * 1024);
    g_run = 1;
    rc = pthread_create(&g_th, &a, run, NULL);
    pthread_attr_destroy(&a);
    if (rc != 0) { g_run = 0; return -1; }
    g_started = 1;
    return 0;
}

void ak1080_motion_stop(void)
{
    if (!g_started) return;
    g_run = 0;
    pthread_join(g_th, NULL);
    g_started = 0;
}

int ak1080_motion_set_enabled(int on, int persist)
{
    int was, rc = 0;
    struct ak1080_motion_info z;
    if (!g_ready) ak1080_motion_init(NULL, NULL);
    on = on ? 1 : 0;
    pthread_mutex_lock(&g_mu);
    was = g_enabled;
    if (was == on) { pthread_mutex_unlock(&g_mu); return 0; }
    g_enabled = on;
    if (!on) { /* the sensors fall back to OFF / none, the reference is dropped */
        mg_reset(&g_mg);
        g_last_plane = 0;
        reset_diag();
        reset_info();
    } else {
        mg_reset(&g_mg);
        g_last_plane = 0;
        reset_diag();
        g_info.enabled = 1;
    }
    z = g_info;
    if (persist && save() != 0) rc = -1;
    pthread_mutex_unlock(&g_mu);
    if (!on && g_notify) g_notify(&z);
    return rc;
}

int ak1080_motion_set_sensitivity(int s, int persist)
{
    int rc = 0;
    if (s < 1 || s > 10) return -1;
    if (!g_ready) ak1080_motion_init(NULL, NULL);
    pthread_mutex_lock(&g_mu);
    if (g_sens != s) {
        g_sens = s;
        mg_set_sensitivity(&g_mg, s);
        if (persist && save() != 0) rc = -1;
    }
    pthread_mutex_unlock(&g_mu);
    return rc;
}

int ak1080_motion_get_sensitivity(void)
{
    int v;
    if (!g_ready) ak1080_motion_init(NULL, NULL);
    pthread_mutex_lock(&g_mu);
    v = g_sens;
    pthread_mutex_unlock(&g_mu);
    return v;
}

void ak1080_motion_info(struct ak1080_motion_info *out)
{
    if (!g_ready) ak1080_motion_init(NULL, NULL);
    pthread_mutex_lock(&g_mu);
    *out = g_info;
    out->enabled = g_enabled;
    out->src_mode = g_hw.src_mode ? g_hw.src_mode() : "none";
    pthread_mutex_unlock(&g_mu);
}

void ak1080_motion_set_notify(void (*fn)(const struct ak1080_motion_info *i)) { g_notify = fn; }
