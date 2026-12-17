#include "release_version.h"

#include <fcntl.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

int akam_version_parse(const char *buf, size_t len, char *out, size_t cap)
{
    size_t n = 0, i;

    if (cap) out[0] = '\0';
    if (!buf || !out || cap < AKAM_VERSION_MAX + 1) return -1;
    while (n < len && ((buf[n] >= 'A' && buf[n] <= 'Z') || (buf[n] >= 'a' && buf[n] <= 'z') || (buf[n] >= '0' && buf[n] <= '9') ||
                       buf[n] == '.' || buf[n] == '_' || buf[n] == '+' || buf[n] == '-'))
        n++;
    if (n == 0 || n > AKAM_VERSION_MAX) return -1;
    for (i = n; i < len; i++) { /* only trailing blanks and ONE final line end may follow */
        if (buf[i] == ' ' || buf[i] == '\t' || buf[i] == '\r') continue;
        if (buf[i] == '\n') {
            for (i++; i < len; i++)
                if (buf[i] != ' ' && buf[i] != '\t' && buf[i] != '\r' && buf[i] != '\n') return -1;
            break;
        }
        return -1;
    }
    memcpy(out, buf, n);
    out[n] = '\0';
    return 0;
}

int akam_version_read(const char *path, char *out, size_t cap)
{
    char buf[257];
    struct stat st;
    ssize_t r;
    int fd;

    if (cap) out[0] = '\0';
    if (!path || !path[0]) return -1;
    fd = open(path, O_RDONLY | O_NOCTTY | O_CLOEXEC);
    if (fd < 0) return -1;
    if (fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) {
        close(fd);
        return -1;
    }
    r = read(fd, buf, sizeof buf);
    close(fd);
    if (r <= 0 || r > 256) return -1;
    return akam_version_parse(buf, (size_t)r, out, cap);
}

static char g_ver[AKAM_VERSION_MAX + 1];
static const char *g_ver_default;
static pthread_once_t g_ver_once = PTHREAD_ONCE_INIT;

static void ver_load(void)
{
    const char *env = getenv(AKAM_VERSION_ENV);
    /* a named file is authoritative: a bad one is "unknown", never another file's number */
    const char *path = (env && env[0]) ? env : g_ver_default;
    if (akam_version_read(path, g_ver, sizeof g_ver) != 0) strcpy(g_ver, AKAM_VERSION_UNKNOWN);
}

/* Read once, whichever thread asks first (API, MQTT, ONVIF, control port start in parallel). Every caller of one
 * program passes the same default path. */
const char *akam_release_version_from(const char *default_path)
{
    if (!g_ver_default) g_ver_default = default_path;
    pthread_once(&g_ver_once, ver_load);
    return g_ver;
}
