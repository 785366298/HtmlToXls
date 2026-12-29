#include "html2xls_core.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

typedef struct {
    size_t count;
    int writes;
    bool reject;
} Sink;

static bool receive(void *arg, const void *bytes, size_t n) {
    Sink *s = arg;
    const unsigned char signature[] = {0xd0,0xcf,0x11,0xe0,0xa1,0xb1,0x1a,0xe1};
    if (!s->writes) assert(n>=8 && memcmp(signature,bytes,8)==0);
    ++s->writes;
    s->count += n;
    return !s->reject;
}

static void check(const void *input, size_t n) {
    HtxResult result;
    Sink sink = {0};
    if (htx_convert(input,n,receive,&sink,&result)) {
        assert(result.sheets && !result.error);
        assert(sink.writes && sink.count>=5632 && sink.count%512==0);
    } else {
        assert(result.error && !sink.writes);
    }
}
static uint32_t next_byte(void) {
    static uint32_t seed = 1;
    seed = 1664525u*seed+1013904223u;
    return seed>>24;
}
int main(void) {
    const char sample[] = "<h1>FAKE</h1><table><caption>example</caption>"
      "<tr><th rowspan='2'>列</th><th>😀</th><tr><td><img alt='FAKE &amp; 图'>"
      "<br>abc&#x1f600;</td></tr></table>";
    HtxResult result;
    Sink sink = {0};
    assert(htx_convert(sample,sizeof(sample)-1,receive,&sink,&result));
    assert(result.rows==2 && result.sheets==1 && result.images==1);
    sink = (Sink){.reject=true};
    assert(!htx_convert(sample,sizeof(sample)-1,receive,&sink,&result));
    assert(result.error && sink.writes==1);
    const char png[]="<table><tr><td><img src='data:image/png;base64,"
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR4nGP4z8DwHwAFAAH/iZk9\r\n"
        "HQAAAABJRU5ErkJggg=&Tab;='>"
        "<img src='data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///&#10;ywAAAAAAQABAAACAkQBADs='></table>";
    sink=(Sink){0};
    assert(htx_convert(png,sizeof(png)-1,receive,&sink,&result));
    assert(result.embedded==2 && !result.not_embedded && result.unique_media==2);
    sink=(Sink){.reject=true};
    assert(!htx_convert(png,sizeof(png)-1,receive,&sink,&result) && sink.writes==1);
    check(NULL,0);
    for (size_t i=0; i<=sizeof(sample); ++i) check(sample,i);
    for (int k=0; k<10000; ++k) {
        unsigned char buf[sizeof(sample)];
        memcpy(buf,sample,sizeof(buf));
        unsigned edits = next_byte()%6+1;
        while (edits--) {
            unsigned pos = next_byte()%(sizeof(buf)-1);
            buf[pos] = (unsigned char)next_byte();
        }
        check(buf,sizeof(buf)-1);
    }
    puts("PASS 核心回调、写入失败、输入截断及 10000 次合成样本变异");
    return 0;
}
