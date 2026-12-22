/* OSD timestamp and custom text overlay for the 1080p (this platform directory).
 *
 * Two hardware canvases composited by the ISP post-processor (PP) node before
 * encoding: region 0 carries the date/time, region 1 an optional custom text
 * line. Both are driven through the Anyka SDK userland libs (libmpi_osd /
 * libplat_vpss / libplat_isp_sdk), linked only when AKAM_OSD_SDK_DIR is given
 * to the build (see Makefile); without them this file compiles to inert
 * settings storage (getters/setters + persistence, no overlay).
 *
 * The SDK libplat_vi registry has no entry for akamd's VI channels (akamd
 * drives VI via V4L2 directly), so ak_vi_get_chn_attr() is faked here with the
 * model's fixed 1920x1080 format. The PP driver also requires the custom-text
 * canvas to be created at top-right and then moved to its corner, and its x
 * to be at least 32; both quirks are handled in osd_create_text_canvas() and
 * the tick below.
 *
 * Settings (osd.enabled / osd.text / osd.text_position / osd.tz, registered in
 * firmware/lsc-indoor-1080p-ak3918/settings.c) persist in
 * /etc/config/akam/osd, written only on a change.
 */
#define _GNU_SOURCE
#include <errno.h>
#include <pthread.h>
#include <signal.h>
#include <stdarg.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/syscall.h>
#include <time.h>
#include <unistd.h>

extern int g_isp_fd_main;   /* akamd's ISP fd (main.c) */
extern int g_isp_fd[4];     /* SDK ISP fd array (libplat_isp_sdk) */

/* --- logging --- */
static void ologf(const char *fmt, ...) {
    va_list ap;
    va_start(ap, fmt);
    fputs("[osd] ", stdout);
    vprintf(fmt, ap);
    va_end(ap);
    fflush(stdout);
}

/* --- SDK prototypes (ak_osd.h / ak_mem.h subsets) --- */
enum osd_color_mode { AK_OSD_FMT_YUV = 0, AK_OSD_FMT_RGB };
enum osd_color_type { AK_OSD_TYPE_COLOR = 0, AK_OSD_TYPE_MONO };
struct osd_attr {
    enum osd_color_mode color_mode_index;
    unsigned int *color_table;
    unsigned int region_num;
    enum osd_color_type color_type;
    unsigned int bit_width;
};
struct osd_vector { int x; int y; };
struct osd_canvas_info {
    int channel_id;
    int region_id;
    struct osd_vector pos_in_yuv;
    int region_size_height;
    int region_size_width;
    int canvas_color_index;
    int alpha;
};
struct osd_drawing_info {
    int channel_id;
    int region_id;
    const unsigned char *buffer;
    int buffer_size;
    int bitmap_size_height;
    int bitmap_size_width;
    struct osd_vector pos_in_region;
};
int ak_osd_init(struct osd_attr *);
int ak_osd_create_canvas(struct osd_canvas_info *);
int ak_osd_draw_bitmap_to_canvas(struct osd_drawing_info *);
int ak_osd_set_region_to_vi(int, int);
int ak_osd_set_canvas_enable(int, int, int);
int ak_osd_set_canvas_position(int, int, int, int);
int ak_osd_destroy_canvas(int, int);
int ak_osd_uninit(void);
int ak_mem_init(int, int);
int ak_mem_dma_pool_create(int, unsigned int);
int ak_mem_dma_pool_activate(void);
int ak_mem_dma_get_reserved_size(unsigned long *);

#ifdef AKAM_WITH_OSD_SDK
/* akamd drives VI via V4L2 directly, so libplat_vi has no channel registry
 * entry for the SDK OSD lib to query. Fake the fixed 1920x1080 format of
 * this model for channel 0; other channels go to the real implementation
 * (renamed *_impl by the Makefile objcopy step for libplat_vi.a). */
