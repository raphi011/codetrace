namespace Kits;

/// <summary>What every adapter has to get right. codetrace adapter test compares a recording with the comments.</summary>
class Kit
{
    // record: -pkg Kit -run KitTest.All -redact ^(Token|BreakToken)$

    public async Task All()
    {
        Early(1);
        Branch(2);
        Taken(3);
        Skipped(1);
        Breaks(2);
        try { Cut(); }
        catch (InvalidOperationException) { Tail(); }
        Loop();
        Nested();
        Down(3);
        Closures();
        Caught();
        Chosen(1);
        Wide();
        Swallowed();
        Cleanup();
        Drains();
        Tasks();
        await Fetch();
        Values(new Order("A-1", [1, 2]), null);
        Objects();
        Guarded();
        for (var i = 0; i < 1500; i++) Tiny(i);
    }

    // scenario: early return
    string Early(int n)
    {
        if (n > 0)
        {
            return "early"; // want: yes
        }
        return "late"; // want: no
    }

    // scenario: branches
    string Branch(int n) // want: calls=1; n=2; returns="two"
    {
        switch (n)
        {
            case 1:
                return "one"; // want: no
            case 2:
                return "two"; // want: yes
            default:
                return "more"; // want: no
        }
    }

    int Taken(int n) // want: calls=1; returns=2
    {
        if (n == 1) {
            return 1; // want: no
        } else if (Tail() == 1) { // want: yes; makes=Kit.Tail
            return 2; // want: yes
        } else if (Tail() == 2) { // want: no
            return 3; // want: no
        }
        return 4; // want: no
    }
    int Skipped(int n) // want: calls=1; returns=4
    {
        if (n == 1) {
            Tail(); // want: yes
        } else if (Tail() == 1) { // want: no
            Tail(); // want: no
        }
        try {
            Tail(); // want: yes
        } catch (InvalidOperationException) { // want: no
            Tail(); // want: no
        }
        return 4; // want: yes
    }
    void Cut() // want: calls=1; throws="InvalidOperationException: cut"
    {
        for (var i = 0; i < 2; i++)
        {
            try
            {
                if (Tail() == 1)
                {
                    continue; // want: yes
                }
                Tail(); // want: no
            }
            finally
            {
                if (Tail() == 1) throw new InvalidOperationException("cut"); // want: yes
            }
        }
    }
    int Breaks(int n) // want: calls=1; returns=2
    {
        switch (n)
        {
            case 1:
                break; // want: no
            case 2:
                if (Tail() == 2)
                {
                    n = 7; // want: no
                }
                break; // want: yes
            default:
                n = 8; // want: no
                break;
        }
        return n; // want: yes
    }

    // scenario: loop rounds
    int Loop() // want: returns=1
    {
        var sum = 0;
        for (var i = 0; i < 9; i++) // want: rounds=4
        {
            if (i == 0) // want: each
            {
                continue;
            }
            if (i == 3)
            {
                break; // want: yes
            }
            if (sum == 0)
            {
                sum += i; // want: yes
            }
        }
        for (var i = 0;
             i < 3; // want: yes
             i++)
        {
            sum += 0;
        }
        var n = 0;
        do
        {
            n++;
        } while (n
            < 3); // want: each
        do
        {
            if (n++ == 4)
            {
                continue; // want: yes
            }
            Tail();
        } while (Tail() + n < 7); // want: each; makes=Kit.Tail
        for (var i = 0; i < 2; i++)
        {
            if (Tail() == 2)
            {
                continue; // want: no
            }
        }
        return sum; // want: yes
    }

    // scenario: nested loops
    int Nested()
    {
        var n = 0;
        for (var i = 0; i < 3; i++) // want: rounds=3
        {
            foreach (var j in Enumerable.Range(0, i)) // want: rounds=3
            {
                n++; // want: n=3
            }
        }
        return n;
    }

    // scenario: recursion
    int Down(int n) // want: calls=4; returns=0; returns=3
    {
        if (n == 0)
        {
            return 0; // want: yes
        }
        return Down(n - 1) + 1; // want: yes; makes=Kit.Down
    }

