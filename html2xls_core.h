#ifndef HTML2XLS_CORE_H
#define HTML2XLS_CORE_H
#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>

/* All error strings are static UTF-8. The input need not be NUL-terminated. */
typedef struct {
    uint32_t sheets, images;
    uint64_t rows;
    const char *error;
} HtxResult;

/* Write into a private temporary file. Publish it only after success and close. */
typedef bool (*HtxWrite)(void *context, const void *bytes, size_t size);
bool htx_convert(const void *html, size_t size, HtxWrite write_bytes,
                 void *context, HtxResult *result);
#endif
