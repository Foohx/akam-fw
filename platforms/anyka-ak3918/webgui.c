/* Web settings GUI (port 8080): one embedded page (webgui_page.h, generated
 * from webgui.html) and a tiny JSON API that proxies settings to the loopback
 * control port (127.0.0.1:8091) - the same registry the signed API and the
 * assistant use. The admin password is read once at startup from
 * /etc/config/akam/webui_pass (0600, one line, set over SSH); without it the
 * thread exits without listening. Plain HTTP: LAN/VPN only, like the
 * signed API. */
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <ctype.h>
#include <errno.h>
#include <netinet/in.h>
#include <poll.h>
#include <signal.h>
#include <pthread.h>
#include <stdbool.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/types.h>
#include <unistd.h>

#include "webgui_page.h" /* generated from webgui.html by the Makefile rule */

static const char *writable_keys[] = {
    "led.mode", "night.ir_led", "night.mode",
    "image.brightness", "image.contrast", "image.saturation", "image.sharpness",
    "image.denoise", "isp.wdr", "isp.nr2",
    "video0.kbps", "video0.fps", "video0.gop", "video0.min_qp", "video0.max_qp",
    "audio.out_volume", "audio.out_enable", "audio.talk_enable", "audio.mic_enable",
    "osd.enabled", "osd.text", "osd.text_position", "osd.tz", "motion.enabled", "motion.sensitivity",
};
#define N_WRITABLE (sizeof(writable_keys) / sizeof(writable_keys[0]))

static const char *state_keys[] = {
    "night.active", "motion.active", "motion.dir", "motion.heading", "motion.angle",
    "motion.dist", "motion.fps", "rtsp.clients", "video0.fps_x10", "video0.bitrate_kbps",
    "video0.cfg_pending", "net.wifi_rssi", "net.wifi_rate", "sys.cpu_pct", "sys.mem_avail_kb",
    "sys.uptime_s", "sys.time_set", "mqtt.state", "onvif.state", "led.state",
    "net.hostname", "net.ssid", "audio.out_state",
};
#define N_STATE (sizeof(state_keys) / sizeof(state_keys[0]))

static char g_pass[128] = "";
static const int g_port = 8080;

static void load_pass(void) {
    FILE *f = fopen("/etc/config/akam/webui_pass", "r");
    if (!f) return;
    if (fgets(g_pass, sizeof(g_pass), f)) {
        size_t n = strlen(g_pass);
        while (n && (g_pass[n - 1] == '\n' || g_pass[n - 1] == '\r' || g_pass[n - 1] == ' ')) g_pass[--n] = 0;
    }
    fclose(f);
}

/* ---------- small helpers ---------- */

static int send_all(int fd, const void *buf, size_t n) {
    const char *p = (const char *)buf;
    while (n > 0) {
        ssize_t w = send(fd, p, n, MSG_NOSIGNAL);
        if (w < 0) {
            if (errno == EINTR) continue;
            return -1;
        }
        p += w;
        n -= (size_t)w;
    }
    return 0;
}

static int ctl_connect(void) {
    int fd = socket(AF_INET, SOCK_STREAM, 0);
    if (fd < 0) return -1;
    struct sockaddr_in a;
    memset(&a, 0, sizeof(a));
    a.sin_family = AF_INET;
    a.sin_port = htons(8091);
    a.sin_addr.s_addr = htonl(INADDR_LOOPBACK);
    if (connect(fd, (struct sockaddr *)&a, sizeof(a)) < 0) {
        close(fd);
        return -1;
    }
    return fd;
}

/* Parse one reply line "key=value" into vals/found if key is wanted. Returns 1 if matched. */
static int match_kv(char *line, const char **keys, int n, char vals[][64], int *found, int *nfound) {
    char *eq = strchr(line, '=');
    if (!eq) return 0;
    size_t klen = (size_t)(eq - line);
    for (int i = 0; i < n; i++) {
        if (strlen(keys[i]) == klen && strncmp(line, keys[i], klen) == 0) {
            snprintf(vals[i], 64, "%s", eq + 1);
            if (!found[i]) { found[i] = 1; (*nfound)++; }
            return 1;
        }
    }
    return 0;
}

