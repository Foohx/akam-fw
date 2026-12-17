# Changelog

Changes of the assistant (`akam`). The entries of 0.1.0 and later are written by release-please from the Conventional Commits,
above the section below.

## [0.2.0](https://github.com/Foohx/akam-fw/compare/assistant-v0.1.0...assistant-v0.2.0) (2026-12-17)


### Features

* **assistant:** a card-less 2K with no recorded image adopts the image read back from the camera (read twice, checked, never the stock appfs) ([#14](https://github.com/Foohx/akam-fw/issues/14)) ([9d54ed5](https://github.com/Foohx/akam-fw/commit/9d54ed57a3c5c2dd694065ec651404c4839d7e71))
* **assistant:** akam wifi add, list and remove on both cameras, with an automatic revert ([#23](https://github.com/Foohx/akam-fw/issues/23)) ([f1337c5](https://github.com/Foohx/akam-fw/commit/f1337c5db7d2f6686e2fe9519e8214842ed6d215))
* **assistant:** an installation older than 0.1.0 is detected on both cameras ([#14](https://github.com/Foohx/akam-fw/issues/14)) ([9d54ed5](https://github.com/Foohx/akam-fw/commit/9d54ed57a3c5c2dd694065ec651404c4839d7e71))
* **assistant:** api-key import FILE checks the key against the camera before keeping it; api-key show reveals it on request ([#14](https://github.com/Foohx/akam-fw/issues/14)) ([9d54ed5](https://github.com/Foohx/akam-fw/commit/9d54ed57a3c5c2dd694065ec651404c4839d7e71))
* **assistant:** update an installation older than 0.1.0, import and show an API key ([9d54ed5](https://github.com/Foohx/akam-fw/commit/9d54ed57a3c5c2dd694065ec651404c4839d7e71))
* **assistant:** Wi-Fi networks screen on the camera page ([f1337c5](https://github.com/Foohx/akam-fw/commit/f1337c5db7d2f6686e2fe9519e8214842ed6d215))


### Bug Fixes

* **assistant:** the card-less 2K update waits by itself for the camera to go down and come back after the power cycle ([#16](https://github.com/Foohx/akam-fw/issues/16)) ([9d54ed5](https://github.com/Foohx/akam-fw/commit/9d54ed57a3c5c2dd694065ec651404c4839d7e71))
* **assistant:** the embedded camera models list knows the LSC 3215672.1 (reported) ([a59bf2b](https://github.com/Foohx/akam-fw/commit/a59bf2b96de8a0e21987a26538c41f1c5739bfb5))
* **assistant:** treat an unknown camera version as no version; images carry the kit version ([a29a5e8](https://github.com/Foohx/akam-fw/commit/a29a5e81f244c56b8551e36c4a0425064ff1aebc))
* **wifi:** edit the flash copy of the Wi-Fi file on a card-less 2K, say why the connected network is unknown ([#23](https://github.com/Foohx/akam-fw/issues/23)) ([2f1ae71](https://github.com/Foohx/akam-fw/commit/2f1ae71ab6399ce837b912f68d40344bf326a48f))

## [0.1.0](https://github.com/Foohx/akam-fw/compare/assistant-v0.1.0...assistant-v0.1.0) (2026-12-16)


### Features

* **assistant:** 2K control screen with live state, quick settings and gentle PTZ with the arrow keys ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** akam build runs the repository build scripts like the wizard ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** Akam red full-screen TUI (dashboard, camera page, first run, error and running screens), akam alone opens it ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** ask speaker, two-way audio and motion detection at the end of a 1080p install, off by default ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** backup folder with a read-only browser (partitions, files with secrets hidden, extract, export) and safe folder moves ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** camera dashboard, 2K support, backups browser and change log for 0.1.0 ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** daily newest-version check when allowed, camera polling setting ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** LSC Rotatable 2K support (camera type at creation, install-time setup questions, card-less appfs installer, options through the signed API) ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** passwords kept per camera, config show --reveal ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** per-camera change log, akam changes, outside-change detection ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** person detection option on the 2K, tracking says it needs it ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** restart a camera from the reboot screen after typing a word ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** y copies the RTSP link ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))


### Bug Fixes

* **assistant:** clear card-less 2K update (host key first, honest rehearsal, the risk of the write accepted once, answers logged) ([92d13ca](https://github.com/Foohx/akam-fw/commit/92d13ca8e200e59ff45d13fd546653a29fc8c0ef))
* **assistant:** own LZMA2 encoder so the native 2K appfs image fits the partition ([a7d5f2b](https://github.com/Foohx/akam-fw/commit/a7d5f2b6974eda2ee6e582fad77dcfcd6f678a8c))
* **assistant:** privacy warnings shown in akam doctor ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** refuse a backup folder move onto the same folder, report a failed reboot, drop key repeats on a slow link ([2b5bdea](https://github.com/Foohx/akam-fw/commit/2b5bdeae36c68b7994ce2d8d709413d1c35b9f5f))
* **assistant:** SSH answers up to 8 MiB, an overflow is an error instead of a silently cut partition dump ([6349b4a](https://github.com/Foohx/akam-fw/commit/6349b4aee8e4b6e22d0dc9b631340648a96fa65f))
* **assistant:** the hot update captures the listening dropbear only, never an SSH session ([92d13ca](https://github.com/Foohx/akam-fw/commit/92d13ca8e200e59ff45d13fd546653a29fc8c0ef))
* **assistant:** update refuses --builder tools with the way to do it; dry runs verify a kit file ([92d13ca](https://github.com/Foohx/akam-fw/commit/92d13ca8e200e59ff45d13fd546653a29fc8c0ef))
* **assistant:** without an API key the skipped checks are listed and asked about ([92d13ca](https://github.com/Foohx/akam-fw/commit/92d13ca8e200e59ff45d13fd546653a29fc8c0ef))
* release workflow and 2K appfs size before the assistant 0.1.0 ([0f4d80d](https://github.com/Foohx/akam-fw/commit/0f4d80d39dacee56cfcd72db49ec90de6de0c5e3))

## [Before 0.1.0] - hand-written description of the first release

The description of everything the assistant had before the first release is in the
[root CHANGELOG](../../CHANGELOG.md#before-010-assistant---hand-written-description-of-the-first-release).
