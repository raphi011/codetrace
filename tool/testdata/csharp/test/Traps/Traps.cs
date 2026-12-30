using System.Diagnostics;
using System.Dynamic;
using System.Linq.Expressions;
using System.Runtime.CompilerServices;
using System.Text;

namespace Traps;

/// <summary>Traps has code that a recorder gets wrong easily.</summary>
public static unsafe partial class Traps
{
    // ---- exceptions

    static int tries;
    static int Flaky() => ++tries < 3 ? throw new IOException("try " + tries) : tries;

    public static int Retry()
    {
        tries = 0;
        while (true)
        {
            try
            {
                return Flaky();
            }
            catch (IOException)
            {
                tries += 0;
            }
        }
    }

    static readonly Exception shared = new InvalidOperationException("shared");
    static int Shared(int n) => n < 2 ? throw shared : n;

    public static int SharedThrow()
    {
        var sum = 0;
        for (var i = 0; i < 3; i++)
        {
            try { sum += Shared(i); }
            catch (InvalidOperationException) { sum += 10; }
        }
        return sum;
    }

    static void Inner() => throw new ArgumentException("inner");
    static void Rethrows()
    {
        try
        {
            Inner();
        }
        catch (ArgumentException)
        {
            Say("again");
            throw;
        }
    }
    static void Wraps()
    {
        try { Rethrows(); }
        catch (Exception e) { throw new InvalidOperationException("outer", e); }
    }
    public static string Thrown()
    {
        try { Wraps(); }
        catch (InvalidOperationException e) when (Matches(e)) { return e.InnerException!.Message; }
        return "none";
    }
    static bool Matches(Exception e) => e.InnerException != null;
    static void Say(string s) { }

    // ---- constructors

    public class Base
    {
        protected readonly int size;
        readonly int twice = Twice(1);
        public Base(int n) { size = n; Hook(); }
        protected virtual void Hook() { }
        static int Twice(int n) => n * 2;
    }
    public class Derived : Base
    {
        readonly string name = Name("d");
        int hooks;
        public Derived(int n) : base(Checked(n)) { hooks++; }
        public Derived() : this(7) { }
        protected override void Hook() { hooks = 5; }
        static int Checked(int n) => n < 0 ? throw new ArgumentOutOfRangeException(nameof(n)) : n;
        static string Name(string s) => s + "!";
        public int Sum() => hooks + size + name.Length;
    }
    public static int Builds()
    {
        try { new Derived(-1); }
        catch (ArgumentOutOfRangeException) { }
        return new Derived().Sum();
    }

    // ---- several functions in a line

    static int Pick(Func<int, Func<int, int>> f, int n) => f(n)(1);
    public static int OneLine() => Pick(a => b => a + b, 3) + Pick(a => b => a * b, 4);

    // ---- types that can't be in a delegate or a generic

    static ref int Largest(int[] all)
    {
        ref var best = ref all[0];
        for (var i = 1; i < all.Length; i++)
        {
            if (all[i] > best) best = ref all[i];
        }
        return ref best;
    }
    static ReadOnlySpan<char> Word(ReadOnlySpan<char> s)
    {
        var at = s.IndexOf(' ');
        return at < 0 ? s : s[..at];
    }
    static int* First(int* p) => p;
    ref struct Reader(ReadOnlySpan<byte> all)
    {
        readonly ReadOnlySpan<byte> all = all;
        int at;
        public bool Next(out byte b)
        {
            b = at < all.Length ? all[at] : (byte)0;
            return at++ < all.Length;
        }
    }
    public static int Refs()
    {
        int[] all = [3, 9, 4];
        Largest(all) = 1;
        var n = Word("two words").Length;
        fixed (int* p = all) n += *First(p);
        var r = new Reader([1, 2]);
        while (r.Next(out var b)) n += b;
        Span<int> some = stackalloc int[2];
        some[0] = n;
        return some[0] + all[1];
    }

    // ---- code that reads itself

    static string Text(int n, [CallerArgumentExpression(nameof(n))] string s = "", [CallerLineNumber] int line = 0, [CallerMemberName] string who = "") => s + who + (line > 0);
    static int One() => 1;
    public static string Reads()
    {
        Expression<Func<int, int>> e = x => x + 1;
        return Text(One() + 2) + e + e.Compile()(1);
    }
    static string Where() => new StackTrace().GetFrame(0)!.GetMethod()!.Name + new StackFrame(true).GetFileLineNumber();
    public static string Stack() => Where();

    // ---- dynamic, generics, interfaces, operators

    static T Same<T>(T x) => x;
    static object Same(object x, int n) => n;
    interface IShape { int Area() => 1; static abstract IShape Make(int n); }
    readonly record struct Square(int N) : IShape
    {
        public int Area() => N * N;
        public static IShape Make(int n) => new Square(n);
        public static Square operator +(Square a, Square b) => new(a.N + b.N);
        public static implicit operator int(Square s) => s.N;
    }
    static IShape Made<T>(int n) where T : IShape => T.Make(n);
    public static int Kinds()
    {
        dynamic d = 4;
        int a = Same(d);
        dynamic bag = new ExpandoObject();
        bag.N = 2;
        a += bag.N;
        a += Made<Square>(3).Area();
        a += new Square(1) + new Square(2);
        a += (int)Same("x", 5);
        return a;
    }

    private static partial int Half(int n);
    private static partial int Half(int n) => n / 2;
    static int Later(int n) => Half(n);

    // ---- depth, size, number

    static int Deep(int n) => n == 0 ? 0 : 1 + Deep(n - 1);
    public static int Depth() => Deep(400);
    static int Tick(int n) => n + 1;
    public static int Many()
    {
        var n = 0;
        while (n < 3000) n = Tick(n);
        return n;
    }
    class Node { public Node? Next; public string Text = new('x', 5000); public byte[] Bytes = new byte[100_000]; public Dictionary<string, Node> By = []; }
    static int Size(Node n) => n.Bytes.Length;
    public static int Big()
    {
        var first = new Node();
        first.By["me"] = first;
        for (var i = 0; i < 1000; i++) first = new Node { Next = first, Bytes = first.Bytes };
        return Size(first);
    }

    // ---- initializers and patterns

    static readonly Lazy<int> lazy = new(() => throw new InvalidOperationException("nobody asked"));
    static IEnumerable<int> Endless() { for (var i = 0; ; i++) yield return i; }
    static int Unasked(Lazy<int> l, IEnumerable<int> all, IEnumerator<int> one) => 1;
    public static int Lazily() { using var one = Endless().GetEnumerator(); one.MoveNext(); return Unasked(lazy, Endless().Where(x => x > 3), one) + one.Current; }

    /// <summary>Late has static fields that .NET sets when the first of them is used.</summary>
    class Late { public int N = 1; public static readonly int Set = Order("static"); }
    static string order = "";
    static int Order(string s) { order += s + " "; return 1; }
    static void Shown(Late l) => Order("shown");
    public static string Lates() { Shown(new Late()); Order("then"); return order + Late.Set; }

    static string Grade(int n)
    {
        switch (n)
        {
            case < 0:
                return "bad";
            case 0:
            case 1:
                goto case 2;
            case 2:
                return "low";
            case var x when x % 2 == 0 && x > 5:
                return "even";
            default:
                return "odd";
        }
    }
    public static string Grades()
    {
        var b = new StringBuilder();
        foreach (var n in (int[])[-1, 1, 8, 3]) b.Append(Grade(n)).Append(' ');
        return b.ToString();
    }
}
