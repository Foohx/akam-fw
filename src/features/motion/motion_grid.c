/* See motion_grid.h. Integer arithmetic only, no allocation. */
#include "motion_grid.h"

#include <string.h>

#define NOISE_CLEAR_MS 600   /* no motion this long: the centroid history is dropped */
#define MD_ZERO_MAX 100      /* the statistics all zero this many frames in a row: not usable */

void mg_defaults(struct mg_cfg *c) {
    c->sensitivity = 5;
    c->min_cells = 2;
    c->aspect_w = 16;
    c->aspect_h = 9;
}

void mg_set_aspect(mg_t *m, int w, int h) {
    if (w > 0 && h > 0) { m->cfg.aspect_w = w; m->cfg.aspect_h = h; }
}

static void st_clear_dir(mg_t *m) {
    m->dir_cur = MG_DIR_NONE;
    m->head_cur = MG_ANGLE_NONE;
    m->st.heading = MG_ANGLE_NONE;
    m->st.dir = MG_DIR_NONE;
    m->st.dir4 = MG_DIR_NONE;
}

static void st_clear_pos(mg_t *m) { m->st.pos_angle = MG_ANGLE_NONE; m->st.pos_dist = -1; }

void mg_set_sensitivity(mg_t *m, int s) { m->cfg.sensitivity = s < 1 ? 1 : s > 10 ? 10 : s; }

void mg_reset(mg_t *m) {
    memset(&m->st, 0, sizeof m->st);
    m->hn = 0;
    st_clear_dir(m);
    st_clear_pos(m);
    m->st.last_heading = MG_ANGLE_NONE;
    m->prev_ok = 0;
    m->base_ok = 0;
    m->mask_until = 0;
}

void mg_init(mg_t *m, const struct mg_cfg *c) {
    memset(m, 0, sizeof *m);
    if (c) m->cfg = *c; else mg_defaults(&m->cfg);
    m->usable = 1;
    if (m->cfg.aspect_w <= 0 || m->cfg.aspect_h <= 0) { m->cfg.aspect_w = 16; m->cfg.aspect_h = 9; }
    st_clear_dir(m);
    st_clear_pos(m);
    m->st.last_heading = MG_ANGLE_NONE;
}

void mg_mask(mg_t *m, int64_t now_ms, int ms) {
    int64_t u = now_ms + ms;
    if (u > m->mask_until) m->mask_until = u;
    m->hn = 0;
    st_clear_dir(m);
    st_clear_pos(m);
    m->st.active = 0;
    m->st.cells = 0;
}

const struct mg_state *mg_get(const mg_t *m) { return &m->st; }

const char *mg_dir_name(int d) {
    switch (d) {
    case MG_DIR_LEFT: return "left";
    case MG_DIR_RIGHT: return "right";
    case MG_DIR_UP: return "up";
    case MG_DIR_DOWN: return "down";
    case MG_DIR_UPRIGHT: return "up-right";
    case MG_DIR_DOWNRIGHT: return "down-right";
    case MG_DIR_DOWNLEFT: return "down-left";
    case MG_DIR_UPLEFT: return "up-left";
    default: return "none";
    }
}

void mg_grid_orient(int flip, int mirror, const uint8_t *in, uint8_t *out) {
    int x, y;
    for (y = 0; y < MG_H; y++)
        for (x = 0; x < MG_W; x++)
            out[y * MG_W + x] = in[(flip ? MG_H - 1 - y : y) * MG_W + (mirror ? MG_W - 1 - x : x)];
}

static int iabs(int v) { return v < 0 ? -v : v; }

static int isqrt(int v) {
    int r = 0, b = 1 << 28;
    while (b > v) b >>= 2;
    for (; b; b >>= 2) {
        if (v >= r + b) { v -= r + b; r = (r >> 1) + b; } else r >>= 1;
    }
    return r;
}

/* atan of lo / hi (0 <= lo <= hi, hi > 0) in thousandths of a degree: x (pi/4 + 0.273 (1 - x)) rad, error < 0.25 degree, exact at 0 and 45 */
static int atan_milli(int lo, int hi) {
    int t = (int)((int64_t)lo * 1024 / hi);
    return (int)((int64_t)t * (45000 + 15640 * (1024 - t) / 1024) / 1024);
}

