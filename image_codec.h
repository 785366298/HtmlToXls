/* Private C11 image readers for data URIs. All buffers are bounded by the
   input, pixel and workbook limits. No filesystem or network access. */
enum { MAX_FILE = 2*1024*1024, MAX_BASE64_CHARS = 4*((MAX_FILE+2)/3),
       MAX_PIXELS = 4000000, MAX_TOTAL = 32*1024*1024,
       MAX_TOTAL_PIXELS = 40000000, MAX_CELL_IMAGES = 8 };
typedef enum { GOOD, BAD, UNSUPPORTED, EXTERNAL, LIMIT, NO_MEMORY } ImageStatus;

static uint32_t crc32(const Byte *p, size_t n) {
    uint32_t c=0xffffffffu;
    while (n--) {
        c ^= *p++;
        for (unsigned i=0;i<8;++i) c=(c>>1) ^ (0xedb88320u & (-(int)(c&1)));
    }
    return ~c;
}
static uint32_t be32(const Byte *p) {
    return ((uint32_t)p[0]<<24)|((uint32_t)p[1]<<16)|((uint32_t)p[2]<<8)|p[3];
}
static unsigned be16(const Byte *p) { return (p[0]<<8)|p[1]; }
static unsigned le16(const Byte *p) { return p[0]|(p[1]<<8); }
static void big32(Byte *p, uint32_t v) {
    p[0]=(Byte)(v>>24); p[1]=(Byte)(v>>16); p[2]=(Byte)(v>>8); p[3]=(Byte)v;
}
static uint32_t adler(const Byte *p, size_t n) {
    unsigned a=1, b=0;
    while (n--) { a=(a+*p++)%65521; b=(b+a)%65521; }
    return (b<<16)|a;
}
static ImageStatus dimensions(Book *b, Media *m, unsigned w, unsigned h) {
    if (!w || !h) return BAD;
    uint64_t pixels=(uint64_t)w*h;
    if (pixels>MAX_PIXELS || pixels>MAX_TOTAL_PIXELS-b->pixels) return LIMIT;
    b->pixels+=(uint32_t)pixels;
    m->width=w; m->height=h;
    return GOOD;
}
static ImageStatus decode64(Book *b, Slice in, Media *m) {
    size_t n=(size_t)(in.end-in.start);
    if (n>MAX_BASE64_CHARS) return LIMIT;
    if (!n || n%4) return BAD;
    size_t size=n/4*3-(in.end[-1]=='=')-(in.end[-2]=='=');
    if (size>MAX_FILE || size>MAX_TOTAL-b->decoded) return LIMIT;
    b->decoded+=size;
    m->data=malloc(size);
    if (!m->data) return NO_MEMORY;
    unsigned bits=0, word=0;
    for (size_t i=0;i<n;++i) {
        unsigned c=in.start[i], v;
        if (c>='A'&&c<='Z') v=c-'A';
        else if (c>='a'&&c<='z') v=c-'a'+26;
        else if (c>='0'&&c<='9') v=c-'0'+52;
        else if (c=='+') v=62;
        else if (c=='/') v=63;
        else if (c=='=' && i>=n-2 && in.end[-1]=='=') break;
        else return BAD;
        word=(word<<6)|v;
        bits+=6;
        if (bits>=8) {
            bits-=8;
            if (m->size>=size) return BAD;
            m->data[m->size++]=(Byte)(word>>bits);
        }
    }
    return m->size==size && !(word&((1u<<bits)-1)) ? GOOD : BAD;
}

/* Validate the complete zlib stream, including dynamic Huffman codes, exact
   decompressed scanline lengths, filter bytes, and Adler-32. */