struct vi_chn_attr {
    int chn_id;
    int frame_rate;
    int res_w;
    int res_h;
    int frame_depth;
};
int ak_vi_get_chn_attr_impl(int, void *);
int ak_vi_get_chn_attr_ex_impl(int, void *);
int ak_vi_get_chn_attr(int chn, void *attr) {
    if (chn == 0 && attr) {
        struct vi_chn_attr *a = (struct vi_chn_attr *)attr;
        memset(a, 0, sizeof(*a));
        a->chn_id = 0;
        a->frame_rate = 15;
        a->res_w = 1920;
        a->res_h = 1080;
        a->frame_depth = 3;
        return 0;
    }
    return ak_vi_get_chn_attr_impl(chn, attr);
}
int ak_vi_get_chn_attr_ex(int chn, void *attr) {
    if (chn == 0 && attr) {
        struct vi_chn_attr *a = (struct vi_chn_attr *)attr;
        memset(a, 0, sizeof(*a));
        a->chn_id = 0;
        a->frame_rate = 15;
        a->res_w = 1920;
        a->res_h = 1080;
        a->frame_depth = 3;
        int *maxres = (int *)attr + 11;
        maxres[0] = 1920;
        maxres[1] = 1080;
        return 0;
    }
    return ak_vi_get_chn_attr_ex_impl(chn, attr);
}
#endif /* AKAM_WITH_OSD_SDK */
#ifdef AKAM_WITH_OSD_SDK
#ifdef AKAM_WITH_OSD_SDK
/* The SDK osal ion allocator mmaps its dma-buf fd with PROT_WRITE|MAP_SHARED;
 * with the stock musl mmap() that fails on this kernel (the allocation comes
 * back NULL and ak_mem_dma_pool_activate() then fails), through the raw
 * mmap2 syscall it succeeds. Forward every mmap through the syscall - the
 * camera's own buffer mappings are unaffected (same arguments, offset
 * shifted to pages for SYS_mmap2). */
void *mmap(void *addr, size_t len, int prot, int flags, int fd, off_t off) {
    return (void *)syscall(SYS_mmap2, addr, len, prot, flags, fd, (off >> 12));
}
#endif /* AKAM_WITH_OSD_SDK */

/* --- bitmap renderer (DavidL54-style 5x7 glyphs, 4-bit indexed) --- */
#define OSD_W 580
#define OSD_H 44
static unsigned char osd_bitmap[OSD_W * OSD_H / 2];
static unsigned int osd_colors[16] = {0, 0xffffffffu, 0xff000000u};
static const unsigned char osd_glyphs[13][7] = {
    {14,17,19,21,25,17,14}, {4,12,4,4,4,4,14},
    {14,17,1,2,4,8,31}, {30,1,1,14,1,1,30},
    {2,6,10,18,31,2,2}, {31,16,16,30,1,1,30},
    {14,16,16,30,17,17,14}, {31,1,2,4,8,8,8},
    {14,17,17,14,17,17,14}, {14,17,17,15,1,1,14},
    {0,4,4,0,4,4,0}, {1,2,2,4,8,8,16}, {0,0,0,0,0,0,0}
};

static void osd_pixel(int x, int y, int color) {
    if (x < 0 || y < 0 || x >= OSD_W || y >= OSD_H) return;
    unsigned int idx = (unsigned int)(y * OSD_W + x);
    int shift = (idx & 1) * 4;
    osd_bitmap[idx / 2] = (unsigned char)((osd_bitmap[idx / 2] & ~(15 << shift)) | (color << shift));
}

static void osd_render(const char *text, int scale) {
    memset(osd_bitmap, 0, sizeof(osd_bitmap));
    for (int pass = 0; pass < 2; pass++) {
        int outline = pass ? 0 : 1;
        for (int c = 0; c < 19 && text[c]; c++) {
            int g = text[c] == ':' ? 10 : text[c] == '/' ? 11 : text[c] == ' ' ? 12 : text[c] - '0';
            if (g < 0 || g > 12) continue;
            for (int y = 0; y < 7; y++) for (int x = 0; x < 5; x++) {
                if (!(osd_glyphs[g][y] & (1 << (4 - x)))) continue;
                for (int dy = -outline; dy < scale + outline; dy++)
                    for (int dx = -outline; dx < scale + outline; dx++)
                        osd_pixel(4 + c * 6 * scale + x * scale + dx, 4 + y * scale + dy, pass ? 1 : 2);
            }
        }
    }
}

