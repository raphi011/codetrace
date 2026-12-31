using System;
using System.Collections;
using System.Collections.Generic;
using System.Globalization;
using System.Reflection;
using System.Text;

namespace Codetrace
{
    /// <summary>Dump prints values from their fields. Only methods of .NET's own classes are called.</summary>
    internal sealed class Dump
    {
        internal const string Redacted = "‹redacted›";
        const int Depth = 6, Length = 4000, Most = 50, Long = 1000, Receiver = 800, Scan = 100000;

        readonly StringBuilder b = new StringBuilder();
        readonly List<object> path = new List<object>();
        int length = Length;
        int extra; // what the numbers of objects take in b. A value is as long as it would be without
        bool receiver; // it is in every call, so what is short comes first and the rest may be cut

        internal static string Print(object v, bool receiver, int most)
        {
            var d = new Dump { receiver = receiver && v != null && Rt.Ours(v.GetType().Assembly) };
            if (d.receiver) d.length = Receiver;
            if (most > 0) d.length = Math.Min(d.length, most);
            try { d.Any(v, 0); } catch (Exception e) when (!(e is OutOfMemoryException)) { d.b.Append('…'); }
            return d.b.ToString();
        }
        internal static string Chars(string s, int n)
        {
            var d = new Dump();
            Quote(d.b, s);
            if (n > s.Length) d.b.Append('…');
            return d.b.ToString();
        }
        internal static string Items(Array a, int n)
        {
            var d = new Dump();
            try { if (a is byte[] x) d.Bytes(x, n); else d.List(a, n, 0); } catch (Exception) { d.b.Append('…'); }
            return d.b.ToString();
        }

        bool Full => b.Length - extra > length;
        /// <summary>Put adds what Part gave.</summary>
        StringBuilder Put(string s) { extra += s.Length - Things.Plain(s).Length; return b.Append(s); }

        internal static void Quote(StringBuilder b, string s)
        {
            b.Append('"');
            for (var i = 0; i < s.Length; i++)
            {
                var c = s[i];
                switch (c)
                {
                    case '"': b.Append("\\\""); break;
                    case '\\': b.Append("\\\\"); break;
                    case '\n': b.Append("\\n"); break;
                    case '\r': b.Append("\\r"); break;
                    case '\t': b.Append("\\t"); break;
                    default:
                        var lone = char.IsSurrogate(c) && !(char.IsHighSurrogate(c) ? i + 1 < s.Length && char.IsLowSurrogate(s[i + 1]) : i > 0 && char.IsHighSurrogate(s[i - 1]));
                        if (c < 0x20 || c == 0x7f || lone) b.Append("\\u").Append(((int)c).ToString("x4", CultureInfo.InvariantCulture));
                        else b.Append(c);
                        break;
                }
            }
            b.Append('"');
        }

        void Str(string s)
        {
            var most = receiver ? 100 : Math.Min(Long, length);
            if (s.Length > most) { Quote(b, s.Substring(0, most)); b.Append('…'); } else Quote(b, s);
        }