int mg_angle(int x, int y) {
    int ax = x < 0 ? -x : x, ay = y < 0 ? -y : y, phi, th;
    if (!ax && !ay) return MG_ANGLE_NONE;
    phi = ax <= ay ? atan_milli(ax, ay) : 90000 - atan_milli(ay, ax); /* from the vertical axis, 0..90 degrees x 1000 */
    if (x >= 0) th = y < 0 ? phi : 180000 - phi;
    else th = y > 0 ? 180000 + phi : 360000 - phi;
    return ((th + 500) / 1000) % 360;
}

static const uint8_t SECTOR_DIR[8] = { MG_DIR_UP, MG_DIR_UPRIGHT, MG_DIR_RIGHT, MG_DIR_DOWNRIGHT, MG_DIR_DOWN, MG_DIR_DOWNLEFT, MG_DIR_LEFT, MG_DIR_UPLEFT };

int mg_dir8(int heading) {
    if (heading < 0) return MG_DIR_NONE;
    return SECTOR_DIR[((heading % 360 + 22) / 45) % 8];
}

static int dir_centre(int d) {
    int i;
    for (i = 0; i < 8; i++) if (SECTOR_DIR[i] == d) return i * 45;
    return -1;
}

static int angdiff(int a, int b) {
    int d = (a - b) % 360;
    if (d < 0) d += 360;
    return d > 180 ? 360 - d : d;
}

int mg_dir4(int dir, int heading) {
    int h = heading < 0 ? dir_centre(dir) : heading;
    switch (dir) {
    case MG_DIR_UPRIGHT: return h > 45 ? MG_DIR_RIGHT : MG_DIR_UP;
    case MG_DIR_DOWNRIGHT: return h < 135 ? MG_DIR_RIGHT : MG_DIR_DOWN;
    case MG_DIR_DOWNLEFT: return h < 225 ? MG_DIR_DOWN : MG_DIR_LEFT;
    case MG_DIR_UPLEFT: return h < 315 ? MG_DIR_LEFT : MG_DIR_UP;
    case MG_DIR_DOWN: case MG_DIR_UP: case MG_DIR_LEFT: case MG_DIR_RIGHT: return dir;
    default: return MG_DIR_NONE;
    }
}

/* the heading from the centroid history (the net travel in picture units, y scaled by the aspect), with hysteresis; MG_ANGLE_NONE when there is none */
static int heading(mg_t *m) {
    int n = m->hn, dx, dy, mag, cell, h;
    if (n < 3) return m->head_cur;
    dx = (m->hx[n - 1] - m->hx[0]) * m->cfg.aspect_w;
    dy = (m->hy[n - 1] - m->hy[0]) * m->cfg.aspect_h;
    cell = (1000 * m->cfg.aspect_w / MG_W + 1000 * m->cfg.aspect_h / MG_H) / 2; /* one cell, in the same units */
    mag = isqrt(dx * dx + dy * dy);
    h = mg_angle(dx, dy);
    if (h != MG_ANGLE_NONE && mag >= cell) return h; /* enter: a net travel of one cell */
    /* below it: the current heading survives while the travel stays above half a cell and does not reverse */
    if (m->head_cur != MG_ANGLE_NONE && h != MG_ANGLE_NONE && mag >= cell / 2 && angdiff(h, m->head_cur) <= 90) return m->head_cur;
    return MG_ANGLE_NONE;
}

/* the 8 steps of the heading; the current step survives while the heading stays within 28 degrees of its axis (22.5 + a margin): no flicker on a boundary */
static int dir_step(mg_t *m, int h) {
    int d = mg_dir8(h), c;
    if (h == MG_ANGLE_NONE) return MG_DIR_NONE;
    c = m->dir_cur != MG_DIR_NONE ? dir_centre(m->dir_cur) : -1;
    if (c >= 0 && angdiff(h, c) <= 28) return m->dir_cur;
    return d;
}