static int osd_created, osd_ready;
#endif /* AKAM_WITH_OSD_SDK */
static volatile int osd_enabled_var = 0;
static char osd_text_var[25] = "";
static volatile int osd_text_pos_var = 3; /* 0=tl 1=tr 2=bl 3=br */
static const char *const osd_pos_names[4] = {"tl", "tr", "bl", "br"};
static char osd_tz_var[24] = "system"; /* "system" = camera default zone (no /etc/localtime here, so UTC) */
static const struct { const char *name; const char *posix; } osd_tz_presets[] = {
    {"system", NULL},
    {"utc", "UTC0"},
    {"europe-brussels", "CET-1CEST,M3.5.0,M10.5.0/3"},
    {"europe-london", "GMT0BST,M3.5.0/1,M10.5.0"},
    {"america-newyork", "EST5EDT,M3.2.0,M11.1.0"},
    {"america-losangeles", "PST8PDT,M3.2.0,M11.1.0"},
    {"asia-tokyo", "JST-9"},
    {"australia-sydney", "AEST-10AEDT,M10.1.0,M4.1.0/3"},
};

static void osd_persist(void);
const char *osd_get_tz(void) { return osd_tz_var; }

int osd_set_tz(const char *name, int persist) {
    for (size_t i = 0; i < sizeof(osd_tz_presets) / sizeof(osd_tz_presets[0]); i++)
        if (name && strcmp(name, osd_tz_presets[i].name) == 0) {
            strncpy(osd_tz_var, name, sizeof(osd_tz_var) - 1);
            osd_tz_var[sizeof(osd_tz_var) - 1] = 0;
            if (persist) osd_persist();
            ologf("osd set tz=%s persist=%d\n", name, persist);
            return 0;
        }
    return -1;
}

int osd_get_enabled(void) { return osd_enabled_var; }

static void osd_persist(void) {
    FILE *f = fopen("/etc/config/akam/osd.tmp", "w");
    if (!f) return;
    fprintf(f, "enabled=%d\ntext=%s\npos=%s\ntz=%s\n", osd_enabled_var, osd_text_var, osd_pos_names[osd_text_pos_var & 3], osd_tz_var);
    fclose(f);
    rename("/etc/config/akam/osd.tmp", "/etc/config/akam/osd");
}

int osd_set_enabled(int en, int persist) {
    en = !!en;
    if (en == osd_enabled_var) return 0;
    osd_enabled_var = en;
    if (persist) osd_persist();
    ologf("osd set enabled=%d persist=%d\n", en, persist);
    return 0;
}

void osd_get_text(char *out, size_t cap) {
    if (!out || !cap) return;
    size_t i = 0;
    while (i + 1 < cap && osd_text_var[i]) { out[i] = osd_text_var[i]; i++; }
    out[i] = 0;
}

int osd_set_text(const char *txt, int persist) {
    if (!txt) txt = "";
    size_t n = strlen(txt);
    if (n > 24) return -1;
    for (size_t i = 0; i < n; i++)
        if ((unsigned char)txt[i] < 0x20 || (unsigned char)txt[i] > 0x7e) return -1;
    memset(osd_text_var, 0, sizeof(osd_text_var));
    memcpy(osd_text_var, txt, n);
    if (persist) osd_persist();
    ologf("osd set text=%s persist=%d\n", osd_text_var, persist);
    return 0;
}

const char *osd_get_text_pos(void) { return osd_pos_names[osd_text_pos_var & 3]; }

