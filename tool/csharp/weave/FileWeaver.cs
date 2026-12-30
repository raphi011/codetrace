using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using Microsoft.CodeAnalysis;
using Microsoft.CodeAnalysis.CSharp;
using Microsoft.CodeAnalysis.CSharp.Syntax;
using Microsoft.CodeAnalysis.Text;

namespace Codetrace.Weave;

/// <summary>Fn is a function that is recorded.</summary>
sealed class Fn
{
    public int Id, Line, Body, End, Start, Stop, Level;
    public int At, Got, Dim; // of a constructor before its body: where it is, the last line that runs for sure, and the last one
    public string Name = "", Pkg = "", Of = "", Ctor = "";
    public int Flags;
    public bool Recv, Lit;
    public List<string> Params = new(), Results = new();
    public List<Piece> Segs = new();
    public List<(int line, int body, int end, int seg)> Loops = new();
    public List<int> Points = new(); // where the compiler starts a statement, once per line and segment
}

/// <summary>Piece is a segment. Dim: nothing tells for sure that it ran, so if it didn't start and what is around it ran, nobody knows.</summary>
sealed class Piece { public int Id, A, B; public bool Dim; }

/// <summary>Row is a line in the middle of a statement, with a segment of its own. At is its first code, Got the last line that runs with it.</summary>
sealed class Row { public Piece Seg = null!; public int At, Got; public bool Told; }

/// <summary>Rows are those of a statement, by what tells of them: before an expression, after it, after it if it gives something or is true, or after the statement.</summary>
sealed class Rows
{
    public readonly Dictionary<int, Row> By = new();
    public readonly Dictionary<SyntaxNode, List<Row>> Before = new(), After = new(), Some = new(), True = new();
    public readonly List<Row> Tail = new();
    public readonly List<Piece> Parts = new();
    public int Got, Last; // the last line that runs whatever happens, and the last one
    public string Dim = ""; // stands for the end of the statement if it isn't always known how far it got
}

/// <summary>
/// FileWeaver changes one file. It only inserts text, never a line break, so that lines stay what they are.
/// Edits at one place keep their order: a node adds what comes before it first and what comes after it last.
/// </summary>
sealed class FileWeaver
{
    const string R = "global::Codetrace.Rt.";

    readonly CSharpCompilation compilation;
    readonly SemanticModel model;
    readonly SourceText text;
    readonly Func<int, int> level;
    readonly Func<string, bool> hide;
    readonly string file;
    readonly int fnBase, segBase;
    readonly List<(int at, int cut, string s)> edits = new();
    readonly Dictionary<string, int> lambdas = new();
    readonly List<string> skipped = new();
    public readonly SyntaxTree Tree;
    public readonly string Path;
    public readonly List<Fn> Fns = new();
    public int Segs;

    public FileWeaver(CSharpCompilation c, SyntaxTree t, string path, string file, int fn, int seg, Func<int, int> level, Func<string, bool> hide, List<string> tests)
    {
        this.tests = tests;
        (compilation, Tree, Path, this.file, fnBase, segBase, this.level, this.hide) = (c, t, path, file, fn, seg, level, hide);
        model = c.GetSemanticModel(t);
        text = t.GetText();
        hidden = t.Options is CSharpParseOptions { LanguageVersion: >= (LanguageVersion)1000 } && c.GetTypeByMetadataName("System.Diagnostics.StackTraceHiddenAttribute") is { DeclaredAccessibility: Accessibility.Public };
    }

    readonly List<string> tests; // that are to run: type, tab, method
    bool OfTest(IMethodSymbol m)
    {
        for (var t = m.ContainingType; t != null; t = t.ContainingType)
        {
            var n = Full(t);
            if (tests.Any(x => x.StartsWith(n + "\t", StringComparison.Ordinal))) return true;
        }
        return m.MethodKind == MethodKind.Ordinary && tests.Any(x => x.EndsWith("\t" + m.Name, StringComparison.Ordinal)); // of a base
    }

    // ---- text

    void Add(int at, string s) => edits.Add((at, 0, s));
    void Replace(TextSpan at, string s) => edits.Add((at.Start, at.Length, s));

    public string Text()
    {
        var b = new StringBuilder();
        var from = 0;
        foreach (var e in edits.OrderBy(e => e.at)) // it is stable
        {
            b.Append(text.ToString(TextSpan.FromBounds(from, e.at))).Append(e.s);
            from = e.at + e.cut;
        }
        return b.Append(text.ToString(TextSpan.FromBounds(from, text.Length))).ToString();
    }

    /// <summary>Original is where a place in the new text was in the old one.</summary>
    public int Original(int at)
    {
        var shift = 0;
        foreach (var e in edits.OrderBy(e => e.at))
        {
            if (e.at + shift + e.s.Length > at) return e.at + shift > at ? at - shift : e.at;
            shift += e.s.Length - e.cut;
        }
        return at - shift;
    }

    /// <summary>Pos is a place as the recorder is told of it: the line, and the column above bit 20, or 0 if either is too large.</summary>
    int Pos(int at)
    {
        var l = text.Lines.GetLineFromPosition(at);
        var col = Encoding.UTF8.GetByteCount(text.ToString(TextSpan.FromBounds(l.Start, at))) + 1 + (l.LineNumber == 0 ? Mark : 0);
        return l.LineNumber + 1 >= 1 << 20 ? 0 : l.LineNumber + 1 | (col < 1 << 11 ? col << 20 : 0);
    }
    int Pos(SyntaxNode n) => Pos(n.SpanStart);
    static bool Same(int a, int b) => Low(a) == Low(b);
    static int Low(int at) => at & (1 << 20) - 1; // the line
    int Mark => mark ??= File.ReadAllBytes(Path) is [0xef, 0xbb, 0xbf, ..] ? 3 : 0; // the sign at the start of a file, which Roslyn leaves out
    int? mark;
    int Line(int at) => text.Lines.GetLineFromPosition(at).LineNumber + 1;
    int Line(SyntaxNode n) => Line(n.SpanStart);
    string At(int at)
    {
        var l = text.Lines.GetLineFromPosition(at);
        return "[" + (l.LineNumber + 1) + "," + (Encoding.UTF8.GetByteCount(text.ToString(TextSpan.FromBounds(l.Start, at))) + 1 + (l.LineNumber == 0 ? Mark : 0)) + "]";
    }

    static string Str(string s) => SymbolDisplay.FormatLiteral(s, true);

    // ---- types

    static readonly SymbolDisplayFormat full = SymbolDisplayFormat.FullyQualifiedFormat;

    /// <summary>TypeName is how the code can name a type that values pass a generic method as, or null.</summary>
    static string? TypeName(ITypeSymbol? t)
    {
        if (t == null || t.SpecialType == SpecialType.System_Void || t.TypeKind == TypeKind.Dynamic || RefLike(t) || Static(t) || !Speakable(t)) return null;
        return t.ToDisplayString(full);
    }
    static bool Speakable(ITypeSymbol t) => t switch
    {
        { IsAnonymousType: true } => false,
        IErrorTypeSymbol or IPointerTypeSymbol or IFunctionPointerTypeSymbol => false,
        IArrayTypeSymbol a => Speakable(a.ElementType),
        INamedTypeSymbol n => (n.CanBeReferencedByName || n.IsTupleType) && n.TypeArguments.All(Speakable) && (n.ContainingType == null || Speakable(n.ContainingType)),
        _ => true,
    };
    static bool RefLike(ITypeSymbol t) => t.IsRefLikeType || t is ITypeParameterSymbol && allows?.GetValue(t) is true || t.SpecialType is SpecialType.System_TypedReference or SpecialType.System_ArgIterator or SpecialType.System_RuntimeArgumentHandle;
    static readonly System.Reflection.PropertyInfo? allows = typeof(ITypeParameterSymbol).GetProperty("AllowsRefLikeType"); // Roslyn has it since C# 13
    /// <summary>Static tells an interface with static members that a type has to give. It can't be a type argument.</summary>
    static bool Static(ITypeSymbol t) => t.TypeKind == TypeKind.Interface && t.AllInterfaces.Prepend(t).Any(i => i.GetMembers().Any(m => m is { IsStatic: true, IsAbstract: true }));
    static bool Pointer(ITypeSymbol t) => t is IPointerTypeSymbol or IFunctionPointerTypeSymbol;

    /// <summary>Snap is an expression as an object that the recorder can print.</summary>
    static string Snap(string x, ITypeSymbol? t, bool secret = false)
    {
        if (secret) return R + "Secret";
        if (t == null) return "(object)" + x;
        if (Pointer(t)) return R + "T(\"pointer\")";
        if (!RefLike(t)) return "(object)" + x;
        if (t is INamedTypeSymbol { Name: "Span" or "ReadOnlySpan", ContainingNamespace: { Name: "System", ContainingNamespace.IsGlobalNamespace: true } } n)
            return n.TypeArguments[0].SpecialType == SpecialType.System_Char
                ? R + "Chars(" + x + ".Length, " + x + ".Slice(0, global::System.Math.Min(" + x + ".Length, 1000)).ToString())"
                : R + "Items(" + x + ".Length, " + x + ".Slice(0, global::System.Math.Min(" + x + ".Length, 50)).ToArray())";
        return R + "T(" + Str(t.Name + "{…}") + ")";
    }

    // ---- walking the file

    sealed class Ctx
    {
        public Fn Fn = null!;
        public string Z = "";
        public bool Iterator, Async, Try;
        public int Cur; // the place that the recorder is told of now
        public ITypeSymbol? Result;
        public string[] Outs = Array.Empty<string>(); // code that tells the values of out parameters
        public bool Fin; // in a try with a finally
        public string Ref = "";
        public string Loop = ""; // what tells that the head of the loop around is next
        public bool Poor, Secret;
        public bool Full => Fn.Level <= Level.Few;
        public Rows? Rows; // of the statement, if it goes over several lines
        public bool Late; // it can only be told of after its end
    }

    public void Run()
    {
        var root = (CompilationUnitSyntax)Tree.GetRoot();
        foreach (var (at, s) in Weaver.Lines(Tree)) Replace(at, s);
        var top = root.Members.OfType<GlobalStatementSyntax>().ToList();
        // In a hole of a string :: would start a format
        var holes = root.DescendantNodes().OfType<InterpolationSyntax>().Where(x => !Trivial(x.Expression) || Line(x.Parent!) != Line(x.Parent!.Span.End)).ToList();
        foreach (var x in holes) Add(x.Expression.SpanStart, "(");
        if (top.Count > 0 && model.GetDeclaredSymbol(root) is IMethodSymbol main) TopLevel(top, main);
        foreach (var m in root.Members) Member(m);
        foreach (var x in holes) Add(x.Expression.Span.End, ")");
    }

    void Member(SyntaxNode m)
    {
        switch (m)
        {
            case BaseNamespaceDeclarationSyntax n:
                foreach (var x in n.Members) Member(x);
                break;
            case TypeDeclarationSyntax t:
                if (t.BaseList != null) Lambdas(t.BaseList);
                foreach (var x in t.Members) Member(x);
                break;
            case DestructorDeclarationSyntax d:
                skipped.Add("finalizers, as nothing says when they run");
                break;
            case BaseMethodDeclarationSyntax d:
                if (d is ConstructorDeclarationSyntax { Initializer: { } i })
                {
                    var end = Ahead(i.ArgumentList.Arguments.Select(a => a.Expression));
                    Lambdas(i);
                    end();
                    Explain(i);
                }
                Function(d, model.GetDeclaredSymbol(d), d.Body, d.ExpressionBody);
                break;
            case PropertyDeclarationSyntax p:
                if (p.ExpressionBody != null) Getter(p, p.ExpressionBody);
                else foreach (var a in p.AccessorList!.Accessors) Function(a, model.GetDeclaredSymbol(a), a.Body, a.ExpressionBody);
                if (p.Initializer != null) Initial(p.Initializer, p.Modifiers);
                break;
            case IndexerDeclarationSyntax p:
                if (p.ExpressionBody != null) Getter(p, p.ExpressionBody);
                else foreach (var a in p.AccessorList!.Accessors) Function(a, model.GetDeclaredSymbol(a), a.Body, a.ExpressionBody);
                break;
            case EventDeclarationSyntax { AccessorList: { } l }:
                foreach (var a in l.Accessors) Function(a, model.GetDeclaredSymbol(a), a.Body, a.ExpressionBody);
                break;
            case BaseFieldDeclarationSyntax f:
                foreach (var v in f.Declaration.Variables) if (v.Initializer != null) Initial(v.Initializer, f.Modifiers);
                break;
        }
    }

    void Getter(BasePropertyDeclarationSyntax p, ArrowExpressionClauseSyntax body) => Function(p, (model.GetDeclaredSymbol(p) as IPropertySymbol)?.GetMethod, null, body);

    /// <summary>Lambdas records those in code that isn't part of a recorded function, or can't be changed itself.</summary>
    void Lambdas(SyntaxNode? n)
    {
        if (n == null) return;
        foreach (var c in n.ChildNodes())
            if (c is AnonymousFunctionExpressionSyntax l) Lambda(l);
            else { Lambdas(c); Explain(c); }
    }

    /// <summary>Initial is the first value of a field. A constructor sets it before its body starts.</summary>
    void Initial(EqualsValueClauseSyntax v, SyntaxTokenList of)
    {
        var end = of.Any(SyntaxKind.StaticKeyword) || of.Any(SyntaxKind.ConstKeyword) ? () => { } : Ahead(new[] { v.Value });
        Lambdas(v);
        end();
    }

    /// <summary>Ahead tells the recorder that what comes, one after the other, belongs to a constructor that hasn't started. What it gives has to be called after them.</summary>
    Action Ahead(IEnumerable<ExpressionSyntax> all)
    {
        var l = all.ToList();
        if (!l.Any(e => Runs(e, true))) return () => { };
        foreach (var e in l)
        {
            var t = model.GetTypeInfo(e).ConvertedType;
            if (e is not (RefExpressionSyntax or DeclarationExpressionSyntax or InitializerExpressionSyntax or AnonymousFunctionExpressionSyntax) && e.Parent is not ArgumentSyntax { RefKindKeyword.RawKind: not 0 }
                && !(e is InterpolatedStringExpressionSyntax && t?.SpecialType != SpecialType.System_String) && TypeName(t) is { } n)
            {
                Add(e.SpanStart, R + "Q<" + n + ">(" + R + "I(), ");
                return () => Add(e.Span.End, ")");
            }
            if (Runs(e, true)) break;
        }
        return () => { };
    }

