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

        /// <summary>Of is 0 if there are too many.</summary>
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

        /// <summary>Plain is a value without the numbers. What is in strings stays.</summary>
        internal static string Plain(string s)
        {
            if (s.IndexOf('#') < 0) return s;
            var b = new StringBuilder(s.Length);
            for (var i = 0; i < s.Length; i++)
            {
                var c = s[i];
                if (c == '"')
                {
                    var from = i++;
                    while (i < s.Length && s[i] != '"') i += s[i] == '\\' ? 2 : 1;
                    if (i >= s.Length) i = s.Length - 1;
                    b.Append(s, from, i - from + 1);
                    continue;
                }
                if (c == '#')
                {
                    var end = i + 1;
                    while (end < s.Length && s[end] >= '0' && s[end] <= '9') end++;
                    if (end > i + 1 && end < s.Length && s[end] == '{') { i = end - 1; continue; }
                }
                b.Append(c);
            }
            return b.ToString();
        }
    }
}
