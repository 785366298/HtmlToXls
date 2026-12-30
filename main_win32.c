#ifndef UNICODE
#define UNICODE
#endif
#define WIN32_LEAN_AND_MEAN
#ifdef HTX_FREESTANDING
#include "win_minimal.h"
#else
#include <windows.h>
#include <commdlg.h>
#include <shellapi.h>
#endif
#include "internal.h"

#define PATH_CAP 32768
#define DONE_MESSAGE (WM_APP+1)
#define TITLE L"HtmlToXls v1.1.7"
#define STAGE_MESSAGE (WM_APP+2)
enum { PICK = 101, SAVE, START, OUTPUT_ID, INPUT_ID };

typedef struct {
    wchar_t input[PATH_CAP], output[PATH_CAP], temp[PATH_CAP];
    wchar_t message[512];
    bool force, saving, success;
    HWND window;
    WPARAM id;
} Job;
static Job job;
static wchar_t selected[PATH_CAP];
static HANDLE thread;
static HINSTANCE instance;
static bool working;

static size_t length(const wchar_t *s) {
    size_t n = 0;
    while (s[n]) ++n;
    return n;
}
static wchar_t *copy(wchar_t *dest, const wchar_t *src) {
    while (*src) *dest++ = *src++;
    *dest = 0;
    return dest;
}
static wchar_t *number(wchar_t *dest, uint64_t value) {
    if (value >= 10) dest = number(dest,value/10);
    *dest++ = (wchar_t)('0'+value%10);
    *dest = 0;
    return dest;
}
static size_t directory_length(const wchar_t *path) {
    size_t n = 0;
    for (size_t i=0; path[i]; ++i)
        if (path[i] == '/' || path[i] == 92 || path[i] == ':') n = i+1;
    return n;
}

static bool file_write(void *out, const void *buf, size_t n) {
    DWORD actual;
    return WriteFile(out,buf,(DWORD)n,&actual,NULL) && actual == n;
}

static bool save_bytes(void *out, const void *buf, size_t n) {
    if (job.window && !job.saving) {
        job.saving=true;
        PostMessageW(job.window,STAGE_MESSAGE,job.id,1);
    }
    return file_write(out,buf,n);
}

static const char *destination(Job *j, HANDLE in) {
    HANDLE dst = CreateFileW(j->output,FILE_READ_ATTRIBUTES,
        FILE_SHARE_READ|FILE_SHARE_WRITE|FILE_SHARE_DELETE,NULL,OPEN_EXISTING,0,NULL);
    if (dst == INVALID_HANDLE_VALUE) {
        if (GetLastError() == ERROR_FILE_NOT_FOUND) return NULL;
        return "无法访问输出路径，请检查目录和权限";
    }
    BY_HANDLE_FILE_INFORMATION a,b;
    BOOL ok = GetFileInformationByHandle(in,&a) && GetFileInformationByHandle(dst,&b);
    CloseHandle(dst);
    if (!ok) return "无法确认输入和输出是否为同一文件";
    if (a.dwVolumeSerialNumber == b.dwVolumeSerialNumber &&
        a.nFileIndexHigh == b.nFileIndexHigh && a.nFileIndexLow == b.nFileIndexLow)
        return "输入和输出不能是同一个文件";
    return j->force ? NULL : "输出文件已存在，请确认覆盖";
}
static HANDLE create_temp(Job *j) {
    size_t n = directory_length(j->output);
    if (n+48 >= PATH_CAP) return INVALID_HANDLE_VALUE;
    memcpy(j->temp,j->output,n*sizeof(wchar_t));
    wchar_t *next = number(copy(j->temp+n,L".html2xls-"),GetCurrentProcessId());
    *next++ = '-';
    for (unsigned i=0; i<256; ++i) {
        copy(number(next,i),L".tmp");
        HANDLE f = CreateFileW(j->temp,GENERIC_WRITE,0,NULL,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,NULL);
        if (f != INVALID_HANDLE_VALUE || GetLastError() != ERROR_FILE_EXISTS) return f;
    }
    return INVALID_HANDLE_VALUE;
}

