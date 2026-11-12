// Resident UI Automation worker. No PowerShell, screen recognition or global input.
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.IO.Compression;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
using System.Windows.Automation;

[assembly: System.Reflection.AssemblyTitle("Feather native automation worker")]
[assembly: System.Reflection.AssemblyProduct("feather")]
[assembly: System.Reflection.AssemblyCompany("Rias216")]

public static partial class FeatherNativeHost {
	// Match the GUI process's Windows shell identity before creating UIA objects.
	[DllImport("shell32.dll", CharSet=CharSet.Unicode)] static extern int SetCurrentProcessExplicitAppUserModelID(string id);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, SetLastError=true)] static extern IntPtr OpenDesktop(string name, uint flags, bool inherit, uint access);
    [DllImport("user32.dll", SetLastError=true)] static extern bool SetThreadDesktop(IntPtr desktop);
    static readonly JavaScriptSerializer Json = new JavaScriptSerializer { MaxJsonLength = 100663296 };
    static readonly Dictionary<string, AutomationElement> Targets = new Dictionary<string, AutomationElement>();
    static readonly string Session = Guid.NewGuid().ToString("N").Substring(0, 12);
    static long Sequence;
    static IntPtr RootHandle;
    static bool PrivateDesktop;
    static List<IntPtr> ScopeWindows=new List<IntPtr>();
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr window, StringBuilder name, int count);
    delegate bool ChildVisitor(IntPtr window,IntPtr parameter);
    [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr window,ChildVisitor visitor,IntPtr parameter);
    [DllImport("user32.dll",EntryPoint="GetWindowLongW")] static extern int GetWindowStyle(IntPtr window,int index);
    [DllImport("user32.dll", SetLastError=true)] static extern bool PostMessage(IntPtr window, uint message, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] static extern IntPtr GetWindow(IntPtr hwnd, uint command);
    [DllImport("user32.dll")] static extern bool IsWindowEnabled(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool IsChild(IntPtr parent, IntPtr child);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, SetLastError=true)] static extern IntPtr SendMessageTimeout(IntPtr window, uint message, UIntPtr w, string text, uint flags, uint timeout, out UIntPtr result);
    [DllImport("user32.dll", EntryPoint="SendMessageTimeoutW", SetLastError=true)] static extern IntPtr SendPointerTimeout(IntPtr window, uint message, IntPtr w, IntPtr l, uint flags, uint timeout, out UIntPtr result);
    [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, IntPtr process);
    [DllImport("user32.dll", SetLastError=true)] static extern bool AttachThreadInput(uint from, uint to, bool attach);
    [DllImport("user32.dll")] static extern IntPtr ChildWindowFromPointEx(IntPtr parent, Point pt, uint flags);
    [DllImport("user32.dll")] static extern int MapWindowPoints(IntPtr from, IntPtr to, ref Point point, uint count);
    [DllImport("user32.dll")] static extern IntPtr GetFocus();
    [DllImport("user32.dll", SetLastError=true)] static extern IntPtr SetFocus(IntPtr window);
    [DllImport("user32.dll")] static extern bool GetKeyboardState(byte[] state);
    [DllImport("user32.dll")] static extern bool SetKeyboardState(byte[] state);
    [DllImport("user32.dll")] static extern uint MapVirtualKey(uint key, uint mode);
    [DllImport("user32.dll", SetLastError=true)] static extern bool GetGUIThreadInfo(uint thread, ref GuiInfo info);
    [StructLayout(LayoutKind.Sequential)] struct GuiInfo { public uint Size,Flags; public IntPtr Active,Focus,Capture,MenuOwner,MoveSize,Caret; public Rect CaretRect; }
    [DllImport("user32.dll")] static extern bool ClientToScreen(IntPtr window, ref Point point);
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] static extern bool GetClientRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
    [DllImport("user32.dll",EntryPoint="GetClassLongPtrW")] static extern IntPtr GetClassLong64(IntPtr window,int index);
    [DllImport("user32.dll",EntryPoint="GetClassLongW")] static extern IntPtr GetClassLong32(IntPtr window,int index);
    [DllImport("user32.dll")] static extern int FillRect(IntPtr dc,ref Rect rect,IntPtr brush);
    [DllImport("dwmapi.dll")] static extern int DwmGetWindowAttribute(IntPtr window,uint attribute,out Rect bounds,int size);
    [DllImport("gdi32.dll")] static extern bool BitBlt(IntPtr target, int x, int y, int width, int height, IntPtr source, int sourceX, int sourceY, uint operation);
    [DllImport("gdi32.dll")] static extern IntPtr CreateCompatibleDC(IntPtr dc);
    [DllImport("gdi32.dll")] static extern IntPtr SelectObject(IntPtr dc, IntPtr value);
    [DllImport("gdi32.dll")] static extern bool DeleteObject(IntPtr value);
    [DllImport("gdi32.dll")] static extern bool DeleteDC(IntPtr dc);
    [DllImport("gdi32.dll")] static extern bool PatBlt(IntPtr dc, int x, int y, int width, int height, uint operation);
    [DllImport("gdi32.dll")] static extern bool GdiFlush();
    [DllImport("gdi32.dll")] static extern int SaveDC(IntPtr dc);
    [DllImport("gdi32.dll")] static extern bool RestoreDC(IntPtr dc, int state);
    [DllImport("gdi32.dll")] static extern IntPtr CreateDIBSection(IntPtr dc, ref BitmapInfo info, uint usage, out IntPtr pixels, IntPtr section, uint offset);
    [StructLayout(LayoutKind.Sequential)] struct BitmapInfo {
        public uint Size; public int Width,Height; public ushort Planes,BitCount;
        public uint Compression,SizeImage; public int XPels,YPels; public uint Used,Important;
    }
    [StructLayout(LayoutKind.Sequential)] struct Rect { public int Left,Top,Right,Bottom; }
    [StructLayout(LayoutKind.Sequential)] struct Point { public int X, Y; }
    static string S(Dictionary<string, object> r, string key) { object v; return r.TryGetValue(key, out v) && v != null ? Convert.ToString(v) : ""; }
    static long N(Dictionary<string, object> r, string key) { object v; return r.TryGetValue(key, out v) && v != null ? Convert.ToInt64(v) : 0; }
    static Dictionary<string, object> Result(params object[] pairs) {
        var r = new Dictionary<string, object>(); r["ok"] = true;
        for (int i=0; i<pairs.Length; i+=2) r[(string)pairs[i]] = pairs[i+1];
        return r;
    }
    static Dictionary<string,object> LastFrame;
    static CaptureSurface CaptureOuter, CaptureClient, CaptureScaled, CaptureLayer;
    static DesktopFrameBuffer ShellFrame;
    static readonly Dictionary<IntPtr,CaptureSurface> DesktopLayers=new Dictionary<IntPtr,CaptureSurface>();
    static long DesktopLayerPixels;
    static List<IntPtr> DesktopWindows(Dictionary<string,object> r) {
        var list=new List<IntPtr>();object raw;
        if(r.TryGetValue("desktopWindows",out raw)) {
            var rows=raw as System.Collections.IEnumerable;
            if(rows!=null) foreach(object row in rows) {
                var item=row as Dictionary<string,object>;
                if(item!=null && !S(item,"minimized").Equals("True",StringComparison.OrdinalIgnoreCase)) list.Add(new IntPtr(N(item,"handle")));
            }
        }
        return list;
    }
    static int[] CapturePixels, PreviousPixels, AtlasPixels;
    static readonly PreviewResizer Resizer=new PreviewResizer();
    static readonly PreviewDamage Damage=new PreviewDamage();
    static readonly PreviewDamage NativeDamage=new PreviewDamage();
    static int[] NativePixels,PreviousNativePixels;
    static string NativeSettings;
    static string CaptureSettings, CaptureRevision;
    static long CaptureSequence;
    static readonly ImageCodecInfo JpegCodec = FindJpegCodec();
    static readonly FastPng PngEncoder = new FastPng();
    static readonly string CaptureMethod=Environment.GetEnvironmentVariable("FEATHER_APP_CAPTURE_METHOD") ?? "auto";
    // Only the disposable capture worker's own threads receive the boost.
    // Hosted applications, UIA/input workers and the machine's policy are unchanged.
    static readonly bool PrioritizeCapture=Environment.GetEnvironmentVariable("FEATHER_APP_CAPTURE_PRIORITY")!="normal";
    static bool RenderWindow(IntPtr window,IntPtr dc) { return PrintWindow(window,dc,WindowCaptureFlags(window)); }
    static uint WindowCaptureFlags(IntPtr window) {
        // Classic WinForms can paint without a compositor wait. Embedded GPU
        // controls and unknown providers retain full-content rendering; a
        // successful classic print can otherwise return a frozen/blank client.
        var name=new StringBuilder(256);GetClassName(window,name,name.Capacity);
        bool classic=name.ToString().StartsWith("WindowsForms10.",StringComparison.Ordinal);
        if(classic && CaptureMethod=="auto") {
            if((GetWindowStyle(window,-20)&0x00200000)!=0) classic=false;
            else EnumChildWindows(window,(child,parameter)=>{
                var kind=new StringBuilder(256);GetClassName(child,kind,kind.Capacity);
                string value=kind.ToString();
                if(value.StartsWith("Chrome_",StringComparison.Ordinal) || value.StartsWith("HwndWrapper[",StringComparison.Ordinal) ||
                    value.StartsWith("WebView",StringComparison.OrdinalIgnoreCase) || value=="Internet Explorer_Server" ||
                    value=="Intermediate D3D Window" || (GetWindowStyle(child,-20)&0x00200000)!=0) classic=false;
                return classic;
            },IntPtr.Zero);
        }
        return CaptureMethod=="print" || CaptureMethod=="auto" && classic?0u:2u;
    }
    static ImageCodecInfo FindJpegCodec() {
        foreach(var codec in ImageCodecInfo.GetImageEncoders()) if(codec.MimeType=="image/jpeg") return codec;
        throw new InvalidOperationException("JPEG encoder unavailable");
    }
    // Persistent top-down DIBs expose the exact GDI pixels to comparison and
    // encoding. GDI+ GetHdc/ReleaseHdc otherwise creates/copies staging bitmaps.
    sealed class CaptureSurface : IDisposable {
        public IntPtr DC,Pixels;
        IntPtr handle,previous;
        public Bitmap Image;
        public CaptureSurface(int width,int height) {
            try {
                DC=CreateCompatibleDC(IntPtr.Zero);
                var info=new BitmapInfo { Size=(uint)Marshal.SizeOf(typeof(BitmapInfo)),Width=width,Height=-height,Planes=1,BitCount=32 };
                handle=CreateDIBSection(DC,ref info,0,out Pixels,IntPtr.Zero,0);
                if(DC==IntPtr.Zero || handle==IntPtr.Zero || Pixels==IntPtr.Zero) throw new InvalidOperationException("preview buffer unavailable");
                previous=SelectObject(DC,handle);
                if(previous==IntPtr.Zero || previous==new IntPtr(-1)) throw new InvalidOperationException("preview buffer selection failed");
                Image=new Bitmap(width,height,width*4,PixelFormat.Format32bppRgb,Pixels);
            } catch { Dispose();throw; }
        }
        public void Dispose() {
            if(Image!=null) { Image.Dispose();Image=null; }
            if(DC!=IntPtr.Zero && previous!=IntPtr.Zero && previous!=new IntPtr(-1)) SelectObject(DC,previous);
            if(handle!=IntPtr.Zero) { DeleteObject(handle);handle=IntPtr.Zero; }
            if(DC!=IntPtr.Zero) { DeleteDC(DC);DC=IntPtr.Zero; }
        }
    }
    static CaptureSurface CaptureBitmap(ref CaptureSurface surface, int width, int height) {
        if(surface==null || surface.Image.Width!=width || surface.Image.Height!=height) {
            if(surface!=null) surface.Dispose();
            surface=null;
            surface=new CaptureSurface(width,height);
        }
        return surface;
    }
    static CaptureSurface DesktopLayer(IntPtr window,int width,int height) {
        CaptureSurface layer;
        if(DesktopLayers.TryGetValue(window,out layer)) {
            if(layer.Image.Width==width && layer.Image.Height==height) return layer;
            DesktopLayerPixels-=(long)layer.Image.Width*layer.Image.Height;
            layer.Dispose();DesktopLayers.Remove(window);
        }
        // Keep common layouts warm without allowing large app inventories to
        // retain unlimited GDI memory. Extra windows share a scratch surface.
        if(DesktopLayers.Count>=12 || DesktopLayerPixels+(long)width*height>16*1024*1024)
            return CaptureBitmap(ref CaptureLayer,width,height);
        layer=new CaptureSurface(width,height);DesktopLayers[window]=layer;DesktopLayerPixels+=(long)width*height;return layer;
    }
    static void PruneDesktopLayers(List<IntPtr> windows) {
        foreach(var window in new List<IntPtr>(DesktopLayers.Keys)) if(!windows.Contains(window)) {
            var layer=DesktopLayers[window];DesktopLayerPixels-=(long)layer.Image.Width*layer.Image.Height;
            layer.Dispose();DesktopLayers.Remove(window);
        }
    }
    static Rect VisibleWindowBounds(IntPtr window,Rect outer) {
        Rect visible;
        if(DwmGetWindowAttribute(window,9,out visible,Marshal.SizeOf(typeof(Rect)))==0 &&
            visible.Left>=outer.Left && visible.Top>=outer.Top && visible.Right<=outer.Right && visible.Bottom<=outer.Bottom &&
            visible.Right>visible.Left && visible.Bottom>visible.Top) return visible;
        return outer;
    }
    // PrintWindow is synchronous. Capture runs in a separate disposable worker
    // process, so the harness can enforce a deadline without wedging native UIA.
    static Dictionary<string,object> Capture(Dictionary<string,object> r) {
        if(PrioritizeCapture && Thread.CurrentThread.Priority!=ThreadPriority.AboveNormal)Thread.CurrentThread.Priority=ThreadPriority.AboveNormal;
        var clock=Stopwatch.StartNew();
        double renderMs=0,sourceMs=0,sourceAgeMs=0,providerMs=0,shadowMs=0;
        IntPtr window=new IntPtr(N(r,"hwnd")); Rect client;
        if (!GetClientRect(window,out client)) throw new InvalidOperationException("window unavailable for preview");
        int width=client.Right-client.Left,height=client.Bottom-client.Top;
        if(width<=0 || height<=0 || width>4096 || height>4096) throw new InvalidOperationException("invalid preview dimensions");
        Rect bounds;var origin=new Point();
        if(!GetWindowRect(window,out bounds) || !ClientToScreen(window,ref origin)) throw new InvalidOperationException("window bounds unavailable");
        int outerWidth=bounds.Right-bounds.Left,outerHeight=bounds.Bottom-bounds.Top;
        if(outerWidth<=0 || outerHeight<=0 || outerWidth>4096 || outerHeight>4096) throw new InvalidOperationException("invalid outer preview dimensions");
        int quality=(int)N(r,"quality");if(quality<=0 || quality>100)quality=60;
        int outWidth=(int)N(r,"maxWidth"); if(outWidth<=0 || outWidth>width)outWidth=width;
        int outHeight=Math.Max(1,height*outWidth/width);
        int cropX=origin.X-bounds.Left,cropY=origin.Y-bounds.Top;
        if(cropX<0 || cropY<0 || cropX+width>outerWidth || cropY+height>outerHeight) throw new InvalidOperationException(String.Format("app changed size during preview: client {0}x{1} at {2},{3}, outer {4}x{5}",width,height,cropX,cropY,outerWidth,outerHeight));
        bool delta=S(r,"delta").Equals("True",StringComparison.OrdinalIgnoreCase);
        bool streaming=delta && S(r,"streaming").Equals("True",StringComparison.OrdinalIgnoreCase);
        var layers=DesktopWindows(r);
        PrunePreviewSources(window,layers);
        var full=CaptureBitmap(ref CaptureOuter,outerWidth,outerHeight);
        var outputSurface=outWidth==width ? CaptureBitmap(ref CaptureClient,width,height) : CaptureBitmap(ref CaptureScaled,outWidth,outHeight);
        var resized=outputSurface.Image;
        PatBlt(full.DC,0,0,outerWidth,outerHeight,0x00000042); // BLACKNESS
        var renderClock=Stopwatch.StartNew();
        int saved=SaveDC(full.DC);
        if(saved==0) throw new InvalidOperationException("preview DC state unavailable");
        try {
            if(r.ContainsKey("desktopWindows")) {
                // The owned shell paints into a bounded shared DIB. No screen
                // capture or cross-process HDC use, and no DWM round trip.
                UIntPtr printed;
                if(SendPointerTimeout(window,0x8014,IntPtr.Zero,IntPtr.Zero,2,1000,out printed)==IntPtr.Zero || printed.ToUInt64()!=1) throw new InvalidOperationException("desktop cannot render preview");
                if(ShellFrame==null || ShellFrame.Window!=window) {
                    if(ShellFrame!=null)ShellFrame.Dispose();
                    ShellFrame=new DesktopFrameBuffer(window,false);
                }
                ShellFrame.CopyTo(full.Pixels,outerWidth,outerHeight);
            } else {
                var providerClock=Stopwatch.StartNew();
                if(!RenderPreviewSource(window,full,outerWidth,outerHeight,streaming,ref sourceMs,ref sourceAgeMs)) throw new InvalidOperationException("app cannot render preview");
                providerMs+=providerClock.Elapsed.TotalMilliseconds;
            }
        }
        finally { RestoreDC(full.DC,saved); }
        // A private desktop is not the input desktop, so a screen BitBlt would
        // capture the human's screen. Composite only the job-owned windows
        // supplied by the manager, in the desktop's activation order.
        PruneDesktopLayers(layers);
        for(int i=layers.Count-1;i>=0;i--) {
            Rect layerBounds;
            if(!GetWindowRect(layers[i],out layerBounds)) continue;
            int lw=layerBounds.Right-layerBounds.Left,lh=layerBounds.Bottom-layerBounds.Top;
            if(lw<=0 || lh<=0 || lw>4096 || lh>4096) continue;
            var layer=DesktopLayer(layers[i],lw,lh);
            PatBlt(layer.DC,0,0,lw,lh,0x00000042);
            int layerState=SaveDC(layer.DC);
            bool rendered;
            try {
                // Classic windows can omit their class background from
                // PrintWindow on a non-input desktop. Reproduce system-color
                // class brushes before asking the app for its pixels.
                var background=IntPtr.Size==8?GetClassLong64(layers[i],-10):GetClassLong32(layers[i],-10);
                if(background.ToInt64()>0 && background.ToInt64()<=32) {
                    // A system-color class brush is directly reproducible.
                    // Supply the omitted class background without asking the
                    // app to repaint all its controls twice per capture.
                    var area=new Rect { Right=lw,Bottom=lh };FillRect(layer.DC,ref area,background);
                }
                var providerClock=Stopwatch.StartNew();
                rendered=RenderPreviewSource(layers[i],layer,lw,lh,streaming,ref sourceMs,ref sourceAgeMs);
                providerMs+=providerClock.Elapsed.TotalMilliseconds;
            }
            finally { RestoreDC(layer.DC,layerState); }
            var visible=VisibleWindowBounds(layers[i],layerBounds);
            int visibleWidth=visible.Right-visible.Left;
            int visibleHeight=Math.Min(visible.Bottom-visible.Top,height-DesktopShell.TaskbarHeight-(visible.Top-origin.Y));
            if(rendered && visibleHeight>0) {
                // DWM's extended frame bounds exclude invisible resize margins.
                // Keep their pixels out of the composite instead of drawing black
                // gutters, without moving or changing any app's native geometry.
                int x=visible.Left-bounds.Left,y=visible.Top-bounds.Top;
                GdiFlush();
                var shadowClock=Stopwatch.StartNew();
                using(var g=Graphics.FromImage(full.Image)) {
                    g.SmoothingMode=System.Drawing.Drawing2D.SmoothingMode.AntiAlias;
                    g.SetClip(new Rectangle(0,0,outerWidth,height-DesktopShell.TaskbarHeight));
                    for(int spread=8;spread>=2;spread-=2) using(var path=DesktopPaint.Rounded(new RectangleF(x,y+2,visibleWidth,visibleHeight),5))
                        using(var shadow=new Pen(Color.FromArgb(9,0,0,0),spread*2)) g.DrawPath(shadow,path);
                }
                shadowMs+=shadowClock.Elapsed.TotalMilliseconds;
                BitBlt(full.DC,x,y,visibleWidth,visibleHeight,layer.DC,visible.Left-layerBounds.Left,visible.Top-layerBounds.Top,0x00CC0020);
            }
        }
        renderMs=renderClock.Elapsed.TotalMilliseconds;
        var stageClock=Stopwatch.StartNew();
        // PrintWindow can reset its DC origin. Crop explicitly; reduce using
        // area averaging without the HALFTONE compositor round trip.
        if(outWidth==width) {
            if(!BitBlt(outputSurface.DC,0,0,width,height,full.DC,cropX,cropY,0x00CC0020)) throw new InvalidOperationException("preview crop failed");
            GdiFlush();
        } else {
            GdiFlush();
            bool reduced=false;
            if(delta) {
                int count=outerWidth*outerHeight;
                if(NativePixels==null || NativePixels.Length!=count) {
                    NativePixels=new int[count];PreviousNativePixels=new int[count];NativeSettings=null;
                }
                Marshal.Copy(full.Pixels,NativePixels,0,count);
                string nativeSettings=window+":"+outerWidth+":"+outerHeight+":"+cropX+":"+cropY+":"+width+":"+height+":"+outWidth+":"+outHeight;
                bool same=NativeSettings==nativeSettings;
                NativeDamage.Compare(NativePixels,PreviousNativePixels,outerWidth,outerHeight,same);
                if(same && NativeDamage.Bounds.Width==0) reduced=true;
                else if(same && NativeDamage.Regions.Count<=128) {
                    long area=0;
                    foreach(var damage in NativeDamage.Regions)area+=(long)damage.Width*damage.Height;
                    if(area<count/3) {
                        var clientArea=new Rectangle(cropX,cropY,width,height);
                        foreach(var damage in NativeDamage.Regions) {
                            var clipped=Rectangle.Intersect(damage,clientArea);
                            if(clipped.Width<=0 || clipped.Height<=0)continue;
                            // Include every output footprint touched by damage.
                            int left=(clipped.Left-cropX)*outWidth/width,top=(clipped.Top-cropY)*outHeight/height;
                            int right=((clipped.Right-cropX)*outWidth+width-1)/width,bottom=((clipped.Bottom-cropY)*outHeight+height-1)/height;
                            Resizer.ResizeRegion(full.Pixels,outerWidth,cropX,cropY,width,height,outputSurface.Pixels,outWidth,outHeight,Rectangle.FromLTRB(left,top,right,bottom));
                        }
                        reduced=true;
                    }
                }
                NativeSettings=nativeSettings;
                var previous=PreviousNativePixels;PreviousNativePixels=NativePixels;NativePixels=previous;
            } else NativeSettings=null;
            if(!reduced) Resizer.Resize(full.Pixels,outerWidth,cropX,cropY,width,height,outputSurface.Pixels,outWidth,outHeight);
        }
            double resizeMs=stageClock.Elapsed.TotalMilliseconds;
            stageClock.Restart();
            // Compare displayed RGB pixels directly. Reusable integer buffers avoid
            // hashing/copying native-size pixels that never reach the viewer.
            int pixelCount=outWidth*outHeight;
            if(CapturePixels==null || CapturePixels.Length!=pixelCount) {
                CapturePixels=new int[pixelCount];PreviousPixels=new int[pixelCount];CaptureSettings=null;
            }
            Marshal.Copy(outputSurface.Pixels,CapturePixels,0,pixelCount);
            string settings=window+":"+width+":"+height+":"+quality+":"+outWidth+":"+delta;
            bool sameSettings=CaptureSettings==settings;
            Damage.Compare(CapturePixels,PreviousPixels,outWidth,outHeight,sameSettings);
            var region=Damage.Bounds;
            string baseRevision=CaptureRevision;
            bool changed=region.Width>0;
            if(changed) CaptureRevision=Session+"-frame-"+(++CaptureSequence);
            bool canPatch=delta && changed && sameSettings && S(r,"revision")==baseRevision;
            bool patch=canPatch && (long)region.Width*region.Height<(long)pixelCount/2 && (long)region.Width*region.Height<=262144;
            int atlasWidth=0,atlasHeight=0;
            List<Dictionary<string,object>> rectangles=null;
            bool atlas=canPatch && Damage.Pack(CapturePixels,outWidth,ref AtlasPixels,out atlasWidth,out atlasHeight,out rectangles);
            if(atlas) patch=false;
            double compareMs=stageClock.Elapsed.TotalMilliseconds;
            stageClock.Restart();
            if(changed || LastFrame==null || (S(r,"revision")!=CaptureRevision && (LastFrame.ContainsKey("patch") || LastFrame.ContainsKey("atlas")))) {
                    // Lossless UI/text and small updates; high-color full frames
                    // use JPEG to bound encoding work and transport for video/photos.
                    var colors=new HashSet<int>();
                    if(delta && !patch && !atlas) {
                        int step=Math.Max(1,pixelCount/2048);
                        for(int i=0;i<pixelCount;i+=step) {
                            colors.Add(CapturePixels[i]&0x00ffffff);
                            if(colors.Count>1024)break;
                        }
                    }
                    bool png=quality==100 || delta && (patch || atlas || colors.Count<=1024);
                    using(var output=new MemoryStream()) {
                        // Encode opaque RGB directly. GDI+'s PNG encoder and
                        // bitmap clone made even tiny UI updates expensive.
                        if(png) {
                            if(atlas) PngEncoder.Encode(AtlasPixels,atlasWidth,new Rectangle(0,0,atlasWidth,atlasHeight),output);
                            else PngEncoder.Encode(CapturePixels,outWidth,patch?region:new Rectangle(0,0,outWidth,outHeight),output);
                        }
                        if(png && quality!=100 && !patch && !atlas && output.Length>2*1024*1024) { png=false;output.SetLength(0); }
                        if(!png) {
                            int jpegQuality=quality;
                            do {
                                output.SetLength(0);
                                using(var options=new EncoderParameters(1)) { options.Param[0]=new EncoderParameter(System.Drawing.Imaging.Encoder.Quality,(long)jpegQuality); resized.Save(output,JpegCodec,options); }
                                jpegQuality-=15;
                            } while(delta && output.Length>8*1024*1024 && jpegQuality>=30);
                        }
                        LastFrame=Result("data","data:image/"+(png?"png":"jpeg")+";base64,"+Convert.ToBase64String(output.GetBuffer(),0,(int)output.Length),"width",outWidth,"height",outHeight,"nativeWidth",width,"nativeHeight",height,"revision",CaptureRevision);
                        if(patch) LastFrame["patch"]=Result("x",region.X,"y",region.Y,"width",region.Width,"height",region.Height,"baseRevision",baseRevision);
                        if(atlas) LastFrame["atlas"]=Result("rects",rectangles,"baseRevision",baseRevision);
                    }
            }
            double encodeMs=stageClock.Elapsed.TotalMilliseconds;
            CaptureSettings=settings;
            var swap=PreviousPixels;PreviousPixels=CapturePixels;CapturePixels=swap;
            var reply=new Dictionary<string,object>(LastFrame);
            if(S(r,"revision")==CaptureRevision) { reply.Remove("data");reply.Remove("patch");reply.Remove("atlas");reply["unchanged"]=true; }
            reply["captureMs"]=Math.Round(clock.Elapsed.TotalMilliseconds,2);
            reply["sourceMs"]=Math.Round(sourceMs,2);
            reply["sourceAgeMs"]=Math.Round(sourceAgeMs,2);
            reply["workMs"]=Math.Round(Math.Max(0,clock.Elapsed.TotalMilliseconds-renderMs),2);
            reply["renderMs"]=Math.Round(renderMs,2);
            reply["providerMs"]=Math.Round(providerMs,2);
            reply["shadowMs"]=Math.Round(shadowMs,2);
            reply["resizeMs"]=Math.Round(resizeMs,2);
            reply["compareMs"]=Math.Round(compareMs,2);
            reply["encodeMs"]=Math.Round(encodeMs,2);
            return reply;
    }
    static readonly AutomationProperty[] Availability = {
        AutomationElement.IsInvokePatternAvailableProperty, AutomationElement.IsTogglePatternAvailableProperty,
        AutomationElement.IsSelectionItemPatternAvailableProperty, AutomationElement.IsExpandCollapsePatternAvailableProperty,
        AutomationElement.IsValuePatternAvailableProperty, AutomationElement.IsTextPatternAvailableProperty,
        AutomationElement.IsScrollPatternAvailableProperty };
    static readonly string[] PatternNames = { "Invoke", "Toggle", "SelectionItem", "ExpandCollapse", "Value", "Text", "Scroll" };
    sealed class Unsupported : InvalidOperationException { public Unsupported(string message) : base(message) {} }
    sealed class StaleReference : InvalidOperationException { public StaleReference() : base("stale control reference; inspect again") {} }
    sealed class ActionRejected : InvalidOperationException { public ActionRejected(string message) : base(message) {} }
    static string ErrorMessage(Exception ex) {
        return String.IsNullOrWhiteSpace(ex.Message) ? ex.GetType().Name + ": the application provider did not return an error description" : ex.Message;
    }
    static bool ProviderFailure(Exception ex) {
        return ex is ElementNotAvailableException || ex is COMException || ex is InvalidOperationException || ex is NullReferenceException;
    }
    static object Cached(AutomationElement e, AutomationProperty property) {
        object value=e.GetCachedPropertyValue(property,true);
        return value==AutomationElement.NotSupported ? null : value;
    }
    static CacheRequest Cache() {
        var c = new CacheRequest(); c.TreeScope = TreeScope.Element;
        foreach (var p in new[] { AutomationElement.NameProperty, AutomationElement.AutomationIdProperty,
            AutomationElement.ControlTypeProperty, AutomationElement.ClassNameProperty, AutomationElement.NativeWindowHandleProperty,
            AutomationElement.BoundingRectangleProperty, AutomationElement.IsEnabledProperty, AutomationElement.IsOffscreenProperty }) c.Add(p);
        foreach (var p in Availability) c.Add(p);
        c.Add(ValuePattern.ValueProperty);
        c.Add(ValuePattern.IsReadOnlyProperty);
        return c;
    }
    static string Remember(AutomationElement e) {
        string id = "ref:" + Session + ":" + (++Sequence);
        Targets[id] = e; return id;
    }
    static string Read(AutomationElement e) {
        object p;
        if (e.TryGetCurrentPattern(ValuePattern.Pattern, out p)) return ((ValuePattern)p).Current.Value;
        if (e.TryGetCurrentPattern(TextPattern.Pattern, out p)) return ((TextPattern)p).DocumentRange.GetText(32767);
        return "";
    }
    static string[] Capabilities(AutomationElement e) {
        var a = new List<string>();
        for (int i=0;i<Availability.Length;i++)
            if (Object.Equals(e.GetCachedPropertyValue(Availability[i],true),true)) a.Add(PatternNames[i]);
        return a.ToArray();
    }
    static Dictionary<string, object> Inspect(Dictionary<string, object> r, AutomationElement root) {
        int max = (int)N(r,"max"); if (max<=0) max=300; max=Math.Min(max, 2000);
        int visited=0; bool truncated=false;
        var warnings = new List<string>();
        var items = new List<object>();
        var seen = new HashSet<string>();
        var pending = new Stack<Tuple<AutomationElement,string,int>>();
        var cache = Cache(); var walker = TreeWalker.ControlViewWalker;
        var origin = new Point(); ClientToScreen(RootHandle, ref origin);
        var desktopRoots=DesktopWindows(r);
        for(int i=desktopRoots.Count-1;i>=0;i--) {
            try { pending.Push(Tuple.Create(AutomationElement.FromHandle(desktopRoots[i]).GetUpdatedCache(cache), "", 0)); }
            catch(Exception ex) { if(!ProviderFailure(ex)) throw; warnings.Add("A desktop window was unavailable: "+ErrorMessage(ex)); }
        }
        pending.Push(Tuple.Create(root.GetUpdatedCache(cache), "", 0));
        // Keep a bounded set of live references, including the previous snapshot.
        if (Targets.Count>8000) Targets.Clear();
        while (pending.Count>0) {
            var n = pending.Pop(); var e=n.Item1;
            string id="";
            try {
                var runtimeId=e.GetRuntimeId();
                if(runtimeId!=null && !seen.Add(string.Join(".",runtimeId))) continue;
                if (++visited>max || n.Item3>64) { truncated=true; break; }
                var type=Cached(e,AutomationElement.ControlTypeProperty) as ControlType;
                var bounds=Cached(e,AutomationElement.BoundingRectangleProperty);
                var rect=bounds is System.Windows.Rect ? (System.Windows.Rect)bounds : System.Windows.Rect.Empty;
                id=Remember(e);
                object value=Cached(e,ValuePattern.ValueProperty);
                items.Add(Result("ref",id,"parentRef",n.Item2,"depth",n.Item3,"mark",items.Count+1,
                    "id",Cached(e,AutomationElement.AutomationIdProperty) as string ?? "",
                    "name",Cached(e,AutomationElement.NameProperty) as string ?? "",
                    "type",type==null ? "Custom" : type.ProgrammaticName.Replace("ControlType.",""),
                    "class",Cached(e,AutomationElement.ClassNameProperty) as string ?? "",
                    "handle",Convert.ToInt64(Cached(e,AutomationElement.NativeWindowHandleProperty) ?? 0),
                    "enabled",Object.Equals(Cached(e,AutomationElement.IsEnabledProperty),true),
                    "offscreen",Object.Equals(Cached(e,AutomationElement.IsOffscreenProperty),true),
                    "x",double.IsInfinity(rect.X)||double.IsNaN(rect.X)?0:(int)(rect.X-origin.X),
                    "y",double.IsInfinity(rect.Y)||double.IsNaN(rect.Y)?0:(int)(rect.Y-origin.Y),
                    "width",double.IsInfinity(rect.Width)||double.IsNaN(rect.Width)?0:(int)rect.Width,
                    "height",double.IsInfinity(rect.Height)||double.IsNaN(rect.Height)?0:(int)rect.Height,
                    "value",value as string ?? "","valueKnown",value is string,
                    "readOnly",Object.Equals(Cached(e,ValuePattern.IsReadOnlyProperty),true)||NativeEditReadOnly(e),"patterns",Capabilities(e)));
            } catch(Exception ex) {
                if(!ProviderFailure(ex)) throw;
                if(id!="") Targets.Remove(id);
                if(warnings.Count<8) warnings.Add("A control was unavailable: "+ErrorMessage(ex));
                continue;
            }
            // Bound the sibling enumeration too: a virtualized list must not turn
            // a limited inspection into an unbounded FindAll of the entire tree.
            var children = new List<AutomationElement>();
            try {
                for (var child=walker.GetFirstChild(e,cache); child!=null; child=walker.GetNextSibling(child,cache)) {
                    children.Add(child);
                    if (children.Count+pending.Count+visited>max) { truncated=true; break; }
                }
            } catch(Exception ex) {
                if(!ProviderFailure(ex)) throw;
                if(warnings.Count<8) warnings.Add("Some child controls were unavailable: "+ErrorMessage(ex));
            }
            for (int i=children.Count-1;i>=0;i--) pending.Push(Tuple.Create(children[i],id,n.Item3+1));
        }
        return Result("elements",items,"count",items.Count,"truncated",truncated,"incomplete",warnings.Count>0,"warnings",warnings);
    }
    static AutomationElement Resolve(Dictionary<string, object> r, AutomationElement root) {
        string id=S(r,"ref"); AutomationElement e;
        if (id!="") {
            if (!Targets.TryGetValue(id,out e)) throw new StaleReference();
            // Accessing Current detects providers that destroyed this element.
            try { bool enabled=e.Current.IsEnabled; if(!ElementInScope(e)) throw new StaleReference(); return e; }
            catch(ElementNotAvailableException) { Targets.Remove(id); throw new StaleReference(); }
        }
        long h=N(r,"handle");
        if (h!=0) {
            var handle=new IntPtr(h);
            bool allowed=handle==RootHandle || IsChild(RootHandle,handle);
            foreach(var window in DesktopWindows(r)) if(handle==window || IsChild(window,handle)) allowed=true;
            if(!allowed) throw new InvalidOperationException("handle is outside this app window");
            return AutomationElement.FromHandle(handle);
        }
        string selector=S(r,"elementId"); if (selector=="") selector=S(r,"name");
        if (selector=="") return root;
        Condition cond=new OrCondition(new PropertyCondition(AutomationElement.AutomationIdProperty,selector,PropertyConditionFlags.IgnoreCase),
            new PropertyCondition(AutomationElement.NameProperty,selector,PropertyConditionFlags.IgnoreCase));
        string role=S(r,"role");
        if(role!="") {
            var field=typeof(ControlType).GetField(role,System.Reflection.BindingFlags.Public|System.Reflection.BindingFlags.Static|System.Reflection.BindingFlags.IgnoreCase);
            var type=field==null ? null : field.GetValue(null) as ControlType;
            if(type==null) throw new InvalidOperationException("unknown control role: "+role);
            cond=new AndCondition(cond,new PropertyCondition(AutomationElement.ControlTypeProperty,type));
        }
        var matches=new List<AutomationElement>();
        // Inspect advertises selectors for the root window as well as children.
        foreach(AutomationElement candidate in root.FindAll(TreeScope.Subtree,cond)) AddMatch(matches,candidate);
        foreach(var window in DesktopWindows(r)) {
            var desktopRoot=AutomationElement.FromHandle(window);
            foreach(AutomationElement candidate in desktopRoot.FindAll(TreeScope.Subtree,cond)) AddMatch(matches,candidate);
        }
        if (matches.Count==0) throw new InvalidOperationException("control not found: "+selector);
        if (matches.Count>1) throw new InvalidOperationException("ambiguous control: "+selector+"; inspect and use ref");
        return matches[0];
    }
    static void AddMatch(List<AutomationElement> matches,AutomationElement candidate) {
        // Owned modal windows may also appear beneath their main UIA root.
        // Only different controls make a selector ambiguous.
        foreach(var previous in matches) if(Automation.Compare(previous,candidate)) return;
        matches.Add(candidate);
    }
    // Providers such as Electron acknowledge SetValue before their UI thread
    // publishes the new value. Write exactly once, then poll reads only.
    internal static bool WriteAndVerify(Action write, Func<string> read, string expected, int timeoutMs) {
        write();
        var clock=Stopwatch.StartNew();
        while(true) {
            if(read()==expected) return true;
            if(clock.ElapsedMilliseconds>=timeoutMs) return false;
            Thread.Sleep((int)Math.Min(25,Math.Max(1,timeoutMs-clock.ElapsedMilliseconds)));
        }
    }
    static bool HandleInScope(IntPtr handle) {
        if(handle==IntPtr.Zero) return false;
        if(handle==RootHandle || IsChild(RootHandle,handle)) return true;
        foreach(var window in ScopeWindows) if(handle==window || IsChild(window,handle)) return true;
        return false;
    }
    static IntPtr ElementWindow(AutomationElement e) {
        for(int i=0;e!=null && i<64;i++,e=TreeWalker.RawViewWalker.GetParent(e)) {
            var handle=new IntPtr((long)(uint)e.Current.NativeWindowHandle);
            if(handle==RootHandle || ScopeWindows.Contains(handle)) return handle;
        }
        return IntPtr.Zero;
    }
    static bool ElementInScope(AutomationElement e) { return ElementWindow(e)!=IntPtr.Zero; }
    static IntPtr PrivateControl(AutomationElement e, params string[] classes) {
        if(!PrivateDesktop) return IntPtr.Zero;
        var handle=new IntPtr((long)(uint)e.Current.NativeWindowHandle);
        if(!HandleInScope(handle)) return IntPtr.Zero;
        var name=new StringBuilder(256);GetClassName(handle,name,256);
        string nativeClass=name.ToString();
        if(nativeClass.StartsWith("WindowsForms10.",StringComparison.OrdinalIgnoreCase)) {
            int suffix=nativeClass.IndexOf(".app.",StringComparison.OrdinalIgnoreCase);
            if(suffix>15) nativeClass=nativeClass.Substring(15,suffix-15);
        }
        foreach(string candidate in classes) if(string.Equals(nativeClass,candidate,StringComparison.OrdinalIgnoreCase)) return handle;
        return IntPtr.Zero;
    }
    static void FocusPrivateControl(IntPtr handle) {
        // Both queues belong to this worker's private desktop. Never attach to
        // the user's input desktop; virtual controls retain their UIA pattern.
        GetFocus(); // Ensure that this thread has a USER message queue.
        uint from=GetCurrentThreadId(),to=GetWindowThreadProcessId(handle,IntPtr.Zero);
        bool attached=from!=to;
        if(to==0 || attached && !AttachThreadInput(from,to,true)) throw new InvalidOperationException("cannot join private control input queue");
        try {
            SetFocus(handle);
            if(GetFocus()!=handle) throw new InvalidOperationException("private control focus verification failed");
        } finally { if(attached) AttachThreadInput(from,to,false); }
        var info=new GuiInfo();info.Size=(uint)Marshal.SizeOf(typeof(GuiInfo));
        if(!GetGUIThreadInfo(to,ref info) || info.Focus!=handle) throw new InvalidOperationException("private control focus did not persist after detaching input queue");
    }
    static bool NativeEditReadOnly(AutomationElement e) {
        var handle=PrivateControl(e,"Edit","RichEdit20A","RichEdit20W","RICHEDIT50W","RichEditD2DPT");
        return handle!=IntPtr.Zero && (GetWindowStyle(handle,-16)&0x0800)!=0;
    }
    // Complete paths without global input. Brushes that poll hardware button
    // state need overlapping clicks, rather than a synthetic held drag.
    static Dictionary<string,object> Stroke(Dictionary<string,object> r) {
        if(!PrivateDesktop) throw new InvalidOperationException("stroke state requires a private desktop worker");
        var root=new IntPtr(N(r,"hwnd"));
        if(!IsWindowEnabled(root)) throw new InvalidOperationException("close the app dialog before drawing");
        var points=new List<Point>();
        foreach(object pair in (System.Collections.IEnumerable)r["points"]) {
            var values=new List<double>();
            foreach(object value in (System.Collections.IEnumerable)pair) values.Add(Convert.ToDouble(value));
            if(values.Count!=2) throw new InvalidOperationException("stroke requires coordinate pairs");
            points.Add(new Point { X=(int)values[0],Y=(int)values[1] });
        }
        if(points.Count<2 || points.Count>256) throw new InvalidOperationException("stroke requires 2 to 256 points");
        foreach(var window in DesktopWindows(r)) {
            Rect windowBounds;var screen=points[0];ClientToScreen(root,ref screen);
            if(!GetWindowRect(window,out windowBounds) || screen.X<windowBounds.Left || screen.X>=windowBounds.Right || screen.Y<windowBounds.Top || screen.Y>=windowBounds.Bottom) continue;
            for(int i=0;i<points.Count;i++) { var pt=points[i];MapWindowPoints(root,window,ref pt,1);points[i]=pt; }
            root=window;break;
        }
        if(!IsWindowEnabled(root)) throw new InvalidOperationException("close the app dialog before drawing");
        Rect bounds;if(!GetClientRect(root,out bounds)) throw new InvalidOperationException("app bounds unavailable");
        foreach(var pt in points) if(pt.X<0 || pt.Y<0 || pt.X>=bounds.Right || pt.Y>=bounds.Bottom) throw new InvalidOperationException("stroke point outside app client");
        var first=points[0];var target=root;var local=first;
        for(int i=0;i<32;i++) {
            var child=ChildWindowFromPointEx(target,local,0);
            if(child==IntPtr.Zero || child==target) break;
            MapWindowPoints(target,child,ref local,1);target=child;
        }
        if(target!=root && !IsChild(root,target)) throw new InvalidOperationException("stroke target outside app");
        bool pressed=false;Point current=first;
        string button=S(r,"button");
        uint down=button=="right"?0x0204u:button=="middle"?0x0207u:0x0201u;
        uint up=down+1;
        int mask=button=="right"?2:button=="middle"?16:1;
        Action<uint,int,Point> post=(message,buttons,pt)=> {
            MapWindowPoints(root,target,ref pt,1);
            int packed=(ushort)pt.X|((ushort)pt.Y<<16);
            UIntPtr result;
            if(SendPointerTimeout(target,message,new IntPtr(buttons),new IntPtr(packed),2,500,out result)==IntPtr.Zero) throw new InvalidOperationException("private stroke processing timed out; inspect before retrying");
        };
        try {
            FocusPrivateControl(target);
            object stampValue;
            bool stamp=r.TryGetValue("stamp",out stampValue) && Convert.ToBoolean(stampValue);
            if(stamp) {
                int spacing=(int)N(r,"spacing");if(spacing==0) spacing=2;
                if(spacing<1 || spacing>16) throw new InvalidOperationException("invalid brush stamp spacing");
                Action<Point> dab=pt=> {
                    current=pt;
                    pressed=true;post(down,mask,pt);
                    post(up,0,pt);pressed=false;
                };
                dab(first);
                for(int i=1;i<points.Count;i++) {
                    Point a=points[i-1],b=points[i];
                    int n=Math.Max(1,(int)Math.Ceiling(Math.Sqrt((double)(b.X-a.X)*(b.X-a.X)+(double)(b.Y-a.Y)*(b.Y-a.Y))/spacing));
                    for(int j=1;j<=n;j++) {
                        dab(new Point { X=a.X+(int)Math.Round((double)(b.X-a.X)*j/n),Y=a.Y+(int)Math.Round((double)(b.Y-a.Y)*j/n) });
                    }
                }
                return Result("points",points.Count,"delivery","brush-stamps");
            }
            pressed=true;post(down,mask,first);Thread.Sleep(12);
            for(int i=1;i<points.Count;i++) {
                Point a=points[i-1],b=points[i];
                int n=Math.Max(1,(int)Math.Ceiling(Math.Sqrt((double)(b.X-a.X)*(b.X-a.X)+(double)(b.Y-a.Y)*(b.Y-a.Y))/8));
                for(int j=1;j<=n;j++) {
                    current=new Point { X=a.X+(int)Math.Round((double)(b.X-a.X)*j/n),Y=a.Y+(int)Math.Round((double)(b.Y-a.Y)*j/n) };
                    post(0x0200,mask,current);Thread.Sleep(4);
                }
            }
            Thread.Sleep(12);
            post(up,0,current);pressed=false;Thread.Sleep(12);
            return Result("points",points.Count,"delivery","processed");
        } finally {
            if(pressed) { try { post(up,0,current); } catch {} }
        }
    }
    // Share only this private desktop's queues while delivering a chord. A
    // synchronous dispatch observes the modifier state before it is restored.
    static Dictionary<string,object> Key(Dictionary<string,object> r) {
        if(!PrivateDesktop) throw new InvalidOperationException("keyboard state requires a private desktop worker");
        var root=new IntPtr(N(r,"hwnd"));
        GetFocus();
        uint from=GetCurrentThreadId(),to=GetWindowThreadProcessId(root,IntPtr.Zero);
        bool attached=from!=to;
        if(to==0 || attached && !AttachThreadInput(from,to,true)) throw new InvalidOperationException("cannot join private keyboard queue");
        var previous=new byte[256];GetKeyboardState(previous);
        var state=(byte[])previous.Clone();
        try {
            var target=GetFocus();
            if(target==IntPtr.Zero || target!=root && !IsChild(root,target)) target=root;
            int key=(int)N(r,"vk");
            if(key<=0 || key>255) throw new InvalidOperationException("invalid keyboard key");
            bool ctrl=false,alt=false;
            foreach(object modifier in (System.Collections.IEnumerable)r["modifiers"]) {
                int m=Convert.ToInt32(modifier);
                if(m!=16 && m!=17 && m!=18) throw new InvalidOperationException("invalid keyboard modifier");
                state[m]=0x80;ctrl|=m==17;alt|=m==18;
            }
            state[key]=0x80;
            if(!SetKeyboardState(state)) throw new InvalidOperationException("cannot set private keyboard state");
            UIntPtr accepted;
            var name=new StringBuilder(256);GetClassName(target,name,256);
            // Classic EDIT has no Ctrl+A accelerator. Its selection message
            // gives the same behavior without touching another app's input.
            if(ctrl && !alt && key==65 && (name.ToString()=="Edit" || name.ToString().StartsWith("WindowsForms10.EDIT",StringComparison.OrdinalIgnoreCase))) {
                if(SendPointerTimeout(target,0x00B1,IntPtr.Zero,new IntPtr(-1),2,250,out accepted)==IntPtr.Zero) throw new InvalidOperationException("edit selection timed out");
            } else {
                long down=1L | ((long)MapVirtualKey((uint)key,0)<<16) | (alt ? 1L<<29 : 0);
                if(SendPointerTimeout(target,alt ? 0x0104u : 0x0100u,new IntPtr(key),new IntPtr(down),2,250,out accepted)==IntPtr.Zero) throw new InvalidOperationException("key delivery timed out");
                state[key]=0;SetKeyboardState(state);
                if(SendPointerTimeout(target,alt ? 0x0105u : 0x0101u,new IntPtr(key),new IntPtr(down | 1L<<30 | 1L<<31),2,250,out accepted)==IntPtr.Zero) throw new InvalidOperationException("key release timed out");
            }
            return Result("key",key,"delivery","private-queue");
        } finally {
            SetKeyboardState(previous);
            if(attached) AttachThreadInput(from,to,false);
        }
    }
    static Dictionary<string, object> Dispatch(Dictionary<string, object> r) {
        string method=S(r,"method"); if (method=="ping") return Result("pong",true);
        if(method=="capture") return Capture(r);
        if(method=="stroke") return Stroke(r);
        if(method=="key") return Key(r);
        RootHandle=new IntPtr(N(r,"hwnd"));
        if (!IsWindowEnabled(RootHandle)) { var popup=GetWindow(RootHandle,6); if(popup!=IntPtr.Zero) RootHandle=popup; }
        ScopeWindows=DesktopWindows(r);
        var root=AutomationElement.FromHandle(RootHandle);
        if (root==null) throw new InvalidOperationException("app window unavailable");
        if (method=="inspect") return Inspect(r,root);
        var e=Resolve(r,root); object p;
        if (method=="bounds") {
            var b=e.Current.BoundingRectangle;var origin=new Point();ClientToScreen(RootHandle,ref origin);
            if(!e.Current.IsEnabled || e.Current.IsOffscreen || b.IsEmpty || b.Width<=0 || b.Height<=0 || double.IsInfinity(b.X) || double.IsNaN(b.X) || double.IsInfinity(b.Y) || double.IsNaN(b.Y))
                throw new InvalidOperationException("control is disabled, offscreen or has no usable bounds");
            return Result("x",b.X-origin.X,"y",b.Y-origin.Y,"width",b.Width,"height",b.Height);
        }
        if (method=="find") return Result("ref",Remember(e),"name",e.Current.Name,"handle",(long)(uint)e.Current.NativeWindowHandle);
        if (method=="getvalue") {
            string value=Read(e); if (value=="" && e.Current.ControlType==ControlType.Text) value=e.Current.Name;
            return Result("name",e.Current.Name,"value",value,"enabled",e.Current.IsEnabled,"class",e.Current.ClassName,"handle",(long)(uint)e.Current.NativeWindowHandle);
        }
        if (!e.Current.IsEnabled) throw new InvalidOperationException("control is disabled");
        switch(method) {
        case "focus":
            var focusHandle=PrivateControl(e,"Edit","Button","ComboBox","ListBox","SysListView32","SysTreeView32");
            if(focusHandle!=IntPtr.Zero) FocusPrivateControl(focusHandle); else e.SetFocus();
            return Result("focused",true,"window",ElementWindow(e).ToInt64());
        case "invoke":
            var box=e.Current.BoundingRectangle;var origin=new Point();ClientToScreen(RootHandle,ref origin);
            var invoked=Result("invoked",true);
            if(!double.IsInfinity(box.X) && !double.IsNaN(box.X) && !double.IsInfinity(box.Y) && !double.IsNaN(box.Y) && box.Width>0 && box.Height>0)
                invoked["cursor"]=new double[]{box.X-origin.X+box.Width/2,box.Y-origin.Y+box.Height/2};
            IntPtr native=PrivateControl(e,"Button");
            // Resolve/validate the live UIA reference before choosing one native
            // mutation. Classic proxies otherwise activate the input desktop.
            if(e.Current.ControlType==ControlType.Button && native!=IntPtr.Zero) {
                if(!e.Current.IsEnabled) throw new InvalidOperationException("control disabled");
                if(!PostMessage(native,0x00F5,IntPtr.Zero,IntPtr.Zero)) throw new InvalidOperationException("button input rejected");
                return invoked;
            }
            try {
                if (e.TryGetCurrentPattern(InvokePattern.Pattern,out p)) { ((InvokePattern)p).Invoke(); return invoked; }
                if (e.TryGetCurrentPattern(TogglePattern.Pattern,out p)) { ((TogglePattern)p).Toggle(); return Result("toggled",true); }
                if (e.TryGetCurrentPattern(SelectionItemPattern.Pattern,out p)) { ((SelectionItemPattern)p).Select(); return Result("selected",true); }
                if (e.TryGetCurrentPattern(ExpandCollapsePattern.Pattern,out p)) { ((ExpandCollapsePattern)p).Expand(); return Result("expanded",true); }
                throw new Unsupported("control exposes no native invoke pattern");
            } catch(Exception ex) {
                if(ex is Unsupported || ex is ElementNotAvailableException || !ProviderFailure(ex)) throw;
                throw new ActionRejected("Application rejected the advertised native action on '"+e.Current.Name+"': "+ErrorMessage(ex)+". The action was not replayed; use the application's API or explicit mouse input if needed.");
            }
        case "setvalue":
            if (!e.TryGetCurrentPattern(ValuePattern.Pattern,out p)) return new Dictionary<string,object>{{"ok",false},{"code","unsupported_pattern"},{"error","no ValuePattern"},{"handle",(long)(uint)e.Current.NativeWindowHandle}};
            var value=(ValuePattern)p; if (value.Current.IsReadOnly) throw new InvalidOperationException("control is read-only");
            string expected=S(r,"text");
            int timeout=r.ContainsKey("timeoutMs") ? (int)Math.Min(1500,Math.Max(0,N(r,"timeoutMs"))) : 1500;
            var editHandle=PrivateControl(e,"Edit");
            Action write=()=>value.SetValue(expected);
            if(editHandle!=IntPtr.Zero) write=()=>{
                UIntPtr accepted;
                if(SendMessageTimeout(editHandle,0x000C,UIntPtr.Zero,expected,0x0022,(uint)Math.Max(1,timeout),out accepted)==IntPtr.Zero || accepted==UIntPtr.Zero)
                    throw new ActionRejected("private edit rejected text; the write was not replayed");
            };
            if (!WriteAndVerify(write,()=>value.Current.Value,expected,timeout)) return new Dictionary<string,object>{{"ok",false},{"code","verification_failed"},{"error","text verification failed after waiting for read-back; the write was not replayed"},{"handle",(long)(uint)e.Current.NativeWindowHandle}};
            return Result("verified",true);
        case "scroll":
            if (!e.TryGetCurrentPattern(ScrollPattern.Pattern,out p)) throw new Unsupported("control exposes no ScrollPattern");
            var amount=N(r,"delta")>0?ScrollAmount.SmallDecrement:ScrollAmount.SmallIncrement;
            bool horizontal=S(r,"key")=="horizontal";
            for(int i=0;i<Math.Min(100,Math.Max(1,Math.Abs(N(r,"delta"))));i++) ((ScrollPattern)p).Scroll(horizontal?amount:ScrollAmount.NoAmount,horizontal?ScrollAmount.NoAmount:amount);
            return Result("scrolled",true);
        default: throw new InvalidOperationException("unknown native method: "+method);
        }
    }
    [MTAThread] public static void Main(string[] args) {
        SetCurrentProcessExplicitAppUserModelID("Rias216.Feather");
        if(args.Length>=1 && (args[0]=="--files" || args[0]=="--editor")) {
            var app=new Thread(()=>{
                System.Windows.Forms.Application.EnableVisualStyles();
                System.Windows.Forms.Application.SetCompatibleTextRenderingDefault(false);
                System.Windows.Forms.Application.Run(args[0]=="--files"?(System.Windows.Forms.Form)new DesktopFiles(args.Length>1?args[1]:null):new DesktopEditor(args.Length>1?args[1]:null));
            });
            app.SetApartmentState(ApartmentState.STA);app.Start();app.Join();return;
        }
        if(args.Length==4 && args[0]=="--shell") {
            Console.OutputEncoding=new UTF8Encoding(false);
            var shell=new Thread(()=>System.Windows.Forms.Application.Run(new DesktopShell(Int32.Parse(args[1]),Int32.Parse(args[2]),args[3])));
            shell.SetApartmentState(ApartmentState.STA);shell.Start();shell.Join();return;
        }
        if(args.Length==2 && args[0]=="--desktop") {
            CaptureDesktopName=args[1];
            PrivateDesktop=args[1].StartsWith("Feather-",StringComparison.Ordinal);
            IntPtr desktop=OpenDesktop(args[1],0,false,0x01ff);
            if(desktop==IntPtr.Zero || !SetThreadDesktop(desktop)) {
                Console.Error.WriteLine("Cannot join target desktop: "+Marshal.GetLastWin32Error());
                Environment.Exit(1);
            }
        }
        Console.InputEncoding=Encoding.UTF8; Console.OutputEncoding=new UTF8Encoding(false);
        string line;
        while((line=Console.ReadLine())!=null) {
            Dictionary<string,object> reply;
            try { reply=Dispatch(Json.Deserialize<Dictionary<string,object>>(line)); }
            catch(Exception ex) { reply=new Dictionary<string,object>{{"ok",false},{"code",ex is Unsupported ? "unsupported_pattern" : ex is StaleReference || ex is ElementNotAvailableException ? "stale_reference" : ex is ActionRejected ? "action_rejected" : "provider_error"},{"error",ex is ElementNotAvailableException ? "stale control reference; inspect again" : ErrorMessage(ex)}}; }
            Console.WriteLine(Json.Serialize(reply)); Console.Out.Flush();
        }
    }
}

