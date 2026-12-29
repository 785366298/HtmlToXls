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
/* OfficeArt lengths exclude BIFF headers, CONTINUE and interleaved OBJ.
   Stream directly into the same record buffer in both writer passes. */
static void art_bytes(Writer *w, const void *data, size_t n) {
    const uint8_t *src=data;
    while (n) {
        if (w->length==MAX_RECORD) { finish(w); begin(w,0x003c); }
        unsigned take=MAX_RECORD-w->length;
        if (take>n) take=(unsigned)n;
        if (!w->counting) memcpy(w->record+4+w->length,src,take);
        src+=take; n-=take; w->length+=take;
    }
}
static void art16(Writer *w, unsigned n) {
    uint8_t p[2]; put16(p,n); art_bytes(w,p,2);
}
static void art32(Writer *w, uint32_t n) {
    uint8_t p[4]; put32(p,n); art_bytes(w,p,4);
}
static void art(Writer *w, unsigned version, unsigned instance, unsigned type, uint32_t size) {
    art16(w,version|(instance<<4)); art16(w,type); art32(w,size);
}
/* OfficeArt uses the MD4 file checksum as the 16-byte inline BLIP UID.
   Identity for deduplication is always checked by full byte comparison. */
static void blip_uid(const Media *m, uint8_t uid[16]) {
    static const uint8_t order[3][16]={
        {0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15},
        {0,4,8,12,1,5,9,13,2,6,10,14,3,7,11,15},
        {0,8,4,12,2,10,6,14,1,9,5,13,3,11,7,15}};
    static const uint8_t rotates[3][4]={{3,7,11,19},{3,5,9,13},{3,9,11,15}};
    static const uint32_t add[3]={0,0x5a827999,0x6ed9eba1};
    uint32_t state[4]={0x67452301,0xefcdab89,0x98badcfe,0x10325476};
    size_t padded=(m->size+72)&~(size_t)63;
    for (size_t offset=0;offset<padded;offset+=64) {
        uint8_t block[64]={0};
        if (offset<m->size) {
            size_t take=m->size-offset;
            memcpy(block,m->data+offset,take>64?64:take);
        }
        if (offset<=m->size && m->size-offset<64) block[m->size-offset]=128;
        if (offset+64==padded) put32(block+56,(uint32_t)(m->size*8));
        uint32_t words[16];
        for (unsigned j=0;j<16;++j) {
            const uint8_t *q=block+4*j;
            words[j]=q[0]|(q[1]<<8)|(q[2]<<16)|((uint32_t)q[3]<<24);
        }
        uint32_t a=state[0], b=state[1], c=state[2], d=state[3];
        for (unsigned round=0;round<3;++round) for (unsigned i=0;i<16;++i) {
            unsigned shift=rotates[round][i%4];
            uint32_t f=round==0 ? (b&c)|(~b&d) :
                       round==1 ? (b&c)|(b&d)|(c&d) : b^c^d;
            uint32_t v=a+f+words[order[round][i]]+add[round];
            a=d; d=c; c=b; b=(v<<shift)|(v>>(32-shift));
        }
        state[0]+=a; state[1]+=b; state[2]+=c; state[3]+=d;
    }
    for (unsigned i=0;i<4;++i) put32(uid+4*i,state[i]);
}