/* Batch GET against the control port. vals/found are per-key arrays of size n. */
static void ctl_get(const char **keys, int n, char vals[][64], int *found) {
    int fd = ctl_connect();
    if (fd < 0) return;
    char req[4096];
    size_t off = 0;
    for (int i = 0; i < n && off < sizeof(req) - 48; i++)
        off += (size_t)snprintf(req + off, sizeof(req) - off, "GET %s\n", keys[i]);
    if (send_all(fd, req, off) < 0) { close(fd); return; }

    char buf[16384];
    size_t len = 0;
    int nfound = 0;
    long deadline_ms = 2500;
    while (deadline_ms > 0 && nfound < n) {
        struct pollfd p = {fd, POLLIN, 0};
        int pr = poll(&p, 1, 250);
        if (pr < 0 && errno == EINTR) continue;
        if (pr <= 0) { deadline_ms -= 250; continue; }
        if (len >= sizeof(buf) - 1) break;
        ssize_t r = recv(fd, buf + len, sizeof(buf) - 1 - len, 0);
        if (r <= 0) break;
        len += (size_t)r;
        buf[len] = 0;
        /* process complete lines, keep remainder */
        char *start = buf;
        char *nl;
        while ((nl = strchr(start, '\n')) != NULL) {
            *nl = 0;
            char *l = start;
            size_t ll = strlen(l);
            if (ll && l[ll - 1] == '\r') l[ll - 1] = 0;
            if (strncmp(l, "LOG ", 4) != 0)
                match_kv(l, keys, n, vals, found, &nfound);
            start = nl + 1;
        }
        size_t used = (size_t)(start - buf);
        if (used) { memmove(buf, start, len - used); len -= used; buf[len] = 0; }
    }
    close(fd);
}

/* Single SET; reply (trimmed) copied to out. */
static void ctl_set(const char *key, const char *val, char *out, size_t outsz) {
    snprintf(out, outsz, "ERR no reply from camera");
    int fd = ctl_connect();
    if (fd < 0) { snprintf(out, outsz, "ERR dial control port"); return; }
    char req[128];
    int rn = snprintf(req, sizeof(req), "SET %s %s\n", key, val);
    if (send_all(fd, req, (size_t)rn) < 0) { close(fd); return; }
    char buf[1024];
    size_t len = 0;
    long deadline_ms = 2500;
    char kpre[80];
    snprintf(kpre, sizeof(kpre), "OK %s", key);
    while (deadline_ms > 0 && len < sizeof(buf) - 1) {
        struct pollfd p = {fd, POLLIN, 0};
        int pr = poll(&p, 1, 250);
        if (pr < 0 && errno == EINTR) continue;
        if (pr <= 0) { deadline_ms -= 250; continue; }
        ssize_t r = recv(fd, buf + len, sizeof(buf) - 1 - len, 0);
        if (r <= 0) break;
        len += (size_t)r;
        buf[len] = 0;
        char *start = buf;
        char *nl;
        while ((nl = strchr(start, '\n')) != NULL) {
            *nl = 0;
            char *l = start;
            size_t ll = strlen(l);
            if (ll && l[ll - 1] == '\r') l[ll - 1] = 0;
            if (strncmp(l, "LOG ", 4) != 0 && (strncmp(l, kpre, strlen(kpre)) == 0 || strncmp(l, "ERR", 3) == 0)) {
                snprintf(out, outsz, "%s", l);
                close(fd);
                return;
            }
            start = nl + 1;
        }
        size_t used = (size_t)(start - buf);
        if (used) { memmove(buf, start, len - used); len -= used; buf[len] = 0; }
    }
    close(fd);
}

static bool key_writable(const char *k) {
    for (size_t i = 0; i < N_WRITABLE; i++)
        if (strcmp(k, writable_keys[i]) == 0) return true;
    return false;
}

static bool value_ok(const char *v) {
    if (!*v) return false;
    for (const char *p = v; *p; p++) {
        char c = *p;
        if (!(isalnum((unsigned char)c) || c == ' ' || c == '.' || c == '_' || c == '-' || c == '/' || c == ':' || c == '+')) return false;
    }
    return true;
}

/* append JSON-escaped string (without quotes) to buf at *off */
static void json_escape(char *buf, size_t bufsz, size_t *off, const char *s) {
    for (const char *p = s; *p && *off < bufsz - 8; p++) {
        unsigned char c = (unsigned char)*p;
        if (c == '"' || c == '\\') { buf[(*off)++] = '\\'; buf[(*off)++] = (char)c; }
        else if (c == '\n' || c == '\r') buf[(*off)++] = ' ';
        else if (c < 0x20) *off += (size_t)snprintf(buf + *off, bufsz - *off, "\\u%04x", c);
        else buf[(*off)++] = (char)c;
    }
    buf[*off] = 0;
}

/* ---------- HTTP ---------- */

