package codetrace.jvm;

import java.io.IOException;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.HashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

import org.objectweb.asm.Type;

import codetrace.jvm.Source.Decl;
import codetrace.jvm.Source.Kind;

/** Program writes what the woven classes are: a line of JSON for each thing. */
final class Program {
    private final Index index;
    private final Weaver weaver;
    private final StringBuilder b = new StringBuilder();
    private final Map<String, Integer> defs = new LinkedHashMap<>();
    private final Map<String, String> artifacts = new HashMap<>();

    Program(Index index, Weaver weaver) { this.index = index; this.weaver = weaver; }

    void write() {
        synchronized (weaver) {
            if (Rt.full) {
                b.append("{\"k\":\"full\"}\n");
                for (Weaver.Fn f : weaver.fns) { b.append("{\"k\":\"size\",\"id\":").append(Rt.size(f.id)); put("name", f.name); put("file", f.file); b.append("}\n"); }
            }
            for (Weaver.Fn f : weaver.fns) {
                b.append("{\"k\":\"fn\",\"id\":").append(f.id);
                put("key", f.cls + "." + f.method + f.desc); put("name", f.name); put("pkg", f.pkg); put("file", f.file); put("of", f.lit ? f.of : "");
                b.append(",\"line\":").append(f.line).append(",\"body\":").append(f.body).append(",\"end\":").append(f.end);
                b.append(",\"recv\":").append(f.recv).append(",\"lit\":").append(f.lit).append(",\"params\":[");
                for (int i = 0; i < f.params.size(); i++) { if (i > 0) b.append(','); Dump.quote(b, f.params.get(i)); }
                b.append("],\"results\":[").append(f.result ? "\"\"" : "").append("],\"segs\":[");
                for (int i = 0; i < f.segs.size(); i++) {
                    Weaver.Seg s = f.segs.get(i);
                    if (i > 0) b.append(',');
                    b.append("{\"id\":").append(s.id).append(",\"a\":[").append(s.a[0]).append(',').append(s.a[1]).append("],\"b\":[").append(s.b[0]).append(',').append(s.b[1]).append("],\"block\":").append(s.block).append('}');
                }
                b.append("],\"loops\":[");
                for (int i = 0; i < f.loops.size(); i++) { int[] l = f.loops.get(i); b.append(i > 0 ? "," : "").append('[').append(l[0]).append(',').append(l[1]).append(',').append(l[2]).append(',').append(l[3]).append(']'); }
                b.append("]}\n");
                for (int[] l : f.loops) f.unclear.remove(l[0]);
                for (int l : f.unclear) { b.append("{\"k\":\"unclear\""); put("file", f.file); b.append(",\"line\":").append(l).append("}\n"); }
            }
            for (Weaver.Fn f : weaver.fns) { int[] n = Rt.limited(f.id); if (n != null) b.append("{\"k\":\"limit\",\"id\":").append(f.id).append(",\"lines\":[").append(n[0]).append(',').append(n[1]).append("]}\n"); }
            if (Rt.shortened()) b.append("{\"k\":\"short\"}\n");
            b.append("{\"k\":\"silent\",\"lines\":").append(Rt.silent()).append("}\n");
            for (Weaver.Ref r : weaver.refs) {
                String key = r.owner + " " + r.name + " " + r.desc;
                Integer d = defs.get(key);
                if (d == null) { d = def(r); defs.put(key, d); }
                if (d < 0) continue;
                b.append("{\"k\":\"ref\",\"id\":").append(d);
                put("file", r.file);
                b.append(",\"at\":[").append(r.line).append(',').append(r.col).append(',').append(r.len).append("]}\n");
            }
            weaver.shared();
            for (Map.Entry<String, Set<Integer>> e : index.left.entrySet()) { b.append("{\"k\":\"left\""); put("file", e.getKey()); b.append(",\"lines\":").append(e.getValue()).append("}\n"); }
            for (String s : weaver.skipped) { b.append("{\"k\":\"skipped\""); put("name", s); b.append("}\n"); }
        }
        try { Files.write(Rt.out.resolve(Rt.name() + ".program"), b.toString().getBytes(StandardCharsets.UTF_8)); }
        catch (IOException e) { System.err.println("codetrace: " + e); }
    }