        static string Name(Type t)
        {
            if (t.IsArray) return Name(t.GetElementType()) + "[]";
            var of = Rt.Ours(t.Assembly) ? t.GetGenericArguments() : Type.EmptyTypes;
            var n = "";
            for (var o = t; o != null; o = t.IsGenericParameter ? null : o.DeclaringType)
            {
                var p = o.Name.Split('`');
                if (p.Length > 1 && int.TryParse(p[1], out var k) && k <= of.Length)
                {
                    p[0] += "<" + string.Join(",", new List<Type>(of).GetRange(of.Length - k, k).ConvertAll(Word)) + ">"; // no blank, or else it would look like the next field
                    Array.Resize(ref of, of.Length - k);
                }
                n = p[0] + (n == "" ? "" : ".") + n;
            }
            var s = t.Namespace ?? "";
            s = s.Substring(s.LastIndexOf('.') + 1);
            return s == "" ? n : s + "." + n;
        }
        static string Word(Type t)
        {
            if (t.IsEnum) return Name(t);
            switch (Type.GetTypeCode(t))
            {
                case TypeCode.Int32: return "int";
                case TypeCode.Int64: return "long";
                case TypeCode.Int16: return "short";
                case TypeCode.UInt32: return "uint";
                case TypeCode.UInt64: return "ulong";
                case TypeCode.UInt16: return "ushort";
                case TypeCode.Boolean: return "bool";
                case TypeCode.Single: return "float";
                case TypeCode.String: case TypeCode.Byte: case TypeCode.SByte: case TypeCode.Char: case TypeCode.Double: case TypeCode.Decimal: return t.Name.ToLowerInvariant();
            }
            return t == typeof(object) ? "object" : Name(t);
        }
        /// <summary>Made tells whether the compiler made a type up.</summary>
        static bool Made(Type t)
        {
            for (; t != null; t = t.DeclaringType) if (t.Name[0] == '<') return true;
            return false;
        }
        internal static string TypeOf(Exception e) => e.GetType().Name.Split('`')[0];

        static readonly System.Text.RegularExpressions.Regex pairs = new System.Text.RegularExpressions.Regex(@"[\p{Cs}]{2}");
        static bool Hide(string n)
        {
            var r = Rt.Redact;
            if (r == null || n == null) return false;
            if (n.Length > 1 && n[0] == '"') n = n.Substring(1, n.Length - 2);
            n = pairs.Replace(n, ((char)0xFFFD).ToString()); // so that . is one of them, as elsewhere
            if (r.IsMatch(n)) return true;
            if (n.IndexOf('.') >= 0) foreach (var p in n.Split('.')) if (r.IsMatch(p)) return true;
            return false;
        }

        void Any(object v, int d)
        {
            if (v == null) { b.Append("null"); return; }
            if (d > Depth || Full) { b.Append('…'); return; }
            var t = v.GetType();
            if (t.IsEnum) { Enumeration(v, t); return; }
            var inv = CultureInfo.InvariantCulture;
            switch (Type.GetTypeCode(t))
            {
                case TypeCode.String: Str((string)v); return;
                case TypeCode.Char: Quote(b, v.ToString()); return;
                case TypeCode.Boolean: b.Append((bool)v ? "true" : "false"); return;
                case TypeCode.Double: b.Append(((double)v).ToString("R", inv)); return;
                case TypeCode.Single: b.Append(((float)v).ToString("R", inv)); return;
                case TypeCode.DateTime: b.Append(((DateTime)v).ToString("yyyy-MM-ddTHH:mm:ss.FFFFFFFK", inv)); return;
                case TypeCode.DBNull: b.Append("DBNull"); return;
                case TypeCode.Object: break;
                default: b.Append(((IFormattable)v).ToString(null, inv)); return;
            }
            if (!t.IsValueType)
            {
                foreach (var o in path) if (ReferenceEquals(o, v)) { b.Append('…'); return; } // it contains itself
                path.Add(v);
            }
            try { Object(v, t, d); } finally { if (!t.IsValueType) path.RemoveAt(path.Count - 1); }
        }

        void Enumeration(object v, Type t)
        {
            var n = Enum.GetName(t, v); // a name of the type's own, or null
            if (n == null && t.IsDefined(typeof(FlagsAttribute), false)) n = v.ToString().Replace(", ", "|");
            b.Append(n ?? Convert.ToString(Convert.ChangeType(v, Enum.GetUnderlyingType(t), CultureInfo.InvariantCulture), CultureInfo.InvariantCulture));
        }

        const BindingFlags All = BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.DeclaredOnly;
        static readonly Dictionary<Type, KeyValuePair<string, FieldInfo>[]> known = new Dictionary<Type, KeyValuePair<string, FieldInfo>[]>();

