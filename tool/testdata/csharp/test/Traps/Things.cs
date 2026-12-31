using Xunit;

namespace Traps;

/// <summary>What makes the history of an object wrong if a recorder isn't careful.</summary>
public class ThingsTest
{
    class Item
    {
        public string Status = "new";
        public int Total;
        public List<Item> Items = new();
        public override bool Equals(object? o) => throw new InvalidOperationException("nobody may ask");
        public override int GetHashCode() => throw new InvalidOperationException("nobody may ask");
    }
    struct Point { public int X; public Item? Of; }
    record struct Pair(int A, int B);

    static void Seen(Item o) { }
    static void Both(Item p, Item q) { }
    static void Copied(Point p, Pair q, object boxed) { }

    [Fact]
    public void Life()
    {
        Item a = new(), b = new();
        Both(a, b);
        a.Status = "paid";
        a.Items.Add(b);
        Both(a, b);
        Both(a, a);
    }

    [Fact]
    public void Structs()
    {
        var p = new Point { X = 1, Of = new Item() };
        Copied(p, new Pair(1, 2), p);
        p.X = 2;
        p.Of.Status = "in a struct";
        Copied(p, new Pair(1, 2), p);
    }

    static Item Change()
    {
        var o = new Item();
        try { return o; }
        finally { o.Status = "finally"; }
    }
    [Fact]
    public void Finals() => Seen(Change());

    [Fact]
    public void Reuse()
    {
        for (var i = 0; i < 200; i++)
        {
            var o = new Item();
            Seen(o);
            o.Total = i + 1;
            Seen(o);
            if (i % 50 == 0) GC.Collect();
        }
    }

    static void Add(Item o)
    {
        lock (o)
        {
            o.Total++;
            Seen(o);
        }
    }
    [Fact]
    public void Together()
    {
        var o = new Item();
        var ts = Enumerable.Range(0, 4).Select(_ => new Thread(() => { for (var k = 0; k < 20; k++) Add(o); })).ToList();
        ts.ForEach(t => t.Start());
        ts.ForEach(t => t.Join());
        Assert.Equal(80, o.Total);
    }

    // ---- equal neighbours are written once, and are still different objects

    class Part { public string Name = "a part like any other"; public int N = 1; }
    class Box { public List<Part> Parts = new(); public string State = "new"; }
    static void Open(Box b) { }

    [Fact]
    public void Equal()
    {
        var b = new Box();
        for (var i = 0; i < 100; i++) b.Parts.Add(new Part());
        Open(b);
        b.Parts[30].N = 2;
        Open(b);
        b.State = "shut";
        Open(b);
    }

    // ---- two fields with one name

    class Base { private int id = 1; public int First() => id; }
    class Child : Base { private int id = 2; public string Name = "a"; public int Own() => id; }
    static void Look(Child c) { }

    [Fact]
    public void Shadow()
    {
        var c = new Child();
        Look(c);
        c.Name = "b";
        Look(c);
    }

    // ---- a name with brackets

    class Case<T> { public T? Of; public int N; }
    static void Peek(object o) { }

    [Fact]
    public void Generic()
    {
        var c = new Case<int[]> { Of = new[] { 1 } };
        Peek(c);
        c.N = 2;
        Peek(new Dictionary<string, object> { ["a"] = c, ["b"] = new Case<Case<string>>() });
    }
}
