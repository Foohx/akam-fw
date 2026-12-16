# Test fixtures

`app_fake/` is a SYNTHETIC stand-in for an extracted APP partition tree:
hand-written, no vendor content (no Tuya/Anyka files). It only mimics the file
layout (executables, a non-executable file, a symlink, boot-script shapes) so
build and patch tooling can be tested without a camera dump.

Note: `bin/` and `*.so*` match patterns in the repository `.gitignore`; the
fixture files are added with `git add -f` until the `!/tests/fixtures/**`
negation is in place.

`scene/*.gray` are 3840-byte raw 80x48 luma thumbnails (the size the app computes for the scene
check), SYNTHETIC: `scene/gen_scene_fixtures.py` draws them with a fixed seed (a procedural room: faint
plaster relief, a textured strip, a window with a mullion, a dark cloth, a lamp blob) and its output is
byte-identical on every run (`python3 -I tests/fixtures/scene/gen_scene_fixtures.py`). They contain nothing
from a real place. `wall_80x48.gray` is the flat-daylight view, `ptz_dusk_lamp_ref.gray` and
`ptz_dusk_now.gray` the same view at dusk (lamp on, then the window darker and the relief flattened),
`ptz_home_night_lamp.gray` the same view at night under a lamp. The scene unit test derives its shifted /
noisy / exposure-changed / vignetted / flattened variants from them.
