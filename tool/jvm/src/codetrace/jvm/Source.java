package codetrace.jvm;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.BitSet;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

/**
 * What a source file declares and where: functions, lambdas and loops with their exact range.
 * Bytecode knows lines only. This is no parser: it matches brackets and looks at what is around them.
 */
final class Source {
    enum Kind { FUN, CTOR, HEADER, INIT, GET, SET, LAMBDA, LOOP }

    static final class Tok {
        final String s;
        final int line, col, endLine, endCol; // columns count bytes from 1, the end is exclusive
        int match = -1; // the other bracket
        boolean claimed; // a brace that belongs to a declaration or a statement
        final boolean name;

        Tok(String s, int line, int col, int endLine, int endCol, boolean name) {
            this.s = s; this.line = line; this.col = col; this.endLine = endLine; this.endCol = endCol; this.name = name;
        }
        public String toString() { return s + "@" + line + ":" + col; }
    }

    /** Something with a body. from is its first token, open and end the first and last of the body. */
    static final class Decl {
        Kind kind;
        String name, type; // type is the class around it
        int from, open, end;
        boolean braces, extension, inline;
        final List<String> params = new ArrayList<>(), types = new ArrayList<>();
        int line, body, last;
        boolean used;
        int same; // how many of this name the class has
        int holder = -1; // the brace around it when that is an anonymous class or an enum constant
        public String toString() { return kind + " " + type + "." + name + params + types + " " + line + "-" + body + "-" + last; }
    }

    static final class Type { String name; int from, open, end; boolean record; }

    final boolean kotlin;
    final String text;
    final String[] lines;
    final List<Tok> toks = new ArrayList<>();
    final List<Decl> decls = new ArrayList<>();
    final List<Type> types = new ArrayList<>();
    final int[] firstOnLine; // token index, or -1

    static final Set<String> WORDS = new HashSet<>(Arrays.asList(("if for while do switch when catch try else finally synchronized return throw new case default "
        + "assert break continue this super yield instanceof in is as").split(" ")));

    Source(String text, boolean kotlin) {
        this.text = text;
        this.kotlin = kotlin;
        lines = text.split("\n", -1);
        new Lexer().code(text.length(), false);
        match();
        firstOnLine = new int[lines.length + 2];
        Arrays.fill(firstOnLine, -1);
        for (int i = toks.size() - 1; i >= 0; i--) firstOnLine[toks.get(i).line] = i;
        findTypes();
        if (kotlin) kotlin(); else java();
        for (Decl d : decls) {
            d.line = toks.get(d.from).line;
            d.body = Math.max(d.line, toks.get(d.kind == Kind.LOOP && !d.braces ? d.open - 1 : d.open).line);
            d.last = Math.max(d.body, toks.get(d.end).endLine);
        }
        for (Decl d : decls) d.holder = unnamed(d.from);
        for (Decl d : decls) for (Decl e : decls) if (d.kind == e.kind && eq(d.name, e.name) && eq(d.type, e.type) && d.holder == e.holder) d.same++;
        label();
        decls.sort((a, b) -> a.from != b.from ? a.from - b.from : b.end - a.end);
    }

    /** Braces of enum constants and anonymous classes with functions, and what these are called. */
    final java.util.TreeMap<Integer, String> bodies = new java.util.TreeMap<>();

    private int unnamed(int i) {
        int e = encloser(i);
        if (e < 0) return -1;
        for (Type t : types) if (t.open == e) return t.name.isEmpty() ? e : -1;
        for (Decl d : decls) if (d.open == e) return -1;
        return inType(i) ? e : -1;
    }

    /** constant is the enum constant that a brace is the body of, or null. */
    private String constant(int e) {
        int n = e - 1;
        if (is(n, ")") && match(n) > 0) n = match(n) - 1;
        if (!name(n) || !is(n - 1, ",", "{")) return null;
        int o = encloser(n);
        for (Type t : types) if (t.open == o && o >= 0 && (is(t.from, "enum") || is(t.from - 1, "enum"))) return toks.get(n).s;
        return null;
    }

