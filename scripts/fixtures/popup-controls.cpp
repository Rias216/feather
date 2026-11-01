#define UNICODE
#define _UNICODE
#include <windows.h>

static HWND mainWindow, status, popup;
static LRESULT CALLBACK PopupProc(HWND window, UINT message, WPARAM w, LPARAM l) {
    if (message==WM_CREATE) {
        CreateWindowW(L"BUTTON",L"Apply popup",WS_CHILD|WS_VISIBLE|BS_PUSHBUTTON,
            5,5,140,30,window,(HMENU)201,nullptr,nullptr);
        return 0;
    }
    if (message==WM_COMMAND && LOWORD(w)==201) {
        SetWindowTextW(status,L"Popup applied once");
        DestroyWindow(window);popup=nullptr;return 0;
    }
    return DefWindowProcW(window,message,w,l);
}
static LRESULT CALLBACK MainProc(HWND window, UINT message, WPARAM w, LPARAM l) {
    switch(message) {
    case WM_CREATE:
        CreateWindowW(L"BUTTON",L"Open popup",WS_CHILD|WS_VISIBLE|BS_PUSHBUTTON,
            20,20,140,30,window,(HMENU)101,nullptr,nullptr);
        status=CreateWindowW(L"STATIC",L"Ready",WS_CHILD|WS_VISIBLE,
            20,160,300,24,window,(HMENU)104,nullptr,nullptr);
        return 0;
    case WM_COMMAND:
        if(LOWORD(w)==101 && !popup) {
            POINT p{20,70};ClientToScreen(window,&p);
            popup=CreateWindowExW(WS_EX_TOOLWINDOW,L"FeatherOwnedPopup",L"Owned popup",
                WS_POPUP|WS_VISIBLE,p.x,p.y,150,40,window,nullptr,nullptr,nullptr);
        }
        return 0;
    case WM_LBUTTONDOWN: SetWindowTextW(status,L"Wrong root input");return 0;
    case WM_DESTROY: PostQuitMessage(0);return 0;
    }
    return DefWindowProcW(window,message,w,l);
}
int WINAPI wWinMain(HINSTANCE instance,HINSTANCE,LPWSTR,int) {
    WNDCLASSW cls{};cls.hInstance=instance;cls.hbrBackground=(HBRUSH)(COLOR_WINDOW+1);
    cls.lpszClassName=L"FeatherPopupRoot";cls.lpfnWndProc=MainProc;RegisterClassW(&cls);
    cls.lpszClassName=L"FeatherOwnedPopup";cls.lpfnWndProc=PopupProc;RegisterClassW(&cls);
    mainWindow=CreateWindowW(L"FeatherPopupRoot",L"Generic popup controls",WS_OVERLAPPEDWINDOW,
        30,30,500,320,nullptr,nullptr,instance,nullptr);
    ShowWindow(mainWindow,SW_SHOWNOACTIVATE);UpdateWindow(mainWindow);
    MSG msg;while(GetMessageW(&msg,nullptr,0,0)>0){TranslateMessage(&msg);DispatchMessageW(&msg);}
    return 0;
}
