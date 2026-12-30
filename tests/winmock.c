/* Linux-only Win64 API test doubles. Workers and messages are stepped
   independently so missed, early and stale completion can be reproduced. */
#include <stdio.h>
#include <assert.h>
#include <string.h>
#include <stdlib.h>
#define __stdcall
#define __declspec(a)
#define HTX_FREESTANDING
#include "../main_win32.c"
static wchar_t inBox[PATH_CAP],outBox[PATH_CAP],line[512],dest[PATH_CAP],big[PATH_CAP+2];
static wchar_t **args;
static int nargs,nDrop=1,dropped,exists,identical,askYes=6,started,postOk=1,posted,shortW,deleted,published,failThread;
static DWORD err,moved;
static int enabled,finished,closed,timers,fail_timer;
static WPARAM active_id;
static const HWND window=(HWND)(uintptr_t)8;
static const char html[]="<table><tr><td>FAKE<img alt='example'></table>";
static int eq(LPCWSTR a,LPCWSTR b){return length(a)==length(b)&&!memcmp(a,b,length(a)*2);}
#define H(x) ((HANDLE)(uintptr_t)(x))

typedef struct {
    RECT r;
    LPCWSTR type;
    DWORD style;
    int id;
    bool disabled;
    wchar_t caption[512];
} Control;
static Control children[8];
static int child_count;
static HWND focus;
static RECT client={0,0,720,420};
static bool legacy_drop;
static WNDPROC registered_proc;
static Control *child(HWND h) {
    Control *c=h;
    assert(c>=children && c<children+child_count);
    return c;
}
HWND CreateWindowExW(DWORD ex,LPCWSTR type,LPCWSTR title,DWORD style,int x,int y,int w,int ht,
                     HWND parent,HMENU id,HINSTANCE inst,void *extra) {
    if (!parent) {
        assert(eq(title,L"HtmlToXls v1.1.6") && (style&WS_CLIPCHILDREN));
        assert(w==736 && ht==459 && dpi==96 && registered_proc==window_proc);
        client=(RECT){0,0,w-16,ht-39};
        assert(!registered_proc(window,WM_CREATE,0,0));
        return window;
    }
    assert(!ex && parent==window && child_count<8);
    Control *c=&children[child_count++];
    c->type=type;
    c->style=style;
    c->id=(int)(uintptr_t)id;
    copy(c->caption,title);
    return c;
}
static wchar_t *caption(HWND h) {
    if (h==input_box) return inBox;
    if (h==output_box) return outBox;
    return child(h)->caption;
}
BOOL SetWindowTextW(HWND h,LPCWSTR s){
    assert(length(s)<(size_t)(h==input_box || h==output_box ? PATH_CAP : 512));
    copy(caption(h),s);
    if (h==status) copy(line,s);
    if (h==output_box) window_proc(window,WM_COMMAND,OUTPUT_ID | (EN_CHANGE<<16),(LPARAM)h);
    return TRUE;
}
int GetWindowTextW(HWND h,LPWSTR s,int n){
    LPCWSTR x=caption(h);
    assert(length(x)<(unsigned)n);
    copy(s,x);
    return (int)length(x);
}
UINT DragQueryFileW(HDROP d,UINT i,LPWSTR s,UINT n){
 if(i==0xffffffffu)return nDrop;
 if(s)copy(s,L"FAKE.目录/样例 文件.html");
 return length(L"FAKE.目录/样例 文件.html");
}
void DragFinish(HDROP d){dropped++;}
DWORD GetFileAttributesW(LPCWSTR c){return exists?128:INVALID_FILE_ATTRIBUTES;}
int MessageBoxW(HWND a,LPCWSTR b,LPCWSTR c,UINT flags){assert(flags&MB_DEFBUTTON2);return askYes;}
HANDLE CreateThread(void *a,size_t b,THREADPROC fn,void *v,DWORD d,DWORD *e){
 if(failThread)return NULL;
 assert(fn==worker);started++;return H(7);
}
BOOL PostMessageW(HWND w,UINT m,WPARAM p,LPARAM l){
 assert(p==active_id);
 if(m==STAGE_MESSAGE) return postOk;
 assert(m==DONE_MESSAGE);
 posted+=postOk;
 return postOk;}