    private void label() {
        java.util.Map<Integer, List<Integer>> by = new java.util.HashMap<>(); // anonymous ones, by the function around them
        for (Decl d : decls) {
            int e = d.holder;
            if (e < 0 || bodies.containsKey(e)) continue;
            String c = constant(e);
            bodies.put(e, c == null ? "" : c);
            if (c != null) continue;
            int f = -1;
            for (Decl o : decls) if (o.kind != Kind.LAMBDA && o.kind != Kind.LOOP && o.kind != Kind.HEADER && o.open < e && e < o.end) f = Math.max(f, o.open);
            by.computeIfAbsent(f, k -> new ArrayList<>()).add(e);
        }
        for (java.util.Map.Entry<Integer, List<Integer>> x : by.entrySet()) {
            java.util.Collections.sort(x.getValue());
            if (x.getKey() < 0 || x.getValue().size() > 1) for (int k = 0; k < x.getValue().size(); k++) bodies.put(x.getValue().get(k), "anonymous" + (k + 1));
        }
    }

    static boolean eq(Object a, Object b) { return a == null ? b == null : a.equals(b); }

    // ---- tokens

    private static final char TICK = 96;
    private static final String HOLE = "$" + "{";

    private final class Lexer {
        int i = 0, line = 1, col = 1;

        char at(int k) { return k < text.length() ? text.charAt(k) : 0; }
        boolean is(String s) { return text.startsWith(s, i); }
        void step() {
            if (i >= text.length()) return;
            char c = text.charAt(i++);
            if (c == '\n') { line++; col = 1; }
            else col += c < 0x80 ? 1 : c < 0x800 || Character.isSurrogate(c) ? 2 : 3;
        }
        void step(int n) { while (n-- > 0) step(); }

        /** code reads up to end, or in a string's hole to the brace that closes it. */
        void code(int end, boolean hole) {
            int depth = 0;
            while (i < end) {
                char c = at(i);
                if (Character.isWhitespace(c)) { step(); continue; }
                if (is("//")) { while (i < end && at(i) != '\n') step(); continue; }
                if (is("/*")) {
                    int d = 0;
                    do {
                        if (is("/*") && (kotlin || d == 0)) { d++; step(2); }
                        else if (is("*/")) { d--; step(2); }
                        else step();
                    } while (d > 0 && i < end);
                    continue;
                }
                int a = i, l = line, k = col;
                if (is("\"\"\"")) { step(3); string("\"\"\"", !kotlin, end); add("\"", l, k); continue; }
                if (c == '"') { step(); string("\"", true, end); add("\"", l, k); continue; }
                if (c == '\'') {
                    step();
                    while (i < end && at(i) != '\'' && at(i) != '\n') { if (at(i) == '\\') step(); step(); }
                    step(); add("'", l, k); continue;
                }
                if (c == TICK) {
                    step();
                    while (i < end && at(i) != TICK && at(i) != '\n') step();
                    step();
                    toks.add(new Tok(text.substring(a + 1, Math.max(a + 1, i - 1)), l, k, line, col, true));
                    continue;
                }
                if (Character.isJavaIdentifierStart(c)) {
                    while (i < end && Character.isJavaIdentifierPart(at(i))) step();
                    toks.add(new Tok(text.substring(a, i), l, k, line, col, true));
                    continue;
                }
                if (Character.isDigit(c)) {
                    while (i < end && (Character.isLetterOrDigit(at(i)) || at(i) == '_' || at(i) == '.' && Character.isDigit(at(i + 1)))) step();
                    add("0", l, k); continue;
                }
                if (hole && c == '}' && depth == 0) return;
                if (c == '{') depth++;
                if (c == '}') depth--;
                String op = null;
                for (String o : OPS) if (is(o)) { op = o; break; }
                if (op == null) op = String.valueOf(c);
                step(op.length());
                add(op, l, k);
            }
        }

        void add(String s, int l, int k) { toks.add(new Tok(s, l, k, line, col, false)); }

        void string(String close, boolean escape, int end) {
            while (i < end && !is(close)) {
                char c = at(i);
                if (c == '\n' && close.length() == 1) return;
                if (escape && c == '\\') { step(2); continue; }
                if (kotlin && is(HOLE)) { step(2); code(end, true); step(); continue; }
                step();
            }
            step(close.length());
            while (close.length() == 3 && at(i) == '"') step(); // it may end with a quote of its own
        }
    }

