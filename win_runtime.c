/* Minimal memory operations shared by the two CRT-free Windows builds. */
#include "internal.h"
#include "win_minimal.h"

#ifdef HTX_ZIG
/* Zig 0.13 passes /INCLUDE:_tls_index on Win64 even with -nostdlib.
   Provide the DWORD normally defined by the CRT. We have no static TLS. */
DWORD _tls_index;
#endif

void *malloc(size_t n) {
    return HeapAlloc(GetProcessHeap(),0,n);
}
void *calloc(size_t count, size_t size) {
    if (size && count > SIZE_MAX/size) return NULL;
    return HeapAlloc(GetProcessHeap(),8,count*size);
}
void *realloc(void *ptr, size_t n) {
    return ptr ? HeapReAlloc(GetProcessHeap(),0,ptr,n) : malloc(n);
}
void free(void *ptr) {
    if (ptr) HeapFree(GetProcessHeap(),0,ptr);
}
void *memcpy(void *dst, const void *src, size_t n) {
    unsigned char *out = dst;
    const unsigned char *in = src;
    while (n--) *out++ = *in++;
    return dst;
}
void *memset(void *dst, int value, size_t n) {
    unsigned char *out = dst;
    while (n--) *out++ = (unsigned char)value;
    return dst;
}
int memcmp(const void *a, const void *b, size_t n) {
    const unsigned char *p = a, *q = b;
    while (n--) {
        if (*p != *q) return (int)*p-*q;
        ++p;
        ++q;
    }
    return 0;
}
