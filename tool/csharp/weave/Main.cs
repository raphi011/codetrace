using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Runtime.Loader;

namespace Codetrace.Weave;

/// <summary>
/// The compiler that a recorded build calls in place of csc. It adds calls of the recorder to the module's
/// sources, and gives the result to the real one, so the build stays the project's own.
/// Roslyn comes from the .NET SDK in use.
/// </summary>
static class Program
{
    static int Main(string[] a)
    {
        var roslyn = a[1];
        AssemblyLoadContext.Default.Resolving += (c, n) =>
        {
            var p = Path.Combine(roslyn, n.Name + ".dll");
            return File.Exists(p) ? c.LoadFromAssemblyPath(p) : null;
        };
        return a[0] switch
        {
            "csc" => Csc(roslyn, Options.Read(a[2]), a.Skip(3).ToArray()),
            "number" => Points.Number(a[1], Options.Read(a[2]), a.Skip(3)), // a[1] is where Coverlet and its Cecil are
            "tests" => Tests.Find(a[2], a[3]),
            _ => 2,
        };
    }

    static int Csc(string roslyn, Options o, string[] args)
    {
        List<string>? woven = null;
        Weaver? w = null;
        try
        {
            w = new Weaver(o, args, Path.GetDirectoryName(typeof(object).Assembly.Location)!);
            for (var n = 0; n < 8; n++)
            {
                if ((woven = w.Weave()) == null) break; // nothing of the module in it
                var quiet = new StringWriter();
                if (Real(roslyn, woven, quiet) == 0)
                {
                    w.Report();
                    Console.Write(quiet);
                    return 0;
                }
                if (o.Debug) Console.WriteLine(quiet);
                if (!w.Simplify()) break;
            }
        }
        catch (Exception e)
        {
            o.Tell("skipped", w?.Name + ", because codetrace failed at it (" + (o.Debug ? e.ToString() : e.GetType().Name + ": " + e.Message) + ")");
            return Real(roslyn, args, Console.Out);
        }
        if (woven != null) o.Tell("skipped", "all of " + w!.Name + ", as the compiler doesn't take it with the recorder's calls");
        return Real(roslyn, args, Console.Out);
    }

    static int Real(string roslyn, IEnumerable<string> args, TextWriter to)
    {
        var rsp = Path.GetTempFileName();
        try
        {
            // /noconfig isn't allowed in a response file
            File.WriteAllLines(rsp, args.Where(x => x != "/noconfig" && x != "-noconfig").Select(Quote));
            var i = new ProcessStartInfo(Environment.ProcessPath!) { RedirectStandardOutput = true };
            foreach (var x in new[] { "exec", Path.Combine(roslyn, "csc.dll"), "/noconfig", "@" + rsp }) i.ArgumentList.Add(x);
            using var p = Process.Start(i)!;
            to.Write(p.StandardOutput.ReadToEnd());
            p.WaitForExit();
            return p.ExitCode;
        }
        finally { File.Delete(rsp); }
    }

    /// <summary>Arguments come here without their quotes. In a response file blanks need them again.</summary>
    static string Quote(string s)
    {
        if (s.Contains('"') || !s.Any(char.IsWhiteSpace)) return s;
        return "\"" + s + "\"";
    }
}

/// <summary>What codetrace says of the recording, one KEY=VALUE per line, then the files of the module that are recorded.</summary>
sealed class Options
{
    public string Dir = "", Out = "";
    public bool Debug;
    System.Text.RegularExpressions.Regex? redact;
    public readonly List<string> Tests = new(); // type, tab, method
    public readonly Dictionary<string, string> Files = new(); // by full path

    public static Options Read(string path)
    {
        var o = new Options { Debug = Environment.GetEnvironmentVariable("CODETRACE_DEBUG") == "1" };
        foreach (var l in File.ReadLines(path))
        {
            if (l.StartsWith("dir=")) o.Dir = l[4..];
            else if (l.StartsWith("out=")) o.Out = l[4..];
            else if (l.StartsWith("redact=") && l.Length > 7) o.redact = new(l[7..]);
            else if (l.StartsWith("test=")) o.Tests.Add(l[5..]);
            else if (l.StartsWith("file=")) o.Files[Path.GetFullPath(Path.Combine(o.Dir, l[5..]))] = l[5..];
        }
        return o;
    }

    /// <summary>Hides tells whether a name is to be redacted, or a part of a dotted one.</summary>
    public bool Hides(string n) => redact != null && Matches(string.Concat(n.EnumerateRunes().Select(r => r.IsBmp ? r.ToString() : ((char)0xFFFD).ToString())));
    bool Matches(string n) => redact!.IsMatch(n) || n.Split('.', '[').Any(p => redact.IsMatch(p.Trim('"', ']')));

    static readonly string own = Guid.NewGuid().ToString("n");
    public void Tell(string k, string name) => File.AppendAllText(Path.Combine(Out, own + ".program"), new Json().Of("k", k).Of("name", name).End() + "\n");
    public void Write(IEnumerable<string> lines) => File.AppendAllLines(Path.Combine(Out, own + ".program"), lines);

    /// <summary>Reserve gives numbers that no other project of the build gets.</summary>
    public int Reserve(string what, int n)
    {
        var p = Path.Combine(Out, what + ".next");
        for (; ; )
            try
            {
                using var f = new FileStream(p, FileMode.OpenOrCreate, FileAccess.ReadWrite, FileShare.None);
                var b = new byte[4];
                var from = f.Read(b, 0, 4) == 4 ? BitConverter.ToInt32(b) : 0;
                f.Position = 0;
                f.Write(BitConverter.GetBytes(from + n));
                return from;
            }
            catch (IOException) { System.Threading.Thread.Sleep(5); }
    }
}

/// <summary>Json writes one object.</summary>
sealed class Json
{
    readonly System.Text.StringBuilder b = new("{");
    Json Key(string k) { if (b.Length > 1) b.Append(','); Str(b, k); b.Append(':'); return this; }
    public Json Of(string k, string v) { Key(k); Str(b, v); return this; }
    public Json Of(string k, int v) { Key(k); b.Append(v); return this; }
    public Json Of(string k, bool v) { if (v) { Key(k); b.Append("true"); } return this; }
    public Json Raw(string k, string v) { Key(k); b.Append(v); return this; }
    public Json Of(string k, IEnumerable<string> v) { Key(k); b.Append('['); var n = 0; foreach (var x in v) { if (n++ > 0) b.Append(','); Str(b, x); } b.Append(']'); return this; }
    public string End() => b.Append('}').ToString();
    public static void Str(System.Text.StringBuilder b, string s) => b.Append('"').Append(System.Text.Encodings.Web.JavaScriptEncoder.UnsafeRelaxedJsonEscaping.Encode(s)).Append('"');
}
