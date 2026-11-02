using System;
using System.Drawing;
using System.IO;
using System.Reflection;

static class PngProbe {
    public static void Main(string[] args) {
        var type=Assembly.LoadFrom(args[0]).GetType("FastPng",true);
        var encoder=Activator.CreateInstance(type,true);
        var encode=type.GetMethod("Encode");
        int width=137,height=73;
        var pixels=new int[width*height];
        for(int y=0;y<height;y++) for(int x=0;x<width;x++)
            pixels[y*width+x]=unchecked((x*13&255)<<24)|((x*17+y*11&255)<<16)|((x*3+y*7&255)<<8)|(x*5+y*19&255);
        var areas=new[]{new Rectangle(0,0,width,height),new Rectangle(11,7,91,49),new Rectangle(width-1,height-1,1,1)};
        for(int i=0;i<areas.Length;i++) using(var output=File.Create(Path.Combine(args[1],i+".png")))
            encode.Invoke(encoder,new object[]{pixels,width,areas[i],output});
    }
}
