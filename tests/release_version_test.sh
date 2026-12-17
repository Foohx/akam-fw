#!/usr/bin/env bash
# Host test of the release version reader (src/core/version/release_version.c): the one-line VERSION file the image build
# ships, read once at start; valid, missing, garbage and too long files. Cases that need a fresh process (the default path,
# the environment override, the file changing after the first read) run the reader again as a child.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
# shellcheck source=tests/lib/paths.sh
. "$REPO/tests/lib/paths.sh"
CC=${HOST_CC:-cc}
WORK=$(mktemp -d "${TMPDIR:-/tmp}/akam-relver.XXXXXX")
trap 'rm -rf "$WORK"' EXIT

"$CC" -std=gnu99 -D_GNU_SOURCE -Wall -Wextra -Werror -fsanitize=address,undefined "${SHARED_INC[@]}" \
    -o "$WORK/release_version_test" "$REPO/tests/native/release_version_test.c" "$REPO/src/core/version/release_version.c"
"$WORK/release_version_test" "$WORK"

# the cached reader, one process per case
cat >"$WORK/cached.c" <<'C'
#include <stdio.h>
#include "release_version.h"
int main(int argc, char **argv) { puts(akam_release_version_from(argc > 1 ? argv[1] : NULL)); return 0; }
C
"$CC" -std=gnu99 -Wall -Wextra -Werror "${SHARED_INC[@]}" -o "$WORK/cached" "$WORK/cached.c" "$REPO/src/core/version/release_version.c"
fails=0
want() { # <what> <expected> <env file or -> <default path or ->
    local got
    got=$(env -u AKAM_VERSION_FILE ${3:+AKAM_VERSION_FILE="$3"} "$WORK/cached" ${4:+"$4"})
    if [ "$got" = "$2" ]; then echo "  ok   - $1"; else echo "  FAIL - $1: got '$got', want '$2'"; fails=$((fails + 1)); fi
}
printf '0.2.0\n' >"$WORK/good"
printf '9.9.9\n' >"$WORK/other"
printf 'bad version\n' >"$WORK/bad"
want "default path" 0.2.0 "" "$WORK/good"
want "no file at the default path: unknown" unknown "" "$WORK/nope"
want "no path at all: unknown" unknown "" ""
want "garbage at the default path: unknown" unknown "" "$WORK/bad"
want "the environment file wins over the default" 9.9.9 "$WORK/other" "$WORK/good"
want "a bad environment file is unknown, not the default" unknown "$WORK/bad" "$WORK/good"
want "a missing environment file is unknown, not the default" unknown "$WORK/nope" "$WORK/good"
[ "$fails" = 0 ] || exit 1
echo "release_version_test: all passed"