    // Not >>, which may end two lists of type arguments.
    private static final String[] OPS = {"...", "->", "::", "?.", "?:", "&&", "||", "==", "!=", "<=", ">=", "++", "--", "+=", "-=", "*=", "/=", "%=", "..", "!!"};

    private void match() {
        List<Integer> st = new ArrayList<>();
        for (int i = 0; i < toks.size(); i++) {
            Tok t = toks.get(i);
            if (t.name) continue;
            if (t.s.equals("(") || t.s.equals("[") || t.s.equals("{")) st.add(i);
            else if (t.s.equals(")") || t.s.equals("]") || t.s.equals("}")) {
                String o = t.s.equals(")") ? "(" : t.s.equals("]") ? "[" : "{";
                for (int k = st.size() - 1; k >= 0; k--)
                    if (toks.get(st.get(k)).s.equals(o)) {
                        t.match = st.get(k);
                        toks.get(st.get(k)).match = i;
                        while (st.size() > k) st.remove(st.size() - 1);
                        break;
                    }
            }
        }
    }

    boolean is(int i, String... s) {
        if (i < 0 || i >= toks.size()) return false;
        for (String x : s) if (toks.get(i).s.equals(x)) return true;
        return false;
    }
    boolean name(int i) { return i >= 0 && i < toks.size() && toks.get(i).name; }
    boolean open(int i) { return is(i, "(", "[", "{") && !name(i) && toks.get(i).match > i; }
    boolean close(int i) { return is(i, ")", "]", "}") && !name(i); }
    int match(int i) { return toks.get(i).match; }
    int skip(int i) { return open(i) ? match(i) + 1 : i + 1; }
    boolean newline(int i) { return i > 0 && i < toks.size() && toks.get(i).line > toks.get(i - 1).endLine; }

    /** skipAngles returns the token after type arguments, or i. */
    int skipAngles(int i) {
        if (!is(i, "<")) return i;
        int d = 0;
        for (int k = i; k < toks.size() && k < i + 200; k++) {
            if (is(k, "<")) d++;
            else if (is(k, ">")) { if (--d == 0) return k + 1; }
            else if (is(k, ";", "{", "}")) return i;
        }
        return i;
    }

    /** encloser returns the brace around a token, or -1. */
    int encloser(int i) {
        for (int k = i - 1; k >= 0; k--) {
            if (close(k) && match(k) >= 0) { k = match(k); continue; }
            if (is(k, "{") && open(k)) return k;
        }
        return -1;
    }

    /** typeAt is the class around a token, with those around it. */
    String typeAt(int i) {
        String s = null;
        for (Type t : types) if (t.open < i && i < t.end && !t.name.isEmpty()) s = t.name; // in source order, so the innermost is last
        return s;
    }

    private void findTypes() {
        for (int i = 0; i < toks.size(); i++) {
            if (!name(i) || is(i - 1, ".", "::", "?.")) continue;
            boolean rec = !kotlin && is(i, "record") && name(i + 1) && is(i + 2, "(", "<");
            if (!is(i, "class", "interface", "enum", "object") && !rec) continue;
            if (kotlin && is(i, "enum") || !kotlin && is(i, "object")) continue;
            Type t = new Type();
            t.from = i; t.record = rec;
            int k = i + 1;
            t.name = name(k) && !(kotlin && newline(k)) ? toks.get(k++).s : is(i, "object") && is(i - 1, "companion") ? "Companion" : "";
            if (t.name.isEmpty() && !kotlin) continue;
            int first = k;
            boolean body = false;
            for (; k < toks.size(); k = skip(k)) {
                if (is(k, "{")) { body = true; break; }
                if (is(k, ";", "}", ")", "=") || is(k, ",") && t.name.isEmpty()) break;
                if (kotlin && newline(k)) {
                    boolean on = is(k, ":", ",", "where", "by", "constructor", ">") || is(k - 1, ":", ",", "where", "by", "<", "constructor") || k == first && is(k, "(")
                        || name(k) && MODS.contains(toks.get(k).s) && is(skipMods(k), "constructor");
                    if (!on) break;
                }
            }
            if (body && open(k)) { t.open = k; t.end = match(k); toks.get(k).claimed = true; }
            else t.open = t.end = k - 1;
            types.add(t);
        }
    }
    private int skipMods(int k) { while (name(k) && MODS.contains(toks.get(k).s)) k++; return k; }

