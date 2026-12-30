using System;
using System.Collections.Generic;
using System.Collections.Immutable;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Runtime.Loader;
using System.Text;
using Microsoft.CodeAnalysis;
using Microsoft.CodeAnalysis.CSharp;
using Microsoft.CodeAnalysis.CSharp.Syntax;
using Microsoft.CodeAnalysis.Diagnostics;
using Microsoft.CodeAnalysis.Text;

namespace Codetrace.Weave;

/// <summary>How much of a function is recorded. What the compiler doesn't take is given up step by step.</summary>
static class Level { public const int All = 0, Few = 1, Plain = 2, Calls = 3, None = 4; }

/// <summary>Weaver adds the recorder's calls to one project of a build.</summary>
sealed class Weaver
{
    readonly Options o;
    readonly CSharpCommandLineArguments parsed;
    readonly List<string> args = new();
    readonly string work;
    readonly Dictionary<string, SyntaxTree> trees = new(); // those of the module, by full path
    readonly Dictionary<(string, int), int> levels = new(); // by file and start
    CSharpCompilation compilation;
    GeneratorDriver? driver;
    bool lost; // a generator that couldn't be loaded here
    List<FileWeaver> files = new();
    int fnBase = -1, segBase;
    public string Name => parsed.CompilationName ?? parsed.OutputFileName ?? "a project";

    public Weaver(Options o, string[] given, string framework)
    {
        this.o = o;
        foreach (var x in given) Expand(x);
        parsed = CSharpCommandLineParser.Default.Parse(args, Directory.GetCurrentDirectory(), framework);
        work = Path.Combine(o.Out, "woven", Guid.NewGuid().ToString("n"));
        var all = new List<SyntaxTree>();
        foreach (var f in parsed.SourceFiles)
        {
            if (!File.Exists(f.Path)) continue;
            using var s = File.OpenRead(f.Path);
            var t = CSharpSyntaxTree.ParseText(SourceText.From(s, parsed.Encoding), parsed.ParseOptions.WithDocumentationMode(DocumentationMode.None), f.Path);
            all.Add(t);
            if (o.Files.ContainsKey(Path.GetFullPath(f.Path))) trees[Path.GetFullPath(f.Path)] = t;
        }
        var refs = parsed.MetadataReferences.Select(r => Path.IsPathRooted(r.Reference) ? r.Reference : Path.Combine(Directory.GetCurrentDirectory(), r.Reference))
            .Zip(parsed.MetadataReferences, (p, r) => (p, r)).Where(x => File.Exists(x.p)).Select(x => MetadataReference.CreateFromFile(x.p, x.r.Properties));
        compilation = CSharpCompilation.Create(Name, all, refs, parsed.CompilationOptions.WithConcurrentBuild(true).WithStrongNameProvider(new DesktopStrongNameProvider(parsed.KeyFileSearchPaths))); // without its key it couldn't see what other assemblies show only to it
        if (trees.Count > 0) Generate();
        Tuples();
    }

    /// <summary>Tuples writes down which items of tuples have a name to be redacted. The program has only their number and types.</summary>
    void Tuples()
    {
        var l = new HashSet<string>();
        foreach (var t in trees.Values)
        {
            var m = compilation.GetSemanticModel(t);
            foreach (var n in t.GetRoot().DescendantNodes().Where(x => x is TupleTypeSyntax or TupleExpressionSyntax))
            {
                if ((n is TupleTypeSyntax ? m.GetSymbolInfo(n).Symbol : m.GetTypeInfo(n).Type) is not INamedTypeSymbol { IsTupleType: true } x) continue;
                var all = x.TupleElements;
                for (var i = 0; i < all.Length; i++)
                    if (o.Hides(all[i].Name)) l.Add(Math.Min(all.Length - i / 7 * 7, 8) + "\t" + i % 7 + "\t" + Item(all[i].Type)); // after seven comes another tuple
            }
        }
        if (l.Count > 0) File.WriteAllLines(Path.Combine(o.Out, Guid.NewGuid().ToString("n") + ".tuples"), l);
    }
    static string Item(ITypeSymbol t) => t switch { ITypeParameterSymbol => "*", IDynamicTypeSymbol => "Object", IArrayTypeSymbol { Rank: 1 } a => Item(a.ElementType) is var s && s == "*" ? s : s + "[]", IArrayTypeSymbol => "*", _ => t.MetadataName };

