using System;
using System.Collections.Generic;
using System.Runtime.CompilerServices;
using System.Text;

namespace Codetrace
{
    /// <summary>
    /// Things tells the project's objects apart: each has a number for all of the run. Neither Equals nor GetHashCode of theirs is
    /// asked, and none is kept alive. A struct has none: it is copied wherever it goes.
    /// </summary>
    internal static class Things
    {
        internal static int Most = 1 << 21; // The ones after them have no number
        internal static volatile int Full; // how many have a number, once there are too many

        sealed class Number { internal int N; }
        static readonly ConditionalWeakTable<object, Number> numbers = new ConditionalWeakTable<object, Number>();
        static int last;

        /// <summary>Of is 0 if there are too many: then nobody can tell which object it is.</summary>
        internal static int Of(object o)
        {
            lock (numbers)
            {
                if (numbers.TryGetValue(o, out var n)) return n.N;
                if (last >= Most) { Full = last; return 0; }
                numbers.Add(o, new Number { N = ++last });
                return last;
            }
        }

        /// <summary>Tags are the places of the numbers in a value: from the # to the {. What is in strings is the program's.</summary>
        static List<int[]> Tags(string s)
        {
            var l = new List<int[]>();
            for (var i = 0; i < s.Length; i++)
            {
                var c = s[i];
                if (c == '"') { for (i++; i < s.Length && s[i] != '"'; i++) if (s[i] == '\\') i++; continue; }
                if (c != '#') continue;
                var e = i + 1;
                while (e < s.Length && (s[e] >= '0' && s[e] <= '9' || s[e] == '/')) e++;
                if (e > i + 1 && e < s.Length && s[e] == '{') { l.Add(new[] { i, e }); i = e; }
            }
            return l;
        }

        /// <summary>Plain is a value without the numbers.</summary>
        internal static string Plain(string s)
        {
            if (s.IndexOf('#') < 0) return s;
            var tags = Tags(s);
            if (tags.Count == 0) return s;
            var b = new StringBuilder(s.Length);
            var from = 0;
            foreach (var t in tags) { b.Append(s, from, t[0] - from); from = t[1]; }
            return b.Append(s, from, s.Length - from).ToString();
        }

        const int Long = 20000; // how long the values may be when all are written out

        /// <summary>Together is one text for values that only differ in the numbers: A#1/2/3{…}, or A#0{…} if that would be too much.</summary>
        internal static string Together(List<string> l)
        {
            var first = l[0];
            if (l.TrueForAll(s => s == first)) l = new List<string> { first };
            var all = l.Count == 1 || (long)l.Count * first.Length <= Long;
            var tags = all ? l.ConvertAll(Tags) : new List<List<int[]>> { Tags(first) };
            var b = new StringBuilder();
            var from = 0;
            for (var k = 0; k < tags[0].Count; k++)
            {
                var t = tags[0][k];
                b.Append(first, from, t[0] - from).Append('#');
                from = t[1];
                var one = Digits(first, t);
                if (!all || one.IndexOf('/') >= 0) { b.Append('0'); continue; } // a list in there would look like that of these
                var no = new string[l.Count];
                for (var i = 0; i < no.Length; i++) no[i] = Digits(l[i], tags[i][k]);
                b.Append(Array.TrueForAll(no, n => n == one) ? one : string.Join("/", no));
            }
            return b.Append(first, from, first.Length - from).ToString();
        }
        static string Digits(string s, int[] t) => s.Substring(t[0] + 1, t[1] - t[0] - 1);
    }
}