    private Decl add(Kind kind, String name, int from, int open, int end) {
        Decl d = new Decl();
        int n = toks.size() - 1;
        d.kind = kind; d.name = name; d.from = from; d.open = Math.min(open, n); d.end = Math.min(Math.max(end, d.open), n);
        d.braces = is(open, "{");
        d.type = typeAt(from);
        decls.add(d);
        return d;
    }

    /** params reads names and types between parentheses. */
    private void params(Decl d, int open) {
        int end = match(open);
        for (int a = open + 1; a < end; ) {
            int b = a, colon = -1, depth = 0;
            for (; b < end; b = skip(b)) {
                if (is(b, "<")) depth++;
                if (is(b, ">")) depth--;
                if (is(b, ",") && depth <= 0) break;
                if (is(b, ":") && colon < 0) colon = b;
            }
            int k = a;
            while (k < b && (is(k, "@") || is(k, "final", "vararg", "noinline", "crossinline"))) {
                if (is(k, "@")) { k += 2; while (is(k, ".")) k += 2; if (is(k, "(")) k = skip(k); } else k++;
            }
            if (kotlin && colon > a) {
                d.params.add(toks.get(colon - 1).s);
                d.types.add(type(colon + 1, b));
            } else if (b > a) {
                int n = b - 1;
                while (n > a && !name(n)) n--;
                d.params.add(toks.get(n).s);
                d.types.add(type(k, n));
            }
            a = b + 1;
        }
    }

    /** type is a type without its arguments and package. */
    private String type(int a, int b) {
        StringBuilder s = new StringBuilder();
        int d = 0;
        for (int k = a; k < b; k++) {
            if (is(k, "=") && d == 0) break;
            if (is(k, "<")) d++;
            if (d == 0) {
                if (is(k, ".")) { s.setLength(0); continue; }
                s.append(toks.get(k).s);
            }
            if (is(k, ">")) d--;
        }
        return s.toString();
    }

    /** start walks back over modifiers and types to the first token of a declaration, after its annotations. */
    private int start(int i) {
        int k = i;
        while (k > 0) {
            if (is(k - 1, ";", "{", "}", ")", "->") && !name(k - 1)) break; // ) ends an annotation
            if (kotlin && newline(k) && !(name(k - 1) && MODS.contains(toks.get(k - 1).s))) break;
            if (kotlin && is(k - 1, "=", ",", "(")) break;
            k--;
        }
        while (k < i && is(k, "@")) {
            k += 2;
            while (is(k, ".")) k += 2;
            if (is(k, "(")) k = skip(k);
        }
        return Math.min(k, i);
    }
    private static final Set<String> MODS = new HashSet<>(Arrays.asList(("public private protected internal override open final abstract suspend inline infix operator tailrec "
        + "external data inner sealed static synchronized default const lateinit actual expect companion annotation value fun").split(" ")));

    // ---- Java

    private void java() {
        for (int i = 0; i < toks.size(); i++) {
            Tok t = toks.get(i);
            if (is(i, "->") && !t.name) { javaLambda(i); continue; }
            if (is(i, "{") && open(i) && !t.claimed && (is(i - 1, "{", "}", ";") || is(i - 1, "static")) && inType(i)) {
                t.claimed = true;
                boolean st = is(i - 1, "static");
                add(Kind.INIT, st ? "static" : "init", st ? i - 1 : i, i, match(i));
                continue;
            }
            if (!t.name || loop(i) || WORDS.contains(t.s)) continue;
            if (is(i + 1, "{") && open(i + 1) && t.s.equals(typeAt(i)) && inType(i)) { // a record's compact constructor
                Decl d = add(Kind.CTOR, t.s, start(i), i + 1, match(i + 1));
                toks.get(i + 1).claimed = true;
                for (Type r : types) if (r.name.equals(t.s) && r.record) {
                    int o = skipAngles(r.from + 2);
                    if (is(o, "(")) params(d, o);
                }
                continue;
            }
            if (!open(i + 1) || !is(i + 1, "(") || is(i - 1, ".", "new", "@")) continue;
            int k = match(i + 1) + 1;
            while (is(k, "[")) k = skip(k);
            if (is(k, "throws")) while (k < toks.size() && !is(k, "{", ";")) k++;
            if (!is(k, "{") || !open(k) || !inType(i)) continue;
            boolean ctor = t.s.equals(typeAt(i)) && (!name(i - 1) && !is(i - 1, "]") || name(i - 1) && MODS.contains(toks.get(i - 1).s) || is(i - 2, "@"));
            if (!ctor && !(name(i - 1) || is(i - 1, ">", "]"))) continue; // an enum constant with a body
            toks.get(k).claimed = true;
            params(add(ctor ? Kind.CTOR : Kind.FUN, t.s, start(i), k, match(k)), i + 1);
        }
    }

