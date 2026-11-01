#ifndef UNICODE
#define UNICODE
#endif
#define _UNICODE
#include <windows.h>
#include <string>
#include <sstream>

// A normal Win32 application for agent evaluations. Input, generated files and
// UI state are real; the harness independently checks the exported report.
static HWND source, title, output, preview, status, generate;
static std::wstring data;
static int records, total, loads, generations;

static std::wstring text(HWND control) {
    int length = GetWindowTextLengthW(control);
    std::wstring value(length + 1, L'\0');
    GetWindowTextW(control, value.data(), length + 1);
    value.resize(length);
    return value;
}
static std::string utf8(const std::wstring& value) {
    int size = WideCharToMultiByte(CP_UTF8, 0, value.data(), (int)value.size(), nullptr, 0, nullptr, nullptr);
    std::string result(size, '\0');
    WideCharToMultiByte(CP_UTF8, 0, value.data(), (int)value.size(), result.data(), size, nullptr, nullptr);
    return result;
}
static bool write(const std::wstring& path, const std::string& value) {
    HANDLE file = CreateFileW(path.c_str(), GENERIC_WRITE, 0, nullptr, CREATE_NEW, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (file == INVALID_HANDLE_VALUE) return false;
    DWORD written = 0;
    bool ok = WriteFile(file, value.data(), (DWORD)value.size(), &written, nullptr) && written == value.size();
    CloseHandle(file);
    return ok;
}
static void load() {
    std::wstring path = text(source);
    if (path.find(L':') == std::wstring::npos) path = data + L"\\" + path;
    HANDLE file = CreateFileW(path.c_str(), GENERIC_READ, FILE_SHARE_READ, nullptr, OPEN_EXISTING, FILE_ATTRIBUTE_NORMAL, nullptr);
    if (file == INVALID_HANDLE_VALUE) {
        SetWindowTextW(status, L"Could not open CSV file"); return;
    }
    char buffer[8192]; DWORD size = 0;
    bool ok = ReadFile(file, buffer, sizeof(buffer), &size, nullptr);
    CloseHandle(file);
    if (!ok) { SetWindowTextW(status, L"Could not read CSV file"); return; }
    std::istringstream input(std::string(buffer, size));
    std::string line; std::getline(input, line); records = total = 0;
    while (std::getline(input, line)) {
        auto comma = line.find(',');
        if (comma == std::string::npos) continue;
        try { total += std::stoi(line.substr(comma + 1)); ++records; }
        catch (...) { SetWindowTextW(status, L"Invalid CSV amount"); return; }
    }
    ++loads;
    auto message = L"Loaded " + std::to_wstring(records) + L" records; total " + std::to_wstring(total);
    SetWindowTextW(status, message.c_str());
    // The next action becomes ready asynchronously, like a small real app.
    SetTimer(GetParent(generate), 1, 180, nullptr);
}
static void makeReport() {
    auto heading = text(title);
    if (!records || heading.empty()) { SetWindowTextW(status, L"Load data and enter a report title"); return; }
    CreateDirectoryW((data + L"\\reports").c_str(), nullptr);
    std::wstring report = heading + L"\r\nRecords: " + std::to_wstring(records) + L"\r\nTotal: " + std::to_wstring(total) + L"\r\n";
    if (!write(data + L"\\reports\\latest report.txt", utf8(report))) {
        SetWindowTextW(status, L"Report already exists or cannot be written"); return;
    }
    ++generations;
    SetWindowTextW(output, L"reports\\latest report.txt");
    SetWindowTextW(preview, report.c_str());
    auto message = L"Generated " + std::to_wstring(generations) + L" report; loaded " + std::to_wstring(loads) + L" dataset";
    SetWindowTextW(status, message.c_str());
}
static LRESULT CALLBACK WindowProc(HWND window, UINT message, WPARAM w, LPARAM l) {
    switch (message) {
    case WM_CREATE: {
        auto control = [window](const wchar_t* cls, const wchar_t* name, DWORD style, int x, int y, int width, int height, int id) {
            return CreateWindowExW(std::wstring(cls) == L"EDIT" ? WS_EX_CLIENTEDGE : 0, cls, name,
                WS_CHILD | WS_VISIBLE | style, x, y, width, height, window, (HMENU)(INT_PTR)id, nullptr, nullptr);
        };
        control(L"STATIC", L"&CSV file", 0, 20, 18, 550, 22, 711);
        source = control(L"EDIT", L"", WS_TABSTOP | ES_AUTOHSCROLL, 20, 42, 550, 28, 721);
        control(L"STATIC", L"Report &title", 0, 20, 82, 550, 22, 712);
        title = control(L"EDIT", L"", WS_TABSTOP | ES_AUTOHSCROLL, 20, 106, 550, 28, 722);
        control(L"BUTTON", L"Load data", WS_TABSTOP | BS_PUSHBUTTON, 20, 148, 150, 32, 731);
        generate = control(L"BUTTON", L"Generate report", WS_TABSTOP | BS_PUSHBUTTON | WS_DISABLED, 190, 148, 180, 32, 732);
        control(L"STATIC", L"Generated &file", 0, 20, 198, 550, 22, 713);
        output = control(L"EDIT", L"", WS_TABSTOP | ES_AUTOHSCROLL | ES_READONLY, 20, 222, 550, 28, 723);
        control(L"STATIC", L"Report pre&view", 0, 20, 262, 550, 22, 714);
        preview = control(L"EDIT", L"", WS_TABSTOP | ES_MULTILINE | ES_READONLY, 20, 286, 550, 110, 724);
        status = control(L"STATIC", L"Choose a CSV file and report title", 0, 20, 414, 550, 32, 741);
        return 0;
    }
    case WM_TIMER:
        KillTimer(window, 1); EnableWindow(generate, TRUE); return 0;
    case WM_COMMAND:
        if (HIWORD(w) == BN_CLICKED && LOWORD(w) == 731) load();
        if (HIWORD(w) == BN_CLICKED && LOWORD(w) == 732) makeReport();
        return 0;
    case WM_DESTROY: PostQuitMessage(0); return 0;
    }
    return DefWindowProcW(window, message, w, l);
}
int WINAPI wWinMain(HINSTANCE instance, HINSTANCE, PWSTR, int) {
    wchar_t buffer[32768]; DWORD length = GetEnvironmentVariableW(L"FEATHER_APP_DATA", buffer, 32768);
    if (!length || length >= 32768) return 2;
    data = buffer;
    WNDCLASSW cls{}; cls.lpfnWndProc = WindowProc; cls.hInstance = instance;
    cls.lpszClassName = L"FeatherReportWorkbench"; cls.hbrBackground = (HBRUSH)(COLOR_WINDOW+1);
    cls.hCursor = LoadCursorW(nullptr, IDC_ARROW); RegisterClassW(&cls);
    HWND window = CreateWindowW(cls.lpszClassName, L"Report Workbench", WS_OVERLAPPEDWINDOW,
        30, 30, 620, 510, nullptr, nullptr, instance, nullptr);
    if (!window) return 1;
    ShowWindow(window, SW_SHOWNOACTIVATE);
    MSG message;
    while (GetMessageW(&message, nullptr, 0, 0) > 0) { TranslateMessage(&message); DispatchMessageW(&message); }
    return 0;
}
