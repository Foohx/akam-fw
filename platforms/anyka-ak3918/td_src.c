/* TD plane source of the 1080p motion detection, see td_src.h. */
#include "td_src.h"

#include <stdio.h>
#include <string.h>

uint32_t td_plane_hash(const uint8_t *p, size_t n)
{
    uint32_t h = 2166136261u;
    size_t step = n / 1000 | 1, i;   /* odd: does not line up with the rows */
    for (i = 0; i < n; i += step) h = (h ^ p[i]) * 16777619u;
    return h;
}

void td_src_init(td_src_t *s, const td_ops_t *ops, unsigned plane_bytes)
{
    memset(s, 0, sizeof *s);
    s->ops = *ops;
    if (s->ops.nbuf < 1) s->ops.nbuf = 1;
    if (s->ops.nbuf > TD_SRC_MAX_BUF) s->ops.nbuf = TD_SRC_MAX_BUF;
    s->mode = TD_SRC_NONE;
    s->held = -1;
    s->plane_bytes = plane_bytes;
}

const char *td_src_mode_name(const td_src_t *s)
{
    return s->mode == TD_SRC_DQBUF ? "dqbuf" : s->mode == TD_SRC_PEEK ? "peek" : "none";
}

static void to_peek(td_src_t *s, const char *why)
{
    unsigned i;
    s->mode = TD_SRC_PEEK;
    s->fails = 0;
    s->last = 0;
    for (i = 0; i < s->ops.nbuf; i++) {
        const uint8_t *b = s->ops.buf(s->ops.ctx, i);
        s->hash[i] = b ? td_plane_hash(b, s->plane_bytes) : 0;
    }
    printf("[motion] TD source: peek (%s)\n", why);
}

static int get_dq(td_src_t *s, const uint8_t **y)
{
    unsigned idx, again;
    int r = s->ops.dq(s->ops.ctx, &idx);
    if (r == TD_DQ_OK) {
        unsigned n;
        if (s->mode != TD_SRC_DQBUF) {
            s->mode = TD_SRC_DQBUF;
            printf("[motion] TD source: dqbuf\n");
        }
        s->fails = 0;
        /* the newest finished buffer wins: older ones go straight back */
        for (n = 0; n < s->ops.nbuf && s->ops.dq(s->ops.ctx, &again) == TD_DQ_OK; n++) {
            s->ops.q(s->ops.ctx, idx);
            idx = again;
        }
        s->held = (int)idx;
        *y = s->ops.buf(s->ops.ctx, idx);
        return *y ? 0 : -1;
    }
    if (r == TD_DQ_ERROR || s->mode == TD_SRC_NONE) {
        if (++s->fails >= TD_SRC_TRIES) to_peek(s, r == TD_DQ_ERROR ? "DQBUF refused" : "DQBUF never answered");
    }
    return -1;   /* dqbuf mode and nothing new: no plane this time */
}

static int get_peek(td_src_t *s, const uint8_t **y)
{
    unsigned i;
    int pick = -1;
    for (i = 0; i < s->ops.nbuf; i++) {
        const uint8_t *b = s->ops.buf(s->ops.ctx, i);
        uint32_t h;
        if (!b) continue;
        h = td_plane_hash(b, s->plane_bytes);
        if (h != s->hash[i]) {
            s->hash[i] = h;
            if (pick < 0 || (int)i != s->last) pick = (int)i;   /* both changed since the last look: the one that was not read last */
        }
    }
    if (pick >= 0) s->last = pick;
    *y = s->ops.buf(s->ops.ctx, (unsigned)s->last);
    return *y ? 0 : -1;
}

int td_src_get(td_src_t *s, const uint8_t **y)
{
    if (s->held >= 0) {
        s->ops.q(s->ops.ctx, (unsigned)s->held);
        s->held = -1;
    }
    return s->mode == TD_SRC_PEEK ? get_peek(s, y) : get_dq(s, y);
}
