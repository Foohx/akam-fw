#!/usr/bin/env bash
# The work files of tools/ci/local_check.sh stay in the repository's ignored .build/: TMPDIR defaults to .build/tmp and
# GIT_CEILING_DIRECTORIES holds .build, so the assistant's "folder inside the repository" guard does not fire on test folders.
# Group "lint".
set -uo pipefail
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
REPO=$(cd "$HERE/.." && pwd -P)
PASS=0
FAIL=0
ok() { PASS=$((PASS + 1)); echo "  ok   - $1"; }
ko() { FAIL=$((FAIL + 1)); echo "  FAIL - $1"; }
L=$REPO/tools/ci/local_check.sh

# shellcheck disable=SC2016  # a literal pattern, not an expansion
if grep -qF 'TMPDIR=${TMPDIR:-$REPO/.build/tmp}' "$L"; then ok "TMPDIR defaults to .build/tmp"; else ko "TMPDIR defaults to .build/tmp"; fi
if grep -q 'export GIT_CEILING_DIRECTORIES' "$L" && grep -q '/\.build"' "$L"; then ok "GIT_CEILING_DIRECTORIES holds .build"; else ko "GIT_CEILING_DIRECTORIES holds .build"; fi
# every mktemp of the check runs after TMPDIR is set
first_mk=$(grep -n 'mktemp' "$L" | head -n 1 | cut -d: -f1)
set_line=$(grep -n '^export TMPDIR' "$L" | head -n 1 | cut -d: -f1)
if [ -n "$set_line" ] && [ -n "$first_mk" ] && [ "$set_line" -lt "$first_mk" ]; then ok "TMPDIR is exported before the first mktemp"; else ko "TMPDIR is exported before the first mktemp"; fi
if git -C "$REPO" check-ignore -q .build/tmp/x; then ok ".build/ is git-ignored"; else ko ".build/ is git-ignored"; fi
echo "local_check_env: $PASS passed, $FAIL failed"
[ "$FAIL" -eq 0 ]
