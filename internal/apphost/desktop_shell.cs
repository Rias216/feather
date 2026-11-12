using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Web.Script.Serialization;
using System.Windows.Forms;

// A quiet shell on the private desktop. Task buttons remain native accessible
// buttons; app windows retain their own chrome, controls and desktop coordinates.
sealed class DesktopShell : Form {
    internal const int TaskbarHeight=48;
    [StructLayout(LayoutKind.Sequential)] struct WindowLimits { public Point Reserved,MaxSize,MaxPosition,MinTrack,MaxTrack; }
    [StructLayout(LayoutKind.Sequential)] struct WindowRect { public int Left,Top,Right,Bottom; }
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode)] static extern IntPtr OpenJobObject(uint access,bool inherit,string name);
    [DllImport("kernel32.dll")] static extern IntPtr OpenProcess(uint access,bool inherit,uint pid);
    [DllImport("kernel32.dll")] static extern bool IsProcessInJob(IntPtr process,IntPtr job,out bool member);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode)] static extern bool QueryFullProcessImageName(IntPtr process,uint flags,StringBuilder name,ref uint count);
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window,out uint pid);
    [DllImport("user32.dll")] static extern bool EnumWindows(EnumWindow visit,IntPtr state);
    delegate bool EnumWindow(IntPtr window,IntPtr state);
    [DllImport("user32.dll")] static extern bool IsWindowVisible(IntPtr window);
    [DllImport("user32.dll")] static extern bool IsIconic(IntPtr window);
    [DllImport("user32.dll")] static extern bool IsZoomed(IntPtr window);
    [DllImport("user32.dll")] static extern bool IsWindowEnabled(IntPtr window);
    [DllImport("user32.dll")] static extern IntPtr SendMessageTimeout(IntPtr window,uint message,IntPtr w,IntPtr l,uint flags,uint timeout,out UIntPtr result);
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window,out WindowRect bounds);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern int GetWindowText(IntPtr window,StringBuilder text,int count);
    [DllImport("user32.dll")] static extern bool PostMessage(IntPtr window,uint message,IntPtr w,IntPtr l);
    [DllImport("user32.dll")] static extern bool ShowWindowAsync(IntPtr window,int command);
    [DllImport("user32.dll")] static extern bool SetWindowPos(IntPtr window,IntPtr after,int x,int y,int width,int height,uint flags);
    [DllImport("user32.dll")] static extern IntPtr GetWindow(IntPtr window,uint command);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern bool SetProp(IntPtr window,string name,IntPtr value);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern IntPtr GetProp(IntPtr window,string name);
    [DllImport("user32.dll",CharSet=CharSet.Unicode)] static extern IntPtr RemoveProp(IntPtr window,string name);
    readonly DesktopBar taskbar=new DesktopBar();
    readonly Timer inventoryTimer=new Timer(),animationTimer=new Timer();
    readonly Dictionary<IntPtr,DesktopTaskButton> buttons=new Dictionary<IntPtr,DesktopTaskButton>();
    readonly List<IntPtr> taskOrder=new List<IntPtr>(),hiddenTasks=new List<IntPtr>();
    readonly Dictionary<IntPtr,Rectangle> restoreBounds=new Dictionary<IntPtr,Rectangle>();
    readonly DesktopTaskButton start=new DesktopTaskButton(null),showDesktop=new DesktopTaskButton(null);
    readonly ToolTip tips=new ToolTip();
    readonly List<DesktopLaunchEntry> apps=new List<DesktopLaunchEntry>();
    readonly JavaScriptSerializer json=new JavaScriptSerializer { MaxJsonLength=65536 };
    DesktopLauncher launcher;
    DesktopPopup desktopMenu,windowMenu;
    IntPtr beforeShowDesktop;
    IntPtr beforeLauncher;
    bool launching;
    readonly Queue<DesktopLaunchEntry> pendingLaunches=new Queue<DesktopLaunchEntry>();
    readonly Label clock=new Label();
    readonly Font clockFont=new Font("Segoe UI",9f);
    readonly Font wordmarkFont=new Font("Segoe UI",9f,FontStyle.Regular);
    readonly IntPtr job;
    Bitmap wallpaper;
    DesktopFrameBuffer sharedFrame;
    bool sharedDirty=true;
    int visibleWindows;
    bool closing,released;

    public DesktopShell(int width,int height,string jobName) {
        job=OpenJobObject(4,false,jobName);
        if(job==IntPtr.Zero) throw new InvalidOperationException("desktop process ownership unavailable");
        Text="Desktop";Name="FeatherDesktop";FormBorderStyle=FormBorderStyle.None;
        StartPosition=FormStartPosition.Manual;Location=Point.Empty;ClientSize=new Size(width,height);
        BackColor=DesktopPaint.Background;DoubleBuffered=true;
        taskbar.Dock=DockStyle.Bottom;taskbar.Height=TaskbarHeight;
        taskbar.Invalidated+=(s,e)=>sharedDirty=true;
        start.Name="desktopStart";start.AccessibleName="Start";start.Text="feather";start.Brand=true;
        start.Click+=(s,e)=>ToggleLauncher(false);
        showDesktop.Name="showDesktop";showDesktop.AccessibleName="Show desktop";showDesktop.Text="";
        showDesktop.Click+=(s,e)=>ToggleDesktop();
        foreach(var button in new[]{start,showDesktop}) { button.Invalidated+=(s,e)=>sharedDirty=true;taskbar.Controls.Add(button); }
        tips.SetToolTip(start,"Start · Ctrl+Esc");tips.SetToolTip(showDesktop,"Show desktop · Win+D");
        desktopMenu=new DesktopPopup("DesktopMenu");
        desktopMenu.Add("Files",()=>Launch("files","",null));
        desktopMenu.Add("Text editor",()=>Launch("editor","",null));
        desktopMenu.Add("Run application…",()=>ToggleLauncher(true));
        desktopMenu.Add("Show desktop",()=>ToggleDesktop());
        desktopMenu.Add("Cascade windows",()=>CascadeWindows());
        desktopMenu.Add("Refresh",()=>{RefreshWindows();Invalidate(true);});
        MouseUp+=(s,e)=>{if(e.Button==MouseButtons.Right) ShowDesktopMenu(e.Location);};
        taskbar.MouseUp+=(s,e)=>{if(e.Button==MouseButtons.Right) ShowDesktopMenu(PointToClient(taskbar.PointToScreen(e.Location)));};
        taskbar.MouseDown+=(s,e)=>{if(launcher!=null) launcher.Hide();};
        clock.Font=clockFont;clock.ForeColor=DesktopPaint.Muted;
        clock.BackColor=Color.Transparent;clock.TextAlign=ContentAlignment.MiddleRight;clock.TabStop=false;
        taskbar.Controls.Add(clock);Controls.Add(taskbar);
        taskbar.SizeChanged+=(s,e)=>LayoutTasks();
        inventoryTimer.Interval=300;inventoryTimer.Tick+=(s,e)=>RefreshWindows();inventoryTimer.Start();
        animationTimer.Interval=16;animationTimer.Tick+=(s,e)=>{
            bool moving=false;
            foreach(var button in buttons.Values) if(button.Animating) { button.Invalidate();moving=true; }
            if(!moving) animationTimer.Stop();
        };
        Shown+=(s,e)=>{ SetProp(Handle,"Feather.Shell",new IntPtr(1));SetProp(Handle,"Feather.ActiveWindow",Handle);SetWindowPos(Handle,new IntPtr(1),0,0,0,0,0x0013);RefreshWindows(); };
        FormClosing+=(s,e)=>{
            if(launcher!=null) launcher.Hide();
            RefreshWindows(false);
            if(visibleWindows>0) {
                e.Cancel=true;
                if(!closing) { closing=true;foreach(var h in new List<IntPtr>(buttons.Keys)) PostMessage(h,0x0010,IntPtr.Zero,IntPtr.Zero); }
            }
        };
    }

    protected override void OnPaintBackground(PaintEventArgs e) {
        if(wallpaper==null || wallpaper.Size!=ClientSize) {
            if(wallpaper!=null) wallpaper.Dispose();
            wallpaper=new Bitmap(Math.Max(1,ClientSize.Width),Math.Max(1,ClientSize.Height));
            using(var g=Graphics.FromImage(wallpaper)) {
                g.SmoothingMode=SmoothingMode.AntiAlias;
                var area=new Rectangle(Point.Empty,wallpaper.Size);
                using(var wash=new SolidBrush(DesktopPaint.Background)) g.FillRectangle(wash,area);
                float w=area.Width,h=area.Height;
                using(var dot=new SolidBrush(Color.FromArgb(14,DesktopPaint.Muted)))
                    for(int y=20;y<h-TaskbarHeight;y+=24) for(int x=20;x<w;x+=24) g.FillEllipse(dot,x,y,1,1);
                DesktopPaint.Feather(g,w*.56f,h*.08f,Math.Min(w,h)*.72f,Color.FromArgb(5,DesktopPaint.Accent));
            }
        }
        e.Graphics.DrawImageUnscaled(wallpaper,0,0);
    }

    protected override void OnPaint(PaintEventArgs e) {
        base.OnPaint(e);
        if(buttons.Count==0) {
            e.Graphics.SmoothingMode=SmoothingMode.AntiAlias;
            int x=ClientSize.Width/2,y=(ClientSize.Height-TaskbarHeight)/2;
            DesktopPaint.Feather(e.Graphics,x-14,y-36,28,DesktopPaint.Accent);
            TextRenderer.DrawText(e.Graphics,"A little room to work.",wordmarkFont,new Rectangle(x-180,y+10,360,26),DesktopPaint.Muted,TextFormatFlags.HorizontalCenter|TextFormatFlags.NoPadding);
            TextRenderer.DrawText(e.Graphics,"Open Start to launch an app or browse your files.",wordmarkFont,new Rectangle(x-220,y+42,440,26),DesktopPaint.Muted,TextFormatFlags.HorizontalCenter|TextFormatFlags.NoPadding);
        }
    }

    protected override void OnResize(EventArgs e) { base.OnResize(e);sharedDirty=true;Invalidate(); }
    protected override void OnInvalidated(InvalidateEventArgs e) { sharedDirty=true;base.OnInvalidated(e); }
    protected override void WndProc(ref Message message) {
        if(message.Msg==0x004a) {
            try {
                var packet=(DesktopBridge.CopyPacket)Marshal.PtrToStructure(message.LParam,typeof(DesktopBridge.CopyPacket));
                if(packet.Tag.ToInt64()!=DesktopBridge.Tag || packet.Size<2 || packet.Size>131072 || packet.Data==IntPtr.Zero) return;
                var value=json.Deserialize<Dictionary<string,object>>(Marshal.PtrToStringUni(packet.Data,(int)packet.Size/2).TrimEnd('\0'));
                if(value.ContainsKey("kind") && message.WParam==IntPtr.Zero) {
                    string kind=Convert.ToString(value["kind"]);
                    if(kind=="catalog") {
                        apps.Clear();
                        foreach(var entry in (System.Collections.IEnumerable)value["apps"]) {
                            var item=(Dictionary<string,object>)entry;
                            var app=new DesktopLaunchEntry { Name=Convert.ToString(item["name"]),Path=Convert.ToString(item["path"]),Args=new string[0] };
                            if(item.ContainsKey("args")) { var args=new List<string>();foreach(var a in (System.Collections.IEnumerable)item["args"]) args.Add(Convert.ToString(a));app.Args=args.ToArray(); }
                            apps.Add(app);
                        }
                        if(launcher!=null) launcher.SetApps(apps);
                    } else if(kind=="result") {
                        launching=false;
                        string error=Convert.ToString(value["error"]);
                        if(launcher!=null) launcher.SetStatus(error,false);
                        if(error.Length>0) { if(launcher==null || !launcher.Visible) ToggleLauncher(false);launcher.SetStatus(error,false); }
                        if(pendingLaunches.Count>0) {var next=pendingLaunches.Dequeue();Launch(next.Name,next.Path,next.Args);}
                    }
                } else if(message.WParam!=IntPtr.Zero && Owned(message.WParam)) {
                    string action=Convert.ToString(value["action"]),path=value.ContainsKey("path")?Convert.ToString(value["path"]):"";
                    if(action=="editor" || action=="files" || action=="launch") {
                        var args=new List<string>();if(value.ContainsKey("args")) foreach(var a in (System.Collections.IEnumerable)value["args"]) args.Add(Convert.ToString(a));
                        message.Result=Launch(action,path,args.ToArray())?new IntPtr(1):IntPtr.Zero;return;
                    }
                }
                message.Result=new IntPtr(1);
            } catch(Exception ex) { Console.Error.WriteLine("Desktop message: "+ex.Message); }
            return;
        }
        if(message.Msg==0x8015) { Shortcut(message.WParam.ToInt32());message.Result=new IntPtr(1);return; }
        if(message.Msg==0x8016) {
            if(launcher!=null && launcher.Visible && message.WParam!=launcher.Handle) launcher.Hide();
            if(desktopMenu.Visible && message.WParam!=desktopMenu.Handle) desktopMenu.Hide();
            if(windowMenu!=null && windowMenu.Visible && message.WParam!=windowMenu.Handle) windowMenu.Hide();
            return;
        }
        if(message.Msg==0x8017) { if(Owned(message.WParam)) WindowAction(message.WParam,message.LParam.ToInt32());message.Result=new IntPtr(1);return; }
        if(message.Msg==0x0024 && message.LParam!=IntPtr.Zero) {
            base.WndProc(ref message);
            var limits=(WindowLimits)Marshal.PtrToStructure(message.LParam,typeof(WindowLimits));
            limits.MaxSize=limits.MaxTrack=new Point(4096,4096);
            limits.MinTrack=new Point(640,480);
            Marshal.StructureToPtr(limits,message.LParam,false);return;
        }
        // Render only our own shell pixels into a shared DIB. A caller's HDC
        // cannot be used across process boundaries, and PrintWindow adds a
        // compositor round trip. The synchronous message commits one frame.
        if(message.Msg==0x8014) {
            try {
                if(sharedFrame==null) { sharedFrame=new DesktopFrameBuffer(Handle,true);sharedDirty=true; }
                if(sharedDirty) using(var g=Graphics.FromImage(sharedFrame.Image(ClientSize.Width,ClientSize.Height))) {
                    var e=new PaintEventArgs(g,ClientRectangle);OnPaintBackground(e);OnPaint(e);
                    g.TranslateTransform(0,ClientSize.Height-TaskbarHeight);
                    taskbar.PaintBackground(g);
                    foreach(var button in new[]{start,showDesktop}) { var state=g.Save();g.TranslateTransform(button.Left,button.Top);button.PaintTask(g);g.Restore(state); }
                    foreach(var button in buttons.Values) {
                        var state=g.Save();g.TranslateTransform(button.Left,button.Top);button.PaintTask(g);g.Restore(state);
                    }
                    TextRenderer.DrawText(g,clock.Text,clockFont,clock.Bounds,DesktopPaint.Muted,TextFormatFlags.Right|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding|TextFormatFlags.PreserveGraphicsTranslateTransform|TextFormatFlags.PreserveGraphicsClipping);
                    g.Flush();
                    sharedDirty=false;
                }
                sharedFrame.Commit(ClientSize.Width,ClientSize.Height);message.Result=new IntPtr(1);
            } catch(Exception ex) {
                Console.Error.WriteLine("Desktop render: "+ex.Message);message.Result=IntPtr.Zero;
            }
            return;
        }
        if(message.Msg==0x8011) { closing=false;return; }
        if(message.Msg==0x8012) { RefreshActive();return; }
        if(message.Msg==0x8013) {
            var colors=new Color[5];
            for(int i=0;i<colors.Length;i++) {
                long value=GetProp(Handle,"Feather.Color"+i).ToInt64()-1;
                if(value<0 || value>0xffffff) return;
                colors[i]=Color.FromArgb(255,(int)(value>>16)&255,(int)(value>>8)&255,(int)value&255);
            }
            DesktopPaint.Background=colors[0];DesktopPaint.Surface=colors[1];DesktopPaint.Text=colors[2];DesktopPaint.Muted=colors[3];DesktopPaint.Accent=colors[4];
            BackColor=colors[0];taskbar.BackColor=colors[1];clock.ForeColor=colors[3];
            foreach(var button in buttons.Values) button.ApplyTheme();
            start.ApplyTheme();showDesktop.ApplyTheme();
            if(launcher!=null) launcher.ApplyTheme();
            if(wallpaper!=null) { wallpaper.Dispose();wallpaper=null; }
            Invalidate(true);return;
        }
        base.WndProc(ref message);
    }
    protected override void Dispose(bool disposing) {
        if(disposing && !released) {
            released=true;
            inventoryTimer.Dispose();animationTimer.Dispose();
            tips.Dispose();desktopMenu.Dispose();if(windowMenu!=null) windowMenu.Dispose();
            if(launcher!=null) launcher.Dispose();
            foreach(var button in buttons.Values) button.Dispose();buttons.Clear();
            if(wallpaper!=null) { wallpaper.Dispose();wallpaper=null; }
            if(sharedFrame!=null) { sharedFrame.Dispose();sharedFrame=null; }
            clockFont.Dispose();wordmarkFont.Dispose();CloseHandle(job);
        }
        base.Dispose(disposing);
    }

    void LayoutTasks() {
        start.SetBounds(9,7,108,34);showDesktop.SetBounds(Math.Max(0,taskbar.Width-23),7,16,34);
        clock.SetBounds(Math.Max(0,taskbar.Width-114),4,72,40);
        int available=Math.Max(44,taskbar.Width-236),count=Math.Max(1,buttons.Count);
        int width=Math.Min(180,Math.Max(44,(available-(count-1)*6)/count));
        int used=buttons.Count*(width+6)-6;
        int x=124+Math.Max(0,(available-used)/2);
        foreach(var button in buttons.Values) { button.SetBounds(x,7,width,34);x+=width+6; }
    }

    void RefreshActive() {
        var active=GetProp(Handle,"Feather.ActiveWindow");
        foreach(var entry in buttons) {
            bool selected=entry.Key==active;
            for(var owner=GetWindow(active,4);!selected && owner!=IntPtr.Zero;owner=GetWindow(owner,4)) selected=owner==entry.Key;
            if(entry.Value.SelectWindow(selected && !IsIconic(entry.Key))) animationTimer.Start();
        }
    }

    void RefreshWindows(bool allowClose=true) {
        var live=new HashSet<IntPtr>();bool changed=false;
        visibleWindows=0;
        uint shellPid;GetWindowThreadProcessId(Handle,out shellPid);
        EnumWindows((h,state)=>{
            if(h==Handle || !IsWindowVisible(h)) return true;
            WindowRect bounds;
            if(!GetWindowRect(h,out bounds) || bounds.Right<=bounds.Left || bounds.Bottom<=bounds.Top) return true;
            uint pid;GetWindowThreadProcessId(h,out pid);
            if(pid==shellPid) return true; // shell helper/IME windows contain no app work
            var process=OpenProcess(0x1000,false,pid);bool member=false;
            if(process!=IntPtr.Zero) IsProcessInJob(process,job,out member);
            if(!member) { if(process!=IntPtr.Zero) CloseHandle(process);return true; }
            // A minimized app may restore its own cached geometry, ignoring
            // native restore bounds set during a desktop resolution change.
            if(GetProp(h,"Feather.FitOnRestore")!=IntPtr.Zero && !IsIconic(h)) {
                int width=Math.Min(bounds.Right-bounds.Left,ClientSize.Width);
                int height=Math.Min(bounds.Bottom-bounds.Top,ClientSize.Height-TaskbarHeight);
                int x=Math.Min(Math.Max(0,bounds.Left),ClientSize.Width-width);
                int y=Math.Min(Math.Max(0,bounds.Top),ClientSize.Height-TaskbarHeight-height);
                if(SetWindowPos(h,IntPtr.Zero,x,y,width,height,0x0014)) RemoveProp(h,"Feather.FitOnRestore");
            }
            // Windows still knows the host monitor's work area. An app can
            // reapply that geometry after restoring itself asynchronously.
            if(!IsIconic(h) && IsZoomed(h) && (bounds.Left!=0 || bounds.Top!=0 || bounds.Right!=WorkArea.Width || bounds.Bottom!=WorkArea.Height))
                SetWindowPos(h,IntPtr.Zero,0,0,WorkArea.Width,WorkArea.Height,0x0014);
            // A modal may be the only visible window while its owner is
            // hidden. It still needs user input even though it has no separate
            // taskbar button; never close its job based on button count alone.
            visibleWindows++;
            if(GetWindow(h,4)!=IntPtr.Zero) { CloseHandle(process);return true; }
            var text=new StringBuilder(512);GetWindowText(h,text,text.Capacity);
            if(text.Length==0) { CloseHandle(process);return true; }
            live.Add(h);DesktopTaskButton button;
            if(!buttons.TryGetValue(h,out button)) {
                Bitmap icon=null;
                try {
                    var path=new StringBuilder(32768);uint count=(uint)path.Capacity;
                    if(QueryFullProcessImageName(process,0,path,ref count)) using(var native=Icon.ExtractAssociatedIcon(path.ToString())) if(native!=null) icon=native.ToBitmap();
                } catch(ArgumentException) {} catch(System.IO.IOException) {} catch(ExternalException) {}
                button=new DesktopTaskButton(icon);
                button.Invalidated+=(s,e)=>sharedDirty=true;
                button.Click+=(s,e)=>{
                    closing=false;
                    var active=GetProp(Handle,"Feather.ActiveWindow");
                    if(!IsIconic(h) && IsWindowEnabled(h) && active==h) WindowAction(h,2);else Activate(h);
                };
                button.MouseUp+=(s,e)=>{ if(e.Button==MouseButtons.Right) ShowWindowMenu(h,button,e.Location); };
                buttons[h]=button;taskOrder.Add(h);taskbar.Controls.Add(button);changed=true;
            }
            CloseHandle(process);
            if(button.Text!=text.ToString()) { button.Text=text.ToString();button.AccessibleName=button.Text;tips.SetToolTip(button,button.Text); }return true;
        },IntPtr.Zero);
        foreach(var h in new List<IntPtr>(buttons.Keys)) if(!live.Contains(h)) { taskbar.Controls.Remove(buttons[h]);buttons[h].Dispose();buttons.Remove(h);taskOrder.Remove(h);hiddenTasks.Remove(h);restoreBounds.Remove(h);changed=true; }
        string time=DateTime.Now.ToString("HH:mm");if(clock.Text!=time) { clock.Text=time;tips.SetToolTip(clock,DateTime.Now.ToString("dddd, d MMMM yyyy"));sharedDirty=true; }
        if(changed) { LayoutTasks();Invalidate(); }
        RefreshActive();
        if(allowClose && closing && visibleWindows==0) { closing=false;Close(); }
    }

    bool Owned(IntPtr window) {
        uint pid;GetWindowThreadProcessId(window,out pid);
        var process=OpenProcess(0x1000,false,pid);bool member=false;
        if(process!=IntPtr.Zero) { IsProcessInJob(process,job,out member);CloseHandle(process); }
        return member;
    }
    Rectangle WorkArea { get { return new Rectangle(0,0,ClientSize.Width,ClientSize.Height-TaskbarHeight); } }
    void Activate(IntPtr window) {
        if(!Owned(window)) return;
        if(launcher!=null && window!=launcher.Handle) launcher.Hide();
        if(window!=desktopMenu.Handle) desktopMenu.Hide();if(windowMenu!=null && window!=windowMenu.Handle) windowMenu.Hide();
        if(IsIconic(window)) ShowWindowAsync(window,9);
        if(!IsWindowEnabled(window)) { var popup=GetWindow(window,6);if(popup!=IntPtr.Zero) window=popup; }
        SetProp(Handle,"Feather.ActiveWindow",window);
        // Raise on this private desktop's UI thread, keeping the wallpaper
        // behind the apps even when it or an owned popup receives the click.
        SetWindowPos(Handle,new IntPtr(1),0,0,0,0,0x0013);
        if(window!=Handle) SetWindowPos(window,IntPtr.Zero,0,0,0,0,0x0013);
        RefreshActive();
    }
    void RememberBounds(IntPtr window) {
        if(restoreBounds.ContainsKey(window)) return;
        WindowRect b;if(GetWindowRect(window,out b)) restoreBounds[window]=Rectangle.FromLTRB(b.Left,b.Top,b.Right,b.Bottom);
    }
    void WindowAction(IntPtr window,int action) {
        // 1 restore, 2 minimize, 3 maximize, 4/5 snap, 6 close, 7 restore/down,
        // 8 clear the snap geometry when the user manually resizes a window,
        // 9 activate without changing restored/maximized geometry.
        if(action==9) {Activate(window);return;}
        if(action==6) { PostMessage(window,0x0010,IntPtr.Zero,IntPtr.Zero);return; }
        if(action==8) { restoreBounds.Remove(window);RemoveProp(window,"Feather.Snapped");return; }
        if(action==7) action=IsZoomed(window) || restoreBounds.ContainsKey(window)?1:2;
        if(action==2) {
            ShowWindowAsync(window,6);
            SetProp(Handle,"Feather.ActiveWindow",Handle);
            foreach(var h in taskOrder) if(h!=window && !IsIconic(h)) { Activate(h);break; }
            RefreshActive();return;
        }
        if(action>=3 && action<=5 && !IsWindowEnabled(window)) { Activate(window);return; }
        UIntPtr ignored;
        if(action==1) {
            SendMessageTimeout(window,0x0112,new IntPtr(0xf120),IntPtr.Zero,2,250,out ignored);
            Rectangle b;
            if(restoreBounds.TryGetValue(window,out b)) {
                b.Width=Math.Min(b.Width,WorkArea.Width);b.Height=Math.Min(b.Height,WorkArea.Height);
                b.X=Math.Min(Math.Max(0,b.X),WorkArea.Width-b.Width);b.Y=Math.Min(Math.Max(0,b.Y),WorkArea.Height-b.Height);
                SetWindowPos(window,IntPtr.Zero,b.X,b.Y,b.Width,b.Height,0x0014);restoreBounds.Remove(window);
            }
            RemoveProp(window,"Feather.Snapped");Activate(window);return;
        }
        if(action>=3 && action<=5) {
            RememberBounds(window);
            SendMessageTimeout(window,0x0112,new IntPtr(action==3?0xf030:0xf120),IntPtr.Zero,2,250,out ignored);
            var b=WorkArea;
            if(action!=3) { int half=b.Width/2;b.X=action==4?0:half;b.Width=action==4?half:b.Width-half;SetProp(window,"Feather.Snapped",new IntPtr(action)); }
            else RemoveProp(window,"Feather.Snapped");
            SetWindowPos(window,IntPtr.Zero,b.X,b.Y,b.Width,b.Height,0x0014);Activate(window);
        }
    }
    void ToggleDesktop() {
        if(launcher!=null) launcher.Hide();
        desktopMenu.Hide();if(windowMenu!=null) windowMenu.Hide();
        if(hiddenTasks.Count>0) { RestoreDesktop();return; }
        beforeShowDesktop=GetProp(Handle,"Feather.ActiveWindow");
        foreach(var h in taskOrder) if(!IsIconic(h) && IsWindowEnabled(h)) { hiddenTasks.Add(h);ShowWindowAsync(h,6); }
        SetProp(Handle,"Feather.ActiveWindow",Handle);RefreshActive();
    }
    void RestoreDesktop() {
        foreach(var h in hiddenTasks) if(buttons.ContainsKey(h) && IsIconic(h)) ShowWindowAsync(h,9);
        hiddenTasks.Clear();if(buttons.ContainsKey(beforeShowDesktop)) Activate(beforeShowDesktop);RefreshActive();
    }
    void CascadeWindows() {
        int i=0;foreach(var h in taskOrder) {
            if(!IsWindowEnabled(h)) continue;
            WindowAction(h,1);int offset=24*(i++%6),width=Math.Max(240,WorkArea.Width-200),height=Math.Max(160,WorkArea.Height-180);
            SetWindowPos(h,IntPtr.Zero,32+offset,24+offset,width,height,0x0014);
        }
    }
    void ShowWindowMenu(IntPtr window,Control control,Point point) {
        if(windowMenu!=null) windowMenu.Dispose();windowMenu=new DesktopPopup("DesktopWindowMenu");
        string[] labels={"Restore","Minimize","Maximize","Snap left","Snap right","Close"};
        for(int i=0;i<labels.Length;i++) { int action=i+1;windowMenu.Add(labels[i],()=>WindowAction(window,action)); }
        var origin=PointToClient(control.PointToScreen(Point.Empty));ShowPopup(windowMenu,new Point(origin.X+point.X,origin.Y-windowMenu.Height));
    }
    void ShowDesktopMenu(Point point) {
        if(launcher!=null) launcher.Hide();
        ShowPopup(desktopMenu,point);
    }
    void ShowPopup(DesktopPopup menu,Point point) {
        var size=menu.Size;
        point.X=Math.Max(0,Math.Min(point.X,WorkArea.Width-size.Width));point.Y=Math.Max(0,Math.Min(point.Y,WorkArea.Height-size.Height));
        var previous=GetProp(Handle,"Feather.ActiveWindow");
        if(menu.Tag==null) {
            menu.VisibleChanged+=(s,e)=>{if(!menu.Visible && GetProp(Handle,"Feather.ActiveWindow")==menu.Handle) SetProp(Handle,"Feather.ActiveWindow",(IntPtr)menu.Tag);};
        }
        menu.Tag=previous;menu.ShowAt(this,PointToScreen(point));
        // Showing an owned WinForms popup may raise its wallpaper owner.
        // Keep the shell behind the apps while its menu stays above them.
        SetWindowPos(Handle,new IntPtr(1),0,0,0,0,0x0013);SetWindowPos(menu.Handle,IntPtr.Zero,0,0,0,0,0x0013);SetProp(Handle,"Feather.ActiveWindow",menu.Handle);
    }
    void ToggleLauncher(bool run) {
        desktopMenu.Hide();if(windowMenu!=null) windowMenu.Hide();
        if(launcher==null || launcher.IsDisposed) {
            launcher=new DesktopLauncher((action,path,args)=>Launch(action,path,args));launcher.SetApps(apps);
            launcher.FormClosed+=(s,e)=>launcher=null;
            launcher.VisibleChanged+=(s,e)=>{
                if(launcher!=null && !launcher.Visible && GetProp(Handle,"Feather.ActiveWindow")==launcher.Handle) {
                    SetProp(Handle,"Feather.ActiveWindow",Owned(beforeLauncher)?beforeLauncher:Handle);RefreshActive();
                }
            };
        }
        if(launcher.Visible && !run) { launcher.Hide();return; }
        if(!launcher.Visible) beforeLauncher=GetProp(Handle,"Feather.ActiveWindow");
        launcher.SetStatus(launching?"Opening application…":"",launching);
        launcher.Size=new Size(Math.Min(400,ClientSize.Width-24),Math.Min(470,WorkArea.Height-16));
        launcher.Location=new Point(10,WorkArea.Height-launcher.Height-8);launcher.Show(this);
        SetWindowPos(launcher.Handle,IntPtr.Zero,0,0,0,0,0x0013);SetProp(Handle,"Feather.ActiveWindow",launcher.Handle);
        launcher.SelectSearch(run);SetWindowPos(Handle,new IntPtr(1),0,0,0,0,0x0013);SetWindowPos(launcher.Handle,IntPtr.Zero,0,0,0,0,0x0013);RefreshActive();
    }
    bool Launch(string action,string path,string[] args) {
        desktopMenu.Hide();if(windowMenu!=null) windowMenu.Hide();
        if(launching) {
            if(pendingLaunches.Count>=8) return false;
            pendingLaunches.Enqueue(new DesktopLaunchEntry {Name=action,Path=path,Args=args});return true;
        }
        launching=true;
        if(launcher!=null) { launcher.SetStatus("Opening application…",true);launcher.Hide(); }
        Console.WriteLine("@feather-shell:"+json.Serialize(new { action=action,path=path,args=args??new string[0] }));Console.Out.Flush();
        return true;
    }
    void Shortcut(int command) {
        RefreshWindows(false);
        var active=GetProp(Handle,"Feather.ActiveWindow");
        switch(command) {
        case 1:case 2:
            if(taskOrder.Count==0) return;
            int index=taskOrder.IndexOf(active);
            if(index<0) for(int i=0;i<taskOrder.Count;i++) if(GetWindow(active,4)==taskOrder[i]) index=i;
            int next=(index+(command==1?1:taskOrder.Count-1)+taskOrder.Count)%taskOrder.Count;Activate(taskOrder[next]);return;
        case 3:ToggleDesktop();return;
        case 4:Launch("files","",null);return;
        case 5:ToggleLauncher(true);return;
        case 10:if(hiddenTasks.Count==0) ToggleDesktop();return;
        case 11:RestoreDesktop();return;
        case 12:ToggleLauncher(false);return;
        case 13:
            if(launcher!=null && launcher.Visible) { launcher.Hide();SetProp(Handle,"Feather.ActiveWindow",Handle);return; }
            if(active!=Handle && Owned(active)) {
                if(!IsWindowEnabled(active)) {var popup=GetWindow(active,6);if(popup!=IntPtr.Zero) active=popup;}
                WindowAction(active,6);
            }
            return;
        }
        if(active==Handle || !Owned(active)) return;
        if(command==6) WindowAction(active,4);
        if(command==7) WindowAction(active,5);
        if(command==8) WindowAction(active,3);
        if(command==9) WindowAction(active,7);
    }
}

