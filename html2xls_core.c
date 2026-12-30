#include "internal.h"

typedef unsigned char Byte;
typedef struct { const Byte *start, *end; } Slice;
typedef struct {
    Slice name, alt, src, colspan, rowspan;
    bool closing, self_closing;
} Tag;
typedef struct {
    Slice name;
    bool svg_children;
} Element;
typedef struct {
    Book book;
    Sheet *sheet;
    Text title, heading;
    Text *outside;
    Element *elements;
    size_t depth, capacity;
} Parser;

static bool in_svg(const Parser *p) {
    return p->depth && p->elements[p->depth-1].svg_children;
}

static bool fail(Book *b, const char *message) {
    b->result->error = message;
    return false;
}

static void *reserve(void *old, size_t *cap, size_t needed, size_t width) {
    if (needed <= *cap) return old;
    size_t n = *cap ? *cap : 16;
    while (n < needed) {
        if (n > SIZE_MAX/2) return NULL;
        n *= 2;
    }
    if (n > SIZE_MAX/width) return NULL;
    void *p = realloc(old, n*width);
    if (p) *cap = n;
    return p;
}

static bool ascii_space(unsigned c) {
    return c == 32 || (c >= 9 && c <= 13);
}
static bool space(uint32_t c) {
    return ascii_space(c) || c == 0xa0 || c == 0x85 || c == 0x1680 ||
           (c >= 0x2000 && c <= 0x200a) || c == 0x2028 || c == 0x2029 ||
           c == 0x202f || c == 0x205f || c == 0x3000;
}
static unsigned lower(unsigned c) {
    return (c >= 'A' && c <= 'Z') ? c+32 : c;
}
static bool alpha(unsigned c) {
    return lower(c) >= 'a' && lower(c) <= 'z';
}
static bool equal(Slice s, const char *word) {
    while (s.start < s.end && *word && lower(*s.start) == (unsigned)*word) {
        ++s.start;
        ++word;
    }
    return s.start == s.end && !*word;
}
static bool is(const Tag *tag, const char *name) {
    return equal(tag->name, name);
}

/* Zero signals invalid UTF-8, including embedded NUL and isolated surrogates. */
static uint32_t utf8(const Byte **at, const Byte *end) {
    const Byte *p = *at;
    uint32_t c = *p++;
    if (c < 128) { *at = p; return c; }
    if (c < 0xc2 || c > 0xf4) return 0;
    unsigned count = c < 0xe0 ? 1 : c < 0xf0 ? 2 : 3;
    if ((size_t)(end-p) < count) return 0;
    c &= 0x7f >> (count+1);
    for (unsigned i=0; i<count; ++i) {
        if ((*p & 0xc0) != 0x80) return 0;
        c = (c << 6) | (*p++ & 63);
    }
    if ((count == 2 && c < 0x800) || (count == 3 && c < 0x10000) ||
        (c >= 0xd800 && c <= 0xdfff) || c > 0x10ffff) return 0;
    *at = p;
    return c;
}

static bool append(Book *b, Text *t, uint32_t c, bool cell) {
    if (space(c)) {
        t->space = t->len != 0;
        return true;
    }
    if (c < 32 || c == 0xfffe || c == 0xffff)
        return fail(b, "文本中有无效控制字符");
    size_t n = t->len + t->space + 1 + (c > 0xffff);
    if (cell && n > CELL_LIMIT)
        return fail(b, "单元格超过 Excel 上限 32767 个 UTF-16 字符");
    uint16_t *data = reserve(t->data, &t->cap, n, sizeof(*data));
    if (!data) return fail(b, MEMORY_ERROR);
    t->data = data;
    if (t->space) data[t->len++] = ' ';
    t->space = false;
    if (c > 0xffff) {
        c -= 0x10000;
        data[t->len++] = (uint16_t)(0xd800 + (c >> 10));
        c = 0xdc00 + (c & 1023);
    }
    data[t->len++] = (uint16_t)c;
    return true;
}

static uint32_t entity(const Byte **at, const Byte *end) {
    const Byte *p = *at;
    if (p == end) return '&';
    if (*p == '#') {
        ++p;
        unsigned base = 10;
        if (p < end && lower(*p) == 'x') { ++p; base = 16; }
        const Byte *first = p;
        uint32_t c = 0;
        while (p < end) {
            unsigned digit;
            if (*p >= '0' && *p <= '9') digit = *p-'0';
            else if (base == 16 && lower(*p) >= 'a' && lower(*p) <= 'f')
                digit = lower(*p)-'a'+10;
            else break;
            if (c <= 0x10ffff) c = c*base + digit;
            ++p;
        }
        if (first == p) return '&';
        *at = p < end && *p == ';' ? p+1 : p;
        /* HTML's legacy numeric references only. The five unmapped C1
           controls keep their code points. Literal UTF-8 takes no detour. */
        if (c>=0x80 && c<=0x9f) {
            static const uint16_t c1[] = {
                0x20ac,0x0081,0x201a,0x0192,0x201e,0x2026,0x2020,0x2021,
                0x02c6,0x2030,0x0160,0x2039,0x0152,0x008d,0x017d,0x008f,
                0x0090,0x2018,0x2019,0x201c,0x201d,0x2022,0x2013,0x2014,
                0x02dc,0x2122,0x0161,0x203a,0x0153,0x009d,0x017e,0x0178
            };
            return c1[c-0x80];
        }
        return c > 0x10ffff || (c >= 0xd800 && c <= 0xdfff) ? 0 : c;
    }
    while (p < end && p-*at < 10 && alpha(*p)) ++p;
    if (p < end && *p == ';') {
        static const struct { char key[11]; uint16_t code; } names[] = {
            {"amp",'&'}, {"lt",'<'}, {"gt",'>'}, {"quot",'"'}, {"apos",39},
            {"AMP",'&'}, {"LT",'<'}, {"GT",'>'}, {"QUOT",'"'},
            {"Lt",0x226a}, {"Gt",0x226b}, {"COPY",169}, {"REG",174},
            {"Tab",9}, {"NewLine",10},
            {"nbsp",0xa0}, {"ensp",0x2002}, {"emsp",0x2003}, {"copy",169}, {"reg",174},
            {"hellip",0x2026}, {"mdash",0x2014}, {"ndash",0x2013}
        };
        size_t n=(size_t)(p-*at);
        for (size_t i=0; i<sizeof(names)/sizeof(*names); ++i) {
            if (!names[i].key[n] && !memcmp(*at,names[i].key,n)) {
                *at = p+1;
                return names[i].code;
            }
        }
    }
    return '&'; /* preserve unrecognized names literally */
}

static bool content(Book *b, Text *t, Slice s, bool cell) {
    while (s.start < s.end) {
        uint32_t c = utf8(&s.start, s.end);
        if (c == '&') c = entity(&s.start, s.end);
        if (!c) return fail(b, "无效字符或数字实体");
        if (!t) {
            if (!space(c)) return fail(b, "表格内有文字位于单元格之外");
        } else if (!append(b, t, c, cell)) return false;
    }
    return true;
}

