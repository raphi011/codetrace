using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection.Metadata;
using System.Reflection.PortableExecutable;

namespace Codetrace.Weave;

/// <summary>Tests finds the full names of the tests that -run means, which every test framework takes.</summary>
static class Tests
{
    /// <summary>Find prints type, tab, method. The method is empty if all of the type's are meant. A line that starts with ref names an assembly that is used.</summary>
    public static int Find(string dll, string run)
    {
        using var s = File.OpenRead(dll);
        using var pe = new PEReader(s);
        var m = pe.GetMetadataReader();
        foreach (var h in m.AssemblyReferences) Console.WriteLine("ref\t" + m.GetString(m.GetAssemblyReference(h).Name));
        var types = new List<(string name, List<string> tests)>();
        foreach (var h in m.TypeDefinitions)
        {
            var t = m.GetTypeDefinition(h);
            var tests = new List<string>();
            foreach (var x in t.GetMethods())
            {
                var d = m.GetMethodDefinition(x);
                if (d.GetCustomAttributes().Any(a => IsTest(Attribute(m, m.GetCustomAttribute(a))))) tests.Add(m.GetString(d.Name));
            }
            types.Add((Name(m, h), tests));
        }
        run = run.Replace('+', '.').TrimEnd('(', ')');
        var found = 0;
        void Say(string t, string x) { Console.WriteLine(t + "\t" + x); found++; }
        static bool Ends(string s, string x) => s == x || s.EndsWith("." + x, StringComparison.Ordinal);
        foreach (var (n, tests) in types) if (Ends(n.Replace('+', '.'), run)) Say(n, "");
        if (found > 0) return 0;
        var dot = run.LastIndexOf('.');
        var (type, method) = dot < 0 ? ("", run) : (run[..dot], run[(dot + 1)..]);
        foreach (var (n, tests) in types)
            foreach (var x in tests.Distinct())
                if (x == method && (type == "" || Ends(n.Replace('+', '.'), type))) Say(n, x);
        if (found == 0 && type != "") // it may come from a base in another assembly
            foreach (var (n, _) in types) if (Ends(n.Replace('+', '.'), type)) Say(n, method);
        return 0;
    }

    static bool IsTest(string a) => a.EndsWith("FactAttribute") || a.EndsWith("TheoryAttribute") || a is "TestAttribute" or "TestCaseAttribute" or "TestCaseSourceAttribute" or "TestMethodAttribute" or "DataTestMethodAttribute" || a.EndsWith("TestMethodAttribute");

    static string Attribute(MetadataReader m, CustomAttribute a)
    {
        EntityHandle t = a.Constructor.Kind == HandleKind.MemberReference ? m.GetMemberReference((MemberReferenceHandle)a.Constructor).Parent : m.GetMethodDefinition((MethodDefinitionHandle)a.Constructor).GetDeclaringType();
        return t.Kind switch
        {
            HandleKind.TypeReference => m.GetString(m.GetTypeReference((TypeReferenceHandle)t).Name),
            HandleKind.TypeDefinition => m.GetString(m.GetTypeDefinition((TypeDefinitionHandle)t).Name),
            _ => "",
        };
    }

    static string Name(MetadataReader m, TypeDefinitionHandle h)
    {
        var t = m.GetTypeDefinition(h);
        var n = m.GetString(t.Name);
        if (!t.GetDeclaringType().IsNil) return Name(m, t.GetDeclaringType()) + "+" + n;
        var ns = m.GetString(t.Namespace);
        return ns == "" ? n : ns + "." + n;
    }
}
