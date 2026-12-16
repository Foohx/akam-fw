#!/usr/bin/env bash
# Strip the metadata (EXIF, GPS position, XMP, thumbnails) of the given JPEG files, in place, before they are committed.
# Uses the first tool found: exiftool, mogrify (ImageMagick) or jpegtran (lossless). Usage: tools/dev/strip_exif.sh FILE.jpg...
set -euo pipefail

[ "$#" -gt 0 ] || { echo "usage: $0 FILE.jpg..." >&2; exit 2; }

if command -v exiftool >/dev/null 2>&1; then
    tool=exiftool
elif command -v mogrify >/dev/null 2>&1; then
    tool=mogrify
elif command -v jpegtran >/dev/null 2>&1; then
    tool=jpegtran
else
    echo "$0: none of exiftool, mogrify or jpegtran is installed; install one (for example the exiftool package)" >&2
    exit 1
fi

for f in "$@"; do
    [ -f "$f" ] || { echo "$0: $f: not a file" >&2; exit 1; }
    case $tool in
        exiftool) exiftool -overwrite_original -all= -- "$f" >/dev/null ;;
        mogrify) mogrify -strip -- "$f" ;;
        jpegtran)
            tmp=$(mktemp "${TMPDIR:-.}/strip.XXXXXX")
            if jpegtran -copy none -optimize -outfile "$tmp" "$f"; then mv -- "$tmp" "$f"; else rm -f -- "$tmp"; exit 1; fi
            ;;
    esac
    echo "stripped ($tool): $f"
done
