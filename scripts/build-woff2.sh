#!/bin/sh
# Build the woff2 encoder as a static archive: a pinned release, verified by
# SHA, plus the patches in patches/. The Dockerfile and both CIs run this one
# recipe. Debian and Ubuntu ship no woff2 -dev package, and the static image
# needs an archive anyway.
#
# Usage: build-woff2.sh PREFIX [EXTRA_CXXFLAGS...]
# Installs PREFIX/lib/libwoff2enc.a, PREFIX/include/woff2/ and
# PREFIX/lib/pkgconfig/libwoff2enc.pc, for the dynamic build's pkg-config.
set -eu

WOFF2_TAG=v1.0.2
WOFF2_SHA=1bccf208bca986e53a647dfe4811322adb06ecf8

mkdir -p "$1"
prefix=$(cd "$1" && pwd)
shift
patches=$(cd "$(dirname "$0")/../patches" && pwd)
src=$(mktemp -d)
trap 'rm -rf "$src"' EXIT

git clone -q --depth 1 --branch "$WOFF2_TAG" https://github.com/google/woff2 "$src"
test "$(git -C "$src" rev-parse HEAD)" = "$WOFF2_SHA"
# woff2#191 (encoder DoS on untrusted fonts) has no release yet. Apply only
# that fix: later upstream commits change the encoded bytes.
git -C "$src" apply "$patches"/woff2-*.patch

cd "$src"
g++ -O2 -std=c++11 -include cstdint "$@" -Iinclude -c \
  src/woff2_enc.cc src/font.cc src/glyph.cc src/normalize.cc \
  src/transform.cc src/table_tags.cc src/variable_length.cc \
  src/woff2_common.cc src/woff2_out.cc
mkdir -p "$prefix/lib/pkgconfig" "$prefix/include"
ar rcs "$prefix/lib/libwoff2enc.a" ./*.o
cp -r include/woff2 "$prefix/include/"
cat > "$prefix/lib/pkgconfig/libwoff2enc.pc" <<PC
Name: woff2enc
Description: woff2 encoder
Version: ${WOFF2_TAG#v}
Libs: -L$prefix/lib -lwoff2enc -lbrotlienc -lbrotlicommon
Cflags: -I$prefix/include
PC