static void drop_state(mg_t *m, int64_t now_ms, int masked) {
    m->st.masked = masked;
    m->st.active = 0;
    m->st.cells = 0;
    st_clear_pos(m);
    if (now_ms - m->st.last_active_ms > NOISE_CLEAR_MS || masked) { m->hn = 0; m->dir_cur = MG_DIR_NONE; m->head_cur = MG_ANGLE_NONE; }
    if (masked || now_ms - m->st.dir_ms > MG_DIR_HOLD_MS) { m->st.dir = MG_DIR_NONE; m->st.dir4 = MG_DIR_NONE; m->st.heading = MG_ANGLE_NONE; }
}

/* the position of the centroid relative to the centre, true angle (aspect scaled) and the distance as a % of the way to the border */
static void position(mg_t *m) {
    int nx = m->st.cx - 500, ny = m->st.cy - 500, aw = m->cfg.aspect_w, ah = m->cfg.aspect_h;
    int ex = (nx < 0 ? -nx : nx) * 2, ey = (ny < 0 ? -ny : ny) * 2; /* permille of the half size */
    int d = ex > ey ? ex : ey;
    m->st.pos_dist = d > 1000 ? 100 : d / 10;
    m->st.pos_angle = m->st.pos_dist < MG_POS_MIN_DIST ? MG_ANGLE_NONE : mg_angle(nx * aw, ny * ah);
}

void mg_feed_cells(mg_t *m, int64_t now_ms, const uint8_t act[MG_N]) {
    int i, n = 0, sx = 0, sy = 0, x0 = MG_W, y0 = MG_H, x1 = -1, y1 = -1;
    if (now_ms < m->mask_until) { drop_state(m, now_ms, 1); m->st.valid = 1; return; }
    for (i = 0; i < MG_N; i++) {
        if (act[i] >= 128) {
            int x = i % MG_W, y = i / MG_W;
            n++; sx += x; sy += y;
            if (x < x0) x0 = x;
            if (x > x1) x1 = x;
            if (y < y0) y0 = y;
            if (y > y1) y1 = y;
        }
    }
    m->st.valid = 1;
    if (n * 100 > MG_N * MG_GLOBAL_PCT) { /* a global change: the light, the exposure, the IR cut, a shaken camera */
        mg_mask(m, now_ms, MG_GLOBAL_MASK_MS);
        drop_state(m, now_ms, 1);
        return;
    }
    if (n < m->cfg.min_cells) { drop_state(m, now_ms, 0); return; }
    m->st.masked = 0;
    m->st.active = 1;
    m->st.cells = n;
    m->st.x0 = x0; m->st.y0 = y0; m->st.x1 = x1; m->st.y1 = y1;
    m->st.cx = (sx * 1000 + n * 500) / (n * MG_W); /* the cell centre */
    m->st.cy = (sy * 1000 + n * 500) / (n * MG_H);
    m->st.last_active_ms = now_ms;
    if (m->hn >= MG_HIST) {
        memmove(m->hx, m->hx + 1, (MG_HIST - 1) * sizeof m->hx[0]);
        memmove(m->hy, m->hy + 1, (MG_HIST - 1) * sizeof m->hy[0]);
        m->hn = MG_HIST - 1;
    }
    m->hx[m->hn] = m->st.cx;
    m->hy[m->hn] = m->st.cy;
    m->hn++;
    position(m);
    m->head_cur = heading(m);
    m->dir_cur = dir_step(m, m->head_cur);
    m->st.heading = m->head_cur;
    m->st.dir = m->dir_cur;
    m->st.dir4 = mg_dir4(m->dir_cur, m->head_cur);
    if (m->dir_cur != MG_DIR_NONE) {
        m->st.dir_ms = now_ms;
        m->st.last_dir = m->dir_cur;
        m->st.last_dir4 = m->st.dir4;
        m->st.last_heading = m->head_cur;
    }
}

