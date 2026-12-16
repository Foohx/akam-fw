# Akam home

One folder, chosen in the assistant, holds everything Akam keeps on the PC: the global config, the SSH key, the downloaded
kits and, per camera, its config, secrets, backups, built images and change log. This file covers the layout, the
migration from the current scattered locations, the config files and their precedence, discovery of the root, permissions,
locking, platforms, compatibility and tests.

Status: **specification for 0.2, not implemented.** Today the state lives in the state folder, the backups in a separate
"Akam backups" folder, the SSH key in `~/.ssh`. See specs/installer.md section 2 for the current state.

## 1. Goals

- One place to look at, back up, copy to another PC or delete: `<root>`, for example `/mnt/data/akam`.
- Global defaults at the root, per-camera overrides next to the camera's data.
- No silent fallback: a root that cannot be used is an error, never a different folder.
- Nothing is deleted before the user confirms it, after a verified copy.

## 2. Layout

```
<root>/
├── akam.conf            global config
├── ssh/                 shared SSH key (akam, akam.pub), known_hosts
├── firmwares/           downloaded and verified kits, one folder per model and version
├── secrets/             global secrets (the config template passwords and Wi-Fi), 0600 files
└── cameras/<name>/
    ├── camera.conf      local config: address, model, overrides of akam.conf
    ├── state            wizard-compatible progress (KEY=VALUE, no secret)
    ├── secrets/         RTSP password, API key, camera secrets (0600)
    ├── backups/         dated stock dumps: <YYYYMMDD>[-N]/
    ├── images/          built and flashed images, one folder per build
    └── log/             changes.jsonl, akam.log, reflash logs
```

`secrets/` at the root is the one addition to the approved layout (see open question 1). The camera name rules are
unchanged (`a-z`, `0-9`, `-`, at most 20, no Windows reserved names). The camera `default` of the old layout becomes
`cameras/default/` like any other (today it lives in the state folder root).

## 3. Survey: where things are today, where they go

All paths are those of the Go assistant (`tools/assistant`) on Linux; "state" is `$AKAM_STATE_DIR`, else
`$XDG_STATE_HOME/akam` or `~/.local/state/akam`.

| What | Old path | New path | Scope | Mode |
|---|---|---|---|---|
| Assistant settings (poll, update_check, colors) | `<state>/settings` | `<root>/akam.conf` (keys of section 4) | global | 0600 |
| Config template | `<state>/profiles/global.conf` | `<root>/akam.conf` (same file, option keys) | global | 0600 |
| Template secrets | `<state>/profiles/global.secrets` | `<root>/secrets/global.secrets` | global | 0600 |
| Selected camera | `<state>/current_camera` | `<root>/.current_camera` | global | 0600 |
| Latest versions cache | `<state>/latest.json` | `<root>/.cache/latest.json` (a cache: rebuilt, never migrated by copy) | global | 0600 |
| Instance lock | `<state>/.akam.lock` | `<root>/.akam.lock` | global | 0600 |
| Downloaded kits | `<state>/kit` (and `get-kit` staging) | `<root>/firmwares/<model>/<X.Y.Z>/` | global | 0700 |
| Akam pins | `<state>/known_hosts` | `<root>/ssh/known_hosts` | global | 0600 |
| Shared SSH key | `~/.ssh/akam`, `~/.ssh/akam.pub` | `<root>/ssh/akam`, `akam.pub` | global | 0600 / 0644 |
| Key of one camera | `~/.ssh/akam-<name>` (+ `.pub`) | `cameras/<name>/secrets/ssh_key` (+ `.pub`) | camera | 0600 |
| Key chosen from `~/.ssh` | `ssh_pubkey=` in state, key stays in `~/.ssh` | referenced by path in `camera.conf` (`ssh.key=`), never copied | camera | n/a |
| Camera progress | `<state>/cameras/<name>/state` (`default`: `<state>/state`) | `cameras/<name>/state` | camera | 0600 |
| Camera config applied or read | `<camera dir>/camera.conf` (option keys) | `cameras/<name>/camera.conf` (same keys, plus section 4 keys) | camera | 0600 |
| Camera passwords and Wi-Fi | `<camera dir>/camera.secrets` | `cameras/<name>/secrets/camera.secrets` | camera | 0600 |
| API key (2K control port) | `<camera dir>/api_key` | `cameras/<name>/secrets/api_key` | camera | 0600 |
| RTSP password | `camera.secrets` (`config show --reveal`) | `cameras/<name>/secrets/camera.secrets` | camera | 0600 |
| Change log | `<camera dir>/changes.jsonl` (+ `.1`) | `cameras/<name>/log/changes.jsonl` | camera | 0600 |
| Command log | `<camera dir>/akam.log`, `reflash*.log` | `cameras/<name>/log/` | camera | 0600 |
| Backups | `<Documents>/Akam backups/<camera>/<date>[-N]` or `backup_root` state key | `cameras/<name>/backups/<date>[-N]` | camera | 0700 |
| Backup folder setting | `backup_root`, `backup_root_ok` in state; `backup-location` command | removed: the backup folder is `<root>`; the command prints it | global | n/a |
| Built image (native) | `<camera dir>/image/` or `--out DIR` | `cameras/<name>/images/<date>-<version>/` (`--out` still wins) | camera | 0700 |
| Wizard-style image folders | `~/akam-image-<name>-<date>` | `cameras/<name>/images/<date>-<version>/` | camera | 0700 |
| 2K flashed images (`--current-image` record) | `<state>/appfs-images/` | `cameras/<name>/images/appfs/` (current, previous, pending) | camera | 0600 |
| Kit extraction, work dirs | OS temp | `<root>/.work/` (same filesystem as the destination, cleaned at start) | global | 0700 |

