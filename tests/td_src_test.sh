#!/usr/bin/env bash
# Host test of the TD plane source of the 1080p motion detection (platforms/anyka-ak3918/td_src.c): DQBUF / peek selection and fallback on a fake driver. ASan + UBSan.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
CC=${HOST_CC:-cc}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

"$CC" -std=gnu99 -Wall -Wextra -Werror -fsanitize=address,undefined -I"$REPO/platforms/anyka-ak3918" \
    -o "$WORK/td_src_test" "$REPO/tests/native/td_src_test.c" "$REPO/platforms/anyka-ak3918/td_src.c"
"$WORK/td_src_test"