static const char *convert_open(Job *j, HANDLE in, HtxResult *result) {
    const char *error = destination(j,in);
    if (error) return error;
    LARGE_INTEGER size;
    if (!GetFileSizeEx(in,&size) || size.QuadPart < 0) return "无法读取文件大小";
    size_t n = (size_t)size.QuadPart;
    unsigned char *data = malloc(n ? n : 1);
    if (!data) return MEMORY_ERROR;
    for (size_t pos=0; pos<n;) {
        DWORD chunk = n-pos > 1048576 ? 1048576 : (DWORD)(n-pos), actual;
        if (!ReadFile(in,data+pos,chunk,&actual,NULL) || !actual) {
            free(data);
            return "读取输入文件失败";
        }
        pos += actual;
    }
    HANDLE out = create_temp(j);
    if (out == INVALID_HANDLE_VALUE) {
        free(data);
        return "无法在输出目录创建临时文件";
    }
    if (j->window) PostMessageW(j->window,STAGE_MESSAGE,j->id,0);
    if (!htx_convert(data,n,save_bytes,out,result)) error = result->error;
    free(data);
    if (!error && !FlushFileBuffers(out)) error = "写入磁盘失败";
    if (!CloseHandle(out) && !error) error = "关闭临时文件失败";
    if (!error) error = destination(j,in);
    DWORD flags = MOVEFILE_WRITE_THROUGH | (j->force ? MOVEFILE_REPLACE_EXISTING : 0);
    if (!error && !MoveFileExW(j->temp,j->output,flags))
        error = "保存失败，请检查目标文件是否被占用或目录是否可写";
    if (error && !DeleteFileW(j->temp)) error = "清理临时文件失败，请检查输出目录权限";
    return error;
}
static int convert(Job *j) {
    HtxResult result = {0};
    const char *error = "无法打开输入文件，请检查路径和权限";
    HANDLE in = CreateFileW(j->input,GENERIC_READ,FILE_SHARE_READ,NULL,
                            OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,NULL);
    if (in != INVALID_HANDLE_VALUE) {
        error = convert_open(j,in,&result);
        CloseHandle(in);
    }
    if (error) {
        wchar_t *p=copy(j->message,L"转换失败");
        if (result.error_row) {
            p=number(copy(p,L"  第 "),result.error_sheet);
            p=number(copy(p,L" 表，第 "),result.error_row);
            p=number(copy(p,L" 行，第 "),result.error_col);
            p=copy(p,L" 列附近");
        }
        p=copy(p,L"\r\n");
        if (!MultiByteToWideChar(CP_UTF8,0,error,-1,p,(int)(510-(p-j->message)))) copy(p,L"文件处理出错");
        return 1;
    }
    wchar_t *p=number(copy(j->message,L"转换成功  ·  "),result.sheets);
    p=number(copy(p,L" 张表，"),result.rows);
    p=number(copy(p,L" 行，"),result.unique_media);
    p=number(copy(p,L" 份媒体\r\n已嵌入 "),result.embedded);
    p=number(copy(p,L" 张，未嵌入 "),result.not_embedded);
    p=copy(p,L" 张");
    if (result.not_embedded) {
        p=number(copy(p,L"（损坏 "),result.image_bad);
        p=number(copy(p,L"，不支持 "),result.image_unsupported);
        p=number(copy(p,L"，外部 "),result.image_external);
        p=number(copy(p,L"，超限 "),result.image_over_limit);
        copy(p,L"）");
    }
    return 0;
}

#include "win_ui.h"

