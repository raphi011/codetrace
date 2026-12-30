using System;
using System.Collections;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Reflection;
using System.Runtime.Loader;

namespace Codetrace.Weave;

/// <summary>
/// Coverlet counts by line, so two statements on one line are one number to it. Number gives each
/// sequence point of an assembly a line of its own before Coverlet sees it, and prints where it was.
/// Cecil, which comes with Coverlet, does it.
/// </summary>
static class Points
{
    public static int Number(string coverlet, Options o, IEnumerable<string> files)
    {
        AssemblyLoadContext.Default.Resolving += (c, n) =>
        {
            var p = Path.Combine(coverlet, n.Name + ".dll");
            return File.Exists(p) ? c.LoadFromAssemblyPath(p) : null;
        };
        foreach (var f in files) One(f, o);
        return 0;
    }

    [System.Runtime.CompilerServices.MethodImpl(System.Runtime.CompilerServices.MethodImplOptions.NoInlining)]
    static void One(string file, Options o)
    {
        var tmp = file + ".numbered";
        var r = new Mono.Cecil.DefaultAssemblyResolver();
        r.AddSearchDirectory(Path.GetDirectoryName(file));
        try { if (!File.Exists(Path.ChangeExtension(file, ".pdb"))) return; } catch (ArgumentException) { return; }
        using (var m = Mono.Cecil.ModuleDefinition.ReadModule(file, new Mono.Cecil.ReaderParameters { ReadSymbols = true, AssemblyResolver = r, InMemory = true }))
        {
            if (!m.HasSymbols || !m.GetTypes().SelectMany(t => t.Methods).Any(x => x.HasBody && x.DebugInformation.HasSequencePoints && o.Files.ContainsKey(x.DebugInformation.SequencePoints[0].Document.Url))) return;
            Console.WriteLine("module\t" + Path.GetFileNameWithoutExtension(file) + "\t" + Path.GetFileName(file));
            var n = new Dictionary<string, int>();
            foreach (var t in m.GetTypes())
                foreach (var x in t.Methods)
                {
                    if (!x.HasBody || !x.DebugInformation.HasSequencePoints) continue;
                    foreach (var s in x.DebugInformation.SequencePoints)
                    {
                        if (s.IsHidden) continue;
                        var url = s.Document.Url;
                        n.TryGetValue(url, out var k);
                        n[url] = ++k;
                        Console.WriteLine(k + "\t" + s.StartLine + "\t" + s.StartColumn + "\t" + url);
                        s.StartLine = s.EndLine = k;
                        s.StartColumn = 1;
                        s.EndColumn = 2;
                    }
                }
            m.Write(tmp, new Mono.Cecil.WriterParameters { WriteSymbols = true });
        }
        File.Move(tmp, file, true);
        var pdb = Path.ChangeExtension(tmp, ".pdb");
        if (File.Exists(pdb)) File.Move(pdb, Path.ChangeExtension(file, ".pdb"), true);
    }
}