    void Expand(string a)
    {
        if (!a.StartsWith('@')) { args.Add(a); return; }
        foreach (var x in CommandLineParser.SplitCommandLineIntoArguments(File.ReadAllText(a[1..].Trim('"')), true)) Expand(x);
    }

    /// <summary>Generate runs the project's source generators, so that what uses their code has its types.</summary>
    void Generate()
    {
        var loader = new Loader();
        var gens = new List<ISourceGenerator>();
        foreach (var r in parsed.ResolveAnalyzerReferences(loader))
            if (r is AnalyzerFileReference f)
                try { gens.AddRange(f.GetGenerators(LanguageNames.CSharp)); } catch (Exception e) when (e is not OutOfMemoryException) { lost = true; if (o.Debug) Console.WriteLine(e); }
        if (gens.Count == 0) return;
        var texts = parsed.AdditionalFiles.Where(f => File.Exists(f.Path)).Select(f => (AdditionalText)new Extra(f.Path)).ToList();
        driver = CSharpGeneratorDriver.Create(gens, texts, (CSharpParseOptions)parsed.ParseOptions, new Config(parsed.AnalyzerConfigPaths));
        driver = driver.RunGeneratorsAndUpdateCompilation(compilation, out var c, out _);
        compilation = (CSharpCompilation)c;
    }

    /// <summary>Weave gives the arguments for the compiler, or null if there is nothing to record.</summary>
    public List<string>? Weave()
    {
        if (trees.Count == 0) return null;
        if (fnBase < 0)
        {
            var (f, s) = Pass(0, 0);
            if (f == 0) return null;
            fnBase = o.Reserve("fn", f);
            segBase = o.Reserve("seg", s);
        }
        Pass(fnBase, segBase);
        Directory.CreateDirectory(work);
        var to = new Dictionary<string, string>();
        foreach (var f in files)
        {
            var p = Path.Combine(work, to.Count + "-" + Path.GetFileName(f.Path));
            File.WriteAllText(p, Head(f.Path) + f.Text(), new UTF8Encoding(true));
            to[f.Path] = p;
        }
        // Generators have to see the code as it is, not with the recorder's calls, so what they wrote is compiled like the rest.
        var made = lost || driver == null ? null : driver.GetRunResult().GeneratedTrees.Select((t, i) =>
        {
            var p = Path.Combine(work, "made-" + i + ".cs");
            var s = t.GetText();
            File.WriteAllText(p, Head(t.FilePath) + s.WithChanges(Lines(t).Select(x => new TextChange(x.at, x.s))), new UTF8Encoding(true));
            return p;
        }).ToList();
        var res = new List<string>();
        foreach (var a in args)
        {
            var x = a.Trim('"');
            if (made != null && (x.StartsWith("/analyzer:", StringComparison.OrdinalIgnoreCase) || x.StartsWith("/a:", StringComparison.OrdinalIgnoreCase) || x.StartsWith("-analyzer:", StringComparison.OrdinalIgnoreCase))) continue;
            if (!x.StartsWith("/warnaserror", StringComparison.OrdinalIgnoreCase) && !x.StartsWith("-warnaserror", StringComparison.OrdinalIgnoreCase))
                res.Add((x.StartsWith('/') && !File.Exists(x)) || x.StartsWith('-') ? a : to.TryGetValue(Path.GetFullPath(x), out var p) ? p : a);
        }
        if (made != null) res.AddRange(made);
        res.Add("/warnaserror-");
        res.Add("/warn:0");
        res.Add("/skipanalyzers+");
        return res;
    }

    /// <summary>Lines are the files in #line that are named from where the code is, which it isn't when it is compiled.</summary>
    public static IEnumerable<(TextSpan at, string s)> Lines(SyntaxTree t) => t.GetRoot().DescendantNodes(descendIntoTrivia: true).OfType<LineOrSpanDirectiveTriviaSyntax>()
        .Where(x => x.File.ValueText != "" && !Path.IsPathRooted(x.File.ValueText)).Select(x => (x.File.Span, "\"" + Path.GetFullPath(Path.Combine(Path.GetDirectoryName(Path.GetFullPath(t.FilePath))!, x.File.ValueText)) + "\""));

    static string Head(string path) => "#pragma warning disable\n#line 1 \"" + path + "\"\n";

