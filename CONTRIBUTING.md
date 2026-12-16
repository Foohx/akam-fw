# Contributing to Akam

Thank you for helping. Akam is a small personal project: please keep changes focused and tested.

## Licence and sign-off

- Contributions are under the [MIT licence](LICENSE) (inbound = outbound).
- Every commit of a contribution submitted by pull request needs a `Signed-off-by:` line (`git commit -s`), by a
  **human**, following the [Developer Certificate of Origin 1.1](https://developercertificate.org/). This also applies to changes written with
  AI assistance: the person who signs is responsible for them.

## What must never be committed

- vendor binaries, firmware images, dumps or backups of a camera;
- scripts or configuration files extracted from the stock firmware, decompiler output;
- captures of the stock firmware (`isp_blocks.bin`, `stock_audio.raw` and similar);
- third-party code without a compatible licence and an entry in
  [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md);
- personal data in fixtures: use the documentation addresses of RFC 5737 (`192.0.2.x`, `198.51.100.x`,
  `203.0.113.x`), no real names, Wi-Fi names, serial numbers or MAC addresses.

## Where code goes

`src/` is shared code only (core, net, api, features, hal: no vendor header, no device path, no model name), `platforms/<soc-family>/` holds the drivers and
process glue of one SoC family, `firmware/<model-id>/` only what is specific to one camera (model.mk, bindings, boot scripts, image builders; the model
sheet is `tools/release/models/<model-id>.txt`). That is the **target**. **Current state, honestly:** the 1080p model directory is close to it, the 2K one
is not: `firmware/lsc-rotatable-2k-ak3918av130/` still holds about 9 000 lines of feature code (`ptz.c`, `settings.c`, `track.c`, `scene.c`, `patrol.c`, `button_rt.c`,
`night_ctl.c`, `zones.c`, `vlive.c`, ...) next to its real camera facts (`hal.c`, `ptz_desc.c`, `pin.c`), and the 2K platform and that directory include each
other's headers, so a second camera on the 2K platform cannot yet be added without copying them. The planned split (pin and sensor facts into a model
descriptor, then the pure files to `src/features/` or `src/core/`, then `ptz`/`track`/`scene`/`settings` behind ops tables, each step gated by the 2K golden)
is described in [docs/hacking.md](docs/hacking.md#repository-layout). Do not add new feature logic to a model directory. A new camera or SoC adds a directory under `firmware/` or `platforms/`; see [docs/porting/TEMPLATE-new-camera.md](docs/porting/TEMPLATE-new-camera.md)
and [docs/hacking.md](docs/hacking.md#repository-layout). `tools/dev/path-map.txt` maps the old paths to the new ones for a branch cut before the move.

## Pull requests

- Open pull requests against **`dev`**, small and about one subject; for a large change, ask in an issue first. The title is a
  Conventional Commit (`feat(scope): ...`, `fix: ...`): it becomes the commit subject and the changelog line.
- The maintainer squash-merges on GitHub (the author keeps the credit), then brings the commit into his local `dev`
  (`git fetch && git cherry-pick origin/dev`) before the next push, so that it is not lost.
- The CI of a pull request builds kits and attaches them to the run. **Never flash one of them on a camera**: they are not
  attested and come from code that was not reviewed. Release kits come only from a release, checked with `./akam verify`.

## Checks

```bash
bash tools/build/bootstrap.sh       # once: pinned toolchain
tools/ci/local_check.sh             # shellcheck, all tests, hygiene (run only one at a time)
bash tests/readme_links_test.sh     # when you change documentation
make help                           # root Makefile: 1080p, 2k, test, check, repro, clean (wraps the scripts above)
```

Details: [hacking guide](docs/hacking.md#tests).

### CI

GitHub CI (`.github/workflows/ci.yml`) runs on pull requests and on pushes to `dev`, and runs the same code as
`local_check.sh`, one group at a time: `tools/ci/local_check.sh --only lint|shell|native|go|race`. `lint` always
runs; `shell`, `native` and `go` run only when the diff touches them (`tools/ci/changed_groups.sh`; a docs-only
change runs `lint` only). A pull request to `main` also builds the release assets (the 1080p kit, the 2K kit, the assistant binaries) and attaches them to the run. The 2K program links the camera's vendor libraries, which are not in the repository: CI links against stubs made from `platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt` (symbol names only) and the result must equal `tests/golden/rot2k_app.golden` byte for byte (`tools/ci/repro_check_rot2k.sh --stubs`). If `akamd` starts to use a vendor function that is not in the list, regenerate it with `make_symbol_list.sh` (needs your own libraries).
Releases are automatic: see [tools/release/README.md](tools/release/README.md). Write commits as
[Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `feat!:` ...): release-please computes the versions and
the changelogs from them, and a `dev` to `main` pull request is merged **without squash** so that each of them counts.

## Style

- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`...).
- Code, comments, documentation and commit messages are in **English**.
- Docs: plain, short sentences. Do not claim "validated" for something that was only compiled or host-tested
  ([status labels](specs/README.md#status-labels)).
- Behaviour changes need the matching update in [`specs/`](specs/README.md).
