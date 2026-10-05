using System;
using System.Diagnostics;

public static class FeatherNativeHostTests {
    public static void Main() {
        int writes=0,reads=0;
        var clock=Stopwatch.StartNew();
        bool verified=FeatherNativeHost.WriteAndVerify(()=>{writes++;clock.Restart();},()=>{reads++;return clock.ElapsedMilliseconds>=75 ? "Zażółć 世界" : "old value";},"Zażółć 世界",500);
        if(!verified || writes!=1 || reads<2) throw new Exception("Delayed provider write was not verified exactly once");

        writes=0;clock.Restart();
        verified=FeatherNativeHost.WriteAndVerify(()=>writes++,()=>"different value","expected",80);
        if(verified || writes!=1 || clock.ElapsedMilliseconds>500) throw new Exception("Verification timeout was unbounded or replayed a write");

        writes=0;
        try { FeatherNativeHost.WriteAndVerify(()=>writes++,()=>{throw new InvalidOperationException("provider disappeared");},"expected",100); }
        catch(InvalidOperationException) { if(writes!=1) throw new Exception("Read failure replayed the write"); }
        Console.WriteLine("PASS: delayed read-back, bounded verification and no duplicate writes");
    }
}
