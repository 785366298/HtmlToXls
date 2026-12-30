/* Presentation for the single Win32 window. Dimensions are in 96-dpi units
   except for point sizes. Native EDITs retain selection, IME and clipboard. */
#ifndef HTX_WIN_UI_H
#define HTX_WIN_UI_H

enum { WIDTH=720, HEIGHT=420, MIN_WIDTH=600, MIN_HEIGHT=396 };
#define FRAME_STYLE (WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX|WS_THICKFRAME|WS_MAXIMIZEBOX|WS_CLIPCHILDREN)
typedef enum { IDLE, PROGRESS, SUCCESS, FAILED } State;
typedef struct {
    COLORREF page, surface, field, text, muted, border, rule;
    COLORREF drop, dash, highlight, accent, action, hover, pressed;
    COLORREF disabled, dim, success, error;
} Palette;
/* Convert each design colour from RRGGBB to a Win32 COLORREF. */
#define HEX(v) ((((v)&255u)<<16)|((v)&0xff00u)|((v)>>16))
static const Palette light={
    .page=HEX(0xf7f9fc), .surface=HEX(0xffffff), .field=HEX(0xeff3f8),
    .text=HEX(0x172338), .muted=HEX(0x56667b), .border=HEX(0xc5cfdd), .rule=HEX(0xdbe2ed),
    .drop=HEX(0xf0f6ff), .dash=HEX(0x82a6d9), .highlight=HEX(0xdbeaff),
    .accent=HEX(0x165cbb), .action=HEX(0x164fae), .hover=HEX(0x1b60c8), .pressed=HEX(0x103e8c),
    .disabled=HEX(0xe2e7ef), .dim=HEX(0x657287), .success=HEX(0x087348), .error=HEX(0xb42332)
};
static const Palette dark={
    .page=HEX(0x181b21), .surface=HEX(0x282d36), .field=HEX(0x20252d),
    .text=HEX(0xf1f4fa), .muted=HEX(0xb3bfd1), .border=HEX(0x4b5667), .rule=HEX(0x37404e),
    .drop=HEX(0x1c2a3d), .dash=HEX(0x668aba), .highlight=HEX(0x243f64),
    .accent=HEX(0x8bbdff), .action=HEX(0x215cc3), .hover=HEX(0x2769d1), .pressed=HEX(0x17479e),
    .disabled=HEX(0x303641), .dim=HEX(0x99a6ba), .success=HEX(0x63d9a4), .error=HEX(0xff929b)
};
#undef HEX
static const Palette *colors=&light;
static HWND input_box, output_box, pick_button, save_button, start_button, status;
static HWND input_label, output_label, hovered;
static HFONT font, small_font, strong_font, heading_font;
static UINT dpi=96;
static State state;
static bool dragging;
static struct {
    RECT title, subtitle, drop, input, output, rule, indicator;
} layout;