    /// <summary>Runs tells whether an expression may run code of the project's. With own, what .NET itself does doesn't count.</summary>
    bool Runs(SyntaxNode e, bool own) => e.DescendantNodesAndSelf(x => x is not AnonymousFunctionExpressionSyntax).Any(x =>
    {
        if (x is PropertyPatternClauseSyntax) return !own;
        if (x is not (InvocationExpressionSyntax or BaseObjectCreationExpressionSyntax or IdentifierNameSyntax or ElementAccessExpressionSyntax or BinaryExpressionSyntax or CastExpressionSyntax or PrefixUnaryExpressionSyntax)) return false;
        var s = model.GetSymbolInfo(x).Symbol;
        if (x is IdentifierNameSyntax ? s is not IPropertySymbol : s is not (IPropertySymbol or IMethodSymbol { MethodKind: not MethodKind.BuiltinOperator })) return false;
        return !own || !Net(s!.ContainingAssembly) || x is InvocationExpressionSyntax { ArgumentList: var l } && l.Arguments.Any(a => model.GetTypeInfo(a.Expression) is var t && (t.Type ?? t.ConvertedType) is { SpecialType: SpecialType.None } u && !Net(u.ContainingAssembly));
    });
    static bool Net(IAssemblySymbol? a) => a != null && (a.Name.StartsWith("System", StringComparison.Ordinal) || a.Name is "mscorlib" or "netstandard");

    // ---- names

    static string TypePath(INamedTypeSymbol? t)
    {
        var s = "";
        for (; t != null; t = t.ContainingType) s = t.Name + (t.TypeParameters.Length > 0 ? "<" + string.Join(",", t.TypeParameters.Select(p => p.Name)) + ">" : "") + (s == "" ? "" : ".") + s;
        return s;
    }
    static string Short(ITypeSymbol t) => t switch
    {
        IArrayTypeSymbol a => Short(a.ElementType) + "[]",
        INamedTypeSymbol { OriginalDefinition.SpecialType: SpecialType.System_Nullable_T } n => Short(n.TypeArguments[0]) + "?",
        INamedTypeSymbol { IsGenericType: true, IsTupleType: false } n => n.Name + "<" + string.Join(",", n.TypeArguments.Select(Short)) + ">",
        _ => t.ToDisplayString(SymbolDisplayFormat.CSharpShortErrorMessageFormat).Replace(" ", ""),
    };

    string NameOf(IMethodSymbol m)
    {
        var type = TypePath(m.ContainingType);
        string n;
        switch (m.MethodKind)
        {
            case MethodKind.LocalFunction:
                var up = m.ContainingSymbol;
                while (up is IMethodSymbol { MethodKind: MethodKind.AnonymousFunction }) up = up.ContainingSymbol;
                return (up is IMethodSymbol u ? NameOf(u) : type) + "." + m.Name;
            case MethodKind.Constructor: n = "new"; break;
            case MethodKind.StaticConstructor: return type + ".static";
            case MethodKind.PropertyGet or MethodKind.PropertySet or MethodKind.EventAdd or MethodKind.EventRemove:
                var p = m.AssociatedSymbol!;
                n = (p is IPropertySymbol { IsIndexer: true } ? "this" : Last(p.Name)) + m.MethodKind switch { MethodKind.PropertyGet => ".get", MethodKind.PropertySet => ".set", MethodKind.EventAdd => ".add", _ => ".remove" };
                break;
            case MethodKind.UserDefinedOperator or MethodKind.Conversion: n = m.Name; break; // op_Addition, as in every other tool
            case MethodKind.ExplicitInterfaceImplementation: n = Last(m.Name); break;
            default: n = m.Name; break;
        }
        var own = m.ExplicitInterfaceImplementations.Select(x => x.ContainingType).Concat((m.AssociatedSymbol as IPropertySymbol)?.ExplicitInterfaceImplementations.Select(x => x.ContainingType) ?? Array.Empty<INamedTypeSymbol>()).FirstOrDefault();
        if (own != null) n = own.Name + "." + n;
        if (m.IsImplicitlyDeclared || m.ContainingType == null) return type + "." + n;
        var same = m.ContainingType.GetMembers().OfType<IMethodSymbol>().Where(x => !x.IsImplicitlyDeclared && x.Name == m.Name && x.MethodKind == m.MethodKind && (x.AssociatedSymbol as IPropertySymbol)?.IsIndexer == (m.AssociatedSymbol as IPropertySymbol)?.IsIndexer).ToList();
        if (same.Count > 1 && m.AssociatedSymbol is not IPropertySymbol { IsIndexer: false })
        {
            string Types(IMethodSymbol x) => "[" + string.Join(",", x.Parameters.Select(q => Short(q.Type))) + (m.MethodKind == MethodKind.Conversion ? ":" + Short(x.ReturnType) : "") + "]";
            if (same.Count(x => Types(x) == Types(m)) > 1 && m.Arity > 0) n += "<" + string.Join(",", m.TypeParameters.Select(x => x.Name)) + ">";
            n += Types(m);
        }
        return type + "." + n;
    }
    static string Last(string s) => s[(s.LastIndexOf('.') + 1)..];
    static string Pkg(ISymbol m) => m.ContainingNamespace is { IsGlobalNamespace: false } n ? n.ToDisplayString() : "";

    /// <summary>Around is the named function that a lambda is in, or the type.</summary>
    (string name, bool function) Around(SyntaxNode n)
    {
        for (var s = model.GetEnclosingSymbol(n.SpanStart); s != null; s = s.ContainingSymbol)
        {
            if (s is IMethodSymbol { MethodKind: not MethodKind.AnonymousFunction, IsImplicitlyDeclared: false } m) return (NameOf(m), true);
            if (s is IMethodSymbol { Name: "<Main>$" }) return ("Program.Main", true);
            if (s is INamedTypeSymbol t) return (TypePath(t), false);
        }
        return ("", false);
    }

    // ---- functions

    Fn New(SyntaxNode n, string name, string pkg, bool lit, string of, int line, int body, int end, int lv)
    {
        var f = new Fn { Id = fnBase + Fns.Count, Name = name, Pkg = pkg, Lit = lit, Of = of, Line = line, Body = body, End = end, Start = n.SpanStart, Stop = n.Span.End, Level = lv };
        Fns.Add(f);
        return f;
    }
    int Seg(Fn f, int a, int b) => Piece(f, a, b).Id;
    Piece Piece(Fn f, int a, int b)
    {
        var s = new Piece { Id = segBase + Segs++, A = a, B = b };
        f.Segs.Add(s);
        return s;
    }

    void TopLevel(List<GlobalStatementSyntax> all, IMethodSymbol m)
    {
        var first = all[0];
        var lv = level(first.SpanStart);
        if (lv >= Level.None) { skipped.Add("Program.Main"); return; }
        var f = New(first, "Program.Main", "", false, "", Line(first), Line(first), Line(all[^1].Span.End), lv);
        f.Stop = all[^1].Span.End;
        f.Params.Add("args");
        if (Value(m) != null) f.Results.Add("");
        var c = new Ctx { Fn = f, Z = "zz" + f.Id, Async = m.IsAsync, Result = Value(m) };
        Seg(f, first.SpanStart, f.Stop);
        Add(first.SpanStart, Head(c, c.Async ? 1 : 0, "new object[] { (object)args }"));
        List(all.Select(g => g.Statement).ToList(), f.Stop, c);
        Add(f.Stop, Tail(c, "new object[] { (object)args }"));
    }

    /// <summary>Value is the type of what a function's return statements give, or null if they give nothing.</summary>
    ITypeSymbol? Value(IMethodSymbol m)
    {
        if (!m.IsAsync) return m.ReturnsVoid ? null : m.ReturnType;
        return m.ReturnType is INamedTypeSymbol { Arity: 1 } t ? t.TypeArguments[0] : null;
    }

    /// <summary>Tail tells the end of a call. An exception is seen by a filter that never catches, so that nothing happens in another order.</summary>
    static string Tail(Ctx c, string after) => (c.Iterator ? " }" : " } catch (global::System.Exception zze" + c.Fn.Id + ") when (" + R + "P(" + c.Z + ", zze" + c.Fn.Id + ")) { throw; }")
        + " finally { " + R + "X(" + c.Z + (after == "" ? "" : ", " + c.Z + ".On ? " + after + " : null") + "); }";
    static string Head(Ctx c, int flags, string given)
    {
        var a = "(" + c.Fn.Id + ", " + flags;
        c.Fn.Flags = flags;
        return "var " + c.Z + " = " + R + "Z" + a + ") ?? " + R + "E" + a + (given == "" ? "" : ", " + given) + "); try { ";
    }

    void Lambda(AnonymousFunctionExpressionSyntax l)
    {
        if (InTree(l)) return;
        Function(l, model.GetSymbolInfo(l).Symbol as IMethodSymbol, l.Block, null, l.ExpressionBody);
    }

    /// <summary>InTree tells whether a lambda is only data, for a library to read.</summary>
    bool InTree(SyntaxNode l)
    {
        if (Tree(model.GetTypeInfo(l).ConvertedType)) return true;
        return l.Ancestors().OfType<QueryBodySyntax>().Any(q => q.DescendantNodes(x => x is not AnonymousFunctionExpressionSyntax).Any(x =>
            (x is QueryClauseSyntax k ? model.GetQueryClauseInfo(k).OperationInfo.Symbol : x is SelectOrGroupClauseSyntax or OrderingSyntax ? model.GetSymbolInfo(x).Symbol : null) is IMethodSymbol m && m.Parameters.Any(p => Tree(p.Type))));
        static bool Tree(ITypeSymbol? t)
        {
            for (; t != null; t = t.BaseType) if (t.Name is "Expression" or "LambdaExpression" && t.ContainingNamespace?.ToDisplayString() == "System.Linq.Expressions") return true;
            return false;
        }
    }

    static bool Yields(SyntaxNode body) => body.DescendantNodes(x => x == body || x is not (AnonymousFunctionExpressionSyntax or LocalFunctionStatementSyntax)).Any(x => x is YieldStatementSyntax);

    void Function(SyntaxNode n, IMethodSymbol? m, BlockSyntax? block, ArrowExpressionClauseSyntax? arrow, ExpressionSyntax? bare = null)
    {
        SyntaxNode? body = (SyntaxNode?)block ?? arrow?.Expression ?? bare;
        if (body == null || m == null) return;
        var lit = m.MethodKind == MethodKind.AnonymousFunction;
        var (of, named) = lit ? Around(n) : ("", false);
        string name;
        if (lit)
        {
            lambdas.TryGetValue(Pkg(m) + of, out var k);
            lambdas[Pkg(m) + of] = ++k;
            name = of + ".lambda" + k;
        }
        else name = NameOf(m);
        var lv = level(n.SpanStart);
        if (block != null && block.CloseBraceToken.IsMissing) lv = Level.None;
        if (lv >= Level.None) { skipped.Add(name); return; }

        SyntaxToken start = n.GetFirstToken();
        if (n is MemberDeclarationSyntax { AttributeLists.Count: > 0 } d) start = d.AttributeLists.Last().GetLastToken().GetNextToken();
        else if (n is AccessorDeclarationSyntax { AttributeLists.Count: > 0 } a) start = a.AttributeLists.Last().GetLastToken().GetNextToken();
        else if (n is LocalFunctionStatementSyntax { AttributeLists.Count: > 0 } lf) start = lf.AttributeLists.Last().GetLastToken().GetNextToken();
        var opens = block?.OpenBraceToken.SpanStart ?? arrow?.ArrowToken.SpanStart ?? ((LambdaExpressionSyntax)n).ArrowToken.SpanStart;
        var f = New(n, name, Pkg(m), lit, named ? of : "", Line(start.SpanStart), Line(opens), Line(body.Span.End), lv);
        var c = new Ctx { Fn = f, Z = "zz" + f.Id, Async = m.IsAsync, Iterator = block != null && Yields(block), Cur = f.Body };
        c.Result = c.Iterator ? null : Value(m);
        c.Ref = m.ReturnsByRefReadonly ? "ref readonly " : "ref ";

        List<string> before = new(), after = new(), outs = new();
        c.Secret = hide(name) || lit && hide(of);
        void Value2(string x, ITypeSymbol t, bool now, bool secret) { before.Add(now ? Snap(x, t, secret) : R + "T(\"…\")"); after.Add(now ? Snap(x, t, secret) : R + "Same"); }
        if (!m.IsStatic && !lit && m.MethodKind != MethodKind.LocalFunction && m.ContainingType is { } own && !(m.MethodKind == MethodKind.Constructor && own.IsValueType) && own.TypeKind is TypeKind.Class or TypeKind.Struct or TypeKind.Interface) // not in an extension block
        {
            f.Recv = true;
            f.Params.Add("this");
            // A copy of a struct in an iterator or an async method is what it works on, too
            if (own.TypeKind == TypeKind.Interface || !RefLike(own)) Value2("this", own, true, false); else { before.Add(R + "T(" + Str(own.Name + "{…}") + ")"); after.Add(R + "Same"); }
        }
        foreach (var p in m.Parameters)
        {
            var x = "@" + p.Name;
            if (p.Name == "" || p.Name[0] == '<' || p.IsDiscard) { f.Params.Add("_"); before.Add(R + "T(\"…\")"); after.Add(R + "Same"); continue; }
            if (p.RefKind == RefKind.Out)
            {
                outs.Add(R + "O(" + c.Z + ", " + f.Params.Count + ", " + Snap(x, p.Type, c.Secret || hide(p.Name)) + ")");
                Value2(x, p.Type, false, false);
            }
            else Value2(x, p.Type, true, c.Secret || hide(p.Name));
            f.Params.Add(p.Name);
        }
        c.Outs = outs.ToArray();
        if (Value(m) != null && !c.Iterator) f.Results.Add("");

        var flags = (c.Async ? 1 : 0) | (c.Iterator ? 2 : 0) | (m.MethodKind == MethodKind.Constructor ? 4 : 0) | (c.Secret ? 8 : 0) | (OfTest(m) ? 32 : 0);
        var opened = 0;
        if (m.MethodKind == MethodKind.Constructor)
        {
            f.Ctor = Made(m);
            opened = n is ConstructorDeclarationSyntax { Initializer: { } first } ? first.SpanStart : start.SpanStart; // it can be left before its body
            f.At = Pos(opened);
            if (m.ContainingType.TypeKind == TypeKind.Class) flags |= 64;
            if (n is ConstructorDeclarationSyntax { Initializer.RawKind: (int)SyntaxKind.ThisConstructorInitializer }) flags |= 128;
        }
        var head = Head(c, flags, before.Count == 0 ? "" : "new object[] { " + string.Join(", ", before) + " }");
        var post = after.Count == 0 ? "" : "new object[] { " + string.Join(", ", after) + " }";
        var tail = Tail(c, post);
        if (block != null)
        {
            Seg(f, opened > 0 ? opened : block.OpenBraceToken.Span.End, block.CloseBraceToken.SpanStart);
            Add(block.OpenBraceToken.Span.End, " " + head);
            if (n is ConstructorDeclarationSyntax { Initializer: { } init } && lv < Level.Calls)
            {
                c.Late = true;
                Over(init, init.SpanStart, init.Span.End, c, () => { Add(block.OpenBraceToken.Span.End, Tail(c)); (f.Got, f.Dim) = (c.Rows?.Got ?? 0, c.Rows?.Last ?? 0); }, tail: true);
                c.Late = false;
            }
            List(block.Statements, block.CloseBraceToken.SpanStart, c);
            if (c.Outs.Length > 0 && Ends(block)) Add(block.CloseBraceToken.SpanStart, string.Join("; ", c.Outs) + "; ");
            if (c.Iterator) Add(block.CloseBraceToken.SpanStart, R + "Ok(" + c.Z + "); ");
            Add(block.CloseBraceToken.SpanStart, tail + " ");
            return;
        }
        var e = (ExpressionSyntax)body;
        var arrowEnd = arrow?.ArrowToken.Span.End ?? ((LambdaExpressionSyntax)n).ArrowToken.Span.End;
        Seg(f, opened > 0 ? opened : bare != null ? e.SpanStart : arrowEnd, e.Span.End);
        Point(e.SpanStart, c);
        var getter = n is BasePropertyDeclarationSyntax;
        if (arrow != null) Replace(arrow.ArrowToken.Span, (getter ? "{ get " : "") + "{ " + head);
        else Add(e.SpanStart, "{ " + head);
        Over(e, e.SpanStart, e.Span.End, c, () =>
        {
            Set(e, c);
            if (e is ThrowExpressionSyntax t)
            {
                Expr(t.Expression, c);
                Add(e.Span.End, ";" + tail + " }");
            }
            else if (c.Result == null)
            {
                Spawning(e, c, () => Expr(e, c, true));
                Add(e.Span.End, "; " + Tail(c) + Assigned(e, c, e) + string.Concat(c.Outs.Select(x => x + "; ")) + tail + " }");
            }
            else
            {
                Return(e, m.ReturnsByRef || m.ReturnsByRefReadonly, c);
                Add(e.Span.End, ";" + tail + " }");
            }
        }, tail: c.Result == null && e is not ThrowExpressionSyntax);
        if (arrow != null) // its semicolon goes
        {
            var semi = arrow.GetLastToken().GetNextToken();
            if (semi.IsKind(SyntaxKind.SemicolonToken)) Replace(semi.Span, getter ? " }" : "");
        }
    }