    /** inType tells whether a token is directly in the body of a class, also of an anonymous one. */
    private boolean inType(int i) {
        int e = encloser(i);
        if (e < 0) return false;
        for (Type t : types) if (t.open == e) return true;
        int n = e - 1;
        if (is(n, ")") && match(n) > 0) { // new Foo<Bar>(...) {, or an enum constant with arguments
            n = match(n) - 1;
            if (is(n, ">")) { int d = 0; for (; n > 0; n--) { if (is(n, ">")) d++; if (is(n, "<") && --d == 0) { n--; break; } } }
            while (name(n) && is(n - 1, ".")) n -= 2;
            if (is(n - 1, "new")) return true;
        }
        if (!name(n) || WORDS.contains(toks.get(n).s) || is(n, "static") || !is(n - 1, ",", "{")) return false;
        int o = encloser(n);
        for (Type t : types) if (t.open == o && is(t.from, "enum")) return true;
        return false;
    }

    private void javaLambda(int i) {
        for (int k = i - 1; k >= 0; k--) { // case X ->, default ->
            if (is(k, "case", "default") && name(k)) return;
            if (is(k, ")") && match(k) >= 0) { k = match(k); continue; }
            if (is(k, ";", "{", "}", "(", "->", "=")) break;
        }
        int from = i - 1, end;
        if (is(from, ")")) from = match(from);
        if (from < 0) return;
        if (open(i + 1) && is(i + 1, "{")) { end = match(i + 1); toks.get(i + 1).claimed = true; }
        else {
            int k = i + 1;
            while (k < toks.size() && !is(k, ",", ";") && !close(k)) k = skip(k);
            end = k - 1;
        }
        Decl d = add(Kind.LAMBDA, null, from, i + 1, end);
        if (is(from, "(")) params(d, from); else d.params.add(toks.get(from).s);
    }

    // ---- loops, in both languages

    private boolean loop(int i) {
        int body;
        if (is(i, "for") && is(i + 1, "(") && open(i + 1)) body = match(i + 1) + 1;
        else if (is(i, "while") && is(i + 1, "(") && open(i + 1)) {
            body = match(i + 1) + 1;
            if (is(i - 1, "}") && match(i - 1) > 0 && is(match(i - 1) - 1, "do") || is(body, ";")) return false;
        } else if (is(i, "do") && is(i + 1, "{")) body = i + 1;
        else return false;
        if (body >= toks.size()) return false;
        Decl d = add(Kind.LOOP, toks.get(i).s, i, body, stmtEnd(body));
        if (d.braces) toks.get(body).claimed = true;
        return true;
    }

    /** stmtEnd is the last token of the statement at i. */
    int stmtEnd(int i) {
        if (i >= toks.size()) return toks.size() - 1;
        if (is(i, "{") && open(i)) return match(i);
        if (is(i, "for", "while", "if") && open(i + 1)) {
            int e = stmtEnd(match(i + 1) + 1);
            if (is(i, "if") && is(e + 1, "else")) e = stmtEnd(e + 2);
            return e;
        }
        if (kotlin) return exprEnd(i);
        int k = i;
        while (k < toks.size() && !is(k, ";") && !close(k)) k = skip(k);
        return is(k, ";") ? k : k - 1;
    }

    // ---- Kotlin