static bool send_response(int fd, int code, const char *ctype, const void *body, size_t bodylen) {
    const char *reason = code == 200 ? "OK" : code == 400 ? "Bad Request" : code == 401 ? "Unauthorized" : code == 404 ? "Not Found" : "Method Not Allowed";
    char head[512];
    int hn;
    if (code == 401)
        hn = snprintf(head, sizeof(head),
            "HTTP/1.1 401 Unauthorized\r\nContent-Type: text/plain\r\nWWW-Authenticate: Basic realm=\"akam\"\r\nContent-Length: 13\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n");
    else
        hn = snprintf(head, sizeof(head),
            "HTTP/1.1 %d %s\r\nContent-Type: %s\r\nContent-Length: %zu\r\nCache-Control: no-store\r\nConnection: close\r\n\r\n",
            code, reason, ctype, bodylen);
    if (send_all(fd, head, (size_t)hn) < 0) return false;
    if (code == 401) return send_all(fd, "unauthorized\n", 13) == 0;
    return send_all(fd, body, bodylen) == 0;
}

static void b64_decode(const char *in, size_t inlen, char *out, size_t outsz) {
    static const char tbl[] = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    size_t o = 0;
    int val = 0, bits = 0;
    for (size_t i = 0; i < inlen; i++) {
        char c = in[i];
        if (c == '=') break;
        const char *p = strchr(tbl, c);
        if (!p) continue;
        val = (val << 6) | (int)(p - tbl);
        bits += 6;
        if (bits >= 8) {
            bits -= 8;
            if (o + 1 < outsz) out[o++] = (char)((val >> bits) & 0xff);
        }
    }
    out[o] = 0;
}

static bool authed(const char *headers) {
    if (!*g_pass) return false; /* fail closed; load_pass is checked at start too */
    const char *a = strcasestr(headers, "\r\nAuthorization: Basic ");
    if (!a) a = strcasestr(headers, "\nAuthorization: Basic ");
    if (!a) return false;
    a = strstr(a, "Basic ") + 6;
    char tok[256];
    size_t i = 0;
    while (a[i] && a[i] != '\r' && a[i] != '\n' && a[i] != ' ' && i < sizeof(tok) - 1) { tok[i] = a[i]; i++; }
    tok[i] = 0;
    char dec[256];
    b64_decode(tok, strlen(tok), dec, sizeof(dec));
    char want[160];
    snprintf(want, sizeof(want), "admin:%s", g_pass);
    size_t la = strlen(dec), lb = strlen(want);
    if (la != lb) return false;
    return memcmp(dec, want, la) == 0;
}

static void json_section(char *buf, size_t bufsz, size_t *off, const char **keys, int n, bool first) {
    char vals[32][64];
    int found[32];
    memset(vals, 0, sizeof(vals));
    memset(found, 0, sizeof(found));
    ctl_get(keys, n, vals, found);
    bool comma = !first;
    for (int i = 0; i < n; i++) {
        if (!found[i]) continue;
        if (comma) buf[(*off)++] = ',';
        comma = true;
        *off += (size_t)snprintf(buf + *off, bufsz - *off, "\"%s\":\"", keys[i]);
        json_escape(buf, bufsz, off, vals[i]);
        buf[(*off)++] = '"';
        buf[*off] = 0;
    }
}

static void handle_state(int fd) {
    static char body[32768];
    size_t off = 0;
    off += (size_t)snprintf(body + off, sizeof(body) - off, "{\"settings\":{");
    json_section(body, sizeof(body), &off, writable_keys, (int)N_WRITABLE, true);
    off += (size_t)snprintf(body + off, sizeof(body) - off, "},\"state\":{");
    json_section(body, sizeof(body), &off, state_keys, (int)N_STATE, true);
    off += (size_t)snprintf(body + off, sizeof(body) - off, "}}");
    send_response(fd, 200, "application/json", body, off);
}

/* extract a JSON string value for `name` from body; minimal parser for our own page */
static bool json_get_str(const char *body, const char *name, char *out, size_t outsz) {
    char pat[32];
    snprintf(pat, sizeof(pat), "\"%s\"", name);
    const char *p = strstr(body, pat);
    if (!p) return false;
    p = strchr(p + strlen(pat), ':');
    if (!p) return false;
    p++;
    while (*p == ' ' || *p == '\t') p++;
    if (*p == '"') {
        p++;
        size_t o = 0;
        while (*p && *p != '"' && o + 1 < outsz) {
            if (*p == '\\' && p[1]) p++;
            out[o++] = *p++;
        }
        out[o] = 0;
        return true;
    }
    /* bare token (number/bool) */
    size_t o = 0;
    while (*p && *p != ',' && *p != '}' && *p != ' ' && *p != '\n' && *p != '\r' && o + 1 < outsz) out[o++] = *p++;
    out[o] = 0;
    return o > 0;
}

