#if NET
using System;
using System.Collections.Generic;
using System.Globalization;
using System.Linq;
using System.Runtime.CompilerServices;
using System.Threading;
using System.Threading.Tasks;

namespace Shop;

public enum State { Open, Paid }

public record Line(string Sku, int Count, decimal Price)
{
    public decimal Total => Price * Count;
}

public sealed class OutOfStock(string sku) : Exception(sku + " is gone")
{
    public string Sku { get; } = sku;
}

public class Order
{
    public static int Printed;
    readonly List<Line> lines = [];
    readonly string cardToken;
    readonly Order self;
    public State State { get; private set; } = State.Open;
    public Guid Id { get; init; }
    public IReadOnlyList<Line> Lines => lines;
    public decimal this[string sku] => lines.First(l => l.Sku == sku).Price;

    public Order(string cardToken)
    {
        this.cardToken = cardToken;
        self = this;
    }

    public Order Add(string sku, int count, decimal price) => Add(new Line(sku, count, price));

    public Order Add(Line line)
    {
        lines.Add(line);
        return this;
    }

    public void Pay() => State = State.Paid;

    /// <summary>A recording must never let it print itself.</summary>
    public override string ToString()
    {
        Printed++;
        return cardToken + self.State;
    }
}

public static class Checkout
{
    static readonly Dictionary<string, int> stock;

    static Checkout()
    {
        stock = new() { ["pen"] = 5, ["ink"] = 0 };
    }

    /// <summary>Discount has a branch that doesn't run, and a line with two ways through.</summary>
    public static decimal Discount(decimal total, bool member)
    {
        if (!member) return 0;
        decimal rate;
        if (total > 100)
        {
            // only for large orders
            rate = 0.10m;
        }
        else
        {
            rate = 0.05m;
        }
        return total * rate;
    }

    public static decimal Total(IEnumerable<Line> lines)
    {
        decimal sum = 0;
        foreach (var line in lines)
        {
            if (line.Count > 3)
            {
                continue;
            }
            sum += line.Total;
        }
        for (int i = 0; i < 2; i++)
        {
            var twice = i * 2;
            sum += twice;
        }
        var left = 2;
        while (left > 0)
        {
            left--;
        }
        do left++; while (left < 2);
        return sum;
    }

    static void Reserve(string sku)
    {
        if (!stock.TryGetValue(sku, out var have) || have == 0)
        {
            throw new OutOfStock(sku);
        }
    }

    /// <summary>ReserveAll catches what one of the project's functions threw, and what .NET did.</summary>
    static int ReserveAll(IEnumerable<Line> lines)
    {
        var failed = 0;
        foreach (var line in lines)
        {
            try
            {
                Reserve(line.Sku);
                failed += 0;
            }
            catch (OutOfStock e) when (e.Sku != "")
            {
                failed++;
            }
            finally
            {
                Note(line.Sku);
            }
        }
        try
        {
            int.Parse("x", CultureInfo.InvariantCulture);
            failed = 100;
        }
        catch (FormatException)
        {
            failed += 10;
        }
        return failed;
    }

    static void Note(string text) { }

    public static string Kind(object o) => o switch
    {
        int and > 3 => "big",
        int => "small",
        Line { Count: > 1, Sku: var s } => s,
        _ => Convert.ToString(o, CultureInfo.InvariantCulture)!,
    };

    static List<string> Skus(Order order, string prefix) => order.Lines
        .Where(l => l.Count > 0)
        .Select(l =>
        {
            var s = prefix + l.Sku;
            return s;
        })
        .ToList();

    static int Work(int n) => n * 10;

    static async Task<int> Fetch(int n)
    {
        await Task.Delay(5);
        var m = Work(n);
        await Task.Yield();
        return m + 1;
    }

    static async Task<int> Parallel(Order order)
    {
        var a = Task.Run(() => Work(1));
        var b = Fetch(2);
        var seen = 0;
        var t = new Thread(() => seen = Work(4));
        t.Start();
        t.Join();
        var all = await Task.WhenAll(Fetch(5), Fetch(6)).ConfigureAwait(false);
        return await a + await b + seen + all.Sum();
    }

    /// <summary>Countdown gives values one by one.</summary>
    public static IEnumerable<int> Countdown(int from)
    {
        try
        {
            while (from > 0) yield return from--;
        }
        finally
        {
            Note("done");
        }
    }

    public static async IAsyncEnumerable<string> Watch(int n, [EnumeratorCancellation] CancellationToken stop = default)
    {
        for (var i = 0; i < n; i++)
        {
            await Task.Delay(1, stop);
            yield return "tick " + i;
        }
    }

    static R Twice<T, R>(T value, Func<T, R> f)
    {
        f(value);
        return f(value);
    }

    static int Digits(ReadOnlySpan<char> text, ref int seen, out bool any)
    {
        any = false;
        foreach (var c in text)
        {
            if (!char.IsDigit(c)) continue;
            any = true;
            seen++;
        }
        return seen;
    }

    /// <summary>Pay changes the order it was given.</summary>
    public static async Task<decimal> Pay(Order order, bool member)
    {
        var sum = Total(order.Lines);
        var off = Discount(sum, member);
        var failed = ReserveAll(order.Lines);
        var skus = Skus(order, "s-");
        var n = await Parallel(order);
        var k = Twice((object)n, Kind);
        var seen = 1;
        var digits = Digits("a1b22", ref seen, out var any);
        foreach (var x in Countdown(3))
        {
            if (x == 2) break;
        }
        var ticks = new List<string>();
        await foreach (var x in Watch(2)) ticks.Add(x);
        int Sum(int a, int b) => a + b + failed;
        var (p, q) = (Sum(1, 2), digits);
        order.Pay();
        return sum - off;
    }
}
#endif