    private void kotlin() {
        for (int i = 0; i < toks.size(); i++) {
            Tok t = toks.get(i);
            if (is(i, "{") && !t.name) {
                if (!t.claimed && open(i)) brace(i);
                continue;
            }
            if (!t.name || loop(i)) continue;
            if (t.s.equals("fun") && !is(i + 1, "interface")) { fun(i); continue; }
            if (t.s.equals("init") && is(i + 1, "{") && open(i + 1)) { toks.get(i + 1).claimed = true; add(Kind.INIT, "init", i, i + 1, match(i + 1)); continue; }
            if (t.s.equals("constructor") && is(i + 1, "(") && open(i + 1)) {
                boolean header = false;
                for (Type y : types) header |= i > y.from && i <= y.open;
                if (header) continue;
                int k = match(i + 1) + 1;
                if (is(k, ":")) { k += 2; if (is(k, "(")) k = skip(k); }
                boolean b = is(k, "{") && open(k);
                if (b) toks.get(k).claimed = true;
                params(add(Kind.CTOR, "constructor", start(i), b ? k : k - 1, b ? match(k) : k - 1), i + 1);
                continue;
            }
            if (is(i, "get", "set") && is(i + 1, "(") && open(i + 1) && !is(i - 1, ".", "?.", "fun", "::", "=", "(", "return")) accessor(i);
        }
        for (Type t : types) { // the primary constructor runs the initializers of the class
            Decl d = add(Kind.HEADER, t.name, start(t.from), t.open, t.end);
            d.type = t.name;
            for (int k = skipAngles(t.from + 2); k <= t.open && !is(k, ":", "{"); k++) if (is(k, "(") && open(k)) { params(d, k); break; }
        }
    }

    private void fun(int i) {
        int p = skipAngles(i + 1); // up to the parameters. A receiver may have type arguments
        while (p < toks.size() && !(is(p, "(") && (name(p - 1) || p == i + 1) && !is(match(p) + 1, "."))) {
            int q = is(p, "<") ? skipAngles(p) : skip(p);
            if (q == p || is(p, "{", "}", "=")) return;
            p = q;
        }
        if (!open(p)) return;
        String nm = p - 1 > i ? toks.get(p - 1).s : null;
        int b = match(p) + 1;
        for (; b < toks.size(); b = is(b, "<") ? Math.max(b + 1, skipAngles(b)) : skip(b)) {
            if (is(b, "{", "=")) break;
            if (is(b, ";", "}", ",", ")")) return;
            if (newline(b) && !is(b, ":", "where", "->", ".") && !is(b - 1, ":", ",", ".", "->", "where")) return;
        }
        if (b >= toks.size()) return;
        boolean br = is(b, "{") && open(b);
        if (br) toks.get(b).claimed = true;
        Decl d = add(nm == null ? Kind.LAMBDA : Kind.FUN, nm, start(i), br ? b : b + 1, br ? match(b) : exprEnd(b + 1));
        for (int k = d.from; k < i; k++) d.inline |= is(k, "inline");
        d.extension = nm != null && is(p - 2, ".", "?.");
        params(d, p);
    }

    private void accessor(int i) {
        int k = match(i + 1) + 1;
        if (is(k, ":")) { k++; while (k < toks.size() && !is(k, "{", "=") && !newline(k)) k = skip(k); }
        if (!is(k, "{", "=")) return;
        int e = encloser(i), v = i - 1;
        while (v > e && !(is(v, "val", "var") && name(v))) v = close(v) && match(v) >= 0 ? match(v) - 1 : v - 1;
        if (v <= e) return;
        String nm = null;
        for (int n = skipAngles(v + 1); n < i && !is(n, ":", "=", "by") && !(newline(n) && nm != null); n = Math.max(n + 1, skipAngles(n))) if (name(n)) nm = toks.get(n).s;
        if (nm == null) return;
        boolean br = is(k, "{") && open(k);
        if (br) toks.get(k).claimed = true;
        params(add(is(i, "get") ? Kind.GET : Kind.SET, nm, start(i), br ? k : k + 1, br ? match(k) : exprEnd(k + 1)), i + 1);
    }