    /// <summary>Made is how the recorder finds a constructor: its type, and which of all it is.</summary>
    static string Made(IMethodSymbol m)
    {
        var t = m.ContainingType;
        var all = t.InstanceConstructors.Where(x => !(t.IsValueType && x.IsImplicitlyDeclared)).ToList();
        var target = m.ContainingAssembly.GetAttributes().FirstOrDefault(a => a.AttributeClass?.Name == "TargetFrameworkAttribute")?.ConstructorArguments.FirstOrDefault().Value; // a test can load two builds of one project
        return m.ContainingAssembly.Name + "|" + target + "|" + Full(t) + "#" + all.FindIndex(x => SymbolEqualityComparer.Default.Equals(x, m)) + "/" + all.Count;
    }
    static string Full(INamedTypeSymbol t)
    {
        var n = t.MetadataName;
        for (var u = t.ContainingType; u != null; u = u.ContainingType) n = u.MetadataName + "+" + n;
        return t.ContainingNamespace is { IsGlobalNamespace: false } s ? s.ToDisplayString() + "." + n : n;
    }

    bool Ends(StatementSyntax s)
    {
        try { return model.AnalyzeControlFlow(s) is not { Succeeded: true, EndPointIsReachable: false }; } catch (ArgumentException) { return true; }
    }

    /// <summary>Return hands the result of an expression to the recorder. What is before the expression says return, unless it is a function's only one.</summary>
    void Return(ExpressionSyntax e, bool byRef, Ctx c)
    {
        var arrow = e.Parent is not ReturnStatementSyntax;
        var outs = string.Concat(c.Outs.Select(x => ", " + x));
        if (e is RefExpressionSyntax || byRef)
        {
            var v = "zzr" + e.SpanStart;
            var pre = arrow ? "" : "{ ";
            Add(arrow ? e.SpanStart : e.Parent!.SpanStart, pre + c.Ref + "var " + v + " = ");
            if (!arrow) Replace(((ReturnStatementSyntax)e.Parent!).ReturnKeyword.Span, "");
            Children(e, c);
            Add(e.Span.End, "; " + R + "Res(" + c.Z + ", " + Snap(v, c.Result, c.Secret) + "); return ref " + v + (arrow ? "" : "; }"));
            if (!arrow) Replace(((ReturnStatementSyntax)e.Parent!).SemicolonToken.Span, "");
            return;
        }
        if (c.Result != null && (RefLike(c.Result) || Static(c.Result)))
        {
            var v = "zzr" + e.SpanStart;
            var t = c.Result.ToDisplayString(full);
            if (arrow) Add(e.SpanStart, t + " " + v + " = ");
            else Replace(((ReturnStatementSyntax)e.Parent!).ReturnKeyword.Span, "{ " + t + " " + v + " =");
            Expr(e, c);
            Add(e.Span.End, "; " + R + "Res(" + c.Z + ", " + Snap(v, c.Result, c.Secret) + ");" + string.Concat(c.Outs.Select(x => " " + x + ";")) + " return " + v);
            if (!arrow) Add(((ReturnStatementSyntax)e.Parent!).SemicolonToken.Span.End, " }");
            return;
        }
        if (arrow) Add(e.SpanStart, "return ");
        var dyn = model.GetTypeInfo(e).Type?.TypeKind == TypeKind.Dynamic;
        var type = TypeName(c.Result);
        if (c.Result?.TypeKind == TypeKind.Dynamic) type = "object";
        else if (type == null && c.Result != null && Pointer(c.Result)) { Expr(e, c); return; }
        Add(e.SpanStart, R + (c.Secret ? "Hidden" : "R") + (type == null ? "" : "<" + type + ">") + "(" + c.Z + ", " + (dyn ? "(" + (type ?? "object") + ")(" : ""));
        Expr(e, c);
        Add(e.Span.End, (dyn ? ")" : "") + outs + ")");
    }

    // ---- statements

    /// <summary>Set tells the recorder the line of what comes next.</summary>
    void Set(SyntaxNode n, Ctx c, int at = -1)
    {
        c.Cur = Place(n);
        if (at < 0) at = n.SpanStart;
        if (c.Rows is not { } r) { Add(at, c.Z + ".L = " + c.Cur + "; "); return; }
        if (Low(c.Cur) > Low(r.Got)) c.Cur = Low(Pos(n)) > Low(r.Got) ? Pos(at) : Pos(n);
        Add(at, c.Z + ".L = " + c.Cur + "; " + R + "To(" + c.Z + ", " + c.Cur + ", " + r.Got + ", " + r.Dim + "); ");
    }

    int Place(SyntaxNode n) => CallAt(n as ExpressionSyntax) is var l && l > 0 ? l : Pos(n);

    /// <summary>CallAt is the place of the name of a call, where people look for it.</summary>
    int CallAt(ExpressionSyntax? e)
    {
        while (e is AwaitExpressionSyntax or ParenthesizedExpressionSyntax) e = e is AwaitExpressionSyntax a ? a.Expression : ((ParenthesizedExpressionSyntax)e).Expression;
        return e switch
        {
            InvocationExpressionSyntax { Expression: MemberAccessExpressionSyntax m } => Pos(m.Name),
            InvocationExpressionSyntax or BaseObjectCreationExpressionSyntax => Pos(e),
            _ => 0,
        };
    }

    void Point(int at, Ctx c) => c.Fn.Points.Add(at);

    static bool Jumps(StatementSyntax s) => s.DescendantNodesAndSelf(x => x is not (AnonymousFunctionExpressionSyntax or LocalFunctionStatementSyntax)).Any(x => x is IfStatementSyntax or WhileStatementSyntax or DoStatementSyntax
        or ForStatementSyntax or CommonForEachStatementSyntax or SwitchStatementSyntax or TryStatementSyntax or ReturnStatementSyntax or BreakStatementSyntax or ContinueStatementSyntax or GotoStatementSyntax or YieldStatementSyntax or LabeledStatementSyntax);
    static bool Throws(StatementSyntax s) => s is not LocalFunctionStatementSyntax && s.DescendantNodesAndSelf(x => x is not AnonymousFunctionExpressionSyntax).Any(x => x is InvocationExpressionSyntax or BaseObjectCreationExpressionSyntax
        or MemberAccessExpressionSyntax or ElementAccessExpressionSyntax or AwaitExpressionSyntax or CastExpressionSyntax or ThrowExpressionSyntax or BinaryExpressionSyntax or AssignmentExpressionSyntax or IdentifierNameSyntax);

    string Starts(int seg, int at, Ctx c) { c.Cur = at; return R + "B(" + c.Z + ", " + seg + ", " + at + "); "; }

    void List(IReadOnlyList<StatementSyntax> l, int end, Ctx c)
    {
        var open = false;
        for (var i = 0; i < l.Count; i++)
        {
            var s = l[i];
            open = open || i > 0 && c.Fn.Level < Level.Calls && (Jumps(l[i - 1]) || c.Try && Throws(l[i - 1]));
            if (open && s is not (LocalFunctionStatementSyntax or LabeledStatementSyntax))
            {
                Add(s.SpanStart, Starts(Seg(c.Fn, s.SpanStart, end), Pos(s), c));
                open = false;
            }
            dim = false;
            Stmt(s, c, end);
            if (s is LabeledStatementSyntax) open = false;
            open |= dim && c.Fn.Level < Level.Calls;
        }
    }

    /// <summary>Inner is where a block has something of its own. The line of its brace may be a condition's, which can throw after a round of it.</summary>
    int Inner(BlockSyntax b, SyntaxNode? of = null) => b.OpenBraceToken.GetNextToken() is var x && of != null && Line(x.SpanStart) == Line(of) ? of.SpanStart : x.SpanStart;

    /// <summary>Body is a statement that runs or doesn't. More is what to tell at its start.</summary>
    int Body(StatementSyntax s, Ctx c, Func<StatementSyntax, string>? more = null, bool seg = true, string last = "")
    {
        var id = -1;
        if (s is BlockSyntax b)
        {
            var at = b.OpenBraceToken.Span.End;
            if (seg) Add(at, " " + Starts(id = Seg(c.Fn, Inner(b), b.CloseBraceToken.SpanStart), Pos(at), c));
            if (more != null) Add(at, " " + more(s));
            List(b.Statements, b.CloseBraceToken.SpanStart, c);
            if (last != "" && Ends(b)) Add(b.CloseBraceToken.SpanStart, last);
            return id;
        }
        Add(s.SpanStart, "{ " + (seg ? Starts(id = Seg(c.Fn, s.SpanStart, s.Span.End), Pos(s), c) : "") + more?.Invoke(s));
        Stmt(s, c, s.Span.End);
        if (last != "" && Ends(s)) Add(s.Span.End, " " + last);
        Add(s.Span.End, " }");
        return id;
    }

    void Loop(StatementSyntax s, StatementSyntax body, int seg, Ctx c) => c.Fn.Loops.Add((Line(s), Line(body), Line(s.Span.End), seg));

    /// <summary>Condition of a loop, which is asked again after each round.</summary>
    void Condition(ExpressionSyntax? e, Ctx c, string? first = null)
    {
        if (e == null || model.GetConstantValue(e).HasValue) return;
        if (!c.Full) { Lambdas2(e, c); return; }
        c.Cur = Place(e);
        if (c.Rows is { } r)
        {
            if (Low(c.Cur) > Low(r.Got)) c.Cur = r.Got;
            first = (first == null ? "" : first + " && ") + R + "To(" + c.Z + ", " + c.Cur + ", " + r.Got + ", " + r.Dim + ")";
        }
        else first ??= R + "L(" + c.Z + ", " + c.Cur + ")";
        var vars = e.DescendantNodes(x => x is not AnonymousFunctionExpressionSyntax).Any(x => x is SingleVariableDesignationSyntax or AssignmentExpressionSyntax or ArgumentSyntax { RefKindKeyword.RawKind: (int)SyntaxKind.OutKeyword }); // what they set has to be known afterwards
        var t = model.GetTypeInfo(e).Type;
        if (vars && t?.SpecialType == SpecialType.System_Boolean) { Add(e.SpanStart, first + " && ("); Expr(e, c); Add(e.Span.End, ")"); }
        else if (!vars && TypeName(t) is { } n) { Add(e.SpanStart, R + "Q<" + n + ">(" + first + ", "); Expr(e, c); Add(e.Span.End, ")"); }
        else Expr(e, c);
    }