typedef struct { const Byte *p; size_t bit, end; bool bad; } Bits;
static unsigned bits(Bits *r, unsigned n) {
    if (r->bit+n>r->end) { r->bad=true; return 0; }
    unsigned v=0;
    for (unsigned i=0;i<n;++i,++r->bit)
        v|=((r->p[r->bit/8]>>(r->bit%8))&1u)<<i;
    return v;
}
typedef struct { uint16_t count[16], symbols[288]; } Codes;
static bool codes(Codes *h, const Byte *lens, unsigned n) {
    memset(h->count,0,sizeof(h->count));
    for (unsigned i=0;i<n;++i) ++h->count[lens[i]];
    unsigned left=1, pos=0;
    for (unsigned l=1;l<=15;++l) {
        left*=2;
        if (h->count[l]>left) return false;
        left-=h->count[l];
        for (unsigned i=0;i<n;++i) if (lens[i]==l) h->symbols[pos++]=(uint16_t)i;
    }
    return !left || pos==0 || (pos==1 && h->count[1]);
}
static unsigned symbol(Bits *r, const Codes *h) {
    unsigned pos=0, code=0;
    for (unsigned l=1;l<=15;++l) {
        code=2*code+bits(r,1);
        if (code<h->count[l]) return h->symbols[pos+code];
        code-=h->count[l]; pos+=h->count[l];
    }
    r->bad=true;
    return 0;
}
static bool trees(Bits *r, Codes *lit, Codes *dist, unsigned type) {
    Byte lens[320]={0};
    if (type==1) {
        for (unsigned i=0;i<288;i++) lens[i]=i<144 ? 8 : i<256 ? 9 : i<280 ? 7 : 8;
        memset(lens+288,5,32);
        return codes(lit,lens,288) && codes(dist,lens+288,32);
    }
    if (type!=2) return false;
    unsigned nl=257+bits(r,5), nd=1+bits(r,5), nc=4+bits(r,4);
    if (nl>286 || nd>32) return false;
    static const Byte order[]={16,17,18,0,8,7,9,6,10,5,11,4,12,3,13,2,14,1,15};
    Byte cl[19]={0};
    for (unsigned i=0;i<nc;++i) cl[order[i]]=(Byte)bits(r,3);
    if (!codes(lit,cl,19)) return false;
    for (unsigned i=0;i<nl+nd;) {
        unsigned v=symbol(r,lit), count=1;
        if (r->bad || (v==16 && !i)) return false;
        if (v>15) {
            count=v==16 ? 3+bits(r,2) : v==17 ? 3+bits(r,3) : 11+bits(r,7);
            v=v==16 ? lens[i-1] : 0;
        }
        if (count>nl+nd-i) return false;
        memset(lens+i,(int)v,count); i+=count;
    }
    return lens[256] && codes(lit,lens,nl) && codes(dist,lens+nl,nd);
}
static bool inflate_png(const Byte *z, size_t n, Byte *out, size_t len) {
    if (n<6 || (z[0]&15)!=8 || z[0]>120 || (z[1]&32) || be16(z)%31) return false;
    Bits r={z,16,(n-4)*8,false};
    size_t at=0;
    unsigned final;
    do {
        final=bits(&r,1);
        unsigned type=bits(&r,2);
        if (!type) {
            r.bit=(r.bit+7)&~(size_t)7;
            unsigned cnt=bits(&r,16);
            if (bits(&r,16)!=(65535u^cnt) || r.bad || cnt>len-at || r.bit+cnt*8>r.end) return false;
            memcpy(out+at,z+r.bit/8,cnt); at+=cnt; r.bit+=cnt*8;
            continue;
        }
        Codes lit,dist;
        if (!trees(&r,&lit,&dist,type)) return false;
        for (;;) {
            unsigned v=symbol(&r,&lit);
            if (r.bad || v>285) return false;
            if (v==256) break;
            if (v<256) {
                if (at==len) return false;
                out[at++]=(Byte)v;
                continue;
            }
            static const uint16_t lengths[]={3,4,5,6,7,8,9,10,11,13,15,17,19,23,27,
                31,35,43,51,59,67,83,99,115,131,163,195,227,258};
            unsigned count=lengths[v-257]+bits(&r,v<265 || v==285 ? 0 : (v-261)/4);
            unsigned d=symbol(&r,&dist);
            if (d>29) return false;
            unsigned shift=d<4 ? 0 : d/2-1;
            unsigned back=d<4 ? d+1 : ((2+(d&1))<<shift)+1+bits(&r,shift);
            if (r.bad || back>at || count>len-at) return false;
            while (count--) { out[at]=out[at-back]; ++at; }
        }
    } while (!final);
    return at==len && (r.bit+7)/8==n-4 && adler(out,len)==be32(z+n-4);
}

static int png_paeth(int left, int up, int corner) {
    int a=up-corner, b=left-corner, c=a+b;
    if (a<0) a=-a;
    if (b<0) b=-b;
    if (c<0) c=-c;
    return a<=b && a<=c ? left : b<=c ? up : corner;
}

/* Indexed PNG predicts packed bytes (one byte per filter step at every
   depth). Restore padding bits for the next row, but never sample them. */
static bool png_indices(Byte *row, const Byte *prev, unsigned filter,
                        size_t width, unsigned depth, unsigned entries) {
    unsigned mask=(1u<<depth)-1;
    for (size_t i=0, x=0;x<width;++i) {
        int left=i ? row[i-1] : 0, up=prev ? prev[i] : 0;
        int predictor=0;
        switch (filter) {
            case 1: predictor=left; break;
            case 2: predictor=up; break;
            case 3: predictor=(left+up)/2; break;
            case 4: predictor=png_paeth(left,up,prev && i ? prev[i-1] : 0); break;
        }
        row[i]=(Byte)(row[i]+predictor);
        for (unsigned bits=8;bits && x<width;bits-=depth,++x)
            if (((row[i]>>(bits-depth))&mask)>=entries) return false;
    }
    return true;
}

static bool png_chunk_type(const Byte *type) {
    for (unsigned i=0;i<4;++i)
        if (!((type[i]>='A' && type[i]<='Z') ||
              (type[i]>='a' && type[i]<='z'))) return false;
    return true;
}

