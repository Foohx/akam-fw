#pragma once
/* Where the 1080p motion detection gets its small luma plane (vi.c wires it to the TD channel). Two modes, chosen at run time:
 *   dqbuf: the proper V4L2 way. The latest finished buffer is DEQUEUED, read in place, and QUEUED back at the next call, so the driver always has a buffer to write into
 *          and a refreshed plane is guaranteed by the driver's own bookkeeping.
 *   peek : the buffers are read where they are (the "direct DMA peek" of the sub channel snapshot) because DQBUF never answered. Both buffers are looked at (sampled hash)
 *          and the one that changed last is returned.
 * The choice: the first TD_SRC_TRIES calls try DQBUF; the first one that succeeds sets dqbuf for good, TD_SRC_TRIES failures in a row (nothing ready, or a hard error) set peek.
 * The module is portable; the ioctls and the mapping are behind `td_ops_t` (the host tests give their own). Called from one thread only. */
#include <stddef.h>
#include <stdint.h>

#define TD_SRC_TRIES 25     /* about 5 s at the detection rate */
#define TD_SRC_MAX_BUF 4

enum { TD_SRC_NONE = 0, TD_SRC_DQBUF = 1, TD_SRC_PEEK = 2 };

#define TD_DQ_OK 0
#define TD_DQ_EMPTY (-1)    /* nothing ready (EAGAIN, poll says no) */
#define TD_DQ_ERROR (-2)    /* the driver refuses (any other errno) */

typedef struct {
    int (*dq)(void *ctx, unsigned *idx);        /* TD_DQ_* ; on OK the index of the dequeued buffer */
    int (*q)(void *ctx, unsigned idx);          /* give a buffer back to the driver; 0 or -1 */
    const uint8_t *(*buf)(void *ctx, unsigned idx);  /* the mapped plane of a buffer, NULL if not mapped */
    void *ctx;
    unsigned nbuf;                              /* 1..TD_SRC_MAX_BUF */
} td_ops_t;

typedef struct {
    td_ops_t ops;
    int mode;                   /* TD_SRC_* */
    unsigned fails;
    int held;                   /* dqbuf: the buffer the caller reads, -1 none */
    int last;                   /* peek: the buffer that changed last */
    uint32_t hash[TD_SRC_MAX_BUF];
    unsigned plane_bytes;       /* sampled for the hashes */
} td_src_t;

void td_src_init(td_src_t *s, const td_ops_t *ops, unsigned plane_bytes);
/* 0 and the plane (valid until the next call), or -1 when there is no new plane. */
int td_src_get(td_src_t *s, const uint8_t **y);
const char *td_src_mode_name(const td_src_t *s);   /* "dqbuf", "peek" or "none" (not decided yet) */
/* A cheap hash of a plane (about 1000 samples across it): equal planes always hash equal, a plane that differs almost always does not. */
uint32_t td_plane_hash(const uint8_t *p, size_t n);