#include "image_codec.h"

static bool uri_space(unsigned c) {
    return c==' ' || c=='\t' || c=='\r' || c=='\n';
}

/* Decode attribute references once, including punctuation and padding.
   Non-ASCII entities must never turn into valid Base64 bytes or spaces. */
static Byte uri_char(Slice *src) {
    Byte c=*src->start++;
    if (c!='&') return c;
    uint32_t code=entity(&src->start,src->end);
    return code>127 ? '?' : (Byte)code;
}

/* Keep the single-line fast path. Bound only the compacted payload, then
   use the same strict decoder for length, alphabet and padding checks. */
static ImageStatus image_payload(Book *b, Slice src, Media *m) {
    const Byte *q=src.start;
    while (q<src.end && *q!='&' && !uri_space(*q)) ++q;
    if (q==src.end) return decode64(b,src,m);
    size_t capacity=(size_t)(src.end-src.start);
    if (capacity>MAX_BASE64_CHARS) capacity=MAX_BASE64_CHARS;
    Byte *compact=malloc(capacity);
    if (!compact) return NO_MEMORY;
    size_t n=0;
    while (src.start<src.end) {
        Byte c=uri_char(&src);
        if (uri_space(c)) continue;
        if (n==capacity) { free(compact); return LIMIT; }
        compact[n++]=c;
    }
    ImageStatus status=decode64(b,(Slice){compact,compact+n},m);
    free(compact);
    return status;
}

static ImageStatus image_source(Book *b, Sheet *s, Slice src, Media *m) {
    if (!src.start) return UNSUPPORTED;
    while (src.start<src.end && uri_space(src.end[-1])) --src.end;
    /* Longest supported header including its comma. Classify the source
       before allocating or applying the Base64 size limit. */
    Byte header[sizeof("data:image/jpeg;base64,")-1];
    size_t n=0;
    while (src.start<src.end && n<sizeof(header)) {
        Byte c=uri_char(&src);
        if (!n && uri_space(c)) continue;
        header[n++]=c;
        if (c==',') break;
    }
    if (!n) return UNSUPPORTED;
    if (n<5 || !equal((Slice){header,header+5},"data:")) return EXTERNAL;
    if (b->result->embedded>=1000 || s->image_count>=500 || s->in_cell_images>=MAX_CELL_IMAGES)
        return LIMIT;
    bool comma=header[n-1]==',';
    Slice prefix={header+5,header+n-comma};
    bool png=equal(prefix,"image/png;base64"), jpeg=equal(prefix,"image/jpeg;base64");
    if (!png && !jpeg && !equal(prefix,"image/gif;base64")) return UNSUPPORTED;
    if (!comma) return BAD;
    ImageStatus status=image_payload(b,src,m);
    if (status!=GOOD) return status;
    m->format=jpeg ? 5 : 6;
    return png ? png_info(b,m) : jpeg ? jpeg_info(b,m) : gif_info(b,m);
}

static ImageStatus embed(Book *b, Sheet *s, Slice src, Text *alt) {
    Media media={0};
    ImageStatus status=image_source(b,s,src,&media);
    if (status!=GOOD) { free(media.data); return status; }
    size_t id=0;
    while (id<b->media_count) {
        const Media *old=&b->media[id];
        if (old->size==media.size && !memcmp(old->data,media.data,media.size)) break;
        ++id;
    }
    if (id==b->media_count) {
        if (media.size>MAX_TOTAL-b->media_bytes) { free(media.data); return LIMIT; }
        Media *list=reserve(b->media,&b->media_capacity,id+1,sizeof(*list));
        if (!list) { free(media.data); return NO_MEMORY; }
        b->media=list;
        b->media_bytes+=media.size;
        b->media[b->media_count++]=media;
        b->result->unique_media=(uint32_t)b->media_count;
    } else free(media.data);
    Image *list=reserve(s->images,&s->image_capacity,s->image_count+1,sizeof(*list));
    if (!list) return NO_MEMORY;
    s->images=list;
    s->images[s->image_count++]=(Image){.media=(uint32_t)id,.alt=alt->data,.alt_len=(uint16_t)alt->len};
    alt->data=NULL;
    ++b->media[id].refs;
    ++s->in_cell_images;
    ++b->result->embedded;
    return GOOD;
}
static bool image(Parser *p, Slice alt, Slice src) {
    Book *b=&p->book;
    HtxResult *r=b->result;
    if (r->images==UINT32_MAX) return fail(b,"图片计数超出上限");
    ++r->images;
    Text a={0}, *v=&p->sheet->value;
    if (alt.start && !content(b,&a,alt,true)) { free(a.data); return false; }
    ImageStatus status=embed(b,p->sheet,src,&a);
    if (status==GOOD) return true;
    if (status==NO_MEMORY) { free(a.data); return fail(b,MEMORY_ERROR); }
    if (status==LIMIT) ++r->image_over_limit;
    else if (status==EXTERNAL) ++r->image_external;
    else if (status==UNSUPPORTED) ++r->image_unsupported;
    else ++r->image_bad;
    ++r->not_embedded;
    bool ok=append(b,v,'[',true) && append(b,v,0x56fe,true) && append(b,v,0x7247,true);
    if (ok && a.len) {
        ok=append(b,v,':',true) && append(b,v,' ',true);
        for (size_t i=0;ok && i<a.len;++i) ok=append(b,v,a.data[i],true);
    }
    free(a.data);
    return ok && append(b,v,']',true);
}

/* Width in tenths of a digit, before font weight and cell padding. */
static unsigned width(const Text *t) {
    unsigned n=0;
    for (size_t i=0;i<t->len;++i) {
        unsigned c=t->data[i];
        if ((c>=0xdc00 && c<=0xdfff) || (c>=0x300 && c<=0x36f) ||
            c==0x200d || (c>=0xfe00 && c<=0xfe0f)) continue;
        if ((c>=0x1100 && c<=0x115f) || (c>=0x2e80 && c<=0xa4cf) ||
            (c>=0xac00 && c<=0xdbff) || (c>=0xf900 && c<=0xfaff) ||
            (c>=0xfe10 && c<=0xfe6f) || (c>=0xff01 && c<=0xff60)) n+=20;
        else if (c=='W' || c=='@') n+=19;
        else if (c=='M' || c=='m') n+=17;
        else if (c=='w' || c=='%' || (c>='A' && c<='Z')) n+=14;
        else n+=10;
    }
    return n;
}

static unsigned text_units(const Book *b, const Sheet *s, const Cell *c) {
    if (!c->id) return 0;
    unsigned n=b->strings[c->id-1].width;
    return ((s->bold && !c->row ? (n*112+99)/100 : n)+9)/10;
}
static unsigned minimum(unsigned a, unsigned b) { return a<b ? a : b; }
static unsigned maximum(unsigned a, unsigned b) { return a>b ? a : b; }

