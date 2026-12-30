/* x86-64 Win32 ABI subset shared by the CRT-free Zig and Clang builds. */
#ifndef HTX_WIN_MINIMAL_H
#define HTX_WIN_MINIMAL_H
#include <stddef.h>
#include <stdint.h>

#define WINAPI __stdcall
#define CALLBACK WINAPI
typedef uint32_t DWORD, UINT;
typedef uint16_t WORD;
typedef int BOOL;
typedef void *HANDLE, *HINSTANCE, *HWND, *HMENU, *HICON, *HCURSOR, *HBRUSH;
typedef void *HGDIOBJ, *HFONT, *HDROP, *LPVOID;
typedef void *HDC, *HPEN, *HBITMAP, *HKEY;
typedef DWORD COLORREF, ULONG;
typedef int32_t HRESULT;
typedef char *LPSTR;
typedef wchar_t *LPWSTR;
typedef const wchar_t *LPCWSTR;
typedef uintptr_t WPARAM;
typedef intptr_t LPARAM, LRESULT;
typedef LRESULT (CALLBACK *WNDPROC)(HWND,UINT,WPARAM,LPARAM);
typedef DWORD (WINAPI *THREADPROC)(void *);
typedef struct { int64_t QuadPart; } LARGE_INTEGER;
typedef struct { int32_t x,y; } POINT;
typedef struct { POINT ptReserved, ptMaxSize, ptMaxPosition, ptMinTrackSize, ptMaxTrackSize; } MINMAXINFO;
typedef intptr_t (WINAPI *FARPROC)(void);
typedef struct { int32_t left,top,right,bottom; } RECT;
typedef struct { DWORD lbStyle; COLORREF lbColor; uintptr_t lbHatch; } LOGBRUSH;
typedef struct {
    HDC hdc;
    BOOL fErase;
    RECT rcPaint;
    BOOL fRestore, fIncUpdate;
    unsigned char rgbReserved[32];
} PAINTSTRUCT;
typedef struct {
    UINT CtlType, CtlID, itemID, itemAction, itemState;
    HWND hwndItem;
    HDC hDC;
    RECT rcItem;
    uintptr_t itemData;
} DRAWITEMSTRUCT;
typedef struct { DWORD cbSize, dwFlags; HWND hwndTrack; DWORD dwHoverTime; } TRACKMOUSEEVENT;
typedef struct {
    DWORD dwFileAttributes;
    DWORD times[6];
    DWORD dwVolumeSerialNumber, nFileSizeHigh, nFileSizeLow;
    DWORD nNumberOfLinks, nFileIndexHigh, nFileIndexLow;
} BY_HANDLE_FILE_INFORMATION;
typedef struct {
    UINT style;
    WNDPROC lpfnWndProc;
    int cbClsExtra, cbWndExtra;
    HINSTANCE hInstance;
    HICON hIcon;
    HCURSOR hCursor;
    HBRUSH hbrBackground;
    LPCWSTR lpszMenuName, lpszClassName;
} WNDCLASSW;
typedef struct {
    HWND hwnd;
    UINT message;
    WPARAM wParam;
    LPARAM lParam;
    DWORD time;
    int32_t x,y;
    DWORD lPrivate;
} MSG;
typedef struct {
    DWORD lStructSize;
    HWND hwndOwner;
    HINSTANCE hInstance;
    LPCWSTR lpstrFilter;
    LPWSTR lpstrCustomFilter;
    DWORD nMaxCustFilter, nFilterIndex;
    LPWSTR lpstrFile;
    DWORD nMaxFile;
    LPWSTR lpstrFileTitle;
    DWORD nMaxFileTitle;
    LPCWSTR lpstrInitialDir, lpstrTitle;
    DWORD Flags;
    WORD nFileOffset, nFileExtension;
    LPCWSTR lpstrDefExt;
    LPARAM lCustData;
    void *lpfnHook;
    LPCWSTR lpTemplateName;
    void *pvReserved;
    DWORD dwReserved, FlagsEx;
} OPENFILENAMEW;
_Static_assert(sizeof(wchar_t)==2 && sizeof(OPENFILENAMEW)==152 &&
               sizeof(WNDCLASSW)==72 && sizeof(MSG)==48 &&
               sizeof(PAINTSTRUCT)==72 && sizeof(DRAWITEMSTRUCT)==64 &&
               sizeof(LOGBRUSH)==16 && sizeof(TRACKMOUSEEVENT)==24 &&
               sizeof(BY_HANDLE_FILE_INFORMATION)==52, "Win64 ABI required");

