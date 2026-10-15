// Resident UI Automation worker. No PowerShell, screen recognition or global input.
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Security.Cryptography;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Web.Script.Serialization;
using System.Windows.Automation;

[assembly: System.Reflection.AssemblyTitle("Feather native automation worker")]
[assembly: System.Reflection.AssemblyProduct("feather")]
[assembly: System.Reflection.AssemblyCompany("Rias216")]

public static class FeatherNativeHost {
	// Match the GUI process's Windows shell identity before creating UIA objects.
	[DllImport("shell32.dll", CharSet=CharSet.Unicode)] static extern int SetCurrentProcessExplicitAppUserModelID(string id);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, SetLastError=true)] static extern IntPtr OpenDesktop(string name, uint flags, bool inherit, uint access);
    [DllImport("user32.dll", SetLastError=true)] static extern bool SetThreadDesktop(IntPtr desktop);
    static readonly JavaScriptSerializer Json = new JavaScriptSerializer { MaxJsonLength = 16777216 };
    static readonly Dictionary<string, AutomationElement> Targets = new Dictionary<string, AutomationElement>();
    static readonly string Session = Guid.NewGuid().ToString("N").Substring(0, 12);
    static long Sequence;
    static IntPtr RootHandle;
    static bool PrivateDesktop;
    [DllImport("user32.dll", CharSet=CharSet.Unicode)] static extern int GetClassName(IntPtr window, StringBuilder name, int count);
    [DllImport("user32.dll", SetLastError=true)] static extern bool PostMessage(IntPtr window, uint message, IntPtr w, IntPtr l);
    [DllImport("user32.dll")] static extern IntPtr GetWindow(IntPtr hwnd, uint command);
    [DllImport("user32.dll")] static extern bool IsWindowEnabled(IntPtr hwnd);
    [DllImport("user32.dll")] static extern bool IsChild(IntPtr parent, IntPtr child);
    [DllImport("user32.dll", CharSet=CharSet.Unicode, SetLastError=true)] static extern IntPtr SendMessageTimeout(IntPtr window, uint message, UIntPtr w, string text, uint flags, uint timeout, out UIntPtr result);
    [DllImport("kernel32.dll")] static extern uint GetCurrentThreadId();
    [DllImport("user32.dll")] static extern uint GetWindowThreadProcessId(IntPtr window, IntPtr process);
    [DllImport("user32.dll", SetLastError=true)] static extern bool AttachThreadInput(uint from, uint to, bool attach);
    [DllImport("user32.dll")] static extern IntPtr GetFocus();
    [DllImport("user32.dll", SetLastError=true)] static extern IntPtr SetFocus(IntPtr window);
    [DllImport("user32.dll", SetLastError=true)] static extern bool GetGUIThreadInfo(uint thread, ref GuiInfo info);
    [StructLayout(LayoutKind.Sequential)] struct GuiInfo { public uint Size,Flags; public IntPtr Active,Focus,Capture,MenuOwner,MoveSize,Caret; public Rect CaretRect; }
    [DllImport("user32.dll")] static extern bool ClientToScreen(IntPtr window, ref Point point);
    [DllImport("user32.dll")] static extern bool GetWindowRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] static extern bool GetClientRect(IntPtr window, out Rect rect);
    [DllImport("user32.dll")] static extern bool PrintWindow(IntPtr window, IntPtr dc, uint flags);
    [DllImport("gdi32.dll")] static extern bool BitBlt(IntPtr target, int x, int y, int width, int height, IntPtr source, int sourceX, int sourceY, uint operation);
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
    static Bitmap CaptureOuter, CaptureClient, CaptureScaled;
    static byte[] CapturePixels;
    static readonly SHA256 CaptureHash = new SHA256Cng();
    static readonly ImageCodecInfo JpegCodec = FindJpegCodec();
    static ImageCodecInfo FindJpegCodec() {
        foreach(var codec in ImageCodecInfo.GetImageEncoders()) if(codec.MimeType=="image/jpeg") return codec;
        throw new InvalidOperationException("JPEG encoder unavailable");
    }
    static Bitmap CaptureBitmap(ref Bitmap bitmap, int width, int height) {
        if(bitmap==null || bitmap.Width!=width || bitmap.Height!=height) {
            if(bitmap!=null) bitmap.Dispose();
            bitmap=new Bitmap(width,height,PixelFormat.Format32bppRgb);
        }
        return bitmap;
    }
    // PrintWindow is synchronous. Capture runs in a separate disposable worker
    // process, so the harness can enforce a deadline without wedging native UIA.
    static Dictionary<string,object> Capture(Dictionary<string,object> r) {
        var clock=Stopwatch.StartNew();
        IntPtr window=new IntPtr(N(r,"hwnd")); Rect client;
        if (!GetClientRect(window,out client)) throw new InvalidOperationException("window unavailable for preview");
        int width=client.Right-client.Left,height=client.Bottom-client.Top;
        if(width<=0 || height<=0 || width>4096 || height>4096) throw new InvalidOperationException("invalid preview dimensions");
        Rect bounds;var origin=new Point();
        if(!GetWindowRect(window,out bounds) || !ClientToScreen(window,ref origin)) throw new InvalidOperationException("window bounds unavailable");
        int outerWidth=bounds.Right-bounds.Left,outerHeight=bounds.Bottom-bounds.Top;
        if(outerWidth<=0 || outerHeight<=0 || outerWidth>4096 || outerHeight>4096) throw new InvalidOperationException("invalid outer preview dimensions");
        var full=CaptureBitmap(ref CaptureOuter,outerWidth,outerHeight);
        var image=CaptureBitmap(ref CaptureClient,width,height);
            using(var graphics=Graphics.FromImage(full)) {
                graphics.Clear(Color.Black);
                IntPtr dc=graphics.GetHdc();
                try {
                    if(!PrintWindow(window,dc,2)) throw new InvalidOperationException("app cannot render preview");
                    // PrintWindow can reset a DC's viewport origin, so crop
                    // explicitly. Reuse both buffers and use a GDI copy rather
                    // than allocating/cloning or interpolating client pixels.
                    using(var clientGraphics=Graphics.FromImage(image)) {
                        IntPtr clientDC=clientGraphics.GetHdc();
                        try { if(!BitBlt(clientDC,0,0,width,height,dc,origin.X-bounds.Left,origin.Y-bounds.Top,0x00CC0020)) throw new InvalidOperationException("preview crop failed"); }
                        finally { clientGraphics.ReleaseHdc(clientDC); }
                    }
                }
                finally { graphics.ReleaseHdc(dc); }
            }
            var data=image.LockBits(new Rectangle(0,0,width,height),ImageLockMode.ReadOnly,PixelFormat.Format32bppRgb);
            int pixelCount=Math.Abs(data.Stride)*height;
            if(CapturePixels==null || CapturePixels.Length!=pixelCount) CapturePixels=new byte[pixelCount];
            byte[] pixels=CapturePixels;
            try { Marshal.Copy(data.Scan0,pixels,0,pixels.Length); } finally { image.UnlockBits(data); }
            for(int i=3;i<pixels.Length;i+=4) pixels[i]=255; // GDI does not define the reserved alpha byte.
            int quality=(int)N(r,"quality");if(quality<=0 || quality>100)quality=60;
            int outWidth=(int)N(r,"maxWidth"); if(outWidth<=0 || outWidth>width)outWidth=width;
            int outHeight=Math.Max(1,height*outWidth/width);string revision;
            revision=BitConverter.ToString(CaptureHash.ComputeHash(pixels)).Replace("-","")+":"+width+":"+height+":"+quality+":"+outWidth;
            if(LastFrame==null || S(LastFrame,"revision")!=revision) {
                Bitmap resized=image;
                if(outWidth!=width) {
                    resized=CaptureBitmap(ref CaptureScaled,outWidth,outHeight);
                    using(var g=Graphics.FromImage(resized)) {
                        g.InterpolationMode=System.Drawing.Drawing2D.InterpolationMode.HighQualityBilinear;
                        g.PixelOffsetMode=System.Drawing.Drawing2D.PixelOffsetMode.HighQuality;
                        g.DrawImage(image,new Rectangle(0,0,outWidth,outHeight),new Rectangle(0,0,width,height),GraphicsUnit.Pixel);
                    }
                }
                    using(var output=new MemoryStream()) {
                        using(var options=new EncoderParameters(1)) { options.Param[0]=new EncoderParameter(System.Drawing.Imaging.Encoder.Quality,(long)quality); resized.Save(output,JpegCodec,options); }
                        LastFrame=Result("data","data:image/jpeg;base64,"+Convert.ToBase64String(output.ToArray()),"width",outWidth,"height",outHeight,"nativeWidth",width,"nativeHeight",height,"revision",revision);
                    }
            }
            var reply=new Dictionary<string,object>(LastFrame);
            if(S(r,"revision")==revision) { reply.Remove("data");reply["unchanged"]=true; }
            reply["captureMs"]=Math.Round(clock.Elapsed.TotalMilliseconds,2);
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
    static string CachedValue(AutomationElement e) {
        object v=e.GetCachedPropertyValue(ValuePattern.ValueProperty,true);
        return v as string ?? "";
    }
    static Dictionary<string, object> Inspect(Dictionary<string, object> r, AutomationElement root) {
        int max = (int)N(r,"max"); if (max<=0) max=300; max=Math.Min(max, 2000);
        int visited=0; bool truncated=false;
        var warnings = new List<string>();
        var items = new List<object>();
        var pending = new Stack<Tuple<AutomationElement,string,int>>();
        var cache = Cache(); var walker = TreeWalker.ControlViewWalker;
        var origin = new Point(); ClientToScreen(RootHandle, ref origin);
        pending.Push(Tuple.Create(root.GetUpdatedCache(cache), "", 0));
        // Keep a bounded set of live references, including the previous snapshot.
        if (Targets.Count>8000) Targets.Clear();
        while (pending.Count>0) {
            var n = pending.Pop(); var e=n.Item1;
            if (++visited>max || n.Item3>64) { truncated=true; break; }
            string id="";
            try {
                var type=Cached(e,AutomationElement.ControlTypeProperty) as ControlType;
                var bounds=Cached(e,AutomationElement.BoundingRectangleProperty);
                var rect=bounds is System.Windows.Rect ? (System.Windows.Rect)bounds : System.Windows.Rect.Empty;
                id=Remember(e);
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
                    "value",CachedValue(e),"patterns",Capabilities(e)));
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
            try { bool enabled=e.Current.IsEnabled; return e; }
            catch(ElementNotAvailableException) { Targets.Remove(id); throw new StaleReference(); }
        }
        long h=N(r,"handle");
        if (h!=0) {
            var handle=new IntPtr(h);
            if (handle!=RootHandle && !IsChild(RootHandle,handle)) throw new InvalidOperationException("handle is outside this app window");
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
        var matches=root.FindAll(TreeScope.Descendants,cond);
        if (matches.Count==0) throw new InvalidOperationException("control not found: "+selector);
        if (matches.Count>1) throw new InvalidOperationException("ambiguous control: "+selector+"; inspect and use ref");
        return matches[0];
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
    static IntPtr PrivateControl(AutomationElement e, params string[] classes) {
        if(!PrivateDesktop) return IntPtr.Zero;
        var handle=new IntPtr((long)(uint)e.Current.NativeWindowHandle);
        if(handle==IntPtr.Zero || !IsChild(RootHandle,handle)) return IntPtr.Zero;
        var name=new StringBuilder(256);GetClassName(handle,name,256);
        foreach(string candidate in classes) if(string.Equals(name.ToString(),candidate,StringComparison.OrdinalIgnoreCase)) return handle;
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
    static Dictionary<string, object> Dispatch(Dictionary<string, object> r) {
        string method=S(r,"method"); if (method=="ping") return Result("pong",true);
        if(method=="capture") return Capture(r);
        RootHandle=new IntPtr(N(r,"hwnd"));
        if (!IsWindowEnabled(RootHandle)) { var popup=GetWindow(RootHandle,6); if(popup!=IntPtr.Zero) RootHandle=popup; }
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
            return Result("focused",true);
        case "invoke":
            var box=e.Current.BoundingRectangle;var origin=new Point();ClientToScreen(RootHandle,ref origin);
            var invoked=Result("invoked",true);
            if(!double.IsInfinity(box.X) && !double.IsNaN(box.X) && !double.IsInfinity(box.Y) && !double.IsNaN(box.Y) && box.Width>0 && box.Height>0)
                invoked["cursor"]=new double[]{box.X-origin.X+box.Width/2,box.Y-origin.Y+box.Height/2};
            IntPtr native=new IntPtr((long)(uint)e.Current.NativeWindowHandle);
            var nativeClass=new StringBuilder(256);GetClassName(native,nativeClass,256);
            // Resolve/validate the live UIA reference before choosing one native
            // mutation. Classic proxies otherwise activate the input desktop.
            if(PrivateDesktop && e.Current.ControlType==ControlType.Button && native!=IntPtr.Zero && IsChild(RootHandle,native) && nativeClass.ToString()=="Button") {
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
        if(args.Length==2 && args[0]=="--desktop") {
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