static void drawing_group(Writer *w, const Book *b) {
    if (!b->media_count) return;
    unsigned groups=0, last=0;
    for (unsigned i=0;i<b->result->sheets;++i) {
        const Sheet *s=b->sheets[i];
        if (s->image_count) last=1024*(++groups)+(unsigned)s->image_count;
    }
    uint32_t store=(uint32_t)(b->media_bytes+69*b->media_count);
    begin(w,0x00eb);
    art(w,15,0,0xf000,24+8*groups+8+store+26+24);
    art(w,0,0,0xf006,16+8*groups);
    art32(w,last+1); art32(w,groups+1);
    art32(w,b->result->embedded+groups); art32(w,groups);
    unsigned drawing=0;
    for (unsigned i=0;i<b->result->sheets;++i) {
        const Sheet *s=b->sheets[i];
        if (!s->image_count) continue;
        art32(w,++drawing); art32(w,1+(unsigned)s->image_count);
    }
    art(w,15,(unsigned)b->media_count,0xf001,store);
    for (unsigned i=0;i<b->media_count;++i) {
        const Media *m=&b->media[i];
        uint32_t size=(uint32_t)m->size;
        uint8_t uid[16]={0};
        if (!w->counting) blip_uid(m,uid);
        art(w,2,m->format,0xf007,61+size);
        art16(w,m->format*257); art_bytes(w,uid,16); art16(w,0xff);
        art32(w,25+size); art32(w,m->refs); art32(w,0); art32(w,0);
        if (m->format==5) art(w,0,0x46a,0xf01d,17+size);
        else art(w,0,0x6e0,0xf01e,17+size);
        art_bytes(w,uid,16); art_bytes(w,"\xff",1); art_bytes(w,m->data,size);
    }
    art(w,3,3,0xf00b,18);
    art16(w,0xbf); art32(w,0x80008);
    art16(w,0x181); art32(w,0x8000009);
    art16(w,0x1c0); art32(w,0x8000040);
    art(w,0,4,0xf11e,16);
    art32(w,0x800000d); art32(w,0x800000c); art32(w,0x8000017); art32(w,0x100000f7);
    finish(w);
}
static unsigned shape_size(const Image *im) {
    /* SpContainer, Sp, OPT (pib, no line, optional description), anchor and ClientData. */
    return 8+16+8+12+(im->alt_len ? 6+2*(im->alt_len+1) : 0)+26+8;
}
static void drawing_sheet(Writer *w, const Sheet *s, unsigned drawing) {
    if (!s->image_count) return;
    unsigned children=48, root=drawing*1024;
    for (size_t i=0;i<s->image_count;++i) children+=shape_size(&s->images[i]);
    begin(w,0x00ec);
    art(w,15,0,0xf002,24+children);
    art(w,0,drawing,0xf008,8);
    art32(w,1+(unsigned)s->image_count); art32(w,root+(unsigned)s->image_count);
    art(w,15,0,0xf003,children);
    art(w,15,0,0xf004,40);
    art(w,1,0,0xf009,16);
    for (unsigned i=0;i<4;++i) art32(w,0);
    art(w,2,0,0xf00a,8); art32(w,root); art32(w,5);
    for (unsigned i=0;i<s->image_count;++i) {
        const Image *im=&s->images[i];
        if (i) begin(w,0x00ec);
        art(w,15,0,0xf004,shape_size(im)-8);
        art(w,2,75,0xf00a,8); art32(w,root+i+1); art32(w,0xa00);
        unsigned desc=im->alt_len ? (im->alt_len+1)*2 : 0;
        art(w,3,desc?3:2,0xf00b,desc?18+desc:12);
        art16(w,0x4104); art32(w,im->media+1);
        art16(w,0x01ff); art32(w,0x00080000);
        if (desc) {
            art16(w,0x8381); art32(w,desc);
            for (unsigned j=0;j<im->alt_len;++j) art16(w,im->alt[j]);
            art16(w,0);
        }
        art(w,0,0,0xf010,18);
        for (unsigned j=0;j<9;++j) art16(w,im->anchor[j]);
        art(w,0,0,0xf011,0);
        finish(w);
        begin(w,0x005d);
        u16(w,0x0015); u16(w,18); u16(w,8); u16(w,i+1); u16(w,0x6011);
        u32(w,0); u32(w,0); u32(w,0); u16(w,0); u16(w,0); finish(w);
    }
}
static void bof(Writer *w, unsigned type) {
    begin(w,0x0809);
    u16(w,0x0600); u16(w,type); u16(w,0x0dbb); u16(w,1997);
    u32(w,0x41); u32(w,6);
    finish(w);
}
static void font(Writer *w, bool bold, unsigned color) {
    begin(w,0x0031);
    u16(w,200); u16(w,0); u16(w,color); u16(w,bold ? 700 : 400);
    u16(w,0); u8(w,0); u8(w,2); u8(w,1); u8(w,0);
    u8(w,5); u8(w,0);
    for (const char *p="Arial"; *p; ++p) u8(w,(unsigned char)*p);
    finish(w);
}
static void styles(Writer *w) {
    font(w,false,0x7fff);
    font(w,true,9); /* white */
    for (unsigned i=0;i<25;++i) {
        const bool style=i<16, data=i>16, header=data && !(i&1);
        const bool wrap=i==19 || i==20 || i>=23, top=i>=21;
        unsigned grey=22; /* standard BIFF8 light grey */
        begin(w,0x00e0);
        u16(w,header?1:0); u16(w,0); /* General, values always LABELSST */
        u16(w,style?0xfff5:1); /* no quote prefix */
        u8(w,(header?2:1)|(wrap?8:0)|(top?0:0x10));
        u8(w,0); u8(w,0); u8(w,style?0xf4:0xfc);
        u32(w,data ? 0x1111|(grey<<16)|(grey<<23) : 0);
        u32(w,data ? grey|(grey<<7)|(header?1u<<26:0) : 0);
        u16(w,header ? 18|(65<<7) : 0x20c0); /* solid navy */
        finish(w);
    }
    begin(w,0x0293); u16(w,0x8000); u8(w,0); u8(w,0xff); finish(w);
}