    /** brace adds a lambda, unless the brace is a statement's. */
    private void brace(int i) {
        if (constant(i) != null) return;
        if (is(i - 1, "else", "try", "finally", "do", "when") && name(i - 1)) return;
        if (is(i - 1, ")") && match(i - 1) > 0 && is(match(i - 1) - 1, "if", "for", "while", "when", "catch")) return;
        if (is(i - 1, "->")) { // a branch of when, or a lambda that returns one
            int e = encloser(i);
            if (e > 0 && (is(e - 1, "when") || is(e - 1, ")") && is(match(e - 1) - 1, "when"))) return;
        }
        Decl d = add(Kind.LAMBDA, null, i, i, match(i));
        for (int k = i + 1; k < match(i); k = skip(k)) { // { a, (b, c): T ->
            if (is(k, "->")) {
                int depth = 0;
                for (int j = i + 1; j < k; j++) {
                    if (is(j, "<")) depth++;
                    if (is(j, ">")) depth--;
                    if (name(j) && depth == 0 && !is(j - 1, ":", ".")) d.params.add(toks.get(j).s);
                }
                return;
            }
            if (!name(k) && !is(k, ",", ":", "(", ")", "<", ">", "?", ".", "*") || newline(k) && k > i + 1 && !is(k - 1, ",")) return;
        }
    }

    private static final Set<String> GOES_ON = new HashSet<>(Arrays.asList(". ?. ?: && || as else :: -> == != <= >= catch finally".split(" ")));
    private static final Set<String> WANTS = new HashSet<>(Arrays.asList(". ?. ?: && || as = , -> == != <= >= < + - * / % += -= *= /= .. else return throw in is to and or until downTo step".split(" ")));

    // ---- expressions over several lines

    private int[] first; // the token that the statement of each one begins with
    private int[] ends; // by that, the last token of the statement

    /** first tells which tokens are of one statement. What is in the { } of an expression is of others. */
    int first(int i) {
        if (first != null) return first[i];
        first = new int[toks.size()];
        ends = new int[toks.size()];
        BitSet soft = new BitSet(); // the braces around the elements of an array
        List<int[]> around = new ArrayList<>();
        int cur = 0, deep = 0;
        boolean next = true;
        for (int k = 0; k < toks.size(); k++) {
            boolean sign = !name(k);
            if (sign && is(k, "}") && match(k) >= 0 && !soft.get(match(k))) {
                if (!around.isEmpty()) { int[] o = around.remove(around.size() - 1); cur = o[0]; deep = o[1]; }
                first[k] = cur; ends[cur] = k;
                next = deep == 0 && (kotlin ? is(k + 1, "else") ? then(cur) : newline(k + 1) && !GOES_ON.contains(toks.get(k + 1).s) : name(k + 1) && !is(k + 1, "instanceof") || is(k + 1, "{", "(", "@"));
                continue;
            }
            boolean otherwise = !sign && is(k, "else") && deep == 0 && (!kotlin || next || then(cur));
            if (next || otherwise || kotlin && deep == 0 && newline(k) && !GOES_ON.contains(toks.get(k).s) && !WANTS.contains(toks.get(k - 1).s)
                && !(is(k - 1, ")") && match(k - 1) > 0 && is(match(k - 1) - 1, "if", "when"))) cur = k;
            first[k] = cur; ends[cur] = k;
            next = otherwise || !sign && is(k, "do", "try", "finally");
            if (!sign) continue;
            if (open(k)) {
                if (is(k, "{") && !(!kotlin && (is(k - 1, "]", "=", ",", "(") || is(k - 1, "{") && soft.get(k - 1)))) { around.add(new int[]{cur, deep}); deep = 0; next = true; continue; }
                if (is(k, "{")) soft.set(k);
                deep++;
            } else if (close(k)) {
                deep = Math.max(0, deep - 1);
                next = deep == 0 && is(k, ")") && match(k) == cur + 1 && is(cur, "if", "while", "for", "catch", "synchronized", "try");
            } else if (deep == 0) next = is(k, ";") || is(k, "->") && (kotlin || is(cur, "case", "default")) || is(k, ":") && !kotlin && (is(cur, "case", "default") || cur == k - 1)
                || is(k, "@") && kotlin && cur == k - 1 && is(k + 1, "for", "while", "do");
        }
        return first[i];
    }

    /** then tells whether a statement is what an if that is none of an expression does. */
    private boolean then(int s) { return is(s - 1, ")") && match(s - 1) > 0 && is(match(s - 1) - 1, "if") && first[match(s - 1) - 1] == match(s - 1) - 1; }

    /** span gives the lines of the statement around a token. */
    int[] span(int i) { int s = first(i); return new int[]{toks.get(s).line, toks.get(ends[s]).endLine}; }

