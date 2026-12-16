/* Host test of platforms/anyka-ak3918/td_src.c: DQBUF / peek selection, the fallback, the requeueing and the two-buffer peek, on a fake driver. */
#include <stdio.h>
#include <string.h>

#include "td_src.h"

static int g_fail;
#define CHECK(c, ...) do { if (c) printf("ok   "); else { printf("FAIL "); g_fail = 1; } printf(__VA_ARGS__); printf("\n"); } while (0)

#define PB 4096
static uint8_t g_plane[2][PB];
typedef struct {
    int dq_ret;                         /* what dq returns when no queued answer is left */
    unsigned dq_idx[4], dq_n, dq_pos;   /* queued answers: OK with these indexes */
    int q_count[2];
} fake_t;

static int f_dq(void *ctx, unsigned *idx)
{
    fake_t *f = ctx;
    if (f->dq_pos < f->dq_n) { *idx = f->dq_idx[f->dq_pos++]; return TD_DQ_OK; }
    return f->dq_ret;
}
static int f_q(void *ctx, unsigned idx) { fake_t *f = ctx; f->q_count[idx]++; return 0; }
static const uint8_t *f_buf(void *ctx, unsigned idx) { (void)ctx; return idx < 2 ? g_plane[idx] : NULL; }

static void mk(td_src_t *s, fake_t *f)
{
    td_ops_t o = { f_dq, f_q, f_buf, f, 2 };
    memset(f, 0, sizeof *f);
    f->dq_ret = TD_DQ_EMPTY;
    memset(g_plane, 7, sizeof g_plane);
    td_src_init(s, &o, PB);
}

static void feed(fake_t *f, unsigned a) { f->dq_idx[0] = a; f->dq_n = 1; f->dq_pos = 0; }

int main(void)
{
    td_src_t s;
    fake_t f;
    const uint8_t *y = NULL;
    int i;

    /* DQBUF answers at once: mode dqbuf, the dequeued buffer is the plane, it goes back at the next call */
    mk(&s, &f);
    CHECK(!strcmp(td_src_mode_name(&s), "none"), "before the first call the mode is none");
    feed(&f, 1);
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[1] && !strcmp(td_src_mode_name(&s), "dqbuf"), "first DQBUF ok: dqbuf, plane = buffer 1");
    CHECK(f.q_count[1] == 0, "the buffer is held while the caller reads it (not requeued yet)");
    CHECK(td_src_get(&s, &y) == -1 && f.q_count[1] == 1, "next call: requeued, nothing new -> no plane");
    for (i = 0; i < 100; i++) td_src_get(&s, &y);
    CHECK(!strcmp(td_src_mode_name(&s), "dqbuf") && f.q_count[1] == 1, "dqbuf is final: empty answers never fall back once it has worked, nothing requeued twice");

    /* two frames ready: the newest wins, the older goes straight back */
    mk(&s, &f);
    f.dq_idx[0] = 0; f.dq_idx[1] = 1; f.dq_n = 2; f.dq_pos = 0;
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[1] && f.q_count[0] == 1 && f.q_count[1] == 0, "two ready: the newest is read, the older requeued at once");

    /* never answers: peek after TD_SRC_TRIES failures, not before */
    mk(&s, &f);
    for (i = 0; i < TD_SRC_TRIES - 1; i++) td_src_get(&s, &y);
    CHECK(!strcmp(td_src_mode_name(&s), "none"), "still undecided one try before the limit");
    td_src_get(&s, &y);
    CHECK(!strcmp(td_src_mode_name(&s), "peek"), "after %d empty tries: peek", TD_SRC_TRIES);

    /* a hard error falls back after the same count, not at the first one */
    mk(&s, &f);
    f.dq_ret = TD_DQ_ERROR;
    for (i = 0; i < TD_SRC_TRIES - 1; i++) td_src_get(&s, &y);
    CHECK(!strcmp(td_src_mode_name(&s), "none"), "errors: undecided before the limit");
    td_src_get(&s, &y);
    CHECK(!strcmp(td_src_mode_name(&s), "peek"), "errors: peek at the limit");

    /* empty tries then an answer on the last one: dqbuf */
    mk(&s, &f);
    for (i = 0; i < TD_SRC_TRIES - 1; i++) td_src_get(&s, &y);
    feed(&f, 0);
    CHECK(td_src_get(&s, &y) == 0 && !strcmp(td_src_mode_name(&s), "dqbuf"), "an answer on the last try still gives dqbuf");

    /* peek: both buffers looked at, the one that changed last is returned, buffer 0 first */
    mk(&s, &f);
    for (i = 0; i < TD_SRC_TRIES; i++) td_src_get(&s, &y);
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[0], "peek: nothing changed: buffer 0");
    memset(g_plane[1], 55, PB);
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[1], "peek: buffer 1 changed: buffer 1");
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[1], "peek: nothing changed since: stays on buffer 1");
    memset(g_plane[0], 66, PB);
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[0], "peek: buffer 0 changed: back to buffer 0");
    memset(g_plane[0], 11, PB); memset(g_plane[1], 22, PB);
    CHECK(td_src_get(&s, &y) == 0 && y == g_plane[1], "peek: both changed since the last look: the one not read last");
    CHECK(f.q_count[0] == 0 && f.q_count[1] == 0, "peek never queues");

    CHECK(td_plane_hash(g_plane[0], PB) == td_plane_hash(g_plane[0], PB) && td_plane_hash(g_plane[0], PB) != td_plane_hash(g_plane[1], PB), "the plane hash: equal planes equal, different planes differ");
    return g_fail;
}
