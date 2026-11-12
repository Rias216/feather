using System;
using System.Collections.Generic;
using System.Drawing;
using System.Threading.Tasks;

// Area averaging in memory avoids GDI's HALFTONE compositor work, including
// fractional reductions and odd-size edges.
sealed class PreviewResizer {
    sealed class Axis {
        public readonly int[] Offsets,Indices,Weights;
        public Axis(int source,int target) {
            Offsets=new int[target+1];
            var indices=new List<int>();var weights=new List<int>();
            for(int d=0;d<target;d++) {
                Offsets[d]=indices.Count;
                long left=(long)d*source,right=(long)(d+1)*source;
                int first=(int)(left/target),last=(int)((right+target-1)/target);
                int previous=0;
                for(int s=first;s<last;s++) {
                    int cumulative=(int)((Math.Min(right,(long)(s+1)*target)-left)*256/source);
                    indices.Add(s);weights.Add(cumulative-previous);previous=cumulative;
                }
            }
            Offsets[target]=indices.Count;Indices=indices.ToArray();Weights=weights.ToArray();
        }
    }
    int sourceWidth,sourceHeight,targetWidth,targetHeight;
    Axis horizontal,vertical;
    int[][] horizontalPixels;
    int[] rowOffsets;
    int cachedRows;
    static readonly int Parallelism=Math.Min(4,Environment.ProcessorCount);
    public unsafe void Resize(IntPtr source,int stride,int x,int y,int width,int height,IntPtr destination,int outputWidth,int outputHeight) {
        ResizeRegion(source,stride,x,y,width,height,destination,outputWidth,outputHeight,new Rectangle(0,0,outputWidth,outputHeight));
    }
    public unsafe void ResizeRegion(IntPtr source,int stride,int x,int y,int width,int height,IntPtr destination,int outputWidth,int outputHeight,Rectangle area) {
        if(width<=0 || height<=0 || outputWidth<=0 || outputHeight<=0 || outputWidth>width || outputHeight>height)
            throw new ArgumentException("invalid preview reduction");
        if(area.Left<0 || area.Top<0 || area.Right>outputWidth || area.Bottom>outputHeight || area.Width<=0 || area.Height<=0)
            throw new ArgumentException("invalid preview reduction region");
        int* input=(int*)source+ y*stride+x,output=(int*)destination;
        if(width==outputWidth*2 && height==outputHeight*2) {
            for(int dy=area.Top;dy<area.Bottom;dy++) {
                int* row=input+dy*2*stride,next=row+stride;
                output=(int*)destination+dy*outputWidth+area.Left;
                for(int dx=area.Left;dx<area.Right;dx++) {
                    int a=row[dx*2],b=row[dx*2+1],c=next[dx*2],d=next[dx*2+1];
                    int rb=((a&0x00ff00ff)+(b&0x00ff00ff)+(c&0x00ff00ff)+(d&0x00ff00ff)+0x00020002)>>2;
                    int green=((a&0x0000ff00)+(b&0x0000ff00)+(c&0x0000ff00)+(d&0x0000ff00)+0x00000200)>>2;
                    *output++=(rb&0x00ff00ff)|(green&0x0000ff00);
                }
            }
            return;
        }
        if(sourceWidth!=width || sourceHeight!=height || targetWidth!=outputWidth || targetHeight!=outputHeight) {
            horizontal=new Axis(width,outputWidth);vertical=new Axis(height,outputHeight);
            cachedRows=(height+outputHeight-1)/outputHeight+1;
            horizontalPixels=new int[Parallelism][];
            for(int i=0;i<Parallelism;i++) horizontalPixels[i]=new int[cachedRows*outputWidth*3];
            rowOffsets=new int[vertical.Indices.Length];
            for(int i=0;i<rowOffsets.Length;i++)rowOffsets[i]=(vertical.Indices[i]%cachedRows)*outputWidth*3;
            sourceWidth=width;sourceHeight=height;targetWidth=outputWidth;targetHeight=outputHeight;
        }
        int bands=(long)area.Width*area.Height>=160000 && Environment.GetEnvironmentVariable("FEATHER_APP_CAPTURE_RESIZE")!="scalar"?Math.Min(Parallelism,area.Height):1;
        if(bands==1) ResizeBand(source,stride,x,y,destination,outputWidth,0,area.Left,area.Right,area.Top,area.Bottom);
        else Parallel.For(0,bands,band=>ResizeBand(source,stride,x,y,destination,outputWidth,band,area.Left,area.Right,area.Top+area.Height*band/bands,area.Top+area.Height*(band+1)/bands));
    }
    unsafe void ResizeBand(IntPtr source,int stride,int x,int y,IntPtr destination,int outputWidth,int band,int left,int right,int start,int end) {
        int* input=(int*)source+y*stride+x;
        fixed(int* intermediate=horizontalPixels[band],xo=horizontal.Offsets,xi=horizontal.Indices,xw=horizontal.Weights,
            yo=vertical.Offsets,yi=vertical.Indices,yw=vertical.Weights,offsets=rowOffsets) {
            int computed=yi[yo[start]]-1;
            for(int dy=start;dy<end;dy++) {
                int needed=yi[yo[dy+1]-1];
                while(computed<needed) {
                    int sy=++computed;
                    int* row=input+sy*stride,write=intermediate+((sy%cachedRows)*outputWidth+left)*3;
                    for(int dx=left;dx<right;dx++) {
                        int red=0,green=0,blue=0;
                        for(int sx=xo[dx];sx<xo[dx+1];sx++) {
                            int pixel=row[xi[sx]],weight=xw[sx];
                            red+=((pixel>>16)&255)*weight;green+=((pixel>>8)&255)*weight;blue+=(pixel&255)*weight;
                        }
                        *write++=red;*write++=green;*write++=blue;
                    }
                }
                int* output=(int*)destination+dy*outputWidth+left;
                for(int dx=left;dx<right;dx++) {
                    int red=32768,green=32768,blue=32768;
                    for(int sy=yo[dy];sy<yo[dy+1];sy++) {
                        int* pixel=intermediate+offsets[sy]+dx*3;
                        int weight=yw[sy];
                        red+=pixel[0]*weight;green+=pixel[1]*weight;blue+=pixel[2]*weight;
                    }
                    *output++=((red>>16)<<16)|((green>>16)<<8)|(blue>>16);
                }
            }
        }
    }
}

