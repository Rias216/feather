#ifndef UNICODE
#define UNICODE
#endif
#define _UNICODE
#include <windows.h>
#include <string>

static HWND input, result, animation;
static int count;
static int frame;
static bool handoff;
static bool handoffChild;
static bool delayedEnable;
static bool sizeBoundaries;
static std::wstring closeProof;
static bool dragging;
static int wheelTotal, horizontalTotal;
static LRESULT CALLBACK CanvasProc(HWND window, UINT message, WPARAM w, LPARAM l) {
    switch(message) {
    case WM_LBUTTONDOWN: dragging=true; SetWindowTextW(result,L"Pointer pressed"); return 0;
    case WM_MOUSEMOVE:
        if(dragging && (w&MK_LBUTTON)) SetWindowTextW(result,L"Pointer dragged"); return 0;
    case WM_LBUTTONUP: dragging=false; SetWindowTextW(result,L"Pointer released"); return 0;
    case WM_MOUSEWHEEL: {
        wheelTotal += GET_WHEEL_DELTA_WPARAM(w);
        std::wstring status=L"Wheel "+std::to_wstring(wheelTotal); SetWindowTextW(result,status.c_str()); return 0;
    }
    case WM_MOUSEHWHEEL: {
        horizontalTotal += GET_WHEEL_DELTA_WPARAM(w);
        std::wstring status=L"Horizontal "+std::to_wstring(horizontalTotal); SetWindowTextW(result,status.c_str()); return 0;
    }
    }
    return DefWindowProcW(window,message,w,l);
}
static bool SpawnChild(const wchar_t* arguments) {
    wchar_t exe[MAX_PATH], desktop[256]; DWORD size;
    GetModuleFileNameW(nullptr, exe, MAX_PATH);
    GetUserObjectInformationW(GetThreadDesktop(GetCurrentThreadId()), UOI_NAME, desktop, sizeof(desktop), &size);
    std::wstring destination=L"WinSta0\\"+std::wstring(desktop);
    std::wstring command=L"\""+std::wstring(exe)+L"\" "+arguments;
    STARTUPINFOW startup{}; startup.cb=sizeof(startup); startup.lpDesktop=destination.data();
    PROCESS_INFORMATION child{};
    if (!CreateProcessW(exe,command.data(),nullptr,nullptr,FALSE,0,nullptr,nullptr,&startup,&child)) return false;
    CloseHandle(child.hThread); CloseHandle(child.hProcess); return true;
}
static LRESULT CALLBACK WindowProc(HWND window, UINT message, WPARAM w, LPARAM l) {
    switch (message) {
    case WM_GETMINMAXINFO:
        if (sizeBoundaries) {
            auto limits = reinterpret_cast<MINMAXINFO*>(l);
            limits->ptMinTrackSize = {1, 1};
            limits->ptMaxTrackSize = {8192, 8192};
            return 0;
        }
        break;
    case WM_CREATE:
        CreateWindowW(L"STATIC", L"App Lab C++ fixture", WS_CHILD|WS_VISIBLE, 24, 20, 440, 26, window, nullptr, nullptr, nullptr);
        input = CreateWindowExW(WS_EX_CLIENTEDGE, L"EDIT", L"", WS_CHILD|WS_VISIBLE|WS_TABSTOP|ES_AUTOHSCROLL, 24, 64, 430, 30, window, (HMENU)101, nullptr, nullptr);
        CreateWindowW(L"BUTTON", L"Apply", WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_PUSHBUTTON, 24, 112, 120, 34, window, (HMENU)102, nullptr, nullptr);
        CreateWindowW(L"BUTTON", L"Open dialog", WS_CHILD|WS_VISIBLE|WS_TABSTOP|BS_PUSHBUTTON, 164, 112, 150, 34, window, (HMENU)103, nullptr, nullptr);
        CreateWindowW(L"FeatherGestureCanvas", L"Gesture canvas", WS_CHILD|WS_VISIBLE, 330, 112, 120, 40, window, (HMENU)106, nullptr, nullptr);
        result = CreateWindowW(L"STATIC", L"Ready", WS_CHILD|WS_VISIBLE, 24, 168, 440, 60, window, (HMENU)104, nullptr, nullptr);
        animation = CreateWindowW(L"STATIC", L"", WS_CHILD|WS_VISIBLE, 24, 234, 440, 26, window, (HMENU)105, nullptr, nullptr);
        SetTimer(window, 1, 16, nullptr);
        return 0;
    case WM_TIMER: {
        if (w == 3) {
            KillTimer(window, 3);
            EnableWindow(GetDlgItem(window, 102), TRUE);
            return 0;
        }
        if (handoff && w == 2) {
            KillTimer(window, 2);
            handoff = false;
            // Deliberately leave a windowless gap, like an updater launching
            // its renderer. Keep the message loop alive through WM_DESTROY.
            SetWindowLongPtrW(window, GWLP_USERDATA, 1);
            DestroyWindow(window);
            if (handoffChild) {
                SpawnChild(L"--delayed-child");
                PostQuitMessage(0);
                return 0;
            }
            Sleep(450);
            HWND next = CreateWindowW(L"FeatherAppLabFixture", L"App Lab replacement", WS_OVERLAPPEDWINDOW,
                40, 40, 510, 310, nullptr, nullptr, GetModuleHandleW(nullptr), nullptr);
            SetWindowTextW(result, L"Replacement ready");
            ShowWindow(next, SW_SHOWNOACTIVATE);
            return 0;
        }
        std::wstring display = L"Animation frame " + std::to_wstring(++frame) + L"   ";
        display += std::wstring(frame%32, L' ')+L"[===]";
        SetWindowTextW(animation, display.c_str());
        return 0;
    }
    case WM_COMMAND:
        if (delayedEnable && LOWORD(w) == 101 && HIWORD(w) == EN_CHANGE) {
            delayedEnable = false;
            SetTimer(window, 3, 200, nullptr);
        }
        if (LOWORD(w) == 102 && HIWORD(w) == BN_CLICKED) {
            wchar_t text[512]; GetWindowTextW(input, text, 512);
            std::wstring status = L"Applied " + std::to_wstring(++count) + L": " + text;
            SetWindowTextW(result, status.c_str());
        }
        if (LOWORD(w) == 103 && HIWORD(w) == BN_CLICKED)
            MessageBoxW(window, L"This dialog stays inside App Lab.", L"App Lab dialog", MB_OK);
        return 0;
    case WM_DESTROY:
        if (!GetWindowLongPtrW(window, GWLP_USERDATA)) {
            if (!closeProof.empty()) {
                HANDLE proof = CreateFileW(closeProof.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_ALWAYS, FILE_ATTRIBUTE_NORMAL, nullptr);
                if (proof != INVALID_HANDLE_VALUE) CloseHandle(proof);
            }
            PostQuitMessage(0);
        }
        return 0;
    }
    return DefWindowProcW(window, message, w, l);
}

