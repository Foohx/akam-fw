/* Host test of src/core/version/release_version.c: the VERSION file the image build ships and the program reads once.
 * Build/run: tests/release_version_test.sh WORKDIR */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>
#include "release_version.h"

static int fails;
#define CHECK(cond, ...) do { if (cond) { printf("  ok   - "); printf(__VA_ARGS__); printf("\n"); } \
    else { printf("  FAIL - "); printf(__VA_ARGS__); printf("\n"); fails++; } } while (0)

static void put(const char *path, const void *b, size_t n)
{
    FILE *f = fopen(path, "wb");
    if (!f || fwrite(b, 1, n, f) != n || fclose(f) != 0) { perror(path); exit(2); }
}

static int parse(const char *s, char *out)
{
    return akam_version_parse(s, strlen(s), out, AKAM_VERSION_MAX + 1);
}

int main(int argc, char **argv)
{
    char out[AKAM_VERSION_MAX + 1], path[512], big[400];
    int i;

    if (argc < 2) { fprintf(stderr, "usage: release_version_test WORKDIR\n"); return 2; }

    /* parse: the accepted shapes */
    CHECK(parse("0.2.0\n", out) == 0 && !strcmp(out, "0.2.0"), "one line with its newline");
    CHECK(parse("0.2.0", out) == 0 && !strcmp(out, "0.2.0"), "no final newline");
    CHECK(parse("0.2.0\r\n", out) == 0 && !strcmp(out, "0.2.0"), "CRLF line end");
    CHECK(parse("0.2.0 \t\n\n", out) == 0 && !strcmp(out, "0.2.0"), "trailing blanks and blank lines");
    CHECK(parse("0.2.0-dev\n", out) == 0 && !strcmp(out, "0.2.0-dev"), "a dev kit version");
    CHECK(parse("40922c3-dirty\n", out) == 0 && !strcmp(out, "40922c3-dirty"), "a git describe stamp");
    CHECK(parse("1.2.3+build_4.x\n", out) == 0 && !strcmp(out, "1.2.3+build_4.x"), "every allowed punctuation");
    memset(big, 'a', AKAM_VERSION_MAX);
    big[AKAM_VERSION_MAX] = '\0';
    CHECK(parse(big, out) == 0 && strlen(out) == AKAM_VERSION_MAX, "the longest version (%d bytes)", AKAM_VERSION_MAX);

    /* parse: the refused ones (out is left empty) */
    CHECK(parse("", out) == -1 && !out[0], "empty");
    CHECK(parse("\n", out) == -1 && !out[0], "only a newline");
    CHECK(parse(" 0.2.0\n", out) == -1 && !out[0], "leading blank");
    big[AKAM_VERSION_MAX] = 'a';
    big[AKAM_VERSION_MAX + 1] = '\0';
    CHECK(parse(big, out) == -1 && !out[0], "one byte too long");
    CHECK(parse("0.2.0\n0.3.0\n", out) == -1 && !out[0], "a second line");
    CHECK(parse("0.2.0 x\n", out) == -1 && !out[0], "two words");
    CHECK(parse("0.2.0;rm\n", out) == -1 && !out[0], "shell metacharacter");
    CHECK(parse("0.2.\"0\n", out) == -1 && !out[0], "a quote (it would break JSON and XML)");
    CHECK(parse("v<1>\n", out) == -1 && !out[0], "markup characters");
    CHECK(parse("0.2\0.0\n", out) == 0 && !strcmp(out, "0.2"), "a NUL is a stop for the C string API");
    CHECK(akam_version_parse("0.2.0\0x", 7, out, sizeof out) == -1 && !out[0], "a NUL inside the data");
    CHECK(akam_version_parse("0.2.0\n", 6, out, 8) == -1, "a buffer smaller than the maximum is refused");
    CHECK(akam_version_parse(NULL, 0, out, sizeof out) == -1, "NULL input");

    /* read: files */
    snprintf(path, sizeof path, "%s/VERSION", argv[1]);
    put(path, "0.2.0\n", 6);
    CHECK(akam_version_read(path, out, sizeof out) == 0 && !strcmp(out, "0.2.0"), "a valid file");
    put(path, "", 0);
    CHECK(akam_version_read(path, out, sizeof out) == -1 && !out[0], "an empty file");
    put(path, "\x01\xff\xfe garbage\n", 12);
    CHECK(akam_version_read(path, out, sizeof out) == -1 && !out[0], "binary garbage");
    for (i = 0; i < (int)sizeof big; i++) big[i] = 'b';
    put(path, big, sizeof big);
    CHECK(akam_version_read(path, out, sizeof out) == -1 && !out[0], "a file over 256 bytes (no unbounded read)");
    snprintf(path, sizeof path, "%s/absent", argv[1]);
    CHECK(akam_version_read(path, out, sizeof out) == -1 && !out[0], "a missing file");
    snprintf(path, sizeof path, "%s", argv[1]);
    CHECK(akam_version_read(path, out, sizeof out) == -1 && !out[0], "a directory");
    CHECK(akam_version_read(NULL, out, sizeof out) == -1 && akam_version_read("", out, sizeof out) == -1, "no path");

    /* the cached reader: the named file wins over the default, a bad named file is unknown (never the default's number),
     * and the answer does not change afterwards (read once) */
    snprintf(path, sizeof path, "%s/def", argv[1]);
    put(path, "1.1.1\n", 6);
    {
        char env[512];
        snprintf(env, sizeof env, "%s/bad", argv[1]);
        put(env, "not a version!\n", 15);
        setenv(AKAM_VERSION_ENV, env, 1);
        CHECK(!strcmp(akam_release_version_from(path), AKAM_VERSION_UNKNOWN), "a bad file named by $%s: unknown, not the default's number", AKAM_VERSION_ENV);
        put(env, "2.2.2\n", 6);
        CHECK(!strcmp(akam_release_version_from(path), AKAM_VERSION_UNKNOWN), "read once: a later change is not seen");
    }
    return fails ? 1 : 0;
}
