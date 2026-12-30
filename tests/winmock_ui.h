/* These doubles verify drawing commands, not the output of a Windows font
   rasterizer. Use different simulated heights for the body and status. */
static int objects, buffers, blits, title_size, dash_width;
static bool no_bitmap, check_mark;
static unsigned labels;
static COLORREF fill_color, text_color, pen_color, dash_color, drop_fill;
static HFONT selected_face;
HFONT CreateFontW(int size,int w,int angle,int orient,int weight,DWORD a,DWORD b,DWORD c,
                  DWORD d,DWORD e,DWORD f,DWORD g,DWORD k,LPCWSTR family) {
    assert(eq(family,L"Microsoft YaHei UI"));
    if (weight==700) title_size=-size;
    objects++;
    return H(100-size+weight);
}
BOOL DeleteObject(HGDIOBJ obj){assert(obj && objects>0);objects--;return TRUE;}
HDC BeginPaint(HWND h,PAINTSTRUCT *p){return GetDC(h);}
BOOL EndPaint(HWND h,const PAINTSTRUCT *p){return TRUE;}
HDC CreateCompatibleDC(HDC dc){++buffers;return H(13);}
BOOL DeleteDC(HDC dc){assert(buffers>0);--buffers;return TRUE;}
HBITMAP CreateCompatibleBitmap(HDC dc,int w,int ht){
    if (no_bitmap) return NULL;
    ++objects;
    return H(14);
}
BOOL BitBlt(HDC dst,int x,int y,int w,int ht,HDC src,int u,int v,DWORD op){
    assert(src==H(13) && op==SRCCOPY);
    ++blits;
    return TRUE;
}
HGDIOBJ SelectObject(HDC dc,HGDIOBJ obj){assert(obj);selected_face=obj;return H(15);}
HGDIOBJ GetStockObject(int kind){return H(kind);}
COLORREF SetDCBrushColor(HDC dc,COLORREF c){fill_color=c;return 0;}
COLORREF SetTextColor(HDC dc,COLORREF c){text_color=c;return 0;}
COLORREF SetBkColor(HDC dc,COLORREF c){return 0;}
int SetBkMode(HDC dc,int mode){return TRANSPARENT;}
HPEN CreatePen(int style,int thickness,COLORREF c){
    ++objects;
    pen_color=c;
    return H(16);
}
HPEN ExtCreatePen(DWORD style,DWORD thickness,const LOGBRUSH *b,DWORD n,const DWORD *pattern){
    assert((style&PS_GEOMETRIC) && (style&PS_USERSTYLE)==PS_USERSTYLE && n==2);
    assert(pattern[0]==(DWORD)px(7) && pattern[1]==(DWORD)px(5));
    ++objects;
    dash_color=b->lbColor;
    dash_width=(int)thickness;
    return H(17);
}
BOOL RoundRect(HDC dc,int l,int t,int r,int b,int w,int ht){
    assert(l<r && t<b && w>0 && ht>0);
    if (w==px(12)*2) drop_fill=fill_color;
    return TRUE;
}
BOOL Polyline(HDC dc,const POINT *p,int n){
    if (n==3 && pen_color==colors->success && p[0].y<p[1].y && p[1].y>p[2].y)
        check_mark=true;
    return TRUE;
}
int FillRect(HDC dc,const RECT *r,HBRUSH b){return 1;}
int DrawTextW(HDC dc,LPCWSTR text,int n,RECT *r,UINT flags){
    assert(flags&DT_NOPREFIX);
    if (flags&DT_CALCRECT) {
        int lines=1,x=0;
        for (;*text;++text) {
            int advance=px(*text>127 ? 13 : 7);
            if (*text=='\r') continue;
            if (*text=='\n' || ((flags&DT_WORDBREAK) && x+advance>width(*r))) {
                ++lines;
                x=0;
            }
            if (*text!='\n') x+=advance;
        }
        r->bottom=lines*px(selected_face==small_font ? 19 : 21);
    } else {
        assert(height(*r)>0 && width(*r)>0 && (flags&DT_VCENTER));
        if (eq(text,L"HtmlToXls") && selected_face==heading_font) labels|=1;
        if (eq(text,L"HTML 表格转 Excel .xls，图片一并嵌入") && text_color==colors->muted) labels|=2;
        if (eq(text,L"把 HTML 文件拖到这里") && (flags&DT_CENTER)) labels|=4;
        if (eq(text,L"或点击下方选择文件") && (flags&DT_CENTER)) labels|=8;
    }
    return height(*r);
}

