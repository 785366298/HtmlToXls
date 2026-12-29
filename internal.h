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
    uint16_t len, width;
} Shared;
typedef struct {
    uint16_t row, col;
    uint32_t id; /* 1-based SST reference, zero denotes a BLANK */
} Cell;
typedef struct {
    uint16_t top, bottom, left, right;
} Merge;
typedef struct Sheet {
    uint16_t name[NAME_LIMIT+1], name_len;
    uint16_t widths[EXCEL_COLS];
    uint32_t rows, cols, offset;
    bool bold;
    Cell *cells;
    size_t count, capacity;
    Merge *merges;
    size_t nmerge, mcapacity;

    /* Parser state retained while visiting a nested table. */
    struct Sheet *parent;
    Text caption, value;
    bool in_caption, in_row, in_cell;
    uint32_t tr_count, col, colspan, occupied_until[EXCEL_COLS], to_end[EXCEL_COLS];
} Sheet;
typedef struct {
    Sheet **sheets;
    size_t capacity;
    Shared *strings;
    size_t scap, buckets;
    uint32_t *heads;
    uint32_t unique, total;
    HtxResult *result;
} Book;
bool write_xls(Book *book, HtxWrite write_bytes, void *context);
#endif
