#!/usr/bin/env bash
# Draw the images that have the logo and words, from the pages in scripts/images,
# with headless Chrome:
#
#   docs/logo/header-{dark,light}.png  the name at the top of the README
#   dist/ogimage.png                   the share image of the repository, to be
#                                      uploaded in its settings, under Social
#                                      preview
#
# Usage: images.sh
# CHROME names the Chrome or Chromium to run when it is not found. The fonts
# come from the web.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"

chrome="${CHROME:-}"
if [[ -z "$chrome" ]]; then
  for c in "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
    "/Applications/Chromium.app/Contents/MacOS/Chromium" \
    google-chrome chromium chromium-browser; do
    if command -v "$c" >/dev/null 2>&1 || [[ -x "$c" ]]; then
      chrome="$c"
      break
    fi
  done
fi
if [[ -z "$chrome" ]]; then
  echo "images: no Chrome found; set CHROME to the browser to run" >&2
  exit 1
fi

profiles="$(mktemp -d)"
trap 'rm -rf "$profiles"' EXIT

# draw PAGE WIDTH HEIGHT SCALE OUT. Each run has a profile of its own, so that a
# Chrome already open does not take it, and the time budget lets the fonts in.
draw() {
  mkdir -p "$(dirname "$5")"
  "$chrome" --headless=new --disable-gpu --hide-scrollbars --no-first-run \
    --user-data-dir="$(mktemp -d "$profiles/XXXXXX")" --force-device-scale-factor="$4" \
    --default-background-color=00000000 --window-size="$2,$3" \
    --timeout=25000 --virtual-time-budget=6000 \
    --screenshot="$5" "file://$root/scripts/images/$1" 2>/dev/null
  echo "images: wrote $5"
}

draw "header.html?theme=dark" 600 200 2 "$root/docs/logo/header-dark.png"
draw "header.html?theme=light" 600 200 2 "$root/docs/logo/header-light.png"
draw ogimage.html 1280 640 1 "$root/dist/ogimage.png"