static const Byte png_channels[]={1,0,3,1,2,0,4};
enum {
    PHYS=1, GAMMA=2, SRGB=4, CHRM=8, BKGD=16, SBIT=32, TIME_CHUNK=64,
    HIST=128, ICCP=256, EXIF=512, CICP=1024, MDCV=2048, CLLI=4096
};

/* bKGD and tRNS store one 16-bit field per non-alpha sample, even at
   lower bit depths. Indexed images instead refer to the actual PLTE. */
static bool png_samples(const Byte *data, size_t len, unsigned color, unsigned depth) {
    unsigned samples=(color==0 || color==4) ? 1 : 3;
    if (len!=2u*samples) return false;
    for (size_t k=0;k<len;k+=2)
        if (be16(data+k)>=(1u<<depth)) return false;
    return true;
}

/* Check the boundaries of variable-length fields without inflating
   ancillary text or profiles. A zlib stream needs at least eight bytes. */
static bool png_named_chunk(const Byte *type, const Byte *data, size_t len) {
    size_t pos=0;
    while (pos<len && pos<80 && data[pos]) ++pos;
    if (!pos || pos==80 || pos==len) return false;
    ++pos;
    if (!memcmp(type,"tEXt",4)) return true;
    if (!memcmp(type,"sPLT",4)) {
        if (pos==len) return false;
        unsigned depth=data[pos++];
        unsigned stride=depth==8 ? 6 : depth==16 ? 10 : 0;
        return stride && pos<len && (len-pos)%stride==0;
    }
    if (!memcmp(type,"iTXt",4)) {
        if (len-pos<4 || data[pos]>1 || data[pos+1]) return false;
        bool compressed=data[pos]!=0;
        pos+=2;
        for (unsigned field=0;field<2;++field) {
            while (pos<len && data[pos]) ++pos;
            if (pos==len) return false;
            ++pos;
        }
        return !compressed || len-pos>=8;
    }
    return len-pos>=9 && !data[pos]; /* zTXt or iCCP, compression method 0 */
}

/* Unknown ancillary chunks stay opaque. For singletons check placement
   and duplication here, including tIME which may also follow IDAT. */
static bool png_metadata(const Byte *type, size_t len, bool before_idat,
                         unsigned color, unsigned depth, unsigned palette, unsigned *seen) {
    const Byte *data=type+4;
    unsigned kind;
    if (!memcmp(type,"pHYs",4)) {
        kind=PHYS;
        if (len!=9 || data[8]>1 || (data[0]&128) || (data[4]&128)) return false;
    } else if (!memcmp(type,"gAMA",4)) {
        kind=GAMMA;
        if (len!=4 || !be32(data) || (data[0]&128)) return false;
    } else if (!memcmp(type,"sRGB",4)) {
        kind=SRGB;
        if (len!=1 || data[0]>3) return false;
    } else if (!memcmp(type,"cHRM",4)) {
        kind=CHRM;
        if (len!=32) return false;
        /* Four (x,y) pairs scaled by 100000, with z = 1 - x - y. */
        for (unsigned i=0;i<32;i+=8) {
            uint32_t x=be32(data+i), y=be32(data+i+4);
            if (x>100000 || y>100000-x) return false;
        }
    } else if (!memcmp(type,"bKGD",4)) {
        kind=BKGD;
        if (color==3) {
            if (len!=1 || data[0]>=palette) return false;
        } else if (!png_samples(data,len,color,depth)) return false;
    } else if (!memcmp(type,"sBIT",4)) {
        kind=SBIT;
        if (len!=(color==3 ? 3u : png_channels[color])) return false;
        for (size_t i=0;i<len;++i)
            if (!data[i] || data[i]>(color==3 ? 8 : depth)) return false;
    } else if (!memcmp(type,"tIME",4)) {
        kind=TIME_CHUNK;
        if (len!=7 || !data[2] || data[2]>12 || !data[3] || data[3]>31 ||
            data[4]>23 || data[5]>59 || data[6]>60) return false;
    } else if (!memcmp(type,"hIST",4)) {
        kind=HIST;
        if (!palette || len!=2u*palette) return false;
    } else if (!memcmp(type,"iCCP",4)) {
        kind=ICCP;
        if (!png_named_chunk(type,data,len)) return false;
    } else if (!memcmp(type,"sPLT",4)) {
        return before_idat && png_named_chunk(type,data,len);
    } else if (!memcmp(type,"tEXt",4) || !memcmp(type,"zTXt",4) || !memcmp(type,"iTXt",4)) {
        return png_named_chunk(type,data,len);
    } else if (!memcmp(type,"eXIf",4)) {
        kind=EXIF;
        if (len<8) return false;
    } else if (!memcmp(type,"cICP",4)) {
        kind=CICP;
        if (len!=4) return false;
    } else if (!memcmp(type,"mDCV",4)) {
        kind=MDCV;
        if (len!=24) return false;
    } else if (!memcmp(type,"cLLI",4)) {
        kind=CLLI;
        if (len!=8) return false;
    } else return true;
    if (*seen&kind) return false;
    if (!before_idat && kind!=TIME_CHUNK && kind!=EXIF) return false;
    if (palette && (kind&(GAMMA|SRGB|CHRM|SBIT|ICCP|CICP|MDCV|CLLI))) return false;
    *seen|=kind;
    return true;
}

