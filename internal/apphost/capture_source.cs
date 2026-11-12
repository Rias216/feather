using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Threading;

public static partial class FeatherNativeHost {
    [DllImport("user32.dll")] static extern IntPtr GetThreadDesktop(uint thread);
    [DllImport("user32.dll")] static extern bool CloseDesktop(IntPtr desktop);
    [DllImport("kernel32.dll",EntryPoint="RtlMoveMemory")] static extern void CopyPreviewMemory(IntPtr destination,IntPtr source,UIntPtr bytes);
    static string CaptureDesktopName="";
    static readonly Dictionary<IntPtr,PreviewSource> PreviewSources=new Dictionary<IntPtr,PreviewSource>();
    static long PreviewSourcePixels;

    // The provider paints on its own private-desktop thread while the capture
    // thread composes/encodes the preceding image. Only two DIBs are retained;
    // unconsumed images are replaced, never queued or counted as new pixels.
    sealed class PreviewSource {
        readonly object gate=new object();
        readonly object renderGate=new object();
        readonly AutoResetEvent demand=new AutoResetEvent(false);
        readonly IntPtr window;
        readonly int burst;
        public readonly int Width,Height;
        CaptureSurface front,back;
        bool stopped,ended;
        int remaining;
        Exception error;
        long completed,copied,endedAt;
        double renderMs;
        public PreviewSource(IntPtr window,int width,int height,int burst) {
            this.window=window;Width=width;Height=height;this.burst=burst;
            var thread=new Thread(Run);thread.IsBackground=true;thread.SetApartmentState(ApartmentState.MTA);
            if(PrioritizeCapture)thread.Priority=ThreadPriority.AboveNormal;
            thread.Start();
        }
        public void Stop() { lock(gate) { stopped=true;if(!ended)demand.Set();Monitor.PulseAll(gate); } }
        public bool RenderSynchronously(IntPtr dc) { lock(renderGate) { bool painted=RenderWindow(window,dc);GdiFlush();return painted; } }
        public bool CanRestart { get { lock(gate) return ended && error!=null && (Stopwatch.GetTimestamp()-endedAt)>Stopwatch.Frequency; } }
        public bool CopyTo(IntPtr destination,out double work,out double age) {
            work=age=0;
            lock(gate) {
                if(stopped || ended || error!=null)return false;
                long previous=completed;
                bool fresh=front==null || completed==copied || (Stopwatch.GetTimestamp()-completed)*1000.0/Stopwatch.Frequency>50;
                remaining=Math.Max(remaining,burst);demand.Set();
                var wait=Stopwatch.StartNew();
                while((front==null || fresh && completed==previous) && !stopped && !ended && error==null && wait.ElapsedMilliseconds<750)
                    Monitor.Wait(gate,Math.Max(1,750-(int)wait.ElapsedMilliseconds));
                if(front==null || stopped || ended || error!=null || fresh && completed==previous)return false;
                CopyPreviewMemory(destination,front.Pixels,new UIntPtr((uint)(Width*Height*4)));
                copied=completed;
                // A first/fresh read can consume the very render that woke it.
                // Refill after consumption as well, so the bounded producer
                // stays ahead while this image is composed and encoded.
                remaining=Math.Max(remaining,burst);demand.Set();
                work=renderMs;age=(Stopwatch.GetTimestamp()-completed)*1000.0/Stopwatch.Frequency;
                return true;
            }
        }
        void Run() {
            IntPtr desktop=IntPtr.Zero,previous=GetThreadDesktop(GetCurrentThreadId());
            try {
                if(CaptureDesktopName!="") {
                    desktop=OpenDesktop(CaptureDesktopName,0,false,0x01ff);
                    if(desktop==IntPtr.Zero || !SetThreadDesktop(desktop))throw new InvalidOperationException("preview source cannot join its private desktop");
                }
                while(true) {
                    demand.WaitOne();
                    while(true) {
                        lock(gate) { if(stopped)return;if(remaining==0)break; }
                        if(back==null)back=new CaptureSurface(Width,Height);
                        var timer=Stopwatch.StartNew();
                        bool painted;
                        lock(renderGate) {
                            PreparePreviewSurface(window,back,Width,Height);
                            int saved=SaveDC(back.DC);
                            try { painted=RenderWindow(window,back.DC); }
                            finally { if(saved!=0)RestoreDC(back.DC,saved); }
                            GdiFlush();
                        }
                        if(!painted)throw new InvalidOperationException("preview source cannot render");
                        lock(gate) {
                            var swap=front;front=back;back=swap;
                            completed=Stopwatch.GetTimestamp();renderMs=timer.Elapsed.TotalMilliseconds;
                            remaining=Math.Max(0,remaining-1);Monitor.PulseAll(gate);
                        }
                    }
                }
            } catch(Exception ex) { lock(gate) { error=ex;Monitor.PulseAll(gate); } }
            finally {
                lock(gate) {
                    ended=true;endedAt=Stopwatch.GetTimestamp();
                    if(front!=null)front.Dispose();if(back!=null)back.Dispose();
                    front=back=null;Monitor.PulseAll(gate);
                }
                demand.Dispose();
                if(desktop!=IntPtr.Zero) { SetThreadDesktop(previous);CloseDesktop(desktop); }
            }
        }
    }
    static void PreparePreviewSurface(IntPtr window,CaptureSurface surface,int width,int height) {
        PatBlt(surface.DC,0,0,width,height,0x00000042);
        var background=IntPtr.Size==8?GetClassLong64(window,-10):GetClassLong32(window,-10);
        if(background.ToInt64()>0 && background.ToInt64()<=32) {
            var area=new Rect { Right=width,Bottom=height };FillRect(surface.DC,ref area,background);
        }
    }
    static bool RenderPreviewSource(IntPtr window,CaptureSurface destination,int width,int height,bool streaming,ref double sourceMs,ref double sourceAgeMs) {
        // Classic GDI providers already paint within the frame budget; moving
        // those onto another thread adds contention. Pipeline full-content
        // providers whose compositor wait otherwise serializes composition.
        if(streaming && WindowCaptureFlags(window)!=0) {
            GdiFlush(); // Complete this thread's queued DIB clears before a CPU copy.
            PreviewSource source;
            if(PreviewSources.TryGetValue(window,out source) && (source.Width!=width || source.Height!=height || source.CanRestart)) {
                PreviewSourcePixels-=(long)source.Width*source.Height;source.Stop();PreviewSources.Remove(window);source=null;
            }
            if(source==null && PreviewSources.Count<12 && PreviewSourcePixels+(long)width*height<=8*1024*1024) {
                source=new PreviewSource(window,width,height,WindowCaptureFlags(window)==0?1:2);
                PreviewSources[window]=source;PreviewSourcePixels+=(long)width*height;
            }
            double work,age;
            if(source!=null && source.CopyTo(destination.Pixels,out work,out age)) {
                sourceMs=Math.Max(sourceMs,work);sourceAgeMs=Math.Max(sourceAgeMs,age);return true;
            }
        }
        PreviewSource existing;
        if(PreviewSources.TryGetValue(window,out existing))return existing.RenderSynchronously(destination.DC);
        return RenderWindow(window,destination.DC);
    }
    static void PrunePreviewSources(IntPtr root,List<IntPtr> layers) {
        foreach(var window in new List<IntPtr>(PreviewSources.Keys)) if(window!=root && !layers.Contains(window)) {
            var source=PreviewSources[window];source.Stop();PreviewSourcePixels-=(long)source.Width*source.Height;PreviewSources.Remove(window);
        }
    }
}
