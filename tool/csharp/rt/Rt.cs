using System;
using System.Collections.Generic;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.IO.MemoryMappedFiles;
using System.Reflection;
using System.Runtime.CompilerServices;
using System.Text;
using System.Text.RegularExpressions;
using System.Threading;

[assembly: AssemblyVersion("1.0.0.0")]
[assembly: AssemblyTitle("codetrace, the recorder of C#")]

namespace Codetrace
{
    /// <summary>Frame is a call that is going on. L is where it is: the line, and above bit 20 the column. Ok tells that it leaves a try in good order.</summary>
    [EditorBrowsable(EditorBrowsableState.Never)]
    public sealed class Frame
    {
        public int L { get => at; set { at = Got = value; Dim = 0; } }
        internal int Got; // the last place that ran, which in an expression over several lines can be below the call that L is at
        internal int Dim; // the end of a statement of which not each line tells whether it ran, or 0
        internal int Asks; // where it was before one of its filters asked, or 0
        int at;
        /// <summary>To goes to a place in the same statement.</summary>
        internal void To(int to, int got)
        {
            at = to;
            if ((got & 0xFFFFF) > (Got & 0xFFFFF)) Got = got;
        }
        internal void Asked() { if (Asks > 0) at = Asks; Asks = 0; }
        public Spot Spot { get => new Spot { L = at, Got = Got, Dim = Dim }; set { at = value.L; Got = value.Got; Dim = value.Dim; } }
        public bool Ok, Disposed;
        internal int Id, Flags, Fork, Forked, Site, Tok, Hang;
        internal bool Dead, Quiet, Hush, Task, Parked, Resumed, Ended, Pre;
        internal string In = "", Result, Fail;
        internal object Value; // the result itself, if it has objects with numbers, until the call is over
        internal string[] Outs;
        internal long Q;
        internal Root Root;
        internal Frame Owner; // the closest recorded call that made it, or itself
        internal Dictionary<long, int> Rest; // what it made that is only counted: by function and where, the cell with the count
        internal Stack S;
        internal Context Cx, Prev; // Cx is that of the caller if that is only counted, too
        internal WeakReference Before; // the exception that was the last one when it started
        /// <summary>On tells whether its values are wanted.</summary>
        public bool On => !Quiet && !Root.Over;
        internal bool Async => (Flags & 1) != 0;
        internal bool Iterator => (Flags & 2) != 0;
        internal bool Ctor => (Flags & 4) != 0;
        internal bool Secret => (Flags & 8) != 0;
    }

    /// <summary>Spot is where a call was before a finally.</summary>
    public struct Spot { internal int L, Got, Dim; }
    /// <summary>Context flows to where .NET lets work go on: the call that started it, and the number of the place where it did.</summary>
    internal sealed class Context { internal Frame F; internal int Tok; }
    internal sealed class Root { internal bool Apart, Over; internal long Q; internal readonly Dictionary<int, int> Kept = new Dictionary<int, int>(); }
    /// <summary>Stack is what a thread is in. A filter (catch … when) runs while the calls that threw are still there, so it has one of its own, Under is the real one, and Owner the call with the filter.</summary>
    internal sealed class Stack
    {
        internal int G, Tok;
        internal bool Busy, Walk; // Walk: what is called next may come from a constructor before its body
        internal readonly List<Frame> L = new List<Frame>();
        internal Frame Top => L.Count == 0 ? null : L[L.Count - 1];
        internal WeakReference Last; // exception, weak as it isn't ours to keep
        internal Stack Under;
        internal Frame Owner;
    }
    /// <summary>Cells are numbers in a file. What is written there stays when the process is killed.</summary>
    internal sealed unsafe class Cells
    {
        const int Bits = 18; // of a part, which is a megabyte
        readonly string path;
        readonly List<object> held = new List<object>();
        FileStream file;
        int*[] parts = new int*[0];
        internal Cells(string path) { this.path = path; }

        internal void Up(int i)
        {
            var p = parts;
            var k = i >> Bits;
            Interlocked.Increment(ref *((k < p.Length ? p[k] : Grow(k)) + (i & (1 << Bits) - 1)));
        }
        int* Grow(int k)
        {
            try { return Map(k); }
            catch (Exception e)
            {
                Rt.Fault(e);
                lock (held)
                {
                    while (parts.Length <= k)
                    {
                        var all = new int*[parts.Length + 1];
                        for (var i = 0; i < parts.Length; i++) all[i] = parts[i];
                        all[parts.Length] = (int*)System.Runtime.InteropServices.Marshal.AllocHGlobal(1 << Bits + 2); // nobody reads it
                        parts = all;
                    }
                    return parts[k];
                }
            }
        }
        int* Map(int k)
        {
            lock (held)
            {
                if (file == null) file = new FileStream(path, FileMode.Create, FileAccess.ReadWrite, FileShare.ReadWrite | FileShare.Delete);
                while (parts.Length <= k)
                {
                    long from = (long)parts.Length << Bits + 2, size = 1 << Bits + 2;
                    file.SetLength(from + size);
                    var m = MemoryMappedFile.CreateFromFile(file, null, from + size, MemoryMappedFileAccess.ReadWrite, HandleInheritability.None, true);
                    var v = m.CreateViewAccessor(from, size);
                    byte* p = null;
                    v.SafeMemoryMappedViewHandle.AcquirePointer(ref p);
                    held.Add(m);
                    held.Add(v);
                    var all = new int*[parts.Length + 1];
                    for (var i = 0; i < parts.Length; i++) all[i] = parts[i];
                    all[parts.Length] = (int*)(p + v.PointerOffset);
                    parts = all;
                }
                return parts[k];
            }
        }
    }
    internal sealed class Made { internal int Id, Line, Flags, Got, Dim; }
    internal sealed class Text { internal readonly string S; internal Text(string s) { S = s; } }

    /// <summary>
    /// Rt logs what the changed code does. It never throws into the traced code and never calls it.
    /// Values are printed before the lock is taken; what happened, and in which order, is decided under it.
    /// </summary>
    [EditorBrowsable(EditorBrowsableState.Never), DebuggerNonUserCode]
    public static class Rt
    {
        /// <summary>How many calls of one function are recorded in each call from outside, which a test is. Later ones are only counted, and so is all that they call.</summary>
        static readonly int Calls;
        const int Line = (1 << 20) - 1;
        const long Limit = 500L << 20, Much = 40L << 20;

        public static readonly object Same = new object(), Secret = new Text(Dump.Redacted);
        static readonly Frame dead = new Frame { Dead = true, Quiet = true };
        static readonly Frame over = new Frame { Dead = true, Quiet = true }; // stands for all calls of which only the lines count
        static readonly object log = new object();
        static readonly AsyncLocal<Context> context = new AsyncLocal<Context>();
        [ThreadStatic] static Stack stack;
        static readonly string dir;
        internal static readonly Regex Redact;
        static volatile bool on;
        static int threads, toks;

        sealed class Count { internal int Kept, Tops; }
        static volatile Count[] counts = new Count[1024];
        /// <summary>What isn't recorded is counted in files, which hold it also when the process is killed: how often segments ran, functions were called from nowhere known, and what the o in the log stand for.</summary>
        static readonly Cells segs, loose, rest;

