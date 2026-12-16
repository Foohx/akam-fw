#pragma once
#include <stdint.h>

/* Configure VI channel 0 attributes (done_mode, slice_num, block_num, crop,
 * resolution, buf_size). Must be called BEFORE vi_start_capture(). */
int vi_set_channel_attr(void);

/* Start capture: REQBUFS → QUERYBUF+mmap → QBUF → STREAMON.
 * Starts the ISP pipeline and triggers b2i_pp_chn_init. */
int vi_start_capture(void);

/* Grab one 640×360 NV12 frame from the sub channel and write it to path.
 * Blocks up to 200ms for a frame. Call only after vi_start_capture().
 * Trigger via: kill -USR1 $(pidof akamd) (the kernel log filter, same exe, ignores SIGUSR1)
 * View on PC: ffplay -f rawvideo -video_size 640x360 -pixel_format nv12 <file> */
int vi_grab_sub_frame(const char *path);

/* The Y plane of the 320 x 180 TD channel for the motion detection (motion_hw.c): 0 and the plane in place (width, height, stride = width), -1 while the channel is not mapped
 * or there is no new frame. DQBUF when the driver answers (the buffer goes back at the next call), else the buffers read in place (td_src.h); no copy, read-only use. */
int vi_td_luma(const uint8_t **y, unsigned *w, unsigned *h, unsigned *stride);
/* "dqbuf", "peek" or "none" (not decided yet): where vi_td_luma gets its frames. */
const char *vi_td_src_mode(void);