    void Stmt(StatementSyntax s, Ctx c, int end)
    {
        if (c.Fn.Level >= Level.Calls)
        {
            if (!c.Poor) { skipped.Add("which lines of " + c.Fn.Name + " ran, only its calls"); Piece(c.Fn, s.SpanStart, c.Fn.Stop).Dim = true; }
            c.Poor = true;
            Poor(s, c);
            return;
        }
        switch (s)
        {
            case BlockSyntax b: List(b.Statements, b.CloseBraceToken.SpanStart, c); break;
            case LocalFunctionStatementSyntax f: Function(f, model.GetDeclaredSymbol(f) as IMethodSymbol, f.Body, f.ExpressionBody); break;
            case LabeledStatementSyntax l:
                Add(l.Statement.SpanStart, Starts(Seg(c.Fn, l.SpanStart, end), Pos(l.Statement), c));
                Stmt(l.Statement, c, end);
                break;
            case LocalDeclarationStatementSyntax d: Declaration(d, c); break;
            case ExpressionStatementSyntax e:
                Point(s.SpanStart, c);
                Over(s, s.SpanStart, s.Span.End, c, () =>
                {
                    Set(e.Expression, c);
                    Spawning(e.Expression, c, () => Expr(e.Expression, c, true));
                    Add(s.Span.End, " " + Tail(c) + Assigned(e.Expression, c, s));
                }, tail: true);
                break;
            case ReturnStatementSyntax r:
                Point(s.SpanStart, c);
                if (r.Expression != null) Over(r, r.SpanStart, r.Span.End, c, () => { Set(r.Expression, c, r.SpanStart); Return(r.Expression, false, c); });
                else Set(r, c);
                if (r.Expression != null) break;
                if (c.Outs.Length > 0 || c.Fin) Add(r.SpanStart, string.Concat(c.Outs.Select(x => x + "; ")) + (c.Fin ? R + "Ok(" + c.Z + "); " : ""));
                break;
            case ThrowStatementSyntax t:
                Point(s.SpanStart, c);
                Over(t, t.SpanStart, t.Span.End, c, () =>
                {
                    Set(t, c);
                    if (t.Expression != null) Expr(t.Expression, c);
                });
                break;
            case YieldStatementSyntax y:
                Point(s.SpanStart, c);
                Over(y, y.SpanStart, y.Span.End, c, () =>
                {
                    Set(y, c);
                    if (y.Expression == null) Add(y.SpanStart, R + "Ok(" + c.Z + "); "); else Yield(y, y.Expression, c);
                });
                break;
            case BreakStatementSyntax or GotoStatementSyntax: Point(s.SpanStart, c); if (c.Fin && Leaves(s)) Add(s.SpanStart, R + "Ok(" + c.Z + "); "); break;
            case ContinueStatementSyntax: Point(s.SpanStart, c); if (c.Fin && Leaves(s)) Add(s.SpanStart, R + "Ok(" + c.Z + "); "); Add(s.SpanStart, c.Loop); break;
            case IfStatementSyntax i:
                Point(s.SpanStart, c);
                Over(i, i.SpanStart, i.Condition.Span.End, c, () => { Set(i.Condition, c, i.SpanStart); Expr(i.Condition, c); });
                Body(i.Statement, c, x => Known(i.Condition, x, c));
                if (i.Else != null) Body(i.Else.Statement, c, x => Known(i.Condition, x, c));
                if (!Ends(i.Statement)) Add(i.Span.End, " " + Known(i.Condition, i, c, true));
                break;
            case WhileStatementSyntax w:
                Over(w, w.SpanStart, w.Condition.Span.End, c, () => { Set(w.Condition, c, w.SpanStart); Condition(w.Condition, c); }, true);
                Loop(w, w.Statement, InLoop("", c, () => Body(w.Statement, c, x => Known(w.Condition, x, c))), c);
                break;
            case DoStatementSyntax w:
                Set(w, c);
                var head = "";
                var late = !c.Full || model.GetConstantValue(w.Condition).HasValue; // then the end of a round tells
                if (late) Over(w, w.WhileKeyword.SpanStart, w.Condition.Span.End, c, () =>
                {
                    var p = Pos(w.WhileKeyword.SpanStart);
                    head = R + "B(" + c.Z + ", " + Seg(c.Fn, w.WhileKeyword.SpanStart, w.Condition.Span.End) + ", " + p + "); " + (c.Rows is { } r ? R + "To(" + c.Z + ", " + p + ", " + r.Got + ", " + r.Last + "); " : "");
                }, true);
                var seg = InLoop(head, c, () => Body(w.Statement, c, last: head));
                Loop(w, w.Statement, seg, c);
                if (late) Lambdas2(w.Condition, c);
                else Over(w, w.WhileKeyword.SpanStart, w.Condition.Span.End, c, () =>
                    Condition(w.Condition, c, R + "B(" + c.Z + ", " + Seg(c.Fn, w.WhileKeyword.SpanStart, w.Condition.Span.End) + ", " + Pos(w.WhileKeyword.SpanStart) + ")"), true);
                break;
            case ForStatementSyntax f:
                Over(f, f.SpanStart, f.FirstSemicolonToken.SpanStart, c, () =>
                {
                    Set(f, c);
                    if (f.Declaration != null) foreach (var v in f.Declaration.Variables) { if (v.Initializer != null) Expr(v.Initializer.Value, c); }
                    foreach (var x in f.Initializers) Expr(x, c, true);
                });
                var on = Line(Math.Max(f.SpanStart, f.FirstSemicolonToken.SpanStart));
                if (f.Condition != null) Over(f, f.Condition.SpanStart, f.Condition.Span.End, c, () => Condition(f.Condition, c), true, first: on);
                if (f.Condition != null) on = Line(f.Condition.Span.End);
                for (var k = 0; k < f.Incrementors.Count; k++)
                {
                    var x = f.Incrementors[k];
                    c.Cur = Pos(x);
                    if (Line(x) != on) Add(x.SpanStart, R + "B(" + c.Z + ", " + Seg(c.Fn, x.SpanStart, x.Span.End) + ", " + c.Cur + "), "); // what comes next is only reached after a round
                    else if (k == 0) Add(x.SpanStart, c.Z + ".L = " + c.Cur + ", ");
                    Over(f, x.SpanStart, x.Span.End, c, () => Expr(x, c, true), true);
                    on = Line(x.Span.End);
                }
                Loop(f, f.Statement, InLoop("", c, () => Body(f.Statement, c, x =>
                {
                    var t = "";
                    if (f.Declaration != null) foreach (var v in f.Declaration.Variables) if (v.Initializer != null || f.Incrementors.Count > 0) t += Var(model.GetDeclaredSymbol(v), Line(v), x, c);
                    foreach (var y in f.Initializers.Concat(f.Incrementors)) t += Known(y, x, c, own: f.Declaration);
                    return t + (f.Condition == null ? "" : Known(f.Condition, x, c));
                })), c);
                break;
            case CommonForEachStatementSyntax f:
                ForEach(f, c);
                break;
            case SwitchStatementSyntax w:
                Point(s.SpanStart, c);
                Over(w, w.SpanStart, w.Expression.Span.End, c, () => { Set(w.Expression, c, w.SpanStart); Expr(w.Expression, c); });
                foreach (var x in w.Sections)
                {
                    foreach (var l in x.Labels) Lambdas(l);
                    var first = x.Statements[0];
                    Add(first.SpanStart, Starts(Seg(c.Fn, first.SpanStart, x.Span.End), Pos(first), c) + string.Concat(x.Labels.Select(l => Known(l, first, c))));
                    List(x.Statements, x.Span.End, c);
                }
                break;
            case TryStatementSyntax t: Try(t, c); break;
            case UsingStatementSyntax u: Using(u, c); break;
            case LockStatementSyntax l:
                Over(l, l.SpanStart, l.Expression.Span.End, c, () => { Set(l.Expression, c, l.SpanStart); Expr(l.Expression, c); });
                Body(l.Statement, c, seg: false);
                break;
            case FixedStatementSyntax f:
                Over(f, f.SpanStart, f.Declaration.Span.End, c, () => { Set(f, c); Lambdas2(f.Declaration, c); });
                Body(f.Statement, c, seg: false);
                break;
            case CheckedStatementSyntax k: List(k.Block.Statements, k.Block.CloseBraceToken.SpanStart, c); break;
            case UnsafeStatementSyntax k: List(k.Block.Statements, k.Block.CloseBraceToken.SpanStart, c); break;
        }
    }

    int InLoop(string head, Ctx c, Func<int> f)
    {
        var was = c.Loop;
        c.Loop = head;
        var r = f();
        c.Loop = was;
        return r;
    }

    ITypeSymbol? Element(YieldStatementSyntax y)
    {
        var m = model.GetEnclosingSymbol(y.SpanStart) as IMethodSymbol;
        return m?.ReturnType is INamedTypeSymbol { Arity: 1 } t ? t.TypeArguments[0] : m?.ReturnType is INamedTypeSymbol ? compilation.ObjectType : null;
    }

    void Yield(YieldStatementSyntax y, ExpressionSyntax e, Ctx c)
    {
        Add(e.SpanStart, R + "Y" + (TypeName(Element(y)) is { } t ? "<" + t + ">" : "") + "(" + c.Z + ", " + Pos(y) + ", ");
        Expr(e, c);
        Add(e.Span.End, ")");
        Add(y.Span.End, " " + R + "Again(" + c.Z + ");");
    }

    /// <summary>Poor is for a function of which only the call and its result are recorded.</summary>
    void Poor(SyntaxNode n, Ctx c)
    {
        switch (n)
        {
            case ReturnStatementSyntax { Expression: { } e }: Return(e, false, c); return;
            case YieldStatementSyntax { Expression: { } e } y:
                var bare = y.Parent is not (BlockSyntax or SwitchSectionSyntax);
                if (bare) Add(y.SpanStart, "{ ");
                Yield(y, e, c);
                if (bare) Add(y.Span.End, " }");
                return;
            case ExpressionSyntax: Lambdas2(n, c); return;
            case LocalFunctionStatementSyntax f: Function(f, model.GetDeclaredSymbol(f) as IMethodSymbol, f.Body, f.ExpressionBody); return;
            case CatchFilterClauseSyntax k: Filter(k, c); return;
        }
        foreach (var x in n.ChildNodes()) Poor(x, c);
    }

    /// <summary>Filter is what decides whether something is caught. It runs while the calls that threw are still there.</summary>
    void Filter(CatchFilterClauseSyntax k, Ctx c)
    {
        var on = Runs(k.FilterExpression, false);
        var e = k.FilterExpression;
        Over(k.Parent!, k.Parent!.SpanStart, k.Span.End, c, () =>
        {
            Add(e.SpanStart, c.Poor ? "(" : R + "Asks(" + c.Z + ", " + Seg(c.Fn, k.Parent.SpanStart, k.Span.End) + ") && (");
            if (on) Add(e.SpanStart, R + "F(" + c.Z + ", " + Pos(k) + ") && " + R + "Asked(" + c.Z + ", ");
            Lambdas2(k, c);
            Add(e.Span.End, on ? "))" : ")");
        });
    }

    void Try(TryStatementSyntax t, Ctx c)
    {
        var (was, fin) = (c.Try, c.Fin);
        c.Try = true; // where an exception leaves it shows only if each statement counts
        c.Fin |= t.Finally != null;
        List(t.Block.Statements, t.Block.CloseBraceToken.SpanStart, c);
        c.Try = was;
        if (t.Finally != null && Ends(t.Block)) Add(t.Block.CloseBraceToken.SpanStart, R + "Ok(" + c.Z + "); ");
        foreach (var k in t.Catches)
        {
            var at = k.Block.OpenBraceToken.Span.End;
            if (k.Filter != null) Filter(k.Filter, c);
            var named = k.Declaration is { } d && !d.Identifier.IsKind(SyntaxKind.None) ? k.Declaration : null;
            Add(at, " " + R + "C(" + c.Z + "); " + Starts(Seg(c.Fn, k.Filter == null ? k.SpanStart : k.Filter.Span.End, k.Block.CloseBraceToken.SpanStart), Pos(at), c)
                + (named == null ? "" : "if (" + c.Z + ".On) " + R + "V(" + c.Z + ", " + Line(named) + ", " + Str(named.Identifier.ValueText) + ", " + (c.Secret || hide(named.Identifier.ValueText) ? R + "Secret" : "(object)" + named.Identifier.Text) + "); "));
            List(k.Block.Statements, k.Block.CloseBraceToken.SpanStart, c);
            if (t.Finally != null && Ends(k.Block)) Add(k.Block.CloseBraceToken.SpanStart, R + "Ok(" + c.Z + "); ");
        }
        c.Fin = fin;
        if (t.Finally == null) return;
        var b = t.Finally.Block;
        var open = b.OpenBraceToken.Span.End;
        var v = "zzf" + open;
        Add(open, " var " + v + " = " + c.Z + ".Spot; " + (c.Iterator ? "var " + v + "l = " + R + "Last(); " : "") + "var " + v + "k = " + R + "Fin(" + c.Z + "); " + Starts(Seg(c.Fn, t.Finally.SpanStart, b.CloseBraceToken.SpanStart), Pos(open), c));
        List(b.Statements, b.CloseBraceToken.SpanStart, c);
        if (Ends(b)) Add(b.CloseBraceToken.SpanStart, c.Z + ".Spot = " + v + "; " + c.Z + ".Ok = " + v + "k || " + c.Z + ".Disposed; " + (c.Iterator ? R + "Last(" + v + "l); " : ""));
    }

    /// <summary>Leaves tells whether a jump leaves the try with a finally that it is in.</summary>
    static bool Leaves(StatementSyntax s)
    {
        var to = s switch
        {
            GotoStatementSyntax { Expression: IdentifierNameSyntax n } => s.Ancestors().OfType<BlockSyntax>().SelectMany(b => b.DescendantNodes()).OfType<LabeledStatementSyntax>().FirstOrDefault(l => l.Identifier.ValueText == n.Identifier.ValueText)?.Parent,
            _ => s.Ancestors().FirstOrDefault(x => x is WhileStatementSyntax or DoStatementSyntax or ForStatementSyntax or CommonForEachStatementSyntax || s is not ContinueStatementSyntax && x is SwitchStatementSyntax),
        };
        return s.Ancestors().TakeWhile(x => x != to).Any(x => x is TryStatementSyntax { Finally: not null });
    }