        static Rt()
        {
            try
            {
                var p = Environment.GetEnvironmentVariable("CODETRACE_CSHARP");
                if (string.IsNullOrEmpty(p) || !File.Exists(p)) return;
                foreach (var l in File.ReadAllLines(p))
                {
                    if (l.StartsWith("out=", StringComparison.Ordinal)) dir = l.Substring(4);
                    if (l.StartsWith("redact=", StringComparison.Ordinal) && l.Length > 7) Redact = new Regex(l.Substring(7));
                    if (l.StartsWith("calls=", StringComparison.Ordinal)) Calls = int.Parse(l.Substring(6));
                    if (l.StartsWith("objects=", StringComparison.Ordinal) && int.Parse(l.Substring(8)) is var most && most > 0) Things.Most = most;
                }
                if (dir == null) return;
                segs = new Cells(Path.Combine(dir, name + ".segs"));
                loose = new Cells(Path.Combine(dir, name + ".loose"));
                rest = new Cells(Path.Combine(dir, name + ".rest"));
                chosen = File.ReadAllText(p).Contains("\ntest=");
                AppDomain.CurrentDomain.FirstChanceException += (o, e) => { var s = stack; if (s != null && !s.Busy) s.Last = new WeakReference(e.Exception); };
                AppDomain.CurrentDomain.ProcessExit += (o, e) => Finish();
                AppDomain.CurrentDomain.UnhandledException += (o, e) => { if (e.IsTerminating) Finish(true); };
                if (Redact != null) Dump.Tuples(dir);
                on = true;
                // Since .NET 10 a process that is told to end does so without ProcessExit.
                var t = Type.GetType("System.Runtime.InteropServices.PosixSignalRegistration, System.Runtime.InteropServices") ?? typeof(object).Assembly.GetType("System.Runtime.InteropServices.PosixSignalRegistration");
                if (t == null || Path.DirectorySeparatorChar != '/') return;
                var m = t.GetMethod("Create");
                var p2 = m.GetParameters();
                var told = Delegate.CreateDelegate(p2[1].ParameterType, typeof(Rt).GetMethod("Told", BindingFlags.NonPublic | BindingFlags.Static).MakeGenericMethod(p2[1].ParameterType.GetGenericArguments()[0]));
                signal = m.Invoke(null, new[] { Enum.ToObject(p2[0].ParameterType, -4), told });
            }
            catch (Exception e) { Fault(e); }
        }

        static object signal; // or it is collected
        static void Told<TC>(TC context) => Finish();

        static Stack Now() => stack ?? (stack = new Stack { G = Interlocked.Increment(ref threads) });
        /// <summary>Now for something that a call does. A filter that threw never said that it is over.</summary>
        static Stack Now(Frame f)
        {
            var s = Now();
            while (s.Under != null && f.S != s && !f.Parked) stack = s = s.Under;
            return s;
        }

        // ---- values

        public static object T(string s) => new Text(s);
        public static object Chars(int n, string s) => new Text(Dump.Chars(s, n));
        public static object Items(int n, Array a) => new Text(Dump.Items(a, n));

        static string Print(object v, bool receiver, int most) => v is Text t ? t.S : Dump.Print(v, receiver, most);
        static int Most() => written < Much ? 0 : written < 2 * Much ? 300 : 60;

        /// <summary>Values prints several as JSON, without a comma before.</summary>
        static string[] Values(object[] v)
        {
            var s = new string[v.Length];
            for (var i = 0; i < v.Length; i++) s[i] = v[i] == Same ? null : Print(v[i], i == 0 && v.Length > 0, Most());
            return s;
        }

        // ---- calls

        /// <summary>Z is for calls that are only counted, which most calls of a test that does much are. It has to be fast. It gives null for all others.</summary>
        public static Frame Z(int id, int flags)
        {
            if (!on) return dead;
            var s = Now();
            if (s.Busy) return dead;
            var top = s.Top;
            var c = context.Value;
            var by = top ?? s.Owner ?? c?.F;
            if (by == null ? chosen && (flags & 32) == 0 && (apart > Apart || Of(id).Tops >= 50) : by.Root.Over) { s.Walk = false; return Over(id); }
            if (top == null || !top.Quiet || top.Pre || s.Walk || (flags & (1 | 2 | 64)) != 0 || c != null && c != top.Cx && c.F != top) return null;
            var f = new Frame { Id = id, Flags = flags, S = s, Prev = top.Prev, Cx = top.Cx, Root = top.Root, Quiet = true, Hush = top.Hush || (flags & 8) != 0, Owner = top.Owner, Before = s.Last };
            lock (log)
            {
                f.Root.Kept.TryGetValue(id, out var kept);
                f.Root.Kept[id] = kept + 1;
                Rest(s, f, -1 - top.Id);
            }
            s.L.Add(f);
            return f;
        }
        static Frame Over(int id)
        {
            loose.Up(id);
            return over;
        }

        [MethodImpl(MethodImplOptions.NoInlining)]
        public static Frame E(int id, int flags, object[] args = null)
        {
            if (!on) return dead;
            var s = Now();
            if (s.Busy) return dead;
            s.Busy = true;
            try
            {
                var top = s.Top;
                var by = top ?? s.Owner ?? context.Value?.F;
                var begun = top != null && top.Pre && top.Id == id; // its base came first
                var more = by != null && by.Quiet;
                if (!more && !begun && by != null) lock (log) more = by.Root.Kept.TryGetValue(id, out var k) && k >= Calls;
                var read = Volatile.Read(ref seq);
                var given = args == null || more ? new string[0] : Values(args);
                var walk = s.Walk;
                s.Walk = false;
                Walk w = null;
                List<Made> before = null;
                var self = (flags & 64) != 0 && args != null && args.Length > 0 ? args[0] : null;
                if (!begun && self != null) { before = Chain(self.GetType(), id, top); walk |= before == null; }
                string via = null;
                var wide = false;
                if (begun) { }
                else if (walk || !more) w = new Walk(flags, id, s.Top, s.Top != null, walk, self);
                else if (top != null && !top.Quiet)
                {
                    var at = new ValueTuple<int, int, int>(top.Id, top.L, id);
                    bool known;
                    lock (log) known = wides.TryGetValue(at, out wide);
                    if (!known)
                    {
                        w = new Walk(flags, id, s.Top, true, false, null);
                        lock (log) wides[at] = w.Wide;
                    }
                }
                if (w != null) { via = w.Via; wide = w.Wide; if (walk) before = w.Before; }
                lock (log)
                {
                    var f = s.Top;
                    if (begun)
                    {
                        f.Pre = false;
                        f.L = 0;
                        f.In = string.Join("\n", given);
                        if (f.On) { var b = new StringBuilder(",\"of\":").Append(f.Q); List(b, "in", Array.ConvertAll(given, Things.Plain), id); Log(s.G, "a", id, b); } // they stand where the call began, and were seen later
                        return f;
                    }
                    var first = true;
                    for (var i = (before?.Count ?? 0) - 1; i >= 0; i--, first = false) Before(s, before[i], first ? via : null);
                    return Enter(s, id, flags, given, first ? via : null, wide, read);
                }
            }
            catch (Exception e) { Fault(e); return dead; }
            finally { s.Busy = false; }
        }
        static readonly Dictionary<ValueTuple<int, int, int>, bool> wides = new Dictionary<ValueTuple<int, int, int>, bool>(); // of calls beyond the first ones, by caller, line and function

