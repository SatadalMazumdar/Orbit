#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Regenerates Assets/ (the Microsoft Store package's logos) from Orbit's icon: agent/assets/icon.png (256 px,
# full-bleed rounded tile) up to 256 px, the 824 px tile inside agent/assets/macicon.png above. The PNGs are
# committed, so building the package needs no ImageMagick; run this after changing the icon.
# Needs ImageMagick (convert). Names follow MRT qualifiers (scale-*, targetsize-*, altform-unplated); build.sh
# indexes them into resources.pri with makepri.
set -euo pipefail
cd "$(dirname "$0")"
icons=../../../agent/assets
out=Assets
rm -rf "$out"
mkdir -p "$out"
png=(-strip -define png:exclude-chunks=date,time -define png:compression-level=9)

# icon <size>: the full-bleed tile at size×size, to stdout as PNG.
icon() {
  if [ "$1" -le 256 ]; then
    convert "$icons/icon.png" -filter Lanczos -resize "$1x$1" "${png[@]}" png:-
  else
    convert "$icons/macicon.png" -crop 824x824+100+100 +repage -filter Lanczos -resize "$1x$1" "${png[@]}" png:-
  fi
}

# canvas <w> <h> <icon size> <file>: the tile centred on a transparent w×h canvas.
canvas() {
  icon "$3" | convert -size "$1x$2" xc:none - -gravity center -composite "${png[@]}" "$4"
}

for s in 100:1 200:2 400:4; do
  scale=${s%%:*} f=${s##*:}
  icon $((44 * f)) >"$out/Square44x44Logo.scale-$scale.png"
  icon $((50 * f)) >"$out/StoreLogo.scale-$scale.png"
  canvas $((150 * f)) $((150 * f)) $((100 * f)) "$out/Square150x150Logo.scale-$scale.png"
  canvas $((310 * f)) $((150 * f)) $((100 * f)) "$out/Wide310x150Logo.scale-$scale.png"
  canvas $((620 * f)) $((300 * f)) $((200 * f)) "$out/SplashScreen.scale-$scale.png"
done
# Taskbar, Start list, Alt+Tab and the title bar pick these; the unplated ones are drawn without the accent plate.
for t in 16 20 24 30 32 36 40 48 60 64 72 80 96 256; do
  icon "$t" >"$out/Square44x44Logo.targetsize-$t.png"
  cp "$out/Square44x44Logo.targetsize-$t.png" "$out/Square44x44Logo.targetsize-${t}_altform-unplated.png"
  cp "$out/Square44x44Logo.targetsize-$t.png" "$out/Square44x44Logo.targetsize-${t}_altform-lightunplated.png"
done
ls "$out" | wc -l