/* Calc's XLS import for our Arial 10 integer COLINFO widths. At 96 dpi
   there are 15 twips per pixel. Never round individual columns to pixels. */
enum { DIGIT_TWIPS=111, PIXEL_TWIPS=15 };
static unsigned col_twips(const Sheet *s, unsigned col) {
    return DIGIT_TWIPS*s->widths[col]-1;
}
static void horizontal_edge(const Sheet *s, const Cell *c, unsigned x, bool right, uint16_t *a) {
    unsigned col=c->col, offset=x*PIXEL_TWIPS;
    while (col<c->right && offset>=col_twips(s,col)) offset-=col_twips(s,col++);
    /* Calc includes the final horizontal division on import. Put the
       target between the native and inclusive edges. The largest possible
       combined error is 1.5 divisions at width 80 (less than 0.87 px). */
    unsigned w=col_twips(s,col), dx=(offset*1024+(right ? 0 : w/2))/w;
    if (dx==1024 && col<c->right) { ++col; dx=0; }
    a[0]=(uint16_t)col; a[1]=(uint16_t)minimum(1023,dx);
}

/* Return signed rounding error in 1/256 px. For integer pixel targets
   and rows below 512 px, the nearest division always lies in 0..255. */
static int vertical_edge(const Sheet *s, unsigned row, unsigned y, uint16_t *a) {
    while (row+1<s->rows && y>=s->heights[row]) y-=s->heights[row++];
    unsigned h=s->heights[row];
    a[0]=(uint16_t)row;
    a[1]=(uint16_t)((y*256+h/2)/h);
    return (int)(a[1]*h)-(int)(y*256);
}
static unsigned magnitude(int value) {
    return (unsigned)(value<0 ? -value : value);
}
static unsigned vertical_anchor(const Sheet *s, unsigned row, Image *im) {
    uint16_t *top=im->anchor+3, *bottom=im->anchor+7;
    int t=vertical_edge(s,row,im->y,top);
    int b=vertical_edge(s,row,im->y+im->height,bottom);
    int error=b-t;
    if (magnitude(error)>=256) {
        /* Try the adjacent divisions, but never trade an accurate lower
           edge for an inaccurate one just to improve the height. */
        int step=error>0 ? 1 : -1;
        int next_t=t+step*s->heights[top[0]], next_b=b-step*s->heights[bottom[0]];
        bool collapsed=top[0]==bottom[0] && top[1]==bottom[1];
        if (magnitude(next_b)<=256 && magnitude(next_b)<magnitude(next_t)) {
            bottom[1]=(uint16_t)(bottom[1]-step);
            if (bottom[1]==256) { ++bottom[0]; bottom[1]=0; }
            b=next_b;
        } else if (magnitude(next_t)<=256 || collapsed) {
            top[1]=(uint16_t)(top[1]+step);
            if (top[1]==256) { ++top[0]; top[1]=0; }
            t=next_t;
        }
    }
    return maximum(maximum(magnitude(t),magnitude(b)),magnitude(b-t));
}

enum { IMAGE_ROW_LIMIT=511 };
static void fit_anchors(Sheet *s) {
    /* Images are in cell order. Work upwards so merged anchors see final
       heights below them. Try a little extra padding only if the original
       grid cannot keep both edges and the height below a pixel of error. */
    for (size_t end=s->image_count;end;) {
        size_t start=end-1;
        unsigned row=s->images[start].anchor[3];
        while (start && s->images[start-1].anchor[3]==row) --start;
        unsigned best=s->heights[row], limit=minimum(best+8,IMAGE_ROW_LIMIT);
        unsigned score=UINT32_MAX;
        for (unsigned h=best;h<=limit;++h) {
            s->heights[row]=(uint16_t)h;
            unsigned worst=0;
            for (size_t i=start;i<end;++i)
                worst=maximum(worst,vertical_anchor(s,row,&s->images[i]));
            if (worst<score) { best=h; score=worst; }
            /* Calc rounds both edges to 0.01 mm. Leave one such unit
               (96/2540 px, rounded up to 10/256 px) for the difference. */
            if (score<=256-10) break;
        }
        if (best!=s->heights[row]) {
            s->heights[row]=(uint16_t)best;
            for (size_t i=start;i<end;++i) vertical_anchor(s,row,&s->images[i]);
        }
        end=start;
    }
}
static unsigned pack(const Book *b, Sheet *s, Cell *c, unsigned width_px,
                     unsigned top, unsigned max_height, bool place) {
    unsigned x=4, y=top+4, line=0;
    for (unsigned i=0;i<c->image_count;++i) {
        Image *im=&s->images[c->first_image+i];
        const Media *m=&b->media[im->media];
        unsigned w=m->width, h=m->height;
        if (w>width_px-8) {
            h=maximum(1,(unsigned)(((uint64_t)h*(width_px-8)+w/2)/w));
            w=width_px-8;
        }
        if (h>max_height) {
            w=maximum(1,(unsigned)(((uint64_t)w*max_height+h/2)/h));
            h=max_height;
        }
        if (x+w+4>width_px) { x=4; y+=line+4; line=0; }
        if (place) {
            uint16_t *a=im->anchor;
            horizontal_edge(s,c,x,false,a+1);
            horizontal_edge(s,c,x+w,true,a+5);
            a[3]=c->row; /* starting row until fit_anchors places the edges */
            im->y=y;
            im->height=h;
        }
        x+=w+4; line=maximum(line,h);
    }
    return y+line+4;
}
static bool layout_sheet(Book *b, Sheet *s) {
    if (!s->rows) return true;
    s->heights=malloc(s->rows*sizeof(*s->heights));
    if (!s->heights) return fail(b,MEMORY_ERROR);
    for (unsigned r=0;r<s->rows;++r) s->heights[r]=!r && s->bold ? 32 : 24;
    for (unsigned j=0;j<s->cols;++j) s->widths[j]=4;
    size_t merge=0;
    for (size_t i=0;i<s->count;++i) {
        Cell *c=&s->cells[i];
        c->right=c->col; c->bottom=c->row;
        if (merge<s->nmerge && s->merges[merge].top==c->row && s->merges[merge].left==c->col) {
            c->right=s->merges[merge].right;
            c->bottom=s->merges[merge++].bottom;
        }
        if (c->id || c->image_count)
            for (unsigned j=c->col;j<=c->right;++j) if (s->widths[j]<8) s->widths[j]=8;
    }
    /* Size unmerged columns first. Merges only contribute the remaining deficit. */
    for (unsigned pass=0;pass<2;++pass) for (size_t i=0;i<s->count;++i) {
        Cell *c=&s->cells[i];
        if ((c->right!=c->col)!=pass) continue;
        unsigned want=text_units(b,s,c)+3, pixels=4, have=0;
        for (unsigned k=0;k<c->image_count;++k)
            pixels+=b->media[s->images[c->first_image+k].media].width+4;
        /* Invert the rounded total width used by pack, including one
           twip per column lost on import. */
        unsigned columns=c->right-c->col+1;
        want=maximum(want,(pixels*PIXEL_TWIPS+columns-PIXEL_TWIPS/2+DIGIT_TWIPS-1)/DIGIT_TWIPS);
        for (unsigned j=c->col;j<=c->right;++j) have+=s->widths[j];
        while (want>have) {
            unsigned before=have;
            for (unsigned j=c->col;j<=c->right && want>have;++j) {
                unsigned add=minimum(80-s->widths[j],(want-have+c->right-j)/(c->right-j+1));
                s->widths[j]+=(uint16_t)add; have+=add;
            }
            if (before==have) break;
        }
    }
    /* ClientAnchor has 256 vertical divisions. Limit only rows covered by
       image cells to 511 px. Size text first so a tall neighbour cannot
       enlarge these rows again after packing, then use the final grid. */
    enum { SIZE_TEXT, SIZE_IMAGES, PLACE_IMAGES };
    for (unsigned pass=SIZE_TEXT;pass<=PLACE_IMAGES;++pass) for (size_t i=0;i<s->count;++i) {
        Cell *c=&s->cells[i];
        if ((pass==SIZE_TEXT) != (c->image_count==0)) continue;
        unsigned chars=0, twips=0, text=text_units(b,s,c);
        for (unsigned j=c->col;j<=c->right;++j) {
            chars+=s->widths[j]; twips+=col_twips(s,j);
        }
        unsigned lines=(text+chars-4)/(chars-3);
        c->wrap=lines>1;
        unsigned max_row=c->image_count ? IMAGE_ROW_LIMIT : 544;
        unsigned rows=c->bottom-c->row+1, limit=rows*max_row;
        unsigned want=minimum(limit,lines*((s->bold && !c->row)?32:24));
        if (c->image_count) {
            unsigned pixels=(twips+PIXEL_TWIPS/2)/PIXEL_TWIPS;
            unsigned top=minimum(want,limit-80), cap=limit-top-8;
            while ((want=pack(b,s,c,pixels,top,cap,false))>limit) cap/=2;
            if (pass==PLACE_IMAGES) pack(b,s,c,pixels,top,cap,true);
        }
        if (pass==PLACE_IMAGES || (pass==SIZE_TEXT && want<=24)) continue;
        unsigned have=0;
        for (unsigned r=c->row;r<=c->bottom;++r) {
            s->heights[r]=(uint16_t)minimum(s->heights[r],max_row);
            have+=s->heights[r];
        }
        while (want>have) {
            for (unsigned r=c->row;r<=c->bottom && want>have;++r) {
                unsigned add=minimum(max_row-s->heights[r],(want-have+c->bottom-r)/(c->bottom-r+1));
                s->heights[r]+=(uint16_t)add; have+=add;
            }
        }
    }
    fit_anchors(s);
    return true;
}