static ImageStatus png_info(Book *b, Media *m) {
    const Byte *p=m->data;
    size_t n=m->size;
    if (n<45 || memcmp(p,"\211PNG\r\n\032\n",8) || be32(p+8)!=13 || memcmp(p+12,"IHDR",4))
        return BAD;
    ImageStatus status=dimensions(b,m,be32(p+16),be32(p+20));
    if (status!=GOOD) return status;
    unsigned depth=p[24], color=p[25];
    if (color>6 || color==1 || color==5 || !depth || depth>16 || (depth&(depth-1)) ||
        (color==3 && depth>8) || (color!=0 && color!=3 && depth<8) ||
        p[26] || p[27] || p[28]>1) return BAD;
    size_t packed=0;
    unsigned palette=0, metadata=0;
    enum { BEFORE_IDAT, IN_IDAT, AFTER_IDAT } phase=BEFORE_IDAT;
    bool ended=false, transparency=false, ihdr=false;
    for (size_t at=8;at+12<=n;) {
        size_t len=be32(p+at);
        const Byte *t=p+at+4;
        if (!png_chunk_type(t)) return BAD;
        if (len>n-at-12 || crc32(t,len+4)!=be32(t+4+len)) return BAD;
        if (!memcmp(t,"IHDR",4)) {
            if (at!=8 || ihdr || len!=13) return BAD;
            ihdr=true;
        } else if (!memcmp(t,"IDAT",4)) {
            if (phase==AFTER_IDAT || (color==3 && !palette)) return BAD;
            phase=IN_IDAT; /* Even an empty chunk starts the consecutive run. */
            packed+=len;
        } else {
            if (phase==IN_IDAT) phase=AFTER_IDAT;
            if (!memcmp(t,"IEND",4)) {
                ended=!len && at+12==n;
                break;
            }
            if (!memcmp(t,"PLTE",4)) {
                if (phase!=BEFORE_IDAT || transparency || (metadata&BKGD) || palette || !len || len%3 ||
                    len>768 || color==0 || color==4) return BAD;
                palette=(unsigned)(len/3);
                if (color==3 && palette>(1u<<depth)) return BAD;
            } else if (!memcmp(t,"tRNS",4)) {
                if (phase!=BEFORE_IDAT || transparency || color==4 || color==6) return BAD;
                transparency=true;
                if (color==3) {
                    if (!len || len>palette) return BAD; /* also requires a preceding PLTE */
                } else if (!png_samples(t+4,len,color,depth)) return BAD;
            } else if (!(t[0]&32)) return UNSUPPORTED;
            else if (!memcmp(t,"acTL",4)) {
                return len==8 && phase==BEFORE_IDAT && be32(t+4) ? UNSUPPORTED : BAD;
            } else if (!memcmp(t,"fcTL",4) || !memcmp(t,"fdAT",4)) {
                /* An APNG control chunk would already have stopped us. */
                return BAD;
            } else if (!png_metadata(t,len,phase==BEFORE_IDAT,color,depth,palette,&metadata)) return BAD;
        }
        at+=12+len;
    }
    if (!ihdr || !ended || !packed) return BAD;
    /* Seven Adam7 passes or one full raster. */
    static const Byte pass[][4]={{0,0,8,8},{4,0,8,8},{0,4,4,8},{2,0,4,4},
                                {0,2,2,4},{1,0,2,2},{0,1,1,2},{0,0,1,1}};
    size_t stride[8]={0}, rows[8]={0}, widths[8]={0}, raw=0;
    for (unsigned i=p[28]?0:7;i<(p[28]?7u:8u);++i) {
        const Byte *d=pass[i];
        if (m->width<=d[0] || m->height<=d[1]) continue;
        widths[i]=(m->width-d[0]+d[2]-1)/d[2];
        stride[i]=1+(widths[i]*depth*png_channels[color]+7)/8;
        rows[i]=(m->height-d[1]+d[3]-1)/d[3];
        raw+=stride[i]*rows[i];
    }
    Byte *buf=malloc(packed+raw);
    if (!buf) return NO_MEMORY;
    size_t pos=0;
    for (size_t at=8;at+12<=n;at+=12+be32(p+at)) {
        size_t len=be32(p+at);
        if (!memcmp(p+at+4,"IDAT",4)) { memcpy(buf+pos,p+at+8,len); pos+=len; }
    }
    bool ok=inflate_png(buf,packed,buf+packed,raw);
    for (unsigned i=0;i<8 && ok;++i) {
        const Byte *prev=NULL; /* Adam7 predictors restart in each pass. */
        for (size_t y=0;y<rows[i] && ok;++y,pos+=stride[i]) {
            Byte *row=buf+pos+1;
            ok=buf[pos]<=4;
            if (ok && color==3 && palette<(1u<<depth))
                ok=png_indices(row,prev,buf[pos],widths[i],depth,palette);
            prev=row;
        }
    }
    free(buf);
    return ok ? GOOD : BAD;
}

