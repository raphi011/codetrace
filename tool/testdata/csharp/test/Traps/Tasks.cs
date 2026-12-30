using System.Collections.Concurrent;

namespace Traps;

/// <summary>Tasks has code that goes on elsewhere.</summary>
public static class Tasks
{
    static async Task<int> Fails(int n)
    {
        await Task.Yield();
        if (n > 0) throw new InvalidOperationException("no " + n);
        return n;
    }
    static async Task<int> Direct(int n) => n > 0 ? throw new InvalidOperationException("at once") : n;
    public static async Task<string> Errors()
    {
        var s = "";
        try
        {
            await Fails(1);
            s += "never";
        }
        catch (InvalidOperationException e) { s += e.Message; }
        var t = Direct(1); // nothing is thrown here
        s += ", ";
        try { await t; }
        catch (InvalidOperationException e) { s += e.Message; }
        return s;
    }

    static int Work(int n) => n * n;
    static async Task<int> Job(int n)
    {
        await Task.Delay(1);
        return Work(n);
    }
    public static async Task<int> Fans()
    {
        var all = new ConcurrentBag<int>();
        Parallel.For(0, 8, i => all.Add(Work(i)));
        await Parallel.ForEachAsync(Enumerable.Range(0, 4), async (i, _) => all.Add(await Job(i)));
        var linq = Enumerable.Range(0, 10).AsParallel().Select(Work).Sum();
        return all.Sum() + linq;
    }

    static readonly AsyncLocal<int> local = new();
    static async Task Sets() { local.Value = 5; await Task.Yield(); }
    /// <summary>Flows would show a recorder that changes the context.</summary>
    public static async Task<int> Flows()
    {
        local.Value = 1;
        await Sets();
        return local.Value;
    }

    static async Task Never(CancellationToken stop)
    {
        try { await Task.Delay(-1, stop); }
        finally { Work(1); }
    }
    public static async Task<string> Cancels()
    {
        using var c = new CancellationTokenSource();
        var t = Never(c.Token);
        c.Cancel();
        try { await t; }
        catch (OperationCanceledException) { return "cancelled"; }
        return "done";
    }

    sealed class Door(List<string> log, string name) : IAsyncDisposable, IDisposable
    {
        public async ValueTask DisposeAsync() { await Task.Yield(); log.Add(name + " later"); }
        public void Dispose() => log.Add(name);
    }
    static async IAsyncEnumerable<int> Steps(int n)
    {
        for (var i = 0; i < n; i++)
        {
            await Task.Yield();
            yield return i;
        }
    }
    public static async Task<string> Closes()
    {
        var log = new List<string>();
        await using var a = new Door(log, "a");
        await using (new Door(log, "b"))
        {
            using var c = new Door(log, "c");
            await foreach (var i in Steps(3))
            {
                if (i == 1) break;
            }
        }
        return string.Join(",", log);
    }

    static readonly object gate = new();
    static int Locked(int n) { lock (gate) return n; }
    public static int Threads()
    {
        var sum = 0;
        lock (gate)
        {
            var t = new Thread(() => Interlocked.Add(ref sum, Locked(3)));
            t.Start();
            sum += Locked(1);
            Monitor.Wait(gate, 20);
            t.Join(1);
        }
        SpinWait.SpinUntil(() => Volatile.Read(ref sum) == 4);
        return sum;
    }
}
