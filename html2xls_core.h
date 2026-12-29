#ifndef HTML2XLS_CORE_H
#define HTML2XLS_CORE_H
#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>

/* All error strings are static UTF-8. The input need not be NUL-terminated. */
typedef struct {
    uint32_t sheets, images, embedded, not_embedded, unique_media;
    uint32_t image_bad, image_unsupported, image_external, image_over_limit;
    uint64_t rows;
    uint32_t error_sheet, error_row, error_col; /* 1-based when available */
    const char *error;
} HtxResult;

/* Write into a private temporary file. Publish it only after success and close. */
typedef bool (*HtxWrite)(void *context, const void *bytes, size_t size);
bool htx_convert(const void *html, size_t size, HtxWrite write_bytes,
                 void *context, HtxResult *result);
#endif