int osd_set_text_pos(const char *name, int persist) {
    for (int i = 0; i < 4; i++)
        if (name && strcmp(name, osd_pos_names[i]) == 0) {
            osd_text_pos_var = i;
            if (persist) osd_persist();
            ologf("osd set text_pos=%s persist=%d\n", name, persist);
            return 0;
        }
    return -1;
}
#ifdef AKAM_WITH_OSD_SDK
/* --- custom text canvas (region 1) --- */
#define TEXT_W 760
#define TEXT_H 44
static unsigned char text_bitmap[TEXT_W * TEXT_H / 2];
static int text_created, text_ready, text_cw;

/* 5x7 glyphs in charset order: 0-9 A-Z - . space _ : + */
static const char text_charset[] = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ-. _:+" ;
static const unsigned char text_glyphs[][7] = {
    {14,17,19,21,25,17,14}, {4,12,4,4,4,4,14}, {14,17,1,2,4,8,31}, {30,1,1,14,1,1,30},
    {2,6,10,18,31,2,2}, {31,16,16,30,1,1,30}, {14,16,16,30,17,17,14}, {31,1,2,4,8,8,8},
    {14,17,17,14,17,17,14}, {14,17,17,15,1,1,14},
    {14,17,17,31,17,17,17}, {30,17,17,30,17,17,30}, {14,17,16,16,16,17,14}, {28,18,17,17,17,18,28},
    {31,16,16,30,16,16,31}, {31,16,16,30,16,16,16}, {14,17,16,23,17,17,15}, {17,17,17,31,17,17,17},
    {14,4,4,4,4,4,14}, {7,2,2,2,2,18,12}, {17,18,20,24,20,18,17}, {16,16,16,16,16,16,31},
    {17,27,21,21,17,17,17}, {17,25,21,19,17,17,17}, {14,17,17,17,17,17,14}, {30,17,17,30,16,16,16},
    {14,17,17,17,21,18,13}, {30,17,17,30,20,18,17}, {15,16,16,14,1,1,30}, {31,4,4,4,4,4,4},
    {17,17,17,17,17,17,14}, {17,17,17,17,17,10,4}, {17,17,17,21,21,21,10}, {17,10,4,4,4,10,17},
    {17,17,10,4,4,4,4}, {31,1,2,4,8,16,31},
    {0,0,0,31,0,0,0}, {0,0,0,0,0,12,12}, {0,0,0,0,0,0,0}, {0,0,0,0,0,0,31},
    {0,4,4,0,4,4,0}, {0,4,4,31,4,4,0},
};

static int text_stride = TEXT_W;
static void text_pixel(int x, int y, int color) {
    if (x < 0 || y < 0 || x >= text_stride || y >= TEXT_H) return;
    unsigned int idx = (unsigned int)(y * text_stride + x);
    int shift = (idx & 1) * 4;
    text_bitmap[idx / 2] = (unsigned char)((text_bitmap[idx / 2] & ~(15 << shift)) | (color << shift));
}

static void osd_render_text(const char *text, int scale) {
    memset(text_bitmap, 0, sizeof(text_bitmap));
    text_stride = text_cw > 0 ? text_cw : TEXT_W; /* pack rows at the canvas width */
    int n = 0;
    while (n < 24 && text[n]) n++;
    int start_x = 4; /* always left-aligned in the canvas; right alignment is done by moving the canvas */
    for (int pass = 0; pass < 2; pass++) {
        int outline = pass ? 0 : 1;
        for (int c = 0; c < 24 && text[c]; c++) {
            char ch = text[c];
            if (ch >= 'a' && ch <= 'z') ch = (char)(ch - 'a' + 'A');
            const char *hit = strchr(text_charset, ch);
            int gi = hit ? (int)(hit - text_charset) : 38; /* unknown -> space */
            for (int y = 0; y < 7; y++) for (int x = 0; x < 5; x++) {
                if (!(text_glyphs[gi][y] & (1 << (4 - x)))) continue;
                for (int dy = -outline; dy < scale + outline; dy++)
                    for (int dx = -outline; dx < scale + outline; dx++)
                        text_pixel(start_x + c * 6 * scale + x * scale + dx, 4 + y * scale + dy, pass ? 1 : 2);
            }
        }
    }
}