#define KERNEL32(ret, name, args) __declspec(dllimport) ret WINAPI name args
#define USER32 KERNEL32
#define GDI32 KERNEL32
#define SHELL32 KERNEL32
#define COMDLG32 KERNEL32

KERNEL32(HANDLE, GetProcessHeap, (void));
KERNEL32(void *, HeapAlloc, (HANDLE,DWORD,size_t));
KERNEL32(void *, HeapReAlloc, (HANDLE,DWORD,void *,size_t));
KERNEL32(BOOL, HeapFree, (HANDLE,DWORD,void *));
KERNEL32(HANDLE, CreateFileW, (LPCWSTR,DWORD,DWORD,void *,DWORD,DWORD,HANDLE));
KERNEL32(BOOL, ReadFile, (HANDLE,void *,DWORD,DWORD *,void *));
KERNEL32(BOOL, WriteFile, (HANDLE,const void *,DWORD,DWORD *,void *));
KERNEL32(BOOL, GetFileSizeEx, (HANDLE,LARGE_INTEGER *));
KERNEL32(BOOL, GetFileInformationByHandle, (HANDLE,BY_HANDLE_FILE_INFORMATION *));
KERNEL32(DWORD, GetLastError, (void));
KERNEL32(DWORD, GetFileAttributesW, (LPCWSTR));
KERNEL32(BOOL, FlushFileBuffers, (HANDLE));
KERNEL32(BOOL, DeleteFileW, (LPCWSTR));
KERNEL32(BOOL, MoveFileExW, (LPCWSTR,LPCWSTR,DWORD));
KERNEL32(BOOL, CloseHandle, (HANDLE));
KERNEL32(HANDLE, CreateThread, (void *,size_t,THREADPROC,void *,DWORD,DWORD *));
KERNEL32(DWORD, GetCurrentProcessId, (void));
KERNEL32(LPWSTR, GetCommandLineW, (void));
KERNEL32(HINSTANCE, GetModuleHandleW, (LPCWSTR));
KERNEL32(HINSTANCE, LoadLibraryExW, (LPCWSTR,HANDLE,DWORD));
KERNEL32(BOOL, FreeLibrary, (HINSTANCE));
KERNEL32(HANDLE, GetStdHandle, (DWORD));
KERNEL32(void *, LocalFree, (void *));
KERNEL32(void, ExitProcess, (UINT));
KERNEL32(int, MultiByteToWideChar, (UINT,DWORD,const char *,int,LPWSTR,int));
KERNEL32(int, WideCharToMultiByte, (UINT,DWORD,LPCWSTR,int,char *,int,const char *,BOOL *));
USER32(WORD, RegisterClassW, (const WNDCLASSW *));
USER32(HWND, CreateWindowExW, (DWORD,LPCWSTR,LPCWSTR,DWORD,int,int,int,int,HWND,HMENU,HINSTANCE,void *));
USER32(LRESULT, DefWindowProcW, (HWND,UINT,WPARAM,LPARAM));
USER32(BOOL, ShowWindow, (HWND,int));
USER32(BOOL, SetWindowTextW, (HWND,LPCWSTR));
USER32(int, GetWindowTextW, (HWND,LPWSTR,int));
USER32(BOOL, EnableWindow, (HWND,BOOL));
USER32(BOOL, IsWindowEnabled, (HWND));
USER32(HWND, GetFocus, (void));
USER32(HWND, SetFocus, (HWND));
USER32(BOOL, IsChild, (HWND,HWND));
USER32(BOOL, TrackMouseEvent, (TRACKMOUSEEVENT *));
USER32(HCURSOR, LoadCursorW, (HINSTANCE,LPCWSTR));
USER32(HICON, LoadIconW, (HINSTANCE,LPCWSTR));
USER32(BOOL, AdjustWindowRect, (RECT *,DWORD,BOOL));
USER32(BOOL, GetMessageW, (MSG *,HWND,UINT,UINT));
USER32(BOOL, IsDialogMessageW, (HWND,MSG *));
USER32(BOOL, TranslateMessage, (const MSG *));
USER32(LRESULT, DispatchMessageW, (const MSG *));
USER32(void, PostQuitMessage, (int));
USER32(BOOL, PostMessageW, (HWND,UINT,WPARAM,LPARAM));
USER32(LRESULT, SendMessageW, (HWND,UINT,WPARAM,LPARAM));
USER32(int, MessageBoxW, (HWND,LPCWSTR,LPCWSTR,UINT));
KERNEL32(FARPROC, GetProcAddress, (HINSTANCE,const char *));
KERNEL32(DWORD, WaitForSingleObject, (HANDLE,DWORD));
USER32(uintptr_t, SetTimer, (HWND,uintptr_t,UINT,void *));
USER32(BOOL, KillTimer, (HWND,uintptr_t));
USER32(int, GetWindowTextLengthW, (HWND));
USER32(BOOL, MoveWindow, (HWND,int,int,int,int,BOOL));
USER32(BOOL, SetWindowPos, (HWND,HWND,int,int,int,int,UINT));
USER32(BOOL, GetClientRect, (HWND,RECT *));
USER32(BOOL, InvalidateRect, (HWND,const RECT *,BOOL));
USER32(HDC, BeginPaint, (HWND,PAINTSTRUCT *));
USER32(BOOL, EndPaint, (HWND,const PAINTSTRUCT *));
USER32(int, FillRect, (HDC,const RECT *,HBRUSH));
USER32(int, DrawTextW, (HDC,LPCWSTR,int,RECT *,UINT));
USER32(HANDLE, GetDC, (HWND));
USER32(int, ReleaseDC, (HWND,HANDLE));
GDI32(HDC, CreateCompatibleDC, (HDC));
GDI32(BOOL, DeleteDC, (HDC));
GDI32(HBITMAP, CreateCompatibleBitmap, (HDC,int,int));
GDI32(BOOL, BitBlt, (HDC,int,int,int,int,HDC,int,int,DWORD));
GDI32(HGDIOBJ, SelectObject, (HDC,HGDIOBJ));
GDI32(HGDIOBJ, GetStockObject, (int));
GDI32(COLORREF, SetDCBrushColor, (HDC,COLORREF));
GDI32(COLORREF, SetTextColor, (HDC,COLORREF));
GDI32(COLORREF, SetBkColor, (HDC,COLORREF));
GDI32(int, SetBkMode, (HDC,int));
GDI32(HPEN, CreatePen, (int,int,COLORREF));
GDI32(HPEN, ExtCreatePen, (DWORD,DWORD,const LOGBRUSH *,DWORD,const DWORD *));
GDI32(BOOL, RoundRect, (HDC,int,int,int,int,int,int));
GDI32(BOOL, Polyline, (HDC,const POINT *,int));
GDI32(int, GetDeviceCaps, (HANDLE,int));
GDI32(HFONT, CreateFontW, (int,int,int,int,int,DWORD,DWORD,DWORD,DWORD,DWORD,DWORD,DWORD,DWORD,LPCWSTR));
GDI32(BOOL, DeleteObject, (HGDIOBJ));
SHELL32(LPWSTR *, CommandLineToArgvW, (LPCWSTR,int *));
SHELL32(void, DragAcceptFiles, (HWND,BOOL));
SHELL32(UINT, DragQueryFileW, (HDROP,UINT,LPWSTR,UINT));
SHELL32(void, DragFinish, (HDROP));
COMDLG32(BOOL, GetOpenFileNameW, (OPENFILENAMEW *));
COMDLG32(BOOL, GetSaveFileNameW, (OPENFILENAMEW *));