static DWORD WINAPI worker(void *window) {
    int code=convert(&job);
    job.success=code==0;
    /* Notification is a fast path. The UI timer owns the same completion
       check, including if this post fails or beats the thread's exit. */
    (void)PostMessageW((HWND)window,DONE_MESSAGE,job.id,0);
    return (DWORD)code;
}
static bool can_start(void) {
    return !working && GetWindowTextLengthW(input_box)>0 && GetWindowTextLengthW(output_box)>0;
}
static void ready(void) {
    EnableWindow(start_button,can_start());
}
static void busy(bool active) {
    working=active;
    if (active) {
        highlight_drop(job.window,false);
        SetFocus(input_box);
    }
    EnableWindow(pick_button,!active);
    EnableWindow(save_button,!active);
    EnableWindow(output_box,!active);
    SetWindowTextW(start_button,active ? L"正在转换…" : L"开始转换");
    ready();
}
static void complete(HWND hwnd, WPARAM id) {
    if (!working || id!=job.id || !thread || WaitForSingleObject(thread,0)!=WAIT_OBJECT_0) return;
    KillTimer(hwnd,job.id);
    CloseHandle(thread);
    thread=NULL;
    busy(false);
    set_status(hwnd,job.success ? SUCCESS : FAILED,job.message);
}
static bool path_ok(LPCWSTR s, bool output) {
    size_t n=length(s);
    if (!n || n>=PATH_CAP || *s=='-' || (*s=='/' && s[1]!='/')) return false;
    if (!output) return true;
    return n>directory_length(s)+4 && s[n-4]=='.' && (s[n-3]=='x' || s[n-3]=='X') &&
        (s[n-2]=='l' || s[n-2]=='L') && (s[n-1]=='s' || s[n-1]=='S');
}
static void start(HWND hwnd) {
    if (working) return;
    if (!GetWindowTextW(input_box,job.input,PATH_CAP) ||
        !GetWindowTextW(output_box,job.output,PATH_CAP) ||
        !path_ok(job.input,false) || !path_ok(job.output,true)) {
        set_status(hwnd,FAILED,L"请检查路径，输出文件名应以 .xls 结尾。");
        return;
    }
    job.force=GetFileAttributesW(job.output)!=INVALID_FILE_ATTRIBUTES;
    if (job.force && MessageBoxW(hwnd,L"输出文件已存在，确认覆盖吗？",TITLE,
                      MB_YESNO|MB_ICONWARNING|MB_DEFBUTTON2)!=IDYES) {
        set_status(hwnd,IDLE,L"已取消，原文件保留。");
        return;
    }
    if (!++job.id) ++job.id;
    job.window=hwnd;
    job.saving=false;
    if (!SetTimer(hwnd,job.id,150,NULL)) {
        set_status(hwnd,FAILED,L"无法启动任务监视，请重试。");
        return;
    }
    busy(true);
    set_status(hwnd,PROGRESS,L"正在读取 HTML 文件…");
    thread=CreateThread(NULL,0,worker,hwnd,0,NULL);
    if (!thread) {
        KillTimer(hwnd,job.id);
        busy(false);
        set_status(hwnd,FAILED,L"无法创建后台线程。");
    }
}
static void choose_input(HWND hwnd) {
    SetWindowTextW(input_box,selected);
    size_t base = directory_length(selected), dot = length(selected);
    for (size_t i=dot; i>base+1; --i) {
        if (selected[i-1] == '.') { dot = i-1; break; }
    }
    if (dot+5 > PATH_CAP) {
        SetWindowTextW(output_box,L"");
        ready();
        set_status(hwnd,FAILED,L"路径过长，请选择较短的输出路径。");
        return;
    }
    copy(selected+dot,L".xls");
    SetWindowTextW(output_box,selected);
    ready();
    set_status(hwnd,IDLE,L"已选择文件。确认输出路径后即可开始。");
}
static void browse(HWND hwnd, bool save) {
    OPENFILENAMEW d = {0};
    selected[0] = 0;
    if (save) GetWindowTextW(output_box,selected,PATH_CAP);
    d.lStructSize = sizeof(d);
    d.hwndOwner = hwnd;
    d.lpstrFilter = save ? L"Excel 97-2003 (*.xls)\0*.xls\0" :
        L"HTML 文件 (*.html;*.htm)\0*.html;*.htm\0所有文件 (*.*)\0*.*\0";
    d.lpstrFile = selected;
    d.nMaxFile = PATH_CAP;
    d.lpstrTitle = save ? L"选择输出位置" : L"选择 HTML 文件";
    d.lpstrDefExt = save ? L"xls" : L"html";
    d.Flags = OFN_EXPLORER|OFN_NOCHANGEDIR|OFN_PATHMUSTEXIST|OFN_HIDEREADONLY;
    if (save) {
        if (GetSaveFileNameW(&d)) {
            SetWindowTextW(output_box,selected);
            ready();
        }
    } else {
        d.Flags |= OFN_FILEMUSTEXIST;
        if (GetOpenFileNameW(&d)) choose_input(hwnd);
    }
}