static bool intern(Book *b, Text *t, uint32_t *id) {
    if (!t->len) { *id = 0; return true; }
    if (b->total == UINT32_MAX) return fail(b,"工作簿单元格过多");
    ++b->total;
    if (b->unique >= b->buckets) {
        size_t n = b->buckets ? b->buckets*2 : 256;
        uint32_t *heads = calloc(n,sizeof(*heads));
        if (!heads) return fail(b,MEMORY_ERROR);
        for (uint32_t i=0; i<b->unique; ++i) {
            Shared *s = &b->strings[i];
            size_t slot = s->hash % n;
            s->next = heads[slot];
            heads[slot] = i+1;
        }
        free(b->heads);
        b->heads = heads;
        b->buckets = n;
    }
    uint32_t h = 2166136261u;
    for (size_t i=0; i<t->len; ++i) h = (h ^ t->data[i]) * 16777619u;
    size_t slot = h % b->buckets, bytes = t->len*sizeof(uint16_t);
    for (uint32_t k=b->heads[slot]; k; k=b->strings[k-1].next) {
        Shared *s = &b->strings[k-1];
        if (s->hash == h && s->len == t->len && !memcmp(t->data,s->data,bytes)) {
            *id = k;
            return true;
        }
    }
    Shared *items = reserve(b->strings,&b->scap,b->unique+1,sizeof(*items));
    if (!items) return fail(b,MEMORY_ERROR);
    b->strings = items;
    uint16_t *copy = malloc(bytes);
    if (!copy) return fail(b,MEMORY_ERROR);
    memcpy(copy,t->data,bytes);
    items[b->unique] = (Shared){copy,h,b->heads[slot],(uint16_t)t->len,width(t)};
    *id = b->heads[slot] = ++b->unique;
    return true;
}

static bool start_table(Parser *p) {
    Book *b = &p->book;
    if (b->result->sheets >= 65535) return fail(b,"工作表过多");
    if (p->sheet && !p->sheet->in_cell)
        return fail(b,"嵌套表格必须放在单元格内");
    Sheet **sheets = reserve(b->sheets,&b->capacity,b->result->sheets+1,sizeof(*sheets));
    if (!sheets) return fail(b,MEMORY_ERROR);
    b->sheets = sheets;
    Sheet *s = calloc(1,sizeof(*s));
    if (!s) return fail(b,MEMORY_ERROR);
    s->parent = p->sheet;
    s->element_base = p->depth;
    s->index=b->result->sheets+1;
    b->sheets[b->result->sheets++] = p->sheet = s;
    return true;
}

static bool span(Slice a, uint32_t *out, uint32_t limit) {
    if (!a.start) { *out = 1; return true; }
    bool digits=false, trailing=false;
    uint32_t n = 0;
    while (a.start < a.end) {
        uint32_t c = *a.start++;
        if (c=='&') c=entity(&a.start,a.end);
        if (ascii_space(c)) { trailing=digits; continue; }
        if (trailing || c < '0' || c > '9') return false;
        digits=true;
        n = n*10+c-'0';
        if (n > limit) return false;
    }
    if (!digits) return false;
    *out = n;
    return true;
}

static bool end_cell(Parser *p) {
    Sheet *s = p->sheet;
    if (!s->in_cell) return true;
    Book *b = &p->book;
    Cell *cells = reserve(s->cells,&s->capacity,s->count+1,sizeof(*cells));
    if (!cells) return fail(b,MEMORY_ERROR);
    s->cells = cells;
    uint32_t id;
    if (!intern(b,&s->value,&id)) return false;
    cells[s->count++] = (Cell){.row=(uint16_t)(s->tr_count-1),.col=(uint16_t)s->col,.id=id,
        .first_image=(uint16_t)(s->image_count-s->in_cell_images),.image_count=(uint8_t)s->in_cell_images};
    s->col += s->colspan;
    if (s->cols < s->col) s->cols = s->col;
    s->value.len = 0;
    s->value.space = s->in_cell = false;
    s->cell_kind = 0;
    s->in_cell_images=0;
    return true;
}

