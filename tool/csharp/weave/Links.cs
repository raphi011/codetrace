using System;
using System.Collections.Generic;
using System.Linq;
using System.Text;
using Microsoft.CodeAnalysis;
using Microsoft.CodeAnalysis.CSharp;
using Microsoft.CodeAnalysis.CSharp.Syntax;
using Microsoft.CodeAnalysis.Text;

namespace Codetrace.Weave;

/// <summary>Links finds where the names in a file are declared.</summary>
sealed class Links(SemanticModel model, SourceText text, string file, int mark, Dictionary<string, string> known)
{
    static int ids;
    static readonly SymbolDisplayFormat sig = SymbolDisplayFormat.CSharpErrorMessageFormat
        .WithMemberOptions(SymbolDisplayMemberOptions.IncludeType | SymbolDisplayMemberOptions.IncludeParameters | SymbolDisplayMemberOptions.IncludeContainingType | SymbolDisplayMemberOptions.IncludeRef | SymbolDisplayMemberOptions.IncludeConstantValue | SymbolDisplayMemberOptions.IncludeModifiers)
        .WithParameterOptions(SymbolDisplayParameterOptions.IncludeType | SymbolDisplayParameterOptions.IncludeName | SymbolDisplayParameterOptions.IncludeParamsRefOut | SymbolDisplayParameterOptions.IncludeDefaultValue)
        .WithKindOptions(SymbolDisplayKindOptions.IncludeTypeKeyword).WithLocalOptions(SymbolDisplayLocalOptions.None);

    public void Report(List<string> l)
    {
        var defs = new Dictionary<ISymbol, int>(SymbolEqualityComparer.Default);
        foreach (var n in model.SyntaxTree.GetRoot().DescendantNodes().OfType<SimpleNameSyntax>())
        {
            if (n.Identifier.IsMissing || n.IsVar) continue;
            var s = (n.Parent is BaseObjectCreationExpressionSyntax c ? model.GetSymbolInfo(c).Symbol : null) ?? model.GetSymbolInfo(n).Symbol;
            if (s is IMethodSymbol { ReducedFrom: { } r }) s = r;
            s = s?.OriginalDefinition;
            if (s is null or INamespaceSymbol or ILocalSymbol or IParameterSymbol or ITypeParameterSymbol or IRangeVariableSymbol or ILabelSymbol or IDiscardSymbol or IAliasSymbol) continue;
            if (!defs.TryGetValue(s, out var id))
            {
                var j = new Json().Of("k", "def").Of("id", id = ++ids).Of("kind", s switch { INamedTypeSymbol => "type", IMethodSymbol => "func", IFieldSymbol { IsConst: true } => "const", _ => "field" }).Of("name", (s is IMethodSymbol { MethodKind: MethodKind.Constructor } ? "new " : s.ContainingType is { } t && s is not INamedTypeSymbol ? t.Name + "." : "") + (s is IMethodSymbol { MethodKind: MethodKind.Constructor } ? s.ContainingType.Name : s.Name)).Of("sig", s.ToDisplayString(sig));
                var at = s.DeclaringSyntaxReferences.FirstOrDefault(x => known.ContainsKey(x.SyntaxTree.FilePath)) ?? (s.IsImplicitlyDeclared ? s.ContainingType?.DeclaringSyntaxReferences.FirstOrDefault(x => known.ContainsKey(x.SyntaxTree.FilePath)) : null);
                if (at != null)
                {
                    var name = s.Locations.FirstOrDefault(x => x.SourceTree == at.SyntaxTree)?.SourceSpan.Start ?? at.Span.Start;
                    j.Of("file", known[at.SyntaxTree.FilePath]).Of("line", at.SyntaxTree.GetText().Lines.GetLineFromPosition(name).LineNumber + 1);
                }
                else if (Url(s) is { } u) j.Of("url", u);
                l.Add(j.End());
                defs[s] = id;
            }
            var line = text.Lines.GetLineFromPosition(n.Identifier.SpanStart);
            var col = Encoding.UTF8.GetByteCount(text.ToString(TextSpan.FromBounds(line.Start, n.Identifier.SpanStart))) + 1 + (line.LineNumber == 0 ? mark : 0);
            l.Add(new Json().Of("k", "ref").Of("file", file).Of("id", id).Raw("at", "[" + (line.LineNumber + 1) + "," + col + "," + Encoding.UTF8.GetByteCount(n.Identifier.Text) + "]").End());
        }
    }

    /// <summary>Url is the documentation of what comes with .NET.</summary>
    static string? Url(ISymbol s)
    {
        var a = s.ContainingAssembly?.Name ?? "";
        if (!a.StartsWith("System") && !a.StartsWith("Microsoft.AspNetCore") && !a.StartsWith("Microsoft.Extensions") && a is not ("mscorlib" or "netstandard" or "Microsoft.CSharp" or "Microsoft.Win32.Primitives")) return null;
        var t = s as INamedTypeSymbol ?? s.ContainingType;
        if (t == null || t.ContainingNamespace.IsGlobalNamespace) return null;
        var n = "";
        for (var x = t; x != null; x = x.ContainingType) n = x.Name + (x.Arity > 0 ? "-" + x.Arity : "") + (n == "" ? "" : ".") + n;
        var u = t.ContainingNamespace.ToDisplayString() + "." + n;
        if (s is not INamedTypeSymbol) u += "." + (s is IMethodSymbol { MethodKind: MethodKind.Constructor } ? "-ctor" : s.Name);
        return "https://learn.microsoft.com/dotnet/api/" + u.ToLowerInvariant();
    }
}