static bool receive_files(HWND hwnd,HDROP drop) {
    if (working || !IsWindowEnabled(hwnd)) return false;
    if (DragQueryFileW(drop,0xffffffffu,NULL,0)!=1 ||
        DragQueryFileW(drop,0,NULL,0)>=PATH_CAP ||
        !DragQueryFileW(drop,0,selected,PATH_CAP)) {
        set_status(hwnd,FAILED,GetWindowTextLengthW(input_box) ?
            L"未更改选择，仍选中原文件。请一次拖入一个路径有效的 HTML 文件。" :
            L"尚未选择文件。请一次拖入一个路径有效的 HTML 文件。");
        return false;
    }
    choose_input(hwnd);
    return true;
}
#include "win_drop.h"

static HWND control(HWND parent,LPCWSTR type,LPCWSTR text,DWORD style,int id) {
    return CreateWindowExW(0,type,text,WS_CHILD|WS_VISIBLE|style,0,0,0,0,
                           parent,(HMENU)(intptr_t)id,instance,NULL);
}
static bool controls(HWND h) {
    dpi=window_dpi(h);
    DWORD button=WS_TABSTOP|BS_OWNERDRAW;
    input_label=control(h,L"STATIC",L"输入文件",SS_CENTERIMAGE,0);
    input_box=control(h,L"EDIT",L"",WS_TABSTOP|ES_AUTOHSCROLL|ES_READONLY,INPUT_ID);
    pick_button=control(h,L"BUTTON",L"选择文件…",button,PICK);
    output_label=control(h,L"STATIC",L"输出文件",SS_CENTERIMAGE,0);
    output_box=control(h,L"EDIT",L"",WS_TABSTOP|ES_AUTOHSCROLL,OUTPUT_ID);
    save_button=control(h,L"BUTTON",L"另存为…",button,SAVE);
    start_button=control(h,L"BUTTON",L"开始转换",button,START);
    status=control(h,L"STATIC",L"请选择 HTML 文件，默认保存为同目录下的同名 .xls 文件。",SS_NOPREFIX,0);
    if (!input_label || !output_label || !input_box || !output_box ||
        !pick_button || !save_button || !start_button || !status) return false;
    SendMessageW(output_box,EM_SETLIMITTEXT,PATH_CAP-1,0);
    refresh_theme(h);
    fonts();
    ready();
    DragAcceptFiles(h,TRUE);
    return true;
}
static LRESULT CALLBACK window_proc(HWND hwnd, UINT msg, WPARAM wp, LPARAM lp) {
    switch (msg) {
        case WM_CREATE:
            return controls(hwnd) ? 0 : -1;
        case WM_GETMINMAXINFO: {
            MINMAXINFO *m=(MINMAXINFO *)lp;
            RECT minimum=frame(MIN_WIDTH,MIN_HEIGHT);
            m->ptMinTrackSize.x=width(minimum);
            m->ptMinTrackSize.y=height(minimum);
            return 0;
        }
        case WM_SIZE:
            arrange(hwnd);
            return 0;
        case WM_DPICHANGED: {
            RECT *r=(RECT *)lp;
            dpi=LOWORD(wp);
            if (status) fonts();
            RECT minimum=frame(MIN_WIDTH,MIN_HEIGHT);
            int w=width(*r), h=height(*r);
            if (w<width(minimum)) w=width(minimum);
            if (h<height(minimum)) h=height(minimum);
            SetWindowPos(hwnd,NULL,r->left,r->top,w,h,SWP_NOZORDER|SWP_NOACTIVATE);
            arrange(hwnd);
            return 0;
        }
        case WM_SETTINGCHANGE:
        case WM_THEMECHANGED:
            refresh_theme(hwnd);
            return 0;
        case WM_ERASEBKGND:
            return 1;
        case WM_PAINT: {
            PAINTSTRUCT paint;
            HDC dc=BeginPaint(hwnd,&paint);
            RECT area;
            if (dc && GetClientRect(hwnd,&area)) render(dc,area,NULL);
            EndPaint(hwnd,&paint);
            return 0;
        }
        case WM_DRAWITEM: {
            const DRAWITEMSTRUCT *item=(const DRAWITEMSTRUCT *)lp;
            if (item && (wp==PICK || wp==SAVE || wp==START)) {
                render(item->hDC,item->rcItem,item);
                return TRUE;
            }
            break;
        }
        case WM_CTLCOLOREDIT:
        case WM_CTLCOLORSTATIC:
            return control_colors((HDC)wp,(HWND)lp);
        case WM_COMMAND:
            if (LOWORD(wp)==INPUT_ID || LOWORD(wp)==OUTPUT_ID) {
                if (HIWORD(wp)==EN_SETFOCUS || HIWORD(wp)==EN_KILLFOCUS)
                    InvalidateRect(hwnd,LOWORD(wp)==INPUT_ID ? &layout.input : &layout.output,FALSE);
                if (start_button && HIWORD(wp)==EN_CHANGE) {
                    ready();
                    /* The single-line edit sends EN_CHANGE for Save As too. */
                    if (!working && LOWORD(wp)==OUTPUT_ID && (state==SUCCESS || state==FAILED))
                        set_status(hwnd,IDLE,L"请确认输入文件和 .xls 输出路径。");
                }
            } else if (!working) {
                switch (LOWORD(wp)) {
                    case PICK: browse(hwnd,false); break;
                    case SAVE: browse(hwnd,true); break;
                    case START: case IDOK: if (can_start()) start(hwnd); break;
                }
            }
            return 0;
        case WM_DROPFILES:
            highlight_drop(hwnd,false);
            receive_files(hwnd,(HDROP)wp);
            DragFinish((HDROP)wp);
            return 0;
        case STAGE_MESSAGE:
            if (working && wp==job.id)
                set_status(hwnd,PROGRESS,lp ? L"正在保存工作簿…" : L"正在解析表格、处理图片和排版…");
            return 0;
        case WM_TIMER:
        case DONE_MESSAGE:
            complete(hwnd,wp);
            return 0;
        case WM_CLOSE:
            if (working) {
                set_status(hwnd,PROGRESS,L"转换尚未完成，结束后即可关闭窗口。");
                return 0;
            }
            break;
        case WM_DESTROY:
            unregister_drop();
            PostQuitMessage(0);
            return 0;
    }
    return DefWindowProcW(hwnd,msg,wp,lp);
}
static bool handle_input(HWND h,const MSG *msg) {
    HWND child=msg->hwnd;
    if (msg->message==WM_MOUSEMOVE && hovered!=child &&
        (child==pick_button || child==save_button || child==start_button)) {
        TRACKMOUSEEVENT track={sizeof(track),TME_LEAVE,child,0};
        if (TrackMouseEvent(&track)) {
            if (hovered) InvalidateRect(hovered,NULL,FALSE);
            hovered=child;
            InvalidateRect(child,NULL,FALSE);
        }
    } else if (msg->message==WM_MOUSELEAVE && hovered==child) {
        hovered=NULL;
        InvalidateRect(child,NULL,FALSE);
    }
    /* Override dialog-manager Enter even when a secondary button has focus.
       Tab/Shift+Tab and Space remain native. Modal dialogs run their own loop. */
    if (msg->message!=WM_KEYDOWN || (child!=h && !IsChild(h,child))) return false;
    if (msg->wParam==VK_ESCAPE && working) return true;
    if (msg->wParam!=VK_RETURN) return false;
    if (!(msg->lParam & (1L<<30)) && can_start()) start(h);
    return true;
}
static HWND create_main_window(void) {
    dpi=window_dpi(NULL);
    UINT initial_dpi=dpi;
    WNDCLASSW cls = {0};
    cls.lpfnWndProc = window_proc;
    cls.hInstance = instance;
    cls.hCursor = LoadCursorW(NULL,IDC_ARROW);
    cls.hIcon = LoadIconW(instance,(LPCWSTR)1);
    cls.lpszClassName = L"HtmlToXlsWindow";
    if (!RegisterClassW(&cls)) return NULL;
    RECT r=frame(WIDTH,HEIGHT);
    HWND h = CreateWindowExW(0,cls.lpszClassName,TITLE,FRAME_STYLE,CW_USEDEFAULT,CW_USEDEFAULT,
                             width(r),height(r),NULL,NULL,instance,NULL);
    /* WM_CREATE can discover a different scale on the launch monitor.
       Correct the hidden frame before the user sees the first paint. */
    if (h && initial_dpi!=dpi) {
        r=frame(WIDTH,HEIGHT);
        SetWindowPos(h,NULL,0,0,width(r),height(r),SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE);
    }
    if (h) arrange(h);
    return h;
}
static int gui(void) {
    HWND h=create_main_window();
    if (!h) return 1;
    register_drop(h);
    ShowWindow(h,SW_SHOW);
    SetFocus(pick_button);
    MSG msg;
    int result;
    while ((result = GetMessageW(&msg,NULL,0,0)) > 0) {
        if (!handle_input(h,&msg) && !IsDialogMessageW(h,&msg)) {
            TranslateMessage(&msg);
            DispatchMessageW(&msg);
        }
    }
    if (font) DeleteObject(font);
    if (small_font) DeleteObject(small_font);
    if (strong_font) DeleteObject(strong_font);
    if (heading_font) DeleteObject(heading_font);
    return result < 0 ? 1 : 0;
}
static int program(void) {
    instance = GetModuleHandleW(NULL);
    int argc = 0;
    LPWSTR *argv = CommandLineToArgvW(GetCommandLineW(),&argc);
    if (!argv) return 2;
    if (argc == 1) { LocalFree(argv); return gui(); }
    job.force=argc==4 && length(argv[3])==7 && !memcmp(argv[3],L"--force",7*sizeof(wchar_t));
    if ((argc!=3 && !job.force) || !path_ok(argv[1],false) || !path_ok(argv[2],true)) {
        LocalFree(argv);
        return 2;
    }
    copy(job.input,argv[1]);
    copy(job.output,argv[2]);
    LocalFree(argv);
    int rc = convert(&job);
    char buf[1600];
    copy(job.message+length(job.message),L"\r\n");
    int n = WideCharToMultiByte(CP_UTF8,0,job.message,-1,buf,sizeof(buf),NULL,NULL);
    HANDLE out = GetStdHandle(rc ? STD_ERROR_HANDLE : STD_OUTPUT_HANDLE);
    if (out && out != INVALID_HANDLE_VALUE && n>1) file_write(out,buf,(size_t)n-1);
    return rc;
}

#ifdef HTX_FREESTANDING
void win_entry(void) { ExitProcess((UINT)program()); }
#else
int WINAPI WinMain(HINSTANCE h, HINSTANCE prev, LPSTR cmd, int show) {
    (void)h; (void)prev; (void)cmd; (void)show;
    return program();
}
#endif
