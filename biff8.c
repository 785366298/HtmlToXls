#include "internal.h"

#define MAX_RECORD 8224u
#define SECTOR 512u
#define FREESECT 0xffffffffu
#define ENDCHAIN 0xfffffffeu
#define FATSECT  0xfffffffdu
#define DIFSECT  0xfffffffcu

typedef struct {
    HtxWrite write;
    void *ctx;
    bool failed, counting;
    uint64_t position;
    size_t used;
    uint8_t buffer[65536];
    unsigned length;
    uint8_t record[4+MAX_RECORD];
} Writer;

static void put16(uint8_t *p, unsigned v) {
    p[0] = (uint8_t)v;
    p[1] = (uint8_t)(v>>8);
}
static void put32(uint8_t *p, uint32_t v) {
    put16(p,v);
    put16(p+2,v>>16);
}
static void flush(Writer *w) {
    if (w->used && !w->failed && !w->write(w->ctx,w->buffer,w->used)) w->failed = true;
    w->used = 0;
}
static void output(Writer *w, const void *data, size_t size) {
    w->position += size;
    if (w->counting || w->failed) return;
    if (size > sizeof(w->buffer)-w->used) flush(w);
    memcpy(w->buffer+w->used,data,size);
    w->used += size;
}
static void begin(Writer *w, unsigned code) {
    put16(w->record,code);
    w->length = 0;
}
static void u8(Writer *w, unsigned v) {
    w->record[4+w->length++] = (uint8_t)v;
}
static void u16(Writer *w, unsigned v) {
    put16(w->record+4+w->length,v);
    w->length += 2;
}
static void u32(Writer *w, uint32_t v) {
    put32(w->record+4+w->length,v);
    w->length += 4;
}
static void unicode(Writer *w, const uint16_t *s, unsigned n) {
    if (w->counting) w->length += n*2;
    else for (unsigned j=0; j<n; ++j) u16(w,s[j]);
}
static void finish(Writer *w) {
    put16(w->record+2,w->length);
    output(w,w->record,4+w->length);
}
static void bof(Writer *w, unsigned type) {
    begin(w,0x0809);
    u16(w,0x0600); u16(w,type); u16(w,0x0dbb); u16(w,1997);
    u32(w,0x41); u32(w,6);
    finish(w);
}
static void font(Writer *w, bool bold) {
    begin(w,0x0031);
    u16(w,200); u16(w,0); u16(w,0x7fff); u16(w,bold ? 700 : 400);
    u16(w,0); u8(w,0); u8(w,2); u8(w,1); u8(w,0);
    u8(w,5); u8(w,0);
    for (const char *p="Arial"; *p; ++p) u8(w,(unsigned char)*p);
    finish(w);
}
static void styles(Writer *w) {
    font(w,false);
    font(w,true);
    /* Built-in style XFs, then normal and bold cells with text format @. */
    for (unsigned i=0; i<18; ++i) {
        bool style = i < 16;
        begin(w,0x00e0);
        u16(w,i==17); u16(w,style ? 0 : 49); u16(w,style ? 0xfff5 : 1);
        u8(w,0x20); u8(w,0); u8(w,0); u8(w,style ? 0xf4 : 0x0c);
        u32(w,0); u32(w,0); u16(w,0x20c0);
        finish(w);
    }
    begin(w,0x0293);
    u16(w,0x8000); u8(w,0); u8(w,0xff);
    finish(w);
}

/* A CONTINUE inside the characters repeats the UTF-16 encoding flag.
   A CONTINUE between strings starts directly with the next cch. */
