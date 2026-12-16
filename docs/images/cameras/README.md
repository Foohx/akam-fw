# Camera photos

One folder per camera model, named with the model id of [models](../../models.md):

| Folder | Camera |
|---|---|
| `lsc-indoor-1080p-ak3918/` | LSC Smart Indoor 1080p (article `3215672.3`) |
| `lsc-rotatable-2k-ak3918av130/` | LSC Smart Rotatable Camera 2K (Dual Band) (article `3225722`) |

Each folder holds the same three JPEG files (a doorbell folder will follow the same rule):

| File | What it shows |
|---|---|
| `box.jpg` | the retail box, front |
| `camera.jpg` | the camera itself, front |
| `label.jpg` | the label on the back (article number and SI / SZ code), with the serial number and any MAC or UID hidden or cropped out |

Rules: JPEG, long side at most 1600 px, under 500 KB each. **Strip the metadata (GPS position, device, date) before you
commit**: run `tools/dev/strip_exif.sh docs/images/cameras/<model-id>/*.jpg`. It uses `exiftool`, `mogrify` or `jpegtran`
(whichever is installed) and refuses to run when none is. Check the label photo by eye: a serial number, a MAC address or a
Tuya UID must not be readable.

## When the photos are added

Each camera page ([1080p](../../porting/lsc-1080p/README.md), [2K](../../porting/lsc-rotatable-2k/README.md)) has a line
"Photos: to come" under its status line, and so has the [README](../../../README.md). Once the three files of a camera are in
place, replace that line with a Markdown image whose path is `images/cameras/<model-id>/box.jpg` relative to the docs folder (for example `box.jpg`, then the same for
`camera.jpg` and `label.jpg`). Do not link a file before it exists: `tools/ci/docs_links_check.sh` fails on a broken link.