// Distant edits should not force a full desktop PNG. Find exact RGB damage
// inside bounded tiles and pack it into one lossless image for one decode.
sealed class PreviewDamage {
    const int Tile=64;
    Rectangle[] tiles=new Rectangle[0];
    public Rectangle Bounds;
    public readonly List<Rectangle> Regions=new List<Rectangle>();
    public unsafe void Compare(int[] current,int[] previous,int width,int height,bool sameSettings) {
        Regions.Clear();Bounds=Rectangle.Empty;
        if(!sameSettings) { Bounds=new Rectangle(0,0,width,height);return; }
        int columns=(width+Tile-1)/Tile,count=columns*((height+Tile-1)/Tile);
        if(tiles.Length!=count) tiles=new Rectangle[count];
        else Array.Clear(tiles,0,count);
        int left=width,top=height,right=0,bottom=0;
        fixed(int* now=current,before=previous) {
            const ulong RGB=0x00ffffff00ffffff;
            for(int y=0;y<height;y++) {
                int x=0,row=y*width,tileRow=(y/Tile)*columns;
                for(;x<=width-8;x+=8) {
                    ulong* a=(ulong*)(now+row+x),b=(ulong*)(before+row+x);
                    if((((a[0]^b[0])|(a[1]^b[1])|(a[2]^b[2])|(a[3]^b[3]))&RGB)==0) continue;
                    if(x<left)left=x;if(x+8>right)right=x+8;if(y<top)top=y;if(y>=bottom)bottom=y+1;
                    int tile=tileRow+x/Tile;var r=tiles[tile];
                    tiles[tile]=r.Width==0?new Rectangle(x,y,8,1):Rectangle.FromLTRB(Math.Min(r.Left,x),Math.Min(r.Top,y),Math.Max(r.Right,x+8),y+1);
                }
                for(;x<width;x++) {
                    if(((now[row+x]^before[row+x])&0x00ffffff)==0) continue;
                    if(x<left)left=x;if(x>=right)right=x+1;if(y<top)top=y;if(y>=bottom)bottom=y+1;
                    int tile=tileRow+x/Tile;var r=tiles[tile];
                    tiles[tile]=r.Width==0?new Rectangle(x,y,1,1):Rectangle.FromLTRB(Math.Min(r.Left,x),Math.Min(r.Top,y),Math.Max(r.Right,x+1),y+1);
                }
            }
        }
        if(right<=left) return;
        Bounds=Rectangle.FromLTRB(left,top,right,bottom);
        foreach(var region in tiles) if(region.Width!=0) Regions.Add(region);
    }
    public bool Pack(int[] pixels,int stride,ref int[] atlas,out int width,out int height,out List<Dictionary<string,object>> rectangles) {
        width=Math.Min(256,stride);height=0;rectangles=new List<Dictionary<string,object>>();
        if(Regions.Count==0 || Regions.Count>128) return false;
        int x=0,y=0,rowHeight=0;
        foreach(var region in Regions) {
            if(x+region.Width>width) { y+=rowHeight;x=0;rowHeight=0; }
            rectangles.Add(new Dictionary<string,object> { {"x",region.X},{"y",region.Y},{"width",region.Width},{"height",region.Height},{"sourceX",x},{"sourceY",y} });
            x+=region.Width;rowHeight=Math.Max(rowHeight,region.Height);
        }
        height=y+rowHeight;
        int count=checked(width*height);
        if(count>pixels.Length/2 || count>Bounds.Width*Bounds.Height*3/4) return false;
        if(atlas==null || atlas.Length<count) atlas=new int[count];
        else Array.Clear(atlas,0,count);
        for(int i=0;i<Regions.Count;i++) {
            var region=Regions[i];var location=rectangles[i];
            int destination=(int)location["sourceY"]*width+(int)location["sourceX"];
            for(int row=0;row<region.Height;row++) Array.Copy(pixels,(region.Y+row)*stride+region.X,atlas,destination+row*width,region.Width);
        }
        return true;
    }
}