    // scenario: closures
    int Closures() // want: calls=1; returns=5
    {
        var b = 1; // want: b=1
        Func<int, int> add = x => // want: calls=2; under=Kit.Closures; x=2; returns=3
        {
            return x + b; // want: yes
        };
        return add(1) + add(2); // want: makes=Kit.Closures.lambda1
    }

    // scenario: thrown
    int Thrown() // want: throws="IOException: broken"
    {
        Broken(); // want: left
        return Tail(); // want: no
    }
    void Broken() // want: throws="IOException: broken"; under=Kit.Thrown
    {
        if (Tail() == 1)
        {
            throw new IOException("broken"); // want: left
        }
        Tail(); // want: no
    }
    int Tail() => 1;

    // scenario: caught
    string Caught() // want: returns="caught"
    {
        try
        {
            Thrown();
            return "not"; // want: no
        }
        catch (IOException)
        {
            return "caught"; // want: yes
        }
    }

    int Chosen(object o)
    {
        try
        {
            return o == null
                ? Tail() // want: no
                : ((string)o).Length + // want: yes
                  Tail(); // want: no
        }
        catch (InvalidCastException)
        {
            return 5; // want: yes
        }
    }

    int Wide()
    {
        try
        {
            return Both(Tail(), // want: yes
                Tail()) + // want: yes; makes=Kit.Tail
                Tail(); // want: no
        }
        catch (InvalidOperationException)
        {
            return 5; // want: yes
        }
    }
    int Both(int a, int b) => throw new InvalidOperationException("both");

    // scenario: swallowed by a library
    string Swallowed()
    {
        var task = new Task<int>(Loud()); // want: yes
        task.RunSynchronously(); // want: yes
        var s = task.IsFaulted + "."; // want: s="True."
        return s; // want: yes
    }
    Func<int> Loud()
    {
        return () => // want: throws="InvalidOperationException: loud"; under=Kit.Swallowed
        {
            throw new InvalidOperationException("loud"); // want: left
        };
    }

    // scenario: cleanup
    int Cleanup()
    {
        var n = 0;
        try
        {
            try
            {
                Thrown(); // want: yes
                n = 5; // want: no
            }
            finally
            {
                n++; // want: n=1
            }
        }
        catch (IOException)
        {
            n++; // want: n=2
        }
        return n; // want: yes
    }

    int Drains()
    {
        try
        {
            foreach (var x in Ends()) Tail(); // want: yes
            return 0; // want: no
        }
        catch (IOException)
        {
            return 1; // want: yes
        }
    }
    IEnumerable<int> Ends() // want: calls=1; throws="IOException: broken"
    {
        try
        {
            yield return 1; // want: yes
            yield break;
        }
        finally
        {
            Thrown(); // want: left
            Tail(); // want: no
        }
    }

    // scenario: tasks
    void Tasks()
    {
        var all = new List<Thread>();
        for (var i = 0; i < 2; i++)
        {
            var n = i;
            var t = new Thread(() => // want: task; calls=2; under=Kit.Tasks
            {
                Part(n); // want: yes
            });
            t.Start();
            all.Add(t);
        }
        foreach (var t in all) t.Join(); // want: yes
    }
    int Part(int n) => n * 2; // want: calls=2; under=Kit.Tasks.lambda1; returns=2

    // scenario: async
    async Task<int> Fetch() // want: calls=1; returns=3
    {
        var got = await Later(1); // want: waits; got=2; makes=Kit.Later
        return After(got); // want: yes; makes=Kit.After
    }
    async Task<int> Later(int n) // want: calls=1; under=Kit.Fetch; returns=2
    {
        await Task.Delay(20); // want: waits
        return After(n); // want: yes; makes=Kit.After
    }
    int After(int n) => n + 1; // want: calls=2

    // without: loop in an expression: a query calls a function for each element

    class Order(string id, List<int> rows)
    {
        public readonly string Id = id;
        public readonly List<int> Rows = rows;
    }