/* Validate JPEG entropy coding without changing the original stream.
   For progressive scans, track the last bit position per frequency and
   one nonzero mask per block. Refinements need no actual pixel values. */
typedef struct {
    const Byte *table[8];
    unsigned h[4], v[4], max_h, max_v, restart;
    Byte level[4][64]; /* Al + 1, or zero before the first scan */
    uint64_t *nonzero[4];
    bool progressive;
} Jpeg;
typedef struct {
    const Byte *p, *end;
    unsigned word, left;
    bool bad;
} Scan;
static unsigned scan_bit(Scan *s) {
    if (!s->left) {
        if (s->p==s->end) { s->bad=true; return 0; }
        s->word=*s->p++;
        if (s->word==255 && (s->p==s->end || *s->p++)) { s->bad=true; return 0; }
        s->left=8;
    }
    return (s->word>>--s->left)&1;
}
static unsigned jpeg_symbol(Scan *s, const Byte *table) {
    unsigned code=0, pos=16;
    for (unsigned i=0;i<16;++i) {
        code=2*code+scan_bit(s);
        if (code<table[i]) return table[pos+code];
        code-=table[i]; pos+=table[i];
    }
    s->bad=true;
    return 0;
}
static bool jpeg_dc(Scan *s, const Byte *dc) {
    unsigned size=jpeg_symbol(s,dc);
    if (s->bad || size>11) return false;
    while (size--) scan_bit(s);
    return !s->bad;
}
static bool sequential_ac(Scan *s, const Byte *ac) {
    for (unsigned at=1;at<64;) {
        unsigned sym=jpeg_symbol(s,ac);
        if (s->bad) return false;
        if (!sym) break;
        unsigned size=sym&15;
        if ((!size && sym!=240) || size>10) return false;
        at+=1+(sym>>4);
        if (at>64) return false;
        while (size--) scan_bit(s);
    }
    return !s->bad;
}
static bool progressive_ac(Scan *s, const Byte *ac, unsigned k, unsigned last,
                           bool refine, uint64_t *nonzero, unsigned *eob) {
    while (k<=last && !*eob) {
        unsigned sym=jpeg_symbol(s,ac), run=sym>>4, size=sym&15;
        if (s->bad || size>(refine ? 1u : 10u)) return false;
        if (!size && run<15) {
            /* An end-of-band run includes this block. */
            *eob=1;
            while (run--) *eob=2*(*eob)+scan_bit(s);
            break;
        }
        if (refine && size) scan_bit(s); /* sign of a new coefficient */
        for (;;) {
            if (k>last) return false;
            uint64_t bit=(uint64_t)1<<k++;
            if (*nonzero & bit) {
                scan_bit(s); /* correction bit, does not count towards run */
                continue;
            }
            if (run) { --run; continue; }
            if (size) {
                *nonzero|=bit;
                if (!refine) while (size--) scan_bit(s);
            }
            break; /* new coefficient, or the 16th zero of a ZRL */
        }
    }
    if (*eob) {
        if (refine)
            for (;k<=last;++k) if ((*nonzero>>k)&1) scan_bit(s);
        --*eob;
    }
    return !s->bad;
}

static bool jpeg_padding(const Scan *s) {
    unsigned mask=(1u<<s->left)-1;
    return !s->bad && (s->word&mask)==mask;
}

static ImageStatus jpeg_scan(const Media *m, Jpeg *j, const Byte *d,
                             const unsigned *components, size_t *at) {
    const Byte *params=d+1+2*d[0];
    unsigned first=params[0], last=params[1], high=params[2]>>4, low=params[2]&15;
    if (j->progressive) {
        if (first>last || last>63 || (!first && last) || (first && d[0]!=1) ||
            high>13 || low>13 || (high && high!=low+1)) return BAD;
    } else if (first || last!=63 || high || low) return BAD;

    for (unsigned k=0;k<d[0];++k) {
        unsigned idx=components[k], dc=d[2+2*k]>>4, ac=d[2+2*k]&15;
        if (dc>3 || ac>3 || (first && dc) || (!last && ac)) return BAD;
        if ((!first && !high && !j->table[dc]) || (last && !j->table[4+ac])) return BAD;
        Byte *level=j->level[idx];
        if (first && !level[0]) return BAD; /* AC requires an initial DC scan */
        for (unsigned f=first;f<=last;++f) {
            if (level[f]!=(high ? high+1 : 0)) return BAD;
            level[f]=(Byte)(low+1);
        }
    }
    unsigned h=1,v=1;
    if (d[0]==1) { h=j->h[components[0]]; v=j->v[components[0]]; }
    unsigned nx=(m->width*h+8*j->max_h-1)/(8*j->max_h);
    unsigned ny=(m->height*v+8*j->max_v-1)/(8*j->max_v);
    uint64_t **blocks=&j->nonzero[components[0]];
    if (first && !*blocks) {
        *blocks=calloc((size_t)nx*ny,sizeof(**blocks));
        if (!*blocks) return NO_MEMORY;
    }
    Scan scan={.p=m->data+*at,.end=m->data+m->size};
    unsigned rst=0, eob=0;
    for (unsigned i=0;i<nx*ny;++i) {
        if (i && j->restart && i%j->restart==0) {
            if (eob || !jpeg_padding(&scan)) return BAD;
            scan.left=0;
            if (scan.p==scan.end || *scan.p++!=255) return BAD;
            while (scan.p<scan.end && *scan.p==255) ++scan.p;
            if (scan.p==scan.end || *scan.p++!=208+(rst++&7)) return BAD;
        }
        if (first) {
            const Byte *ac=j->table[4+(d[2]&15)];
            if (!progressive_ac(&scan,ac,first,last,high!=0,*blocks+i,&eob)) return BAD;
            continue;
        }
        for (unsigned k=0;k<d[0];++k) {
            unsigned idx=components[k], table=d[2+2*k];
            const Byte *dc=j->table[table>>4], *ac=j->table[4+(table&15)];
            unsigned count=d[0]==1 ? 1 : j->h[idx]*j->v[idx];
            while (count--) {
                if (high) scan_bit(&scan);
                else if (!jpeg_dc(&scan,dc)) return BAD;
                if (!j->progressive && !sequential_ac(&scan,ac)) return BAD;
            }
        }
    }
    if (eob || !jpeg_padding(&scan)) return BAD;
    *at=(size_t)(scan.p-m->data);
    return GOOD;
}