BOOL CloseHandle(HANDLE f){ if(f==H(7)) ++closed; return 1; }
DWORD GetCurrentProcessId(void){return 123;}
DWORD GetLastError(void){return err;}
HANDLE CreateFileW(LPCWSTR s,DWORD a,DWORD share,void *sa,DWORD disp,DWORD attr,HANDLE h){
 if(a==GENERIC_READ)return H(10);
 if(a==GENERIC_WRITE){assert(disp==CREATE_NEW);return H(11);}
 if(!exists){err=ERROR_FILE_NOT_FOUND;return INVALID_HANDLE_VALUE;}return H(12);
}
BOOL GetFileInformationByHandle(HANDLE f,BY_HANDLE_FILE_INFORMATION *a){
 memset(a,0,sizeof(*a));a->nFileIndexLow=identical?1:(DWORD)(uintptr_t)f;return 1;
}
BOOL GetFileSizeEx(HANDLE f,LARGE_INTEGER *n){n->QuadPart=sizeof(html)-1;return 1;}
BOOL ReadFile(HANDLE f,void *buf,DWORD n,DWORD *actual,void *o){memcpy(buf,html,n);*actual=n;return 1;}
BOOL WriteFile(HANDLE f,const void *buf,DWORD n,DWORD *actual,void *o){
 assert(f==H(11)&&n==5632);*actual=n-shortW;return 1;
}
BOOL FlushFileBuffers(HANDLE f){return 1;}
BOOL MoveFileExW(LPCWSTR a,LPCWSTR b,DWORD f){published++;copy(dest,b);moved=f;return 1;}
BOOL DeleteFileW(LPCWSTR a){deleted++;return 1;}
LPWSTR *CommandLineToArgvW(LPCWSTR x,int *n){*n=nargs;return args;}

uintptr_t SetTimer(HWND h,uintptr_t id,UINT ms,void *fn){
    if(fail_timer) return 0;
    assert(h==window && id && !timers);
    active_id=id;
    finished=0;
    ++timers;
    return id;
}
BOOL KillTimer(HWND h,uintptr_t id){
    assert(id==active_id && timers==1);
    --timers;
    return TRUE;
}
DWORD WaitForSingleObject(HANDLE f,DWORD wait){
    assert(f==H(7) && !wait);
    return finished?WAIT_OBJECT_0:258;
}
int GetWindowTextLengthW(HWND h){return (int)length(caption(h));}
BOOL EnableWindow(HWND h,BOOL on){
    if(h==start_button) enabled=on;
    child(h)->disabled=!on;
    return TRUE;
}
BOOL IsWindowEnabled(HWND h){return h==window || !child(h)->disabled;}
HWND GetFocus(void){return focus;}
HWND SetFocus(HWND h){HWND old=focus; focus=h; return old;}
BOOL IsChild(HWND h,HWND c){return h==window && c!=window;}
BOOL TrackMouseEvent(TRACKMOUSEEVENT *e){assert(e->dwFlags==TME_LEAVE);return TRUE;}
BOOL MoveWindow(HWND h,int x,int y,int w,int ht,BOOL redraw){
    assert(x>=0 && y>=0 && w>0 && ht>0 && x+w<=client.right && y+ht<=client.bottom);
    child(h)->r=(RECT){x,y,x+w,y+ht};
    return TRUE;
}
BOOL SetWindowPos(HWND h,HWND after,int x,int y,int w,int ht,UINT flags){
    assert(h==window && (flags&SWP_NOZORDER));
    client=(RECT){0,0,w-px(16),ht-px(39)};
    return TRUE;
}
BOOL AdjustWindowRect(RECT *r,DWORD style,BOOL menu){
    assert(style&WS_CLIPCHILDREN);
    r->right+=px(16); r->bottom+=px(39);
    return TRUE;
}
BOOL GetClientRect(HWND h,RECT *r){assert(h==window);*r=client;return TRUE;}
BOOL InvalidateRect(HWND h,const RECT *r,BOOL erase){assert(h && !erase);return TRUE;}
HANDLE GetDC(HWND h){return H(12);}
int ReleaseDC(HWND h,HANDLE dc){return 1;}
int GetDeviceCaps(HANDLE h,int index){return 96;}
void DragAcceptFiles(HWND h,BOOL accept){legacy_drop=accept;}
HANDLE GetProcessHeap (void) { return 0; }
void * HeapAlloc (HANDLE p0, DWORD p1, size_t p2) { return 0; }
void * HeapReAlloc (HANDLE p0, DWORD p1, void * p2, size_t p3) { return 0; }
BOOL HeapFree (HANDLE p0, DWORD p1, void * p2) { return 0; }
LPWSTR GetCommandLineW (void) { return 0; }
HINSTANCE GetModuleHandleW (LPCWSTR p0) { return 0; }
HANDLE GetStdHandle (DWORD p0) { return 0; }
void * LocalFree (void * p0) { return 0; }
void ExitProcess (UINT p0) {  }
int MultiByteToWideChar (UINT p0, DWORD p1, const char * p2, int p3, LPWSTR p4, int p5) { return 0; }
int WideCharToMultiByte (UINT p0, DWORD p1, LPCWSTR p2, int p3, char * p4, int p5, const char * p6, BOOL * p7) { return 0; }
WORD RegisterClassW(const WNDCLASSW *cls){registered_proc=cls->lpfnWndProc;return 1;}
LRESULT DefWindowProcW (HWND p0, UINT p1, WPARAM p2, LPARAM p3) { return 0; }
BOOL ShowWindow (HWND p0, int p1) { return 0; }
HCURSOR LoadCursorW (HINSTANCE p0, LPCWSTR p1) { return 0; }
HICON LoadIconW (HINSTANCE p0, LPCWSTR p1) { return 0; }
BOOL GetMessageW (MSG * p0, HWND p1, UINT p2, UINT p3) { return 0; }
BOOL IsDialogMessageW (HWND p0, MSG * p1) { return 0; }
BOOL TranslateMessage (const MSG * p0) { return 0; }
LRESULT DispatchMessageW (const MSG * p0) { return 0; }
void PostQuitMessage (int p0) {  }
LRESULT SendMessageW (HWND p0, UINT p1, WPARAM p2, LPARAM p3) { return 0; }
static bool cancel_dialog;
BOOL GetOpenFileNameW(OPENFILENAMEW *d){
    assert(d->hwndOwner==window && d->nMaxFile==PATH_CAP && (d->Flags&OFN_FILEMUSTEXIST));
    assert(eq(d->lpstrDefExt,L"html") && !*d->lpstrFile);
    if (cancel_dialog) return FALSE;
    copy(d->lpstrFile,L"FAKE/示例.html");
    return TRUE;
}
BOOL GetSaveFileNameW(OPENFILENAMEW *d){
    assert(d->hwndOwner==window && d->nMaxFile==PATH_CAP && (d->Flags&OFN_PATHMUSTEXIST));
    assert(eq(d->lpstrDefExt,L"xls") && eq(d->lpstrFile,outBox));
    if (cancel_dialog) return FALSE;
    copy(d->lpstrFile,L"FAKE/另存为.xls");
    return TRUE;
}

