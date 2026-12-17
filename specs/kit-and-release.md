# Kit and release

Akam ships as a **kit** of its own files plus PC-side assistant binaries. The kit never contains a camera image or any
vendor content. The user's PC combines the kit with the user's own backup to build the image locally. This file covers the
kit, its checksums, how the installer verifies it, how the image is assembled from it, the release
pipeline, and the size budgets.

Status: **host-tested only**. No release is published yet. A kit built from a development tree is stamped
`kit_grade=test`.

There are two release families with independent versions and tags (both start at 0.1.0): the **firmware** (`firmware-vX.Y.Z`:
one kit per camera model, the source) and the **assistant** (`assistant-vX.Y.Z`: the six `akam` binaries). The bash wizard
ships with the source and follows the assistant version; the firmware version is recorded in every kit `MANIFEST.txt` and in
the image.

## 1. Kit contents

A kit is the tarball `akam-kit-<model>-X.Y.Z.tar.xz` for ONE camera model (`<model>` is the model id, see section 4; X.Y.Z is
the firmware version, plain semver, without a prefix; `get-kit` depends on that exact name). Its top directory is
`akam-kit-<model>-X.Y.Z`.

| Path in the kit | Content |
|---|---|
| `bin/akamd`, `bin/dropbearmulti`, `bin/flash_tool` | Stripped ARM binaries (static musl, built with the pinned Zig). Exactly these three |
| `overlay/` | Files copied into the APP tree: `sbin/akam_run.sh`, `sbin/akam_*.sh`, `local/_ht_process.ini`, links `bin/dropbear`, `bin/dropbearkey` |
| `patches/` | `patch_service_sh.sh`, `patch_ethernet_hostname.sh` (host tools run at image build time) |
| `scripts/flash/` | The tracked scripts of `tools/flash_scripts/` (flash and restore helpers) |
| `scripts/hwcheck/akam_hwcheck.sh` | The read-only hardware check |
| `licenses/` | `LICENSE.akam`, `THIRD_PARTY_NOTICES.md`, Dropbear, musl, Zig, SmolRTSP and its four dependencies |
| `supported_hardware.txt` | The registry entry of the kit's model (`tools/release/models/<model>.txt`): validated, reported and untested stock firmware fingerprints |
| `SOURCES.txt` | Source offer: repository, source commit, pinned third-party inputs and Dropbear patches with hashes |
| `MANIFEST.txt` | Build record (below) |
| `SHA256SUMS` | Inner list: every file except `MANIFEST.txt` |

Which Akam files go into the image is listed once, in `tools/release/image_files.txt` (`file <mode> <kit path> <image
path> <source>` and `link <target> <kit path> <image path>`). `tests/kit_test.sh` builds an image with
`build_image.sh` and fails if it disagrees with the list.

The kit build refuses forbidden content: any private key, `*_host_key*`, `id_rsa*`, `id_ed25519*`, `*.pem`, `*.squashfs`,
`*.img`, `*.ko`, or a squashfs magic (`hsqs`) in the scripts, overlay, patches or licences.

### MANIFEST.txt

`key=value` lines: `kit_format` (2), `kit_grade` (`release` or `test`), `akam_version` (the firmware version), `model` (the
camera model id), `source_commit`, `built_utc`, `deps_lock_sha256`, `zig_version`, `target` (`arm-linux-musleabi`),
`time64_gate=pass`, the gate tool hash and disassembler, `supported_hardware_sha256`, `supported_hardware` (counts per
status). `model` is required, appears exactly once, follows the model id rule of section 4, must equal the `model=` header of
`supported_hardware.txt` and gives the top directory name (`akam-kit-<model>-<akam_version>`).