static bool start_cell(Parser *p, const Tag *tag) {
    Sheet *s = p->sheet;
    Book *b = &p->book;
    if (!s->in_row) return fail(b,"单元格缺少 tr 行标签");
    if (!end_cell(p)) return false;
    uint32_t row = s->tr_count-1, height, width;
    while (s->col < EXCEL_COLS && s->occupied_until[s->col] > row) ++s->col;
    if (!span(tag->rowspan,&height,EXCEL_ROWS) || !span(tag->colspan,&width,EXCEL_COLS)
        || !width || row+height > EXCEL_ROWS || s->col+width > EXCEL_COLS)
        return fail(b,"跨度无效或超出 .xls 上限（65536 行、256 列）");
    uint32_t until = height ? row+height : EXCEL_ROWS;
    for (uint32_t j=s->col; j<s->col+width; ++j) {
        if (s->occupied_until[j] > row) return fail(b,"合并单元格重叠");
        s->occupied_until[j] = until;
    }
    if (height != 1 || width > 1) {
        Merge *m = reserve(s->merges,&s->mcapacity,s->nmerge+1,sizeof(*m));
        if (!m) return fail(b,MEMORY_ERROR);
        s->merges = m;
        m[s->nmerge++] = (Merge){(uint16_t)row,(uint16_t)(until-1),
                                 (uint16_t)s->col,(uint16_t)(s->col+width-1)};
        if (!height) s->to_end[s->col] = (uint32_t)s->nmerge;
    }
    if (row+height > s->rows) s->rows = row+height;
    if (!row && is(tag,"th")) s->bold = true;
    s->colspan = width;
    s->cell_kind = is(tag,"th") ? 2 : 1;
    s->in_cell = true;
    return true;
}

/* At an implicit table tail a positive span may have extended the group
   beyond the last tr. At all explicit boundaries these counts must agree. */
static bool end_group(Book *b, Sheet *s, bool implicit_tail) {
    if (!implicit_tail && s->rows > s->tr_count)
        return fail(b,"rowspan 不能跨越 thead、tbody 或 tfoot 行组");
    for (unsigned i=0; i<EXCEL_COLS; ++i) {
        if (!s->to_end[i]) continue;
        Merge *m = &s->merges[s->to_end[i]-1];
        m->bottom = (uint16_t)(s->rows-1);
        for (unsigned j=m->left; j<=m->right; ++j) s->occupied_until[j] = s->rows;
        s->to_end[i] = 0;
    }
    return true;
}

static bool table_tag(Parser *p, const Tag *tag) {
    Sheet *s = p->sheet;
    Book *b = &p->book;
    if (is(tag,"table") || is(tag,"thead") || is(tag,"tbody") || is(tag,"tfoot")) {
        if (s->in_caption) return fail(b,"表格标题未正确结束");
        if (!end_cell(p)) return false;
        s->in_row = false; /* both td and tr may end implicitly */
        uint8_t group = is(tag,"thead") ? 1 : is(tag,"tbody") ? 2 : is(tag,"tfoot") ? 3 : 0;
        if (group && tag->closing && s->group != group)
            return fail(b,"行组结束标签不匹配");
        if (!end_group(b,s,!group && !s->group)) return false;
        s->group = tag->closing ? 0 : group;
        if (is(tag,"table")) {
            size_t n = 0;
            for (size_t i=0; i<s->nmerge; ++i) {
                Merge m = s->merges[i];
                if (m.top != m.bottom || m.left != m.right) s->merges[n++] = m;
            }
            s->nmerge = n;
            if (!layout_sheet(b,s)) return false;
            b->result->rows += s->rows;
            p->sheet = s->parent;
        }
    } else if (is(tag,"caption")) {
        if (s->in_row || (tag->closing ? !s->in_caption : s->caption_seen))
            return fail(b,"caption 标签位置不正确");
        if (tag->closing) s->in_caption = false;
        else { s->in_caption = true; s->caption_seen = true; }
        s->caption.space = s->caption.len != 0;
    } else if (is(tag,"tr")) {
        if (s->in_caption || (tag->closing && !s->in_row))
            return fail(b,"tr 标签位置不正确");
        if (!end_cell(p)) return false;
        if (!tag->closing && s->in_row) s->in_row = false; /* omitted </tr> */
        s->in_row = !tag->closing;
        if (s->in_row) {
            if (++s->tr_count > EXCEL_ROWS) return fail(b,"超过 .xls 上限 65536 行");
            if (s->tr_count > s->rows) s->rows = s->tr_count;
            s->col = 0;
        }
    } else if (is(tag,"td") || is(tag,"th")) {
        if (!tag->closing) return start_cell(p,tag);
        if (!s->in_cell) return fail(b,"单元格结束标签不匹配");
        if ((is(tag,"td") && s->cell_kind != 1) ||
            (is(tag,"th") && s->cell_kind != 2))
            return fail(b,"td/th 结束标签不匹配");
        return end_cell(p);
    } else if (is(tag,"img") && !tag->closing) {
        if (!s->in_cell) return fail(b,"表格中的图片缺少单元格");
        return image(p,tag->alt,tag->src);
    }
    return true;
}

static bool attribute(Tag *tag, Slice key, Slice value) {
    Slice *slot = NULL;
    if (equal(key,"alt")) slot = &tag->alt;
    else if (equal(key,"src")) slot = &tag->src;
    else if (equal(key,"colspan")) slot = &tag->colspan;
    else if (equal(key,"rowspan")) slot = &tag->rowspan;
    if (slot) {
        if (slot->start) return false;
        *slot = value;
    }
    return true;
}

/* HTML names in this parser start with an ASCII letter.  Once that first
   character has been seen, valid UTF-8 code points are accepted in custom
   inline names as well as the historical ASCII punctuation.  The document
   has already passed the UTF-8 validation pass, so stepping a code point here
   cannot hide malformed input. */