// A fixed upper bound caps the mapping; only touched pages become resident.
// This mapping contains the private shell's own painting, never screen pixels.
sealed class DesktopFrameBuffer : IDisposable {
    const int Capacity=16+4096*4096*4;
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)] static extern IntPtr CreateFileMapping(IntPtr file,IntPtr security,uint protection,uint high,uint low,string name);
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)] static extern IntPtr OpenFileMapping(uint access,bool inherit,string name);
    [DllImport("kernel32.dll",SetLastError=true)] static extern IntPtr MapViewOfFile(IntPtr mapping,uint access,uint high,uint low,UIntPtr bytes);
    [DllImport("kernel32.dll")] static extern bool UnmapViewOfFile(IntPtr view);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr handle);
    [DllImport("kernel32.dll",EntryPoint="RtlMoveMemory")] static extern void CopyMemory(IntPtr destination,IntPtr source,UIntPtr bytes);
    IntPtr mapping,view;
    Bitmap image;
    internal readonly IntPtr Window;
    internal DesktopFrameBuffer(IntPtr window,bool create) {
        Window=window;
        string name="Local\\Feather.AppLab.Frame."+window.ToInt64();
        try {
            mapping=create?CreateFileMapping(new IntPtr(-1),IntPtr.Zero,4,0,Capacity,name):OpenFileMapping(4,false,name);
            if(mapping==IntPtr.Zero) throw new InvalidOperationException("desktop frame mapping unavailable");
            view=MapViewOfFile(mapping,create?6u:4u,0,0,new UIntPtr(Capacity));
            if(view==IntPtr.Zero) throw new InvalidOperationException("desktop frame view unavailable");
        } catch { Dispose();throw; }
    }
    internal Bitmap Image(int width,int height) {
        if(width<=0 || height<=0 || width>4096 || height>4096) throw new InvalidOperationException("invalid desktop dimensions");
        if(image==null || image.Width!=width || image.Height!=height) {
            if(image!=null)image.Dispose();
            image=new Bitmap(width,height,width*4,PixelFormat.Format32bppRgb,IntPtr.Add(view,16));
        }
        return image;
    }
    internal void Commit(int width,int height) { Marshal.WriteInt32(view,width);Marshal.WriteInt32(view,4,height); }
    internal void CopyTo(IntPtr destination,int width,int height) {
        if(Marshal.ReadInt32(view)!=width || Marshal.ReadInt32(view,4)!=height) throw new InvalidOperationException("desktop changed size during capture");
        CopyMemory(destination,IntPtr.Add(view,16),new UIntPtr((uint)(width*height*4)));
    }
    public void Dispose() {
        if(image!=null) { image.Dispose();image=null; }
        if(view!=IntPtr.Zero) { UnmapViewOfFile(view);view=IntPtr.Zero; }
        if(mapping!=IntPtr.Zero) { CloseHandle(mapping);mapping=IntPtr.Zero; }
    }
}

