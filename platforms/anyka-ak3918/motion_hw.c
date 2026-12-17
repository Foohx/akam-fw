/* The camera side of the 1080p motion detection (motion.h): where the small luma plane comes from and what changes the whole picture. The only file of the motion code
 * that touches the hardware: the host tests never link it (they give motion.c their own plane). */
#include <stdint.h>

#include "image_orient.h"
#include "ircut.h"
#include "motion.h"
#include "night.h"
#include "platform.h"
#include "vi.h"

/* The Y plane of the 320 x 180 NV12 TD channel (vi.c, td_src.c): dequeued from the driver when it answers, else read in place like the snapshot of the sub channel
 * (vi_grab_sub_frame). NOT verified on a camera: docs/porting/lsc-1080p/motion.md. */
static int td_luma(const uint8_t **y, unsigned *w, unsigned *h, unsigned *stride)
{
    return vi_td_luma(y, w, h, stride);
}

static const char *td_mode(void) { return vi_td_src_mode(); }

/* orientation bits and the night flag: any of them changes the picture as a whole */
static unsigned picture_signature(void)
{
    int flip = 0, mirror = 0;
    image_orient_get(&flip, &mirror);
    return (unsigned)(flip ? 1 : 0) | (unsigned)(mirror ? 2 : 0) | (night_is_night() ? 4u : 0u);
}

/* the IR light probe of night.c: the IR LEDs are dark for a moment, the filter stays in night position (so the signature does not change) */
static int probe_muted(void) { return ircut_ir_led_probing(); }

const ak1080_motion_hw_t ak1080_motion_hw_cam = { td_luma, picture_signature, td_mode, probe_muted };