void mg_feed_diff(mg_t *m, int64_t now_ms, const uint8_t *y, unsigned w, unsigned h, unsigned stride) {
    uint16_t cur[MG_N];
    uint8_t act[MG_N];
    int cx, cy, i, g = 0, thr4;
    if (!y || w < MG_W * 4 || h < MG_H * 4 || stride < w) return;
    for (cy = 0; cy < MG_H; cy++) {
        unsigned ya = cy * h / MG_H, yb = (cy + 1) * h / MG_H;
        for (cx = 0; cx < MG_W; cx++) {
            unsigned xa = cx * w / MG_W, xb = (cx + 1) * w / MG_W, xx, yy, s = 0, k = 0;
            for (yy = ya; yy < yb; yy += 2)
                for (xx = xa; xx < xb; xx += 2) { s += y[yy * stride + xx]; k++; }
            cur[cy * MG_W + cx] = (uint16_t)(k ? s * 4 / k : 0);
        }
    }
    if (!m->prev_ok || m->pw != w || m->ph != h) { /* the first frame, a stream restart, a size change: only a reference */
        memcpy(m->prev, cur, sizeof cur);
        m->prev_ok = 1;
        m->pw = w;
        m->ph = h;
        m->hn = 0;
        m->st.valid = 0;
        return;
    }
    for (i = 0; i < MG_N; i++) g += (int)cur[i] - (int)m->prev[i];
    g /= MG_N; /* the global shift: auto exposure, flicker */
    if (iabs(g) > 12 * 4) mg_mask(m, now_ms, MG_GLOBAL_MASK_MS); /* a day / night switch, a light */
    thr4 = (14 - m->cfg.sensitivity) * 4;
    for (i = 0; i < MG_N; i++) {
        int d = iabs((int)cur[i] - (int)m->prev[i] - g), a = d * 128 / thr4;
        act[i] = (uint8_t)(a > 255 ? 255 : a);
    }
    memcpy(m->prev, cur, sizeof cur);
    mg_feed_cells(m, now_ms, act);
}

int mg_md_usable(const mg_t *m) { return m->usable; }

void mg_feed_md(mg_t *m, int64_t now_ms, int rc, const void *buf, unsigned n, int frame, int flip, int mirror) {
    uint8_t act[MG_N], pic[MG_N];
    uint32_t w[MG_N];
    int i, nz = 0, masked = now_ms < m->mask_until;
    if (rc != 0 || !buf || n < MG_MD_BYTES) {
        if (++m->md_bad_n > 20) m->usable = 0;
        return;
    }
    m->md_bad_n = 0;
    memcpy(w, buf, sizeof w);
    for (i = 0; i < MG_N; i++) if (w[i]) nz++;
    if (!nz) {
        if (++m->md_zero_n >= MD_ZERO_MAX) m->usable = 0;
        return;
    }
    m->md_zero_n = 0;
    m->usable = 1;
    if (!m->base_ok || masked) { /* the reference follows the picture while masked: no burst of motion when the mask ends */
        for (i = 0; i < MG_N; i++) {
            if (!m->base_ok) m->dev[i] = 0;
            m->base[i] = w[i];
        }
        m->base_ok = 1;
        if (masked) {
            memset(act, 0, sizeof act);
            mg_feed_cells(m, now_ms, act);
        }
        return;
    }
    {
        uint32_t mult = (uint32_t)(11 - m->cfg.sensitivity); /* sensitivity 5: 6 deviations */
        for (i = 0; i < MG_N; i++) {
            uint32_t v = w[i], b = m->base[i], d = v > b ? v - b : b - v, lim = m->dev[i] * mult + b / 8 + 2;
            act[i] = d > lim ? 255 : 0;
            m->dev[i] = (uint32_t)((int32_t)m->dev[i] + ((int32_t)d - (int32_t)m->dev[i]) / 16);
            m->base[i] = (uint32_t)((int32_t)b + ((int32_t)v - (int32_t)b) / 16);
        }
    }
    if (frame == MG_FRAME_SENSOR) {
        mg_grid_orient(flip, mirror, act, pic);
        mg_feed_cells(m, now_ms, pic);
    } else {
        mg_feed_cells(m, now_ms, act);
    }
}
