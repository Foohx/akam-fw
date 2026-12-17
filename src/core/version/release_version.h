/* release_version.h -- the release number of the running firmware (X.Y.Z, or a dev stamp), read once from the text file the
 * image or kit build ships next to the program (one line, from the kit's akam_version). It is NOT compiled into the binary:
 * the binaries are checked byte for byte against goldens, and a release bumps the number. */
#ifndef AKAM_RELEASE_VERSION_H
#define AKAM_RELEASE_VERSION_H
#include <stddef.h>

#define AKAM_VERSION_MAX 63            /* longest version string (without the NUL) */
#define AKAM_VERSION_UNKNOWN "unknown" /* reported when the file is missing or invalid */
#define AKAM_VERSION_ENV "AKAM_VERSION_FILE"

/* Parse the content of a VERSION file: one token of A-Z a-z 0-9 . _ + - (1..AKAM_VERSION_MAX bytes), followed by optional
 * whitespace and a final newline. 0 and out filled, -1 when empty, too long, with a bad character or a second line
 * (out is then ""). cap must be at least AKAM_VERSION_MAX + 1. */
int akam_version_parse(const char *buf, size_t len, char *out, size_t cap);

/* Read and parse a file: 0 and out filled, -1 when it cannot be read, is not a regular file, is over 256 bytes or does not parse. */
int akam_version_read(const char *path, char *out, size_t cap);

/* The release version, read once (the first call): the file named by $AKAM_VERSION_FILE (the supervisor of the card sets it),
 * else default_path. AKAM_VERSION_UNKNOWN when there is no valid file. Never NULL. */
const char *akam_release_version_from(const char *default_path);

#endif