int WINAPI wWinMain(HINSTANCE instance, HINSTANCE, PWSTR args, int) {
    bool preview=std::wstring(args)==L"--preview";
    HMODULE timerLibrary=preview ? LoadLibraryW(L"winmm.dll") : nullptr;
    using TimerResolution=UINT(WINAPI*)(UINT);
    if(timerLibrary) reinterpret_cast<TimerResolution>(GetProcAddress(timerLibrary,"timeBeginPeriod"))(1);
    if (std::wstring(args).find(L"--delayed-proof=")==0) {
        Sleep(1500);
        wchar_t data[32768];DWORD length=GetEnvironmentVariableW(L"FEATHER_APP_DATA",data,32768);
        if(length>0 && length<32768) {
            auto path=std::wstring(data)+L"\\"+std::wstring(args).substr(16);
            HANDLE file=CreateFileW(path.c_str(),GENERIC_WRITE,0,nullptr,CREATE_ALWAYS,FILE_ATTRIBUTE_NORMAL,nullptr);
            if(file!=INVALID_HANDLE_VALUE){DWORD written;WriteFile(file,"late",4,&written,nullptr);CloseHandle(file);}
        }
        return 0;
    }
    if (std::wstring(args).find(L"--close-proof=") == 0) {
        wchar_t expanded[32768];auto path=std::wstring(args).substr(14);
        ExpandEnvironmentStringsW(path.c_str(),expanded,32768);closeProof=expanded;
    }
    if (std::wstring(args)==L"--no-window") return 0;
    sizeBoundaries=std::wstring(args)==L"--size-boundaries";
    if (std::wstring(args)==L"--spawn-child") {
        return SpawnChild(L"--child") ? 0 : 2;
    }
    if (std::wstring(args)==L"--delayed-child") Sleep(450);
    WNDCLASSW cls{}; cls.lpfnWndProc = WindowProc; cls.hInstance = instance;
    cls.lpszClassName = L"FeatherAppLabFixture"; cls.hbrBackground = (HBRUSH)(COLOR_WINDOW+1);
    cls.hCursor = LoadCursorW(nullptr, IDC_ARROW); RegisterClassW(&cls);
    WNDCLASSW canvas=cls;canvas.lpfnWndProc=CanvasProc;canvas.lpszClassName=L"FeatherGestureCanvas";RegisterClassW(&canvas);
    // Caption buttons enforce a minimum width even with custom tracking limits.
    // Keep boundary tests undecorated so they exercise exact client dimensions.
    DWORD style = sizeBoundaries ? WS_POPUP : WS_OVERLAPPEDWINDOW;
    HWND window = CreateWindowW(cls.lpszClassName, std::wstring(args)==L"--delayed-child" ? L"App Lab replacement" : L"App Lab C++ fixture", style,
        40, 40, preview ? 1280 : 510, preview ? 720 : 310, nullptr, nullptr, instance, nullptr);
    if (!window) return 1;
    if (std::wstring(args)==L"--delayed-enable") {
        delayedEnable=true;
        EnableWindow(GetDlgItem(window, 102), FALSE);
    }
    if (std::wstring(args)==L"--delayed-child") SetWindowTextW(result, L"Replacement ready");
    ShowWindow(window, SW_SHOWNOACTIVATE); UpdateWindow(window);
    if (std::wstring(args)==L"--handoff" || std::wstring(args)==L"--handoff-child") {
        handoff=true; handoffChild=std::wstring(args)==L"--handoff-child"; SetTimer(window, 2, 1500, nullptr);
    }
    MSG msg; while (GetMessageW(&msg, nullptr, 0, 0) > 0) { TranslateMessage(&msg); DispatchMessageW(&msg); }
    if(timerLibrary) { reinterpret_cast<TimerResolution>(GetProcAddress(timerLibrary,"timeEndPeriod"))(1); FreeLibrary(timerLibrary); }
    return 0;
}
