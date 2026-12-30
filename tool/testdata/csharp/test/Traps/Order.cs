using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Runtime.CompilerServices;
using System.Threading.Tasks;
using Xunit;

namespace Traps;

/// <summary>What shows if a recorder evaluates something twice, in another order, or leaves traces of itself.</summary>
public class OrderTest
{
    static readonly List<string> log = new();
    static bool Ask(string s, bool yes = true) { log.Add("ask " + s); return yes; }
    static void Told(string want) { Assert.Equal(want, string.Join(",", log)); log.Clear(); }

    static void Inner(string s) { try { throw new Exception(s); } finally { log.Add("finally " + s); } }
    static async Task Later(string s) { try { await Task.Yield(); throw new Exception(s); } finally { log.Add("finally " + s); } }
    static IEnumerable<int> Counts() { try { yield return 1; throw new Exception("count"); } finally { log.Add("finally count"); try { Inner("own"); } catch (Exception) { log.Add("own"); } } }
    static bool Fails() { Inner("within"); return true; }
    static bool Nests(Exception e) { try { Inner("nested"); } catch (Exception x) when (Ask(e.Message + x.Message)) { } return true; }

    [Fact]
    public async Task Filtering()
    {
        try { Inner("a"); } catch (Exception) when (Ask("no", false)) { } catch (Exception) when (Ask("a")) { log.Add("caught"); }
        Told("ask no,ask a,finally a,caught");
        try { await Later("b"); } catch (Exception) when (Ask("b")) { }
        Told("finally b,ask b");
        try { foreach (var _ in Counts()) { } } catch (Exception e) when (Ask(e.Message)) { }
        Told("ask count,finally count,finally own,own");
        Action l = () => Inner("lambda");
        try { l(); } catch (Exception) when (Ask("lambda")) { }
        Told("ask lambda,finally lambda");
        try { Inner("c"); } catch (Exception) when (Fails()) { } catch (Exception) when (Ask("after")) { }
        Told("finally within,ask after,finally c");
        try { Inner("d"); } catch (Exception e) when (Nests(e)) { }
        Told("ask dnested,finally nested,finally d");
        try { try { Inner("e"); } catch (Exception) when (Ask("in", false)) { } finally { log.Add("mid"); } } catch (Exception) when (Ask("out")) { }
        Told("ask in,ask out,finally e,mid");
    }

    class Node(int v) { public int V = v; public Node? Next; }
    int pos;
    Node node = new(0);
    int discount;
    int Discount { get { log.Add("get"); return discount; } set { log.Add("set"); discount = Math.Min(value, 100); } }
    static int held;
    static ref int Held() { log.Add("held"); return ref held; }
    int this[int i] { get { log.Add("get " + i); return i; } set => log.Add("set " + i + "=" + value); }
    event Action? Rings;
    int Moves() { pos++; return 7; }
    int Drops() { node = null!; return 5; }
    int At() { log.Add("at"); return 0; }
    static void Gives(out int n) => n = 4;

    [Fact]
    public void Assigning()
    {
        var head = new Node(1);
        var tail = head;
        for (var i = 2; i < 4; i++) tail.Next = tail = new Node(i);
        Assert.Equal(3, head.Next!.Next!.V);
        var a = new int[3];
        a[pos] = Moves();
        a[pos] = Moves();
        a[pos] = pos = 1;
        Assert.Equal(new[] { 7, 7, 1 }, a);
        a[pos--] += 2;
        a[pos]++;
        ++a[At()];
        Assert.Equal(new[] { 9, 9, 1 }, a);
        var kept = node;
        node.V = Drops();
        Assert.Equal(5, kept.V);
        Told("at");
        Discount = 150;
        Discount += 1;
        Discount--;
        Told("set,get,set,get,set");
        Held() = 3;
        Held()++;
        this[At()] = 1;
        this[2] += 3;
        Told("held,held,at,set 0=1,get 2,set 2=5");
        string? s = null;
        string?[] all = { null };
        all[At()] ??= s ??= "now";
        all[0] ??= Ask("never").ToString();
        Assert.Equal("now", all[0]);
        (a[0], kept.V) = (a[1] = 6, a[0]);
        Assert.Equal((6, 9), (a[0], kept.V));
        Gives(out a[At()]);
        Assert.Equal(4, a[0]);
        Rings += () => log.Add("rings");
        Rings?.Invoke();
        kept.Next?.Next!.V = At();
        Told("at,at,rings");
    }

