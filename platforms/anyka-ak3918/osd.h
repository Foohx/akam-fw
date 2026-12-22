#pragma once
#include <stddef.h>

/* OSD timestamp + custom text (osd.c). Settings storage works in every build;
 * the hardware overlay needs AKAM_WITH_OSD_SDK (Anyka SDK libs, see Makefile). */
void osd_start(void); /* spawn the OSD thread (no-op log line without the SDK) */

int osd_get_enabled(void);
int osd_set_enabled(int en, int persist);
void osd_get_text(char *out, size_t cap);
int osd_set_text(const char *txt, int persist);
const char *osd_get_text_pos(void);
int osd_set_text_pos(const char *name, int persist);
const char *osd_get_tz(void);
int osd_set_tz(const char *name, int persist);