#define TRUE 1
#define FALSE 0
#define INVALID_HANDLE_VALUE ((HANDLE)(intptr_t)-1)
#define INVALID_FILE_ATTRIBUTES 0xffffffffu
#define FILE_ATTRIBUTE_NORMAL 0x80
#define GENERIC_READ 0x80000000u
#define GENERIC_WRITE 0x40000000u
#define FILE_SHARE_READ 1
#define FILE_SHARE_WRITE 2
#define FILE_SHARE_DELETE 4
#define FILE_READ_ATTRIBUTES 0x80
#define OPEN_EXISTING 3
#define CREATE_NEW 1
#define MOVEFILE_REPLACE_EXISTING 1
#define MOVEFILE_WRITE_THROUGH 8
#define ERROR_FILE_NOT_FOUND 2
#define ERROR_FILE_EXISTS 80
#define CP_UTF8 65001
#define STD_OUTPUT_HANDLE ((DWORD)-11)
#define STD_ERROR_HANDLE ((DWORD)-12)
#define WM_CREATE 1
#define WM_DESTROY 2
#define WM_CLOSE 16
#define WM_SETFONT 0x30
#define WM_PAINT 0x0f
#define WM_ERASEBKGND 0x14
#define WM_SETTINGCHANGE 0x1a
#define WM_DRAWITEM 0x2b
#define WM_KEYDOWN 0x100
#define WM_CTLCOLOREDIT 0x133
#define WM_CTLCOLORSTATIC 0x138
#define WM_MOUSEMOVE 0x200
#define WM_MOUSELEAVE 0x2a3
#define WM_THEMECHANGED 0x31a
#define TME_LEAVE 2
#define VK_RETURN 13
#define VK_ESCAPE 27
#define WM_COMMAND 0x111
#define WM_DROPFILES 0x233
#define WM_APP 0x8000
#define EM_SETLIMITTEXT 0xc5
#define WS_CHILD 0x40000000u
#define WS_CLIPCHILDREN 0x02000000
#define WS_VISIBLE 0x10000000u
#define WS_TABSTOP 0x10000
#define WS_CAPTION 0xc00000
#define WS_SYSMENU 0x80000
#define WS_MINIMIZEBOX 0x20000
#define ES_AUTOHSCROLL 0x80
#define ES_READONLY 0x800
#define EN_SETFOCUS 0x100
#define EN_KILLFOCUS 0x200
#define EN_CHANGE 0x300
#define BS_OWNERDRAW 11
#define ODS_SELECTED 1
#define ODS_DISABLED 4
#define ODS_FOCUS 0x10
#define ODS_NOFOCUSRECT 0x200
#define SS_NOPREFIX 0x80
#define SS_CENTERIMAGE 0x200
#define DT_CENTER 1
#define DT_VCENTER 4
#define DT_WORDBREAK 0x10
#define DT_SINGLELINE 0x20
#define DT_CALCRECT 0x400
#define DT_NOPREFIX 0x800
#define TRANSPARENT 1
#define NULL_PEN 8
#define DC_BRUSH 18
#define PS_SOLID 0
#define PS_USERSTYLE 7
#define PS_ENDCAP_FLAT 0x200
#define PS_GEOMETRIC 0x10000
#define BS_SOLID 0
#define SRCCOPY 0xcc0020
#define LOAD_LIBRARY_SEARCH_SYSTEM32 0x800
#define HKEY_CURRENT_USER ((HKEY)(intptr_t)(int32_t)0x80000001u)
#define RRF_RT_REG_DWORD 0x10
#define CW_USEDEFAULT ((int)0x80000000u)
#define SW_SHOW 5
#define IDC_ARROW ((LPCWSTR)32512)
#define WM_SIZE 5
#define WM_GETMINMAXINFO 0x24
#define WM_TIMER 0x113
#define WM_DPICHANGED 0x2e0
#define SWP_NOMOVE 2
#define SWP_NOZORDER 4
#define SWP_NOACTIVATE 16
#define WAIT_OBJECT_0 0
#define WS_THICKFRAME 0x40000
#define WS_MAXIMIZEBOX 0x10000
#define IDOK 1
#define LOWORD(v) ((WORD)(v))
#define HIWORD(v) ((WORD)((v)>>16))
#define MB_ICONWARNING 0x30
#define MB_YESNO 4
#define MB_DEFBUTTON2 0x100
#define IDYES 6
#define OFN_EXPLORER 0x80000
#define OFN_NOCHANGEDIR 8
#define OFN_PATHMUSTEXIST 0x800
#define OFN_FILEMUSTEXIST 0x1000
#define OFN_HIDEREADONLY 4
#endif