static bool name_codepoint(uint32_t c) {
    return (c >= 0x80 && !space(c) && c >= 0x20 && c != 0xfffe && c != 0xffff) ||
           alpha(c) || (c >= '0' && c <= '9') || c == '-' || c == '_' ||
           c == ':' || c == '.';
}
static bool name_char(unsigned c) {
    return alpha(c) || (c >= '0' && c <= '9') || c == '-' || c == '_' ||
           c == ':' || c == '.';
}
static bool read_tag(const Byte **position, const Byte *end, Tag *tag) {
    const Byte *p = *position+1;
    if (*p == '/') { tag->closing = true; ++p; }
    tag->name.start = p;
    while (p < end) {
        const Byte *next=p;
        uint32_t c=utf8(&next,end);
        if (!c || !name_codepoint(c)) break;
        p=next;
    }
    tag->name.end = p;
    if (p < end && !ascii_space(*p) && *p != '>' && *p != '/') return false;
    if (tag->name.start == tag->name.end) return false;
    for (;;) {
        while (p < end && ascii_space(*p)) ++p;
        if (p == end) return false;
        if (*p == '>') { *position = p+1; return true; }
        if (*p == '/' && p+1 < end && p[1] == '>') {
            tag->self_closing = true;
            *position = p+2;
            return true;
        }
        const Byte *first = p;
        while (p < end && !ascii_space(*p) && *p != '=' && *p != '>' && *p != '/') {
            if (*p == '<' || *p == '"' || *p == 39) return false;
            ++p;
        }
        if (first == p) return false;
        if (tag->closing) return false;
        Slice key = { first,p }, value = { p,p };
        while (p < end && ascii_space(*p)) ++p;
        if (p < end && *p == '=') {
            ++p;
            while (p < end && ascii_space(*p)) ++p;
            if (p == end || *p == '>') return false;
            if (*p == '"' || *p == 39) {
                unsigned quote = *p++;
                value.start = p;
                while (p < end && *p != quote) {
                    if (*p == '<') return false; /* avoid swallowing a following cell */
                    ++p;
                }
                if (p == end) return false;
                value.end = p++;
                if (p < end && !ascii_space(*p) && *p != '>' && *p != '/') return false;
            } else {
                /* A slash belongs to an unquoted value until whitespace or '>'. */
                value.start = p;
                while (p < end && !ascii_space(*p) && *p != '>') {
                    if (*p == '<' || *p == '"' || *p == 39) return false;
                    ++p;
                }
                value.end = p;
            }
        }
        if (!attribute(tag,key,value)) return false;
    }
}

static bool comment(Book *b, const Byte **position, const Byte *end) {
    const Byte *body=*position+4;
    if ((body<end && *body=='>') || (end-body>=2 && body[0]=='-' && body[1]=='>'))
        return fail(b,"HTML 注释开头有误");
    for (const Byte *q=body;end-q>=3;++q) {
        if (q[0]!='-' || q[1]!='-') continue;
        /* Check the terminator before looking back for a nested opener.
           The final two dashes are not part of a body ending in "<!". */
        if (q[2]=='>') {
            *position=q+3;
            return true;
        }
        if ((end-q>=4 && q[2]=='!' && q[3]=='>') ||
            (q-body>=2 && q[-2]=='<' && q[-1]=='!'))
            return fail(b,"HTML 注释结束有误或含嵌套注释");
    }
    return fail(b,"HTML 注释未闭合");
}

static bool skip_cdata(Book *b, const Byte **position, const Byte *end) {
    const Byte *q=*position+9;
    while (end-q>=3 && !(q[0]==']' && q[1]==']' && q[2]=='>')) ++q;
    if (end-q<3) return fail(b,"CDATA 未闭合");
    *position=q+3;
    return true;
}

static bool raw_element(Book *b, const Byte **position, const Byte *end,
                        Slice name, bool svg, Slice *body) {
    const Byte *p = *position;
    size_t n = (size_t)(name.end-name.start);
    while (p<end) {
        if (*p!='<') { ++p; continue; }
        /* In SVG only, a matching close inside one of these regions is
           literal. Consume the whole region before searching again. */
        if (svg && end-p>=9 && !memcmp(p,"<![CDATA[",9)) {
            if (!skip_cdata(b,&p,end)) return false;
            continue;
        }
        if (svg && end-p>=4 && !memcmp(p,"<!--",4)) {
            if (!comment(b,&p,end)) return false;
            continue;
        }
        if ((size_t)(end-p)>=n+3 && p[1]=='/') {
            size_t i=0;
            while (i<n && lower(p[i+2]) == lower(name.start[i])) ++i;
            const Byte *q = p+2+n;
            if (i == n && name_char(*q)) {
                ++p; /* e.g. </scriptx> is ordinary script text */
                continue;
            }
            while (q < end && ascii_space(*q)) ++q;
            if (i == n && q < end && *q == '>') {
                *body = (Slice){*position,p};
                *position = q+1;
                return true;
            }
            /* A close tag for a raw element is a hard boundary.  Do not
               search past </script attr> or </style/>, which would swallow
               subsequent table text. */
            if (i == n) break;
        }
        ++p;
    }
    return fail(b,"script、style 或文本标签未闭合或结束标签有误");
}

/* HTML script data has two escape layers.  A comment opener enters the
   escaped state, a nested <script> opener enters double-escaped state, and a
   matching close in that state only returns to escaped state.  The comment
   terminator leaves escaped state for ordinary script data, where the next
   real </script> closes the element.  This is deliberately scoped to HTML
   script data.  SVG raw elements keep the CDATA/comment-aware scanner above,
   and arbitrary HTML comments continue using comment(). */
static bool raw_html_script(Book *b, const Byte **position, const Byte *end,
                            Slice name, Slice *body) {
    enum { SCRIPT_DATA, SCRIPT_ESCAPED, SCRIPT_DOUBLE } state=SCRIPT_DATA;
    const Byte *start=*position, *p=start;
    size_t n=(size_t)(name.end-name.start);
    while (p<end) {
        if (state==SCRIPT_DATA && end-p>=4 && !memcmp(p,"<!--",4)) {
            state=SCRIPT_ESCAPED; p+=4; continue;
        }
        if (state!=SCRIPT_DATA && end-p>=3 && !memcmp(p,"-->",3)) {
            state=SCRIPT_DATA; p+=3; continue;
        }
        if (p[0]=='<' && (size_t)(end-p)>=n+3 && p[1]=='/') {
            size_t i=0;
            while (i<n && lower(p[i+2])==lower(name.start[i])) ++i;
            const Byte *q=p+2+n;
            if (i==n && q<end && name_char(*q)) {
                ++p; /* e.g. </scriptx> is ordinary script text */
                continue;
            }
            if (i==n) {
                while (q<end && ascii_space(*q)) ++q;
                if (q<end && *q=='>') {
                    if (state==SCRIPT_DOUBLE) { state=SCRIPT_ESCAPED; p=q+1; continue; }
                    *body=(Slice){start,p}; *position=q+1; return true;
                }
                return fail(b,"script、style 或文本标签未闭合或结束标签有误");
            }
        }
        if (state==SCRIPT_ESCAPED && (size_t)(end-p)>=n+2 && p[0]=='<') {
            size_t i=0;
            while (i<n && lower(p[1+i])==lower(name.start[i])) ++i;
            const Byte *q=p+1+n;
            if (i==n && (q==end || ascii_space(*q) || *q=='>' || *q=='/')) {
                state=SCRIPT_DOUBLE;
                p=q;
                continue;
            }
        }
        ++p;
    }
    return fail(b,"script、style 或文本标签未闭合或结束标签有误");
}

static Text *target(Parser *p) {
    if (!p->sheet) return p->outside;
    if (p->sheet->in_caption) return &p->sheet->caption;
    return p->sheet->in_cell ? &p->sheet->value : NULL;
}

static bool same_name(Slice a, Slice b) {
    if (a.end-a.start != b.end-b.start) return false;
    while (a.start<a.end)
        if (lower(*a.start++) != lower(*b.start++)) return false;
    return true;
}