/* Optional Windows APIs, including the failure path with legacy drops only. */
static int libraries, ole_inits, registered, freed_media;
static bool no_apis, system_dark, title_dark, no_registration;
HINSTANCE LoadLibraryExW(LPCWSTR name,HANDLE unused,DWORD flags){
    assert(flags==LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (no_apis) return NULL;
    ++libraries;
    return H(20);
}
BOOL FreeLibrary(HINSTANCE lib){assert(lib==H(20) && libraries>0);--libraries;return TRUE;}
static int32_t read_theme(HKEY key,LPCWSTR path,LPCWSTR name,DWORD flags,DWORD *type,void *out,DWORD *size){
    assert(key==HKEY_CURRENT_USER && eq(name,L"AppsUseLightTheme") && *size==4);
    *(DWORD *)out=!system_dark;
    return 0;
}
static HRESULT color_title(HWND h,DWORD option,const void *data,DWORD size){
    assert(h==window && option==20 && size==4);
    title_dark=*(const BOOL *)data;
    return 0;
}
static HRESULT ole_init(void *p){++ole_inits;return 1;}
static void ole_uninit(void){--ole_inits;}
static HRESULT register_target(HWND h,DropTarget *t){
    assert(h==window && ole_inits==1);
    if (no_registration) return -1;
    t->methods->add_ref(t);
    ++registered;
    return 0;
}
static HRESULT revoke_target(HWND h){
    assert(h==window && registered==1);
    --registered;
    target.methods->release(&target);
    return 0;
}
static void free_medium(DropMedium *medium){assert(medium->files==H(21));++freed_media;}
static UINT monitor_dpi(HWND h){assert(h==window);return 192;}
FARPROC GetProcAddress(HINSTANCE m,const char *name){
    if (!strcmp(name,"GetDpiForWindow")) return (FARPROC)monitor_dpi;
    if (!strcmp(name,"RegGetValueW")) return (FARPROC)read_theme;
    if (!strcmp(name,"DwmSetWindowAttribute")) return (FARPROC)color_title;
    if (!strcmp(name,"OleInitialize")) return (FARPROC)ole_init;
    if (!strcmp(name,"OleUninitialize")) return (FARPROC)ole_uninit;
    if (!strcmp(name,"RegisterDragDrop")) return (FARPROC)register_target;
    if (!strcmp(name,"RevokeDragDrop")) return (FARPROC)revoke_target;
    if (!strcmp(name,"ReleaseStgMedium")) return (FARPROC)free_medium;
    return NULL;
}
static HRESULT offer_files(FileData *d,DropFormat *fmt){
    assert(fmt->format==15 && fmt->medium==1 && fmt->aspect==1 && fmt->index==-1);
    return 0;
}
static HRESULT provide_files(FileData *d,DropFormat *fmt,DropMedium *medium){
    offer_files(d,fmt);
    medium->files=H(21);
    medium->type=1;
    return 0;
}
static const FileDataMethods methods={.query=offer_files,.get=provide_files};
static FileData data_object={&methods};
static DWORD enter_files(DWORD effect){
    target.methods->enter(&target,&data_object,0,(POINT){0,0},&effect);
    return effect;
}
static bool key(HWND h,WPARAM code){
    return handle_input(window,&(MSG){.hwnd=h,.message=WM_KEYDOWN,.wParam=code});
}

static void check_grid(void){
    RECT pick=child(pick_button)->r, save=child(save_button)->r, action=child(start_button)->r;
    RECT in=child(input_box)->r, out=child(output_box)->r, info=child(status)->r;
    int gap=px(12), pad=px(20);
    assert(layout.title.left==pad && layout.title.top==pad);
    assert(layout.drop.left==pad && layout.drop.right==client.right-pad);
    assert(layout.drop.top==layout.subtitle.bottom+gap && height(layout.drop)>=px(52));
    assert(layout.drop.bottom+gap==pick.top && pick.bottom+gap==save.top);
    assert(save.bottom+gap==action.top && action.bottom+gap==layout.rule.top);
    assert(layout.rule.bottom+gap<=info.top && info.bottom<=client.bottom-pad);
    assert(pick.left==save.left && width(save)==width(pick) && pick.right==client.right-pad);
    assert(action.right==pick.right && info.right==action.right);
    assert(child(input_label)->r.left==pad && child(output_label)->r.left==pad);
    assert(child(input_label)->r.right+gap==layout.input.left);
    assert(layout.input.right+gap==pick.left && layout.output.right+gap==save.left);
    assert(in.left==out.left && in.right==out.right && in.left>layout.input.left);
    assert(in.top>pick.top && in.bottom<pick.bottom && out.top>save.top && out.bottom<save.bottom);
    assert(title_size==(16*(int)dpi+36)/72);
    window_proc(window,WM_PAINT,0,0);
    assert(dash_width==px(1) && labels==15 && objects==4 && !buffers);
}
static void test_layout(void){
    const UINT scales[]={96,120,144,168,192,240,288};
    assert(dpi==192 && client.right==1440 && client.bottom==840);
    check_grid();
    RECT normal={0,0,736,459};
    window_proc(window,WM_DPICHANGED,96,(LPARAM)&normal);
    RECT initial=frame(WIDTH,HEIGHT);
    assert(width(initial)==736 && height(initial)==459);
    for (size_t i=0;i<sizeof(scales)/sizeof(*scales);++i) {
        UINT d=scales[i];
        RECT tiny={0,0,100,100};
        window_proc(window,WM_DPICHANGED,d|(d<<16),(LPARAM)&tiny);
        MINMAXINFO size={0};
        window_proc(window,WM_GETMINMAXINFO,0,(LPARAM)&size);
        assert(dpi==d && client.right==px(600) && client.bottom==px(396));
        assert(size.ptMinTrackSize.x==client.right+px(16));
        assert(size.ptMinTrackSize.y==client.bottom+px(39));
        check_grid();
        int narrow=width(child(output_box)->r);
        set_status(window,SUCCESS,L"转换成功  ·  12345 张表，123456789 行，1000 份媒体\r\n"
                   L"已嵌入 1000 张，未嵌入 12345678 张（损坏 1234567，不支持 1234567，外部 1234567，超限 1234567）");
        check_grid();
        assert(height(child(status)->r)>=3*px(19));
        client=(RECT){0,0,px(1100),px(720)};
        window_proc(window,WM_SIZE,0,0);
        check_grid();
        assert(width(child(output_box)->r)==narrow+px(500));
    }
    window_proc(window,WM_DPICHANGED,96,(LPARAM)&initial);
    set_status(window,IDLE,L"请选择 HTML 文件。");
    check_grid();
    int before=blits;
    no_bitmap=true;
    window_proc(window,WM_PAINT,0,0);
    no_bitmap=false;
    assert(blits==before && !buffers && objects==4);
    check_mark=false;
}
static void draw_button(HWND button,UINT flags,COLORREF bg,COLORREF fg){
    RECT pos=child(button)->r;
    DRAWITEMSTRUCT item={.hwndItem=button,.itemState=flags,.hDC=H(12),
                         .rcItem={0,0,width(pos),height(pos)}};
    int before=blits;
    assert(window_proc(window,WM_DRAWITEM,child(button)->id,(LPARAM)&item));
    assert(fill_color==bg && text_color==fg && before+1==blits && !buffers && objects==4);
}
static void test_colors(void){
    for (int i=0;i<2;++i) {
        system_dark=i;
        window_proc(window,WM_SETTINGCHANGE,0,0);
        assert(colors==(i ? &dark : &light) && title_dark==system_dark);
        window_proc(window,WM_CTLCOLORSTATIC,12,(LPARAM)input_box);
        assert(fill_color==colors->field && text_color==colors->text);
        window_proc(window,WM_CTLCOLOREDIT,12,(LPARAM)output_box);
        assert(fill_color==colors->surface && text_color==colors->text);
        draw_button(start_button,ODS_DISABLED,colors->disabled,colors->dim);
        draw_button(start_button,ODS_FOCUS,colors->action,0xffffff);
        draw_button(start_button,ODS_SELECTED,colors->pressed,0xffffff);
        draw_button(pick_button,0,colors->surface,colors->text);
        draw_button(save_button,0,colors->surface,colors->text);
        MSG mouse={.hwnd=start_button,.message=WM_MOUSEMOVE};
        assert(!handle_input(window,&mouse) && hovered==start_button);
        draw_button(start_button,0,colors->hover,0xffffff);
        mouse.message=WM_MOUSELEAVE;
        assert(!handle_input(window,&mouse) && !hovered);
    }
    no_apis=true;
    window_proc(window,WM_THEMECHANGED,0,0);
    assert(colors==&light && !libraries);
    no_apis=false;
}
static void test_drag(void){
    no_registration=true;
    register_drop(window);
    assert(!libraries && !ole_inits && !registered && legacy_drop);
    no_registration=false;
    register_drop(window);
    assert(registered==1 && libraries==1 && ole_inits==1);
    DropIID iid={0x122,0,0,{0xc0,0,0,0,0,0,0,0x46}};
    void *iface=NULL;
    assert(!target.methods->query(&target,&iid,&iface) && iface==&target);
    assert(target.methods->release(&target)==2);
    iid.id++;
    assert(target.methods->query(&target,&iid,&iface)<0 && !iface);
    assert(!enter_files(2) && !dragging);
    assert(enter_files(7)==1 && dragging);
    window_proc(window,WM_PAINT,0,0);
    assert(dash_width==px(2) && dash_color==colors->accent && drop_fill==colors->highlight);
    target.methods->leave(&target);
    window_proc(window,WM_PAINT,0,0);
    assert(!dragging && drop_fill==colors->drop && dash_color==colors->dash);
    nDrop=2;
    DWORD effect=enter_files(3);
    target.methods->drop(&target,&data_object,0,(POINT){0,0},&effect);
    assert(!effect && !dragging && !enabled && state==FAILED && freed_media==1);
    assert(eq(line,L"尚未选择文件。请一次拖入一个路径有效的 HTML 文件。"));
    nDrop=1;
    effect=enter_files(3);
    target.methods->drop(&target,&data_object,0,(POINT){0,0},&effect);
    assert(effect==1 && !dragging && enabled && state==IDLE && freed_media==2 && !dropped);
    assert(eq(outBox,L"FAKE.目录/样例 文件.xls"));
}
static void test_dialogs(void){
    window_proc(window,WM_COMMAND,PICK,(LPARAM)pick_button);
    assert(enabled && eq(inBox,L"FAKE/示例.html") && eq(outBox,L"FAKE/示例.xls"));
    window_proc(window,WM_COMMAND,SAVE,(LPARAM)save_button);
    assert(enabled && eq(outBox,L"FAKE/另存为.xls"));
    cancel_dialog=true;
    window_proc(window,WM_COMMAND,PICK,(LPARAM)pick_button);
    window_proc(window,WM_COMMAND,SAVE,(LPARAM)save_button);
    assert(enabled && eq(inBox,L"FAKE/示例.html") && eq(outBox,L"FAKE/另存为.xls"));
    cancel_dialog=false;
    SetWindowTextW(output_box,L"");
    SetWindowTextW(input_box,L"");
    assert(!enabled);
}
static void test_window(void){
    assert(create_main_window()==window);
    assert(child_count==8 && legacy_drop && !enabled);
    const HWND order[]={input_box,pick_button,output_box,save_button,start_button};
    int tabs=0,buttons=0;
    for (int i=0;i<child_count;++i) {
        Control *c=children+i;
        if (c->style&WS_TABSTOP) {
            assert(tabs<5 && c==order[tabs]);
            ++tabs;
        }
        if (eq(c->type,L"BUTTON")) {
            ++buttons;
            assert((c->style&15)==BS_OWNERDRAW);
        }
    }
    assert(tabs==5 && buttons==3 && (child(input_box)->style&ES_READONLY));
    assert(!(child(output_box)->style&ES_READONLY) && !key(pick_button,9));
    assert(key(pick_button,VK_RETURN) && !started);
    test_layout();
    test_colors();
    test_drag();
    test_dialogs();
    puts("PASS Win32 UI，跨屏启动、7 档 DPI、最小尺寸、对齐与换行、双缓冲、明暗配色、三按钮与对话框、Tab 顺序和 OLE 拖入/移出/投递");
}