static void sst(Writer *w, const Book *b) {
    begin(w,0x00fc);
    u32(w,b->total); u32(w,b->unique);
    for (uint32_t i=0; i<b->unique; ++i) {
        const Shared *s = &b->strings[i];
        if (MAX_RECORD-w->length < 7) {
            finish(w);
            begin(w,0x003c);
        }
        u16(w,s->len); u8(w,1);
        unsigned start=0;
        while (start < s->len) {
            unsigned n = (MAX_RECORD-w->length)/2;
            if (n > s->len-start) n = s->len-start;
            if (n && start+n < s->len && s->data[start+n-1] >= 0xd800 &&
                s->data[start+n-1] <= 0xdbff) --n;
            unicode(w,s->data+start,n);
            start += n;
            if (start < s->len) {
                finish(w);
                begin(w,0x003c);
                u8(w,1);
            }
        }
    }
    finish(w);
}
static void worksheet(Writer *w, const Sheet *s, bool first) {
    bof(w,0x0010);
    for (unsigned i=0; i<s->cols; ++i) {
        begin(w,0x007d); /* COLINFO */
        u16(w,i); u16(w,i); u16(w,256u*(s->widths[i]<8 ? 8 : s->widths[i]));
        u16(w,16); u16(w,2); u16(w,0);
        finish(w);
    }
    begin(w,0x0200); /* DIMENSIONS */
    u32(w,0); u32(w,s->rows); u16(w,0); u16(w,s->cols); u16(w,0);
    finish(w);
    for (size_t i=0; i<s->count; ++i) {
        const Cell *c = &s->cells[i];
        begin(w,c->id ? 0x00fd : 0x0201); /* LABELSST or BLANK */
        u16(w,c->row); u16(w,c->col); u16(w,s->bold && !c->row ? 17 : 16);
        if (c->id) u32(w,c->id-1);
        finish(w);
    }
    begin(w,0x023e); /* WINDOW2 */
    u16(w,first ? 0x07be : 0x01be); u16(w,0); u16(w,0);
    u32(w,0x40); u16(w,0); u16(w,0); u32(w,0);
    finish(w);
    begin(w,0x0041); /* PANE: bottom-left pane active, freeze row 1 */
    u16(w,0); u16(w,1); u16(w,1); u16(w,0); u8(w,2); u8(w,0);
    finish(w);
    begin(w,0x001d); /* SELECTION */
    u8(w,2); u16(w,1); u16(w,0); u16(w,0); u16(w,1);
    u16(w,1); u16(w,1); u8(w,0); u8(w,0);
    finish(w);
    for (size_t i=0; i<s->nmerge;) {
        unsigned n = s->nmerge-i > 1027 ? 1027 : (unsigned)(s->nmerge-i);
        begin(w,0x00e5);
        u16(w,n);
        for (unsigned j=0; j<n; ++j) {
            Merge m = s->merges[i++];
            u16(w,m.top); u16(w,m.bottom); u16(w,m.left); u16(w,m.right);
        }
        finish(w);
    }
    begin(w,0x000a); finish(w);
}
static void workbook(Writer *w, Book *b) {
    bof(w,0x0005);
    begin(w,0x0042); u16(w,1200); finish(w);
    begin(w,0x003d); /* WINDOW1 */
    u16(w,0); u16(w,0); u16(w,16000); u16(w,9000);
    u16(w,0x38); u16(w,0); u16(w,0); u16(w,1); u16(w,600);
    finish(w);
    begin(w,0x0022); u16(w,0); finish(w);
    styles(w);
    for (unsigned i=0; i<b->result->sheets; ++i) {
        Sheet *s = b->sheets[i];
        begin(w,0x0085);
        u32(w,s->offset); u16(w,0); u8(w,s->name_len); u8(w,1);
        unicode(w,s->name,s->name_len);
        finish(w);
    }
    sst(w,b);
    begin(w,0x000a); finish(w);
    for (unsigned i=0; i<b->result->sheets; ++i) {
        Sheet *s = b->sheets[i];
        if (w->counting) s->offset = (uint32_t)w->position;
        worksheet(w,s,i==0);
    }
}

/* CFB v3 layout: Workbook, directory, FAT, optional DIFAT sectors.
   Pad short streams to the mini-stream cutoff so all use ordinary FAT chains. */
typedef struct {
    uint32_t size, data, fat, difat;
} Layout;