        /// <summary>FieldsOf are the fields of a type and its bases that are the project's, with the names of the properties they are of.</summary>
        static KeyValuePair<string, FieldInfo>[] FieldsOf(Type t)
        {
            lock (known) if (known.TryGetValue(t, out var k)) return k;
            var l = new List<KeyValuePair<string, FieldInfo>>();
            for (var x = t; x != null && x != typeof(object) && x != typeof(ValueType); x = x.BaseType)
            {
                if (x != t && !Rt.Ours(x.Assembly)) break;
                var own = new List<KeyValuePair<string, FieldInfo>>();
                var all = x.GetFields(All);
                foreach (var f in all)
                {
                    var n = f.Name;
                    if (n.StartsWith("<>3__", StringComparison.Ordinal)) n = n.Substring(5); // what an iterator was given. It gets its copy when it starts
                    else if (Array.Exists(all, g => g.Name == "<>3__" + n)) continue;
                    else if (n.StartsWith("<", StringComparison.Ordinal))
                    {
                        var e = n.IndexOf('>');
                        if (e < 2 || !(n.EndsWith(">k__BackingField", StringComparison.Ordinal) || n.EndsWith(">i__Field", StringComparison.Ordinal) || n.EndsWith(">P", StringComparison.Ordinal))) continue;
                        n = n.Substring(1, e - 1);
                    }
                    if (f.FieldType.IsPointer || Refs(f.FieldType)) continue;
                    own.Add(new KeyValuePair<string, FieldInfo>(n, f));
                }
                l.InsertRange(0, own);
            }
            var seen = new HashSet<string>(); // a field of a base with the name of one further down is Base.id
            for (var i = l.Count - 1; i >= 0; i--) if (!seen.Add(l[i].Key)) l[i] = new KeyValuePair<string, FieldInfo>(l[i].Value.DeclaringType.Name.Split('`')[0] + "." + l[i].Key, l[i].Value);
            var r = l.ToArray();
            lock (known) known[t] = r;
            return r;
        }
        static readonly System.Collections.Concurrent.ConcurrentDictionary<FieldInfo, Func<object, object>> early = new System.Collections.Concurrent.ConcurrentDictionary<FieldInfo, Func<object, object>>();

        /// <summary>Get reads a field. Reflection would first run the static initializers of its type, which are the project's code and may not be due yet.</summary>
        static object Get(FieldInfo f, object o)
        {
            var t = f.DeclaringType;
            if ((t.Attributes & TypeAttributes.BeforeFieldInit) == 0 || t.TypeInitializer == null) return f.GetValue(o);
            return early.GetOrAdd(f, x =>
            {
                var p = System.Linq.Expressions.Expression.Parameter(typeof(object));
                var from = t.IsValueType ? System.Linq.Expressions.Expression.Unbox(p, t) : System.Linq.Expressions.Expression.Convert(p, t);
                return System.Linq.Expressions.Expression.Lambda<Func<object, object>>(System.Linq.Expressions.Expression.Convert(System.Linq.Expressions.Expression.Field(from, x), typeof(object)), p).Compile();
            })(o);
        }
        static bool Refs(Type t)
        {
            if (!t.IsValueType) return false;
            foreach (var a in t.GetCustomAttributesData()) if (a.AttributeType.Name == "IsByRefLikeAttribute") return true;
            return false;
        }

        static object Field(object o, string n)
        {
            for (var t = o.GetType(); t != null; t = t.BaseType)
            {
                var f = t.GetField(n, All);
                if (f != null) return Get(f, o);
            }
            return null;
        }

