#include "woff2enc.h"

#include <woff2/encode.h>

#include <cstdlib>

// Thin C wrapper around woff2::ConvertTTFToWOFF2 so cgo can call it.
// Uses the default WOFF2Params (brotli_quality=11, allow_transforms=true),
// which matches the woff2_compress reference tool byte for byte.
static unsigned char *encode(const unsigned char *data, size_t len,
                             size_t *out_len, unsigned char **owned) {
  size_t max = woff2::MaxWOFF2CompressedSize(data, len);
  // calloc, not malloc: the encoder may leave padding bytes untouched within the
  // returned range, so an uninitialized buffer makes the output non-deterministic.
  unsigned char *buf = static_cast<unsigned char *>(std::calloc(max, 1));
  *owned = buf;
  if (buf == nullptr) {
    return nullptr;
  }
  size_t result_len = max;
  woff2::WOFF2Params params;
  if (!woff2::ConvertTTFToWOFF2(data, len, buf, &result_len, params)) {
    std::free(buf);
    *owned = nullptr;
    return nullptr;
  }
  *out_len = result_len;
  return buf;
}

extern "C" unsigned char *woffify_woff2_encode(const unsigned char *data,
                                               size_t len, size_t *out_len) {
  // A C++ exception (std::bad_alloc from the encoder's vectors on a huge or
  // hostile font) must not unwind into Go frames: that aborts the process.
  // Report it as a failed encode instead.
  unsigned char *buf = nullptr;
  try {
    return encode(data, len, out_len, &buf);
  } catch (...) {
    std::free(buf);
    return nullptr;
  }
}