macOS and Windows differ only in the old state folder: `~/Library/Application Support/Akam` and `%LOCALAPPDATA%\Akam`.
`~/.ssh/akam*` and the backup folder are the same on every OS (`backuploc` picks Documents, or the home folder when
Documents is cloud-synced).

Not moved: `~/.ssh/known_hosts` (read only, as today, to offer to import a pin), `--identity FILE`, `--out`, `--backup-dir`,
`--image-dir`, `--current-image` (explicit paths given by the user always win and are never migrated).

## 4. Config files

Both files use the existing config format of specs/installer.md section 3: first non-comment line
`akam_config_version=1`, one `key=value` per line, LF only, no quoting, at most 512 bytes per line and 64 KiB per file, a
key once, unknown keys kept on rewrite, atomic private writes. A newer version is refused. No secret in either file.

### akam.conf (global)

| Key | Values | Default | Per camera? |
|---|---|---|---|
| `fw.repo` | release source (`owner/name`) | the official repository | no |
| `update_check` | `ask` / `on` / `off` | `ask` | no |
| `poll` | `on` / `off` | `on` | no |
| `poll_timeout_ms` | 200..5000 | 1500 | no |
| `poll_parallel` | 1..16 | 6 | no |
| `colors` | `auto` / `dark` / `light` / `none` | `auto` | no |
| `ssh.key` | `shared`, `own`, or a key file path | `shared` | yes |
| `backup.keep` | number of backups kept per camera before the assistant proposes cleaning (never deletes alone) | 0 (no proposal) | yes |
| `onvif.*`, `ntp.*`, `mqtt.*`, `video.*`, `isp.*`, `led.*`, `night.*`, `audio.*`, `auth.*` | the option keys of the config template | unset | yes |

### camera.conf (local)

| Key | Meaning | Overrides |
|---|---|---|
| `camera.ip` | last known address (a hint: the camera is found again by discovery) | n/a |
| `camera.model` | model id (`lsc-rotatable-2k`, ...) | n/a |
| `camera.created` | UTC date the camera was added | n/a |
| any key marked "yes" in the table above | the camera's own value | the global value |

### Precedence

1. A value given on the command line (`--identity`, `--out`, `--camera`, ...) wins for that run.
2. `camera.conf` of the selected camera.
3. `akam.conf`.
4. The built-in default.

Global-only keys (`fw.repo`, `update_check`, `poll*`, `colors`) found in a `camera.conf` are ignored with a warning in
`doctor`, never an error. A key that is per-camera but invalid in `camera.conf` is an error for that camera only. `config
show` prints the effective value and its source (`camera`, `global`, `default`).

## 5. Finding the root

The root is resolved in this order, first hit wins, and the result is shown by `akam home`:

1. `--home DIR` (one run).
2. `AKAM_HOME` (environment, for scripts and tests).
3. The pointer file `home` in the XDG config folder (Linux `$XDG_CONFIG_HOME/akam/home`, macOS `~/Library/Preferences/Akam/home`,
   Windows `%APPDATA%\Akam\home`): one line, an absolute path, 0600. This is the only file Akam keeps outside the root.
4. The old state folder, when it holds an old layout (read in legacy mode, section 8).
5. Nothing: first run.

`AKAM_STATE_DIR` stays as an alias of `AKAM_HOME` for tests and for the migration source; documented as deprecated.

First run: the assistant asks "Where should Akam keep its files?" with the suggestion `~/Akam` (macOS and Windows: the
Documents folder, `Akam`, outside any cloud-synced folder, as `backuploc` does today), accepts any existing or creatable
folder, creates it, writes the pointer file and `akam.conf`. The folder may be an empty existing one; a non-empty folder
that is not an Akam home is refused ("not empty and not an Akam home") unless its content is only a `lost+found`.

Change it later: Settings, "Akam folder" (or `akam home set DIR`). This runs the migration of section 7 from the old root
to the new one; the pointer file changes only after the copy verified.

An Akam home is recognised by `akam.conf` carrying `akam_config_version=1` (a copied folder works on any PC once the pointer
or `AKAM_HOME` names it).

## 6. Permissions and mounts

- Directories 0700, files 0600, public keys 0644. Created with the final mode (never create then chmod). On Windows the
  ACL helpers of `fsutil` restrict the folder to the user.
- A root that is group- or world-writable is refused (not repaired silently): "the folder is writable by others; fix it
  with chmod 700". A root owned by another user is refused. `ssh/` and `cameras/*/secrets/` keep 0700 even if the root
  is looser (a root readable by others is a warning, not an error: a shared NAS mount often is).
- Mount points: before any write the assistant checks that the root exists, is a directory and is reachable; for a root
  that is (or is under) a mount point it also checks that the marker `akam.conf` is present. A missing root or marker
  ("/mnt/data is not mounted?") is a clear error naming the folder: no folder is created in its place, no other folder
  is used, no state is written elsewhere. `doctor` reports the same. `akam home` always works, to show or change the root.
- A mount that goes away during a run makes the write fail; the failed step is reported with the folder name, and the
  progress file is only advanced after a successful write.
- Network or removable filesystems without Unix modes (FAT, exFAT, some SMB): the mode check is downgraded to a warning
  that says secrets cannot be protected there, and secrets are then refused unless the user confirms once
  (`secrets.on_weak_fs=yes` in `akam.conf`). The SSH private key is the only secret that is never refused: a key that
  cannot be protected is still created, with the warning.
- Free space: a build, a backup or a kit download checks the free space on the root's filesystem first (existing checks).

## 7. Migration

Command: `akam migrate` (also offered at start by the TUI when an old layout is found, and run by `akam home set DIR`
for an existing home). Steps, each stated before it runs:

1. **Plan.** Lists every item of the table of section 3 found in the old locations, with its size, the destination, and
   anything refused (a destination inside a source or the reverse, using the same containment and same-file checks as
   `backups.PlanMigration`). `--dry-run` stops here.
2. **Copy.** Files are copied to the new home with a `.akam-migrating` marker at the root (as the backup move does).
   Each file is written to a temp name in the destination folder, fsynced, renamed. Modes are set as in section 3.
3. **Verify.** Every copied file is read back and compared (size and SHA-256) with the source. A file that does not
   match is removed from the copy; nothing is touched in the source. Config files are verified as parsed values.
4. **Switch.** The pointer file is written (atomically) only after verify passed. From then on the new home is used.
5. **Clean-up proposal.** The old copies are listed and removed only after an explicit confirmation, one question per
   group: the old state folder, the old "Akam backups" folder (never the user's chosen parent folder, only
   `Akam backups`), the `~/.ssh/akam*` keys (asked separately and named: other tools may use them, default No), the
   old `~/akam-image-*` folders. Declining keeps them; `migrate --keep-old` never asks. `--yes` confirms the copy but never
   the deletion.
6. The marker is removed last.

Rules:

- **Idempotent and resumable.** Running `migrate` again skips files already present and equal, copies only the missing
  ones, and re-verifies. A run killed at any point leaves the old layout fully working (the pointer has not moved) and
  the next run finishes. A marker without a pointer means "resume".