#include "winmock_ui.h"

static int argtest(int n,wchar_t *a,wchar_t *b,wchar_t *c){
 wchar_t *argv[]={L"FAKE.exe",a,b,c};args=argv;nargs=n;
 memset(&job,0,sizeof(job));int rc=program();
 return rc;
}
int main(void){
    test_window();
    window_proc(window,WM_DROPFILES,0,0);
    assert(enabled && eq(outBox,L"FAKE.目录/样例 文件.xls"));
    nDrop=2;
    window_proc(window,WM_DROPFILES,0,0);
    assert(dropped==2 && eq(outBox,L"FAKE.目录/样例 文件.xls"));
    assert(eq(line,L"未更改选择，仍选中原文件。请一次拖入一个路径有效的 HTML 文件。"));
    assert(state==FAILED && status_color()==colors->error);
    SetWindowTextW(output_box,L"");
    assert(!enabled && key(output_box,VK_RETURN) && !started);
    SetWindowTextW(output_box,L"FAKE.xlsx");
    assert(enabled && key(output_box,VK_RETURN) && !started && state==FAILED);
    window_proc(window,WM_CTLCOLORSTATIC,12,(LPARAM)status);
    assert(text_color==colors->error);
    SetWindowTextW(output_box,L"FAKE.xls");
    window_proc(window,WM_CTLCOLORSTATIC,12,(LPARAM)status);
    assert(enabled && state==IDLE && text_color==colors->muted && !published);
    assert(eq(line,L"请确认输入文件和 .xls 输出路径。"));
    copy(outBox,L"--force"); start(window); assert(!started);
    copy(outBox,L"FAKE.xls");
    exists=1; askYes=7; start(window); assert(!working && !started);
    askYes=6; failThread=1; start(window); assert(!working && !started && !timers);
    failThread=0; fail_timer=1; start(window); assert(!working && !started);
    fail_timer=0;
    assert(key(save_button,VK_RETURN) && working && !enabled && started==1);
    assert(key(input_box,VK_ESCAPE) && key(window,VK_RETURN));
    assert(eq(caption(start_button),L"正在转换…") && !IsWindowEnabled(output_box));
    assert(!IsWindowEnabled(pick_button) && !IsWindowEnabled(save_button));
    assert(state==PROGRESS && status_color()==colors->accent);
    window_proc(window,STAGE_MESSAGE,active_id,0);
    assert(eq(line,L"正在解析表格、处理图片和排版…"));
    window_proc(window,STAGE_MESSAGE,active_id,1);
    window_proc(window,STAGE_MESSAGE,active_id+1,0);
    window_proc(window,WM_COMMAND,OUTPUT_ID | (EN_CHANGE<<16),(LPARAM)output_box);
    assert(!enabled && state==PROGRESS);
    assert(eq(line,L"正在保存工作簿…"));
    assert(!enter_files(1) && !dragging);
    target.methods->leave(&target);
    window_proc(window,WM_COMMAND,START,0);
    window_proc(window,WM_DROPFILES,0,0);
    window_proc(window,WM_CLOSE,0,0);
    assert(started==1 && dropped==3 && working);
    assert(worker(window)==0 && posted==1 && published==1 && moved==9);
    WPARAM old=active_id;
    window_proc(window,DONE_MESSAGE,old,0);
    assert(working && !closed);
    finished=1;
    window_proc(window,WM_TIMER,old,0);
    assert(!working && closed==1 && enabled && !timers);
    assert(eq(line,L"转换成功  ·  1 张表，1 行，0 份媒体\r\n已嵌入 0 张，未嵌入 1 张（损坏 0，不支持 1，外部 0，超限 0）"));
    assert(state==SUCCESS && status_color()==colors->success);
    assert(eq(caption(start_button),L"开始转换") && IsWindowEnabled(output_box));
    window_proc(window,WM_PAINT,0,0);
    assert(check_mark);
    cancel_dialog=true;
    window_proc(window,WM_COMMAND,SAVE,(LPARAM)save_button);
    assert(state==SUCCESS && eq(dest,outBox));
    cancel_dialog=false;
    window_proc(window,WM_COMMAND,SAVE,(LPARAM)save_button);
    assert(state==IDLE && enabled && eq(outBox,L"FAKE/另存为.xls") && !eq(dest,outBox) && published==1);
    assert(eq(line,L"请确认输入文件和 .xls 输出路径。"));
    check_mark=false;
    window_proc(window,WM_PAINT,0,0);
    assert(!check_mark);
    identical=1; assert(convert(&job)==1 && published==1); identical=0;
    shortW=1; assert(convert(&job)==1 && deleted==1 && published==1); shortW=0;
    postOk=0; start(window);
    assert(worker(window)==0 && posted==1 && working);
    finished=1;
    window_proc(window,DONE_MESSAGE,old,0);
    assert(working && closed==1 && timers==1);
    window_proc(window,WM_TIMER,active_id,0);
    window_proc(window,DONE_MESSAGE,active_id,0);
    assert(!working && closed==2 && enabled && !timers);
    assert(state==SUCCESS && published==2);
    SetWindowTextW(output_box,L"");
    assert(!enabled && state==IDLE && eq(line,L"请确认输入文件和 .xls 输出路径。") && published==2);
    SetWindowTextW(output_box,L"FAKE.xls");
    assert(enabled && state==IDLE);
    puts("PASS 输出另存、清空、纠正后缀清除旧反馈，取消选择和忙时保留状态");
    postOk=1; start(window);
    assert(worker(window)==0 && posted==2 && working);
    finished=1;
    window_proc(window,DONE_MESSAGE,active_id,0);
    assert(closed==3 && !working && enabled && !timers);
    identical=1;
    start(window);
    assert(worker(window)==1);
    finished=1;
    window_proc(window,DONE_MESSAGE,active_id,0);
    assert(!working && enabled && state==FAILED && closed==4 && !timers);
    SetWindowTextW(output_box,L"example.xls");
    assert(state==IDLE && enabled && published==3);
    identical=0;
    wchar_t *a=L"中文 FAKE.html",*b=L"example.xls",*f=L"--force";
    assert(argtest(2,a,NULL,NULL)==2);
    assert(argtest(3,a,b,NULL)==1);
    assert(argtest(4,a,b,f)==0 && moved==9);
    assert(argtest(4,a,b,L"--bad")==2);
    assert(argtest(4,f,a,b)==2);
    assert(argtest(3,L"",b,NULL)==2);
    assert(argtest(3,a,L"",NULL)==2);
    assert(argtest(5,a,b,f)==2);
    exists=0;
    assert(argtest(3,a,L"FAKE.Xls",NULL)==0 && moved==8);
    int before=published;
    assert(argtest(3,a,f,NULL)==2);
    assert(argtest(3,f,b,NULL)==2);
    assert(argtest(3,a,L"FAKE.xlsx",NULL)==2);
    assert(argtest(3,a,L"--x.xls",NULL)==2 && published==before);
    for(int i=0;i<PATH_CAP;i++) big[i]='X';
    assert(argtest(3,big,b,NULL)==2);
    big[PATH_CAP-1]=0; copy(selected,big); choose_input(window);
    assert(!length(outBox) && !enabled && state==FAILED);
    window_proc(window,WM_DESTROY,0,0);
    assert(!ole_inits && !registered && !libraries && target.refs==1);
    puts("PASS Win32 模拟，参数、拖放、覆盖、写入失败、启动失败、完成消息丢失/过早/过期和重复收尾");
}
