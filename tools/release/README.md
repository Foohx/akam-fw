# Release: how it works

Releases are automatic and not signed. Commits are Conventional Commits, [release-please](https://github.com/googleapis/release-please)
computes the versions and the changelogs, GitHub Actions builds and uploads the assets.

| | Firmware | Assistant |
|---|---|---|
| Paths | everything but `tools/assistant` | `tools/assistant` |
| Tag | `firmware-vX.Y.Z` | `assistant-vX.Y.Z` |
| Version file | `tools/release/firmware_version` | `tools/assistant/version.txt` (`./akam` reads it too) |
| Changelog | `CHANGELOG.md` | `tools/assistant/CHANGELOG.md` |
| Assets | `akam-kit-<model>-X.Y.Z.tar.xz` (one per camera model), `akam-firmware-X.Y.Z-src.tar.gz`, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `SHA256SUMS` | the six binaries `akam-<os>-<arch>[.exe]` and their archives, `LICENSE`, `THIRD_PARTY_NOTICES.md`, `SHA256SUMS` |
| Built by | CI (every kit, 1080p and 2K, and the source) | CI |
| Attestation | every file CI builds (not `SHA256SUMS`) | every binary and archive |

A component is released only when a commit of its paths is a `feat`, a `fix` or a breaking change (`docs`, `test`, `chore`, `ci`,
`refactor` never release). Versions stay below 1.0.0 for now: a `feat` bumps the minor, a `fix` the patch, a breaking change the minor.

## The release, in three steps

1. **Merge `dev` into `main` with a pull request, with a merge commit** (the `main` ruleset accepts nothing else: no squash, no rebase;
   each commit is a Conventional Commit). On every pull request to
   `main`, CI builds the 1080p kit, the Rotatable 2K kit and the assistant binaries as a release would (stamped `X.Y.Z-pr.N`), checks the
   1080p `akamd` and the 2K `akamd` (linked against stubs) against their goldens (`tests/golden/`), and attaches the files to the run. Only the jobs of the changed paths run.
2. **Merge the release pull request(s)** that release-please opened (one per component that changed): the version bump and the
   changelog entry. Merging creates the tag and a draft release; `release.yml` builds the assets from the tag, attests them and
   uploads them. The assistant release is published at once. The firmware release stays a draft.
3. **For a firmware release only: publish the draft.** It already holds every kit (the 1080p and the Rotatable 2K one), the source
   tarball and `SHA256SUMS`, all attested. After the hardware checks below, publish it on GitHub (Releases, the draft, Publish).

Hardware checks (an image from each kit on one validated camera, `./akam verify`; the assistant binary against a camera) are
done by hand before step 3 for a firmware release, or before step 2 for a risky one: put what was really validated in
`docs/testing-status.md`. A published release is never modified: a problem means a new version.

## How CI builds the 2K kit with no vendor file

The Rotatable 2K program `akamd` links against shared libraries that exist only inside the camera (the vendor libraries of its stock
appfs, and its `libuClibc-1.0.31.so`). They are not redistributable, so they are not in the repository, and CI has no secret that
could hold them. The linker only needs their *interface*, so CI links against **stubs**: libraries with the same file names, the same
exported symbols (functions, data objects with their size, weak ones, the undefined references the real ones make) and no code and
no data of Anyka.

- `platforms/anyka-ak3918av130/toolchain/stubs/symbols.txt` is the versioned list: per library its file name and soname, then one
  line per symbol (kind, binding, visibility, size, name). Names and sizes only. It is made once from your real libraries by
  `platforms/anyka-ak3918av130/toolchain/make_symbol_list.sh` (run locally, only when `akamd` starts to use a vendor function that
  is not listed; the list covers every export of the 14 libraries the link uses, plus the camera libc).
- `platforms/anyka-ak3918av130/toolchain/make_stubs.sh OUT` builds the stubs from the list with the pinned uClibc toolchain.
- `tools/release/build_kit_2k.sh` (called by `make_release.sh firmware`) builds the stubs, links `akamd` and the helpers against them
  and **refuses unless every binary is byte for byte `tests/golden/rot2k_app.golden`**, a golden made with the real libraries; then
  it builds dropbear and the kit with `make_kit_2k.sh` and checks it with `verify_kit.sh`. `build-assets.yml` runs the same check
  first (`tools/ci/repro_check_rot2k.sh --stubs`), and `tests/rot2k_stubs_test.sh` runs it locally.
- When you have the real libraries, `repro_check_rot2k.sh --stubs` also checks the list is still what they export. The stripped
  `akamd` has the same sha256 whether it was linked against the real libraries or the stubs; only `BUILDINFO.txt` differs
  (`link_stubs=1`, and `camera_libc_sha256` is the stub's).

The image of a camera is not built in CI: your own appfs, with your own vendor libraries, is assembled on your machine
(`make 2k-appfs`, or the assistant) from the kit. `make 2k CAMERA_LIBC=...` (real libraries) and `make 2k-stubs` (no vendor file)
give the same `akamd`.

## Run a release again (assets only)

If the build or the upload failed after the tag exists, do not touch release-please: Actions, `release`, **Run workflow** (from `main`),
with `component` (`firmware` or `assistant`) and `tag` (`firmware-vX.Y.Z` or `assistant-vX.Y.Z`). The workflow first checks that the tag
exists, belongs to that component and has a release; then it rebuilds the assets from the tag, attests them (same permissions, same
attestation) and uploads them with `--clobber`. Nothing is tagged or bumped. A firmware release stays a draft; an assistant release
that is still a draft is published (and "Latest" is never moved to an older tag by a rerun).

## Commits pushed on `dev` (the squashed ones)

The history on `dev` is a series of squashed commits pushed from the local repository. release-please reads each one when `dev` is
merged into `main`, so the message has a format:

- the subject is a Conventional Commit (`feat(scope): ...`, `fix: ...`);
- the lines that must reach the changelog are `feat:` and `fix:` lines at the **end of the body, in column 0** (release-please takes
  each one as a changelog entry of that commit);
- a commit touches either `tools/assistant` only, or nothing of `tools/assistant`: never both, so a squashed push that changes both gives two commits;
- no `BEGIN_COMMIT_OVERRIDE` block in the pull request `dev` to `main`: it would replace the commit messages the changelogs are made
  from.

## First release

The first release of both components is **0.1.0**. Nothing is tagged on GitHub yet (a draft release has no tag), so the setup is:

- `.release-please-manifest.json` says `0.1.0` for both components. With no release and no tag found, release-please has no
  "last release" and would gather every commit in reach (about 840 on `main` before the 0.1.0 commit `3f9debd`).
- `"bootstrap-sha": "53cfda9551567245388f9a032f6034bcb63de8c5"` (top level of `release-please-config.json`, the last commit
  pushed to `dev` before the squashed 0.1.0 commits; history is never force-pushed) makes it stop at that commit: the first changelogs list only what came after it. The hand-written description of 0.1.0 as a whole stays in the
  "Before 0.1.0" sections of the changelogs, below the section release-please writes.
- `"release-as": "0.1.0"` on both packages fixes the version of the first release pull requests. release-please applies `release-as`
  as the next version whatever the current one (`BaseStrategy.buildNewVersion` returns it before any bump computation; its docs say
  the setting is used "even though it was already set in the last release"), so a manifest already at `0.1.0` still gives 0.1.0.
  This was read in the release-please sources and docs, not run: check the title of the first release pull requests (see below).

**Before the first release pull request (by hand, on GitHub):** delete the two old draft releases `firmware-v0.1.0` and
`assistant-v0.1.0` (Releases, the draft, Delete). A draft has no tag, but release-please may take a draft named like the new one for
"the latest release" and the upload of assets to an existing draft of the same name would mix old and new files. Do not create the
tags by hand.

**After the first release of each component, in a commit of its own:**

1. Remove that package's `"release-as": "0.1.0"` line as soon as its release is published. Left in place, release-please
   opens a new "release 0.1.0" pull request at the next push to `main` (this happened to the firmware: do not merge such a
   pull request, it would try to tag 0.1.0 again).
2. Once both are released, remove `"bootstrap-sha"`: release-please ignores it after a release, it is dead configuration.
3. Keep the manifest as it is: release-please updates it. From then on the tags `firmware-vX.Y.Z` and `assistant-vX.Y.Z` are the
   starting point.
4. Bring `main` back into `dev` (version files, manifest and changelogs change on `main` only).

Check on the first release pull requests: the title says 0.1.0, the changelog lists only commits after `53cfda9`. A pull request
that proposes another number or hundreds of entries means the starting point was not found: close it, fix the configuration, re-run.

## Release notes: installations older than 0.1.0

Add this paragraph to the notes of the release that first carries the adoption (the changelog itself is written by release-please):

> **Updating from an installation older than 0.1.0.** A camera installed by the first scripts, the bash wizard or by hand reports no
> version. `akam update` detects it ("installation older than 0.1.0") and, on the Rotatable 2K, offers to read the image back from the
> camera (twice, read only) and use it as the current image, so `--current-image` is no longer needed. Nothing is written without the
> usual gates. Details: [troubleshooting](../../docs/troubleshooting.md#updating-an-installation-older-than-010).

## Release checklist

1. `dev` is green; `docs/testing-status.md` says what was tested on which camera.
2. Pull request `dev` to `main`, merged with a **merge commit** (the only method the `main` ruleset accepts).
3. Release pull request(s): CI green, read the changelog, merge.
4. Workflow `release` green; the assistant release is published: open it, check the six binaries and `SHA256SUMS`.
5. Firmware draft: download each kit, `./akam verify`, flash one validated camera per model, run the hardware checks.
6. Edit the draft text if needed, untick "Latest" if it should not be, publish.
7. `gh attestation verify` on one asset of each release.
8. Bring `main` back into `dev`.
9. Check the expiry date of `RELEASE_PLEASE_TOKEN`.

**Order of the first release.** `akam get-kit` reads the published firmware releases, so the assistant must not come out before a
firmware release with kits exists, or a fresh install finds no kit. Therefore: (1) merge the **firmware** release pull request first;
(2) wait for the workflow (the draft then holds every kit) and do the hardware checks; (3) publish the firmware draft (untick "Latest"
if the assistant release should be the one marked Latest); (4) only then merge the **assistant** release pull request.

## One-time repository setup (settings on GitHub, none of them is in the code)

- **Actions, General:** allow GitHub Actions to create and approve pull requests (release-please opens the release pull
  request); default workflow permissions read-only (each workflow asks for what it needs); **"Require approval for all external
  contributors"** (the default covers only first-time contributors): a fork pull request runs nothing until the maintainer has
  read the diff. Read `.github/`, `tools/ci/`, `tools/build/`, the Makefiles and the tests **before** clicking approve, because
  approving runs the contributor's code on the runner.
- **Secret `RELEASE_PLEASE_TOKEN`, required:** a fine-grained token for this repository only, with Contents, Pull requests and
  Issues write, one year expiry (note the renewal date). GitHub runs no workflow on a pull request opened by `GITHUB_TOKEN`, so
  without this token the release pull request never gets the required `ci-ok` check and stays blocked. Issues write lets
  release-please create its `autorelease: pending` / `autorelease: tagged` labels: without them, merging the release pull request
  makes no tag.
- **Ruleset of `main`:** pull request required, `ci-ok` required, no force push, no deletion, merge method **merge commit only**
  (a rebase rewrites the SHAs on `main` and `dev` no longer contains them; a squash loses the Conventional Commits).
- **Ruleset of `dev`:** no force push, no deletion; pull request and `ci-ok` required, with the repository admin on the bypass
  list (the maintainer keeps pushing directly); **squash** is the only merge method for pull requests to `dev`.
- Pull requests from contributors target `dev`. A squash-merge made on GitHub exists only there: bring it into the local `dev`
  (`git fetch && git cherry-pick origin/dev`) **before** the next squashed push, or that push reverts the contribution. The same
  holds for a merged Dependabot pull request (`.github/dependabot.yml`: monthly, `github-actions` and the Go modules of the
  assistant, `target-branch: dev`).
- Never flash a kit built by the CI of a pull request: it is not attested and comes from code nobody has read.
- Check a build: `gh attestation verify FILE --repo Foohx/akam-fw`.

## Scripts (run by CI, usable by hand)

```sh
tools/release/make_release.sh firmware [--stamp S] [--out DIR]    # dist/release/firmware-vX.Y.Z/
tools/release/make_release.sh assistant [--stamp S] [--out DIR]   # dist/release/assistant-vX.Y.Z/
```

`make_release.sh --test` is a development run (dirty tree allowed, stamped `X.Y.Z-test`, `kit_grade=test`,
`TEST_BUILD_NOT_PUBLISHABLE.txt`); the gathering and the refusals are covered by `tests/release_test.sh` on synthetic fixtures. Prerequisites:
`tools/build/bootstrap.sh` done (pinned Zig, SmolRTSP, Dropbear, the official Go of `GO_VERSION`), `gdb` (time64 gate), `make`, `patch`,
GNU `tar`, `xz`. A kit built any other way (`AKAM_KIT_ALLOW_DIRTY`, `--no-build`, a gate override) is stamped `kit_grade=test`
and `verify_kit.sh` refuses it unless `--allow-test-kit` is given: never publish one. A kit contains only Akam's own files
(ARM binaries built here, overlay scripts, licences), never a camera image or any vendor content: the user supplies their own
backup. User-facing description: [docs/manual/kit.md](../../docs/manual/kit.md) and [docs/assistant.md](../../docs/assistant.md).

## Files

| File | Role |
|---|---|
| `make_release.sh` | one component (`firmware` or `assistant`): build, gather, one directory, one `SHA256SUMS`; `--stamp`, `--test` |
| `gather_release.sh` | gathers and checks the release directory (used by `make_release.sh`, tested on fixtures) |
| `build_kit_2k.sh` | the 2K kit from the sources alone: link stubs, golden check, dropbear, busybox, `make_kit_2k.sh`, `verify_kit.sh` (called by `make_release.sh`) |
| `make_kit.sh` | build, gate, MANIFEST, SHA256SUMS, tarball of ONE model's kit |
| `make_kit_2k.sh` | the same for the card-less 2K (kind `cardless-appfs`): appfs payload + SD card files, from the `dist/rot2k-app`, `dist/dropbear` and pinned busybox inputs; test `tests/kit2k_test.sh`. Called by `build_kit_2k.sh` |
| `build_assistant.sh` | the six assistant binaries, archives, notices |
| `image_files.txt` | single list of the Akam files installed into the image |
| `models/<id>.txt` | the camera model registry: stock firmware fingerprints and their status |
| `firmware_version` | the firmware version of the tree, written by release-please |
| `verify_kit.sh` | user-side verification (checksums, MANIFEST, `kit_format`, `--expect-model`) |

`kit_format` is 2: format 1 (firmware 0.1.x) carried the camera program as `bin/ak_rtsp` (2K: `appfs/bin/akam2k_rtsp`,
`akam2k_sntp`); format 2 calls it `bin/akamd` (2K: `appfs/bin/akamd`, `akam-sntp`) and the image gets a compatibility link
`bin/ak_rtsp -> akamd` for one release. Old assistants and the old wizard refuse a format 2 kit ("use a matching version");
this version reads both. Bump `KIT_FORMAT`
in `make_kit.sh`, `SUPPORTED_KIT_FORMATS` in `verify_kit.sh` and the assistant together when the kit layout changes
incompatibly.