- **Conflicts.** A destination that exists and differs is never overwritten: it is kept, the source is kept too, and the
  plan lists it ("same name, different content") for the user to decide (keep new, keep old, keep both under `-old`).
- **Backups** are copied folder by folder (each dated folder is atomic: copied under a temp name, verified, renamed).
- **Latest cache** and `.work` are not migrated (rebuilt).
- **Config merge.** `settings` and `profiles/global.conf` become one `akam.conf` (settings keys win on a duplicate: there
  are none today). Unknown keys are kept. The old `camera.conf` keeps its option keys; the new keys of section 4 are added.
- **Secrets** are copied with mode 0600 into `secrets/` and verified like the rest; they are never printed, logged,
  or put in the plan (the plan names the file, not its content). A failure message never contains a value.
- Cameras are discovered from `<state>/cameras/*` and from the backup folder (a camera with backups and no state is
  still migrated, with an empty `camera.conf` and `camera.model` read from the newest backup when possible).
- The `default` camera of the old layout becomes `cameras/default/`.

## 8. Compatibility

- **Legacy mode.** When no pointer, `AKAM_HOME` or `--home` names a root and the old state folder holds an old layout, the
  assistant keeps working on it exactly as in 0.1 (read and write), and prints one line at start: "Akam files are in the
  old layout. Run `akam migrate`". Nothing is moved without the user. The TUI offers the migration on the first screen;
  declining is remembered for 30 days (a note in the old state folder: `migrate_declined=<date>`).
- **Mixed state.** After a successful switch the old locations are ignored (never read as a fallback), even when kept.
- **Bash wizard** (`./akam`): removed in 0.2, so it gets no support for the new layout. Until its removal it works only in
  legacy mode on the old state folder; in a migrated setup it is not told about the new root and says nothing. Specs and
  `kit_compat.txt` keep the wizard's own file format only for the legacy path.
- **Firmware** is untouched. `kit_format`, `ak_rtsp` and the kit layout do not change; only where a kit is stored.
- **Scripts and tests** that set `AKAM_STATE_DIR` keep working (alias, section 5).
- Version stamp: `akam_config_version=1` stays for `akam.conf` and `camera.conf` (the keys added are optional); a new
  assistant reads a home written by 0.2 and refuses a home with a higher version.

## 9. Concurrency and locking

- One lock per home: `<root>/.akam.lock` (advisory, `flock` on Unix, `LockFileEx` on Windows, as today). Two runs on the
  same home are refused with the pid of the holder when readable.
- Commands that only read (`status`, `config show`, `backups list`) take a shared lock; every writer takes the exclusive
  one. The migration, a root change and `get-kit` take the exclusive lock for their whole run.
- Per camera, `cameras/<name>/.lock` guards long operations (backup, build, flash) so a second assistant on the same
  home can still read another camera. A flash holds it until the camera is verified.
- Advisory locks are unreliable on some network filesystems (NFS, SMB): on those the assistant warns once, and falls
  back to a lock file created with `O_EXCL` that carries host name, pid and time, with a stale-lock message instead of
  automatic stealing.
- A home used from two PCs at the same time is not supported; the lock file names the other host when it can.

## 10. Windows and macOS

- Paths use `filepath` everywhere; the pointer file is under `%APPDATA%\Akam` (small, roaming is fine) while the home
  default is under Documents, outside OneDrive when detected (the `backuploc` rule).