/* JPEG stays byte-for-byte intact. Walk all marker segments and entropy
   scans, respecting stuffed FF00 and restart markers. */
static ImageStatus jpeg_stream(Book *b, Media *m, Jpeg *j) {
    const Byte *p=m->data;
    size_t n=m->size, at=2;
    if (n<4 || p[0]!=255 || p[1]!=216) return BAD;
    unsigned components=0, max_huffman_id=0;
    bool baseline=false, has_eob_runs=false;
    Byte ids[4]={0}, quant[4]={0}, quant_bytes[4]={0};
    while (at<n) {
        if (p[at]!=255) return BAD;
        while (at<n && p[at]==255) ++at;
        if (at==n) return BAD;
        unsigned tag=p[at++];
        if (tag==217) {
            /* DHT may precede SOF. Check even never-selected destinations.
               SOS already requires a defined table for both baseline selectors. */
            if (baseline && max_huffman_id>1) return BAD;
            if (has_eob_runs && !j->progressive) return BAD;
            for (unsigned i=0;i<components;++i) if (!j->level[i][0]) return BAD;
            return at==n && components ? GOOD : BAD;
        }
        if (!tag || (tag>=208 && tag<=216) || n-at<2) return BAD;
        size_t len=be16(p+at);
        if (len<2 || len>n-at) return BAD;
        const Byte *d=p+at+2;
        at+=len; len-=2;
        /* All SOF markers declare frames. Only one 8-bit Huffman DCT frame
           is supported. DHT, JPG and DAC are not frame headers. */
        if (tag>=0xc0 && tag<=0xcf && tag!=0xc4 && tag!=0xc8 && tag!=0xcc) {
            if (tag>0xc2 || components || len<6) return BAD;
            components=d[5]; baseline=tag==0xc0; j->progressive=tag==0xc2;
            if (!components || components>4 || len!=6+3*components || d[0]!=8) return BAD;
            ImageStatus status=dimensions(b,m,be16(d+3),be16(d+1));
            if (status!=GOOD) return status;
            for (unsigned i=0;i<components;++i) {
                ids[i]=d[6+3*i];
                for (unsigned a=0;a<i;++a) if (ids[a]==ids[i]) return BAD;
                unsigned h=d[7+3*i]>>4, v=d[7+3*i]&15, q=d[8+3*i];
                if (!h || !v || h>4 || v>4 || q>3) return BAD;
                j->h[i]=h; j->v[i]=v;
                if (h>j->max_h) j->max_h=h;
                if (v>j->max_v) j->max_v=v;
                quant[i]=(Byte)q;
            }
        } else if (tag==0xdb) {
            if (!len) return BAD;
            for (size_t k=0;k<len;) {
                unsigned t=d[k++];
                if ((t&15)>3 || t>19) return BAD;
                unsigned step=t>=16 ? 2 : 1;
                quant_bytes[t&15]=(Byte)step;
                if (len-k<64*step) return BAD;
                for (unsigned a=0;a<64;++a,k+=step)
                    if (!(step==2 ? be16(d+k) : d[k])) return BAD;
            }
        } else if (tag==0xcc) {
            /* Even unused DAC tables must contain complete (Tc/Tb, Cs)
               pairs. DC specifies L <= U, AC a spectral split Kx. */
            if (!len || len%2) return BAD;
            for (size_t k=0;k<len;k+=2) {
                unsigned type=d[k]>>4, id=d[k]&15, value=d[k+1];
                if (type>1 || id>3) return BAD;
                if (type ? (!value || value>63) : (value&15)>(value>>4)) return BAD;
            }
        } else if (tag==0xdd) {
            if (len!=2) return BAD;
            j->restart=be16(d);
        } else if (tag==0xc4) {
            if (!len) return BAD;
            for (size_t k=0;k<len;) {
                if (len-k<17) return BAD;
                unsigned table=d[k++];
                unsigned type=table>>4, id=table&15;
                if (type>1 || id>3) return BAD;
                if (id>max_huffman_id) max_huffman_id=id;
                const Byte *counts=d+k;
                unsigned count=0, left=1;
                for (unsigned i=0;i<16;++i) {
                    unsigned c=d[k++]; count+=c;
                    if (c>=left*2) return BAD;
                    left=left*2-c;
                }
                if (!count || count>256 || count>len-k) return BAD;
                /* Validate every symbol, even in unused or redefined tables.
                   DHT may precede SOF, so defer the progressive-only check. */
                for (unsigned i=0;i<count;++i) {
                    unsigned sym=d[k++];
                    if (!type) {
                        if (sym>11) return BAD;
                    } else {
                        if ((sym&15)>10) return BAD;
                        if (!(sym&15) && sym && sym!=0xf0) has_eob_runs=true;
                    }
                }
                j->table[4*type+id]=counts;
            }
        } else if (tag==0xda) {
            if (len<6 || !d[0] || d[0]>components || len!=4u+2*d[0]) return BAD;
            unsigned order[4]={0}, blocks=0;
            for (unsigned k=0;k<d[0];++k) {
                unsigned i=0;
                while (i<components && ids[i]!=d[1+2*k]) ++i;
                /* A scan can select a subset, in frame order (not numeric ID order). */
                if (i==components || (k && i<=order[k-1])) return BAD;
                /* All supported frames have 8-bit samples. Use the latest
                   DQT definition in force when this component is scanned. */
                if (quant_bytes[quant[i]]!=1) return BAD;
                order[k]=i;
                blocks+=j->h[i]*j->v[i];
            }
            /* A single-component scan always has one block per MCU. */
            if (d[0]>1 && blocks>10) return BAD;
            ImageStatus status=jpeg_scan(m,j,d,order,&at);
            if (status!=GOOD) return status;
        } else if (tag!=0xfe && (tag<0xe0 || tag>0xef)) {
            /* Only COM and APPn carry opaque payloads in this profile. */
            return BAD;
        }
    }
    return BAD;
}

