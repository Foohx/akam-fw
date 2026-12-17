#!/usr/bin/env bash
# Host test of the IR LED of platforms/anyka-ak3918/ircut.c: LED class or GPIO 70, on a fake sysfs tree. No camera.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
CC=${HOST_CC:-cc}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

"$CC" -std=gnu99 -Wall -Wextra -Werror -fsanitize=address,undefined -pthread \
    -DIRCUT_SYSFS="\"$WORK/sys\"" -DIRCUT_RESET_FLAG="\"$WORK/reset_flag\"" \
    -I"$REPO/platforms/anyka-ak3918" \
    -o "$WORK/ircut_led_test" "$REPO/tests/native/ircut_led_test.c" "$REPO/platforms/anyka-ak3918/ircut.c"
"$WORK/ircut_led_test" 2>/dev/null | tee "$WORK/out"
grep -q ' 0 failed' "$WORK/out"