/* A list of complete, lowercase HTML names separated by spaces. */
static bool named(Slice name, const char *list) {
    while (*list) {
        const Byte *q=name.start;
        while (q<name.end && lower(*q)==(unsigned)*list) { ++q; ++list; }
        if (q==name.end && (!*list || *list==' ')) return true;
        while (*list && *list!=' ') ++list;
        if (*list) ++list;
    }
    return false;
}

/* Table tags have their own state machine. Other optional end tags may
   close at the end of their parent or before specific sibling elements. */
static bool optional_end(Slice top, const Tag *next, bool boundary) {
    if (equal(top,"html")) return !next;
    if (equal(top,"body")) return !next || (next->closing && is(next,"html"));
    if (equal(top,"head"))
        return !next || (next->closing ? is(next,"html") :
               !named(next->name,"base link meta title style script noscript template"));
    if (!next || next->closing || boundary)
        return named(top,"p li dt dd rt rp option optgroup colgroup");
    if (equal(top,"li")) return is(next,"li");
    if (named(top,"dt dd")) return named(next->name,"dt dd");
    if (named(top,"rt rp")) return named(next->name,"rt rp");
    if (equal(top,"option")) return named(next->name,"option optgroup");
    if (equal(top,"optgroup")) return is(next,"optgroup");
    if (equal(top,"colgroup")) return !is(next,"col");
    return equal(top,"p") && named(next->name,
        "address article aside blockquote details div dl fieldset figcaption figure footer form "
        "h1 h2 h3 h4 h5 h6 header hgroup hr main menu nav ol p pre search section table ul");
}

static bool element(Parser *p, const Tag *tag, bool structural) {
    Book *b=&p->book;
    size_t base=p->sheet ? p->sheet->element_base : 0;
    bool boundary=structural && (tag->closing || !is(tag,"table"));
    while (p->depth>base) {
        Slice top=p->elements[p->depth-1].name;
        if (tag->closing && same_name(top,tag->name)) {
            --p->depth;
            return true;
        }
        if (in_svg(p) || !optional_end(top,tag,boundary)) break;
        --p->depth;
    }
    if (structural) {
        if (tag->self_closing) return fail(b,"表格标签不能自闭合");
        if (in_svg(p) || (boundary && p->depth!=base))
            return fail(b,"表格边界前有未闭合的标签");
        return true;
    }
    if (tag->closing) return fail(b,"结束标签错配或缺少开始标签");
    if (tag->self_closing || named(tag->name,
        "area base br col embed hr img input link meta param source track wbr")) return true;
    Element *stack=reserve(p->elements,&p->capacity,p->depth+1,sizeof(*stack));
    if (!stack) return fail(b,MEMORY_ERROR);
    p->elements=stack;
    /* foreignObject hosts HTML. A nested svg switches back until popped. */
    bool svg=is(tag,"svg") || (in_svg(p) && !is(tag,"foreignobject"));
    stack[p->depth++]=(Element){tag->name,svg};
    return true;
}

static bool parse(Parser *p, const Byte *cur, const Byte *end) {
    Book *b = &p->book;
    if (end-cur >= 3 && cur[0]==0xef && cur[1]==0xbb && cur[2]==0xbf) cur += 3;
    for (const Byte *q=cur; q<end; )
        if (!utf8(&q,end)) return fail(b,"输入含无效 UTF-8 或空字节，请另存为 UTF-8");
    while (cur < end) {
        if (end-cur >= 4 && !memcmp(cur,"<!--",4)) {
            if (!comment(b,&cur,end)) return false;
            continue;
        }
        if (end-cur >= 9 && !memcmp(cur,"<![CDATA[",9)) {
            const Byte *body = cur+9;
            if (!skip_cdata(b,&cur,end)) return false;
            Text *t = target(p);
            if (!in_svg(p) || !p->sheet || !p->sheet->in_cell)
                return fail(b,"仅支持 SVG 单元格中的 CDATA 声明");
            while (body < cur-3)
                if (!append(b,t,utf8(&body,cur-3),true)) return false;
            continue;
        }
        if (!p->sheet && !b->result->sheets && end-cur >= 15 &&
            equal((Slice){cur,cur+9},"<!doctype") && ascii_space(cur[9])) {
            cur += 10;
            while (cur<end && ascii_space(*cur)) ++cur;
            if (end-cur < 5 || !equal((Slice){cur,cur+4},"html"))
                return fail(b,"仅支持 HTML 文档类型");
            cur += 4;
            while (cur<end && ascii_space(*cur)) ++cur;
            if (cur==end || *cur++!='>') return fail(b,"HTML 文档类型有误");
            continue;
        }
        if (end-cur >= 2 && cur[0] == '<' && (cur[1] == '!' || cur[1] == '?')) {
            return fail(b,"不支持的文档声明，请移除或改为 HTML 正文");
        }
        bool cell = p->sheet && p->sheet->in_cell;
        if (end-cur>=2 && cur[0]=='<' && cur[1]=='/' && (end-cur<3 || !alpha(cur[2])))
            return fail(b,"HTML 结束标签有误");
        if (*cur != '<' || end-cur < 2 || !(alpha(cur[1]) || cur[1]=='/')) {
            const Byte *start = cur++;
            while (cur < end && *cur != '<') ++cur;
            Text *t = target(p);
            if ((t || p->sheet) && !content(b,t,(Slice){start,cur},cell)) return false;
            continue;
        }
        Tag tag = {0};
        if (!read_tag(&cur,end,&tag)) return fail(b,"HTML 标签或属性引号有误");
        if (tag.closing && tag.self_closing)
            return fail(b,"结束标签不能自闭合");
        bool script_or_style=named(tag.name,"script style");
        bool svg_raw=script_or_style && in_svg(p);
        if (svg_raw && tag.self_closing) continue;
        /* An SVG title is ordinary element content, including CDATA. Only
           a document title can supply the fallback sheet name. */
        if (!tag.closing && (script_or_style || is(&tag,"textarea") ||
                            (is(&tag,"title") && !p->sheet && !in_svg(p)))) {
            Slice body;
            if (tag.self_closing) return fail(b,"script、style 或文本标签不能自闭合");
            bool raw_ok = is(&tag,"script") && !svg_raw
                ? raw_html_script(b,&cur,end,tag.name,&body)
                : raw_element(b,&cur,end,tag.name,svg_raw,&body);
            if (!raw_ok) return false;
            if (is(&tag,"title") && !p->sheet && !p->title.len &&
                !content(b,&p->title,body,false)) return false;
            if (is(&tag,"textarea") && target(p) && !content(b,target(p),body,cell)) return false;
            continue;
        }
        bool structural=named(tag.name,"table tr td th caption thead tbody tfoot");
        if (!element(p,&tag,structural)) return false;
        if (is(&tag,"br") && !tag.closing && target(p)) {
            if (!append(b,target(p),' ',cell)) return false;
        } else if (is(&tag,"table") && !tag.closing) {
            if (!start_table(p)) return false;
        } else if (p->sheet) {
            if (!table_tag(p,&tag)) return false;
        } else if (is(&tag,"h1")) {
            p->outside = tag.closing || tag.self_closing || p->heading.len ? NULL : &p->heading;
        } else if (structural) {
            return fail(b,"表格标签不匹配");
        }
    }
    if (p->sheet) return fail(b,"表格未闭合，缺少 </table>");
    while (p->depth)
        if (!optional_end(p->elements[--p->depth].name,NULL,false))
            return fail(b,"HTML 标签未闭合");
    if (!b->result->sheets) return fail(b,"未找到 HTML 表格（table）");
    return true;
}

