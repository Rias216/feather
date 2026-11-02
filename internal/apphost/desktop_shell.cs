using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Text;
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
        taskbar.Paint+=(s,e)=>PaintBrand(e.Graphics);
        taskbar.Invalidated+=(s,e)=>sharedDirty=true;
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
        Shown+=(s,e)=>{ SetWindowPos(Handle,new IntPtr(1),0,0,0,0,0x0013);RefreshWindows(); };
        FormClosing+=(s,e)=>{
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
        }
    }

    protected override void OnResize(EventArgs e) { base.OnResize(e);sharedDirty=true;Invalidate(); }
    protected override void OnInvalidated(InvalidateEventArgs e) { sharedDirty=true;base.OnInvalidated(e); }
    void PaintBrand(Graphics g) {
        g.SmoothingMode=SmoothingMode.AntiAlias;
        DesktopPaint.Feather(g,17,15,18,DesktopPaint.Accent);
        TextRenderer.DrawText(g,"feather",wordmarkFont,new Rectangle(43,10,66,28),DesktopPaint.Muted,TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding|TextFormatFlags.PreserveGraphicsTranslateTransform|TextFormatFlags.PreserveGraphicsClipping);
    }
    protected override void WndProc(ref Message message) {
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
                    taskbar.PaintBackground(g);PaintBrand(g);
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
            if(wallpaper!=null) { wallpaper.Dispose();wallpaper=null; }
            Invalidate(true);return;
        }
        base.WndProc(ref message);
    }
    protected override void Dispose(bool disposing) {
        if(disposing && !released) {
            released=true;
            inventoryTimer.Dispose();animationTimer.Dispose();
            foreach(var button in buttons.Values) button.Dispose();buttons.Clear();
            if(wallpaper!=null) { wallpaper.Dispose();wallpaper=null; }
            if(sharedFrame!=null) { sharedFrame.Dispose();sharedFrame=null; }
            clockFont.Dispose();wordmarkFont.Dispose();CloseHandle(job);
        }
        base.Dispose(disposing);
    }

    void LayoutTasks() {
        clock.SetBounds(Math.Max(0,taskbar.Width-94),4,72,40);
        int available=Math.Max(44,taskbar.Width-236),count=Math.Max(1,buttons.Count);
        int width=Math.Min(180,Math.Max(44,(available-(count-1)*6)/count));
        int used=buttons.Count*(width+6)-6;
        int x=124+Math.Max(0,(available-used)/2);
        foreach(var button in buttons.Values) { button.SetBounds(x,7,width,34);x+=width+6; }
    }

    void RefreshActive() {
        var active=GetProp(Handle,"Feather.ActiveWindow");
        foreach(var entry in buttons) if(entry.Value.SelectWindow(entry.Key==active)) animationTimer.Start();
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
                button.Click+=(s,e)=>{ closing=false;SetProp(Handle,"Feather.ActiveWindow",h);ShowWindowAsync(h,9);SetWindowPos(h,IntPtr.Zero,0,0,0,0,0x0013);RefreshActive(); };
                buttons[h]=button;taskbar.Controls.Add(button);changed=true;
            }
            CloseHandle(process);
            if(button.Text!=text.ToString()) { button.Text=text.ToString();button.AccessibleName=button.Text; }return true;
        },IntPtr.Zero);
        foreach(var h in new List<IntPtr>(buttons.Keys)) if(!live.Contains(h)) { taskbar.Controls.Remove(buttons[h]);buttons[h].Dispose();buttons.Remove(h);changed=true; }
        string time=DateTime.Now.ToString("HH:mm");if(clock.Text!=time) { clock.Text=time;sharedDirty=true; }
        if(changed) { LayoutTasks();Invalidate(); }
        RefreshActive();
        if(allowClose && closing && visibleWindows==0) { closing=false;Close(); }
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
        if(appIcon!=null) g.DrawImage(appIcon,new Rectangle(iconX,7,18,18));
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
