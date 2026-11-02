using System;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Drawing2D;
using System.Windows.Forms;

sealed class PerformanceApp : Form {
    readonly Stopwatch clock=Stopwatch.StartNew();
    readonly Timer timer=new Timer();
    readonly bool animate;
    readonly Font heading=new Font("Segoe UI",20f),body=new Font("Segoe UI",11f);
    public PerformanceApp(string[] args) {
        Text="App Lab performance fixture";
        ClientSize=new Size(1280,800);
        if(args.Length>=2) ClientSize=new Size(Int32.Parse(args[0]),Int32.Parse(args[1]));
        animate=args.Length<3 || args[2]!="static";
        DoubleBuffered=true;
        BackColor=Color.FromArgb(23,27,35);
        timer.Interval=16;
        timer.Tick+=(s,e)=>Invalidate();
        if(animate) timer.Start();
    }
    protected override void OnPaint(PaintEventArgs e) {
        base.OnPaint(e);
        var g=e.Graphics;
        g.SmoothingMode=SmoothingMode.AntiAlias;
        double seconds=animate?clock.Elapsed.TotalSeconds:0;
        using(var ink=new SolidBrush(Color.White)) {
            g.DrawString("App Lab preview performance",heading,ink,32,24);
            g.DrawString("Animated native window · capture and transport benchmark",body,ink,34,70);
        }
        int top=125,width=ClientSize.Width-64,height=ClientSize.Height-top-32;
        for(int i=0;i<6;i++) {
            int y=top+i*height/6;
            using(var fill=new SolidBrush(Color.FromArgb(33+i*4,40+i*3,52+i*5))) g.FillRectangle(fill,32,y,width,height/6-8);
            float x=48+(float)((Math.Sin(seconds*2+i*.8)+1)*.5*(width-150));
            using(var fill=new SolidBrush(Color.FromArgb(86+i*20,169-i*10,209))) g.FillEllipse(fill,x,y+14,64,64);
            using(var ink=new SolidBrush(Color.FromArgb(190,200,218))) g.DrawString("Workspace "+(i+1)+"  ·  smooth motion",body,ink,150,y+32);
        }
    }
    protected override void Dispose(bool disposing) {
        if(disposing) { timer.Dispose();heading.Dispose();body.Dispose(); }
        base.Dispose(disposing);
    }
    [STAThread] static void Main(string[] args) {
        Application.EnableVisualStyles();
        Application.SetCompatibleTextRenderingDefault(false);
        Application.Run(new PerformanceApp(args));
    }
}