        /// <summary>Before is the start of a constructor whose base or initializers come before its body.</summary>
        static void Before(Stack s, Made m, string via)
        {
            var up = Enter(s, m.Id, m.Flags, null, via);
            if (up.Dead) return;
            up.Pre = true;
            up.L = m.Line;
            up.To(m.Line, m.Got);
            up.Dim = m.Dim;
        }
        /// <summary>I: something comes that runs before the body of a constructor, such as an initializer of a field. Only the stack knows whose.</summary>
        public static bool I()
        {
            if (!on) return true;
            var s = Now();
            if (!s.Busy && (s.Top == null || s.Top.On)) s.Walk = true;
            return true;
        }

        static readonly Dictionary<Type, Made[]> made = new Dictionary<Type, Made[]>();
        static Dictionary<string, Made> ctors;

        /// <summary>MadeBy gives the constructors of a type as they were written, null for those that aren't recorded.</summary>
        static Made[] MadeBy(Type t)
        {
            if (t.IsGenericType) t = t.GetGenericTypeDefinition();
            lock (made)
            {
                if (made.TryGetValue(t, out var l)) return l;
                if (ctors == null)
                {
                    ctors = new Dictionary<string, Made>();
                    foreach (var p in Directory.GetFiles(dir, "*.ctors"))
                        foreach (var x in File.ReadAllLines(p))
                        {
                            var v = x.Split('\t');
                            ctors[v[0]] = new Made { Id = int.Parse(v[1]), Line = int.Parse(v[2]), Flags = int.Parse(v[3]), Got = int.Parse(v[4]), Dim = int.Parse(v[5]) };
                        }
                }
                var all = t.GetConstructors(BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.DeclaredOnly);
                Array.Sort(all, (x, y) => x.MetadataToken.CompareTo(y.MetadataToken));
                string target = null;
                foreach (var a in t.Assembly.GetCustomAttributesData()) if (a.AttributeType.Name == "TargetFrameworkAttribute" && a.ConstructorArguments.Count > 0) target = a.ConstructorArguments[0].Value as string;
                l = new Made[all.Length];
                for (var i = 0; i < l.Length; i++) ctors.TryGetValue(t.Assembly.GetName().Name + "|" + target + "|" + t.FullName + "#" + i + "/" + l.Length, out l[i]);
                return made[t] = l;
            }
        }
        static Made MadeBy(MethodBase m)
        {
            var l = MadeBy(m.DeclaringType);
            foreach (var x in l) if (x != null)
            {
                var all = m.DeclaringType.GetConstructors(BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.DeclaredOnly);
                var n = 0;
                foreach (var y in all) if (y.MetadataToken < m.MetadataToken) n++;
                return n < l.Length ? l[n] : null;
            }
            return null;
        }

        /// <summary>Chain gives the constructors that are open around the one of a base, the closest first, or null if a type has several, so that only the stack knows.</summary>
        static List<Made> Chain(Type t, int id, Frame top)
        {
            var l = new List<Made>();
            for (; t != null; t = t.BaseType)
            {
                if (!Ours(t.Assembly)) continue;
                var m = MadeBy(t);
                if (Array.Exists(m, x => x != null && x.Id == id))
                {
                    if (Array.Exists(m, x => x != null && x.Id != id && (x.Flags & 128) != 0)) return null; // one that starts with another one
                    break;
                }
                if (m.Length > 1 && Array.Exists(m, x => x != null)) return null;
                if (m.Length == 1 && m[0] != null) l.Insert(0, m[0]);
            }
            if (t == null) return null;
            var k = top != null && top.Pre ? l.FindIndex(x => x.Id == top.Id) : -1;
            if (k >= 0) l.RemoveRange(k, l.Count - k);
            return l;
        }

        /// <summary>Fork gives the number of the parallel work that a call started at its line.</summary>
        static int Fork(Frame p)
        {
            if (p.Forked == p.L) return p.Fork;
            p.Forked = p.L;
            p.Fork = ++toks;
            Emit(p.S.G, p, "g", p.L & Line, new StringBuilder(",\"tok\":").Append(p.Fork));
            return p.Fork;
        }

        static Frame Enter(Stack s, int id, int flags, string[] given, string via, bool wide = false, long read = -1)
        {
            var top = s.Top;
            var c = context.Value;
            Frame by = top;
            var tok = 0;
            if (top == null && s.Owner != null) // in a filter
            {
                by = s.Owner;
                tok = by.Quiet || s.Tok == 0 ? -1 : s.Tok;
            }
            else if (c != null && c != top?.Cx && c.F != top)
            {
                var p = c.F;
                if (c.Tok != 0) { tok = p.Quiet ? -1 : c.Tok; by = p; }
                else if (top == null)
                {
                    if (p.Quiet) { tok = -1; by = p; }
                    else if (p.Parked && p.Hang > 0) { tok = p.Hang; by = p; }
                    else if (!p.Ended && !p.Parked && p.S != null && p.L > 0 && (p.S.Top == p || p.Forked == p.L && p.S.L.Contains(p)))
                    {
                        tok = Fork(p);
                        by = p;
                    }
                }
            }
            if (by != null && by.Root.Over) return Over(id);
            // Parallel.For and PLINQ also work on the thread that waits for them. The others have to find their caller all the same.
            if (wide && top != null && by == top && top.On && top.L > 0) Fork(top);
            var n = Of(id);
            var f = new Frame { Id = id, Flags = flags, S = s, Prev = c, Task = tok != 0, Before = s.Last };
            f.Cx = new Context { F = f };
            f.Root = by?.Root;
            f.Hush = f.Secret || by != null && by.Hush;
            if (by == null)
            {
                var of = !chosen || (flags & 32) != 0; // or of what makes the cases of other tests, say
                if (n.Tops >= 50 ? !of : !of && apart > Apart) return Over(id);
                f.Root = n.Tops >= 50 ? many : new Root { Apart = !of };
            }
            int kept;
            f.Root.Kept.TryGetValue(id, out kept);
            f.Root.Kept[id] = ++kept;
            if (by == null) kept = ++n.Tops;
            f.Quiet = tok < 0 || by != null && by.Quiet || kept > Calls || size > Limit / 4 && n.Kept >= Calls;
            f.Owner = !f.Quiet ? f : by?.Owner;
            if (f.Quiet)
            {
                var direct = by != null && !by.Quiet && !f.Task;
                Rest(s, f, direct ? top.L & Line : by == null || !by.Quiet ? 0 : -1 - by.Id);
            }
            else
            {
                n.Kept++;
                var b = new StringBuilder();
                if (given != null) { List(b, "in", given, id); f.In = string.Join("\n", given); }
                if (tok > 0)
                {
                    b.Append(",\"tok\":").Append(tok);
                    if (Origin(flags, false)) b.Append(",\"back\":true");
                }
                else if (top != null)
                {
                    b.Append(",\"line\":").Append(top.L & Line).Append(",\"up\":").Append(top.Id);
                    if (via != null) { b.Append(",\"via\":"); Dump.Quote(b, via); }
                }
                if (by == null && Origin(flags, true)) b.Append(",\"own\":true");
                f.Q = Emit(s.G, f, "e", id, b, read);
                if (by == null) f.Root.Q = f.Q;
            }
            s.L.Add(f);
            context.Value = f.Cx;
            return f;
        }

