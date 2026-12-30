#ifndef HTX_INTERNAL_H
#define HTX_INTERNAL_H
#include "html2xls_core.h"
#ifdef HTX_FREESTANDING
void *malloc(size_t);
void *calloc(size_t, size_t);
void *realloc(void *, size_t);
void free(void *);
void *memcpy(void *, const void *, size_t);
void *memset(void *, int, size_t);
int memcmp(const void *, const void *, size_t);
#else
#include <stdlib.h>
#include <string.h>
#endif

#define EXCEL_ROWS 65536u
#define EXCEL_COLS 256u
#define CELL_LIMIT 32767u
#define NAME_LIMIT 31u
#define MEMORY_ERROR "内存不足，无法完成转换"

typedef struct {
    uint16_t *data;
    size_t len, cap;
    bool space;
} Text;
typedef struct {
    uint16_t *data;
    uint32_t hash, next;
    uint16_t len;
    uint32_t width;
} Shared;
typedef struct {
    uint16_t row, col;
    uint32_t id; /* 1-based SST reference, zero denotes a BLANK */
    uint16_t bottom, right, first_image;
    uint8_t image_count;
    bool wrap;
} Cell;
typedef struct {
    uint16_t top, bottom, left, right;
} Merge;
typedef struct {
    uint8_t *data;
    size_t size;
    uint32_t width, height;
    uint8_t format; /* 5 JPEG, 6 PNG */
    uint32_t refs;
} Media;
typedef struct {
    uint16_t *alt, alt_len, anchor[9];
    uint32_t media;
    uint32_t y, height; /* ideal pixels from the start of the cell */
} Image;
typedef struct Sheet {
    uint16_t name[NAME_LIMIT+1], name_len;
    uint16_t widths[EXCEL_COLS];
    uint32_t rows, cols, offset, index;
    bool bold;
    Cell *cells;
    size_t count, capacity;
    Merge *merges;
    size_t nmerge, mcapacity;
    Image *images;
    size_t image_count, image_capacity;
    uint16_t *heights; /* pixels at 96 dpi */

    /* Parser state retained while visiting a nested table. */
    struct Sheet *parent;
    size_t element_base;
    Text caption, value;
    bool in_caption, in_row, in_cell;
    bool caption_seen;
    unsigned in_cell_images;
    uint8_t group, cell_kind;
    uint32_t tr_count, col, colspan, occupied_until[EXCEL_COLS], to_end[EXCEL_COLS];
} Sheet;
typedef struct {
    Sheet **sheets;
    size_t capacity;
    Shared *strings;
    size_t scap, buckets;
    uint32_t *heads;
    uint32_t unique, total;
    Media *media;
    size_t media_count, media_capacity;
    size_t media_bytes, decoded;
    uint32_t pixels;
    HtxResult *result;
} Book;
bool write_xls(Book *book, HtxWrite write_bytes, void *context);
#endif