    private void put(String k, String v) { if (v == null || v.isEmpty()) return; b.append(",\"").append(k).append("\":"); Dump.quote(b, v); }

    private int count;

    /** def writes where a name is declared, or where its documentation is. */
    private int def(Weaver.Ref r) {
        String file = null, sig = null, url = null;
        int line = 0;
        if (index.ours(r.owner)) {
            int[] at = new int[1];
            file = place(r, r.owner, at, 0);
            line = at[0];
            if (file != null) sig = declaration(index.source(file), line);
        }
        if (sig == null) sig = signature(r);
        if (file == null) {
            try { url = url(r); } catch (RuntimeException | LinkageError e) { /* then without */ }
            if (url == null && index.ours(r.owner) && r.type) return -1;
        }
        b.append("{\"k\":\"def\",\"id\":").append(count);
        String simple = simple(r.owner);
        put("name", r.name == null || r.name.equals("<init>") ? simple : simple.endsWith("Kt") ? r.name : simple + "." + r.name);
        put("sig", sig); put("file", file);
        if (file != null) b.append(",\"line\":").append(line);
        put("url", url);
        b.append("}\n");
        return count++;
    }

    private static String simple(String c) { return c.substring(Math.max(c.lastIndexOf('/'), c.lastIndexOf('$')) + 1); }

    private String place(Weaver.Ref r, String owner, int[] at, int depth) {
        if (depth > 8) return null;
        if (r.name != null) {
            Weaver.Fn f = weaver.byMethod.get(owner + "." + r.name + r.desc);
            if (f != null) { at[0] = f.line; return f.file; }
        }
        String pkg = owner.contains("/") ? owner.substring(0, owner.lastIndexOf('/')) : "", simple = simple(owner);
        String top = owner.substring(owner.lastIndexOf('/') + 1);
        if (top.indexOf('$') > 0) top = top.substring(0, top.indexOf('$'));
        for (Map.Entry<String, String> e : index.all.entrySet()) {
            if (!e.getValue().equals(pkg)) continue;
            String base = e.getKey().substring(e.getKey().lastIndexOf('/') + 1), stem = base.substring(0, base.lastIndexOf('.'));
            Source s = index.source(e.getKey());
            boolean facade = top.equals(Character.toUpperCase(stem.charAt(0)) + stem.substring(1) + "Kt");
            for (Source.Type t : s.types) {
                if (!t.name.equals(simple) && !(facade && !owner.contains("$"))) continue;
                if (r.name == null || r.name.equals("<init>")) { if (t.name.equals(simple)) { at[0] = s.toks.get(t.from).line; return e.getKey(); } continue; }
                if (t.name.equals(simple)) { int l = member(s, r, t.from, t.end, t.name); if (l > 0) { at[0] = l; return e.getKey(); } }
            }
            if (facade && r.name != null) { int l = member(s, r, 0, s.toks.size() - 1, null); if (l > 0) { at[0] = l; return e.getKey(); } }
        }
        if (r.name != null && !r.name.equals("<init>")) for (String up : weaver.supers.getOrDefault(owner, new String[0])) if (index.ours(up)) { String f = place(r, up, at, depth + 1); if (f != null) return f; }
        return null;
    }

    private int member(Source s, Weaver.Ref r, int from, int end, String type) {
        String n = r.name.endsWith("$default") ? r.name.substring(0, r.name.length() - 8) : r.name;
        for (Decl d : s.decls) if (d.kind == Kind.FUN && d.name.equals(n) && Source.eq(d.type, type)) return d.line;
        String p = n.length() > 3 && (n.startsWith("get") || n.startsWith("set")) ? Character.toLowerCase(n.charAt(3)) + n.substring(4) : n;
        for (int i = from; i <= end; i++) if ((s.is(i, n) || s.is(i, p)) && s.name(i)) {
            if (s.kotlin ? s.is(i - 1, "val", "var", "fun") : s.name(i - 1) && s.is(i + 1, ";", "=", ",", ")", "(") && !s.is(i - 1, "return", "new", "throw")) return s.toks.get(i).line;
            if (!s.kotlin && (s.is(i - 1, ">", "]") || s.is(i - 1, ",", "{") && s.is(i + 1, ",", ";", "(", "}"))) return s.toks.get(i).line;
        }
        return 0;
    }

