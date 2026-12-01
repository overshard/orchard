#!/bin/sh
# Typst reads TrueType only, so the site's own woff2 fonts are unpacked here and
# the variable ones pinned to the weights resume.typ uses.
# Usage: fonts.sh <node_modules> <out dir>. Needs fonttools with brotli.
set -eu
mods=$1
out=$2
ft=${FONTTOOLS:-fonttools}
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$out"

$ft ttLib.woff2 decompress -o "$tmp/schibsted.ttf" \
  "$mods/@fontsource-variable/schibsted-grotesk/files/schibsted-grotesk-latin-wght-normal.woff2"
for w in 600 700 800; do
  $ft varLib.instancer -q --update-name-table -o "$out/schibsted-$w.ttf" "$tmp/schibsted.ttf" wght=$w
done

# Its STAT table has no opsz 16 entry, so the name table is left alone and the
# family comes out as "Newsreader 16pt".
for style in normal italic; do
  $ft ttLib.woff2 decompress -o "$tmp/newsreader-$style.ttf" \
    "$mods/@fontsource-variable/newsreader/files/newsreader-latin-opsz-$style.woff2"
  $ft varLib.instancer -q -o "$out/newsreader-$style.ttf" "$tmp/newsreader-$style.ttf" wght=400 opsz=16
done

for w in 400 500 600; do
  $ft ttLib.woff2 decompress -o "$out/plex-mono-$w.ttf" \
    "$mods/@fontsource/ibm-plex-mono/files/ibm-plex-mono-latin-$w-normal.woff2"
done