        /// <summary>
        /// Origin looks at what is below the call that starts. With test: whether a framework for tests called it by reflection, which nothing
        /// recorded can make it do. Without: whether a library runs it that isn't .NET's own. Its thread can have been started for something
        /// else, and still have the context of that.
        /// </summary>
        static bool Origin(int flags, bool test)
        {
            var stub = (flags & 1) != 0;
            var self = true;
            var reflects = false;
            var all = new StackTrace(false);
            for (var i = 0; i < all.FrameCount; i++)
            {
                var t = all.GetFrame(i).GetMethod()?.DeclaringType;
                if (t == null) continue;
                if (t.Assembly == typeof(Rt).Assembly) continue;
                var own = Ours(t.Assembly);
                var name = t.Assembly.GetName().Name ?? "";
                var tests = name.StartsWith("xunit", StringComparison.OrdinalIgnoreCase) || name.StartsWith("nunit", StringComparison.OrdinalIgnoreCase) || name.StartsWith("Microsoft.VisualStudio.Test", StringComparison.Ordinal) || name.StartsWith("Microsoft.TestPlatform", StringComparison.Ordinal) || name.StartsWith("MSTest", StringComparison.Ordinal) || name.StartsWith("testhost", StringComparison.Ordinal);
                if (!test)
                {
                    if (t.FullName == "System.Threading.TimerQueueTimer") return true; // whoever set it off last
                    if (!own && !tests && !name.StartsWith("System", StringComparison.Ordinal) && name != "mscorlib" && name != "netstandard") return true;
                    continue;
                }
                if (own && self) { self = false; continue; }
                if (own && stub) { stub = false; continue; }
                if (own) return false;
                if (tests) return reflects;
                var space = t.Namespace ?? "";
                if (!space.StartsWith("System", StringComparison.Ordinal) && !t.Name.StartsWith("InvokeStub_", StringComparison.Ordinal)) return false;
                if (!space.StartsWith("System.Runtime", StringComparison.Ordinal) && !space.StartsWith("System.Reflection", StringComparison.Ordinal) && t != typeof(RuntimeMethodHandle) && !t.Name.StartsWith("InvokeStub_", StringComparison.Ordinal) && t.FullName != "System.RuntimeType" && t != typeof(Activator)) return false;
                reflects |= space.StartsWith("System.Reflection", StringComparison.Ordinal) || t == typeof(RuntimeMethodHandle) || t.Name.StartsWith("InvokeStub_", StringComparison.Ordinal) || t == typeof(Activator) || t.FullName == "System.RuntimeType";
            }
            return false;
        }

        /// <summary>Fails is for a call that something left without telling: a constructor whose base failed, or an iterator.</summary>
        static void Fails(Stack s, Frame f)
        {
            if (f.Fail != null) return;
            var e = s.Last?.Target as Exception;
            if (f.Hush && e != null) Dump.Hide(e);
            f.Fail = f.Quiet || e == null ? "error(\"…\")" : Dump.Print(e, false, Most());
        }

        /// <summary>Settle ends calls above f that never came to their own end.</summary>
        static bool Settle(Stack s, Frame f)
        {
            if (f.Dead || f.Ended) return false;
            if (s.Top == f) return true;
            var i = s.L.LastIndexOf(f);
            if (i < 0) return false;
            while (s.L.Count > i + 1)
            {
                Fails(s, s.Top);
                Leave(s, s.Top, null);
            }
            return true;
        }

        /// <summary>Jumps logs that a call left its line early, but not itself. A segment starts next.</summary>
        static void Jumps(Stack s, Frame f)
        {
            f.Asked();
            if (!f.On || f.Got <= 0) return;
            Dims(s, f);
            var at = f.Dim > 0 ? f.Dim : f.Got;
            Emit(s.G, f, "j", at & Line, Col(null, at));
        }
        /// <summary>Dims logs that nothing tells how far a statement got.</summary>
        static void Dims(Stack s, Frame f)
        {
            if (f.Dim > 0) Emit(s.G, f, "j", f.Got & Line, Col(new StringBuilder(",\"to\":-1"), f.Got));
        }
        static StringBuilder Col(StringBuilder b, int at) => at >> 20 > 0 ? (b ?? new StringBuilder()).Append(",\"col\":").Append(at >> 20) : b;