        void Object(object v, Type t, int d)
        {
            if (v is Array a) { if (v is byte[] x) Bytes(x, x.Length); else if (a.Rank == 1 && a.GetLowerBound(0) == 0) List(a, a.Length, d); else b.Append(Name(t)).Append("{…}"); return; }
            if (v is Exception e) { Error(e); return; }
            if (v is Delegate) { b.Append("func"); return; }
            if (v is Type y) { Quote(b, y.FullName ?? y.Name); return; }
            var own = t;
            while (own != null && own.Assembly.IsDynamic) own = own.BaseType; // what a mocking library or an ORM makes of the project's
            if (own != null && Rt.Ours(own.Assembly)) { Fields(v, own, d); return; }
            if (own != null && own.Assembly == typeof(ValueTuple).Assembly && own.FullName.StartsWith("System.ValueTuple`", StringComparison.Ordinal) || own != null && own.FullName != null && own.FullName.StartsWith("System.Tuple`", StringComparison.Ordinal))
            {
                b.Append("{tuple: [");
                var n = 0;
                var fs = t.GetFields(All);
                foreach (var f in fs)
                {
                    if (n > 0) b.Append(", ");
                    if (secrets.Contains(fs.Length + "\t" + n + "\t" + f.FieldType.Name) || secrets.Contains(fs.Length + "\t" + n + "\t*")) b.Append(Redacted); else Any(Get(f, v), d + 1);
                    n++;
                }
                b.Append("]}");
                return;
            }
            if (Net(t) && Library(v, t, d)) return;
            Opaque(v, t, d);
        }

        /// <summary>secrets are the items of tuples with a name to be redacted: how many items, which one, and its type. The program itself doesn't know the names, so all tuples of that shape are treated alike.</summary>
        static readonly HashSet<string> secrets = new HashSet<string>();
        internal static void Tuples(string dir)
        {
            foreach (var p in System.IO.Directory.GetFiles(dir, "*.tuples")) secrets.UnionWith(System.IO.File.ReadAllLines(p));
        }

        /// <summary>Net tells whether a type comes with .NET, whose methods run nothing of the project here.</summary>
        static bool Net(Type t) { var n = t.Assembly.GetName().Name; return n.StartsWith("System", StringComparison.Ordinal) || n == "mscorlib" || n == "netstandard"; }

        void Fields(object v, Type t, int d)
        {
            var name = Name(t);
            if (Made(t))
            {
                var e = t.Name.IndexOf(">d__", StringComparison.Ordinal); // an iterator
                name = t.Name.IndexOf("AnonymousType", StringComparison.Ordinal) >= 0 ? "new" : e > 1 ? t.Name.Substring(1, e - 1) : "closure";
            }
            b.Append(name);
            if (!t.IsValueType && !Made(t)) { var at = b.Length; b.Append('#').Append(Things.Of(v)); extra += b.Length - at; }
            b.Append('{');
            var n = 0;
            var fs = FieldsOf(t);
            if (receiver && d == 0) { fs = (KeyValuePair<string, FieldInfo>[])fs.Clone(); Array.Sort(fs, (p, q) => Heavy(p.Value.FieldType).CompareTo(Heavy(q.Value.FieldType)) is var c && c != 0 ? c : Array.IndexOf(FieldsOf(t), p).CompareTo(Array.IndexOf(FieldsOf(t), q))); }
            foreach (var f in fs)
            {
                if (n++ > 0) b.Append(", ");
                b.Append(f.Key).Append(": ");
                if (Hide(f.Key)) { b.Append(Redacted); continue; }
                Any(Get(f.Value, v), d + 1);
            }
            // A project's own collection has its items in the library's part
            if (!t.IsValueType && t.BaseType is Type p && p != typeof(object) && !Rt.Ours(p.Assembly) && Net(p) && typeof(ICollection).IsAssignableFrom(p))
            {
                var h = Field(v, "_items") as Array;
                if (h != null && Field(v, "_size") is int size) { b.Append(n > 0 ? ", " : "").Append("items: "); List(h, size, d + 1); }
                else b.Append(n > 0 ? ", …" : "…");
            }
            b.Append('}');
        }
        static int Heavy(Type t) => t.IsPrimitive || t.IsEnum || t == typeof(string) || t == typeof(decimal) ? 0 : 1;

