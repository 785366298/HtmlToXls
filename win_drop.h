/* WM_DROPFILES only arrives on release. Use the shell's CF_HDROP data via
   IDropTarget for enter/leave feedback, with the same single-file validation.
   This single-window target lives on the UI apartment for the whole session. */
#ifndef HTX_WIN_DROP_H
#define HTX_WIN_DROP_H

/* Win64 IDropTarget and the prefix of IDataObject through QueryGetData. */
typedef struct { DWORD id; WORD major, minor; unsigned char tail[8]; } DropIID;
typedef struct { WORD format; void *device; DWORD aspect; int32_t index; DWORD medium; } DropFormat;
typedef struct { DWORD type; HDROP files; void *owner; } DropMedium;
typedef struct FileData FileData;
typedef struct {
    FARPROC unknown[3];
    HRESULT (WINAPI *get)(FileData *,DropFormat *,DropMedium *);
    FARPROC get_here;
    HRESULT (WINAPI *query)(FileData *,DropFormat *);
} FileDataMethods;
struct FileData { const FileDataMethods *methods; };

typedef struct DropTarget DropTarget;
typedef struct {
    HRESULT (WINAPI *query)(DropTarget *,const DropIID *,void **);
    ULONG (WINAPI *add_ref)(DropTarget *);
    ULONG (WINAPI *release)(DropTarget *);
    HRESULT (WINAPI *enter)(DropTarget *,FileData *,DWORD,POINT,DWORD *);
    HRESULT (WINAPI *over)(DropTarget *,DWORD,POINT,DWORD *);
    HRESULT (WINAPI *leave)(DropTarget *);
    HRESULT (WINAPI *drop)(DropTarget *,FileData *,DWORD,POINT,DWORD *);
} DropMethods;
struct DropTarget {
    const DropMethods *methods;
    ULONG refs;
    HWND window;
    bool files;
    HINSTANCE ole;
    void (WINAPI *uninitialize)(void);
    HRESULT (WINAPI *revoke)(HWND);
    void (WINAPI *free_medium)(DropMedium *);
};
_Static_assert(sizeof(DropIID)==16 && sizeof(DropFormat)==32 && sizeof(DropMedium)==24 &&
               sizeof(DropMethods)==56 && offsetof(FileDataMethods,query)==40, "Win64 OLE ABI");

static ULONG WINAPI drop_add_ref(DropTarget *t) { return ++t->refs; }
static ULONG WINAPI drop_release(DropTarget *t) { return --t->refs; }
static HRESULT WINAPI drop_query(DropTarget *t,const DropIID *iid,void **out) {
    static const DropIID unknown={0,0,0,{0xc0,0,0,0,0,0,0,0x46}};
    static const DropIID target={0x122,0,0,{0xc0,0,0,0,0,0,0,0x46}};
    if (!out) return (HRESULT)0x80004003u; /* E_POINTER */
    if (memcmp(iid,&unknown,sizeof(*iid)) && memcmp(iid,&target,sizeof(*iid))) {
        *out=NULL;
        return (HRESULT)0x80004002u; /* E_NOINTERFACE */
    }
    *out=t;
    drop_add_ref(t);
    return 0;
}

static DropFormat file_format(void) {
    /* CF_HDROP, DVASPECT_CONTENT, all data, TYMED_HGLOBAL */
    return (DropFormat){15,NULL,1,-1,1};
}
static HRESULT WINAPI drop_over(DropTarget *t,DWORD keys,POINT point,DWORD *effect) {
    (void)keys; (void)point;
    /* Accept COPY only. The shell must never move or delete the source. */
    *effect &= t->files && !working && IsWindowEnabled(t->window) ? 1u : 0u;
    highlight_drop(t->window,*effect!=0);
    return 0;
}
static HRESULT WINAPI drop_enter(DropTarget *t,FileData *data,DWORD keys,POINT point,DWORD *effect) {
    DropFormat fmt=file_format();
    t->files=data && data->methods->query(data,&fmt)==0;
    return drop_over(t,keys,point,effect);
}
static HRESULT WINAPI drop_leave(DropTarget *t) {
    t->files=false;
    highlight_drop(t->window,false);
    return 0;
}
static HRESULT WINAPI drop_files(DropTarget *t,FileData *data,DWORD keys,POINT point,DWORD *effect) {
    drop_over(t,keys,point,effect);
    drop_leave(t);
    if (!*effect) return 0;
    *effect=0;
    DropFormat fmt=file_format();
    DropMedium medium={0};
    if (data && data->methods->get(data,&fmt,&medium)==0) {
        /* ReleaseStgMedium owns this handle, unlike WM_DROPFILES. */
        if (medium.type!=fmt.medium || !medium.files)
            set_status(t->window,FAILED,L"拖入的内容不是有效的文件列表。");
        else if (receive_files(t->window,medium.files)) *effect=1;
        t->free_medium(&medium);
    } else {
        set_status(t->window,FAILED,L"无法读取拖入的文件，请点击「选择文件…」。");
    }
    return 0;
}

static const DropMethods drop_methods={
    drop_query,drop_add_ref,drop_release,drop_enter,drop_over,drop_leave,drop_files
};
static DropTarget target={.methods=&drop_methods,.refs=1};

static void register_drop(HWND h) {
    typedef HRESULT (WINAPI *Initialize)(void *);
    typedef HRESULT (WINAPI *Register)(HWND,DropTarget *);
    typedef void (WINAPI *Uninitialize)(void);
    typedef HRESULT (WINAPI *Revoke)(HWND);
    typedef void (WINAPI *FreeMedium)(DropMedium *);
    HINSTANCE ole=LoadLibraryExW(L"ole32.dll",NULL,LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!ole) return;
    Initialize init=(Initialize)GetProcAddress(ole,"OleInitialize");
    Register reg=(Register)GetProcAddress(ole,"RegisterDragDrop");
    target.uninitialize=(Uninitialize)GetProcAddress(ole,"OleUninitialize");
    target.revoke=(Revoke)GetProcAddress(ole,"RevokeDragDrop");
    target.free_medium=(FreeMedium)GetProcAddress(ole,"ReleaseStgMedium");
    if (init && reg && target.uninitialize && target.revoke && target.free_medium && init(NULL)>=0) {
        target.window=h;
        if (reg(h,&target)==0) {
            target.ole=ole;
            return;
        }
        target.uninitialize();
    }
    FreeLibrary(ole);
}
static void unregister_drop(void) {
    if (!target.ole) return;
    target.revoke(target.window);
    target.uninitialize();
    FreeLibrary(target.ole);
    target.ole=NULL;
}
#endif
