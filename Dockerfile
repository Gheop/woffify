# Build a fully static woffify binary and ship it in a scratch image.
#
# HarfBuzz is built minimal (subset only, no freetype/glib/graphite/icu), and
# woff2 and brotli are built as static archives.
# Everything is linked into one static binary with no runtime dependencies.
FROM golang:1.27-alpine@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280 AS build
RUN apk add --no-cache build-base git meson ninja cmake

# Static brotli, pinned to a release + verified SHA. Built from source at -O2:
# the Alpine package encodes 5-6% slower at quality 11 for identical bytes.
ARG BROTLI_TAG=v1.2.1
ARG BROTLI_SHA=db24a98aed38a16de78cc05ca15cdd8dc2a0d92d
RUN git clone --depth 1 --branch "$BROTLI_TAG" https://github.com/google/brotli /brotli \
    && test "$(git -C /brotli rev-parse HEAD)" = "$BROTLI_SHA" \
    && cmake -S /brotli -B /brotli/build -DCMAKE_BUILD_TYPE=None -DCMAKE_C_FLAGS=-O2 \
       -DBUILD_SHARED_LIBS=OFF -DBROTLI_DISABLE_TESTS=ON -DCMAKE_INSTALL_PREFIX=/usr \
    && cmake --build /brotli/build -j \
    && cmake --install /brotli/build

# Minimal static HarfBuzz (subset API only), pinned to a release + verified SHA.
ARG HB_TAG=14.5.0
ARG HB_SHA=863d3f7787c6df18d20e4535c5906bf3eb803bd5
# HarfBuzz tags are annotated: `git clone --branch` on one warns "is not a
# commit", so fetch the tag and check out the commit it points to.
RUN git init -q /hb \
    && git -C /hb fetch -q --depth 1 https://github.com/harfbuzz/harfbuzz tag "$HB_TAG" \
    && test "$(git -C /hb rev-parse "$HB_TAG^{commit}")" = "$HB_SHA" \
    && git -C /hb checkout -q "$HB_SHA"
WORKDIR /hb
RUN meson setup build --default-library=static --buildtype=release \
      -Dfreetype=disabled -Dglib=disabled -Dgobject=disabled -Dicu=disabled \
      -Dcairo=disabled -Dgraphite2=disabled -Dtests=disabled -Ddocs=disabled \
      -Dutilities=disabled \
    && ninja -C build src/libharfbuzz-subset.a src/libharfbuzz.a \
    && cp build/src/libharfbuzz-subset.a build/src/libharfbuzz.a /usr/lib/ \
    && mkdir -p /usr/include/harfbuzz \
    && cp src/hb*.h /usr/include/harfbuzz/ \
    && cp build/src/hb-version.h /usr/include/harfbuzz/ 2>/dev/null || true

# Static woff2 encoder: pinned release, verified SHA and patches, all in the
# script shared with both CIs.
COPY scripts/build-woff2.sh /woff2/scripts/
COPY patches/ /woff2/patches/
RUN /woff2/scripts/build-woff2.sh /usr

WORKDIR /src
COPY go.mod ./
COPY *.go *.cc *.h ./
RUN CGO_ENABLED=1 go build -tags static \
      -ldflags='-s -w -linkmode external -extldflags "-static"' \
      -o /woffify .

FROM scratch
COPY --from=build /woffify /woffify
ENTRYPOINT ["/woffify"]