        void Bytes(byte[] x, int n)
        {
            if (n == 0 || n > 32) { b.Append("byte[](").Append(n).Append(" bytes…)"); return; }
            foreach (var c in x) b.Append(c.ToString("x2", CultureInfo.InvariantCulture));
        }

        /// <summary>Hidden has what functions with secrets threw.</summary>
        internal static readonly System.Runtime.CompilerServices.ConditionalWeakTable<Exception, object> Hidden = new System.Runtime.CompilerServices.ConditionalWeakTable<Exception, object>();

        internal static void Hide(Exception e) { if (!Hidden.TryGetValue(e, out _)) Hidden.Add(e, e); }

        /// <summary>Failed is what a task failed with. To ask the task for it would count as if the project had seen it.</summary>
        static Exception Failed(object task)
        {
            var h = Field(task, "m_contingentProperties");
            h = h == null ? null : Field(h, "m_exceptionsHolder");
            h = h == null ? null : Field(h, "m_faultExceptions");
            return h is IList l && l.Count > 0 ? (l[0] as System.Runtime.ExceptionServices.ExceptionDispatchInfo)?.SourceException : null;
        }

        void Error(Exception e)
        {
            string m = null;
            if (Hidden.TryGetValue(e, out _)) m = Redacted;
            else try { m = Field(e, "_message") as string; } catch (Exception) { /* only its type, then */ }
            var n = TypeOf(e);
            b.Append("error(");
            Str(string.IsNullOrEmpty(m) ? n : n + ": " + m);
            b.Append(')');
        }

        string Part(object v, int d)
        {
            int at = b.Length, had = extra;
            Any(v, d);
            var s = b.ToString(at, b.Length - at);
            b.Length = at;
            extra = had;
            return s;
        }

        /// <summary>List prints items. Neighbours that look the same are one with a count, and with the numbers of all.</summary>
        void List(IEnumerable of, int n, int d)
        {
            int at = b.Length, had = extra;
            try
            {
                b.Append('[');
                string last = null;
                var same = new List<string>();
                int from = 0, was = 0, shown = 0, i = 0;
                foreach (var x in of)
                {
                    if (i >= n) break;
                    if (shown == Most || Full || i == Scan) break;
                    var s = Part(x, d + 1);
                    i++;
                    var p = Things.Plain(s);
                    if (p == last) { same.Add(s); continue; }
                    Times(same, from, was);
                    if (i > 1) b.Append(", ");
                    from = b.Length;
                    was = extra;
                    Put(s);
                    same.Clear();
                    same.Add(s);
                    last = p;
                    shown++;
                }
                Times(same, from, was);
                if (i < n) b.Append(i > 0 ? ", … " : "… ").Append(n - i).Append(" more");
                b.Append(']');
            }
            catch (InvalidOperationException) { b.Length = at; extra = had; b.Append("[…]"); } // another thread changes it
        }
        /// <summary>Times writes the neighbours after the first one, which stands at from. was is extra before it.</summary>
        void Times(List<string> same, int from, int was)
        {
            if (same.Count > 3)
            {
                b.Length = from;
                extra = was;
                Put(Things.Together(same)).Append(" ×").Append(same.Count);
            }
            else for (var i = 1; i < same.Count; i++) { b.Append(", "); Put(same[i]); }
        }

        void Map(IDictionary m, bool sort, int d)
        {
            int at = b.Length, had = extra;
            try
            {
                var es = new List<KeyValuePair<string, string>>();
                foreach (DictionaryEntry e in m)
                {
                    if (es.Count == Most) break;
                    var k = Part(e.Key, d + 1);
                    es.Add(new KeyValuePair<string, string>(k, Hide(Things.Plain(k)) ? Redacted : Part(e.Value, d + 1)));
                }
                if (sort) es.Sort((x, y) => string.CompareOrdinal(Things.Plain(x.Key), Things.Plain(y.Key)) is var c && c != 0 ? c : string.CompareOrdinal(x.Key, y.Key));
                b.Append("map{");
                for (var i = 0; i < es.Count; i++) { b.Append(i > 0 ? ", " : ""); Put(es[i].Key).Append(": "); Put(es[i].Value); }
                if (m.Count > es.Count) b.Append(", … ").Append(m.Count - es.Count).Append(" more");
                b.Append('}');
            }
            catch (InvalidOperationException) { b.Length = at; extra = had; b.Append("map{…}"); }
        }

