#!/bin/sh
# Renders packaging/icon/plumb.svg into the app icons that are committed:
#   packaging/macos/plumb.icns   (bundle icon, see `make desktop`)
#   cmd/plumb/appicon.png        (window/dock icon embedded in the binary)
# Needs macOS (qlmanage, iconutil) and ImageMagick. Run: make icon
set -eu

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
SRC="$ROOT/packaging/icon/plumb.svg"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# WebKit (via QuickLook) renders the gradients but paints the background
# white, so render the artwork full-bleed and cut the rounded square with a
# mask drawn by ImageMagick.
sed 's|<rect x="100" y="100" width="824" height="824" rx="185"|<rect x="0" y="0" width="1024" height="1024" rx="0"|' "$SRC" > "$WORK/full.svg"
qlmanage -t -s 1024 -o "$WORK" "$WORK/full.svg" >/dev/null 2>&1
magick -size 1024x1024 xc:black -fill white -draw 'roundrectangle 100,100 923,923 185,185' "$WORK/mask.png"
magick "$WORK/full.svg.png" -alpha off \( "$WORK/mask.png" -colorspace gray -alpha off \) -compose CopyAlpha -composite "$WORK/icon_1024.png"

ICONSET="$WORK/plumb.iconset"
mkdir "$ICONSET"
for size in 16 32 128 256 512; do
	magick "$WORK/icon_1024.png" -resize "${size}x${size}" "$ICONSET/icon_${size}x${size}.png"
	magick "$WORK/icon_1024.png" -resize "$((size * 2))x$((size * 2))" "$ICONSET/icon_${size}x${size}@2x.png"
done
iconutil -c icns -o "$ROOT/packaging/macos/plumb.icns" "$ICONSET"
magick "$WORK/icon_1024.png" -resize 512x512 "$ROOT/cmd/plumb/appicon.png"
echo "wrote packaging/macos/plumb.icns and cmd/plumb/appicon.png"