static unsigned decimal(uint16_t *out, unsigned n) {
    unsigned digits = n >= 10 ? decimal(out,n/10) : 0;
    out[digits] = (uint16_t)('0'+n%10);
    return digits+1;
}
static unsigned prefix(const uint16_t *s, unsigned n) {
    if (n && s[n-1] >= 0xd800 && s[n-1] <= 0xdbff) --n;
    while (n && (s[n-1] == ' ' || s[n-1] == 39)) --n;
    return n;
}
static unsigned clean(uint16_t *out, const Text *t) {
    unsigned n = 0;
    for (size_t i=0; i<t->len && n<NAME_LIMIT; ++i) {
        unsigned c = t->data[i];
        if (c=='[' || c==']' || c==':' || c=='*' || c=='?' || c=='/' || c==92) continue;
        if (!n && (c==39 || c==' ')) continue;
        out[n++] = (uint16_t)c;
    }
    return prefix(out,n);
}
#include "unicode_fold.h"
static unsigned folded_name(const Sheet *s, unsigned *key) {
    unsigned n=0;
    for (unsigned i=0;i<s->name_len;++i) {
        unsigned cp=s->name[i];
        if (cp>=0xd800 && cp<=0xdbff)
            cp=0x10000+((cp-0xd800)<<10)+(s->name[++i]-0xdc00);
        size_t lo=0, hi=sizeof(folds)/sizeof(*folds);
        while (lo<hi) {
            size_t mid=(hi+lo)/2;
            if (folds[mid].last<cp) lo=mid+1; else hi=mid;
        }
        if (lo<sizeof(folds)/sizeof(*folds) && folds[lo].first<=cp &&
            (cp-folds[lo].first)%folds[lo].step==0) {
            key[n++]=cp+folds[lo].delta;
            continue;
        }
        lo=0; hi=sizeof(expansions)/sizeof(*expansions);
        while (lo<hi) {
            size_t mid=(hi+lo)/2;
            if (expansions[mid].code<cp) lo=mid+1; else hi=mid;
        }
        if (lo<sizeof(expansions)/sizeof(*expansions) && expansions[lo].code==cp) {
            for (unsigned j=0;j<3 && expansions[lo].map[j];++j) key[n++]=expansions[lo].map[j];
        } else key[n++]=cp;
    }
    return n;
}
/* A name can already have a numbered suffix. Check every candidate against
   all assigned names, but resume a duplicate base at its next unused number. */
typedef struct {
    const Sheet *owner;
    unsigned next;
} NameSlot;

static NameSlot *find_name(NameSlot *slots, size_t mask, const Sheet *s) {
    unsigned key[NAME_LIMIT*3], other[NAME_LIMIT*3];
    unsigned n=folded_name(s,key);
    uint32_t hash = 2166136261u;
    for (unsigned i=0; i<n; ++i) hash = (hash ^ key[i])*16777619u;
    size_t k = hash & mask;
    while (slots[k].owner) {
        if (folded_name(slots[k].owner,other)==n && !memcmp(key,other,n*sizeof(*key))) break;
        k = (k+1) & mask;
    }
    return &slots[k];
}

static bool sheet_names(Parser *p) {
    Book *b = &p->book;
    size_t capacity = 2;
    while (capacity < 2*b->result->sheets) capacity *= 2;
    NameSlot *slots = calloc(capacity,sizeof(*slots));
    if (!slots) return fail(b,MEMORY_ERROR);
    for (unsigned i=0; i<b->result->sheets; ++i) {
        Sheet *s = b->sheets[i];
        uint16_t base[NAME_LIMIT];
        unsigned len = clean(base,&s->caption);
        if (!len && b->result->sheets == 1) len = clean(base,&p->title);
        if (!len && b->result->sheets == 1) len = clean(base,&p->heading);
        if (!len) {
            const uint16_t word[] = { 'T','a','b','l','e' };
            memcpy(base,word,sizeof(word));
            len = 5+decimal(base+5,i+1);
        }
        NameSlot *original = NULL;
        unsigned attempt = 1;
        for (;;) {
            uint16_t suffix[10];
            unsigned n = 0;
            if (attempt > 1) {
                suffix[n++] = ' ';
                suffix[n++] = '(';
                n += decimal(suffix+n,attempt);
                suffix[n++] = ')';
            }
            unsigned used = prefix(base,len+n > NAME_LIMIT ? NAME_LIMIT-n : len);
            memcpy(s->name,base,used*2);
            if (n) memcpy(s->name+used,suffix,n*2);
            s->name_len = (uint16_t)(used+n);
            NameSlot *slot = find_name(slots,capacity-1,s);
            if (!slot->owner) {
                *slot = (NameSlot){s,2};
                break;
            }
            if (!original) original = slot;
            attempt = original->next++;
        }
    }
    free(slots);
    return true;
}
static void release(Parser *p) {
    Book *b = &p->book;
    for (uint32_t i=0; i<b->result->sheets; ++i) {
        Sheet *s = b->sheets[i];
        free(s->cells);
        free(s->merges);
        for (size_t j=0;j<s->image_count;++j) free(s->images[j].alt);
        free(s->images);
        free(s->heights);
        free(s->value.data);
        free(s->caption.data);
        free(s);
    }
    for (uint32_t i=0; i<b->unique; ++i) free(b->strings[i].data);
    free(b->sheets);
    free(b->strings);
    free(b->heads);
    for (size_t i=0; i<b->media_count; ++i) free(b->media[i].data);
    free(b->media);
    free(p->title.data);
    free(p->heading.data);
    free(p->elements);
}
bool htx_convert(const void *html, size_t size, HtxWrite write_bytes,
                 void *context, HtxResult *result) {
    if (!result) return false;
    *result = (HtxResult){0};
    Parser parser = {0};
    Book *b = &parser.book;
    b->result = result;
    if (!html || !size) return fail(b,"未找到 HTML 表格（空文件）");
    if (!write_bytes || size > PTRDIFF_MAX) return fail(b,"输入参数无效");
    bool ok = parse(&parser,html,(const Byte *)html+size);
    if (!ok && parser.sheet && parser.sheet->in_cell) {
        result->error_sheet=parser.sheet->index;
        result->error_row=parser.sheet->tr_count;
        result->error_col=parser.sheet->col+1;
    }
    if (ok) ok = sheet_names(&parser) && write_xls(b,write_bytes,context);
    release(&parser);
    return ok;
}