static void handle_set(int fd, const char *body) {
    char key[64] = "", val[64] = "";
    if (!json_get_str(body, "key", key, sizeof(key)) || !json_get_str(body, "value", val, sizeof(val)) ||
        !key_writable(key) || !value_ok(val)) {
        send_response(fd, 400, "text/plain", "bad request\n", 12);
        return;
    }
    char reply[256];
    ctl_set(key, val, reply, sizeof(reply));
    static char resp[1024];
    size_t off = 0;
    off += (size_t)snprintf(resp + off, sizeof(resp) - off, "{\"key\":\"");
    json_escape(resp, sizeof(resp), &off, key);
    off += (size_t)snprintf(resp + off, sizeof(resp) - off, "\",\"value\":\"");
    json_escape(resp, sizeof(resp), &off, val);
    off += (size_t)snprintf(resp + off, sizeof(resp) - off, "\",\"reply\":\"");
    json_escape(resp, sizeof(resp), &off, reply);
    off += (size_t)snprintf(resp + off, sizeof(resp) - off, "\"}");
    send_response(fd, 200, "application/json", resp, off);
}

static void handle_conn(int fd) {
    struct timeval tv = {5, 0};
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv));
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv));

    static char buf[16384];
    memset(buf, 0, sizeof(buf));
    size_t len = 0;
    long clen = 0;
    char *hdr_end = NULL;
    while (len < sizeof(buf) - 1) {
        hdr_end = strstr(buf, "\r\n\r\n");
        if (hdr_end) break;
        ssize_t r = recv(fd, buf + len, sizeof(buf) - 1 - len, 0);
        if (r <= 0) return;
        len += (size_t)r;
        buf[len] = 0;
    }
    if (!hdr_end) return;
    buf[len] = 0;

    char method[16] = "", path[128] = "";
    sscanf(buf, "%15s %127s", method, path);

    const char *cl = strcasestr(buf, "\r\nContent-Length:");
    if (cl) clen = atol(cl + 17);
    size_t hlen = (size_t)(hdr_end + 4 - buf);
    while ((long)(len - hlen) < clen && len < sizeof(buf) - 1) {
        ssize_t r = recv(fd, buf + len, sizeof(buf) - 1 - len, 0);
        if (r <= 0) break;
        len += (size_t)r;
        buf[len] = 0;
    }
    char *body = buf + hlen;
    if (clen > 0 && (size_t)clen < sizeof(buf) - hlen) body[clen] = 0;

    if (strcmp(path, "/healthz") == 0) {
        send_response(fd, 200, "text/plain", "ok", 2);
        return;
    }
    if (!authed(buf)) {
        send_response(fd, 401, "text/plain", NULL, 0);
        return;
    }
    if (strcmp(path, "/") == 0 && strcmp(method, "GET") == 0) {
        send_response(fd, 200, "text/html; charset=utf-8", index_html, index_html_len);
    } else if (strcmp(path, "/api/state") == 0 && strcmp(method, "GET") == 0) {
        handle_state(fd);
    } else if (strcmp(path, "/api/set") == 0 && strcmp(method, "POST") == 0) {
        handle_set(fd, body);
    } else if (path[0] == '/' && (strcmp(path, "/api/state") == 0 || strcmp(path, "/api/set") == 0)) {
        send_response(fd, 405, "text/plain", "method not allowed\n", 19);
    } else {
        send_response(fd, 404, "text/plain", "not found\n", 10);
    }
}

static void *webgui_loop(void *arg) {
    (void)arg;
    signal(SIGPIPE, SIG_IGN);
    load_pass();
    if (!*g_pass) {
        fprintf(stderr, "[akamd] webgui: no password in /etc/config/akam/webui_pass, not listening\n");
        fflush(stderr);
        return NULL;
    }

    int s = socket(AF_INET, SOCK_STREAM, 0);
    if (s < 0) { perror("socket"); return NULL; }
    int one = 1;
    setsockopt(s, SOL_SOCKET, SO_REUSEADDR, &one, sizeof(one));
    struct sockaddr_in a;
    memset(&a, 0, sizeof(a));
    a.sin_family = AF_INET;
    a.sin_port = htons((unsigned short)g_port);
    a.sin_addr.s_addr = htonl(INADDR_ANY);
    if (bind(s, (struct sockaddr *)&a, sizeof(a)) < 0) { perror("bind"); return NULL; }
    if (listen(s, 8) < 0) { perror("listen"); return NULL; }
    fprintf(stderr, "[akamd] webgui listening on port %d\n", g_port);
    fflush(stderr);
    for (;;) {
        int c = accept(s, NULL, NULL);
        if (c < 0) {
            if (errno == EINTR) continue;
            continue;
        }
        handle_conn(c);
        close(c);
    }
    return NULL;
}

void webgui_start(void) {
    pthread_t th;
    if (pthread_create(&th, NULL, webgui_loop, NULL) == 0)
        pthread_detach(th);
    printf("[akamd] web gui thread spawned\n");
    fflush(stdout);
}