    private String declaration(Source s, int line) {
        String l = s.lines[line - 1].trim();
        if (l.endsWith("{")) l = l.substring(0, l.length() - 1).trim();
        return l.length() > 200 ? l.substring(0, 200) + "…" : l;
    }

    private static String type(Type t) { String n = t.getClassName(); return n.substring(Math.max(n.lastIndexOf('.'), n.lastIndexOf('$')) + 1); }

    private String signature(Weaver.Ref r) {
        String o = simple(r.owner);
        if (r.name == null) return r.owner.replace('/', '.').replace('$', '.');
        if (!r.desc.startsWith("(")) return type(Type.getType(r.desc)) + " " + o + "." + r.name;
        StringBuilder s = new StringBuilder(r.name.equals("<init>") ? "new " + o : type(Type.getReturnType(r.desc)) + " " + o + "." + r.name).append('(');
        Type[] a = Type.getArgumentTypes(r.desc);
        for (int i = 0; i < a.length; i++) s.append(i > 0 ? ", " : "").append(type(a[i]));
        return s.append(')').toString();
    }

    private static final Pattern GRADLE = Pattern.compile("/files-2\\.1/([^/]+)/([^/]+)/([^/]+)/[0-9a-f]+/[^/]+\\.jar!");
    private static final Pattern MAVEN = Pattern.compile("/repository/(.+)/([^/]+)/([^/]+)/[^/]+\\.jar!");

    private String url(Weaver.Ref r) {
        String c = r.owner, pkg = c.contains("/") ? c.substring(0, c.lastIndexOf('/')) : "";
        String page = c.substring(c.lastIndexOf('/') + 1).replace('$', '.') + ".html";
        if (c.startsWith("java/") || c.startsWith("javax/") || c.startsWith("jdk/")) {
            Class<?> k;
            try { k = Class.forName(c.replace('/', '.'), false, null); } catch (ClassNotFoundException e) { return null; }
            return "https://docs.oracle.com/en/java/javase/" + Runtime.version().feature() + "/docs/api/" + k.getModule().getName() + "/" + pkg + "/" + page;
        }
        if (c.startsWith("kotlin/") || c.startsWith("kotlinx/coroutines/")) {
            String site = c.startsWith("kotlin/") ? "core/kotlin-stdlib/" : "kotlinx.coroutines/kotlinx-coroutines-core/";
            String s = simple(c), n = r.name == null || r.name.equals("<init>") ? "" : kebab(r.name);
            if (c.contains("$") || c.startsWith("kotlin/jvm/internal/")) return null;
            return "https://kotlinlang.org/api/" + site + pkg.replace('/', '.') + "/" + (s.endsWith("Kt") ? n + ".html" : kebab(s) + "/" + (n.isEmpty() ? "" : n + ".html"));
        }
        String a = artifacts.computeIfAbsent(c, k -> {
            URL u = Boot.loader == null ? null : Boot.loader.getResource(k + ".class");
            if (u == null) return "";
            Matcher m = GRADLE.matcher(u.toString());
            if (m.find()) return m.group(1) + "/" + m.group(2) + "/" + m.group(3);
            m = MAVEN.matcher(u.toString());
            return m.find() ? m.group(1).replace('/', '.') + "/" + m.group(2) + "/" + m.group(3) : "";
        });
        return a.isEmpty() ? null : "https://javadoc.io/doc/" + a + "/" + pkg + "/" + page;
    }
    private static String kebab(String s) {
        StringBuilder x = new StringBuilder();
        for (char ch : s.toCharArray()) { if (Character.isUpperCase(ch)) x.append('-'); x.append(Character.toLowerCase(ch)); }
        return x.toString();
    }
}