`kit_format` is 2: format 1 (firmware 0.1.x) carried the camera program as `bin/ak_rtsp` (2K: `appfs/bin/akam2k_rtsp`, `akam2k_sntp`);
format 2 calls it `bin/akamd` (2K: `appfs/bin/akamd`, `akam-sntp`) and the image gets a compatibility link `bin/ak_rtsp -> akamd` for one
release. Old assistants and the old wizard refuse a format 2 kit ("use a matching version"); the current verifiers and assistant read
both. `model=` is required in every kit. Bump `KIT_FORMAT` in `make_kit.sh` and `make_kit_2k.sh` and `SUPPORTED_KIT_FORMATS` in
`verify_kit.sh` together when the layout changes incompatibly; installers accept only the formats listed in
`tools/wizard/kit_compat.txt` (and the assistant's own list). `kit_format` is the compatibility contract between an
installer and a kit; the model decides which camera a kit is for.

### The version the camera reports

The release number is not compiled into the camera program: the binaries are checked byte for byte against goldens
(`tests/golden/`), and a release changes the number. The image build writes the kit's `akam_version` as one line into a text file
next to the program (1080p: `/usr/local/akam/VERSION`, 2K image and card: `akam/bin/VERSION`), and `akamd` reads it once at start
(`src/core/version/release_version.c`: one token of `A-Z a-z 0-9 . _ + -`, 1 to 63 bytes). The file is what `fw.version`, the signed
API (`/info`, field `app`), ONVIF and MQTT report. A missing or invalid file is reported as `unknown`: the assistant then
does not know the version (it says so, skips the downgrade check against the camera and uses the version it recorded at the last
update). An image built before this change (0.1.x) has no file and reports its old build id or `0.1.0`. `fw.build` (control port,
1080p) keeps the build identity `b<build>-<git>`.

### Build gates

- `akamd`, `flash_tool` are rebuilt from clean; `dropbearmulti` is rebuilt with `tools/dropbear/build_dropbear.sh`.
- **time64 gate** (blocking): `tools/build/check_time32.sh --require-263` on `akamd` and `dropbearmulti`. If it fails no
  kit is written. See [architecture.md](architecture.md) section 8.
- The tree MUST be clean (no uncommitted and no untracked file) and on the commit to release. Anything else
  (`AKAM_KIT_ALLOW_DIRTY`, `--no-build`, a gate override) yields `kit_grade=test`.
- The tarball is reproducible for identical inputs: sorted names, fixed mtime from `SOURCE_DATE_EPOCH`, owner 0/0,
  `xz -9e -T1`. Two separate compilations of `akamd` are not byte-identical because it embeds a build number and
  timestamp.

## 2. Checksums, provenance

A release has **one** `SHA256SUMS` (sorted, `sha256sum` format) covering all its files. A firmware release lists every
model's kit, the source tarball and the licences; an assistant release lists the six binaries and their archives and the
licences. A single release cannot hold two files named `SHA256SUMS`, so the kit check looks up only the kit's own line.

- **No signature key.** Nothing is signed by a key kept by the maintainer. `SHA256SUMS` (checked by the assistant and by
  `verify_kit.sh`) proves the download is intact; it comes from the same place as the kit, so it does not prove who made it.
- **Provenance.** The release workflow attests every file it builds with `actions/attest-build-provenance` (GitHub signs a
  statement "this file was built by workflow W from commit C", no key to keep). Check it with
  `gh attestation verify FILE --repo OWNER/REPO`. The Rotatable 2K kit is built by CI like the 1080p one: its program links the
  camera's own vendor libraries, which cannot be in CI, so it is linked against stubs of them (names of the exported symbols
  only, `platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt`), and the build is refused unless every binary equals
  `tests/golden/rot2k_app.golden`, which was made with the real libraries (the proof that the stub link gives the same bytes).

## 3. Verification by the installer (`get-kit`, `verify_kit.sh`)

`get-kit` downloads `akam-kit-<model>-X.Y.Z.tar.xz` and `SHA256SUMS` from the GitHub release
`firmware-vX.Y.Z` (HTTPS only; `SHA256SUMS` is limited to 1 MiB), or uses `--kit FILE`. The model is the
camera's recorded model (or `--model`); without `--version` the newest firmware release that has a kit for it is used.
`verify_kit.sh` (bash 3.2 compatible; nothing from the kit is executed) then checks, for a tarball:

1. The tarball's sha256 matches its line in `SHA256SUMS`.
2. The archive is listed first (only regular files, directories and the two Dropbear links; names limited to
   `A-Z a-z 0-9 . _ + - /`; no absolute or `..` paths; no duplicates; sane modes and total size), then extracted into a
   private temporary directory, and checked as in directory mode. The tarball is copied there first, so what is hashed,
   listed and extracted is one and the same file.

Directory mode: the kit's own `SHA256SUMS` and `MANIFEST.txt` must agree with every file (content, mode, link target), with
nothing missing or extra; `kit_format` supported; one valid `model`, matching the archive directory and the `model=` header
of `supported_hardware.txt`; `time64_gate=pass`; `kit_grade=release` (`--allow-test-kit` otherwise);
`supported_hardware.txt` present. A directory is checked against no `SHA256SUMS`, so the assistant and `build_image.sh` need `--allow-dir` for it.

Options: `--sums FILE`, `--expect-sha256 HEX` (at least 8 hex
digits, cross-checked against the release notes), `--expect-model ID` (the kit must be for that camera model),
`--allow-test-kit`, `--extract-to DIR`. Exit: 0 verified, 1 failed, 2 usage or missing tool.

After the kit is verified, image assembly runs ([installer.md](installer.md) section 6): `firmware/lsc-indoor-1080p-ak3918/image/assemble_from_kit.sh`
calls `build_image.sh --kit`, which verifies the kit again, fingerprints the user's stock APP against
`supported_hardware.txt`, and installs the files of `image_files.txt`. In kit mode the machine-code time64 check is
replayed on the installed binaries when `gdb` exists (`--recheck-time64`); otherwise the MANIFEST and the hashes are
trusted.

## 4. Camera models and the supported hardware list