static void osd_draw_commit_text(void) {
    struct osd_drawing_info draw;
    memset(&draw, 0, sizeof(draw));
    draw.channel_id = 0;
    draw.region_id = 1;
    draw.buffer = text_bitmap;
    draw.buffer_size = text_cw * TEXT_H / 2;
    draw.bitmap_size_width = text_cw;
    draw.bitmap_size_height = TEXT_H;
    int rc1 = ak_osd_draw_bitmap_to_canvas(&draw);
    int rc2 = ak_osd_set_region_to_vi(0, 1);
    ologf("text draw -> %d commit -> %d\n", rc1, rc2);
}

static int osd_create_text_canvas(int cw) {
    if (cw < 64) cw = 64;
    if (cw > TEXT_W) cw = TEXT_W;
    struct osd_canvas_info tc;
    memset(&tc, 0, sizeof(tc));
    tc.channel_id = 0;
    tc.region_id = 1;
    tc.pos_in_yuv.x = 1136; /* always created top-right (proven to render), then moved */
    tc.pos_in_yuv.y = 16;
    tc.region_size_width = cw;
    tc.region_size_height = TEXT_H;
    int rc = ak_osd_create_canvas(&tc);
    ologf("ak_osd_create_canvas(text w=%d @tr) -> %d (0x%x)\n", cw, rc, (unsigned)rc);
    if (rc == 0) {
        text_created = 1;
        text_cw = cw;
        ak_osd_set_canvas_enable(0, 1, 0);
    }
    return rc;
}

#endif /* AKAM_WITH_OSD_SDK */

#ifdef AKAM_WITH_OSD_SDK
static void osd_draw_commit(void) {
    struct osd_drawing_info draw;
    memset(&draw, 0, sizeof(draw));
    draw.channel_id = 0;
    draw.region_id = 0;
    draw.buffer = osd_bitmap;
    draw.buffer_size = OSD_W * OSD_H / 2;
    draw.bitmap_size_width = OSD_W;
    draw.bitmap_size_height = OSD_H;
    int rc1 = ak_osd_draw_bitmap_to_canvas(&draw);
    int rc2 = ak_osd_set_region_to_vi(0, 0);
    ologf("draw -> %d commit -> %d\n", rc1, rc2);
}

static void osd_cleanup(void) {
    if (!osd_created) return;
    memset(osd_bitmap, 0, sizeof(osd_bitmap));
    osd_draw_commit();
    ak_osd_set_canvas_enable(0, 0, 0);
    if (text_created) {
        memset(text_bitmap, 0, sizeof(text_bitmap));
        osd_draw_commit_text();
        ak_osd_set_canvas_enable(0, 1, 0);
    }
    ak_osd_uninit();
    ologf("osd cleanup done\n");
}

#endif /* AKAM_WITH_OSD_SDK */