        /// <summary>Collections that can be gone through without running code of the project's, by name.</summary>
        static readonly HashSet<string> lists = new HashSet<string> { "List`1", "LinkedList`1", "Queue`1", "Stack`1", "HashSet`1", "SortedSet`1", "ArrayList", "Queue", "Stack", "ImmutableArray`1", "ImmutableList`1", "ImmutableHashSet`1", "ImmutableQueue`1", "ImmutableStack`1",
            "ConcurrentQueue`1", "ConcurrentStack`1", "ConcurrentBag`1", "BitArray", "FrozenSet`1" };
        static readonly HashSet<string> maps = new HashSet<string> { "Dictionary`2", "SortedDictionary`2", "SortedList`2", "ConcurrentDictionary`2", "ImmutableDictionary`2", "ImmutableSortedDictionary`2", "Hashtable", "OrderedDictionary`2", "ListDictionary", "HybridDictionary" };

        bool Library(object v, Type t, int d)
        {
            var n = t.Name;
            var inv = CultureInfo.InvariantCulture;
            var ns = t.Namespace ?? "";
            if (ns.StartsWith("System.Collections", StringComparison.Ordinal))
            {
                if (lists.Contains(n))
                {
                    if (n == "ImmutableArray`1") { if (!(Field(v, "array") is Array x)) b.Append("null"); else List(x, x.Length, d); return true; }
                    var c = v is ICollection k ? k.Count : t.GetProperty("Count")?.GetValue(v) as int? ?? int.MaxValue;
                    List((IEnumerable)v, c, d);
                    return true;
                }
                if (maps.Contains(n) && v is IDictionary m) { Map(m, !n.StartsWith("Sorted", StringComparison.Ordinal) && !n.StartsWith("Ordered", StringComparison.Ordinal), d); return true; }
                if (n == "KeyValuePair`2")
                {
                    var k = Part(Field(v, "key"), d + 1);
                    b.Append("KeyValuePair{key: ");
                    Put(k).Append(", value: ");
                    if (Hide(Things.Plain(k))) b.Append(Redacted); else Any(Field(v, "value"), d + 1);
                    b.Append('}');
                    return true;
                }
                if (n == "ReadOnlyCollection`1" && Field(v, "list") is object l) { Any(l, d); return true; }
                if (n == "ReadOnlyDictionary`2" && Field(v, "m_dictionary") is object q) { Any(q, d); return true; }
                if (n == "Collection`1" || n == "ObservableCollection`1") { if (Field(v, "items") is object i) { Any(i, d); return true; } }
                b.Append(Name(t)).Append("{…}");
                return true;
            }
            switch (t.FullName)
            {
                case "System.TimeSpan": case "System.Guid": case "System.Version": case "System.Numerics.BigInteger": case "System.Half": case "System.Int128": case "System.UInt128": case "System.IntPtr": case "System.UIntPtr": case "System.Index": case "System.Range": case "System.Text.Rune":
                    b.Append(v is IFormattable x ? x.ToString(null, inv) : v.ToString());
                    return true;
                case "System.DateTimeOffset": b.Append(((DateTimeOffset)v).ToString("yyyy-MM-ddTHH:mm:ss.FFFFFFFK", inv)); return true;
                case "System.DateOnly": case "System.TimeOnly": b.Append(((IFormattable)v).ToString("O", inv)); return true;
                case "System.Text.StringBuilder": { var s = (StringBuilder)v; Str(s.ToString(0, Math.Min(s.Length, Long + 1))); return true; }
                case "System.Uri": case "System.Net.IPAddress": case "System.Net.Mail.MailAddress": case "System.Globalization.CultureInfo": case "System.Text.RegularExpressions.Regex": case "System.IO.FileInfo": case "System.IO.DirectoryInfo":
                    Quote(b, v.ToString());
                    return true;
                case "System.Object": b.Append("object"); return true;
                case "System.Threading.CancellationToken": { var c = (System.Threading.CancellationToken)v; b.Append("CancellationToken{cancelled: ").Append(c.IsCancellationRequested ? "true" : "false").Append('}'); return true; }
            }
            if (v is System.Threading.Tasks.Task w)
            {
                b.Append("Task{");
                var g = t;
                while (g != null && g.Name != "Task`1") g = g.BaseType;
                if (w.Status == System.Threading.Tasks.TaskStatus.RanToCompletion && g != null && g.GetGenericArguments()[0].Name != "VoidTaskResult") { b.Append("result: "); Any(g.GetProperty("Result").GetValue(w), d + 1); }
                else if (w.IsFaulted) { b.Append("failed: "); if (Failed(w) is Exception e) Any(e, d + 1); else b.Append('…'); }
                else b.Append("done: ").Append(w.IsCompleted ? "true" : "false");
                b.Append('}');
                return true;
            }
            if (ns == "System.Threading.Tasks" && n.StartsWith("ValueTask", StringComparison.Ordinal))
            {
                var o = Field(v, "_obj");
                if (o is System.Threading.Tasks.Task) { Any(o, d); return true; }
                b.Append("Task{");
                if (o == null && n != "ValueTask") { b.Append("result: "); Any(Field(v, "_result"), d + 1); } else if (o == null) b.Append("done: true"); else b.Append('…');
                b.Append('}');
                return true;
            }
            if (n == "Lazy`1")
            {
                var made = (bool)t.GetProperty("IsValueCreated").GetValue(v);
                b.Append("Lazy{");
                if (made) { b.Append("value: "); Any(Field(v, "_value"), d + 1); } else b.Append('…');
                b.Append('}');
                return true;
            }
            if (n == "AsyncLocal`1" || n == "ThreadLocal`1") { b.Append(Name(t)).Append("{…}"); return true; }
            if (n == "Memory`1" || n == "ReadOnlyMemory`1" || n == "ArraySegment`1") { b.Append(n.Split('`')[0]).Append("{length: ").Append(t.GetProperty(n[0] == 'A' ? "Count" : "Length").GetValue(v)).Append(", …}"); return true; }
            return false;
        }

