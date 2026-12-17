#!/usr/bin/env bash
# Host test of the 1080p motion detection against the IR light probe of night.c (issue #17): the real motion.c / motion_grid.c on a fake plane. No camera.
set -euo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd)
# shellcheck source=tests/lib/paths.sh
# shellcheck source=tests/lib/paths.sh
. "$REPO/tests/lib/paths.sh"
CC=${HOST_CC:-cc}
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

"$CC" -std=gnu99 -Wall -Wextra -Werror -fsanitize=address,undefined -pthread \
 -I"$REPO/platforms/anyka-ak3918" "${SHARED_INC[@]}" \
    -o "$WORK/ak1080_motion_probe_test" \
    "$REPO/tests/native/ak1080_motion_probe_test.c" "$REPO/platforms/anyka-ak3918/motion.c" "$REPO/platforms/anyka-ak3918/td_src.c" \
    "$REPO/src/features/motion/motion_grid.c" "$REPO/src/core/cfg_file.c"
"$WORK/ak1080_motion_probe_test"
# the camera HAL wires the probe into the detector, and ircut.c answers it
grep -q 'probe_muted' "$REPO/platforms/anyka-ak3918/motion_hw.c" || { echo "FAIL motion_hw.c does not mute the detector during the probe"; exit 1; }
echo "ok   motion_hw.c mutes the detector during the IR light probe"