    /** forks tells whether what comes after a token may be left out: && || ? : ?: ?. and else. */
    boolean forks(int k) {
        if (name(k)) return kotlin && is(k, "else") && !is(k + 1, "->");
        if (kotlin) return is(k, "&&", "||", "?:", "?.");
        if (is(k, ":")) { int o = opener(k); return !is(first(k), "case", "default", "assert") && first(k) != k - 1 && !(o > 0 && is(o - 1, "for")); }
        return is(k, "&&", "||") || is(k, "?") && !is(k + 1, "extends", "super", ">", ",");
    }

    /** opener is the bracket around a token in its statement, or -1. */
    private int opener(int i) {
        for (int k = i - 1, s = first(i); k >= s; k--) {
            if (close(k)) { k = match(k); if (k < 0) return -1; } else if (open(k)) return k;
        }
        return -1;
    }

    /** guard is the token that decides whether the code at another one runs when its statement does, or -1. */
    int guard(int i) {
        for (int k = i - 1, s = first(i); k >= s; k--) {
            if (close(k)) {
                k = match(k);
                if (k < 0) return -1;
                if (kotlin && k - 1 > s && is(k - 1, "if") && name(k - 1)) return k - 1;
            } else if (is(k, ",") && !name(k)) {
                k = opener(k);
                if (k < 0) return -1;
            } else if (forks(k)) return k;
        }
        return -1;
    }

    /** operand is the first token of what a guard decides about. */
    int operand(int g) { return is(g, "if") ? match(g + 1) + 1 : g + 1; }

    /** reach is its last one. */
    int reach(int g) {
        int s = first(g), k = operand(g), depth = 0;
        String[] ends = is(g, "&&") ? new String[]{"||", "?", ":", "?:"} : is(g, "||") ? new String[]{"?", ":", "?:"} : is(g, "?:") ? new String[]{"&&", "||", "==", "!=", "<", ">", "<=", ">="} : new String[0];
        for (int from = k; k < toks.size() && first(k) == s; k = skip(k)) {
            if (close(k) || !name(k) && (is(k, ",", ";") || is(k, ends)) || kotlin && is(k, "else")) break;
            if (is(g, "?.") && !(name(k) && (k == from || !name(k - 1) && !close(k - 1)) || is(k, ".", "?.", "!!") || open(k))) break;
            if (is(g, "?", ":") && is(k, "?") && forks(k)) depth++;
            if (is(g, "?", ":") && is(k, ":") && depth-- == 0) break;
        }
        return Math.max(operand(g), k - 1);
    }

    /** branch is what comes after if ( ) or while ( ) on the line where the part that g decides on ends, or -1. It is on that part's line, but runs after it. */
    int branch(int g) {
        for (int k = reach(g) + 1; k < toks.size() && close(k) && match(k) > 0; k++) if (is(k, ")") && is(match(k) - 1, "if", "while", "for"))
            return k + 1 < toks.size() && toks.get(k + 1).line == toks.get(reach(g)).endLine && !(is(k + 1, "{", ";") && (k + 2 >= toks.size() || newline(k + 2))) ? k + 1 : -1;
        return -1;
    }

    /** end is where a segment for what g decides on ends: with such a branch at the end of the line. */
    int[] end(int g) { Tok c = toks.get(reach(g)); return branch(g) < 0 ? new int[]{c.endLine, c.endCol} : new int[]{c.endLine + 1, 1}; }

    /** head is the first token on a line that stands for code of its own, or -1. */
    int head(int line) {
        for (int k = line > 0 && line < firstOnLine.length ? firstOnLine[line] : -1; k >= 0 && k < toks.size() && toks.get(k).line == line; k++) if (!close(k) && !is(k, ",", ";", "{", "(", "->", "else") && !forks(k)) return k;
        return -1;
    }

    /** exprEnd is the last token of the Kotlin expression at i, which newlines end. */
    int exprEnd(int i) {
        int k = i;
        while (k < toks.size()) {
            if (k > i && close(k) || is(k, ";", ",")) break;
            if (k > i && newline(k) && !GOES_ON.contains(toks.get(k).s) && !WANTS.contains(toks.get(k - 1).s)
                && !(is(k - 1, ")") && match(k - 1) > 0 && is(match(k - 1) - 1, "if", "while", "for", "when"))) break;
            k = skip(k);
        }
        return Math.max(i, k - 1);
    }
}
