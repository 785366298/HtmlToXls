/* GNU ld wraps only the test executable's allocation calls. The production
   core is compiled unmodified. Simulate a failure at each allocation site. */
#include "html2xls_core.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

void *__real_malloc(size_t);
void *__real_calloc(size_t,size_t);
void *__real_realloc(void *,size_t);
void __real_free(void *);

static size_t live, attempts, reject;
void *__wrap_malloc(size_t n) {
    if (++attempts == reject) return NULL;
    void *p = __real_malloc(n);
    if (p) ++live;
    return p;
}
void *__wrap_calloc(size_t n, size_t w) {
    if (++attempts == reject) return NULL;
    void *p = __real_calloc(n,w);
    if (p) ++live;
    return p;
}
void *__wrap_realloc(void *old, size_t n) {
    if (++attempts == reject) return NULL;
    bool fresh = !old;
    void *p = __real_realloc(old,n);
    if (p && fresh) ++live;
    return p;
}
void __wrap_free(void *p) {
    if (p) {
        assert(live);
        --live;
    }
    __real_free(p);
}
static bool output(void *arg, const void *data, size_t n) {
    assert(data && n);
    *(bool *)arg = true;
    return true;
}
int main(void) {
    const char input[] = "<title>example</title><table><caption>FAKE</caption>"
        "<tr><td rowspan=2><svg><title>FAKE</title></svg><img alt='example'> more text <img src='data:image/png;base64,"
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9\n"
        "HQAAAABJRU5ErkJggg=='>"
        "<img src='data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAkQBADs='>"
        /* Synthetic 1x1 progressive JPEG exercises the AC coefficient map. */
        "<img src='data:image/jpeg;base64,/9j/4AAQSkZJRgABAQAAAQABAAD/2wBDAAgGBgcGBQgHBwcJCQgKDBQNDAsL"
        "DBkSEw8UHRofHh0aHBwgJC4nICIsIxwcKDcpLDAxNDQ0Hyc5PTgyPC4zNDL/wgALCAABAAEBAREA/8QAFAAB"
        "AAAAAAAAAAAAAAAAAAAAB//aAAgBAQAAAAE//8QAFBABAAAAAAAAAAAAAAAAAAAAAP/aAAgBAQABBQJ//8QAFBAB"
        "AAAAAAAAAAAAAAAAAAAAAP/aAAgBAQAGPwJ//8QAFBABAAAAAAAAAAAAAAAAAAAAAP/aAAgBAQABPyF//9oACAEBAAAA"
        "EH//xAAUEAEAAAAAAAAAAAAAAAAAAAAA/9oACAEBAAE/EH//2Q=='><table>"
        "<tr><td>inner</td></tr></table></td><td>example</td></tr>"
        "<tr><td>example</td></tr></table>";
    size_t count = 0;
    do {
        bool wrote = false;
        HtxResult result;
        attempts = 0;
        bool ok = htx_convert(input,strlen(input),output,&wrote,&result);
        if (reject == 0) {
            assert(ok && wrote && attempts>10 && result.embedded==3);
            count = attempts;
        } else {
            assert(!ok && !wrote && result.error);
        }
        assert(!live);
    } while (++reject <= count);
    printf("PASS 逐次注入 %zu 处内存分配失败，未泄漏且未输出\n",count);
    return 0;
}