/* Workbook-local sheet references and built-in Print_Titles names. */
static void titles(Writer *w, const Book *b) {
    unsigned count=0;
    for (unsigned i=0;i<b->result->sheets;++i) count+=b->sheets[i]->bold;
    if (!count) return;
    begin(w,0x01ae); u16(w,b->result->sheets); u16(w,0x0401); finish(w);
    begin(w,0x0017); u16(w,count);
    for (unsigned i=0;i<b->result->sheets;++i) if (b->sheets[i]->bold) {
        if (w->length+6>MAX_RECORD) { finish(w); begin(w,0x003c); }
        u16(w,0); u16(w,i); u16(w,i);
    }
    finish(w);
    unsigned ref=0;
    for (unsigned i=0;i<b->result->sheets;++i) if (b->sheets[i]->bold) {
        begin(w,0x0018);
        u16(w,0x20); u8(w,0); u8(w,1); u16(w,11);
        u16(w,0); u16(w,i+1); u32(w,0); u8(w,0); u8(w,7);
        u8(w,0x3b); u16(w,ref++); /* ptgArea3d, entire first row */
        u16(w,0); u16(w,0); u16(w,0); u16(w,255);
        finish(w);
    }
}
static void page_setup(Writer *w, const Sheet *s) {
    unsigned width=0;
    for (unsigned i=0;i<s->cols;++i) width+=s->widths[i];
    begin(w,0x0081); u16(w,0x05c1); finish(w); /* WSBOOL fit to page */
    for (unsigned i=0;i<4;++i) {
        begin(w,0x0026+i); u32(w,0); u32(w,0x3fe00000); finish(w); /* 0.5 in */
    }
    begin(w,0x00a1);
    u16(w,9); u16(w,100); u16(w,1); u16(w,1); u16(w,0);
    u16(w,width>90 ? 0 : 2); /* landscape or portrait */
    u16(w,600); u16(w,600);
    for (unsigned i=0;i<2;++i) { u32(w,0); u32(w,0x3fd00000); }
    u16(w,1); finish(w);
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
/* A merged range inherits its right and bottom edges from the outer
   cells. Emit only its perimeter, in row/column order, without materializing
   millions of interior BLANKs for large spans. */
static void cell_row(Writer *w, const Sheet *s, unsigned row, size_t *next,
                     const Cell **active) {
    for (unsigned col=0;col<s->cols;) {
        const Cell *c=*next<s->count ? &s->cells[*next] : NULL;
        if (!s->nmerge) {
            if (!c || c->row!=row) break;
            col=c->col;
        }
        if (c && c->row==row && c->col==col) {
            ++*next;
            if (c->bottom>row) active[col]=c;
        } else if (active[col]) {
            c=active[col];
            if (row==c->bottom) active[col]=NULL;
        } else { ++col; continue; }
        unsigned xf=17+(s->bold && !c->row)+(c->wrap?2:0)+(c->image_count && c->id?4:0);
        for (;col<=c->right;++col) {
            if (row!=c->row && row!=c->bottom && col!=c->col && col!=c->right) continue;
            bool value=c->id && row==c->row && col==c->col;
            begin(w,value ? 0x00fd : 0x0201);
            u16(w,row); u16(w,col); u16(w,xf);
            if (value) u32(w,c->id-1);
            finish(w);
        }
    }
}
static void worksheet(Writer *w, const Sheet *s, bool first, unsigned sheet_index) {
    bof(w,0x0010);
    page_setup(w,s);
    begin(w,0x0225); u16(w,1); u16(w,360); finish(w);
    for (unsigned i=0;i<s->cols;++i) {
        begin(w,0x007d);
        u16(w,i); u16(w,i); u16(w,256u*s->widths[i]);
        u16(w,16); u16(w,2); u16(w,0); finish(w);
    }
    begin(w,0x0200); /* DIMENSIONS */
    u32(w,0); u32(w,s->rows); u16(w,0); u16(w,s->cols); u16(w,0);
    finish(w);
    size_t cell=0;
    const Cell *active[EXCEL_COLS]={0};
    for (uint32_t base=0;base<s->rows;base+=32) {
        unsigned end=base+32<s->rows ? base+32 : s->rows;
        for (uint32_t row=base;row<end;++row) {
            begin(w,0x0208); u16(w,row); u16(w,0); u16(w,s->cols); u16(w,s->heights[row]*15);
            u16(w,0); u16(w,0); u32(w,0x100140); finish(w);
        }
        for (uint32_t row=base;row<end;++row) cell_row(w,s,row,&cell,active);
    }
    drawing_sheet(w,s,sheet_index);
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
    titles(w,b);
    drawing_group(w,b);
    sst(w,b);
    unsigned drawing=0;
    begin(w,0x000a); finish(w);
    for (unsigned i=0; i<b->result->sheets; ++i) {
        Sheet *s = b->sheets[i];
        if (w->counting) s->offset = (uint32_t)w->position;
        if (s->image_count) ++drawing;
        worksheet(w,s,i==0,drawing);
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