static Layout layout(uint32_t size) {
    if (size < 4096) size = 4096;
    Layout l = {size,(size+511)/512,0,0};
    for (;;) {
        uint32_t fat = (l.data+1+l.fat+l.difat+127)/128;
        uint32_t difat = fat <= 109 ? 0 : (fat-109+126)/127;
        if (fat == l.fat && difat == l.difat) return l;
        l.fat = fat;
        l.difat = difat;
    }
}
static uint32_t fat_id(Layout l, uint32_t i) {
    return i < l.fat ? l.data+1+i : FREESECT;
}
static void header(Writer *w, Layout l) {
    uint8_t a[SECTOR] = {0xd0,0xcf,0x11,0xe0,0xa1,0xb1,0x1a,0xe1};
    put16(a+24,0x3e); put16(a+26,3); put16(a+28,0xfffe);
    put16(a+30,9); put16(a+32,6);
    put32(a+44,l.fat); put32(a+48,l.data);
    put32(a+56,4096); put32(a+60,ENDCHAIN);
    put32(a+68,l.difat ? l.data+1+l.fat : ENDCHAIN);
    put32(a+72,l.difat);
    for (unsigned i=0; i<109; ++i) put32(a+76+4*i,fat_id(l,i));
    output(w,a,SECTOR);
}
static void directory_item(uint8_t *a, const char *name, bool root, uint32_t size) {
    unsigned i=0;
    while (name[i]) { put16(a+2*i,(unsigned char)name[i]); ++i; }
    put16(a+64,2*(i+1));
    a[66] = root ? 5 : 2;
    a[67] = 1;
    put32(a+68,FREESECT); put32(a+72,FREESECT); put32(a+76,root ? 1 : FREESECT);
    put32(a+116,root ? ENDCHAIN : 0);
    put32(a+120,size);
}
static void directory_and_fat(Writer *w, Layout l) {
    uint8_t a[SECTOR] = {0};
    directory_item(a,"Root Entry",true,0);
    directory_item(a+128,"Workbook",false,l.size);
    /* Unused entries have no sibling or child directory references. */
    memset(a+256+68,0xff,12);
    memset(a+384+68,0xff,12);
    output(w,a,SECTOR);
    for (uint32_t i=0; i<l.fat; ++i) {
        for (unsigned j=0; j<128; ++j) {
            uint32_t k = i*128+j, entry;
            if (k+1 < l.data) entry = k+1;
            else if (k <= l.data) entry = ENDCHAIN;
            else if (k <= l.data+l.fat) entry = FATSECT;
            else if (k <= l.data+l.fat+l.difat) entry = DIFSECT;
            else entry = FREESECT;
            put32(a+4*j,entry);
        }
        output(w,a,SECTOR);
    }
    for (uint32_t i=0; i<l.difat; ++i) {
        for (unsigned j=0; j<127; ++j) put32(a+4*j,fat_id(l,109+127*i+j));
        put32(a+508,i+1 < l.difat ? l.data+2+l.fat+i : ENDCHAIN);
        output(w,a,SECTOR);
    }
}

bool write_xls(Book *b, HtxWrite write_bytes, void *context) {
    Writer *w = calloc(1,sizeof(*w));
    if (!w) { b->result->error = MEMORY_ERROR; return false; }
    w->counting = true;
    workbook(w,b);
    uint64_t size = w->position;
    if (size > 0x7d000000u) {
        b->result->error = "超出 OLE2 v3 文件大小限制";
        free(w);
        return false;
    }
    Layout l = layout((uint32_t)size);
    w->counting = false;
    w->position = 0;
    w->write = write_bytes;
    w->ctx = context;
    header(w,l);
    workbook(w,b);
    if (w->position != size+SECTOR) w->failed = true;
    static const uint8_t zeroes[4096] = {0};
    output(w,zeroes,(size_t)(l.data*SECTOR-size));
    directory_and_fat(w,l);
    flush(w);
    bool ok = !w->failed;
    if (!ok) b->result->error = "写入 .xls 失败，请检查磁盘空间";
    free(w);
    return ok;
}