    // scenario: values
    Dictionary<string, int>? Values(Order o, Order? none) // want: o={Id: "A-1", Rows: [1, 2]}; none=null; returns=map{"rows": 2}
    {
        var rows = o.Rows.Count; // want: rows=2
        var text = "a \"b\"\n"; // want: text="a \"b\"\n"
        var ok = text != o.Id; // want: ok=true
        return ok && none == null ? new() { ["rows"] = rows } : null;
    }

    // scenario: objects
    class Parcel
    {
        public string State = "new";
        public override bool Equals(object? o) => throw new InvalidOperationException("nobody may ask");
        public override int GetHashCode() => throw new InvalidOperationException("nobody may ask");
    }
    void Objects()
    {
        Parcel a = new(), b = new();
        Alias(a, a);
        Apart(a, b);
        a.State = "sent";
        Apart(a, b);
    }
    void Alias(Parcel p, Parcel q) { } // want: same=p,q
    void Apart(Parcel p, Parcel q) { } // want: other=p,q; between=State="sent"

    // scenario: redaction
    string Token() // want: returns=‹redacted›
    {
        return "kit".ToUpperInvariant() + "-SECRET"; // want: secret=KIT-+SECRET
    }
    void BreakToken() // want: throws="InvalidOperationException: ‹redacted›"
    {
        try
        {
            Inner();
        }
        catch (ArgumentException e)
        {
            throw new InvalidOperationException(e.Message, e);
        }
    }
    void Inner() => throw new ArgumentException("kit".ToUpperInvariant() + "-SECRET"); // want: throws="ArgumentException: ‹redacted›"
    void Through() => BreakToken(); // want: throws="InvalidOperationException: ‹redacted›"
    int Guarded()
    {
        try
        {
            if (Token().Length > 0)
            {
                Through();
            }
            return 0;
        }
        catch (InvalidOperationException e)
        {
            Exception seen = e; // want: seen="InvalidOperationException: ‹redacted›"
            return seen == null ? 2 : 1; // want: yes
        }
    }

    // scenario: call limits
    int Tiny(int n) => n + 1; // want: calls=1500; recorded=1000

    // record: -pkg Kit -run KitTest.Slow -timeout 10s

    // scenario: timeout
    public void Slow() // want: late; calls=1
    {
        Stuck(); // want: yes
        Part(1); // want: no
    }
    void Stuck()
    {
        Part(1); // want: yes
        Thread.Sleep(300_000);
        Part(2); // want: unknown
    }

    // record: -pkg Kit -run KitTest.Exits

    // scenario: process exit
    public void Exits()
    {
        for (var i = 0; i < 1500; i++) Counts(i);
        Leave();
        Counts(0); // want: no
    }
    int Counts(int n) => n; // want: calls=1500; recorded=1000
    void Leave() => Environment.Exit(3);

    // record: -pkg Kit -run KitTest.Names -redact \WToken|\bpin\b|^key$|\dcode|^x.y$

    // scenario: names to redact
    public int Names()
    {
        var m = new SortedDictionary<string, int>(StringComparer.Ordinal) { ["étoken"] = 1, ["épin"] = 2, ["KEY"] = 3, ["3code"] = 4, ["key\n"] = 5, ["٣code"] = 6, ["x😀y"] = 7 }; // want: m=map{"3code": ‹redacted›, "KEY": ‹redacted›, "key\n": 5, "x😀y": ‹redacted›, "épin": ‹redacted›, "étoken": ‹redacted›, "٣code": 6}
        return m.Count;
    }

    // record: -pkg Kit -run KitTest.Fails

    // scenario: failed test
    public int Failing() => 1; // want: test=failed; returns=1

    // record: -pkg Kit -run KitTest.Speed

    // scenario: speed
    public int Busy() // want: fast; returns=4754000
    {
        var sum = 0;
        for (var n = 0; n < 2000; n++) sum += Row(n);
        return sum;
    }
    int Row(int n) // want: calls=2000; recorded=1000
    {
        var sum = 0;
        var rounds = n < 1000 ? 2 : 98;
        for (var i = 0; i < rounds; i++) sum += Step(i);
        return sum;
    }
    int Step(int n) => n; // want: calls=100000; recorded=1000
}
