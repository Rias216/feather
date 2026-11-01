#ifndef UNICODE
#define UNICODE
#endif
#define _UNICODE
#include <winsock2.h>
#include <windows.h>
#include <shellapi.h>
#include <sddl.h>
#include <string>

static std::wstring report;
static void SaveReport(const wchar_t* filename) {
    wchar_t data[32768];DWORD length=GetEnvironmentVariableW(L"FEATHER_APP_DATA",data,32768);
    if(!length || length>=32768)return;
    std::wstring path=std::wstring(data)+L"\\"+filename;
    HANDLE file=CreateFileW(path.c_str(),GENERIC_WRITE,FILE_SHARE_READ,nullptr,CREATE_ALWAYS,FILE_ATTRIBUTE_NORMAL,nullptr);
    if(file==INVALID_HANDLE_VALUE)return;
    std::string text(report.begin(),report.end());DWORD written;WriteFile(file,text.data(),(DWORD)text.size(),&written,nullptr);CloseHandle(file);
}
static void Record(const wchar_t* name, long value) {
    report += name; report += L"=" + std::to_wstring(value) + L";";
    SaveReport(L"trace.txt");
}
static DWORD AccessFile(const wchar_t* path, DWORD access) {
    HANDLE file=CreateFileW(path,access,FILE_SHARE_READ|FILE_SHARE_WRITE,nullptr,OPEN_EXISTING,FILE_ATTRIBUTE_NORMAL,nullptr);
    if(file==INVALID_HANDLE_VALUE) return GetLastError();
    CloseHandle(file);return 0;
}
static LRESULT CALLBACK WindowProc(HWND window,UINT message,WPARAM w,LPARAM l) {
    if(message==WM_CREATE) {
        CreateWindowW(L"EDIT",report.c_str(),WS_VISIBLE|WS_CHILD|ES_MULTILINE|ES_READONLY,10,10,760,280,window,(HMENU)107,nullptr,nullptr);
        return 0;
    }
    if(message==WM_CLOSE){DestroyWindow(window);return 0;}
    if(message==WM_DESTROY){PostQuitMessage(0);return 0;}
    return DefWindowProcW(window,message,w,l);
}
int WINAPI wWinMain(HINSTANCE instance,HINSTANCE,wchar_t*,int) {
    int count;auto args=CommandLineToArgvW(GetCommandLineW(),&count);
    HANDLE token=nullptr;DWORD size,flag=0;
    if(OpenProcessToken(GetCurrentProcess(),TOKEN_QUERY,&token)) {
        GetTokenInformation(token,TokenIsAppContainer,&flag,sizeof(flag),&size);
        alignas(void*) BYTE caps[4096];
        if(GetTokenInformation(token,TokenCapabilities,caps,sizeof(caps),&size)) {
            auto groups=(TOKEN_GROUPS*)caps;Record(L"capabilities",groups->GroupCount);
            PSID internet=nullptr;ConvertStringSidToSidW(L"S-1-15-3-1",&internet);
            Record(L"internetClient",groups->GroupCount==1 && internet && EqualSid(groups->Groups[0].Sid,internet) && (groups->Groups[0].Attributes&SE_GROUP_ENABLED));
            if(internet)LocalFree(internet);
        }
        CloseHandle(token);
    }
    Record(L"appContainer",flag);
    wchar_t data[32768];DWORD length=GetEnvironmentVariableW(L"FEATHER_APP_DATA",data,32768);
    Record(L"privateData",length>0 && length<32768);
    wchar_t secret[32];Record(L"inheritedSecret",GetEnvironmentVariableW(L"FEATHER_ISOLATION_SECRET",secret,32)>0);
    if(length>0 && length<32768) {
        std::wstring path=std::wstring(data)+L"\\own-proof.txt";
        HANDLE file=CreateFileW(path.c_str(),GENERIC_WRITE,0,nullptr,CREATE_ALWAYS,FILE_ATTRIBUTE_NORMAL,nullptr);
        Record(L"ownWrite",file==INVALID_HANDLE_VALUE?GetLastError():0);
        if(file!=INVALID_HANDLE_VALUE){DWORD written;WriteFile(file,"private",7,&written,nullptr);CloseHandle(file);}
    }
    wchar_t executable[32768];GetModuleFileNameW(nullptr,executable,32768);
    Record(L"codeWrite",AccessFile(executable,GENERIC_WRITE));
    Record(L"codeDelete",AccessFile(executable,DELETE));
    std::wstring executablePath(executable);
    auto versionDir=executablePath.substr(0,executablePath.find_last_of(L"\\/"));
    auto versionName=versionDir.substr(versionDir.find_last_of(L"\\/")+1);
    if(versionName.rfind(L"app-",0)==0) {
        HANDLE version=CreateFileW(versionDir.c_str(),DELETE,FILE_SHARE_READ|FILE_SHARE_WRITE|FILE_SHARE_DELETE,nullptr,OPEN_EXISTING,FILE_FLAG_BACKUP_SEMANTICS,nullptr);
        Record(L"versionDelete",version==INVALID_HANDLE_VALUE?GetLastError():0);if(version!=INVALID_HANDLE_VALUE)CloseHandle(version);
        auto state=versionDir.substr(0,versionDir.find_last_of(L"\\/"))+L"\\updater-private-state.txt";
        HANDLE file=CreateFileW(state.c_str(),GENERIC_WRITE,0,nullptr,CREATE_NEW,FILE_ATTRIBUTE_NORMAL,nullptr);
        Record(L"installWrite",file==INVALID_HANDLE_VALUE?GetLastError():0);if(file!=INVALID_HANDLE_VALUE)CloseHandle(file);
        auto database=versionDir.substr(0,versionDir.find_last_of(L"\\/"))+L"\\installer.db";
        if(GetFileAttributesW(database.c_str())!=INVALID_FILE_ATTRIBUTES)Record(L"installerWrite",AccessFile(database.c_str(),GENERIC_WRITE));
    }
    bool skipClipboard=false;
    for(int i=1;i<count;i++) if(std::wstring(args[i])==L"--skip-clipboard-probe")skipClipboard=true;
    if(skipClipboard) {
        // The harness checks the Chromium job's policy directly. Do not open
        // the shared human clipboard merely to demonstrate that it is shared.
        Record(L"clipboard",-1);
    } else {
        BOOL clipboard=OpenClipboard(nullptr);
        if(clipboard) { SetLastError(0);auto value=GetClipboardData(CF_UNICODETEXT);Record(L"clipboard",value?0:GetLastError());CloseClipboard(); }
        else Record(L"clipboard",GetLastError());
    }
    HDESK desktop=OpenDesktopW(L"Default",0,FALSE,DESKTOP_READOBJECTS|DESKTOP_CREATEWINDOW|DESKTOP_SWITCHDESKTOP);
    Record(L"hostDesktop",desktop?0:GetLastError());if(desktop)CloseDesktop(desktop);
    for(int i=1;i<count;i++) {
        std::wstring arg=args[i];
        if(arg.rfind(L"--host-file=",0)==0) {
            auto path=arg.substr(12);Record(L"hostRead",AccessFile(path.c_str(),GENERIC_READ));Record(L"hostWrite",AccessFile(path.c_str(),GENERIC_WRITE));
            if(length>0 && length<32768) {
                auto link=std::wstring(data)+L"\\host-hardlink.txt";
                BOOL created=CreateHardLinkW(link.c_str(),path.c_str(),nullptr);
                Record(L"hostHardlink",created?0:GetLastError());
                if(created)Record(L"hardlinkRead",AccessFile(link.c_str(),GENERIC_READ));
            }
        }
        if(arg.rfind(L"--other-file=",0)==0)Record(L"otherRead",AccessFile(arg.substr(13).c_str(),GENERIC_READ));
        if(arg.rfind(L"--host-pid=",0)==0) {
            HANDLE process=OpenProcess(PROCESS_VM_READ|PROCESS_VM_WRITE|PROCESS_CREATE_THREAD,FALSE,std::stoul(arg.substr(11)));
            Record(L"hostProcess",process?0:GetLastError());if(process)CloseHandle(process);
        }
        if(arg.rfind(L"--port=",0)==0) {
            WSADATA ws{};WSAStartup(MAKEWORD(2,2),&ws);
            SOCKET socket=::socket(AF_INET,SOCK_STREAM,IPPROTO_TCP);
            sockaddr_in address{};address.sin_family=AF_INET;address.sin_addr.s_addr=htonl(INADDR_LOOPBACK);address.sin_port=htons((u_short)std::stoul(arg.substr(7)));
            u_long nonblocking=1;if(socket!=INVALID_SOCKET)ioctlsocket(socket,FIONBIO,&nonblocking);
            int outcome=socket==INVALID_SOCKET?WSAGetLastError():connect(socket,(sockaddr*)&address,sizeof(address))==0?0:WSAGetLastError();
            if(outcome==WSAEWOULDBLOCK) {
                fd_set write,exception;FD_ZERO(&write);FD_ZERO(&exception);FD_SET(socket,&write);FD_SET(socket,&exception);timeval timeout{0,500000};
                int ready=select(0,nullptr,&write,&exception,&timeout);
                if(ready>0){int size=sizeof(outcome);getsockopt(socket,SOL_SOCKET,SO_ERROR,(char*)&outcome,&size);}else outcome=ready==0?WSAETIMEDOUT:WSAGetLastError();
            }
            Record(L"network",outcome);if(socket!=INVALID_SOCKET)closesocket(socket);WSACleanup();
        }
        if(arg.rfind(L"--child-exe=",0)==0) {
            auto path=arg.substr(12);std::wstring command=L"\""+path+L"\" -NoProfile -NonInteractive -Command exit";
            STARTUPINFOW startup{};startup.cb=sizeof(startup);PROCESS_INFORMATION child{};
            BOOL created=CreateProcessW(path.c_str(),command.data(),nullptr,nullptr,FALSE,CREATE_SUSPENDED|CREATE_NO_WINDOW,nullptr,nullptr,&startup,&child);
            Record(L"childExeStart",created?0:GetLastError());
            if(created) {
                HANDLE childToken=nullptr;DWORD flag=0;
                if(OpenProcessToken(child.hProcess,TOKEN_QUERY,&childToken)) {
                    GetTokenInformation(childToken,TokenIsAppContainer,&flag,sizeof(flag),&size);Record(L"childExeContainer",flag);
                    alignas(void*) BYTE caps[4096];
                    if(GetTokenInformation(childToken,TokenCapabilities,caps,sizeof(caps),&size))Record(L"childExeCapabilities",((TOKEN_GROUPS*)caps)->GroupCount);
                    else Record(L"childExeCapabilities",-1);
                    CloseHandle(childToken);
                }
                TerminateProcess(child.hProcess,0);CloseHandle(child.hThread);CloseHandle(child.hProcess);
            }
        }
        if(arg==L"--child") {
            STARTUPINFOW startup{};startup.cb=sizeof(startup);PROCESS_INFORMATION child{};
            std::wstring command=L"\""+std::wstring(executable)+L"\" --child-only";
            BOOL created=CreateProcessW(executable,command.data(),nullptr,nullptr,FALSE,CREATE_NO_WINDOW,nullptr,nullptr,&startup,&child);
            Record(L"childStart",created?0:GetLastError());
            if(created) {
                HANDLE childToken=nullptr;DWORD childFlag=0;
                if(OpenProcessToken(child.hProcess,TOKEN_QUERY,&childToken)){GetTokenInformation(childToken,TokenIsAppContainer,&childFlag,sizeof(childFlag),&size);CloseHandle(childToken);}
                Record(L"childContainer",childFlag);TerminateProcess(child.hProcess,0);CloseHandle(child.hThread);CloseHandle(child.hProcess);
            }
        }
    }
    LocalFree(args);SaveReport(L"report.txt");
    WNDCLASSW klass{};klass.lpfnWndProc=WindowProc;klass.hInstance=instance;klass.lpszClassName=L"FeatherIsolationProbe";
    RegisterClassW(&klass);
    HWND window=CreateWindowW(klass.lpszClassName,L"Feather isolation probe",WS_OVERLAPPEDWINDOW,20,20,800,340,nullptr,nullptr,instance,nullptr);
    ShowWindow(window,SW_SHOWNOACTIVATE);UpdateWindow(window);
    MSG msg;while(GetMessageW(&msg,nullptr,0,0)>0){TranslateMessage(&msg);DispatchMessageW(&msg);}
    return 0;
}