    static string Text(object o, [CallerArgumentExpression("o")] string s = "") => s;
    class Named(string s) { public string S = s; }
    class Titled : Named { public Titled(Func<int> f, [CallerArgumentExpression("f")] string s = "") : base(s) { } public Titled() : this(() => 3) { } }
    readonly string field = Text(new Func<int>(() => 1));
    struct Waits : INotifyCompletion
    {
        int n;
        public Waits GetAwaiter() => this;
        public bool IsCompleted { get { n++; return true; } }
        public int GetResult() => n;
        public void OnCompleted(Action a) => a();
    }
    static async Task Bad() { await Task.Yield(); throw new Exception("bad"); }
    static async Task Worse() => await Bad();
    static async Task Lost() { await Task.Yield(); throw new Exception("unseen"); }
    [MethodImpl(MethodImplOptions.NoInlining)] static void Lose() { var t = Lost(); ((IAsyncResult)t).AsyncWaitHandle.WaitOne(); var u = t; }
    [MethodImpl(MethodImplOptions.NoInlining)] static WeakReference Drop() { var o = new object(); try { var e = new Exception("held"); e.Data["o"] = o; throw e; } catch (Exception) { } return new WeakReference(o); }

    [Fact]
    public async Task Looking()
    {
        Assert.Equal("new Func<int>(() => 1)", field);
        Assert.Equal("() => 3", new Titled().S);
        Assert.Equal("new Func<int>(() => i)", (from i in new[] { 1 } select Text(new Func<int>(() => i))).First());
        Assert.Equal("Text(3)", "x"?.Length > 0 ? Text(Text(3)) : "");
        Assert.Equal(1, await new Waits());
        var e = await Assert.ThrowsAsync<Exception>(Worse);
        Assert.DoesNotContain("Codetrace.", e.StackTrace);
        Assert.Equal(2, e.StackTrace!.Split('\n').Count(l => l.Contains("OrderTest")));
        Assert.Empty(typeof(OrderTest).GetConstructor(Type.EmptyTypes)!.GetCustomAttributes(false));
        var w = Drop();
        for (var i = 0; i < 5 && w.IsAlive; i++) { GC.Collect(); GC.WaitForPendingFinalizers(); }
        Assert.False(w.IsAlive);
        var seen = 0;
        EventHandler<UnobservedTaskExceptionEventArgs> h = (_, x) => { if (x.Exception.InnerException!.Message == "unseen") seen++; };
        TaskScheduler.UnobservedTaskException += h;
        Lose();
        for (var i = 0; i < 10 && seen == 0; i++) { GC.Collect(); GC.WaitForPendingFinalizers(); }
        TaskScheduler.UnobservedTaskException -= h;
        Assert.Equal(1, seen);
        Assert.Equal(Path.Combine(Path.GetDirectoryName(Here())!, "Other.txt"), There());
    }
    static string Here([CallerFilePath] string p = "") => p;
#line 1 "Other.txt"
    static string There() => Here();
#line default
}

public class HidingTest
{
    static IEnumerable<string> ReadTokens() { yield return "a"; throw new InvalidOperationException("sesame-1"); }
    static async IAsyncEnumerable<string> TokensAsync() { yield return "a"; await Task.Yield(); throw new InvalidOperationException("sesame-2"); }
    static string GetToken() => throw new InvalidOperationException("sesame-3");
    static bool Long(Exception e) => e.Message.Length > 3;
    static int Uses((string user, string password) p) => p.password.Length;
    static (int, string, (string Token, int N)[]) Login() => (1, "b", new[] { ("sesame-4", 1) });
    static object Boxed(object o) => o;
    class TokenBase { protected TokenBase(int n) { if (n > 0) throw new Exception("sesame-5"); } }
    class TokenBox : TokenBase { public TokenBox(int n) : base(n) { } }
    class Pairs { public List<(string name, string secret)> All = new() { ("n", "sesame-6") }; public int Size() => All.Count; }

    [Fact]
    public async Task Hiding()
    {
        try { foreach (var t in ReadTokens()) { } } catch (Exception) { }
        try { await foreach (var t in TokensAsync()) { } } catch (Exception) { }
        try { GetToken(); } catch (Exception e) when (Long(e)) { }
        try { try { GetToken(); } finally { Long(new Exception("other")); } } catch (Exception) { }
        Uses(("bob", "sesame-7"));
        Boxed((user: "bob", password: "sesame-8"));
        Login();
        try { new TokenBox(1); } catch (Exception) { }
        new Pairs().Size();
    }
}