    void Declaration(LocalDeclarationStatementSyntax d, Ctx c)
    {
        if (d.IsConst) return;
        var first = d.Declaration.Variables[0];
        if (first.Initializer != null) Point(d.SpanStart, c);
        var t = " ";
        Over(d, d.SpanStart, d.Span.End, c, () =>
        {
            Set(first.Initializer?.Value ?? (SyntaxNode)d, c, d.SpanStart);
            foreach (var v in d.Declaration.Variables)
                if (v.Initializer?.Value is { } e)
                    if (e is RefExpressionSyntax) Children(e, c); else Expr(e, c);
            t += Tail(c);
            Add(d.Span.End, t);
        }, tail: true);
        t = "";
        foreach (var v in d.Declaration.Variables)
        {
            if (v.Initializer == null) continue;
            t += Known(v.Initializer.Value, d, c, true) + Var(model.GetDeclaredSymbol(v), Line(v), null, c);
        }
        if (d.AwaitKeyword.IsKind(SyntaxKind.AwaitKeyword) && d.UsingKeyword.IsKind(SyntaxKind.UsingKeyword))
        {
            Replace(d.AwaitKeyword.Span, "");
            Replace(d.UsingKeyword.Span, "");
            foreach (var v in d.Declaration.Variables)
                t += "await using var zzu" + v.SpanStart + " = " + Disposing(v.Identifier.Text, (model.GetDeclaredSymbol(v) as ILocalSymbol)?.Type, Pos(v), c) + "; ";
        }
        Add(d.Span.End, t);
    }

    /// <summary>Disposing is an object that disposes another one, and tells when that suspends.</summary>
    string Disposing(string x, ITypeSymbol? t, int at, Ctx c)
    {
        var i = compilation.GetTypeByMetadataName("System.IAsyncDisposable");
        var own = t != null && i != null && compilation.ClassifyCommonConversion(t, i) is { IsImplicit: true };
        return R + "Disposing(" + c.Z + ", " + at + ", " + x + ", " + Hidden("zzd") + " => " + (own ? "((global::System.IAsyncDisposable)zzd)" : "zzd") + ".DisposeAsync().GetAwaiter(), " + Asks + ")";
    }

    /// <summary>Asks is how the recorder asks an awaiter. It must not show in the stack trace of what comes out of it.</summary>
    string Asks => "zza => zza.V.IsCompleted, " + Hidden("zza") + " => zza.V.GetResult()";
    string Hidden(string x) => hidden ? "[global::System.Diagnostics.StackTraceHidden] (" + x + ")" : x;
    readonly bool hidden;

    void Using(UsingStatementSyntax u, Ctx c)
    {
        var wait = u.AwaitKeyword.IsKind(SyntaxKind.AwaitKeyword);
        var t = "";
        Over(u, u.SpanStart, u.CloseParenToken.SpanStart, c, () =>
        {
            Set(u, c);
            if (u.Expression != null) Expr(u.Expression, c);
            if (u.Declaration != null)
                foreach (var v in u.Declaration.Variables)
                {
                    if (v.Initializer != null) Expr(v.Initializer.Value, c);
                    t += Var(model.GetDeclaredSymbol(v), Line(v), null, c);
                }
        });
        if (wait && u.Expression != null)
        {
            Add(u.Expression.SpanStart, "");
            var i = edits.FindIndex(e => e.at == u.Expression.SpanStart);
            edits.Insert(i, (u.Expression.SpanStart, 0, R + "Disposing(" + c.Z + ", " + Pos(u) + ", "));
            Add(u.Expression.Span.End, Disposing("", model.GetTypeInfo(u.Expression).Type, Pos(u), c)[(R + "Disposing(" + c.Z + ", " + Pos(u) + ", ").Length..]);
        }
        else if (wait)
        {
            // { T x = E; await using (…) S }
            Replace(TextSpan.FromBounds(u.AwaitKeyword.SpanStart, u.OpenParenToken.Span.End), "{ ");
            Replace(u.CloseParenToken.Span, "; " + t + string.Concat(u.Declaration!.Variables.Select(v => "await using (" + Disposing(v.Identifier.Text, (model.GetDeclaredSymbol(v) as ILocalSymbol)?.Type, Pos(v), c) + ") ")));
            Body(u.Statement, c, null, false);
            Add(u.Span.End, " }");
            return;
        }
        Body(u.Statement, c, _ => t, false);
    }

    void ForEach(CommonForEachStatementSyntax f, Ctx c)
    {
        Over(f, f.SpanStart, f.Expression.Span.End, c, () => { Set(f.Expression, c, f.SpanStart); Expr(f.Expression, c); });
        if (f.AwaitKeyword.IsKind(SyntaxKind.AwaitKeyword))
        {
            var i = edits.FindIndex(e => e.at == f.Expression.SpanStart);
            var open = R + "Each(" + c.Z + ", " + Pos(f) + ", (";
            if (i < 0) Add(f.Expression.SpanStart, open); else edits.Insert(i, (f.Expression.SpanStart, 0, open));
            var info = model.GetForEachStatementInfo(f);
            var dispose = info.DisposeMethod == null ? "null, (global::Codetrace.Hold<bool> zza) => zza.V, zza => { }" : Hidden("zzn") + " => " + (info.DisposeMethod.ContainingType.Name == "IAsyncDisposable" ? "((global::System.IAsyncDisposable)zzn.V)" : "zzn.V") + ".DisposeAsync().GetAwaiter(), " + Asks;
            Add(f.Expression.Span.End, ").GetAsyncEnumerator(), " + Hidden("zzn") + " => zzn.V.MoveNextAsync().GetAwaiter(), " + Asks + ", " + Hidden("zzn") + " => zzn.V.Current, " + dispose + ")");
        }
        var head = c.Z + ".L = " + Pos(f) + "; ";
        Loop(f, f.Statement, InLoop(head, c, () => Body(f.Statement, c, x =>
        {
            if (f is ForEachStatementSyntax e) return Var(model.GetDeclaredSymbol(e), Line(e.Identifier.SpanStart), null, c);
            return Known(((ForEachVariableStatementSyntax)f).Variable, x, c, true);
        }, last: head)), c);
    }

    // ---- variables

    /// <summary>Var tells the value of a variable. With a statement: if it has one for sure when that starts.</summary>
    string Var(ISymbol? s, int line, SyntaxNode? starts, Ctx c)
    {
        if (!c.Full && c.Fn.Level > Level.Plain) return "";
        ITypeSymbol? t = s switch { ILocalSymbol l => l.IsConst ? null : l.Type, IParameterSymbol p => p.Type, _ => null };
        if (t == null || s!.Name is "" or "_" || Pointer(t)) return "";
        if (starts != null && !Assigned(s, starts, false)) return "";
        return "if (" + c.Z + ".On) " + R + "V(" + c.Z + ", " + line + ", " + Str(s.Name) + ", " + Snap("@" + s.Name, t, c.Secret || hide(s.Name)) + "); ";
    }
    bool Assigned(ISymbol s, SyntaxNode at, bool exit)
    {
        try
        {
            if ((at is StatementSyntax x ? model.AnalyzeDataFlow(x) : at is ExpressionSyntax e ? model.AnalyzeDataFlow(e) : null) is not { Succeeded: true } d) return false;
            return (exit ? d.DefinitelyAssignedOnExit : d.DefinitelyAssignedOnEntry).Contains(s, SymbolEqualityComparer.Default);
        }
        catch (ArgumentException) { return false; }
    }