Each camera model has a file `tools/release/models/<model-id>.txt` (the registry; the old single file
`supported_hardware.txt` is now the entry of the kit's model, shipped inside the kit under that name). The **model id** is
the file name: lowercase `a-z`, `0-9` and single `-`, 3 to 40 characters, of the shape `<brand>-<form>-<resolution>-<soc>`
(today `lsc-indoor-1080p-ak3918`: LSC Smart Indoor 1080p, article `3215672.3`, Anyka AK3918AV130). It is stable for ever (it
is in the asset names and in every kit); a different board, SoC, partition table or stock firmware family gets a new id, the
same hardware under another article number keeps its id.

A model file has header lines `key=value` (`supported_hardware_format=1`, `model`, `name`, `articles`, `soc`, `flash`,
`layout`; a tool ignores keys it does not know), then one record per line, fields separated by `|`:

`status|device|soc|kernel|mtd_layout|app_squashfs|app_sha256|busybox`

| Status | Meaning |
|---|---|
| `validated` | An image built for this exact fingerprint was flashed and ran on real hardware (boot, SSH, RTSP, Telnet off) |
| `reported` | Someone else reported it working; not reproduced |
| `untested` | May or may not work; the tool warns and asks for an explicit yes |

Anything not listed is unknown and treated as `untested`. Today: one `validated` record (LSC Smart Indoor 1080p
`3215672.3`, kernel `4.4.302-cip94`, 8 partitions with `mtd7=APP 00500000`, squashfs xz block 131072 no BCJ, a recorded
stock APP sha256, BusyBox 1.30.1), one `untested` for the `3215672.2` boards, and a catch-all `untested` line.
The verdict is decided by the stock APP sha256; the kernel line only warns; the partition table must always match.
A model with no validated record gets no kit. A model missing from a newer firmware release simply does not see that
release: the assistant lists only the `firmware-v*` releases that carry `akam-kit-<model>-X.Y.Z.tar.xz` for the camera's
model.

## 5. Release pipeline

Everything is automatic and driven by the Conventional Commits (`feat:`, `fix:`, `feat!:` ...). Two components, each with its
own version, tag, CHANGELOG and release, both decided by [release-please](https://github.com/googleapis/release-please)
(`release-please-config.json`, `.release-please-manifest.json`):

| Component | Paths | Tag | Version file | Changelog |
|---|---|---|---|---|
| firmware | everything but `tools/assistant` (src, platforms, firmware, the image tooling) | `firmware-vX.Y.Z` | `tools/release/firmware_version` | `CHANGELOG.md` |
| assistant | `tools/assistant` | `assistant-vX.Y.Z` | `tools/assistant/version.txt` (the bash wizard `./akam` reads it) | `tools/assistant/CHANGELOG.md` |

A component is released only when a commit of its paths asks for it (`feat`, `fix`, a breaking change; `docs`, `test`, `chore`,
`ci` never release). The workflows:

- `.github/workflows/ci.yml`, on every pull request: the checks of the changed paths (job `changes`), and, for a pull request to
  `main`, `pr-firmware` and `pr-assistant` (reusable workflow `build-assets.yml`): the 1080p kit with its golden reproducibility
  check (`tests/golden/lsc-indoor-1080p-ak3918.sha256`), the 2K kit (linked against stubs of the vendor libraries, with its golden
  check `tests/golden/rot2k_app.golden`, `tools/ci/repro_check_rot2k.sh --stubs`), the six assistant binaries, attached to the run
  as artifacts.
- `.github/workflows/release.yml`, on every push to `main`: release-please opens (or updates) one release pull request per
  component that changed. Merging it creates the tag and a DRAFT release; the workflow then builds the assets from the tag
  (`make_release.sh <component>`), attests them and uploads them to the draft. The assistant release is published at once
  ("Latest"). The firmware release stays a draft, with every kit (the 2K one included) and `SHA256SUMS`, until the maintainer
  publishes it on GitHub after the hardware checks.
- `tools/release/build_kit_2k.sh`, called by `make_release.sh firmware`: fetches the pinned uClibc toolchain, builds the link stubs
  (`toolchain/make_stubs.sh`) from the symbol list, links `akamd` and the helpers, refuses unless they equal the golden, builds
  dropbear and the kit (`make_kit_2k.sh`) and checks it (`verify_kit.sh`). No vendor file is needed; the image of a camera
  (appfs with the user's own vendor libraries) is still assembled on the user's machine.

The compatibility between the two: the assistant downloads the newest firmware release it can use, not the same number. Two
rules, both checked by tests: the assistant refuses a kit whose `kit_format` it does not know (a newer firmware needing a newer
assistant: "update the assistant"), and it ignores firmware releases older than `MinFirmware` (`tools/assistant/internal/kit/compat.go`,
raised by hand when an old kit stops working with the new assistant; a test requires it not to exceed the firmware version
of the tree).

`make_release.sh <component>` refuses: a dirty tree, a version file that is not `X.Y.Z` and the build overrides
(`AKAM_ALLOW_ANY_GO`, `AKAM_STRIP`, `ZIG`, `AKAM_TARGETS`, ...). `--stamp S` builds a pull request (everything stamped `S`);
`--test` is a development run stamped `X.Y.Z-test` (`kit_grade=test`, `TEST_BUILD_NOT_PUBLISHABLE.txt`).

- *firmware*: runs `make_kit.sh --model <id>` for every native-app model of `tools/release/models/` and gathers
  (`gather_release.sh`) the kits, `akam-firmware-X.Y.Z-src.tar.gz` (`git archive`), `LICENSE`, `THIRD_PARTY_NOTICES.md` and
  `SHA256SUMS`; runs `verify_kit.sh` on every kit.
- *assistant*: runs `build_assistant.sh` and gathers the six binaries and archives
  (`akam-linux-amd64`, `akam-linux-arm64`, `akam-darwin-amd64`, `akam-darwin-arm64`, `akam-windows-amd64.exe`,
  `akam-windows-arm64.exe`; `.tar.gz` for Linux and macOS, `.zip` for Windows, holding `akam[.exe]`, `LICENSE`,
  `THIRD_PARTY_NOTICES.md`), `LICENSE`, `THIRD_PARTY_NOTICES.md` and `SHA256SUMS`.

Both check every line and refuse any camera image or dump (`*.squashfs`, `*.sqfs`, `*.bin`, `*.img`, `mtd*`). The release
notes are the release-please changelog entry. A published release is never modified: a problem means a new version. Never
attach a firmware image or a dump.

### Pinned toolchain

`tools/build/deps.lock` pins, with URL and SHA-256: Zig 0.14.1 (linux x86-64 and aarch64), SmolRTSP (commit
`8ae3b5115f7a`) and its four dependencies (Slice99, Metalang99, Datatype99, Interface99), Dropbear 2026.94 (tag commit
`28216cd9af82`), BusyBox for host-side camera-script tests, and the exact Go release `GO_VERSION` (1.27.4) used for the
assistant. `tools/build/bootstrap.sh` installs them into `tools/.toolchain/` (git-ignored). Release builds refuse any other
Go version.

### Assistant build

`tools/release/build_assistant.sh` calls `tools/assistant/build.sh flat` for the six targets with
`CGO_ENABLED=0 -trimpath -buildvcs=false -ldflags "-s -w -X main.version=..."` and never the test build tag. It checks that
no checkout or home path is embedded, records the flags, and writes archives with `mkarchive` (standard library only):
fixed mtime from `SOURCE_DATE_EPOCH` (default the commit date), owner 0/0, no names, sorted entries. Reproducibility:
two builds give the same `SHA256SUMS` (for a given Go release, since `compress/flate` output may change between releases).
Signing of Windows and macOS binaries is reserved (`AKAM_SIGN_WINDOWS`, `AKAM_SIGN_MACOS`) and not done. The release notes
label each platform `tested` or `untested`.

## 6. Size budgets

| Artifact | Budget | Notes |
|---|---|---|
| APP image | Exactly 5,242,880 bytes | The squashfs content is about 2.6 MB; the build fails when the image comes within one block of the limit (unless `AKAM_ALLOW_TIGHT=1`) |
| `akamd` stripped | About 0.33 MB | Features are measured: ONVIF +60 to 110 KB, MQTT about +39 KB (+23 KB without DNS), backchannel about +13 KB. A feature that costs more than twice its estimate, or 200 KB of RAM, stops for a decision |
| Stack protector | Costs +3.1 % on every object (+10.2 KB), over the 2 % budget; applied only to the objects that parse untrusted input (ONVIF, SOAP, HTTP, `rtsp_auth`, `control`): +1.06 % | `_FORTIFY_SOURCE`, RELRO and PIE do not apply to static non-PIE musl |
| RAM | Idle RSS and per-feature deltas are recorded per feature; video frame rate and bitrate must not change beyond measurement noise with all optional features idle | Not yet measured on a camera |
| Go assistant binary | 20 MiB hard, 16 MiB soft per target (raised from 12/11 MiB on 2026-11-23 by the maintainer: features outgrew it, 12 MiB left windows/amd64 46 KB of margin) | Measured 9.5 to 10.8 MiB with go1.27.3 (re-measure with the pinned Go); later features pushed windows/amd64 and darwin/amd64 past 11 MiB |
| Assistant archive | 8 MiB per target | Raised from 5 MiB with the binary budget (archives are about 0.42 of the binary: windows/amd64 5.2 MiB for a 12.5 MiB binary on 2026-12-16; 8 MiB corresponds to a 19 MiB binary) |
| Assistant start | Menu in under 100 ms (`help` under 50 ms); idle RSS under 40 MiB; `talk` under 5 % of one core | Start in about 2 ms measured on the first build |

`tools/assistant/build.sh sizes` checks the binary budget; `sizes --by-package [os/arch]` shows the largest packages. UPX is
not used.

## 7. Tests

`tests/kit_test.sh`, `release_test.sh`, `rot2k_stubs_test.sh` (the 2K link against stubs equals the golden), `build_from_kit_test.sh`, `build_firmware_test.sh`, `bootstrap_test.sh`,
`dropbear_patch_test.sh`, `time32_shim_test.sh`, `assistant_test.sh` (six targets, size, reproducibility on two targets),
`readme_links_test.sh`.