sealed class DesktopBar : Panel {
    public DesktopBar() {
        BackColor=DesktopPaint.Surface;
        SetStyle(ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer|ControlStyles.ResizeRedraw,true);
    }
    internal void PaintBackground(Graphics g) {
        using(var background=new SolidBrush(BackColor)) g.FillRectangle(background,ClientRectangle);
        using(var edge=new Pen(Color.FromArgb(32,DesktopPaint.Muted))) g.DrawLine(edge,0,0,Width,0);
    }
    protected override void OnPaint(PaintEventArgs e) {
        PaintBackground(e.Graphics);
        base.OnPaint(e);
    }
}

sealed class DesktopTaskButton : Button {
    internal bool Brand;
    readonly Bitmap appIcon;
    bool selected,hovered;
    double started,from;
    public DesktopTaskButton(Bitmap icon) {
        appIcon=icon;Font=new Font("Segoe UI",9f);FlatStyle=FlatStyle.Flat;FlatAppearance.BorderSize=0;
        ApplyTheme();AccessibleRole=AccessibleRole.PushButton;
        SetStyle(ControlStyles.UserPaint|ControlStyles.AllPaintingInWmPaint|ControlStyles.OptimizedDoubleBuffer,true);
    }
    static double Now { get { return Stopwatch.GetTimestamp()*1000.0/Stopwatch.Frequency; } }
    internal void ApplyTheme() { BackColor=DesktopPaint.Surface;ForeColor=DesktopPaint.Text;Invalidate(); }
    double Blend {
        get { double t=Math.Min(1,(Now-started)/140);t=1-Math.Pow(1-t,3);return from+((selected?1:0)-from)*t; }
    }
    public bool Animating { get { return Now-started<160; } }
    public bool SelectWindow(bool value) {
        if(selected==value) return false;
        from=Blend;selected=value;started=Now;Invalidate();return true;
    }
    protected override void OnMouseEnter(EventArgs e) { hovered=true;Invalidate();base.OnMouseEnter(e); }
    protected override void OnMouseLeave(EventArgs e) { hovered=false;Invalidate();base.OnMouseLeave(e); }
    protected override void OnPaint(PaintEventArgs e) {
        PaintTask(e.Graphics);
    }
    protected override void WndProc(ref Message message) {
        // WM_PRINT must use the same painter as WM_PAINT. The native button
        // painter otherwise adds a second centered caption over the custom one.
        if((message.Msg==0x0317 || message.Msg==0x0318) && message.WParam!=IntPtr.Zero) {
            using(var g=Graphics.FromHdc(message.WParam)) PaintTask(g);
            message.Result=IntPtr.Zero;return;
        }
        base.WndProc(ref message);
    }
    internal void PaintTask(Graphics g) {
        using(var background=new SolidBrush(BackColor)) g.FillRectangle(background,ClientRectangle);
        g.SmoothingMode=SmoothingMode.AntiAlias;
        double blend=Blend;int alpha=(int)(12+blend*25+(hovered?10:0));
        using(var pill=DesktopPaint.Rounded(new RectangleF(.5f,.5f,Width-1,Height-1),5)) {
            using(var fill=new SolidBrush(Color.FromArgb(alpha,DesktopPaint.Muted))) g.FillPath(fill,pill);
            using(var border=new Pen(Color.FromArgb((int)(8+blend*11),DesktopPaint.Muted))) g.DrawPath(border,pill);
        }
        int iconX=Width<100?(Width-20)/2:12;
        if(Brand) DesktopPaint.Feather(g,13,8,20,DesktopPaint.Accent);
        else if(appIcon!=null) g.DrawImage(appIcon,new Rectangle(iconX,7,18,18));
        else using(var pen=new Pen(DesktopPaint.Muted,1.3f)) { g.DrawRectangle(pen,iconX+2,9,16,14);g.DrawLine(pen,iconX+2,13,iconX+18,13); }
        if(Width>=100) {
            // GDI TextRenderer can lose the nested taskbar/button translation
            // when painting the shared desktop frame. GDI+ uses the same
            // transform as the icon, so the live frame keeps its app captions.
            using(var ink=new SolidBrush(ForeColor)) using(var format=new StringFormat()) {
                format.LineAlignment=StringAlignment.Center;
                format.Trimming=StringTrimming.EllipsisCharacter;
                format.FormatFlags=StringFormatFlags.NoWrap;
                g.DrawString(Text,Font,ink,new RectangleF(40,0,Width-51,32),format);
            }
        }
        using(var line=DesktopPaint.Rounded(new RectangleF(Width/2f-9,Height-3,18,2),1)) using(var ink=new SolidBrush(Color.FromArgb((int)(45+blend*185),DesktopPaint.Accent))) g.FillPath(ink,line);
        if(Focused && ShowFocusCues) using(var pen=new Pen(DesktopPaint.Accent)) using(var ring=DesktopPaint.Rounded(new RectangleF(2,2,Width-5,Height-5),4)) g.DrawPath(pen,ring);
    }
    protected override void Dispose(bool disposing) {
        if(disposing) { if(appIcon!=null) appIcon.Dispose();Font.Dispose(); }
        base.Dispose(disposing);
    }
}