static void *osd_thread(void *arg) {
    (void)arg;
    {   /* persisted toggle from a previous run, if any */
        FILE *f = fopen("/etc/config/akam/osd", "r");
        if (f) {
            char line[64];
            while (fgets(line, sizeof(line), f)) {
                if (strncmp(line, "enabled=", 8) == 0) osd_enabled_var = (line[8] == '1');
                else if (strncmp(line, "text=", 5) == 0) {
                    char *v = line + 5;
                    size_t n = strcspn(v, "\r\n");
                    if (n > 24) n = 24;
                    memset(osd_text_var, 0, sizeof(osd_text_var));
                    memcpy(osd_text_var, v, n);
                } else if (strncmp(line, "pos=", 4) == 0) {
                    char *v = line + 4;
                    v[strcspn(v, "\r\n")] = 0;
                    for (int i = 0; i < 4; i++)
                        if (strcmp(v, osd_pos_names[i]) == 0) osd_text_pos_var = i;
                } else if (strncmp(line, "tz=", 3) == 0) {
                    char *v = line + 3;
                    v[strcspn(v, "\r\n")] = 0;
                    osd_set_tz(v, 0);
                }
            }
            fclose(f);
        }
    }
    ologf("osd thread start, enabled=%d\n", osd_enabled_var);
#ifndef AKAM_WITH_OSD_SDK
    ologf("built without Anyka SDK libs, overlay disabled\n");
    return NULL;
#else
    ologf("osd thread start, akamd g_isp_fd=%d\n", g_isp_fd_main);
    if (g_isp_fd_main < 0) return NULL;
    g_isp_fd[0] = g_isp_fd_main;
    g_isp_fd[1] = g_isp_fd[2] = g_isp_fd[3] = -1;

    int rc;
    unsigned long rz = 0;
    rc = ak_mem_init(0, 0);
    ologf("ak_mem_init -> %d\n", rc);
    rc = ak_mem_dma_get_reserved_size(&rz);
    ologf("reserved -> %d val=%lu\n", rc, rz);
    rc = ak_mem_dma_pool_create(17, 128 * 1024);
    ologf("pool_create(17,128KB) -> %d\n", rc);
    rc = ak_mem_dma_pool_activate();
    ologf("pool_activate -> %d\n", rc);
    if (rc) return NULL;

    struct osd_attr attr = {AK_OSD_FMT_RGB, osd_colors, 4, AK_OSD_TYPE_COLOR, 4};
    rc = ak_osd_init(&attr);
    ologf("ak_osd_init -> %d\n", rc);
    if (rc) return NULL;

    struct osd_canvas_info canvas;
    memset(&canvas, 0, sizeof(canvas));
    canvas.channel_id = 0;
    canvas.region_id = 0;
    canvas.pos_in_yuv.x = 32;
    canvas.pos_in_yuv.y = 16;
    canvas.region_size_width = OSD_W;
    canvas.region_size_height = OSD_H;
    rc = ak_osd_create_canvas(&canvas);
    ologf("ak_osd_create_canvas -> %d (0x%x)\n", rc, (unsigned)rc);
    if (rc) { ak_osd_uninit(); return NULL; }
    osd_created = 1;
    atexit(osd_cleanup);
    ak_osd_set_canvas_enable(0, 0, 0);

    /* custom-text canvas (region 1): always created at top-right with the
     * current text width; the first tick then moves it to the wanted corner
     * (a canvas created at its target position does not render on this driver). */
    {
        int cw0 = (int)strlen(osd_text_var) * 30 + 16;
        rc = osd_create_text_canvas(cw0);
        if (rc) ologf("text canvas init failed, continuing without\n");
    }

    char last[32] = "";
    char tz_applied[24] = "";
    char last_text[25] = "";
    int last_text_x = -1, last_text_y = -1;
    for (;;) {
        if (strcmp(osd_tz_var, tz_applied) != 0) {
            const char *posix = NULL;
            for (size_t i = 0; i < sizeof(osd_tz_presets) / sizeof(osd_tz_presets[0]); i++)
                if (strcmp(osd_tz_var, osd_tz_presets[i].name) == 0) posix = osd_tz_presets[i].posix;
            if (posix) setenv("TZ", posix, 1);
            else unsetenv("TZ");
            tzset();
            strncpy(tz_applied, osd_tz_var, sizeof(tz_applied) - 1);
            tz_applied[sizeof(tz_applied) - 1] = 0;
            ologf("tz applied %s -> %s\n", osd_tz_var, posix ? posix : "(system)");
        }
        time_t now = time(NULL);
        struct tm tmv;
        localtime_r(&now, &tmv);
        if (tmv.tm_year >= 124) {
            char text[32];
            snprintf(text, sizeof(text), "%02d/%02d/%04d %02d:%02d:%02d",
                     tmv.tm_mday, tmv.tm_mon + 1, tmv.tm_year + 1900,
                     tmv.tm_hour, tmv.tm_min, tmv.tm_sec);
            if (osd_enabled_var) {
                if (strcmp(text, last) != 0 || !osd_ready) {
                    osd_render(text, 5);
                    osd_draw_commit();
                    if (!osd_ready) {
                        rc = ak_osd_set_canvas_enable(0, 0, 1);
                        ologf("enable(1) -> %d, first text=%s gmtoff=%ld\n", rc, text, tmv.tm_gmtoff);
                        if (rc == 0) osd_ready = 1;
                    }
                    strncpy(last, text, sizeof(last) - 1);
                }
            } else if (osd_ready) {
                memset(osd_bitmap, 0, sizeof(osd_bitmap));
                osd_draw_commit();
                ak_osd_set_canvas_enable(0, 0, 0);
                osd_ready = 0;
                last[0] = 0;
                ologf("osd hidden by toggle\n");
            }
        }
        {
            char cur_text[25];
            size_t ci = 0;
            while (ci + 1 < sizeof(cur_text) && osd_text_var[ci]) { cur_text[ci] = osd_text_var[ci]; ci++; }
            cur_text[ci] = 0;
            if (strcmp(cur_text, last_text) != 0) {
                int ncw = (int)ci * 30 + 16;
                if (ncw < 64) ncw = 64;
                if (ncw > TEXT_W) ncw = TEXT_W;
                if (!text_created || ncw != text_cw) {
                    if (text_created) {
                        ak_osd_destroy_canvas(0, 1);
                        text_created = 0;
                        text_ready = 0;
                    }
                    osd_create_text_canvas(ncw);
                    last_text_x = -1; /* force the move to the target corner below */
                }
                if (text_created) {
                    if (cur_text[0]) {
                        osd_render_text(cur_text, 5);
                        osd_draw_commit_text();
                        if (!text_ready) {
                            int erc = ak_osd_set_canvas_enable(0, 1, 1);
                            ologf("text enable(1) -> %d text=%s\n", erc, cur_text);
                            if (erc == 0) text_ready = 1;
                        }
                    } else if (text_ready) {
                        memset(text_bitmap, 0, sizeof(text_bitmap));
                        osd_draw_commit_text();
                        ak_osd_set_canvas_enable(0, 1, 0);
                        text_ready = 0;
                        ologf("text hidden (empty)\n");
                    }
                }
                strncpy(last_text, cur_text, sizeof(last_text) - 1);
                last_text[sizeof(last_text) - 1] = 0;
            }
            if (text_created) {
                int cur_pos = osd_text_pos_var & 3;
                /* desired canvas position: right corners shift the (snug) canvas
                 * so the text ends at the right frame edge */
                int want_x = (cur_pos & 1) ? ((1920 - 16 - text_cw) & ~15) : 32;
                int want_y = (cur_pos == 0) ? 68 : ((cur_pos & 2) ? ((1080 - TEXT_H - 16) & ~15) : 16);
                if (want_x < 32) want_x = 32;
                if (want_x != last_text_x || want_y != last_text_y) {
                    int prc = ak_osd_set_canvas_position(0, 1, want_x, want_y);
                    ologf("text position -> %s rc=%d (%d,%d)\n", osd_pos_names[cur_pos], prc, want_x, want_y);
                    last_text_x = want_x;
                    last_text_y = want_y;
                }
            }
        }
        struct timespec ts;
        clock_gettime(CLOCK_REALTIME, &ts);
        long delta_us = 1000000L - ts.tv_nsec / 1000;
        if (delta_us < 20000) delta_us = 20000;
        usleep((useconds_t)delta_us);
    }
    return NULL;
#endif
}

void osd_start(void) {
    pthread_t th;
    if (pthread_create(&th, NULL, osd_thread, NULL) == 0)
        pthread_detach(th);
    printf("[osd] thread spawned\n");
    fflush(stdout);
}

#ifdef AKAM_WITH_OSD_SDK
/* libplat_dbg replacements (only these two symbols are referenced by the
 * SDK libs we link; real implementations pull in uClibc-only ctype tables). */
void ak_debug_info(const char *fmt, ...) { (void)fmt; }
void ak_dbg_json(const char *fmt, ...) { (void)fmt; }
#endif