static int px(int value) { return (value*(int)dpi+48)/96; }
static int width(RECT r) { return r.right-r.left; }
static int height(RECT r) { return r.bottom-r.top; }
static RECT inset(RECT r,int amount) {
    return (RECT){r.left+amount,r.top+amount,r.right-amount,r.bottom-amount};
}
static UINT window_dpi(HWND h) {
    typedef UINT (WINAPI *GetDpi)(HWND);
    GetDpi get_dpi=(GetDpi)GetProcAddress(GetModuleHandleW(L"user32.dll"),"GetDpiForWindow");
    if (get_dpi && h) {
        UINT value=get_dpi(h);
        if (value) return value;
    }
    HDC dc=GetDC(h);
    if (!dc) return 96;
    int value=GetDeviceCaps(dc,88);
    ReleaseDC(h,dc);
    return value>0 ? (UINT)value : 96;
}
static RECT frame(int w,int h) {
    typedef BOOL (WINAPI *Adjust)(RECT *,DWORD,BOOL,DWORD,UINT);
    Adjust adjust=(Adjust)GetProcAddress(GetModuleHandleW(L"user32.dll"),"AdjustWindowRectExForDpi");
    RECT r={0,0,px(w),px(h)};
    if (!adjust || !adjust(&r,FRAME_STYLE,FALSE,0,dpi))
        AdjustWindowRect(&r,FRAME_STYLE,FALSE);
    return r;
}
static void refresh_theme(HWND h) {
    typedef int32_t (WINAPI *ReadValue)(HKEY,LPCWSTR,LPCWSTR,DWORD,DWORD *,void *,DWORD *);
    typedef HRESULT (WINAPI *SetAttribute)(HWND,DWORD,const void *,DWORD);
    BOOL use_dark=FALSE;
    HINSTANCE registry=LoadLibraryExW(L"advapi32.dll",NULL,LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (registry) {
        ReadValue read_value=(ReadValue)GetProcAddress(registry,"RegGetValueW");
        DWORD value=1, bytes=sizeof(value);
        if (read_value && !read_value(HKEY_CURRENT_USER,
            L"Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize",
            L"AppsUseLightTheme",RRF_RT_REG_DWORD,NULL,&value,&bytes)) use_dark=!value;
        FreeLibrary(registry);
    }
    colors=use_dark ? &dark : &light;
    HINSTANCE dwm=LoadLibraryExW(L"dwmapi.dll",NULL,LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (dwm) {
        SetAttribute attr=(SetAttribute)GetProcAddress(dwm,"DwmSetWindowAttribute");
        /* DWMWA_USE_IMMERSIVE_DARK_MODE, where supported by the compositor. */
        if (attr) attr(h,20,&use_dark,sizeof(use_dark));
        FreeLibrary(dwm);
    }
    HWND all[]={h,input_label,output_label,input_box,output_box,pick_button,save_button,start_button,status};
    for (size_t i=0;i<sizeof(all)/sizeof(*all);++i)
        if (all[i]) InvalidateRect(all[i],NULL,FALSE);
}
static HFONT make_font(int points,int weight) {
    int pixels=(points*(int)dpi+36)/72;
    return CreateFontW(-pixels,0,0,0,weight,0,0,0,1,0,0,5,0,L"Microsoft YaHei UI");
}
static void replace_font(HFONT *old,HFONT next) {
    if (!next) return;
    if (*old) DeleteObject(*old);
    *old=next;
}
static void fonts(void) {
    HFONT body=make_font(11,400), small=make_font(10,400);
    if (body) {
        HWND normal[]={input_label,output_label,input_box,output_box,pick_button,save_button,start_button};
        for (size_t i=0;i<sizeof(normal)/sizeof(*normal);++i)
            SendMessageW(normal[i],WM_SETFONT,(WPARAM)body,TRUE);
        replace_font(&font,body);
    }
    if (small) {
        SendMessageW(status,WM_SETFONT,(WPARAM)small,TRUE);
        replace_font(&small_font,small);
    }
    replace_font(&strong_font,make_font(11,600));
    replace_font(&heading_font,make_font(16,700));
}

static int measure(HDC dc,HFONT face,LPCWSTR text,int limit) {
    RECT r={0,0,limit,0};
    HGDIOBJ old=SelectObject(dc,face);
    DrawTextW(dc,text,-1,&r,DT_CALCRECT|DT_NOPREFIX|(limit ? DT_WORDBREAK : DT_SINGLELINE));
    SelectObject(dc,old);
    return height(r);
}
static void path_row(RECT box,HWND label,HWND edit,HWND button,int right,int line) {
    int pad=px(20), gap=px(12), x=box.right+gap;
    MoveWindow(label,pad,box.top,box.left-gap-pad,height(box),TRUE);
    MoveWindow(edit,box.left+px(10),box.top+(height(box)-line)/2,width(box)-2*px(10),line,TRUE);
    MoveWindow(button,x,box.top,right-x,height(box),TRUE);
}
static void arrange(HWND h) {
    RECT area;
    if (!status || !GetClientRect(h,&area) || area.right<=0 || area.bottom<=0) return;
    int pad=px(20), gap=px(12), right=area.right-pad, bottom=area.bottom-pad;
    int status_x=pad+px(28), text_height=px(20), edit_height=px(22);
    HDC dc=GetDC(h);
    if (dc) {
        wchar_t message[512];
        GetWindowTextW(status,message,512);
        text_height=measure(dc,small_font,message,right-status_x);
        edit_height=measure(dc,font,L"输入 Aa",0);
        ReleaseDC(h,dc);
    }

    /* Anchor rows to the bottom. Only the drop area absorbs extra height.
       Reserve two status lines, expanding for wrapped counts or errors. */
    int footer=bottom-(text_height>px(44) ? text_height : px(44));
    int text_y=footer+(bottom-footer-text_height)/2;
    layout.indicator=(RECT){pad,text_y,pad+px(18),text_y+px(20)};
    layout.rule=(RECT){pad,footer-gap-px(1),right,footer-gap};
    int action_y=layout.rule.top-gap-px(40);
    int field_x=pad+px(68)+gap, field_right=right-px(116)-gap;
    int out_y=action_y-gap-px(36), in_y=out_y-gap-px(36);
    layout.output=(RECT){field_x,out_y,field_right,out_y+px(36)};
    layout.input=(RECT){field_x,in_y,field_right,in_y+px(36)};
    layout.title=(RECT){pad,pad,right,pad+px(30)};
    layout.subtitle=(RECT){pad,layout.title.bottom,right,layout.title.bottom+px(22)};
    layout.drop=(RECT){pad,layout.subtitle.bottom+gap,right,in_y-gap};
    path_row(layout.input,input_label,input_box,pick_button,right,edit_height);
    path_row(layout.output,output_label,output_box,save_button,right,edit_height);
    MoveWindow(start_button,right-px(156),action_y,px(156),px(40),TRUE);
    MoveWindow(status,status_x,text_y,right-status_x,text_height,TRUE);
    InvalidateRect(h,NULL,FALSE);
}
static COLORREF status_color(void) {
    switch (state) {
        case SUCCESS: return colors->success;
        case FAILED: return colors->error;
        case PROGRESS: return colors->accent;
        default: return colors->muted;
    }
}
static void set_status(HWND h,State kind,LPCWSTR text) {
    state=kind;
    SetWindowTextW(status,text);
    arrange(h);
}
static void highlight_drop(HWND h,bool active) {
    if (dragging==active) return;
    dragging=active;
    InvalidateRect(h,&layout.drop,FALSE);
}

static HBRUSH brush(HDC dc,COLORREF color) {
    SetDCBrushColor(dc,color);
    return (HBRUSH)GetStockObject(DC_BRUSH);
}
static LRESULT control_colors(HDC dc,HWND child) {
    COLORREF bg=colors->page, fg=colors->text;
    if (child==input_box || (child==output_box && working)) bg=colors->field;
    else if (child==output_box) bg=colors->surface;
    else if (child==status) fg=status_color();
    SetTextColor(dc,fg);
    SetBkColor(dc,bg);
    return (LRESULT)brush(dc,bg);
}
static void rounded(HDC dc,RECT r,int radius,COLORREF fill,HPEN pen) {
    HGDIOBJ old_brush=SelectObject(dc,brush(dc,fill));
    HGDIOBJ old_pen=SelectObject(dc,pen ? pen : GetStockObject(NULL_PEN));
    RoundRect(dc,r.left,r.top,r.right,r.bottom,radius*2,radius*2);
    SelectObject(dc,old_pen);
    SelectObject(dc,old_brush);
}
static void panel(HDC dc,RECT r,COLORREF bg,COLORREF edge,int stroke) {
    rounded(dc,r,px(7),edge,NULL);
    rounded(dc,inset(r,stroke),px(7)-stroke,bg,NULL);
}
static void label(HDC dc,RECT r,HFONT face,COLORREF color,LPCWSTR text,UINT align) {
    HGDIOBJ old=SelectObject(dc,face);
    SetTextColor(dc,color);
    DrawTextW(dc,text,-1,&r,DT_NOPREFIX|DT_SINGLELINE|DT_VCENTER|align);
    SelectObject(dc,old);
}
static void stroke(HDC dc,POINT *points,int n,COLORREF color) {
    HPEN pen=CreatePen(PS_SOLID,px(2),color);
    if (!pen) return;
    HGDIOBJ old=SelectObject(dc,pen);
    Polyline(dc,points,n);
    SelectObject(dc,old);
    DeleteObject(pen);
}
static void paint_drop(HDC dc) {
    RECT r=layout.drop;
    int thickness=dragging ? px(2) : px(1);
    DWORD pattern[]={(DWORD)px(7),(DWORD)px(5)};
    LOGBRUSH ink={BS_SOLID,dragging ? colors->accent : colors->dash,0};
    HPEN dash=ExtCreatePen(PS_GEOMETRIC|PS_USERSTYLE|PS_ENDCAP_FLAT,thickness,&ink,2,pattern);
    if (!dash) dash=CreatePen(PS_SOLID,thickness,ink.lbColor);
    rounded(dc,inset(r,thickness/2),px(12),dragging ? colors->highlight : colors->drop,dash);
    if (dash) DeleteObject(dash);

    bool icon=height(r)>=px(94);
    int center=(r.top+r.bottom)/2, y=center-px(23)+(icon ? px(15) : 0);
    if (icon) {
        int x=(r.left+r.right)/2, top=y-px(30);
        POINT arrow[]={{x-px(6),top+px(6)},{x,top},{x+px(6),top+px(6)}};
        POINT shaft[]={{x,top},{x,top+px(14)}};
        POINT tray[]={{x-px(10),top+px(13)},{x-px(10),top+px(20)},
                      {x+px(10),top+px(20)},{x+px(10),top+px(13)}};
        stroke(dc,arrow,3,colors->accent);
        stroke(dc,shaft,2,colors->accent);
        stroke(dc,tray,4,colors->accent);
    }
    label(dc,(RECT){r.left,y,r.right,y+px(24)},strong_font,
          dragging ? colors->accent : colors->text,L"把 HTML 文件拖到这里",DT_CENTER);
    label(dc,(RECT){r.left,y+px(26),r.right,y+px(46)},small_font,colors->muted,
          L"或点击下方选择文件",DT_CENTER);
}
static void paint_status(HDC dc) {
    FillRect(dc,&layout.rule,brush(dc,colors->rule));
    RECT r=layout.indicator;
    int x=(r.left+r.right)/2, y=(r.top+r.bottom)/2;
    if (state==SUCCESS) {
        POINT check[]={{x-px(7),y},{x-px(2),y+px(5)},{x+px(7),y-px(5)}};
        stroke(dc,check,3,status_color());
    } else {
        int radius=px(4);
        rounded(dc,(RECT){x-radius,y-radius,x+radius,y+radius},radius,status_color(),NULL);
    }
}
static void paint_page(HDC dc) {
    label(dc,layout.title,heading_font,colors->text,L"HtmlToXls",0);
    label(dc,layout.subtitle,small_font,colors->muted,L"HTML 表格转 Excel .xls，图片一并嵌入",0);
    paint_drop(dc);
    HWND focus=GetFocus();
    panel(dc,layout.input,colors->field,focus==input_box ? colors->accent : colors->border,
          focus==input_box ? px(2) : px(1));
    panel(dc,layout.output,working ? colors->field : colors->surface,
          focus==output_box ? colors->accent : colors->border,focus==output_box ? px(2) : px(1));
    paint_status(dc);
}
static void paint_button(HDC dc,const DRAWITEMSTRUCT *item) {
    HWND button=item->hwndItem;
    RECT r=item->rcItem;
    bool primary=button==start_button, down=item->itemState&ODS_SELECTED;
    bool disabled=item->itemState&ODS_DISABLED, hot=hovered==button;
    COLORREF bg=down ? colors->highlight : hot ? colors->drop : colors->surface;
    COLORREF border=hot || down ? colors->accent : colors->border, fg=colors->text;
    if (disabled) {
        bg=border=colors->disabled;
        fg=colors->dim;
    } else if (primary) {
        bg=border=down ? colors->pressed : hot ? colors->hover : colors->action;
        fg=0xffffff;
    }
    panel(dc,r,bg,border,px(1));
    if (!disabled && (item->itemState&ODS_FOCUS) && !(item->itemState&ODS_NOFOCUSRECT))
        panel(dc,inset(r,px(3)),bg,primary ? fg : colors->accent,px(1));
    wchar_t caption[32];
    GetWindowTextW(button,caption,32);
    label(dc,r,primary ? strong_font : font,fg,caption,DT_CENTER);
}
/* The parent and each owner-drawn button have separate client DCs. Paint
   once to memory, falling back to the original DC on allocation failure. */
static void render(HDC dest,RECT r,const DRAWITEMSTRUCT *button) {
    int w=width(r), h=height(r);
    if (w<=0 || h<=0) return;
    HDC mem=CreateCompatibleDC(dest);
    HBITMAP bitmap=mem ? CreateCompatibleBitmap(dest,w,h) : NULL;
    HGDIOBJ old=bitmap ? SelectObject(mem,bitmap) : NULL;
    HDC dc=old ? mem : dest;
    int mode=SetBkMode(dc,TRANSPARENT);
    FillRect(dc,&r,brush(dc,colors->page));
    if (button) paint_button(dc,button);
    else paint_page(dc);
    SetBkMode(dc,mode);
    if (old) {
        BitBlt(dest,0,0,w,h,mem,0,0,SRCCOPY);
        SelectObject(mem,old);
    }
    if (bitmap) DeleteObject(bitmap);
    if (mem) DeleteDC(mem);
}
#endif
