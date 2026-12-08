#!/usr/bin/env bash
# Draws creampi's logo files into assets/brand from the grid in internal/ui/logo.
#   scripts/brand.sh
# The SVGs, PNGs and favicon.ico are drawn by `go run ./scripts/brand` with nothing else installed. The
# social preview has text in it, so this script also needs usvg (installed with resvg) to turn the text
# into outlines, and rsvg-convert to draw social.png, and the Maple Mono ExtraBold font file in
# BRAND_FONT (or found with fc-match). The outlines mean nobody needs the font to look at the result.
# The files are committed: you only run this when the logo changes.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
out="$here/assets/brand"
tmp=$(mktemp -d "${TMPDIR:-${XDG_CACHE_HOME:-$HOME/.cache}}/brand.XXXXXX")
trap 'rm -rf "$tmp"' EXIT
cd "$here"
go run ./scripts/brand -out "$out" -social-src "$tmp/social.src.svg"
font=${BRAND_FONT:-$(fc-match -f '%{file}' 'Maple Mono NF:weight=extrabold' 2>/dev/null || true)}
if [ -z "$font" ] || [ ! -f "$font" ]; then
  echo "brand: Maple Mono ExtraBold was not found (set BRAND_FONT to its .ttf); the social preview was not drawn" >&2
  exit 1
fi
command -v usvg >/dev/null && command -v rsvg-convert >/dev/null || { echo "brand: usvg and rsvg-convert are needed for the social preview" >&2; exit 1; }
usvg --use-font-file "$font" --font-family "Maple Mono NF" "$tmp/social.src.svg" "$out/social.svg"
if grep -q '<text' "$out/social.svg"; then echo "brand: the social preview still has text in it" >&2; exit 1; fi
rsvg-convert -w 1280 -h 640 "$out/social.svg" -o "$out/social.png"
echo "brand: wrote $out"