static class DesktopPaint {
    internal static Color Background=Color.FromArgb(22,23,24),Surface=Color.FromArgb(27,28,30),Text=Color.FromArgb(229,231,232),Muted=Color.FromArgb(133,137,143),Accent=Color.FromArgb(180,212,196);
    internal static GraphicsPath Rounded(RectangleF bounds,float radius) {
        var p=new GraphicsPath();float d=radius*2;
        p.AddArc(bounds.X,bounds.Y,d,d,180,90);p.AddArc(bounds.Right-d,bounds.Y,d,d,270,90);
        p.AddArc(bounds.Right-d,bounds.Bottom-d,d,d,0,90);p.AddArc(bounds.X,bounds.Bottom-d,d,d,90,90);p.CloseFigure();return p;
    }
    internal static void Feather(Graphics g,float x,float y,float size,Color color) {
        using(var path=new GraphicsPath()) {
            path.AddBezier(x+size*.14f,y+size*.85f,x+size*.15f,y+size*.22f,x+size*.53f,y-size*.08f,x+size*.92f,y+size*.04f);
            path.AddBezier(x+size*.92f,y+size*.04f,x+size*.96f,y+size*.5f,x+size*.57f,y+size*.82f,x+size*.14f,y+size*.85f);
            using(var fill=new SolidBrush(color)) g.FillPath(fill,path);
        }
        using(var stem=new Pen(Background,Math.Max(1,size*.065f))) { stem.StartCap=stem.EndCap=LineCap.Round;g.DrawLine(stem,x+size*.23f,y+size*.73f,x+size*.71f,y+size*.24f); }
    }
}