// PNG's Sub filter keeps flat UI/text highly compressible. Fast deflate avoids
// spending a frame budget on compression, and RGB has no undefined GDI alpha.
// The worker serializes captures, so its scratch buffers can be reused safely.
sealed class FastPng {
    static readonly byte[] Signature={137,80,78,71,13,10,26,10};
    static readonly byte[] IHDR={73,72,68,82},IDAT={73,68,65,84},IEND={73,69,78,68};
    static readonly uint[] CrcTable=CreateCrcTable();
    readonly MemoryStream compressed=new MemoryStream();
    readonly byte[] header=new byte[13];
    byte[] rows=new byte[0];
    static uint[] CreateCrcTable() {
        var table=new uint[256];
        for(uint i=0;i<256;i++) {
            uint value=i;
            for(int j=0;j<8;j++) value=(value&1)!=0?0xedb88320u^(value>>1):value>>1;
            table[i]=value;
        }
        return table;
    }
    static void UInt32(Stream output,uint value) {
        output.WriteByte((byte)(value>>24));output.WriteByte((byte)(value>>16));
        output.WriteByte((byte)(value>>8));output.WriteByte((byte)value);
    }
    static void Chunk(Stream output,byte[] type,byte[] data,int length) {
        UInt32(output,(uint)length);output.Write(type,0,4);
        uint crc=0xffffffffu;
        for(int i=0;i<4;i++) crc=CrcTable[(crc^type[i])&255]^(crc>>8);
        if(length>0) output.Write(data,0,length);
        for(int i=0;i<length;i++) crc=CrcTable[(crc^data[i])&255]^(crc>>8);
        UInt32(output,crc^0xffffffffu);
    }
    static uint Adler32(byte[] data,int length) {
        uint a=1,b=0;
        for(int start=0;start<length;) {
            int end=Math.Min(start+5552,length);
            while(start<end) { a+=data[start++];b+=a; }
            a%=65521;b%=65521;
        }
        return (b<<16)|a;
    }
    public void Encode(int[] pixels,int stride,Rectangle area,Stream output) {
        if(area.Width<=0 || area.Height<=0 || area.X<0 || area.Y<0 || area.Right>stride || (long)area.Bottom*stride>pixels.Length)
            throw new ArgumentException("invalid PNG region");
        int length=checked((area.Width*3+1)*area.Height);
        if(rows.Length<length) rows=new byte[length];
        int destination=0;
        for(int y=area.Top;y<area.Bottom;y++) {
            rows[destination++]=1;
            int previousR=0,previousG=0,previousB=0;
            int end=y*stride+area.Right;
            for(int source=y*stride+area.Left;source<end;source++) {
                int pixel=pixels[source],r=(pixel>>16)&255,g=(pixel>>8)&255,b=pixel&255;
                rows[destination++]=unchecked((byte)(r-previousR));
                rows[destination++]=unchecked((byte)(g-previousG));
                rows[destination++]=unchecked((byte)(b-previousB));
                previousR=r;previousG=g;previousB=b;
            }
        }
        compressed.SetLength(0);
        // DeflateStream emits raw DEFLATE; PNG requires its zlib wrapper.
        compressed.WriteByte(0x78);compressed.WriteByte(0x01);
        using(var deflate=new DeflateStream(compressed,CompressionLevel.Fastest,true)) deflate.Write(rows,0,length);
        UInt32(compressed,Adler32(rows,length));
        int width=area.Width,height=area.Height;
        for(int i=0;i<4;i++) { header[3-i]=(byte)(width>>(i*8));header[7-i]=(byte)(height>>(i*8)); }
        header[8]=8;header[9]=2;
        output.Write(Signature,0,Signature.Length);
        Chunk(output,IHDR,header,header.Length);
        Chunk(output,IDAT,compressed.GetBuffer(),(int)compressed.Length);
        Chunk(output,IEND,null,0);
    }
}