    (int fns, int segs) Pass(int fn, int seg)
    {
        files = new();
        int f0 = fn, s0 = seg;
        foreach (var (p, t) in trees)
        {
            var f = new FileWeaver(compilation, t, p, o.Files[p], fn, seg, at => levels.GetValueOrDefault((p, at)), o.Hides, o.Tests);
            f.Run();
            fn += f.Fns.Count;
            seg += f.Segs;
            files.Add(f);
        }
        return (fn - f0, seg - s0);
    }

    /// <summary>Simplify records less of the functions that didn't compile. It is false if that can't help.</summary>
    public bool Simplify()
    {
        var c = compilation;
        var by = new Dictionary<SyntaxTree, FileWeaver>();
        foreach (var f in files)
        {
            var t = CSharpSyntaxTree.ParseText(SourceText.From(Head(f.Path) + f.Text(), Encoding.UTF8), (CSharpParseOptions)f.Tree.Options, f.Path);
            by[t] = f;
            c = c.ReplaceSyntaxTree(f.Tree, t);
        }
        var any = false;
        foreach (var d in c.GetDiagnostics())
        {
            if (d.Severity != DiagnosticSeverity.Error || d.Location.SourceTree == null || !by.TryGetValue(d.Location.SourceTree, out var f)) continue;
            var at = f.Original(d.Location.SourceSpan.Start - Head(f.Path).Length);
            var fn = f.Fns.Where(x => x.Start <= at && at <= x.Stop).OrderByDescending(x => x.Start).FirstOrDefault();
            if (o.Debug) Console.WriteLine("codetrace: " + d + " in " + fn?.Name);
            if (fn == null) continue;
            var k = (f.Path, fn.Start);
            // A function can only be as rich as was tried now, so several errors in it are one step.
            var next = fn.Level + 1;
            if (levels.GetValueOrDefault(k) < next) { levels[k] = next; any = true; }
        }
        return any;
    }

    /// <summary>Report writes down what the code is.</summary>
    public void Report()
    {
        var l = new List<string>();
        foreach (var f in files) f.Report(l, o.Files);
        o.Write(l);
        File.WriteAllLines(Path.Combine(o.Out, Guid.NewGuid().ToString("n") + ".ctors"), files.SelectMany(f => f.Fns).Where(f => f.Ctor != "").Select(f => f.Ctor + "\t" + f.Id + "\t" + f.At + "\t" + f.Flags + "\t" + f.Got + "\t" + f.Dim));
        try { Directory.Delete(work, true); } catch (IOException) { }
    }

    sealed class Extra(string path) : AdditionalText
    {
        public override string Path => path;
        public override SourceText GetText(System.Threading.CancellationToken t = default) { using var s = File.OpenRead(path); return SourceText.From(s); }
    }

    sealed class Loader : IAnalyzerAssemblyLoader
    {
        readonly Dictionary<string, AssemblyLoadContext> by = new();
        public void AddDependencyLocation(string p) { }
        public Assembly LoadFromPath(string p)
        {
            var dir = Path.GetDirectoryName(p)!;
            if (!by.TryGetValue(dir, out var c))
            {
                by[dir] = c = new AssemblyLoadContext(dir);
                c.Resolving += (x, n) =>
                {
                    var q = Path.Combine(dir, n.Name + ".dll");
                    return File.Exists(q) ? x.LoadFromAssemblyPath(q) : null;
                };
            }
            return c.LoadFromAssemblyPath(p);
        }
    }

    sealed class Config : AnalyzerConfigOptionsProvider
    {
        readonly AnalyzerConfigSet set;
        public Config(IEnumerable<string> paths) => set = AnalyzerConfigSet.Create(paths.Where(File.Exists).Select(p => AnalyzerConfig.Parse(SourceText.From(File.ReadAllText(p)), p)).ToList());
        public override AnalyzerConfigOptions GlobalOptions => new Values(set.GlobalConfigOptions.AnalyzerOptions);
        public override AnalyzerConfigOptions GetOptions(SyntaxTree t) => new Values(set.GetOptionsForSourcePath(t.FilePath).AnalyzerOptions);
        public override AnalyzerConfigOptions GetOptions(AdditionalText t) => new Values(set.GetOptionsForSourcePath(t.Path).AnalyzerOptions);
    }
    sealed class Values(ImmutableDictionary<string, string> v) : AnalyzerConfigOptions
    {
        public override bool TryGetValue(string key, [System.Diagnostics.CodeAnalysis.NotNullWhen(true)] out string? value) => v.TryGetValue(key, out value);
        public override IEnumerable<string> Keys => v.Keys;
    }
}