        /// <summary>P: an exception is about to leave the call. It is asked as a filter, so nothing has run since, and it never catches.</summary>
        public static bool P(Frame f, Exception e)
        {
            if (f.Dead || !on) return false;
            var s = Now(f);
            if (s.Busy) return false;
            s.Busy = true;
            try
            {
                f.Asked();
                if (f.Hush) Dump.Hide(e);
                f.Fail = f.Quiet ? "error(\"…\")" : Dump.Print(e, false, Most());
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return false;
        }

        /// <summary>X: the call is over.</summary>
        public static void X(Frame f, object[] after = null)
        {
            if (f.Dead || !on) return;
            var s = Now(f);
            if (s.Busy) return;
            if (f.Cx.F != f && s.Top == f) // one that Z made
            {
                s.L.RemoveAt(s.L.Count - 1);
                f.Ended = true;
                if (f.Fail == null) s.Last = f.Before;
                return;
            }
            s.Busy = true;
            try
            {
                var read = Volatile.Read(ref seq);
                var then = after == null || !f.On ? null : Values(after);
                // A finally may have changed the result since it was kept. Then it says what the call gave, but not how that object is now.
                if (f.Value != null && f.On && Print(f.Value, false, Most()) != f.Result) f.Result = Things.Plain(f.Result);
                f.Value = null;
                if (then != null)
                {
                    if (f.Outs != null) for (var i = 0; i < f.Outs.Length && i < then.Length; i++) if (f.Outs[i] != null) then[i] = Things.Plain(f.Outs[i]);
                    var was = f.In.Split('\n');
                    for (var i = 0; i < then.Length; i++) if (then[i] == null) then[i] = i < was.Length ? was[i] : "…";
                }
                lock (log)
                {
                    if (f.Parked) // an iterator that nobody asks for more
                    {
                        f.Parked = false;
                        parked.Remove(f);
                        f.S = s;
                        Emit(s.G, f, "d", f.Id, new StringBuilder(",\"tok\":").Append(f.Tok));
                        f.Ended = true;
                        return;
                    }
                    if (!Settle(s, f)) return;
                    if (f.Iterator && !f.Ok) Fails(s, f);
                    Leave(s, f, then, read);
                }
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }

        static void Leave(Stack s, Frame f, string[] then, long read = -1)
        {
            s.L.RemoveAt(s.L.Count - 1);
            if (f.Cx.F == f) context.Value = f.Prev;
            if (f.Fail == null) s.Last = f.Before;
            var b = new StringBuilder();
            if (!f.Quiet)
            {
                if (then != null && string.Join("\n", then) != f.In) List(b, "in", then, f.Id);
                if (f.Fail == null)
                {
                    if (f.Result != null) List(b, "out", new[] { f.Result }, f.Id);
                    if (f.Disposed && f.L > 0) At(b, f.L, f.Got);
                    Emit(s.G, f, "x", f.Id, b, read);
                }
                else
                {
                    List(b, "out", new[] { f.Fail }, f.Id);
                    Dims(s, f);
                    if (f.L > 0) At(b, f.L, f.Dim > 0 ? f.Dim : f.Got);
                    Emit(s.G, f, "p", f.Id, b, read);
                }
            }
            f.Ended = true;
        }
        static StringBuilder At(StringBuilder b, int at, int last)
        {
            b.Append(",\"line\":").Append(at & Line);
            return Col((last & Line) != (at & Line) ? b.Append(",\"last\":").Append(last & Line) : b, last);
        }

        static void Keep(Frame f, object value)
        {
            f.Ok = true;
            if (!f.On) return;
            var s = Now(f);
            if (s.Busy) return;
            s.Busy = true;
            try
            {
                f.Result = Print(value, false, Most());
                f.Value = f.Result.IndexOf('#') >= 0 ? value : null;
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }

        /// <summary>R keeps a result.</summary>
        public static TV R<TV>(Frame f, TV value, bool o1 = false, bool o2 = false, bool o3 = false, bool o4 = false, bool o5 = false)
        {
            if (!f.Dead && on) Keep(f, value);
            return value;
        }
        public static TV Hidden<TV>(Frame f, TV value, bool o1 = false, bool o2 = false, bool o3 = false, bool o4 = false, bool o5 = false)
        {
            if (!f.Dead && on) Keep(f, Secret);
            return value;
        }
        public static void Res(Frame f, object value) { if (!f.Dead && on) Keep(f, value); }

        /// <summary>O keeps the value of an out parameter.</summary>
        public static bool O(Frame f, int i, object value)
        {
            if (!f.On || !on) return true;
            var s = Now(f);
            if (s.Busy) return true;
            s.Busy = true;
            try
            {
                if (f.Outs == null) f.Outs = new string[i + 1];
                if (f.Outs.Length <= i) Array.Resize(ref f.Outs, i + 1);
                f.Outs[i] = Print(value, false, Most());
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return true;
        }

        // ---- lines

        /// <summary>L tells the line of what comes next.</summary>
        public static bool L(Frame f, int line) { if (!f.Dead) f.To(line, line); return true; }
        /// <summary>To is L for what goes over several lines: got is the last of them that runs whatever happens, dim the last one if they don't all tell.</summary>
        public static bool To(Frame f, int line, int got, int dim) { if (!f.Dead) { f.To(line, got); f.Dim = dim; } return true; }
        public static TV At<TV>(bool line, TV value, bool back) => value;
        public static TV Q<TV>(bool segment, TV value) => value;
        public static TV Then<TV>(TV value, bool after) => value;
        /// <summary>S: a part of an expression starts, which goes on up to got without a part of its own.</summary>
        public static bool S(Frame f, int seg, int line, int got)
        {
            if (f.Dead && f != over) return true;
            var was = f.Spot;
            B(f, seg, line);
            if (f.Dead) return true;
            f.Spot = was;
            if (!f.Disposed) f.To(line, got);
            return true;
        }
        /// <summary>Some: a part after a ?. started, unless there is no value. Then nobody knows.</summary>
        public static TV Some<TV>(TV value, Frame f, int seg, int line, int got, int back)
        {
            if (value != null) { S(f, seg, line, got); L(f, back); }
            return value;
        }

        /// <summary>B: a segment starts.</summary>
        public static bool B(Frame f, int seg, int line)
        {
            f.Ok = false;
            if (f.Quiet)
            {
                if (f != dead) Silent(seg);
                if (f.Dead) return true;
                if (!f.Parked && f.S.Top == f) { f.L = line; return true; }
            }
            if (!on) return true;
            var s = Now(f);
            if (s.Busy) return true;
            s.Busy = true;
            try
            {
                lock (log)
                {
                    if (f.Parked && f.Iterator) { Back(s, f); f.Disposed = true; f.L = f.Site; Jumps(s, f); } // its finally runs as it is disposed
                    if (!Settle(s, f)) return true;
                    if (!f.Disposed) f.L = line;
                    if (!f.On) { if (!f.Quiet) Silent(seg); return true; }
                    Emit(s.G, f, "b", seg, null);
                }
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return true;
        }
        public static bool N(Frame f, int seg, int line) { B(f, seg, line); return false; }

        static void Silent(int seg) => segs.Up(seg);

        /// <summary>C: the code itself catches what left one of its lines.</summary>
        public static void C(Frame f)
        {
            if (f.Dead || !on) return;
            var s = Now(f);
            if (s.Busy) return;
            s.Busy = true;
            try { lock (log) if (Settle(s, f)) Jumps(s, f); }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }
        /// <summary>Asks: the segment of a filter starts, while the calls that threw are still open.</summary>
        public static bool Asks(Frame f, int seg)
        {
            if (f.Quiet && f != dead) Silent(seg);
            if (f.Quiet || !on) return true;
            var s = Now();
            while (s != null && !s.L.Contains(f)) s = s.Under;
            if (s == null || s.Busy) return true;
            s.Busy = true;
            try
            {
                lock (log)
                {
                    if (f.On) Emit(s.G, f, "b", seg, new StringBuilder(",\"of\":").Append(f.Q)); else Silent(seg);
                }
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return true;
        }
        /// <summary>F: a filter asks something that is recorded. The calls that threw aren't left yet: what is in a finally of theirs runs later.</summary>
        public static bool F(Frame f, int line)
        {
            if (f.Dead || !on) return true;
            var s = Now(f);
            if (s.Busy) return true;
            if (s.Top == f)
            {
                if (f.Asks == 0) f.Asks = f.L;
                var was = f.Spot;
                f.L = line;
                was.L = line;
                f.Spot = was;
                return true;
            }
            if (s.Top.Hush && s.Last?.Target is Exception e) Dump.Hide(e);
            var tok = 0;
            s.Busy = true;
            try { lock (log) if (f.On) Emit(s.G, f, "g", line & Line, new StringBuilder(",\"tok\":").Append(tok = ++toks).Append(",\"of\":").Append(f.Q)); }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            stack = new Stack { G = Interlocked.Increment(ref threads), Under = s, Owner = f, Tok = tok };
            return true;
        }
        /// <summary>Asked: the filter has answered.</summary>
        public static bool Asked(Frame f, bool yes)
        {
            f.Asked();
            for (var s = stack; s?.Under != null; s = s.Under) if (s.Owner == f) { stack = s.Under; break; }
            return yes;
        }
        /// <summary>Last is what was thrown last. An iterator can't catch, so it is what ends it, and what its finally does in between isn't.</summary>
        public static object Last() => stack?.Last;
        public static void Last(object e) { if (stack != null) stack.Last = (WeakReference)e; }
        /// <summary>Fin: a finally starts. Unless the try came to its end or was left by a jump, something threw. It tells which, as what comes after the finally may be another one.</summary>
        public static bool Fin(Frame f)
        {
            var ok = f.Ok;
            if (ok || f.Dead || !on) return ok;
            var s = Now(f);
            if (s.Busy) return ok;
            s.Busy = true;
            try { lock (log) if (!f.Parked && Settle(s, f)) Jumps(s, f); }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return ok;
        }
        /// <summary>Ok: an iterator or a try with a finally came to its end, or something jumps out of it.</summary>
        public static void Ok(Frame f) => f.Ok = true;

        // ---- variables

        /// <summary>V: a variable has a value.</summary>
        public static void V(Frame f, int line, string name, object value)
        {
            if (!f.On || !on) return;
            var s = Now(f);
            if (s.Busy) return;
            s.Busy = true;
            try
            {
                var read = Volatile.Read(ref seq);
                var t = Print(value, false, Most());
                lock (log)
                {
                    if (!Settle(s, f)) return;
                    var b = new StringBuilder();
                    List(b, "in", new[] { t }, f.Id);
                    b.Append(",\"n\":[");
                    Dump.Quote(b, name);
                    Emit(s.G, f, "v", line & Line, b.Append(']'), read);
                }
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }
        public static TV W<TV>(Frame f, int line, string name, TV value) { V(f, line, name, value); return value; }
        public static TV Hidden<TV>(Frame f, int line, string name, TV value) { V(f, line, name, Secret); return value; }

        // ---- parallel work

        /// <summary>G: what comes next starts parallel work.</summary>
        public static bool G(Frame f, int line)
        {
            if (f.Dead || !on) return true;
            var s = Now(f);
            if (s.Busy) return true;
            s.Busy = true;
            try
            {
                lock (log)
                {
                    if (!Settle(s, f)) return true;
                    f.L = line;
                    var t = ++toks;
                    Emit(s.G, f, "g", line & Line, new StringBuilder(",\"tok\":").Append(t));
                    context.Value = new Context { F = f, Tok = t };
                }
            }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
            return true;
        }
        public static void Spawned(Frame f) { if (!f.Dead && on) context.Value = f.Cx; }
        public static TV Spawned<TV>(bool g, TV value, Frame f) { Spawned(f); return value; }

        // ---- calls that leave their thread

        static void Park(Stack s, Frame f, int line)
        {
            if (!Settle(s, f)) return;
            f.Tok = ++toks;
            f.Parked = true;
            if (f.Async && !f.Quiet && line > 0) Emit(s.G, f, "g", line & Line, new StringBuilder(",\"tok\":").Append(f.Hang = ++toks));
            Emit(s.G, f, "s", f.Id, At(new StringBuilder(",\"tok\":").Append(f.Tok), line, (f.Got & Line) > (line & Line) ? f.Got : line));
            s.L.RemoveAt(s.L.Count - 1);
            parked.Add(f);
        }
        static void Back(Stack s, Frame f)
        {
            f.Parked = false;
            f.Resumed = true;
            f.S = s;
            parked.Remove(f);
            Emit(s.G, f, "r", f.Id, new StringBuilder(",\"tok\":").Append(f.Tok));
            s.L.Add(f);
        }
        static readonly HashSet<Frame> parked = new HashSet<Frame>();

        internal static void Suspends(Frame f, int line)
        {
            if (f.Dead || !on) return;
            var s = Now(f);
            if (s.Busy) return;
            s.Busy = true;
            try { lock (log) Park(s, f, line); }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }
        internal static void Resumes(Frame f)
        {
            if (f.Dead || !on) return;
            var s = Now(f);
            if (s.Busy) return;
            s.Busy = true;
            try { lock (log) if (f.Parked) Back(s, f); }
            catch (Exception x) { Fault(x); }
            finally { s.Busy = false; }
        }

        /// <summary>Y: an iterator gives a value and waits.</summary>
        public static TV Y<TV>(Frame f, int line, TV value)
        {
            if (f.Dead || !on) return value;
            V(f, line, "yield", f.Secret ? Secret : value);
            f.Site = line;
            Suspends(f, line);
            if (!f.Async) context.Value = f.Prev;
            return value;
        }
        /// <summary>Again: it is asked for the next one.</summary>
        public static void Again(Frame f)
        {
            if (f.Dead || !on) return;
            Resumes(f);
            f.Prev = context.Value;
            context.Value = f.Cx;
        }

        public static Waiter<TA, TR> Await<TA, TR>(Frame f, int line, TA a, Func<Hold<TA>, bool> done, Func<Hold<TA>, TR> get) { L(f, line); return new Waiter<TA, TR>(f, line, a, done, get); }
        public static Waiter<TA> Awaits<TA>(Frame f, int line, TA a, Func<Hold<TA>, bool> done, Action<Hold<TA>> get) { L(f, line); return new Waiter<TA>(f, line, a, done, get); }
        public static Each<TE, TA, TC, TD> Each<TE, TA, TC, TD>(Frame f, int line, TE e, Func<Hold<TE>, TA> next, Func<Hold<TA>, bool> done, Func<Hold<TA>, bool> get, Func<Hold<TE>, TC> current, Func<Hold<TE>, TD> dispose, Func<Hold<TD>, bool> disposed, Action<Hold<TD>> end)
            => new Each<TE, TA, TC, TD> { F = f, Line = line, E = new Hold<TE> { V = e }, Next = next, Done = done, Get = get, Now = current, Dispose = dispose, Disposed = disposed, End = end };
        public static Disposer<TX, TD> Disposing<TX, TD>(Frame f, int line, TX x, Func<TX, TD> dispose, Func<Hold<TD>, bool> done, Action<Hold<TD>> end)
            => new Disposer<TX, TD> { F = f, Line = line, X = x, Dispose = dispose, Done = done, End = end };

        // ---- who called

        /// <summary>Walk finds who called: a library function in between, and constructors whose bodies haven't started.</summary>
        sealed class Walk
        {
            internal readonly List<Made> Before = new List<Made>();
            internal readonly string Via;
            internal readonly bool Wide; // it is one that works on several threads

            [MethodImpl(MethodImplOptions.NoInlining)]
            internal Walk(int flags, int id, Frame top, bool inside, bool made, object self)
            {
                var stub = (flags & 1) != 0; // an async method starts its state machine, which is what called us
                MethodBase last = null;
                var all = new StackTrace(false);
                for (int i = 3, n = Math.Min(400, all.FrameCount); i < n; i++)
                {
                    var m = all.GetFrame(i).GetMethod();
                    if (m == null) continue;
                    var t = m.DeclaringType;
                    if (t == null) continue;
                    var own = Ours(t.Assembly);
                    if (!own && Plumbing(t)) continue;
                    if (own && stub) { stub = false; continue; }
                    if (!own || inside && !Woven(m)) { if (!inside) break; last = m; continue; }
                    if (!made || !m.IsConstructor || last != null) break;
                    var c = MadeBy(m);
                    if (c == null) break;
                    // The body of it is open, unless this is its base
                    if (top != null && top.Id == c.Id && (top.Pre || !Starts(m.DeclaringType, c, id, self))) break;
                    Before.Add(c);
                }
                if (last != null) Via = Name(last);
                if (last?.DeclaringType.Namespace is string s) Wide = s == "System.Linq.Parallel" || s == "System.Threading.Tasks";
            }

            /// <summary>Starts tells whether constructor c of a type started another one, for the same object.</summary>
            static bool Starts(Type t, Made c, int id, object self)
            {
                if (self == null || c.Id == id) return false;
                if (Array.Exists(MadeBy(t), x => x != null && x.Id == id)) return (c.Flags & 128) != 0;
                if (t.IsGenericType) t = t.GetGenericTypeDefinition();
                for (var x = self.GetType(); x != null; x = x.BaseType) if ((x.IsGenericType ? x.GetGenericTypeDefinition() : x) == t) return true;
                return false;
            }

            static bool Plumbing(Type t)
            {
                var n = t.FullName ?? "";
                return t.Assembly == typeof(Rt).Assembly || n.StartsWith("System.Runtime.", StringComparison.Ordinal) || n.StartsWith("System.Reflection.", StringComparison.Ordinal) || n.StartsWith("System.RuntimeMethodHandle", StringComparison.Ordinal)
                    || n.StartsWith("System.RuntimeType", StringComparison.Ordinal) || n.StartsWith("System.Threading.ExecutionContext", StringComparison.Ordinal) || n == "System.Activator" || n.StartsWith("System.Delegate", StringComparison.Ordinal) || n.StartsWith("InvokeStub_", StringComparison.Ordinal) || n.StartsWith("Castle.", StringComparison.Ordinal);
            }

            static string Name(MethodBase m)
            {
                var t = m.DeclaringType;
                var n = m.Name;
                for (; t.DeclaringType != null; t = t.DeclaringType)
                {
                    if (n == "MoveNext" && t.Name.StartsWith("<", StringComparison.Ordinal) && t.Name.IndexOf('>') > 1) n = t.Name;
                }
                if (n.StartsWith("<", StringComparison.Ordinal) && n.IndexOf('>') is var e && e > 1) n = n.Substring(1, e - 1);
                if (n == ".ctor") n = "new";
                n = n.Substring(n.LastIndexOf('.') + 1);
                var c = t.Name.Split('`')[0];
                return c + "." + n;
            }
        }

        static readonly Dictionary<MethodBase, bool> woven = new Dictionary<MethodBase, bool>();
        /// <summary>Woven tells whether a function that someone wrote is recorded.</summary>
        static bool Woven(MethodBase m)
        {
            if (m.IsConstructor || m.IsDefined(typeof(CompilerGeneratedAttribute), false)) return true;
            lock (woven)
            {
                if (woven.TryGetValue(m, out var v)) return v;
                v = true;
                try
                {
                    var b = m.GetMethodBody();
                    v = b == null;
                    if (b != null) foreach (var l in b.LocalVariables) v |= l.LocalType == typeof(Frame);
                    foreach (var x in m.DeclaringType.GetFields(BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic)) v |= x.FieldType == typeof(Frame);
                }
                catch (Exception) { /* it can't be asked */ }
                return woven[m] = v;
            }
        }

        static readonly Dictionary<Assembly, bool> ours = new Dictionary<Assembly, bool>();
        internal static bool Ours(Assembly a)
        {
            lock (ours)
            {
                if (ours.TryGetValue(a, out var v)) return v;
                v = false;
                try { if (!a.IsDynamic) foreach (var r in a.GetReferencedAssemblies()) if (r.Name == "codetrace.rt") { v = true; break; } } catch (Exception) { /* not ours */ }
                return ours[a] = v;
            }
        }

        // ---- calls that are only counted

        static Count Of(int id)
        {
            var a = counts;
            if (id < a.Length && a[id] is Count c) return c;
            lock (counting)
            {
                a = counts;
                if (id >= a.Length) { Array.Resize(ref a, Math.Max(id + 1, a.Length * 2)); counts = a; }
                return a[id] ?? (a[id] = new Count());
            }
        }
        static readonly object counting = new object();
        static readonly Frame outside = new Frame();
        static readonly Root many = new Root();
        static bool chosen; // the options tell the tests, so what isn't called by them is known
        const long Apart = 1 << 20;
        static long apart; // size of what isn't called by them

        /// <summary>Rest counts a call that isn't recorded, for the recorded one that it happened in. The log tells of the first of a kind, with the cell that has their number.</summary>
        static void Rest(Stack s, Frame f, int at)
        {
            var o = f.Owner ?? outside;
            var k = (long)f.Id << 32 | (uint)at;
            if (o.Rest == null) o.Rest = new Dictionary<long, int>();
            if (!o.Rest.TryGetValue(k, out var cell))
            {
                o.Rest[k] = cell = cells++;
                var b = new StringBuilder(",\"of\":").Append(o.Q).Append(",\"cell\":").Append(cell);
                if (at < 0) b.Append(",\"by\":").Append(-1 - at); else if (at > 0) b.Append(",\"line\":").Append(at);
                if (o.Root != null && o.Root.Apart) b.Append(",\"root\":").Append(o.Root.Q);
                Log(s.G, "o", f.Id, b);
            }
            rest.Up(cell);
        }
        static int cells;

        // ---- the log

        static readonly StringBuilder buffer = new StringBuilder();
        static readonly Dictionary<string, int> texts = new Dictionary<string, int>();
        static FileStream file;
        static long seq, size, written; // all texts as often as they are used, which is what they take in the trace
        static bool full, finished;
        static int faults;
        static readonly string name = Process.GetCurrentProcess().StartTime.ToUniversalTime().Ticks + "-" + Process.GetCurrentProcess().Id;

        static void List(StringBuilder b, string k, string[] v, int id)
        {
            if (v.Length == 0) return;
            b.Append(",\"").Append(k).Append("\":[");
            for (var i = 0; i < v.Length; i++)
            {
                if (i > 0) b.Append(',');
                var s = v[i];
                if (s.Length < 24) { Dump.Quote(b, s); continue; }
                written += s.Length;
                if (!texts.TryGetValue(s, out var t))
                {
                    if (textSize < 200L << 20) { texts[s] = t = texts.Count + 1; textSize += s.Length * 2; }
                    else { Dump.Quote(b, s); continue; }
                    var x = new StringBuilder(",\"in\":[");
                    Dump.Quote(x, s);
                    Log(0, "t", t, x.Append(']'));
                }
                b.Append(t);
            }
            b.Append(']');
        }
        static long textSize;

        static bool noted; // the log has that objects have no number any more
        /// <summary>read is what the log had when the values were read. What others logged since may have changed them.</summary>
        static long Emit(int g, Frame f, string k, int id, StringBuilder more, long read = -1)
        {
            if (!f.On) return 0;
            if (Things.Full > 0 && !noted) { noted = true; Log(0, "u", Things.Full, null); } // before the first value that lacks a number
            if (read >= 0 && seq > read) (more = more ?? new StringBuilder()).Append(",\"lag\":").Append(seq - read);
            if (!f.Root.Apart) return Log(g, k, id, more);
            var was = size;
            var q = Log(g, k, id, (more ?? new StringBuilder()).Append(",\"root\":").Append(f.Root.Q));
            if ((apart += size - was) > Apart) // too much for what isn't the test
            {
                f.Root.Over = true;
                Log(0, "over", (int)(f.Root.Q == 0 ? q : f.Root.Q), null);
            }
            return q;
        }
        static long Log(int g, string k, int id, StringBuilder more)
        {
            if (full || finished) return seq;
            var n = buffer.Length;
            buffer.Append("{\"q\":").Append(++seq).Append(",\"g\":").Append(g).Append(",\"k\":\"").Append(k).Append("\",\"id\":").Append(id);
            if (more != null) buffer.Append(more);
            buffer.Append("}\n");
            n = buffer.Length - n;
            size += n;
            if (size > Limit) { full = true; on = false; }
            Flush(); // the process may end at any time
            return seq;
        }
        static byte[] bytes = new byte[1 << 12];
        static char[] chars = new char[1 << 12];
        static readonly UTF8Encoding utf8 = new UTF8Encoding(false);
        static void Flush()
        {
            try
            {
                if (buffer.Length == 0) return;
                if (file == null)
                {
                    File.WriteAllText(Path.Combine(dir, name + ".pid"), "");
                    file = new FileStream(Path.Combine(dir, name + ".events"), FileMode.Create, FileAccess.Write, FileShare.Read, 1);
                }
                var n = buffer.Length;
                if (chars.Length < n) { chars = new char[n * 2]; bytes = new byte[n * 6]; }
                else if (bytes.Length < n * 3) bytes = new byte[chars.Length * 3];
                buffer.CopyTo(0, chars, 0, n);
                file.Write(bytes, 0, utf8.GetBytes(chars, 0, n, bytes, 0));
                buffer.Clear();
            }
            catch (IOException e) { on = false; Console.Error.WriteLine("codetrace: " + e.Message); }
        }

        internal static void Fault(Exception e)
        {
            if (Interlocked.Increment(ref faults) > 3) return;
            try { Console.Error.WriteLine("codetrace: a problem in the recorder, not in your code: " + e); } catch (Exception) { /* nowhere to tell */ }
            try { if (dir != null) File.AppendAllText(Path.Combine(dir, "faults"), e + "\n"); } catch (Exception) { /* nowhere to tell */ }
        }

        /// <summary>Finish closes the log when the process ends.</summary>
        static void Finish(bool failed = false)
        {
            var s = Now();
            while (failed && s.Under != null) s = s.Under;
            s.Busy = true;
            lock (log)
            {
                if (finished) return;
                on = false;
                while (failed && s.Top is Frame x && x.Fail != null) Leave(s, x, null); // nothing catches, so their finally doesn't run
                foreach (var f in parked) Emit(f.S.G, f, "d", f.Id, new StringBuilder(",\"tok\":").Append(f.Tok));
                Flush();
                finished = true;
                if (file == null) return;
                file.Dispose();
                File.WriteAllText(Path.Combine(dir, name + ".end"), written > Much ? "short" : "");
            }
        }
    }

    // What stands for something that is awaited. It asks the real one, and tells when the call leaves its thread and comes back.

    /// <summary>Hold is where one is kept. It may be a struct that changes as it is asked, so it must not be copied.</summary>
    [EditorBrowsable(EditorBrowsableState.Never)]
    public sealed class Hold<TV> { public TV V; }

    [EditorBrowsable(EditorBrowsableState.Never), StackTraceHidden]
    public sealed class Waiter<TA, TR> : ICriticalNotifyCompletion
    {
        readonly Frame f; readonly int line; readonly Hold<TA> a = new Hold<TA>(); readonly Func<Hold<TA>, bool> done; readonly Func<Hold<TA>, TR> get; bool left;
        internal Waiter(Frame f, int line, TA a, Func<Hold<TA>, bool> done, Func<Hold<TA>, TR> get) { this.f = f; this.line = line; this.a.V = a; this.done = done; this.get = get; }
        public Waiter<TA, TR> GetAwaiter() => this;
        public bool IsCompleted => done(a);
        public TR GetResult() { if (left) Rt.Resumes(f); return get(a); }
        public void OnCompleted(Action k) { left = true; Rt.Suspends(f, line); ((INotifyCompletion)a.V).OnCompleted(k); }
        public void UnsafeOnCompleted(Action k) { left = true; Rt.Suspends(f, line); if (a.V is ICriticalNotifyCompletion c) c.UnsafeOnCompleted(k); else ((INotifyCompletion)a.V).OnCompleted(k); }
    }
    [EditorBrowsable(EditorBrowsableState.Never), StackTraceHidden]
    public sealed class Waiter<TA> : ICriticalNotifyCompletion
    {
        readonly Frame f; readonly int line; readonly Hold<TA> a = new Hold<TA>(); readonly Func<Hold<TA>, bool> done; readonly Action<Hold<TA>> get; bool left;
        internal Waiter(Frame f, int line, TA a, Func<Hold<TA>, bool> done, Action<Hold<TA>> get) { this.f = f; this.line = line; this.a.V = a; this.done = done; this.get = get; }
        public Waiter<TA> GetAwaiter() => this;
        public bool IsCompleted => done(a);
        public void GetResult() { if (left) Rt.Resumes(f); get(a); }
        public void OnCompleted(Action k) { left = true; Rt.Suspends(f, line); ((INotifyCompletion)a.V).OnCompleted(k); }
        public void UnsafeOnCompleted(Action k) { left = true; Rt.Suspends(f, line); if (a.V is ICriticalNotifyCompletion c) c.UnsafeOnCompleted(k); else ((INotifyCompletion)a.V).OnCompleted(k); }
    }

    /// <summary>Each stands for what an await foreach goes through.</summary>
    [EditorBrowsable(EditorBrowsableState.Never), StackTraceHidden]
    public sealed class Each<TE, TA, TC, TD>
    {
        internal Frame F; internal int Line; internal Hold<TE> E; internal Func<Hold<TE>, TA> Next; internal Func<Hold<TA>, bool> Done, Get; internal Func<Hold<TE>, TC> Now; internal Func<Hold<TE>, TD> Dispose; internal Func<Hold<TD>, bool> Disposed; internal Action<Hold<TD>> End;
        public Each<TE, TA, TC, TD> GetAsyncEnumerator() => this;
        public TC Current => Now(E);
        public Waiter<TA, bool> MoveNextAsync() => new Waiter<TA, bool>(F, Line, Next(E), Done, Get);
        public Waiter<TD> DisposeAsync() => Dispose == null ? new Waiter<TD>(F, Line, default(TD), x => true, x => { }) : new Waiter<TD>(F, Line, Dispose(E), Disposed, End);
    }
    /// <summary>Disposer stands for what an await using disposes.</summary>
    [EditorBrowsable(EditorBrowsableState.Never), StackTraceHidden]
    public sealed class Disposer<TX, TD>
    {
        internal Frame F; internal int Line; internal TX X; internal Func<TX, TD> Dispose; internal Func<Hold<TD>, bool> Done; internal Action<Hold<TD>> End;
        public Waiter<TD> DisposeAsync() => X == null ? new Waiter<TD>(F, Line, default(TD), x => true, x => { }) : new Waiter<TD>(F, Line, Dispose(X), Done, End);
    }
}