static ImageStatus jpeg_info(Book *b, Media *m) {
    Jpeg j={0};
    ImageStatus status=jpeg_stream(b,m,&j);
    for (unsigned i=0;i<4;++i) free(j.nonzero[i]);
    return status;
}

static Byte *chunk(Byte *p, const char *type, size_t n) {
    big32(p,(uint32_t)n); memcpy(p+4,type,4);
    big32(p+8+n,crc32(p+4,4+n));
    return p+12+n;
}
/* Emit one lossless RGBA PNG with stored DEFLATE blocks. */
static ImageStatus gif_png(Media *m, const Byte *raw, size_t n) {
    size_t zlen=6+n+5*((n+65534)/65535), size=57+zlen;
    if (size>MAX_FILE) return LIMIT;
    Byte *file=calloc(size,1);
    if (!file) return NO_MEMORY;
    memcpy(file,"\211PNG\r\n\032\n",8);
    big32(file+16,m->width); big32(file+20,m->height);
    file[24]=8; file[25]=6;
    Byte *idat=chunk(file+8,"IHDR",13);
    Byte *z=idat+8;
    *z++=120; *z++=1;
    for (size_t at=0;at<n;) {
        size_t take=n-at>65535 ? 65535 : n-at;
        *z++=(Byte)(at+take==n);
        *z++=(Byte)take; *z++=(Byte)(take>>8);
        *z++=(Byte)~take; *z++=(Byte)(~take>>8);
        memcpy(z,raw+at,take); z+=take; at+=take;
    }
    big32(z,adler(raw,n));
    chunk(chunk(idat,"IDAT",zlen),"IEND",0);
    free(m->data); m->data=file; m->size=size;
    return GOOD;
}
typedef struct { uint16_t prefix[4096]; Byte tail[4096], stack[4096]; } Dictionary;
static bool lzw(Dictionary *dict, Bits *r, unsigned min, Byte *pixels, size_t n) {
    unsigned clear=1u<<min, stop=clear+1, next=stop+1, width=min+1, old=stop, first=0;
    size_t at=0;
    while (!r->bad) {
        unsigned code=bits(r,width);
        if (r->bad) break;
        if (code==stop) {
            /* Bits left in the final data byte are legal GIF padding.  A
               subsequent byte means the image stream continued after EOI,
               which is malformed even when the first frame is complete. */
            return at==n && (r->bit+7)/8==r->end/8;
        }
        if (code==clear) { next=stop+1; width=min+1; old=stop; continue; }
        if (code>next || (code==next && old==stop)) return false;
        unsigned cur=code, sp=0;
        if (code==next) { dict->stack[sp++]=(Byte)first; cur=old; }
        while (cur>stop) {
            if (cur>=next || sp>=4095) return false;
            dict->stack[sp++]=dict->tail[cur];
            cur=dict->prefix[cur];
        }
        if (cur>=clear || sp+1>n-at) return false;
        first=cur;
        pixels[at++]=(Byte)first;
        while (sp) pixels[at++]=dict->stack[--sp];
        if (old!=stop && next<4096) {
            dict->prefix[next]=(uint16_t)old;
            dict->tail[next++]=(Byte)first;
            if (width<12 && next==(1u<<width)) ++width;
        }
        old=code;
    }
    return false;
}
static bool blocks(const Byte *p, size_t n, size_t *at, Byte *out, size_t *size) {
    size_t count=0;
    while (*at<n) {
        size_t len=p[(*at)++];
        if (!len) { if (size) *size=count; return true; }
        if (len>n-*at) return false;
        if (out) memcpy(out+count,p+*at,len);
        count+=len; *at+=len;
    }
    return false;
}
static ImageStatus gif_info(Book *b, Media *m) {
    const Byte *p=m->data;
    size_t n=m->size, at=13;
    if (n<14 || (memcmp(p,"GIF87a",6) && memcmp(p,"GIF89a",6))) return BAD;
    ImageStatus status=dimensions(b,m,le16(p+6),le16(p+8));
    if (status!=GOOD) return status;
    unsigned colors=p[10]&128 ? 2u<<(p[10]&7) : 0;
    const Byte *palette=p+at;
    at+=3*colors;
    unsigned transparent=256;
    bool frame=false, pending_control=false;
    size_t stride=1+4*m->width, raw=stride*m->height;
    if (raw+63+5*((raw+65534)/65535)>MAX_FILE) return LIMIT;
    Byte *rgba=calloc(raw,1);
    if (!rgba) return NO_MEMORY;
    status=BAD;
    while (at<n) {
        unsigned tag=p[at++];
        if (tag==0x3b) {
            if (frame && !pending_control && at==n) status=gif_png(m,rgba,raw);
            break;
        }
        if (tag==0x21 && at<n) {
            unsigned label=p[at++];
            if (label==0xf9) {
                if (pending_control || n-at<6 || p[at]!=4 || p[at+5]) break;
                pending_control=true;
                transparent=(p[at+1]&1) ? p[at+4] : 256;
            }
            /* Plain text starts with a fixed 12-byte block. Validate the
               header and the terminated sub-block chain before consuming
               a GCE. Comments and applications leave it pending. */
            if (label==0x01 && (at==n || p[at]!=12)) break;
            if (!blocks(p,n,&at,NULL,NULL)) break;
            if (label==0x01) {
                pending_control=false;
                transparent=256;
            }
            continue;
        }
        if (tag!=0x2c || at+9>n) break;
        if (frame) { status=UNSUPPORTED; break; }
        pending_control=false;
        unsigned left=le16(p+at), top=le16(p+at+2), w=le16(p+at+4), h=le16(p+at+6);
        unsigned packed=p[at+8]; at+=9;
        if (!w || !h || left+w>m->width || top+h>m->height) break;
        if (transparent==256 && p[11]<colors) {
            for (size_t y=0;y<m->height;++y) for (unsigned x=0;x<m->width;++x) {
                Byte *dest=rgba+y*stride+1+4*x;
                memcpy(dest,palette+p[11]*3,3); dest[3]=255;
            }
        }
        if (packed&128) { colors=2u<<(packed&7); palette=p+at; at+=3*colors; }
        if (!colors || at>=n || p[at]<2 || p[at]>8) break;
        /* The frame's local table, if present, overrides the global one. */
        if (transparent!=256 && transparent>=colors) break;
        unsigned min=p[at++];
        Dictionary *dict=malloc(sizeof(*dict)+w*h+n);
        if (!dict) { status=NO_MEMORY; break; }
        Byte *idx=(Byte *)(dict+1), *stream=idx+w*h;
        size_t bytes=0;
        bool ok=blocks(p,n,&at,stream,&bytes) &&
                lzw(dict,&(Bits){stream,0,bytes*8,false},min,idx,w*h);
        static const Byte start[]={0,4,2,1}, step[]={8,8,4,2};
        unsigned pos=0;
        bool interlace=(packed&64)!=0;
        for (unsigned k=0;ok && k<(interlace?4u:1u);++k) {
            for (unsigned y=start[k];ok && y<h;y+=interlace ? step[k] : 1) {
                for (unsigned x=0;x<w;++x) {
                    unsigned value=idx[pos++];
                    if (value>=colors) { ok=false; break; }
                    Byte *dest=rgba+(top+y)*stride+1+4*(left+x);
                    memcpy(dest,palette+3*value,3);
                    dest[3]=value==transparent ? 0 : 255;
                }
            }
        }
        free(dict);
        if (!ok) break;
        frame=true;
    }
    free(rgba);
    return status;
}