- Windows: reserved names, trailing dots and spaces and path length (long path prefix `\\?\`) are checked for the root
  and every camera name; a root on a FAT/exFAT or network share gets the weak-filesystem warning of section 6.
  Locks use `LockFileEx`. The SSH key permissions use the ACL helper (`acl_windows.go`).
- macOS: the home default is `~/Documents/Akam`; case-insensitive filesystems use the case-folded `-N` suffix check
  already used for backups.
- Both: a root under a cloud-synced folder is allowed but warned about for `secrets/` and `ssh/` (the key would be
  uploaded); the suggestion never picks one.

## 11. Privacy

- Secrets (RTSP password, API key, Wi-Fi, SSH private key, SD password) exist only under `secrets/` and `ssh/`. They
  are never in `akam.conf`, `camera.conf`, `state`, `changes.jsonl`, `akam.log`, the migration plan, an error message or
  `--dry-run` output. The existing `Secrets` redaction (`***`) applies to every log of the home.
- `config show` hides secrets unless `--reveal` is given and the user confirms (unchanged).
- A backup of the home is a copy of the folder: the README written at the root says that `secrets/`, `ssh/` and
  `cameras/*/secrets/` must be excluded or encrypted when the folder is synced or shared.
- Removing a camera (`akam forget NAME`) deletes the camera folder only after listing its backups and images and asking.
- No network call reads or sends anything from the home except the existing opt-in release check.

## 12. Tests

Host tests, no camera:

- Layout creation: modes of every directory and file (0700/0600), no create-then-chmod window (test with a restrictive umask).
- Root resolution order (flag, `AKAM_HOME`, pointer, legacy, none), with temp homes under `.build/`.
- Refusals: group/world-writable root, root owned by another user, non-empty foreign folder, root inside a source folder,
  missing root with and without `akam.conf` (the "unmounted" case simulated with a missing mount-point folder): the error
  names the folder and nothing is created anywhere else.
- Precedence: every per-camera key (camera over global over default), every global-only key ignored in `camera.conf`
  with a warning, command-line override; `config show` sources.
- Migration: full old layout fixture (default camera, two named cameras, settings, template, secrets, kit, known_hosts,
  keys in a fake `~/.ssh`, backups, images, appfs-images, changes.jsonl); plan lists everything; copy, verify, switch; old
  copies remain until confirmed; deletion needs the explicit answer; `--yes` never deletes; `~/.ssh/akam*` asked apart.
- Failure injection: killed after every step (copy, verify, switch), corrupted destination byte, full disk, read-only
  destination, same-file link source; re-run completes and the old layout stays usable meanwhile; idempotent second run
  changes nothing (compare tree and mtimes of equal files).
- Conflicts: destination file differing is kept, never overwritten.
- Secrets never in logs: run migration and a full flow with canary secrets, grep the whole home for them outside `secrets/`
  and `ssh/`, grep stdout and stderr.
- Legacy mode: all current tests pass unchanged on `AKAM_STATE_DIR`; start banner shown once.
- Locking: two processes, shared and exclusive, stale lock, per-camera lock; Windows lock test on winvm.
- Windows (winvm): ACLs on the root and secrets, reserved names, long paths, pointer file under `%APPDATA%`.
- Golden help and screen texts for `akam home`, `akam migrate`, and the first-run question.

## 13. Decisions (2026-12-16)

1. **Global secrets:** `<root>/secrets/` (0700, files 0600) holds the template secrets given to new cameras.
2. **`camera.conf` vs applied state:** two files. `cameras/<name>/camera.conf` holds the user's overrides (and address,
   model); `cameras/<name>/applied.conf` holds the snapshot last read from or applied to the camera.
3. **Per-camera SSH key:** `cameras/<name>/secrets/ssh_key`; the shared key stays in `<root>/ssh/`.
4. **`~/.ssh/akam`:** copied into `<root>/ssh/`, the original is kept; removing it is a separate, explicit question.
5. **Default root:** `~/Akam` (Documents\Akam on Windows and macOS), shown and changeable at first run.
6. **Images and backups:** images in `cameras/<name>/images/<date>-<version>/`, ALL kept by default; the assistant lists
   them (date, version, size, "on the camera now" mark) and deletes the ones the user picks, after a yes. The image
   recorded as on the camera (rollback source) cannot be deleted. The FIRST stock backup of a camera (its original
   firmware, the only way back to stock) is protected: it is never offered in a bulk delete, never pruned, never moved
   without verification, and deleting it needs two separate confirmations (a yes, then typing the camera name).
7. **Secrets on FAT/exFAT/SMB:** a warning, not a refusal.
8. **Firmwares:** `firmwares/<model>/<X.Y.Z>/`, all versions kept (kits are small).
9. **Two PCs on one root:** not supported in 0.2; the lock file refuses a second assistant and names the holder.
10. **0.1 users, wizard included:** the 0.2 assistant detects a 0.1 layout (the Go assistant's state folder AND the bash
    wizard's files: `~/.local/state/akam`, the backup folder, `~/akam-image-*`, `~/.ssh/akam`) at first run and offers to
    migrate it (copy, verify, switch, then old copies deleted only after an explicit yes). `akam migrate` runs the same
    flow later. Nothing is migrated without the user's yes; refusing keeps the 0.1 layout in legacy mode.