        /// <summary>Opaque prints an object of a library: its name, what identifies it, and what it carries of the project.</summary>
        void Opaque(object v, Type t, int d)
        {
            var name = Name(t);
            if (Made(t)) name = name.Substring(0, name.IndexOf('<')).TrimEnd('.');
            b.Append(name == "" ? "object" : name).Append('{');
            var n = 0;
            for (var x = t; x != null && n < 3; x = x.BaseType)
                foreach (var f in x.GetFields(All))
                {
                    if (n == 3) break;
                    var k = f.Name;
                    if (k.EndsWith(">k__BackingField", StringComparison.Ordinal)) k = k.Substring(1, k.IndexOf('>') - 1); else if (!f.IsPublic) k = null;
                    if (k == null || k.IndexOf('<') >= 0) continue;
                    var s = f.FieldType == typeof(string);
                    if (!s && !(Rt.Ours(f.FieldType.Assembly) && !typeof(Delegate).IsAssignableFrom(f.FieldType))) continue;
                    var y = Get(f, v);
                    if (y == null || s && ((string)y).Length == 0) continue;
                    b.Append(k).Append(": ");
                    if (Hide(k)) b.Append(Redacted); else Any(y, d + 1);
                    b.Append(", ");
                    n++;
                }
            b.Append("…}");
        }
    }
}