    /// <summary>Known tells the variables that an expression sets, if they are set for sure when a statement starts, or after it.</summary>
    string Known(SyntaxNode e, SyntaxNode at, Ctx c, bool exit = false, VariableDeclarationSyntax? own = null)
    {
        var b = "";
        foreach (var (s, line) in Sets(e).Distinct())
            if (!(own?.Variables.Any(v => v.Identifier.ValueText == s.Name) ?? false) && Assigned(s, at, exit)) b += Var(s, line, null, c);
        return b;
    }
    IEnumerable<(ISymbol, int)> Sets(SyntaxNode e)
    {
        foreach (var n in e.DescendantNodesAndSelf(x => x is not (AnonymousFunctionExpressionSyntax or QueryExpressionSyntax)))
        {
            ExpressionSyntax? to = n switch
            {
                AssignmentExpressionSyntax { Parent: not InitializerExpressionSyntax } a => a.Left,
                PrefixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.PreIncrementExpression or (int)SyntaxKind.PreDecrementExpression } p => p.Operand,
                PostfixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.PostIncrementExpression or (int)SyntaxKind.PostDecrementExpression } p => p.Operand,
                ArgumentSyntax { RefKindKeyword.RawKind: (int)SyntaxKind.OutKeyword or (int)SyntaxKind.RefKeyword } g => g.Expression,
                _ => null,
            };
            if (n is SingleVariableDesignationSyntax v && !v.Ancestors().TakeWhile(x => x != e).Any(x => x is SwitchExpressionArmSyntax) && model.GetDeclaredSymbol(v) is { } s) yield return (s, Line(v));
            if (to is TupleExpressionSyntax t)
                foreach (var x in t.Arguments) if (x.Expression is IdentifierNameSyntax && model.GetSymbolInfo(x.Expression).Symbol is ILocalSymbol or IParameterSymbol) yield return (model.GetSymbolInfo(x.Expression).Symbol!, Line(x));
            if (to is IdentifierNameSyntax && model.GetSymbolInfo(to).Symbol is ILocalSymbol or IParameterSymbol) yield return (model.GetSymbolInfo(to!).Symbol!, Line(to!));
        }
    }

    /// <summary>Assigned tells the variables that a statement set. They are all that can be read again: whatever else it assigned is told by Telling.</summary>
    string Assigned(ExpressionSyntax e, Ctx c, SyntaxNode at)
    {
        if (c.Fn.Level >= Level.Calls) return "";
        var sets = Sets(e).Distinct().ToList();
        if (sets.Count == 1 && e is AssignmentExpressionSyntax { Left: IdentifierNameSyntax } or PostfixUnaryExpressionSyntax or PrefixUnaryExpressionSyntax) return string.Concat(sets.Select(x => Var(x.Item1, x.Item2, null, c)));
        return sets.Count > 0 && at is StatementSyntax st ? Known(e, st, c, true) : "";
    }
    /// <summary>Telling is what comes before an expression that assigns to something else than a variable, and hands its value on, which is the one assigned.</summary>
    string? Telling(ExpressionSyntax e, ExpressionSyntax left, Ctx c)
    {
        if (left is not (IdentifierNameSyntax or MemberAccessExpressionSyntax or ElementAccessExpressionSyntax) || e.Parent is InitializerExpressionSyntax || e is AssignmentExpressionSyntax { Right: RefExpressionSyntax }) return null;
        var s = model.GetSymbolInfo(left).Symbol;
        if (s is not (IFieldSymbol or IPropertySymbol) && !(s == null && left is ElementAccessExpressionSyntax)) return null;
        var name = Spaced(left);
        if (name.Contains('(') || name.Length > 80 || model.GetTypeInfo(e).Type?.TypeKind == TypeKind.Dynamic || TypeName(model.GetTypeInfo(left).Type) is not { } t) return null;
        var secret = c.Secret || hide(name);
        if (s is IPropertySymbol p && !Net(p.ContainingAssembly) && !Bare(p)) name += " (assigned)"; // its code decides what it keeps
        return R + (secret ? "Hidden<" : "W<") + t + ">(" + c.Z + ", " + Line(left) + ", " + Str(name) + ", ";
    }
    static string Spaced(SyntaxNode n) => string.Concat(n.DescendantTokens().Select(t => t.Text));

    /// <summary>Bare tells whether a property has no code.</summary>
    static bool Bare(IPropertySymbol p) => p is { IsAbstract: false, IsVirtual: false, IsOverride: false } && p.DeclaringSyntaxReferences.Length > 0
        && p.DeclaringSyntaxReferences.All(r => r.GetSyntax() is var x && x is ParameterSyntax || x is PropertyDeclarationSyntax { ExpressionBody: null, AccessorList: { } l } && l.Accessors.All(a => a.Body == null && a.ExpressionBody == null));

    // ---- expressions over several lines

    // Each of their lines has to tell that it was reached, as anything above can throw or leave it out: a row. Of a line for
    // which nothing can tell, nobody knows whether it ran.

    bool dim; // the last statement had such a line

    /// <summary>Over weaves an expression, or several, that a statement has from one place to another. First is the line that ran if it did.</summary>
    void Over(SyntaxNode s, int from, int to, Ctx c, Action weave, bool again = false, bool tail = false, int first = 0)
    {
        c.Rows = Plan(s, from, to, c, again, tail, first == 0 ? Line(from) : first);
        var at = edits.Count;
        weave();
        if (c.Rows is not { } r) return;
        c.Rows = null;
        foreach (var x in r.By.Values.Where(x => !x.Told))
        {
            x.Seg ??= Piece(c.Fn, x.At, to);
            x.Seg.Dim = true;
            r.Parts.Add(x.Seg);
        }
        var some = r.Parts.Any(p => p.Dim);
        for (; at < edits.Count; at++) if (edits[at].s.Contains(r.Dim)) edits[at] = (edits[at].at, edits[at].cut, edits[at].s.Replace(r.Dim, some ? r.Last.ToString() : "0"));
        dim |= some;
    }

    /// <summary>Own tells the body of a function that is recorded for itself.</summary>
    bool Own(SyntaxNode n) => n.Parent is AnonymousFunctionExpressionSyntax l && (n == l.Block || n == l.ExpressionBody) && level(l.SpanStart) < Level.None && !InTree(l);

    /// <summary>Codes tells whether a token is code of its own to the core.</summary>
    static bool Codes(SyntaxToken t) => t.Kind() is SyntaxKind.IdentifierToken or SyntaxKind.NumericLiteralToken or SyntaxKind.CharacterLiteralToken or SyntaxKind.StringLiteralToken or SyntaxKind.Utf8StringLiteralToken
            or SyntaxKind.SingleLineRawStringLiteralToken or SyntaxKind.MultiLineRawStringLiteralToken or SyntaxKind.Utf8SingleLineRawStringLiteralToken or SyntaxKind.Utf8MultiLineRawStringLiteralToken
            or SyntaxKind.InterpolatedStringStartToken or SyntaxKind.InterpolatedVerbatimStringStartToken or SyntaxKind.InterpolatedSingleLineRawStringStartToken or SyntaxKind.InterpolatedMultiLineRawStringStartToken
            or SyntaxKind.InterpolatedStringTextToken or SyntaxKind.InterpolatedStringEndToken or SyntaxKind.InterpolatedRawStringEndToken
        || (SyntaxFacts.IsKeywordKind(t.Kind()) || SyntaxFacts.IsContextualKeyword(t.Kind())) && !t.IsKind(SyntaxKind.ElseKeyword) && !t.IsKind(SyntaxKind.DefaultKeyword);
    static int Code(SyntaxNode n) => n.DescendantTokens().FirstOrDefault(Codes) is { RawKind: not 0 } t ? t.SpanStart : n.SpanStart;

    /// <summary>Skips tells whether a part of an expression may be left out: 2 if that shows in what the whole one gives.</summary>
    static int Skips(SyntaxNode n, SyntaxNode? of) => of switch
    {
        BinaryExpressionSyntax b => n == b.Right && b.Kind() is SyntaxKind.LogicalAndExpression or SyntaxKind.LogicalOrExpression or SyntaxKind.CoalesceExpression && n == ((BinaryExpressionSyntax)of).Right ? 1 : 0,
        AssignmentExpressionSyntax a => a.IsKind(SyntaxKind.CoalesceAssignmentExpression) && n == a.Right ? 1 : 0,
        ConditionalExpressionSyntax k => n != k.Condition ? 1 : 0,
        ConditionalAccessExpressionSyntax k => n == k.WhenNotNull ? 2 : 0,
        SwitchExpressionSyntax w => n != w.GoverningExpression ? 1 : 0,
        QueryExpressionSyntax q => n == q.Body ? 1 : 0,
        IsPatternExpressionSyntax i => n == i.Pattern ? 1 : 0,
        AnonymousFunctionExpressionSyntax l => n == l.Block || n == l.ExpressionBody ? 1 : 0,
        SwitchExpressionArmSyntax or PatternSyntax or QueryBodySyntax or CatchFilterClauseSyntax => 1,
        _ => 0,
    };

    /// <summary>Risky tells whether an expression can throw by itself, once its parts are there.</summary>
    bool Risky(ExpressionSyntax e)
    {
        switch (e)
        {
            case LiteralExpressionSyntax or ThisExpressionSyntax or BaseExpressionSyntax or TypeOfExpressionSyntax or DefaultExpressionSyntax or SizeOfExpressionSyntax or AnonymousFunctionExpressionSyntax or ParenthesizedExpressionSyntax
                or DeclarationExpressionSyntax or TupleExpressionSyntax or InitializerExpressionSyntax or ConditionalExpressionSyntax or RefExpressionSyntax or CheckedExpressionSyntax or PostfixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.SuppressNullableWarningExpression }: return false;
            case IdentifierNameSyntax or GenericNameSyntax: return model.GetSymbolInfo(e).Symbol is null or IPropertySymbol or IEventSymbol or IFieldSymbol { IsConst: false, IsStatic: true };
            case MemberAccessExpressionSyntax: return model.GetSymbolInfo(e).Symbol is not (INamespaceOrTypeSymbol or IFieldSymbol { IsConst: true }) && !(e.Parent is InvocationExpressionSyntax i && i.Expression == e);
            case TypeSyntax: return false;
            case BinaryExpressionSyntax b when b.Kind() is SyntaxKind.LogicalAndExpression or SyntaxKind.LogicalOrExpression or SyntaxKind.CoalesceExpression or SyntaxKind.IsExpression or SyntaxKind.AsExpression: return false;
            case BinaryExpressionSyntax b when b.Kind() is SyntaxKind.EqualsExpression or SyntaxKind.NotEqualsExpression or SyntaxKind.LessThanExpression or SyntaxKind.LessThanOrEqualExpression or SyntaxKind.GreaterThanExpression or SyntaxKind.GreaterThanOrEqualExpression:
                return model.GetSymbolInfo(b).Symbol is not IMethodSymbol { MethodKind: MethodKind.BuiltinOperator };
        }
        return !model.GetConstantValue(e).HasValue;
    }

    /// <summary>Plan finds the rows from one place to another, and what tells of each.</summary>
    Rows? Plan(SyntaxNode s, int from, int to, Ctx c, bool again, bool tail, int first)
    {
        if (to <= from || Line(to - 1) == first) return null;
        var span = TextSpan.FromBounds(from, to);
        var r = new Rows { Dim = "zzdim" + from, Got = Pos(from), Last = Pos(from) };
        var free = again ? from : int.MaxValue; // where something could have thrown or been left out
        if (!again)
            foreach (var x in s.DescendantNodesAndSelf(span, n => n == s || !Own(n)))
            {
                if (x.SpanStart < from || x.Span.End > to || x != s && Own(x)) continue;
                if (x is ExpressionSyntax e && Risky(e)) free = Math.Min(free, x.Span.End);
                if (x != s && Skips(x, x.Parent) > 0) free = Math.Min(free, x.SpanStart);
            }
        Row? row = null;
        var line = first;
        foreach (var t in s.DescendantTokens(span, n => n == s || !Own(n)))
        {
            if (t.SpanStart < from || t.SpanStart >= to || !Codes(t)) continue;
            for (var l = Math.Max(Line(t.SpanStart), line + 1); l <= Line(t.Span.End); l++)
            {
                var p = t.SpanStart;
                if (l > Line(p))
                {
                    p = text.Lines[l - 1].Start;
                    while (p < t.Span.End && char.IsWhiteSpace(text[p])) p++;
                    if (p >= t.Span.End) continue;
                }
                line = l;
                var whole = t.IsKind(SyntaxKind.InterpolatedStringTextToken) || t.Kind() is SyntaxKind.InterpolatedStringEndToken or SyntaxKind.InterpolatedRawStringEndToken
                    ? !t.Parent!.AncestorsAndSelf().OfType<InterpolatedStringExpressionSyntax>().First().Contents.Any(x => x is InterpolationSyntax && x.SpanStart < p) : p > t.SpanStart;
                if (whole || row == null && p < free) { if (row == null) r.Got = Pos(p); else row.Got = Pos(p); }
                else
                {
                    r.By[l] = row = new Row { At = p, Got = Pos(p) };
                    Teller(row, t, s, from, to, c, r, tail);
                }
                r.Last = Pos(p);
            }
        }
        return line == first ? null : r;
    }

    static bool Leads(SyntaxNode n, SyntaxToken t)
    {
        for (var x = n.GetFirstToken(); x != t; x = x.GetNextToken()) if (Codes(x) || x.SpanStart > t.SpanStart) return false;
        return true;
    }

    /// <summary>Teller finds what tells that a row is reached.</summary>
    void Teller(Row row, SyntaxToken t, SyntaxNode s, int from, int to, Ctx c, Rows r, bool tail)
    {
        void Tell(Dictionary<SyntaxNode, List<Row>> by, SyntaxNode n) { if (!by.TryGetValue(n, out var l)) by[n] = l = new(); l.Add(row); }
        // It goes on to the end of what can be left out with it. In what isn't changed itself no part has a segment of its own.
        var within = int.MaxValue;
        for (SyntaxNode n = t.Parent!; c.Full && n != s && n.Parent != null && n.SpanStart >= from; n = n.Parent)
            if (n is QueryBodySyntax or CatchFilterClauseSyntax || n.Parent is IsPatternExpressionSyntax or AnonymousFunctionExpressionSyntax && Skips(n, n.Parent) > 0) within = n.Span.End;
            else if (Skips(n, n.Parent) > 0) within = Math.Min(within, n.Span.End);
        to = Math.Min(to, within);
        var starts = row.At == t.SpanStart;
        if (c.Full && !c.Late && starts)
            for (SyntaxNode n = t.Parent!; n != s && n.Parent is { } p; n = p)
            {
                if (p is SwitchExpressionArmSyntax a && n != a.Expression) return; // its part tells
                if (!Leads(n, t)) { if (p is PatternSyntax or WhenClauseSyntax or IsPatternExpressionSyntax || n is PatternSyntax) continue; break; }
                if (Skips(n, p) == 1 && n is ExpressionSyntax && (p is BinaryExpressionSyntax or AssignmentExpressionSyntax or ConditionalExpressionSyntax or SwitchExpressionArmSyntax)) return;
            }
        row.Seg = Piece(c.Fn, row.At, to);
        if (c.Fn.Level != Level.All || c.Late) { if (tail) Late(); return; }
        // before what starts there
        ExpressionSyntax? best = null;
        if (starts)
            for (var n = t.Parent; n != null && n.SpanStart >= from && Leads(n, t); n = n.Parent)
            {
                if (n is ExpressionSyntax x && Handed(x, false) != null) best = x;
                if (n == s) break;
            }
        if (best == null && starts)
            best = Next(t.Parent switch
            {
                IdentifierNameSyntax { Parent: NameColonSyntax { Parent: ArgumentSyntax a } } => a.Expression,
                IdentifierNameSyntax { Parent: NameEqualsSyntax { Parent: AnonymousObjectMemberDeclaratorSyntax a } } => a.Expression,
                IdentifierNameSyntax { Parent: AssignmentExpressionSyntax { Parent: InitializerExpressionSyntax } a } i when i == a.Left => a.Right,
                VariableDeclaratorSyntax v when v.Identifier == t => v.Initializer?.Value,
                _ => null,
            });
        if (best == null && !starts && t.Parent is InterpolatedStringTextSyntax { Parent: InterpolatedStringExpressionSyntax u } part)
        {
            var i = u.Contents.IndexOf(part);
            if (i + 1 < u.Contents.Count && u.Contents[i + 1] is InterpolationSyntax h && Line(h) == Line(row.At)) best = Next(h.Expression);
            if (best == null && i > 0 && u.Contents[i - 1] is InterpolationSyntax { Expression: var of } && model.GetTypeInfo(of).Type is { SpecialType: >= SpecialType.System_Boolean and <= SpecialType.System_String } && Handed(of, true) != null) { Tell(r.After, of); return; }
        }
        if (best != null) { Tell(r.Before, best); return; }
        // after what comes right before
        best = starts ? Prior(t, from) : null;
        if (best != null) { Tell(r.After, best); return; }
        if (t.Parent is SimpleNameSyntax && t.GetNextToken() is { RawKind: (int)SyntaxKind.OpenParenToken, Parent: ArgumentListSyntax { Arguments: { Count: > 0 } all } } && Next(all[0].Expression) is { } arg) { Tell(r.Before, arg); return; }
        // when a pattern fits, all of it was asked, unless it has an or
        var pattern = t.Parent!.AncestorsAndSelf().TakeWhile(n => n is not StatementSyntax).OfType<PatternSyntax>().LastOrDefault();
        if (pattern?.Parent is IsPatternExpressionSyntax q && q.SpanStart >= from && !t.Parent.AncestorsAndSelf().TakeWhile(n => n != q).Any(n => n is BinaryPatternSyntax { RawKind: (int)SyntaxKind.OrPattern } or UnaryPatternSyntax || Skips(n, n.Parent) > 0 && n.Parent is not (PatternSyntax or IsPatternExpressionSyntax)))
        {
            Tell(r.True, q);
            return;
        }
        Late();

        ExpressionSyntax? Next(ExpressionSyntax? e) => e != null && Handed(e, false) != null ? e : null;

        /// after all that it is in, if no part of that can be left out
        void Late()
        {
            var some = false;
            for (var n = t.Parent!; ; n = n.Parent)
            {
                if (n is StatementSyntax or ArrowExpressionClauseSyntax or null || n == s && n is not ExpressionSyntax || n.SpanStart < from)
                {
                    if (tail && !some) r.Tail.Add(row);
                    return;
                }
                if (c.Fn.Level == Level.All && !c.Late && n is ExpressionSyntax x && Handed(x, true) != null && !(n == s && tail))
                {
                    if (!some) { row.Seg.Dim = true; Tell(r.After, x); return; }
                    var y = model.GetTypeInfo(x).Type;
                    if (x is ConditionalAccessExpressionSyntax && x.Parent is not ConditionalAccessExpressionSyntax && (y is { IsReferenceType: true } || y?.OriginalDefinition.SpecialType == SpecialType.System_Nullable_T)) { Tell(r.Some, x); return; }
                }
                if (n == s) { if (tail && !some) r.Tail.Add(row); return; }
                var how = Skips(n, n.Parent);
                if (how == 1 || some && how == 0 && n is ConditionalAccessExpressionSyntax) return;
                some |= how == 2;
            }
        }
    }

    /// <summary>Prior is the last thing that is evaluated before a token.</summary>
    ExpressionSyntax? Prior(SyntaxToken t, int from)
    {
        for (var q = t.GetPreviousToken(); q.SpanStart >= from && q.RawKind != 0; q = q.GetPreviousToken())
        {
            ExpressionSyntax? best = null;
            var risky = false;
            for (var n = q.Parent; n != null && n.Span.End == q.Span.End && n.SpanStart >= from && !n.Span.Contains(t.SpanStart); n = n.Parent)
                if (n is ExpressionSyntax x)
                {
                    risky |= Risky(x);
                    if (Handed(x, true) != null) best = x;
                }
            if (best != null)
            {
                var both = best.Ancestors().First(a => a.Span.Contains(t.SpanStart));
                bool Sure(SyntaxNode n) { for (; n != both; n = n.Parent!) if (Skips(n, n.Parent) > 0) return false; return true; }
                return Sure(best) && Sure(t.Parent!) ? best : null;
            }
            if (risky || q.Kind() is SyntaxKind.QuestionToken or SyntaxKind.ColonToken or SyntaxKind.QuestionQuestionToken or SyntaxKind.QuestionQuestionEqualsToken or SyntaxKind.AmpersandAmpersandToken or SyntaxKind.BarBarToken or SyntaxKind.EqualsGreaterThanToken) return null;
        }
        return null;
    }

    /// <summary>Handed is the type of an expression that a method can take and give back, before or after which something can be told. It is null if that would change what the code does.</summary>
    string? Handed(ExpressionSyntax e, bool after)
    {
        if (e is InitializerExpressionSyntax or RefExpressionSyntax or DeclarationExpressionSyntax or ThrowExpressionSyntax or BaseExpressionSyntax or ImplicitElementAccessSyntax or StackAllocArrayCreationExpressionSyntax or ImplicitStackAllocArrayCreationExpressionSyntax or OmittedArraySizeExpressionSyntax
            or TypeSyntax and not SimpleNameSyntax) return null;
        for (var x = e; ;) // what follows a ?.
        {
            if (x is MemberBindingExpressionSyntax or ElementBindingExpressionSyntax) return null;
            var y = x switch { InvocationExpressionSyntax i => i.Expression, MemberAccessExpressionSyntax m => m.Expression, ElementAccessExpressionSyntax m => m.Expression, ConditionalAccessExpressionSyntax k => k.Expression, PostfixUnaryExpressionSyntax u => u.Operand, AssignmentExpressionSyntax a => a.Left, _ => null };
            if (y == null) break;
            x = y;
        }
        var named = e is SimpleNameSyntax or MemberAccessExpressionSyntax or ConditionalAccessExpressionSyntax;
        var receiver = false;
        switch (e.Parent)
        {
            case ArgumentSyntax a:
                if (!a.RefKindKeyword.IsKind(SyntaxKind.None) || a.Parent is TupleExpressionSyntax u && (a.NameColon == null && named || u.Parent is AssignmentExpressionSyntax v && v.Left == u)) return null;
                if (Place2(e) && (model.GetOperation(a) as Microsoft.CodeAnalysis.Operations.IArgumentOperation)?.Parameter is { RefKind: not RefKind.None }) return null;
                break;
            case AnonymousObjectMemberDeclaratorSyntax { NameEquals: null }: return null; // it has its name from it
            case InvocationExpressionSyntax or PrefixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.AddressOfExpression or (int)SyntaxKind.PreIncrementExpression or (int)SyntaxKind.PreDecrementExpression } or PatternSyntax or InterpolationAlignmentClauseSyntax: return null;
            case PostfixUnaryExpressionSyntax: return null;
            case AssignmentExpressionSyntax a when a.Left == e: return null;
            case InitializerExpressionSyntax when e is AssignmentExpressionSyntax: return null;
            case ArrayRankSpecifierSyntax when model.GetConstantValue(e).HasValue: return null;
            case MemberAccessExpressionSyntax m when m.Expression == e: receiver = true; break;
            case MemberAccessExpressionSyntax or MemberBindingExpressionSyntax or QualifiedNameSyntax or NameColonSyntax or NameEqualsSyntax: return null;
            case ElementAccessExpressionSyntax m when m.Expression == e: receiver = true; break;
            case ConditionalAccessExpressionSyntax m: if (m.Expression != e) return null; receiver = true; break;
        }
        if (e.Parent is ExpressionSyntax up && up is not InitializerExpressionSyntax && model.GetConstantValue(up).HasValue) return null;
        var info = model.GetTypeInfo(e);
        var t = after ? info.Type ?? info.ConvertedType : info.ConvertedType ?? info.Type;
        if (info.Type?.TypeKind == TypeKind.Dynamic || model.GetSymbolInfo(e).Symbol is INamespaceOrTypeSymbol) return null;
        if (e.Parent is InitializerExpressionSyntax { RawKind: (int)SyntaxKind.CollectionInitializerExpression or (int)SyntaxKind.ComplexElementInitializerExpression } list && !after)
        {
            var one = list.IsKind(SyntaxKind.ComplexElementInitializerExpression) ? (ExpressionSyntax)list : e;
            if (model.GetCollectionInitializerSymbolInfo(one).Symbol is not IMethodSymbol add) return null;
            var k = one == e ? 0 : list.Expressions.IndexOf(e);
            if (k >= add.Parameters.Length) return null;
            t = add.Parameters[k] is { IsParams: true } ? info.Type : add.Parameters[k].Type;
        }
        if (t == null || receiver && !t.IsReferenceType && Place2(e)) return null;
        if (e is InterpolatedStringExpressionSyntax && t.SpecialType != SpecialType.System_String && !(t.Name is "FormattableString" or "IFormattable")) return null;
        if (after && t.SpecialType == SpecialType.System_Boolean && Sets2(e)) return null;
        if (after && info.Type != null) return t.SpecialType == SpecialType.System_Void || RefLike(t) || Static(t) || Pointer(t) ? null : "";
        return after ? null : TypeName(t);
    }

    /// <summary>Place2 tells whether an expression is a place, so that a copy isn't the same.</summary>
    bool Place2(ExpressionSyntax e) => e switch
    {
        ParenthesizedExpressionSyntax p => Place2(p.Expression),
        PostfixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.SuppressNullableWarningExpression } p => Place2(p.Operand),
        ThisExpressionSyntax or ElementAccessExpressionSyntax => true,
        AssignmentExpressionSyntax { Right: RefExpressionSyntax } or ConditionalExpressionSyntax { WhenTrue: RefExpressionSyntax } => true,
        _ => model.GetSymbolInfo(e).Symbol is ILocalSymbol or IParameterSymbol or IFieldSymbol or IMethodSymbol { RefKind: not RefKind.None } or IPropertySymbol { RefKind: not RefKind.None },
    };

    /// <summary>Sets2 tells whether an expression has variables that are only set if it is true.</summary>
    static bool Sets2(ExpressionSyntax e) => e.DescendantNodes(x => x is not AnonymousFunctionExpressionSyntax).Any(x => x is SingleVariableDesignationSyntax { Parent: PatternSyntax or VarPatternSyntax });

    /// <summary>Starts is the start of a part of an expression over several lines. Without a teller it only gets a segment, and it is null.</summary>
    string Starts(ExpressionSyntax e, int from, int to, Ctx c, bool dim = false)
    {
        var p = Piece(c.Fn, from, to);
        p.Dim = dim;
        c.Rows!.Parts.Add(p);
        var at = Code(e);
        var got = Pos(at);
        if (c.Rows.By.TryGetValue(Line(at), out var row) && row.At <= at && (row.At == at || e.Parent is WhenClauseSyntax or SwitchExpressionArmSyntax))
        {
            row.Told = true;
            got = row.Got;
        }
        return R + "S(" + c.Z + ", " + p.Id + ", " + Pos(at) + ", " + got + ")";
    }
    string Told(Row r, Ctx c)
    {
        r.Told = true;
        c.Rows!.Parts.Add(r.Seg);
        return R + "S(" + c.Z + ", " + r.Seg.Id + ", " + Pos(r.At) + ", " + r.Got + ")";
    }
    /// <summary>Tail tells of the rows that only the end of the statement tells of.</summary>
    string Tail(Ctx c) => c.Rows == null ? "" : string.Concat(c.Rows.Tail.Select(r => { r.Seg.Dim = true; return Told(r, c) + "; "; }));

    // ---- expressions

    /// <summary>Lambdas2 is for code that can't be changed itself, in a function that is recorded.</summary>
    void Lambdas2(SyntaxNode? n, Ctx c)
    {
        if (n is AnonymousFunctionExpressionSyntax l) { Lambda(l); return; }
        if (n is AwaitExpressionSyntax a) { Before(a, c); Lambdas2(a.Expression, c); After(a); return; }
        if (n == null) return;
        foreach (var x in n.ChildNodes()) Lambdas2(x, c);
        Explain(n);
    }

    void Children(SyntaxNode n, Ctx c)
    {
        foreach (var x in n.ChildNodes())
            if (x is PatternSyntax or TypeSyntax and not (IdentifierNameSyntax or GenericNameSyntax) or AttributeListSyntax or NameColonSyntax or NameEqualsSyntax) continue;
            else if (x is ExpressionSyntax e) Expr(e, c);
            else Children(x, c);
    }

    /// <summary>Part wraps an expression that may not be reached, as a segment.</summary>
    void Part(ExpressionSyntax e, Ctx c, int from = -1, Action? first = null)
    {
        if (from < 0) from = e.SpanStart;
        if (e is ThrowExpressionSyntax w) { Part(w.Expression, c, from, first); return; }
        var t = model.GetTypeInfo(e).ConvertedType;
        if (e is ParenthesizedExpressionSyntax { Expression: ThrowExpressionSyntax } or RefExpressionSyntax || TypeName(t) is not { } n || model.GetTypeInfo(e).Type?.TypeKind == TypeKind.Dynamic)
        {
            if (c.Rows != null) Starts(e, from, e.Span.End, c, true);
            first?.Invoke();
            Expr(e, c);
            return;
        }
        var was = c.Cur;
        var start = c.Rows == null ? R + "B(" + c.Z + ", " + Seg(c.Fn, from, e.Span.End) + ", " + Pos(e) + ")" : Starts(e, from, e.Span.End, c);
        var at = c.Rows == null ? Pos(e) : Pos(Code(e));
        first?.Invoke();
        c.Cur = at;
        Add(e.SpanStart, R + (Same(at, was) ? "Q<" : "At<") + n + ">(" + start + ", ");
        Expr(e, c);
        Add(e.Span.End, Same(at, was) ? ")" : ", " + R + "L(" + c.Z + ", " + was + "))");
        c.Cur = was;
    }

    static bool Trivial(ExpressionSyntax e) => e switch
    {
        IdentifierNameSyntax or LiteralExpressionSyntax or ThisExpressionSyntax => true,
        ParenthesizedExpressionSyntax p => Trivial(p.Expression),
        PrefixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.LogicalNotExpression } p => Trivial(p.Operand),
        _ => false,
    };

    /// <summary>Expr changes an expression. Statement: it stands alone, so it can't be an argument.</summary>
    void Expr(ExpressionSyntax e, Ctx c, bool statement = false)
    {
        if (c.Rows is not { } r || c.Fn.Level != Level.All || !(r.Before.ContainsKey(e) || r.After.ContainsKey(e) || r.Some.ContainsKey(e) || r.True.ContainsKey(e))) { Expr2(e, c, statement); return; }
        var was = c.Cur;
        string start = "", end = "";
        if (r.Before.TryGetValue(e, out var l))
        {
            var s = string.Join(" && ", l.Select(x => Told(x, c)));
            c.Cur = Pos(l[^1].At);
            var back = R + "L(" + c.Z + ", " + was + ")";
            if (Sets2(e)) // its variables are only set if it is true, or false
            {
                var not = e.DescendantNodes().Any(x => x is UnaryPatternSyntax);
                start = (not ? "(!(" : "(") + s + (not ? ") || (" : " && (");
                end = not ? ") || !" + back + ")" : ") && " + back + ")";
            }
            else (start, end) = (R + "At<" + Handed(e, false) + ">(" + s + ", ", ", " + back + ")");
        }
        if (r.After.TryGetValue(e, out l))
        {
            start += R + "Then(";
            end = ", " + string.Join(" && ", l.Select(x => Told(x, c))) + (Named(e, l[^1]) ? "" : " && " + R + "L(" + c.Z + ", " + c.Cur + ")") + ")" + end;
        }
        if (r.Some.TryGetValue(e, out l))
            foreach (var x in l)
            {
                x.Seg.Dim = true;
                start += R + "Some(";
                end = ", " + Told(x, c)[(R.Length + 2)..^1] + ", " + c.Cur + ")" + end;
            }
        if (r.True.TryGetValue(e, out l))
        {
            foreach (var x in l) x.Seg.Dim = true;
            start += "(";
            end = " && " + string.Join(" && ", l.Select(x => Told(x, c))) + " && " + R + "L(" + c.Z + ", " + c.Cur + "))" + end;
        }
        Add(e.SpanStart, start);
        Expr2(e, c, statement);
        Add(e.Span.End, end);
        c.Cur = r.After.TryGetValue(e, out l) && Named(e, l[^1]) && !r.Before.ContainsKey(e) ? Pos(l[^1].At) : was;
    }

    /// <summary>Named tells whether a row is that of the member that is asked of an expression.</summary>
    static bool Named(ExpressionSyntax e, Row r) => e.Parent is MemberAccessExpressionSyntax m && m.Name.SpanStart == r.At;

    void Arm(SwitchExpressionArmSyntax a, Ctx c)
    {
        if (c.Rows == null) { Lambdas2(a.WhenClause, c); Part(a.Expression, c); return; }
        Part(a.Expression, c, a.SpanStart, () =>
        {
            if (a.WhenClause is not { Condition: var w }) return;
            Add(w.SpanStart, Starts(w, a.SpanStart, a.WhenClause.Span.End, c) + " && (");
            Lambdas2(w, c);
            Add(w.Span.End, ")");
        });
        foreach (var r in c.Rows.By.Values) if (r.At >= a.SpanStart && r.At < a.EqualsGreaterThanToken.SpanStart) r.Told = true;
    }

    void Expr2(ExpressionSyntax e, Ctx c, bool statement)
    {
        if (!c.Full) { Lambdas2(e, c); return; }
        switch (e)
        {
            case AnonymousFunctionExpressionSyntax l: Lambda(l); return;
            case TypeOfExpressionSyntax or SizeOfExpressionSyntax or DefaultExpressionSyntax or LiteralExpressionSyntax or StackAllocArrayCreationExpressionSyntax: return;
            case QueryExpressionSyntax q: Expr(q.FromClause.Expression, c); Lambdas2(q.Body, c); return;
            case BinaryExpressionSyntax b when b.Kind() is SyntaxKind.LogicalAndExpression or SyntaxKind.LogicalOrExpression:
            {
                Expr(b.Left, c);
                var and = b.IsKind(SyntaxKind.LogicalAndExpression);
                if (c.Rows != null)
                {
                    if (model.GetConstantValue(b.Right).HasValue || model.GetTypeInfo(b.Right).Type?.SpecialType != SpecialType.System_Boolean || model.GetTypeInfo(b.Left).Type?.SpecialType != SpecialType.System_Boolean) { Starts(b.Right, b.Right.SpanStart, b.Right.Span.End, c, true); Expr(b.Right, c); return; }
                    var cur = c.Cur;
                    Add(b.Right.SpanStart, (and ? "(" : "(!") + Starts(b.Right, b.Right.SpanStart, b.Right.Span.End, c) + (and ? " && (" : " || ("));
                    c.Cur = Pos(Code(b.Right));
                    Expr(b.Right, c);
                    Add(b.Right.Span.End, and ? ") && " + R + "L(" + c.Z + ", " + cur + "))" : ") || !" + R + "L(" + c.Z + ", " + cur + "))");
                    c.Cur = cur;
                    return;
                }
                if (Trivial(b.Right) || model.GetConstantValue(b.Right).HasValue || model.GetTypeInfo(b.Right).Type?.SpecialType != SpecialType.System_Boolean || model.GetTypeInfo(b.Left).Type?.SpecialType != SpecialType.System_Boolean) { Expr(b.Right, c); return; }
                var was = c.Cur;
                var line = Place(b.Right);
                Add(b.Right.SpanStart, "(" + R + (and ? "B(" : "N(") + c.Z + ", " + Seg(c.Fn, b.Right.SpanStart, b.Right.Span.End) + ", " + line + ")" + (and ? " && (" : " || ("));
                c.Cur = line;
                Expr(b.Right, c);
                c.Cur = was;
                Add(b.Right.Span.End, "))");
                return;
            }
            case BinaryExpressionSyntax b when b.IsKind(SyntaxKind.CoalesceExpression):
                Expr(b.Left, c);
                if (Trivial(b.Right) && c.Rows == null) Expr(b.Right, c); else Part(b.Right, c);
                return;
            case ConditionalExpressionSyntax k:
                Expr(k.Condition, c);
                if (c.Rows != null && (k.WhenTrue is RefExpressionSyntax || model.GetConstantValue(k).HasValue)) { Starts(k.WhenTrue, k.QuestionToken.SpanStart, k.WhenTrue.Span.End, c, true); Starts(k.WhenFalse, k.ColonToken.SpanStart, k.WhenFalse.Span.End, c, true); }
                if (model.GetConstantValue(k).HasValue || k.WhenTrue is RefExpressionSyntax) { Children(k.WhenTrue, c); Children(k.WhenFalse, c); return; }
                Part(k.WhenTrue, c, k.QuestionToken.SpanStart);
                Part(k.WhenFalse, c, k.ColonToken.SpanStart);
                return;
            case SwitchExpressionSyntax w:
                Expr(w.GoverningExpression, c);
                foreach (var a in w.Arms) Arm(a, c);
                return;
            case AssignmentExpressionSyntax a: Assign(a, c); return;
            case AwaitExpressionSyntax a:
                Before(a, c);
                Expr(a.Expression, c);
                After(a);
                return;
            case ConditionalAccessExpressionSyntax k: Expr(k.Expression, c); Bound(k.WhenNotNull, c); return;
            case InvocationExpressionSyntax or BaseObjectCreationExpressionSyntax: Call(e, c, statement); return;
            case PrefixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.PreIncrementExpression or (int)SyntaxKind.PreDecrementExpression } p when Telling(p, p.Operand, c) is { } tell:
                Add(p.SpanStart, tell);
                Children(p, c);
                Add(p.Span.End, ")");
                return;
            case PostfixUnaryExpressionSyntax { RawKind: (int)SyntaxKind.PostIncrementExpression or (int)SyntaxKind.PostDecrementExpression } p when statement && Telling(p, p.Operand, c) is { } tell:
                Add(p.SpanStart, tell + p.OperatorToken.Text); // nobody sees its value, and the other one is the new one
                Children(p, c);
                Replace(p.OperatorToken.Span, ")");
                return;
        }
        Children(e, c);
    }

    /// <summary>Bound is what follows a ?. Its parts are no values of their own, but their arguments are.</summary>
    void Bound(ExpressionSyntax e, Ctx c)
    {
        switch (e)
        {
            case InvocationExpressionSyntax i: Bound(i.Expression, c); Children(i.ArgumentList, c); Explain(i); break;
            case MemberAccessExpressionSyntax m: Bound(m.Expression, c); break;
            case ElementAccessExpressionSyntax x: Bound(x.Expression, c); Children(x.ArgumentList, c); break;
            case ElementBindingExpressionSyntax x: Children(x.ArgumentList, c); break;
            case ConditionalAccessExpressionSyntax k: Bound(k.Expression, c); Bound(k.WhenNotNull, c); break;
            case AssignmentExpressionSyntax a: Bound(a.Left, c); Expr(a.Right, c); break;
            case PostfixUnaryExpressionSyntax p: Bound(p.Operand, c); break;
        }
    }

    void Assign(AssignmentExpressionSyntax a, Ctx c)
    {
        var tell = Telling(a, a.Left, c);
        if (tell != null) Add(a.SpanStart, tell);
        Sides(a, c);
        if (tell != null) Add(a.Span.End, ")");
    }
    void Sides(AssignmentExpressionSyntax a, Ctx c)
    {
        if (a.Left is TupleExpressionSyntax t) foreach (var x in t.Arguments) Children(x.Expression, c);
        else if (a.Left is not DeclarationExpressionSyntax and not ImplicitElementAccessSyntax) Children(a.Left, c);
        else if (a.Left is ImplicitElementAccessSyntax i) Children(i.ArgumentList, c);
        if (a.Right is InitializerExpressionSyntax) { Children(a.Right, c); return; }
        if (a.Right is RefExpressionSyntax) { Children(a.Right, c); return; }
        if (a.IsKind(SyntaxKind.CoalesceAssignmentExpression)) { if (Trivial(a.Right) && c.Rows == null) Expr(a.Right, c); else Part(a.Right, c); return; }
        Expr(a.Right, c);
    }

    // ---- calls

    /// <summary>Explain keeps the text of arguments that a method asks the compiler for, such as an assertion that prints what it was given.</summary>
    void Explain(SyntaxNode call)
    {
        var list = call switch { InvocationExpressionSyntax i => i.ArgumentList, BaseObjectCreationExpressionSyntax o => o.ArgumentList, ConstructorInitializerSyntax o => o.ArgumentList, _ => null };
        if (list == null || InTree(call) || model.GetSymbolInfo(call).Symbol is not IMethodSymbol m) return;
        foreach (var p in m.Parameters)
        {
            if (!p.HasExplicitDefaultValue) continue;
            var of = p.GetAttributes().FirstOrDefault(x => x.AttributeClass?.Name == "CallerArgumentExpressionAttribute")?.ConstructorArguments.FirstOrDefault().Value as string;
            if (of == null || list.Arguments.Any(x => x.NameColon?.Name.Identifier.ValueText == p.Name)) continue;
            string? s = null;
            var k = m.Parameters.ToList().FindIndex(x => x.Name == of);
            if (k >= 0)
            {
                var g = list.Arguments.FirstOrDefault(x => x.NameColon?.Name.Identifier.ValueText == of) ?? (k < list.Arguments.Count && list.Arguments[k].NameColon == null ? list.Arguments[k] : null);
                if (p.Ordinal < list.Arguments.Count && list.Arguments[p.Ordinal].NameColon == null) continue; // it is given
                s = g?.Expression.ToString();
            }
            else if (m.ReducedFrom?.Parameters[0].Name == of && call is InvocationExpressionSyntax { Expression: MemberAccessExpressionSyntax a }) s = a.Expression.ToString();
            if (s != null) Add(list.CloseParenToken.SpanStart, (list.Arguments.Count == 0 && !told.Contains(list) ? "" : ", ") + "@" + p.Name + ": " + Str(s));
            if (s != null) told.Add(list);
        }
    }
    readonly HashSet<SyntaxNode> told = new();

    void Call(ExpressionSyntax e, Ctx c, bool statement)
    {
        if (e is InvocationExpressionSyntax { Expression: IdentifierNameSyntax { Identifier.ValueText: "nameof" } } && model.GetConstantValue(e).HasValue) return;
        var line = CallAt(e);
        var was = c.Cur;
        // What it is called on comes first, so the recorder is told of the line of the name after that
        var on = c.Rows != null && e is InvocationExpressionSyntax { Expression: MemberAccessExpressionSyntax { Expression: var x } } && !Same(line, was) && x.DescendantNodesAndSelf().OfType<ExpressionSyntax>().Any(Risky) ? x : null;
        var row = on != null && c.Rows!.After.TryGetValue(on, out var rows) && Named(on, rows[^1]) && c.Fn.Level == Level.All;
        var then = on != null && !row && c.Fn.Level == Level.All && Handed(on, true) != null;
        if (on != null && !row && !then) line = was;
        var info = model.GetTypeInfo(e);
        var m = model.GetSymbolInfo(e).Symbol as IMethodSymbol;
        var n = statement || m is { ReturnsByRef: true } or { ReturnsByRefReadonly: true } ? null : TypeName(info.Type);
        var spawns = n != null && Spawns(e, m);
        var moves = n != null && !Same(line, was);
        if (spawns) Add(e.SpanStart, R + "Spawned<" + n + ">(" + R + "G(" + c.Z + ", " + line + "), ");
        if (moves) { Add(e.SpanStart, R + "At<" + n + ">(" + (on != null ? "true" : R + "L(" + c.Z + ", " + line + ")") + ", "); if (on == null) c.Cur = line; }
        switch (e)
        {
            case InvocationExpressionSyntax i:
                if (i.Expression is MemberAccessExpressionSyntax a) 
                {
                    if (then) Add(on!.SpanStart, R + "Then(");
                    if (a.Expression is not BaseExpressionSyntax) Expr(a.Expression, c);
                    if (then) { Add(on!.Span.End, ", " + R + "L(" + c.Z + ", " + line + "))"); c.Cur = line; }
                }
                else if (i.Expression is not (IdentifierNameSyntax or GenericNameSyntax)) Expr(i.Expression, c);
                Children(i.ArgumentList, c);
                Explain(i);
                break;
            case BaseObjectCreationExpressionSyntax o:
                if (o.ArgumentList != null) { Children(o.ArgumentList, c); Explain(o); }
                if (o.Initializer != null) Children(o.Initializer, c);
                break;
        }
        if (moves) Add(e.Span.End, ", " + R + "L(" + c.Z + ", " + was + "))");
        if (spawns) Add(e.Span.End, ", " + c.Z + ")");
        c.Cur = was;
    }

    static readonly HashSet<string> starters = new() { "System.Threading.Tasks.Task.Run", "System.Threading.Tasks.Task.ContinueWith", "System.Threading.Tasks.TaskFactory.StartNew", "System.Threading.Tasks.Task.Start", "System.Threading.Thread.Start", "System.Threading.Thread.UnsafeStart",
        "System.Threading.ThreadPool.QueueUserWorkItem", "System.Threading.ThreadPool.UnsafeQueueUserWorkItem", "System.Threading.Tasks.Parallel.For", "System.Threading.Tasks.Parallel.ForEach", "System.Threading.Tasks.Parallel.Invoke", "System.Threading.Tasks.Parallel.ForEachAsync", "System.Threading.Tasks.Parallel.ForAsync",
        "System.Threading.Timer..ctor", "System.Threading.CancellationToken.Register" };
    static bool Spawns(ExpressionSyntax e, IMethodSymbol? m) => m?.ContainingType is { } t && starters.Contains(t.ContainingNamespace.ToDisplayString() + "." + t.Name + "." + m.Name);

    /// <summary>Spawning is around a statement that starts parallel work and gives nothing.</summary>
    void Spawning(ExpressionSyntax e, Ctx c, Action inside)
    {
        var x = e is AwaitExpressionSyntax a ? a.Expression : e;
        var on = c.Full && x is InvocationExpressionSyntax or BaseObjectCreationExpressionSyntax && (x == e) && Spawns(x, model.GetSymbolInfo(x).Symbol as IMethodSymbol);
        if (on) Add(e.SpanStart, R + "G(" + c.Z + ", " + CallAt(x) + "); ");
        inside();
        if (on) Add(e.Span.End, "; " + R + "Spawned(" + c.Z + ")");
    }

    void Before(AwaitExpressionSyntax a, Ctx c)
    {
        if (model.GetAwaitExpressionInfo(a) is { IsDynamic: false, GetResultMethod: { } r }) Add(a.Expression.SpanStart, R + (r.ReturnsVoid ? "Awaits(" : "Await(") + c.Z + ", " + (CallAt(a.Expression) is var l && l > 0 ? l : Pos(a)) + ", (");
        else skipped.Add("where " + c.Fn.Name + " awaits something dynamic, and what runs meanwhile");
    }
    void After(AwaitExpressionSyntax a)
    {
        if (model.GetAwaitExpressionInfo(a) is { IsDynamic: false, GetResultMethod: not null }) Add(a.Expression.Span.End, ").GetAwaiter(), " + Asks + ")");
    }

    // ---- what the code is

    /// <summary>Under is the segment around one of which nothing tells that it ran.</summary>
    static int Under(Fn f, Piece s) => f.Segs.Where(x => x != s && !x.Dim && x.A <= s.A && x.B >= Math.Min(s.B, s.A + 1)).OrderBy(x => x.A).Select(x => x.Id).LastOrDefault(f.Segs[0].Id);

    public void Report(List<string> l, Dictionary<string, string> known)
    {
        foreach (var f in Fns)
            l.Add(new Json().Of("k", "fn").Of("id", f.Id).Of("name", f.Name).Of("pkg", f.Pkg).Of("file", file).Of("line", f.Line).Of("body", f.Body).Of("end", f.End).Of("recv", f.Recv).Of("lit", f.Lit).Of("of", f.Of).Of("params", f.Params).Of("results", f.Results)
                .Raw("segs", "[" + string.Join(",", f.Segs.Select(s => "{\"id\":" + s.Id + ",\"a\":" + At(s.A) + ",\"b\":" + At(s.B) + (s.Dim ? ",\"under\":" + Under(f, s) : "") + "}")) + "]")
                .Raw("loops", "[" + string.Join(",", f.Loops.Select(x => "[" + x.line + "," + x.body + "," + x.end + "," + x.seg + "]")) + "]")
                .Raw("points", "[" + string.Join(",", f.Points.Select(p => At(p)[..^1] + "," + (p - text.Lines.GetLineFromPosition(p).Start + 1) + "]")) + "]").End());
        foreach (var s in skipped.Distinct()) l.Add(new Json().Of("k", "skipped").Of("name", s).End());
        new Links(model, text, file, Mark, known).Report(l);
    }
}
