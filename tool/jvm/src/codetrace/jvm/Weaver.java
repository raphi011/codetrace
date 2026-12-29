package codetrace.jvm;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.BitSet;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.IdentityHashMap;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.TreeMap;
import java.util.TreeSet;

import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.Opcodes;
import org.objectweb.asm.Type;
import org.objectweb.asm.tree.AbstractInsnNode;
import org.objectweb.asm.tree.ClassNode;
import org.objectweb.asm.tree.FieldInsnNode;
import org.objectweb.asm.tree.FieldNode;
import org.objectweb.asm.tree.FrameNode;
import org.objectweb.asm.tree.IincInsnNode;
import org.objectweb.asm.tree.InsnList;
import org.objectweb.asm.tree.InsnNode;
import org.objectweb.asm.tree.JumpInsnNode;
import org.objectweb.asm.tree.LabelNode;
import org.objectweb.asm.tree.LdcInsnNode;
import org.objectweb.asm.tree.LineNumberNode;
import org.objectweb.asm.tree.LocalVariableNode;
import org.objectweb.asm.tree.LookupSwitchInsnNode;
import org.objectweb.asm.tree.MethodInsnNode;
import org.objectweb.asm.tree.MethodNode;
import org.objectweb.asm.tree.TableSwitchInsnNode;
import org.objectweb.asm.tree.TryCatchBlockNode;
import org.objectweb.asm.tree.TypeInsnNode;
import org.objectweb.asm.tree.VarInsnNode;

import codetrace.jvm.Source.Decl;
import codetrace.jvm.Source.Kind;
import codetrace.jvm.Source.Tok;

/** Weaver finds the functions, segments and loops of a class of the project, and adds the calls to Rt. */
final class Weaver implements Opcodes {
    static final String RT = "codetrace/jvm/Rt";
    static final String CONT = "kotlin/coroutines/Continuation";

    /** A function that is recorded. */
    static final class Fn {
        int id;
        String name, of, pkg, cls, method, desc, file;
        int line, body, end;
        List<String> params = new ArrayList<>();
        boolean recv, lit, result;
        int[] slots; Type[] types; // of params, by slot. -1 - n is captured field n
        List<FieldNode> captured = new ArrayList<>();
        int completion = -1; // slot of a suspend function's continuation
        boolean lambda; // invokeSuspend
        boolean resumes; // has a state machine
        boolean ctor;
        boolean inlined; // in a class of a library's inline function
        boolean secret; // its name is to be redacted, so all it handles is
        List<Seg> segs = new ArrayList<>();
        List<int[]> loops = new ArrayList<>(); // line, body, end, seg
        Set<Integer> unclear = new TreeSet<>(); // lines of loops whose rounds the code doesn't tell
    }
    static final class Seg { int id; int[] a, b; int block; }
    static final class Ref { String file, owner, name, desc; int line, col, len; boolean type; }

    private final Index index;
    private final Map<String, Integer> fnIds = new HashMap<>(), segIds = new HashMap<>();
    final List<Fn> fns = new ArrayList<>();
    final Map<String, Fn> byMethod = new HashMap<>();
    final List<Ref> refs = new ArrayList<>();
    final Map<String, String[]> supers = new HashMap<>();
    final List<String> skipped = Collections.synchronizedList(new ArrayList<>());
    final Map<Decl, String> owners = new IdentityHashMap<>();
    private int segCount;
    private final Map<String, Set<Integer>> users = new HashMap<>(); // functions with code on a line
    private final List<Object[]> ends = new ArrayList<>(); // of lambdas

    /** shared leaves out the } of a lambda that never ran when the function around it has code there too: JaCoCo gives one answer for both. */
    void shared() {
        for (Object[] x : ends) if (!Rt.ran((Integer) x[2]) && users.get(x[0] + ":" + x[1]).size() > 1) index.leaveOut((String) x[0], Collections.singleton((Integer) x[1]));
    }

    Weaver(Index index) { this.index = index; }

    synchronized byte[] weave(byte[] bytes) {
        Set<String> big = new HashSet<>();
        for (;;) {
            try { return weave(bytes, big); }
            catch (org.objectweb.asm.MethodTooLargeException e) {
                if (!big.add(e.getMethodName() + e.getDescriptor())) throw e;
                skipped.add(e.getClassName().replace('/', '.') + "." + e.getMethodName() + ": it is too large to add to");
            }
        }
    }

    /** leave takes the lines of a class that can't be recorded out of the comparison. */
    synchronized void leave(byte[] bytes) {
        ClassNode cn = new ClassNode();
        new ClassReader(bytes).accept(cn, ClassReader.SKIP_FRAMES);
        String file = cn.sourceFile == null ? null : index.find(cn.name, cn.sourceFile);
        if (file == null) return;
        Set<Integer> l = new TreeSet<>();
        for (MethodNode m : cn.methods) for (AbstractInsnNode i : m.instructions.toArray()) if (i instanceof LineNumberNode) l.add(((LineNumberNode) i).line);
        index.leaveOut(file, l);
    }

    private byte[] weave(byte[] bytes, Set<String> big) {
        ClassReader cr = new ClassReader(bytes);
        ClassNode cn = new ClassNode();
        cr.accept(cn, ClassReader.EXPAND_FRAMES);
        if (cn.sourceFile == null) return null;
        String file = index.find(cn.name, cn.sourceFile);
        int[][] smap = smap(cn.sourceDebug);
        boolean inlined = file == null; // a class of a library's inline function, made again with the project's lambda in it
        if (inlined) {
            String[] to = {null};
            smap = strata(cn, to);
            file = to[0];
        }
        if (file == null) return null;
        Rt.ours.add(cn.name.replace('/', '.'));
        List<String> up = new ArrayList<>(cn.interfaces);
        if (cn.superName != null) up.add(0, cn.superName);
        supers.put(cn.name, up.toArray(new String[0]));
        Source src = index.source(file);
        boolean changed = false;
        List<MethodNode> ms = new ArrayList<>(cn.methods);
        ms.sort((a, b) -> ordinal(a.name) - ordinal(b.name)); // lambdas in the order of the source, as far as names tell
        for (MethodNode mn : ms) {
            if ((mn.access & (ACC_ABSTRACT | ACC_NATIVE | ACC_BRIDGE)) != 0 || mn.instructions.size() == 0) continue;
            changed |= new Method(cn, mn, file, src, smap, inlined, big.contains(mn.name + mn.desc)).weave();
        }
        if (cn.superName != null && cn.superName.endsWith("/SuspendLambda")) {
            for (MethodNode mn : cn.methods) if (mn.name.equals("<init>")) { // remember where a coroutine was started
                for (AbstractInsnNode i : mn.instructions.toArray()) if (i.getOpcode() == RETURN) {
                    InsnList l = new InsnList();
                    l.add(new VarInsnNode(ALOAD, 0));
                    l.add(new MethodInsnNode(INVOKESTATIC, RT, "spawn", "(Ljava/lang/Object;)V", false));
                    mn.instructions.insertBefore(i, l);
                }
                changed = true;
            }
        }
        if (!changed) return null;
        ClassWriter cw = new ClassWriter(ClassWriter.COMPUTE_MAXS);
        cn.accept(cw);
        return cw.toByteArray();
    }

    private static int ordinal(String n) {
        int i = n.lastIndexOf('$'), v = 0;
        if (i < 0) return -1;
        for (int k = i + 1; k < n.length(); k++) { if (!Character.isDigit(n.charAt(k))) return -1; v = v * 10 + n.charAt(k) - '0'; if (v > 1 << 20) return -1; }
        return v;
    }

    /** smap reads where Kotlin's inlined code was inlined: ranges of lines, and the line of the call. */
    private static int[][] smap(String s) {
        List<int[]> r = new ArrayList<>();
        int i = s == null ? -1 : s.indexOf("*S KotlinDebug");
        if (i >= 0) {
            boolean in = false;
            for (String l : s.substring(i).split("\n")) {
                if (l.startsWith("*L")) { in = true; continue; }
                if (l.startsWith("*") ) { if (in) break; continue; }
                if (!in) continue;
                try { // 10#1:26 or 10#1,2:27,3
                    int c = l.indexOf(':');
                    String[] a = l.substring(0, c).split(","), b = l.substring(c + 1).trim().split(",");
                    int from = Integer.parseInt(a[0].split("#")[0].trim()), n = a.length > 1 ? Integer.parseInt(a[1]) : 1;
                    int out = Integer.parseInt(b[0]), step = b.length > 1 ? Integer.parseInt(b[1]) : 1;
                    for (int k = 0; k < n; k++) r.add(new int[]{out + k * step, out + k * step + Math.max(step, 1), from + k});
                } catch (RuntimeException e) { /* a line of another form */ }
            }
        }
        return r.toArray(new int[0][]);
    }

    /** strata finds the project's file among those a class was put together from, and where its lines went. Other lines are nobody's. */
    private int[][] strata(ClassNode cn, String[] file) {
        List<int[]> r = new ArrayList<>();
        int i = cn.sourceDebug == null ? -1 : cn.sourceDebug.indexOf("*S Kotlin\n");
        if (i < 0) return new int[0][];
        String[] l = cn.sourceDebug.substring(i).split("\n");
        String top = cn.name.indexOf('$') > 0 ? cn.name.substring(0, cn.name.indexOf('$')) : cn.name, id = null, cur = "1";
        int k = 1;
        for (; k < l.length && !l[k].startsWith("*L"); k++) {
            String[] p = l[k].split(" "); // + 2 File.kt, and its class on the next line
            if (!p[0].equals("+") || p.length < 3 || k + 1 >= l.length) continue;
            String cls = l[++k], f = index.find(cls, l[k - 1].substring(3 + p[1].length()));
            if (f != null && (id == null || cls.equals(top))) { id = p[1]; file[0] = f; }
        }
        for (k++; k < l.length && !l[k].startsWith("*"); k++) {
            try { // 10#1,2:27,3
                int c = l[k].indexOf(':');
                String[] a = l[k].substring(0, c).split(","), b = l[k].substring(c + 1).trim().split(","), f = a[0].split("#");
                if (f.length > 1) cur = f[1];
                if (!cur.equals(id)) continue;
                int from = Integer.parseInt(f[0].trim()), n = a.length > 1 ? Integer.parseInt(a[1]) : 1, out = Integer.parseInt(b[0]), step = b.length > 1 ? Integer.parseInt(b[1]) : 1;
                for (int x = 0; x < n; x++) r.add(new int[]{out + x * step, out + x * step + Math.max(step, 1), from + x});
            } catch (RuntimeException e) { /* a line of another form */ }
        }
        r.add(new int[]{0, Integer.MAX_VALUE, 0});
        return r.toArray(new int[0][]);
    }

    // ---- names

    /** qualified is a declaration's name with the classes and functions around it. */
    private String qualified(Source s, Decl d) {
        StringBuilder b = new StringBuilder();
        TreeMap<Integer, String> around = new TreeMap<>();
        for (Source.Type t : s.types) if (t.open < d.from && d.from < t.end && !t.name.isEmpty() && !t.name.equals("Companion")) around.put(t.open, t.name);
        for (Decl o : s.decls) if (o != d && (o.kind == Kind.FUN || o.kind == Kind.GET || o.kind == Kind.SET || o.kind == Kind.CTOR || o.kind == Kind.INIT) && o.open <= d.from && d.end <= o.end && o.from < d.from) around.put(o.open, own(s, o));
        for (Map.Entry<Integer, String> x : s.bodies.entrySet()) if (x.getKey() < d.from && d.from < s.match(x.getKey()) && !x.getValue().isEmpty()) around.put(x.getKey(), x.getValue());
        for (String x : around.values()) b.append(x).append('.');
        if (d.kind == Kind.HEADER) b.append(d.name).append('.');
        return b + own(s, d);
    }

    private String own(Source s, Decl d) {
        String n = d.kind == Kind.CTOR || d.kind == Kind.HEADER ? "new" : d.kind == Kind.GET ? d.name + ".get" : d.kind == Kind.SET ? d.name + ".set" : d.name;
        boolean more = d.same > 1;
        if (d.kind == Kind.CTOR || d.kind == Kind.HEADER) for (Decl o : s.decls) more |= o != d && Source.eq(o.kind == Kind.HEADER ? o.name : o.type, d.kind == Kind.HEADER ? d.name : d.type)
            && (o.kind == Kind.CTOR || o.kind == Kind.HEADER && s.kotlin);
        if (d.kind == Kind.INIT || !more) return n;
        return n + "[" + String.join(",", d.types) + "]"; // overloads
    }

    private static boolean inside(Decl d, Decl o) { return o.from <= d.from && d.end <= o.end && o != d; }

    // ---- one method

    private final class Method {
        final ClassNode cn; final MethodNode mn; final String file; final Source src; final int[][] smap; final boolean inlined, big;
        AbstractInsnNode[] in;
        int[] eff; // the line of each instruction in this file, or 0
        BitSet borrowed = new BitSet(); // instructions of an inline function
        final TreeSet<Integer> own = new TreeSet<>();
        final Map<AbstractInsnNode, Integer> at = new IdentityHashMap<>();
        Decl d;
        Fn fn;

        Method(ClassNode cn, MethodNode mn, String file, Source src, int[][] smap, boolean inlined, boolean big) { this.cn = cn; this.mn = mn; this.file = file; this.src = src; this.smap = smap; this.inlined = inlined; this.big = big; }

        boolean weave() {
            in = mn.instructions.toArray();
            eff = new int[in.length];
            int cur = 0;
            boolean inline = false;
            for (int i = 0; i < in.length; i++) {
                at.put(in[i], i);
                if (in[i] instanceof LineNumberNode) { cur = effective(((LineNumberNode) in[i]).line); inline = cur != ((LineNumberNode) in[i]).line; }
                eff[i] = cur;
                if (inline) borrowed.set(i);
            }
            lineless();
            for (int i = 0; i < in.length; i++) if (eff[i] > 0 && in[i].getOpcode() >= 0) own.add(eff[i]);
            if (big) { index.leaveOut(file, own); return false; }
            closers();
            if (own.isEmpty()) return false;
            if ((mn.access & ACC_SYNTHETIC) != 0 && (mn.name.endsWith("$default") || mn.name.startsWith("access$"))) {
                for (int l : own) if (src.decls.stream().noneMatch(x -> x.kind != Kind.HEADER && x.line <= l && l <= x.last)) index.leaveOut(file, Collections.singleton(l)); // a default of a function without a body
                return false;
            }
            if (cn.name.endsWith("$DefaultImpls")) for (AbstractInsnNode i : in) if (i instanceof MethodInsnNode && ((MethodInsnNode) i).name.endsWith("$jd")) return false;
            if (mn.name.contains("$lambda$") && mn.localVariables != null && mn.localVariables.stream().anyMatch(v -> v.name.equals("$tmp0"))) return false; // hands a lambda on as an interface of Java's
            d = find();
            if (d == null) { index.leaveOut(file, own); return false; }
            describe();
            plan();
            Rt.register(fn, smap);
            rewrite();
            return true;
        }

        /** lineless gives code that is only jumped to, and has no line, the line it is jumped to from. The one before it in the file is another branch's. */
        void lineless() {
            Map<Integer, Integer> from = new HashMap<>();
            int prev = -1;
            boolean line = false;
            for (int i = 0; i < in.length; i++) {
                line |= in[i] instanceof LineNumberNode;
                int op = in[i].getOpcode();
                if (op < 0) continue;
                int was = prev < 0 ? 0 : in[prev].getOpcode();
                boolean ends = was == GOTO || was >= IRETURN && was <= RETURN || was == ATHROW || was == TABLESWITCH || was == LOOKUPSWITCH;
                if (ends && !line && from.containsKey(i) && eff[i] != from.get(i)) {
                    if (eff[i] > 0) index.leaveOut(file, Collections.singleton(eff[i])); // JaCoCo mixes the two
                    int to = from.get(i);
                    for (int k = i; k < in.length && !(in[k] instanceof LineNumberNode); k++) eff[k] = to;
                }
                List<LabelNode> next = targets(in[i]);
                if (next != null) for (LabelNode l : next) from.putIfAbsent(real(l), eff[i]);
                prev = i; line = false;
            }
        }

        /** closers takes the hidden close() of try (...) off the line that the compiler put it on, such as that of a catch. */
        void closers() {
            boolean any = false;
            for (AbstractInsnNode i : in) any |= i instanceof MethodInsnNode && ((MethodInsnNode) i).name.equals("addSuppressed");
            if (!any) return;
            for (int a = 0, b; a < in.length; a = b) {
                boolean only = true, closes = false;
                for (b = a; b < in.length && (b == a || !(in[b] instanceof LineNumberNode)); b++) {
                    int op = in[b].getOpcode();
                    boolean close = in[b] instanceof MethodInsnNode && ((MethodInsnNode) in[b]).name.equals("close") && ((MethodInsnNode) in[b]).desc.equals("()V");
                    closes |= close;
                    only &= op < 0 || op == ALOAD || op == IFNULL || op == GOTO || close;
                }
                if (!only || !closes) continue;
                if (eff[a] > 0) index.leaveOut(file, Collections.singleton(eff[a])); // JaCoCo has these on the line, or not, by which way out it is
                for (int i = a; i < b; i++) eff[i] = 0;
            }
            own.clear();
            for (int i = 0; i < in.length; i++) if (eff[i] > 0 && in[i].getOpcode() >= 0) own.add(eff[i]);
        }

        int effective(int line) {
            for (int[] r : smap) if (line >= r[0] && line < r[1]) return r[2] < src.lines.length + 1 ? r[2] : 0;
            return line <= src.lines.length ? line : 0;
        }

        boolean lambdaLike() {
            String s = cn.superName == null ? "" : cn.superName;
            return mn.name.contains("lambda$") || mn.name.contains("$lambda") || s.startsWith("kotlin/coroutines/jvm/internal/") && mn.name.equals("invokeSuspend") || s.equals("kotlin/jvm/internal/Lambda") && mn.name.equals("invoke");
        }

        int covered(int from, int to) { return own.subSet(from, true, to, true).size(); }

        /** find is the declaration a method was compiled from. Without one the compiler made it up. */
        Decl find() {
            String key = cn.name + "." + mn.name + mn.desc, nm = mn.name;
            if (nm.equals("<clinit>")) return best(Arrays.asList(Kind.INIT), Collections.singleton("static"), key);
            if (nm.equals("<init>")) {
                if (cn.superName != null && cn.superName.startsWith("kotlin/") ) return null; // a lambda's object
                String t = cn.name.substring(Math.max(cn.name.lastIndexOf('/'), cn.name.lastIndexOf('$')) + 1);
                Decl best = null;
                int most = 0;
                for (Decl x : src.decls) if (x.kind == Kind.CTOR && Source.eq(x.type, t.replaceFirst("^\\d+", ""))) {
                    int c = covered(x.line, x.last);
                    if (c > 0 && taken(x, key) == null) c = c * 4 + fit(x);
                    if (c > most && taken(x, key) == null) { most = c; best = x; }
                }
                return best != null ? best : initializer(t, key);
            }
            if (!lambdaLike() && !inlined) {
                Set<String> names = new LinkedHashSet<>();
                names.add(nm);
                if (src.kotlin) {
                    for (char c : new char[]{'$', '-'}) if (nm.indexOf(c) > 0) names.add(nm.substring(0, nm.indexOf(c)));
                    if (nm.lastIndexOf('$') > 0) names.add(nm.substring(nm.lastIndexOf('$') + 1));
                }
                Decl f = best(Arrays.asList(Kind.FUN), names, key);
                if (f != null) return f;
                Set<String> props = new LinkedHashSet<>();
                for (String n : names) {
                    if (n.length() > 3 && (n.startsWith("get") || n.startsWith("set"))) { props.add(Character.toLowerCase(n.charAt(3)) + n.substring(4)); props.add(n.substring(3)); }
                    if (n.startsWith("is")) props.add(n);
                }
                f = src.kotlin && !props.isEmpty() ? best(Arrays.asList(nm.startsWith("set") ? Kind.SET : Kind.GET), props, key) : null;
                if (f != null) return f;
                boolean anonymous = src.kotlin && Character.isDigit(cn.name.charAt(cn.name.length() - 1)) && cn.name.contains("$");
                if (!anonymous) return null;
            }
            return best(Arrays.asList(Kind.LAMBDA), null, key);
        }

        String taken(Decl x, String key) { String o = owners.get(x); return o == null || o.equals(key) ? null : o; }

        int fit(Decl x) {
            int n = Type.getArgumentTypes(mn.desc).length, s = x.params.size() == n ? 2 : 0;
            Set<String> names = new HashSet<>();
            if (mn.localVariables != null) for (LocalVariableNode v : mn.localVariables) names.add(v.name);
            boolean all = !x.params.isEmpty();
            for (String p : x.params) all &= names.contains(p) || p.equals("_");
            if (x.kind == Kind.LAMBDA) return all ? 2 : x.params.isEmpty() ? 1 : 0; // what it captured counts as well
            return s + (all ? 1 : 0);
        }

        /** statement is the line on which the statement around a lambda starts. */
        int statement(Decl x) {
            int k = x.from;
            while (k > 0 && !src.is(k - 1, ";", "{", "}")) {
                if (src.newline(k) && !src.is(k, ".", "?.", "?:", ")") && !src.is(k - 1, "=", "(", ",", ".", "return")) break;
                k = src.close(k - 1) && src.match(k - 1) >= 0 ? src.match(k - 1) : k - 1;
            }
            return src.toks.get(k).line;
        }

        Decl best(List<Kind> kinds, Set<String> names, String key) {
            Decl best = null;
            long most = 0;
            for (Decl x : src.decls) {
                if (!kinds.contains(x.kind) || names != null && !names.contains(x.name) || taken(x, key) != null) continue;
                int c = covered(x.line, x.last);
                if (c == 0) continue;
                long score = c * 1000L + fit(x) * 100 - Math.min(99, x.last - x.line);
                // On one line javac numbers lambdas by where they end.
                if (score > most || score == most && best != null && x.kind == Kind.LAMBDA && !src.kotlin && x.end < best.end) { most = score; best = x; }
            }
            return best;
        }

        /** initializer is the class itself, when its fields and init blocks do something worth seeing. */
        Decl initializer(String type, String key) {
            for (Source.Type t : src.types) {
                if (!t.name.equals(type) || t.open >= t.end) continue;
                int from = src.toks.get(t.from).line, open = src.toks.get(t.open).line, to = src.toks.get(t.end).endLine;
                int first = own.first();
                if (first < from || own.last() > to) continue;
                boolean calls = false;
                for (int i = 0; i < in.length; i++) if (eff[i] > open && in[i] instanceof MethodInsnNode) {
                    MethodInsnNode m = (MethodInsnNode) in[i];
                    calls |= index.ours(m.owner) && !m.owner.equals(cn.name) && !(m.name.equals("<init>") && m.owner.startsWith(cn.name + "$"));
                }
                Decl h = null;
                for (Decl x : src.decls) {
                    if (x.kind == Kind.HEADER && x.open == t.open) h = x;
                    if (x.kind == Kind.INIT && "init".equals(x.name) && t.name.equals(x.type) && covered(x.line, x.last) > 0) calls = true;
                }
                if (!calls) return null;
                if (h == null) {
                    h = new Decl();
                    h.kind = Kind.HEADER; h.name = t.name; h.type = t.name; h.from = t.from; h.open = t.open; h.end = t.end;
                    h.line = from; h.body = open; h.last = to; h.braces = true;
                    src.decls.add(h);
                }
                if (taken(h, key) != null) return null;
                return h;
            }
            return null;
        }

        void describe() {
            owners.put(d, cn.name + "." + mn.name + mn.desc);
            String key = cn.name + "." + mn.name + mn.desc;
            fn = new Fn();
            fn.inlined = inlined;
            boolean known = fnIds.containsKey(key);
            fn.id = known ? fnIds.get(key) : fns.size();
            fn.cls = cn.name; fn.method = mn.name; fn.desc = mn.desc; fn.file = file;
            int sl = cn.name.lastIndexOf('/');
            fn.pkg = sl < 0 ? "" : cn.name.substring(0, sl).replace('/', '.');
            fn.line = d.line; fn.body = d.body; fn.end = d.last;
            if (d.kind == Kind.HEADER) fn.end = Math.max(fn.body, Math.min(d.last, own.last()));
            fn.lit = d.kind == Kind.LAMBDA;
            fn.ctor = mn.name.equals("<init>");
            if (fn.lit) {
                Decl f = null;
                int n = 0;
                for (Decl x : src.decls) if (x.kind != Kind.LAMBDA && x.kind != Kind.LOOP && x.kind != Kind.HEADER && inside(d, x) && (f == null || inside(x, f))) f = x;
                for (Decl x : src.decls) if (x.kind == Kind.LAMBDA && (f == null || inside(x, f)) && x.from <= d.from) n++;
                String t = src.typeAt(d.from);
                if (f == null) { // of a field: count those of its class only
                    n = 0;
                    for (Decl x : src.decls) if (x.kind == Kind.LAMBDA && x.from <= d.from && Source.eq(src.typeAt(x.from), t)
                        && src.decls.stream().noneMatch(y -> y.kind != Kind.LAMBDA && y.kind != Kind.LOOP && y.kind != Kind.HEADER && inside(x, y))) n++;
                }
                fn.of = f != null ? qualified(src, f) : t != null ? t : "";
                fn.name = (fn.of.isEmpty() ? "" : fn.of + ".") + "lambda" + n;
                if (fn.of.isEmpty()) fn.of = fn.name;
                fn.secret = f != null && secret(f);
            } else fn.name = qualified(src, d);
            fn.secret |= secret(d);
            params();
            Type ret = Type.getReturnType(mn.desc);
            fn.result = fn.ctor || ret.getSort() != Type.VOID && !ret.getInternalName().equals("kotlin/Unit");
            if (inlined && fn.lit) parts();
            if (!known) { fnIds.put(key, fn.id); fns.add(fn); }
            else fns.set(fn.id, fn);
            byMethod.put(key, fn);
            }

        /** secret tells whether a function is named like what is to be redacted, or is the accessor of such a property. */
        boolean secret(Decl x) {
            if (x.name == null || x.kind == Kind.HEADER || x.kind == Kind.CTOR || x.kind == Kind.INIT) return false;
            String n = x.name.replaceFirst("^(?:get|set|is)(?=\\p{Lu})", "");
            return Rt.hide(x.name) || Rt.hide(n) || Rt.hide(Character.toLowerCase(n.charAt(0)) + n.substring(1));
        }

        /** given are the parameters of a suspend lambda. It gets them in fields that it reads first. */
        void given(List<Integer> slots, List<Type> types) {
            for (String p : d.params.isEmpty() ? Collections.singletonList("it") : d.params) for (int i = 0; i < in.length; i++) {
                LocalVariableNode v = declared(i);
                if (v == null || !v.name.equals(p)) continue;
                int k = previous(i);
                while (in[k].getOpcode() == CHECKCAST || in[k].getOpcode() == INVOKEVIRTUAL && ((MethodInsnNode) in[k]).name.endsWith("Value")) k = previous(k);
                if (in[k].getOpcode() == GETFIELD && ((FieldInsnNode) in[k]).owner.equals(cn.name) && ((FieldInsnNode) in[k]).name.matches("[A-Z]\\$\\d+")) for (FieldNode f : cn.fields) if (f.name.equals(((FieldInsnNode) in[k]).name)) {
                    fn.captured.add(f); fn.params.add(p); slots.add(-fn.captured.size()); types.add(Type.getType(f.desc));
                    mute.add(i);
                }
                break;
            }
        }

        /** Where the lambda is in the code of a library's inline function that the compiler made again around it: from, to, and the type of what it comes to, or null. */
        final TreeMap<Integer, Object[]> parts = new TreeMap<>();

        /** parts finds them by the variables that mark them. Without any, the call is the library's own. */
        void parts() {
            String c = cn.name.substring(cn.name.lastIndexOf('/') + 1), top = c.indexOf('$') > 0 ? c.substring(0, c.indexOf('$')) : c;
            List<LocalVariableNode> l = new ArrayList<>();
            if (mn.localVariables != null && !fn.lambda) for (LocalVariableNode v : mn.localVariables) {
                String[] n = v.name.split("-", 3); // $i$a$-map-TrapsKt$mapped$2
                if (n.length == 3 && n[0].equals("$i$a$") && (n[2] + "$").startsWith(top + "$")) l.add(v);
            }
            l.removeIf(v -> l.stream().anyMatch(o -> o != v && at.get(o.start) <= at.get(v.start) && at.get(v.end) <= at.get(o.end) && (at.get(o.start) < at.get(v.start) || at.get(v.end) < at.get(o.end))));
            for (LocalVariableNode v : l) if (real(v.start) < real(v.end)) parts.put(real(v.start), new Object[]{real(v.end), type(v)});
            if (parts.isEmpty()) {
                int i = c.indexOf("$$inlined$");
                String lib = i < 0 ? "library" : c.substring(i + 10).replaceAll("\\$.*", "");
                fn.name = (fn.of.isEmpty() ? "" : fn.of + ".") + lib + "." + mn.name;
                return;
            }
            fn.params.clear(); fn.captured.clear();
            List<Integer> slots = new ArrayList<>();
            List<Type> types = new ArrayList<>();
            int i = parts.firstKey();
            for (String p : d.params.isEmpty() ? Collections.singletonList("it") : d.params) for (LocalVariableNode v : mn.localVariables) if (v.name.equals(p) && at.get(v.start) <= i && i < at.get(v.end)) {
                fn.params.add(p); slots.add(v.index); types.add(Type.getType(v.desc));
                break;
            }
            fn.slots = slots.stream().mapToInt(x -> x).toArray();
            fn.types = types.toArray(new Type[0]);
            fn.result = parts.values().stream().anyMatch(x -> x[1] != null);
            fn.inlined = false; // the library's part isn't in the call
        }

        final Type OBJECT = Type.getObjectType("java/lang/Object");

        /** type is that of the value on the stack where a part ends. Without one, or if it can't be told, it is null. */
        Type type(LocalVariableNode v) {
            int z = real(v.end), p = previous(z), op = in[p].getOpcode();
            for (AbstractInsnNode x = z < in.length ? in[z].getPrevious() : null; x != null && x.getOpcode() < 0; x = x.getPrevious()) if (x instanceof FrameNode) {
                List<Object> st = ((FrameNode) x).stack;
                if (st == null || st.isEmpty()) return null;
                Object o = st.get(st.size() - 1);
                if (op == ICONST_0 && INTEGER.equals(o) && in[previous(p)].getOpcode() == GOTO && in[previous(previous(p))].getOpcode() == ICONST_1) return Type.BOOLEAN_TYPE;
                return INTEGER.equals(o) ? Type.INT_TYPE : LONG.equals(o) ? Type.LONG_TYPE : FLOAT.equals(o) ? Type.FLOAT_TYPE : DOUBLE.equals(o) ? Type.DOUBLE_TYPE : o instanceof String || NULL.equals(o) ? OBJECT : null;
            }
            if (in[p] instanceof MethodInsnNode) { Type t = Type.getReturnType(((MethodInsnNode) in[p]).desc); return t.getSort() == Type.VOID ? null : t; }
            if (op == GETFIELD || op == GETSTATIC) return Type.getType(((FieldInsnNode) in[p]).desc);
            if (op == ALOAD || op == CHECKCAST || op == AALOAD || op == ACONST_NULL) return OBJECT;
            if (op == INSTANCEOF) return Type.BOOLEAN_TYPE;
            if (op == LDC) { Object c = ((LdcInsnNode) in[p]).cst; return c instanceof Integer ? Type.INT_TYPE : c instanceof Long ? Type.LONG_TYPE : c instanceof Float ? Type.FLOAT_TYPE : c instanceof Double ? Type.DOUBLE_TYPE : OBJECT; }
            if (op >= ICONST_M1 && op <= ICONST_5 || op == BIPUSH || op == SIPUSH || op == ILOAD || op == ARRAYLENGTH) return Type.INT_TYPE;
            if (op == LLOAD) return Type.LONG_TYPE;
            if (op == FLOAD) return Type.FLOAT_TYPE;
            if (op == DLOAD) return Type.DOUBLE_TYPE;
            if (op >= IADD && op <= LXOR) return op >= ISHL && op <= LUSHR || op >= IAND ? (op % 2 == 0 ? Type.INT_TYPE : Type.LONG_TYPE) : new Type[]{Type.INT_TYPE, Type.LONG_TYPE, Type.FLOAT_TYPE, Type.DOUBLE_TYPE}[(op - IADD) % 4];
            return null;
        }

        void params() {
            boolean st = (mn.access & ACC_STATIC) != 0;
            Type[] a = Type.getArgumentTypes(mn.desc);
            List<Integer> slots = new ArrayList<>();
            List<Type> types = new ArrayList<>();
            fn.lambda = mn.name.equals("invokeSuspend") && cn.superName.startsWith("kotlin/coroutines/jvm/internal/");
            int count = a.length - (a.length > 0 && a[a.length - 1].getInternalName().equals(CONT) ? 1 : 0);
            if (fn.lambda) given(slots, types);
            boolean object = fn.lit && src.kotlin && !st; // the object of a lambda carries what it captured
            if (object) {
                if (!cn.superName.equals("java/lang/Object")) for (FieldNode f : cn.fields) if (f.name.startsWith("$") && (f.access & ACC_STATIC) == 0) {
                    fn.captured.add(f);
                    fn.params.add(f.name.startsWith("$this") ? "this" : f.name.substring(1));
                    slots.add(-fn.captured.size());
                    types.add(Type.getType(f.desc));
                }
            } else if (!st && !fn.lit && !fn.ctor) {
                fn.params.add("this"); slots.add(0); types.add(Type.getObjectType(cn.name)); fn.recv = true;
            }
            int slot = st ? 0 : 1;
            int extra = fn.ctor ? Math.max(0, a.length - d.params.size()) : 0; // an enum's name and ordinal, the outer object
            for (int i = 0; i < a.length && !fn.lambda; slot += a[i++].getSize()) {
                if (i == a.length - 1 && src.kotlin && a[i].getInternalName().equals(CONT)) { fn.completion = slot; continue; }
                if (i < extra) continue;
                String n = null;
                if (mn.localVariables != null) {
                    int first = Integer.MAX_VALUE;
                    for (LocalVariableNode v : mn.localVariables) if (v.index == slot && at.get(v.start) < first) { first = at.get(v.start); n = v.name; }
                }
                if (inlined && count == d.params.size()) n = d.params.get(i);
                else if (inlined && count == 1) n = "it";
                if (st && i == 0 && src.kotlin && mn.name.indexOf('-') > 0 && "arg0".equals(n) && cn.methods.stream().anyMatch(m -> m.name.equals("unbox-impl"))) n = "$this"; // a value class
                if ("_".equals(n)) continue;
                if (n == null && a.length - extra == d.params.size()) n = d.params.get(i - extra);
                if (n == null) n = mn.parameters != null && mn.parameters.size() == a.length ? mn.parameters.get(i).name : "arg" + i;
                if (n.startsWith("$this") || n.startsWith("this$")) { n = "this"; if (fn.params.isEmpty() && !fn.lit) fn.recv = true; else if (fn.params.contains("this")) n = "receiver"; }
                else if (n.startsWith("$") && n.length() > 1) n = n.substring(1);
                if (n.startsWith("<")) n = "it";
                fn.params.add(n); slots.add(slot); types.add(a[i]);
            }
            fn.slots = slots.stream().mapToInt(x -> x).toArray();
            fn.types = types.toArray(new Type[0]);
        }

        // ---- segments and loops

        final class Block { int start, end, real; final List<Integer> next = new ArrayList<>(); final Set<Integer> handlers = new LinkedHashSet<>(); boolean handler; }
        final List<Block> blocks = new ArrayList<>();
        int[] blockOf;
        boolean[] guarded;

        final class Loop { Decl d; int header; BitSet blocks = new BitSet(); int lo, hi; int seg = -1; Group in; }
        /** Loops that begin with the same instruction, from the outside in, as in while (true) { while (x) {. The jumps back to it tell which of them has another round. */
        final class Group { final List<Loop> loops = new ArrayList<>(); final Map<Integer, Integer> jumps = new HashMap<>(); }

        final Map<Integer, List<Object[]>> before = new HashMap<>(); // instruction to what is added before it
        final Set<Integer> mute = new HashSet<>(); // stores that aren't shown
        BitSet reached = new BitSet();

        int real(AbstractInsnNode n) { // the first instruction at or after a label
            while (n != null && n.getOpcode() < 0) n = n.getNext();
            return n == null ? in.length : at.get(n);
        }

        void cut() {
            boolean[] lead = new boolean[in.length + 1], hard = new boolean[in.length + 1];
            guarded = new boolean[in.length + 1];
            lead[real(in[0])] = hard[real(in[0])] = true;
            for (Map.Entry<Integer, Object[]> e : parts.entrySet()) lead[e.getKey()] = lead[(Integer) e.getValue()[0]] = true;
            for (int i = 0; i < in.length; i++) {
                List<LabelNode> to = targets(in[i]);
                int op = in[i].getOpcode();
                if (to != null || op >= IRETURN && op <= RETURN || op == ATHROW) { int n = real(in[i].getNext()); lead[n] = hard[n] = true; }
                if (to != null) for (LabelNode l : to) lead[real(l)] = hard[real(l)] = true;
            }
            for (TryCatchBlockNode t : mn.tryCatchBlocks) {
                lead[real(t.start)] = lead[real(t.end)] = true;
                lead[real(t.handler)] = hard[real(t.handler)] = true;
                for (int i = real(t.start); i < real(t.end); i++) guarded[i] = true;
            }
            int prev = 0;
            for (int i = 0; i < in.length; i++) {
                if (in[i].getOpcode() < 0) continue;
                if (guarded[i] && eff[i] != prev) lead[i] = true; // it may stop after any line
                prev = eff[i];
            }
            blockOf = new int[in.length];
            Block b = null;
            int real = 0;
            for (int i = 0; i < in.length; i++) {
                if (lead[i] && in[i].getOpcode() >= 0) {
                    if (hard[i]) real++;
                    b = new Block();
                    b.start = i; b.real = real;
                    blocks.add(b);
                }
                blockOf[i] = b == null ? 0 : blocks.size() - 1;
                if (b != null && in[i].getOpcode() >= 0) b.end = i;
            }
            boolean resume = false;
            for (int k = 0; k < blocks.size(); k++) {
                b = blocks.get(k);
                AbstractInsnNode last = in[b.end];
                List<LabelNode> to = targets(last);
                int op = last.getOpcode();
                if (!resume && to != null && last instanceof TableSwitchInsnNode && isState(last)) {
                    resume = true; // later states are entered when the call resumes. That isn't a way through the code
                    fn.resumes = true;
                    b.next.add(blockOf[real(((TableSwitchInsnNode) last).labels.get(0))]);
                    continue;
                }
                if (to != null) for (LabelNode l : to) if (real(l) < in.length) b.next.add(blockOf[real(l)]);
                boolean ends = op == GOTO || op >= IRETURN && op <= RETURN || op == ATHROW || op == TABLESWITCH || op == LOOKUPSWITCH;
                if (!ends && k + 1 < blocks.size()) b.next.add(k + 1);
            }
            for (TryCatchBlockNode t : mn.tryCatchBlocks) {
                int h = blockOf[real(t.handler)];
                blocks.get(h).handler = true;
                for (int i = real(t.start); i < real(t.end); i++) if (in[i].getOpcode() >= 0 && blockOf[i] != h) blocks.get(blockOf[i]).handlers.add(h);
            }
        }

        boolean isState(AbstractInsnNode sw) {
            if (fn.completion < 0 && !fn.lambda) return false;
            AbstractInsnNode p = sw.getPrevious();
            while (p != null && p.getOpcode() < 0) p = p.getPrevious();
            return p instanceof FieldInsnNode && ((FieldInsnNode) p).name.equals("label");
        }

        List<LabelNode> targets(AbstractInsnNode i) {
            if (i instanceof JumpInsnNode) return Collections.singletonList(((JumpInsnNode) i).label);
            if (i instanceof TableSwitchInsnNode) { List<LabelNode> l = new ArrayList<>(((TableSwitchInsnNode) i).labels); l.add(((TableSwitchInsnNode) i).dflt); return l; }
            if (i instanceof LookupSwitchInsnNode) { List<LabelNode> l = new ArrayList<>(((LookupSwitchInsnNode) i).labels); l.add(((LookupSwitchInsnNode) i).dflt); return l; }
            return null;
        }

        List<Integer> succ(int b) { List<Integer> l = new ArrayList<>(blocks.get(b).next); l.addAll(blocks.get(b).handlers); return l; }

        /** natural finds the loops of the code, by the block they go back to. */
        List<Loop> natural() {
            int n = blocks.size();
            int[] color = new int[n], pos = new int[n];
            List<List<Integer>> next = new ArrayList<>(), prev = new ArrayList<>();
            for (int i = 0; i < n; i++) { next.add(succ(i)); prev.add(new ArrayList<>()); }
            for (int i = 0; i < n; i++) for (int s : next.get(i)) prev.get(s).add(i);
            Map<Integer, Loop> by = new LinkedHashMap<>();
            ArrayDeque<Integer> st = new ArrayDeque<>();
            st.push(0); color[0] = 1; reached.set(0);
            while (!st.isEmpty()) {
                int b = st.peek();
                if (pos[b] == next.get(b).size()) { color[b] = 2; st.pop(); continue; }
                int s = next.get(b).get(pos[b]++);
                if (color[s] == 0) { color[s] = 1; reached.set(s); st.push(s); }
                else if (color[s] == 1) {
                    Loop l = by.computeIfAbsent(s, k -> { Loop x = new Loop(); x.header = k; x.blocks.set(k); return x; });
                    ArrayDeque<Integer> q = new ArrayDeque<>();
                    if (!l.blocks.get(b)) { l.blocks.set(b); q.add(b); }
                    while (!q.isEmpty()) for (int p : prev.get(q.poll())) if (!l.blocks.get(p)) { l.blocks.set(p); q.add(p); }
                }
            }
            for (Loop l : by.values()) l.blocks.and(reached);
            return new ArrayList<>(by.values());
        }

        boolean header(Loop l, int line) { return line >= l.d.line && line <= l.d.body && !body(l, line); }
        boolean body(Loop l, int line) { return line >= l.lo && line <= l.hi; }

        /** loops matches those of the source with those of the code, from the outside in. */
        List<Loop> loops() {
            List<Loop> free = natural(), out = new ArrayList<>();
            Set<Decl> done = new HashSet<>();
            for (Loop l : new ArrayList<>(free)) { // as many as share its first instruction
                if (borrowed.get(blocks.get(l.header).start)) continue;
                int line = eff[blocks.get(l.header).start];
                List<Decl> around = new ArrayList<>();
                for (Decl x : src.decls) if (x.kind == Kind.LOOP && Weaver.inside(x, d) && x.line <= line && line <= x.last && x.last > x.line) around.add(x);
                if (around.isEmpty()) continue;
                Map<Integer, Decl> to = new TreeMap<>();
                boolean clear = true;
                for (int b = 0; b < blocks.size(); b++) if (reached.get(b) && l.blocks.get(b) && succ(b).contains(l.header)) {
                    Decl x = again(blocks.get(b).end, l.header, around);
                    clear &= x != null;
                    to.put(blocks.get(b).end, x);
                }
                if (!clear) { free.remove(l); for (Decl x : around) if (l.blocks.cardinality() > 1) fn.unclear.add(x.line); continue; } // better no rounds than wrong ones
                for (Decl x : to.values()) clear &= !within(l, x);
                if (!clear) continue;
                free.remove(l);
                done.addAll(to.values());
                Group g = new Group();
                for (Decl x : around) if (to.containsValue(x)) {
                    Loop o = new Loop();
                    o.d = x; o.header = l.header; o.in = g;
                    o.lo = x.braces ? x.body + 1 : src.toks.get(x.open).line; o.hi = x.braces ? x.last - 1 : x.last;
                    for (int b = l.blocks.nextSetBit(0); b >= 0; b = l.blocks.nextSetBit(b + 1)) {
                        boolean in = true;
                        for (int i = blocks.get(b).start; i <= blocks.get(b).end; i++) in &= this.in[i].getOpcode() < 0 || eff[i] == 0 || eff[i] >= x.line && eff[i] <= x.last;
                        if (in) o.blocks.set(b);
                    }
                    g.loops.add(o);
                }
                for (Map.Entry<Integer, Decl> e : to.entrySet()) for (int k = 0; k < g.loops.size(); k++) if (g.loops.get(k).d == e.getValue()) g.jumps.put(e.getKey(), k);
                if (g.loops.size() == 1) g.loops.get(0).in = null;
                out.addAll(g.loops);
            }
            for (Decl x : src.decls) {
                if (x.kind != Kind.LOOP && !(src.kotlin && x.kind == Kind.LAMBDA) || done.contains(x) || x == d || x.from < d.from || x.end > d.end || x.last <= x.line) continue;
                int lo = x.braces ? x.body + 1 : src.toks.get(x.open).line, hi = x.braces ? x.last - 1 : x.last;
                if (lo > hi || lo <= x.line && !x.braces) continue;
                BitSet took = new BitSet();
                for (Loop best; ; ) {
                best = null;
                for (Loop l : free) {
                    if (took.intersects(l.blocks)) continue;
                    boolean in = false, fits = !within(l, x), head = false;
                    for (int b = l.blocks.nextSetBit(0); b >= 0; b = l.blocks.nextSetBit(b + 1)) for (int i = blocks.get(b).start; i <= blocks.get(b).end; i++) {
                        if (this.in[i].getOpcode() < 0 || eff[i] == 0) continue;
                        if (eff[i] >= lo && eff[i] <= hi) in = true;
                        else if (eff[i] > x.last || eff[i] < x.line && x.kind == Kind.LOOP) fits = false;
                        else head = true;
                    }
                    if (x.kind == Kind.LAMBDA) { int h = eff[blocks.get(l.header).start]; if (h >= lo && h <= hi) fits = false; } // a loop of what is in it
                    if (in && fits && (head || !"for".equals(x.name) || src.is(x.from + 2, ";") && src.is(x.from + 3, ";")) && (best == null || l.blocks.cardinality() > best.blocks.cardinality())) best = l;
                }
                if (best == null) break;
                free.remove(best);
                took.or(best.blocks);
                best.d = x; best.lo = lo; best.hi = hi;
                out.add(best);
                }
            }
            out.sort((a, b) -> a.d.from - b.d.from);
            return out;
        }

        /** within tells whether a loop is only in a lambda in x: List(n) { } has one that isn't in the source. */
        boolean within(Loop l, Decl x) {
            for (Decl m : src.decls) if (src.kotlin && m.kind == Kind.LAMBDA && m != x && Weaver.inside(m, x)) {
                boolean all = true;
                for (int b = l.blocks.nextSetBit(0); all && b >= 0; b = l.blocks.nextSetBit(b + 1)) for (int i = blocks.get(b).start; i <= blocks.get(b).end; i++)
                    all &= in[i].getOpcode() < 0 || eff[i] == 0 || eff[i] >= m.line && eff[i] <= m.last;
                if (all) return true;
            }
            return false;
        }

        /** again is the loop that a jump back to the first instruction of several begins another round of, or null if that isn't clear. */
        Decl again(int i, int header, List<Decl> around) {
            Decl l = null, up;
            int line = eff[i];
            boolean go = in[i].getOpcode() == GOTO, jump = targets(in[i]) != null;
            for (Decl x : src.decls) if (x.kind == Kind.LOOP && Weaver.inside(x, d) && x.last > x.line && x.line <= line && line <= last(x) && (l == null || Weaver.inside(x, l))) l = x;
            if (l == null || !jump) return null;
            if ("do".equals(l.name) && line >= l.last && src.is(l.end + 3, "true") && src.is(l.end + 4, ")")) return in(around, l);
            if (go && blocks.get(blockOf[i]).start == i && i > 0 && in[previous(i)].getOpcode() == GOTO) { // only jumped to, so those jumps tell
                Decl x = null;
                boolean any = false;
                for (int b = 0; b < blocks.size(); b++) if (reached.get(b) && b != blockOf[i] && blocks.get(b).next.contains(blockOf[i])) {
                    Decl y = again(blocks.get(b).end, header, around);
                    if (y == null || any && x != y) return null;
                    any = true; x = y;
                }
                if (any) return x;
            }
            if (go) {
                List<Integer> words = new ArrayList<>();
                for (int k = src.firstOnLine[line]; k >= 0 && k < src.toks.size() && src.toks.get(k).line == line; k++) if (src.is(k, "break", "continue") && src.name(k)) words.add(k);
                int nth = 0;
                for (int k = blocks.get(header).start; k < i; k++) if (in[k].getOpcode() == GOTO && eff[k] == line) nth++;
                if (nth < words.size()) return left(words.get(nth), around);
            }
            up = around(l);
            if (go && line == l.line && "for".equals(l.name) && blocks.get(blockOf[i]).start < i && !around.contains(l)) { around.add(l); return l; } // the first instruction of a copy in finally may have no line
            Decl copied = copied(i, header, line, around);
            if (copied != null) return copied.from < 0 ? null : copied;
            boolean last = "do".equals(l.name) && line >= l.last, top = line <= l.body;
            if (last) {
                int open = l.end + 2, close = src.is(open, "(") ? src.match(open) : -1;
                if (close < 0) return null;
                if (go) return in(around, up);
                List<Boolean> goes = new ArrayList<>(); // for each operand: true if it jumps for another round
                if (!operands(open + 1, close, true, false, true, goes)) return null;
                int nth = 0, all = 0;
                for (int k = 0; k < in.length; k++) if (in[k].getOpcode() >= 0 && in[k].getOpcode() != GOTO && targets(in[k]) != null && eff[k] == line) { if (k < i) nth++; all++; }
                if (all == 0 || all % goes.size() != 0) return null;
                Boolean on = goes.get(nth % goes.size());
                return on == null ? null : in(around, on ? l : up);
            }
            if (top && !go) {
                for (int k = blocks.get(header).start; k < i; k++) if (in[k].getOpcode() >= 0 && eff[k] > l.body && eff[k] <= l.last) return in(around, l); // Kotlin has the condition of for at the end
                return in(around, up);
            }
            if (!go) for (int k = src.firstOnLine[line]; k >= 0 && k < src.toks.size() && src.toks.get(k).line == line; k++) if (src.is(k, "if") && src.open(k + 1)) {
                // if (a || b) continue; jumps from a already
                int close = src.match(k + 1), then = close + 1;
                List<Boolean> goes = new ArrayList<>();
                if (!operands(k + 2, close, true, false, false, goes)) return null;
                int nth = 0, all = 0;
                for (int j = 0; j < in.length; j++) if (in[j].getOpcode() >= 0 && in[j].getOpcode() != GOTO && targets(in[j]) != null && eff[j] == line) { if (j < i) nth++; all++; }
                if (all == 0 || all % goes.size() != 0 || goes.get(nth % goes.size()) == null) return null; // a copy in finally has them again
                if (!goes.get(nth % goes.size())) { then = src.stmtEnd(then) + 1; if (src.is(then, ";")) then++; if (!src.is(then, "else")) return in(around, l); then++; }
                if (src.is(then, "{")) then++;
                return src.is(then, "break", "continue") ? left(then, around) : in(around, l);
            }
            return in(around, l);
        }

        /** copied tells it for the end of a finally { } that is there once for each way out of its try. If they lead to different loops, that isn't clear: from is -1 then. */
        Decl copied(int i, int header, int line, List<Decl> around) {
            int head = eff[blocks.get(header).start];
            for (int f = d.open; f < d.end; f++) if (src.is(f, "finally") && src.is(f + 1, "{") && src.toks.get(f).line < line && line < src.toks.get(src.match(f + 1)).line && (head < src.toks.get(f).line || head > src.toks.get(src.match(f + 1)).line)) {
                int t = f - 1; // back to the try
                while (t > d.open && !src.is(t, "try")) t = src.close(t) && src.match(t) >= 0 ? src.match(t) - 1 : t - 1;
                Decl l = null, no = new Decl();
                for (Decl o : src.decls) if (o.kind == Kind.LOOP && Weaver.inside(o, d) && o.from < t && f <= o.end && (l == null || Weaver.inside(o, l))) l = o;
                no.from = -1;
                Decl one = in(around, l);
                boolean leaves = false;
                for (int k = t; k < f; k++) if (src.is(k, "break", "continue") && src.name(k)) {
                    Decl to = left(k, around);
                    leaves = true;
                    if (to != one) return no;
                }
                return leaves ? one == null ? no : one : null;
            }
            return null;
        }

        /** left is the loop that has another round after break or continue. */
        Decl left(int w, List<Decl> around) {
            String label = src.kotlin ? src.is(w + 1, "@") && src.toks.get(w).line == src.toks.get(w + 2).line ? src.toks.get(w + 2).s : null : src.is(w + 1, ";") ? null : src.toks.get(w + 1).s;
            Decl x = null;
            for (Decl o : src.decls) if (o.kind == Kind.LOOP && Weaver.inside(o, d) && o.from < w && w <= o.end && (x == null || Weaver.inside(o, x))
                && (label == null || (src.kotlin ? src.is(o.from - 1, "@") && src.is(o.from - 2, label) : src.is(o.from - 1, ":") && src.is(o.from - 2, label)))) x = o;
            if (x == null) return null;
            if (src.is(w, "continue")) return in(around, x);
            if (label == null && !src.kotlin) for (int e = src.encloser(w); e > x.open; e = src.encloser(e)) if (src.is(e - 1, ")") && src.match(e - 1) > 0 && src.is(src.match(e - 1) - 1, "switch")) return in(around, x);
            return in(around, around(x));
        }

        /** last is the last line of a loop, with the condition that comes after do { }. */
        int last(Decl x) { return "do".equals(x.name) && src.is(x.end + 2, "(") && src.match(x.end + 2) > 0 ? src.toks.get(src.match(x.end + 2)).line : x.last; }

        /** in is the first of the loops that x is in, or x itself: where the others end, it goes on. */
        Decl in(List<Decl> l, Decl x) { while (x != null && !l.contains(x)) x = around(x); return x; }

        /** around is the loop that another one is in. */
        Decl around(Decl x) {
            Decl r = null;
            for (Decl o : src.decls) if (o.kind == Kind.LOOP && Weaver.inside(o, d) && Weaver.inside(x, o) && (r == null || Weaver.inside(o, r))) r = o;
            return r;
        }

        /** operands tells for each operand of a condition where its jump goes: true for another round, false for the end, null for what is right of it.
         *  yes and no are where the whole of it leads to, and when is the outcome that jumps. */
        boolean operands(int a, int z, Boolean yes, Boolean no, boolean when, List<Boolean> out) {
            while (src.is(a, "(") && src.match(a) == z - 1) { a++; z--; }
            for (int or = 1; or >= 0; or--) for (int k = z - 1; k > a; k--) {
                if (src.close(k)) { k = src.match(k); if (k < 0) return false; continue; }
                String c = or == 1 ? "|" : "&";
                int l = src.is(k, c + c) ? k : src.is(k, c) && src.is(k - 1, c) ? k - 1 : -1;
                if (l < 0) continue;
                return operands(a, l, or == 1 ? yes : null, or == 1 ? null : no, or == 1, out) && operands(k + 1, z, yes, no, when, out);
            }
            if (src.is(a, "!") && src.is(a + 1, "(") && src.match(a + 1) == z - 1) return operands(a + 1, z, no, yes, !when, out);
            for (int k = a; k < z; k = src.skip(k)) if (src.is(k, "?", "if", "when")) return false;
            out.add(when ? yes : no);
            return true;
        }

        List<Loop> loops;

        void plan() {
            cut();
            loops = loops();
            // At first each line and each loop's body is a segment of its own. 0 is the function's first.
            TreeMap<Integer, Integer> unit = new TreeMap<>();
            for (int l : own) if (l > fn.body && l <= fn.end) unit.put(l, 0);
            int n = 1;
            for (Loop l : loops) { // finally { } is there several times, with its loops
                for (Loop o : loops) if (o.d == l.d && o.seg > 0) l.seg = o.seg;
                if (l.seg < 0) l.seg = n++;
            }
            for (Map.Entry<Integer, Integer> e : unit.entrySet()) e.setValue(n++);
            for (int l : own) users.computeIfAbsent(file + ":" + l, k -> new HashSet<>()).add(fn.id);
            if (fn.lit && d.braces && fn.end > fn.body && own.contains(fn.end)) ends.add(new Object[]{file, fn.end, fn.id});
            for (int l : own) if (l < fn.line || l > fn.end) index.leaveOut(file, new TreeSet<>(Collections.singleton(l)));
            Map<Integer, List<Integer>> fires = fires(unit, loops, n);
            // Neighbours that always start together are one.
            Map<Integer, Set<Integer>> sites = new HashMap<>();
            for (Map.Entry<Integer, List<Integer>> e : fires.entrySet()) for (int s : e.getValue()) sites.computeIfAbsent(s, k -> new TreeSet<>()).add(blockOf[e.getKey()]);
            Set<Integer> entry = parts.isEmpty() ? Collections.singleton(0) : new TreeSet<>();
            for (int i : parts.keySet()) if (starts(i)) entry.add(blockOf[i]);
            int prev = 0, prevLine = 0;
            boolean first = true;
            for (Map.Entry<Integer, Integer> e : unit.entrySet()) {
                int s = e.getValue(), line = e.getKey();
                Set<Integer> at = sites.getOrDefault(s, Collections.emptySet());
                boolean safe = !(fn.lit && d.braces && line == src.toks.get(d.end).line && src.firstOnLine[line] == d.end); // } isn't in the segments of a lambda
                for (int b : at) safe &= !guarded[blocks.get(b).start];
                if (first && safe && at.equals(entry)) { e.setValue(0); prev = 0; prevLine = line; continue; }
                first = false;
                if (prev > 0 && safe && !at.isEmpty() && at.equals(sites.get(prev)) && brace(line) == brace(prevLine)) { e.setValue(prev); prevLine = line; continue; }
                prev = s; prevLine = line;
            }
            fires = fires(unit, loops, n);
            // Number them for real.
            Tok open = src.toks.get(d.open), end = src.toks.get(d.end);
            int[] to = d.kind == Kind.HEADER && fn.end < d.last ? new int[]{fn.end + 1, 1} : d.braces && fn.lit ? new int[]{end.line, end.col} : new int[]{end.endLine, end.endCol};
            int[] ids = new int[n];
            Arrays.fill(ids, -1);
            ids[0] = segment(d.braces ? new int[]{open.endLine, open.endCol} : new int[]{open.line, open.col}, to, 0, "f");
            for (Loop l : loops) {
                if (ids[l.seg] >= 0) continue;
                Tok o = src.toks.get(l.d.open), c = src.toks.get(l.d.end);
                ids[l.seg] = segment(l.d.braces ? new int[]{o.endLine, o.endCol} : new int[]{o.line, o.col}, l.d.braces ? new int[]{c.line, c.col} : new int[]{c.endLine, c.endCol}, -1, "l");
                fn.loops.add(new int[]{l.d.line, l.d.body, l.d.last, ids[l.seg]});
            }
            for (Map.Entry<Integer, Integer> e : unit.entrySet()) {
                int s = e.getValue(), line = e.getKey();
                if (ids[s] >= 0) continue;
                int k = src.firstOnLine[line], b = brace(line);
                int[] a = k < 0 ? new int[]{line, 1} : new int[]{line, src.toks.get(k).col}, z = to;
                if (b >= 0 && b >= d.open && src.match(b) > 0) {
                    Tok c = src.toks.get(src.match(b)), o = src.toks.get(b);
                    if (cmp(new int[]{c.line, c.col}, z) < 0) z = new int[]{c.line, c.col};
                    if (k == b + 1 && b > d.open && o.line < line) a = new int[]{o.line + 1, 1}; // with the comments before it
                }
                int[] next = {line + 1, 1};
                if (k >= 0 && src.is(k, "}") && cmp(next, z) < 0 && Collections.frequency(unit.values(), s) == 1) z = next; // what follows it isn't its own
                if (cmp(z, a) < 0) z = a;
                int block = 0;
                for (int x : sites.getOrDefault(s, Collections.emptySet())) block = blocks.get(x).real;
                ids[s] = segment(a, z, block, "" + line);
            }
            for (Map.Entry<Integer, List<Integer>> e : fires.entrySet()) for (int s : e.getValue()) {
                List<Object[]> l = before.computeIfAbsent(e.getKey(), k -> new ArrayList<>());
                if (told.contains(s)) l.add(new Object[]{"b", ids[s], told.headSet(s).size()}); else l.add(new Object[]{ids[s]});
                for (Loop x : loops) if (x.seg == s && x.blocks.get(blockOf[e.getKey()])) counters(x, e.getKey(), l, told.contains(s));
            }
            for (Loop l : loops) { // a new round
                int i = blocks.get(l.header).start, level = l.in == null ? -1 : l.in.loops.indexOf(l), group = 0;
                if (level >= 0) for (Loop o : loops) { if (o.in == l.in) break; if (o.in != null) group++; }
                long[] mask = new long[told.size() / 64 + 1];
                BitSet k = again(l, unit, loops);
                int bit = 0;
                for (int s : told) { if (k.get(s)) mask[bit / 64] |= 1L << bit % 64; bit++; }
                for (int w = 0; w < mask.length; w++) if (mask[w] != 0) before.computeIfAbsent(i, x -> new ArrayList<>()).add(0, new Object[]{"again", w, mask[w], level < 0 ? level : group << 8 | level});
                if (level != 0) continue;
                for (int b = 0; b < blocks.size(); b++) if (reached.get(b) && succ(b).contains(l.header)) {
                    int z = blocks.get(b).end;
                    before.computeIfAbsent(z, x -> new ArrayList<>()).add(new Object[]{"level", group << 8 | l.in.jumps.getOrDefault(z, 0)});
                }
            }
            for (Loop l : loops) for (int i = 0; i < in.length; i++) if (slot(in[i]) >= 0 && l.blocks.get(blockOf[i]) && header(l, eff[i]) && (declared(i) == null || !each(l.d))) mute.add(i);
        }

        /** counters shows the variables of for (int i = 0; ...) at the start of a round. */
        void counters(Loop l, int i, List<Object[]> out, boolean once) {
            if (mn.localVariables == null || l.d.kind != Kind.LOOP) return;
            for (LocalVariableNode v : mn.localVariables) {
                int a = at.get(v.start), z = at.get(v.end);
                if (a > i || i >= z || v.name.contains("$") || v.name.equals("this")) continue;
                AbstractInsnNode p = v.start.getPrevious();
                while (p != null && p.getOpcode() < 0) p = p.getPrevious();
                if (p == null) continue; // a parameter
                boolean stored = slot(p) == v.index;
                int line = stored ? eff[at.get(p)] : eff[Math.min(in.length - 1, real(v.start))];
                if (header(l, line) && (!stored || !l.blocks.get(blockOf[at.get(p)])) || sets(l, v)) out.add(new Object[]{v, l.d.line, once});
            }
        }

        int cmp(int[] a, int[] b) { return a[0] != b[0] ? a[0] - b[0] : a[1] - b[1]; }

        int brace(int line) {
            int k = src.firstOnLine[line];
            if (k < 0) return -1;
            return src.encloser(src.close(k) && src.match(k) >= 0 ? src.match(k) : k);
        }

        int segment(int[] a, int[] b, int block, String kind) {
            Seg s = new Seg();
            String key = fn.id + ":" + kind + ":" + a[0] + ":" + a[1];
            Integer id = segIds.get(key);
            s.id = id != null ? id : segCount++;
            segIds.put(key, s.id);
            s.a = a; s.b = b; s.block = block;
            fn.segs.add(s);
            return s.id;
        }

        /** fires tells before which instructions a segment starts: where it hasn't on every way there since the last round began. */
        Map<Integer, List<Integer>> fires(TreeMap<Integer, Integer> unit, List<Loop> loops, int n) {
            int m = blocks.size();
            BitSet[] have = new BitSet[m], may = new BitSet[m]; // on every way, and on some
            told.clear();
            for (int i = 0; i < m; i++) may[i] = new BitSet();
            may[0].set(0);
            BitSet all = new BitSet();
            all.set(0, n);
            Map<Integer, BitSet> kill = new HashMap<>();
            for (Loop l : loops) {
                kill.computeIfAbsent(l.header, x -> new BitSet()).or(again(l, unit, loops));
            }
            for (int i = 0; i < m; i++) have[i] = (BitSet) all.clone();
            have[0] = new BitSet();
            have[0].set(0);
            ArrayDeque<Integer> q = new ArrayDeque<>();
            for (int i = 0; i < m; i++) q.add(i);
            while (!q.isEmpty()) {
                int b = q.poll();
                if (!reached.get(b)) continue;
                BitSet out = (BitSet) have[b].clone();
                BitSet some = (BitSet) may[b].clone();
                if (starts(blocks.get(b).start)) { out.clear(); some.clear(); out.set(0); some.set(0); }
                if (kill.containsKey(b)) { out.andNot(kill.get(b)); if (loops.stream().noneMatch(l -> l.header == b && l.in != null)) some.andNot(kill.get(b)); }
                for (int s : needs(blocks.get(b).start, unit, loops)) out.set(s); // they start before anything can throw
                for (int h : blocks.get(b).handlers) meet(have, h, out, q);
                for (int i = blocks.get(b).start; i <= blocks.get(b).end; i++) for (int s : needs(i, unit, loops)) { out.set(s); some.set(s); }
                for (int h : blocks.get(b).handlers) join(may, h, some, q);
                for (int s : blocks.get(b).next) { meet(have, s, out, q); join(may, s, some, q); }
            }
            Map<Integer, List<Integer>> r = new TreeMap<>();
            for (int b = 0; b < m; b++) {
                BitSet x = (BitSet) have[b].clone(), some = (BitSet) may[b].clone();
                if (!reached.get(b)) continue;
                int at = b;
                if (starts(blocks.get(b).start)) { x.clear(); some.clear(); x.set(0); some.set(0); }
                if (kill.containsKey(b)) { x.andNot(kill.get(b)); if (loops.stream().noneMatch(l -> l.header == at && l.in != null)) some.andNot(kill.get(b)); }
                for (int i = blocks.get(b).start; i <= blocks.get(b).end; i++) for (int s : needs(i, unit, loops)) if (!x.get(s)) {
                    x.set(s);
                    r.computeIfAbsent(i, k -> new ArrayList<>()).add(s);
                    if (some.get(s) && s > 0) told.add(s);
                }
            }
            return r;
        }

        /** Segments that some ways to where they start have started already. The call remembers which it did. */
        final TreeSet<Integer> told = new TreeSet<>();

        /** again is what can start again in another round of a loop. */
        BitSet again(Loop l, TreeMap<Integer, Integer> unit, List<Loop> loops) {
            BitSet k = new BitSet();
            k.set(l.seg);
            for (Map.Entry<Integer, Integer> e : unit.entrySet()) if (body(l, e.getKey()) && e.getValue() > 0) k.set(e.getValue());
            for (Loop o : loops) if (o != l && Weaver.inside(o.d, l.d)) k.set(o.seg);
            return k;
        }

        void join(BitSet[] may, int b, BitSet with, ArrayDeque<Integer> q) {
            int c = may[b].cardinality();
            may[b].or(with);
            if (may[b].cardinality() != c) q.add(b);
        }

        void meet(BitSet[] have, int b, BitSet with, ArrayDeque<Integer> q) {
            int c = have[b].cardinality();
            have[b].and(with);
            if (have[b].cardinality() != c) q.add(b);
        }

        List<Integer> needs(int i, TreeMap<Integer, Integer> unit, List<Loop> loops) {
            if (in[i].getOpcode() < 0 || eff[i] == 0) return Collections.emptyList();
            List<Integer> r = new ArrayList<>(2);
            for (Loop l : loops) if (body(l, eff[i]) || l.blocks.get(blockOf[i]) && brings(l, i)) r.add(l.seg);
            Integer s = unit.get(eff[i]);
            if (s != null && s > 0) r.add(s);
            return r;
        }

        /** each tells whether a loop goes through something, so that its header makes a variable for the round. */
        boolean each(Decl x) {
            if (x.kind != Kind.LOOP) return true;
            if (!"for".equals(x.name)) return false;
            for (int k = x.from + 2, z = src.match(x.from + 1); k < z; k++) {
                if (src.is(k, ";")) return false;
                if (src.match(k) > k) k = src.match(k);
            }
            return true;
        }

        /** sets tells whether the condition of a loop gives a variable a new value before each round, as in while ((x = next()) != null). */
        boolean sets(Loop l, LocalVariableNode v) {
            if (each(l.d)) return false;
            for (int i = 0; i < in.length; i++) if (slot(in[i]) == v.index && l.blocks.get(blockOf[i]) && header(l, eff[i]) && real(v.start) <= real(in[i].getNext()) && i < at.get(v.end)) return true;
            return false;
        }

        /** brings tells whether a store gives a loop's own variable its value for the next round. */
        boolean brings(Loop l, int i) {
            LocalVariableNode v = declared(i);
            return v != null && (each(l.d) && header(l, eff[i]) || l.d.kind == Kind.LAMBDA && l.d.params.contains(v.name) && !body(l, eff[i]));
        }

        int slot(AbstractInsnNode i) {
            if (i instanceof VarInsnNode && i.getOpcode() >= ISTORE && i.getOpcode() <= ASTORE) return ((VarInsnNode) i).var;
            return i instanceof IincInsnNode ? ((IincInsnNode) i).var : -1;
        }

        /** declared is the variable that a store brings into being, or null. */
        LocalVariableNode declared(int i) {
            int s = slot(in[i]);
            if (s < 0 || mn.localVariables == null) return null;
            int next = i;
            for (int k = 0; k < 6 && next < in.length; k++) { // Kotlin sets a marker of its own in between
                next = real(in[next].getNext());
                if (next < in.length && (slot(in[next]) == s || targets(in[next]) != null)) break;
            }
            for (LocalVariableNode v : mn.localVariables) if (v.index == s && !v.name.contains("$") && at.get(v.start) > i && at.get(v.start) <= next) return v;
            return null;
        }

        LocalVariableNode variable(int i) {
            LocalVariableNode v = declared(i);
            int s = slot(in[i]);
            if (v != null || s < 0 || mn.localVariables == null) return v;
            for (LocalVariableNode x : mn.localVariables) if (x.index == s && !x.name.contains("$") && at.get(x.start) <= i && i < at.get(x.end)) return x;
            return null;
        }

        /** written is the line of val name. After a suspension Kotlin gives what is stored the line of the function. */
        int written(String name) {
            int line = 0;
            for (int k = d.open; k < d.end && src.kotlin; k++) if (src.is(k, "val", "var") && src.is(k + 1, name)) { if (line > 0) return fn.line; line = src.toks.get(k).line; }
            return line > 0 ? line : fn.line;
        }

        // ---- code

        void rewrite() {
            int f = mn.maxLocals, now = f + 1; // the call, and the line it is at
            mn.maxLocals += 2;
            boolean marked = fn.resumes && fn.end > fn.line; // Kotlin gives what suspends and resumes the line of the function
            InsnList list = mn.instructions;
            for (AbstractInsnNode i : in) if (i instanceof FrameNode) {
                FrameNode x = (FrameNode) i;
                List<Object> l = new ArrayList<>(x.local == null ? Collections.emptyList() : x.local);
                pad(l, f);
                x.local = l;
            }
            int from = fn.ctor ? afterSuper() : -1;
            LabelNode start = new LabelNode(), end = new LabelNode(), handler = new LabelNode();
            for (int i = 0; i < in.length; i++) {
                int op = in[i].getOpcode();
                if (op < 0) continue;
                collect(in[i], eff[i]);
                for (Map.Entry<Integer, Object[]> e : parts.entrySet()) if ((Integer) e.getValue()[0] == i && flows(e.getKey(), i)) {
                    InsnList add = new InsnList();
                    Type t = (Type) e.getValue()[1];
                    if (t == null) add.add(new InsnNode(ACONST_NULL)); else { add.add(new InsnNode(t.getSize() == 2 ? DUP2 : DUP)); box(add, t); }
                    add.add(new VarInsnNode(ALOAD, f));
                    add.add(number(0));
                    add.add(call("x", "(Ljava/lang/Object;Ljava/lang/Object;I)V"));
                    add.add(new InsnNode(ACONST_NULL)); add.add(new VarInsnNode(ASTORE, f));
                    list.insertBefore(in[i], add);
                }
                if (starts(i)) {
                    InsnList add = new InsnList();
                    add.add(new VarInsnNode(ALOAD, f));
                    enter(add);
                    add.add(call("e", "(Ljava/lang/Object;I[Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"));
                    add.add(new VarInsnNode(ASTORE, f));
                    list.insertBefore(in[i], add);
                }
                List<Object[]> l = before.get(i);
                if (l != null) {
                    InsnList add = new InsnList();
                    for (Object[] x : l) {
                        if (x[0] instanceof LocalVariableNode) { value(add, f, (LocalVariableNode) x[0], (Integer) x[1], (Boolean) x[2] ? "w" : "v"); continue; }
                        add.add(new VarInsnNode(ALOAD, f));
                        if (x.length == 1) { add.add(number((Integer) x[0])); add.add(call("b", "(Ljava/lang/Object;I)V")); continue; }
                        for (int k = 1; k < x.length; k++) add.add(new LdcInsnNode(x[k]));
                        add.add(call((String) x[0], x[0].equals("b") ? "(Ljava/lang/Object;II)V" : x[0].equals("again") ? "(Ljava/lang/Object;IJI)V" : "(Ljava/lang/Object;I)V"));
                    }
                    list.insertBefore(in[i], add);
                }
                boolean made = op == ATHROW && !thrown(i); // such as at the end of finally
                if (made || eff[i] > 0 && (i == blocks.get(blockOf[i]).start || eff[i] != eff[previous(i)])) {
                    InsnList add = new InsnList();
                    add.add(number(made ? -1 : marked && eff[i] == fn.line ? 0 : eff[i])); add.add(new VarInsnNode(ISTORE, now));
                    list.insertBefore(in[i], add);
                }
                if (blocks.get(blockOf[i]).handler && blocks.get(blockOf[i]).start == i && reached.get(blockOf[i])) {
                    InsnList add = new InsnList();
                    add.add(new InsnNode(DUP)); add.add(new VarInsnNode(ALOAD, f)); add.add(number(eff[i])); add.add(new VarInsnNode(ILOAD, now));
                    add.add(call("c", "(Ljava/lang/Throwable;Ljava/lang/Object;II)V"));
                    list.insertBefore(first(in[i]), add);
                }
                if (slot(in[i]) >= 0 && eff[i] >= fn.line && eff[i] <= fn.end && !mute.contains(i) && reached.get(blockOf[i])) {
                    LocalVariableNode v = variable(i);
                    if (v != null && !v.name.equals("this")) {
                        int line = eff[i] == fn.line ? written(v.name) : eff[i];
                        for (Loop x : loops) {
                            if (x.blocks.get(blockOf[i]) && brings(x, i)) line = x.d.line;
                            else if (x.d.kind == Kind.LAMBDA && eff[i] <= x.d.line && eff[i] >= statement(x.d) && i > blocks.get(x.blocks.length() - 1).end) line = x.d.last; // what xs.map { came to
                        }
                        InsnList add = new InsnList(); value(add, f, v, line); list.insert(in[i], add); }
                }
                Object shared = shared(i);
                if (shared != null) {
                    InsnList add = new InsnList();
                    if (shared instanceof LocalVariableNode) value(add, f, (LocalVariableNode) shared, eff[i]);
                    else {
                        FieldInsnNode x = (FieldInsnNode) shared;
                        add.add(new VarInsnNode(ALOAD, f)); add.add(number(eff[i])); add.add(new LdcInsnNode(x.name.substring(1)));
                        add.add(new VarInsnNode(ALOAD, 0)); add.add(new FieldInsnNode(GETFIELD, x.owner, x.name, x.desc));
                        add.add(call("v", "(Ljava/lang/Object;ILjava/lang/String;Ljava/lang/Object;)V"));
                    }
                    list.insert(in[i], add);
                }
                if (op >= IRETURN && op <= RETURN) {
                    InsnList add = new InsnList();
                    if (op == RETURN && !fn.ctor) { add.add(new VarInsnNode(ALOAD, f)); add.add(call("x", "(Ljava/lang/Object;)V")); }
                    else {
                        Type t = fn.ctor ? Type.getObjectType(cn.name) : Type.getReturnType(mn.desc);
                        if (fn.ctor) add.add(new VarInsnNode(ALOAD, 0)); else add.add(new InsnNode(t.getSize() == 2 ? DUP2 : DUP));
                        box(add, t);
                        add.add(new VarInsnNode(ALOAD, f));
                        add.add(number(fn.completion >= 0 || fn.lambda ? awaits(i) : 0));
                        add.add(call("x", "(Ljava/lang/Object;Ljava/lang/Object;I)V"));
                    }
                    list.insertBefore(in[i], add);
                }
                if (i == from) list.insert(in[i], start);
            }
            InsnList pre = new InsnList();
            if (parts.isEmpty()) {
            enter(pre);
            pre.add(fn.lambda ? new VarInsnNode(ALOAD, 1) : new InsnNode(ACONST_NULL)); // what it resumes with
            pre.add(call("e", "(I[Ljava/lang/Object;Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"));
            } else {
                pre.add(number(fn.id));
                pre.add(fn.completion >= 0 ? new VarInsnNode(ALOAD, fn.completion) : new InsnNode(ACONST_NULL));
                pre.add(call("resumed", "(ILjava/lang/Object;)Ljava/lang/Object;"));
            }
            pre.add(new VarInsnNode(ASTORE, f));
            pre.add(new InsnNode(ICONST_0));
            pre.add(new VarInsnNode(ISTORE, now));
            if (from < 0) pre.add(start);
            list.insert(pre);
            list.add(end);
            list.add(handler);
            List<Object> l = new ArrayList<>();
            pad(l, f);
            if ((cn.version & 0xffff) >= 50) list.add(new FrameNode(F_NEW, l.size(), l.toArray(), 1, new Object[]{"java/lang/Throwable"}));
            list.add(new InsnNode(DUP));
            list.add(new VarInsnNode(ALOAD, f));
            list.add(new VarInsnNode(ILOAD, now));
            list.add(call("p", "(Ljava/lang/Throwable;Ljava/lang/Object;I)V"));
            list.add(new InsnNode(ATHROW));
            mn.tryCatchBlocks.add(new TryCatchBlockNode(start, end, handler, null));
            // Frames name an object that isn't made yet by where its new is, which has moved.
            Map<LabelNode, LabelNode> moved = new IdentityHashMap<>();
            for (AbstractInsnNode i : in) if (i instanceof FrameNode) { move(((FrameNode) i).local, moved); move(((FrameNode) i).stack, moved); }
        }

        /** enter puts a function, its arguments and its continuation on the stack. */
        void enter(InsnList l) {
            l.add(number(fn.id));
            l.add(number(fn.slots.length));
            l.add(new TypeInsnNode(ANEWARRAY, "java/lang/Object"));
            for (int k = 0; k < fn.slots.length; k++) {
                l.add(new InsnNode(DUP));
                l.add(number(k));
                if (fn.slots[k] < 0) {
                    FieldNode x = fn.captured.get(-fn.slots[k] - 1);
                    l.add(new VarInsnNode(ALOAD, 0));
                    l.add(new FieldInsnNode(GETFIELD, cn.name, x.name, x.desc));
                } else l.add(new VarInsnNode(fn.types[k].getOpcode(ILOAD), fn.slots[k]));
                box(l, fn.types[k]);
                l.add(new InsnNode(AASTORE));
            }
            if (fn.lambda) l.add(new VarInsnNode(ALOAD, 0));
            else if (fn.completion >= 0) l.add(new VarInsnNode(ALOAD, fn.completion));
            else l.add(new InsnNode(ACONST_NULL));
        }

        /** starts tells whether a part begins here. After a suspension it only goes on. */
        boolean starts(int i) { return parts.containsKey(i) && reached.get(blockOf[i]); }

        /** flows tells whether a part goes on to its end, and doesn't only suspend before it. */
        boolean flows(int from, int to) {
            for (int b = blockOf[from]; b < blocks.size() && blocks.get(b).start < to; b++) if (blocks.get(b).next.contains(blockOf[to])) return true;
            return false;
        }

        void move(List<Object> l, Map<LabelNode, LabelNode> moved) {
            if (l != null) l.replaceAll(o -> !(o instanceof LabelNode) ? o : moved.computeIfAbsent((LabelNode) o, k -> {
                LabelNode to = new LabelNode();
                AbstractInsnNode n = k;
                while (n.getOpcode() != NEW || !at.containsKey(n)) n = n.getNext();
                mn.instructions.insertBefore(n, to);
                return to;
            }));
        }

        int previous(int i) {
            do i--; while (i > 0 && in[i].getOpcode() < 0);
            return Math.max(i, 0);
        }

        /** thrown tells whether the source has a throw here. What compilers add only passes on what it caught. */
        boolean thrown(int i) {
            int p = previous(i);
            if (in[p].getOpcode() == CHECKCAST) p = previous(p);
            if (in[p].getOpcode() != ALOAD) return true;
            for (int k = src.firstOnLine[Math.max(0, eff[i])]; k >= 0 && k < src.toks.size() && src.toks.get(k).line == eff[i]; k++) if (src.is(k, "throw") && src.name(k)) return true;
            return false;
        }

        /** awaits is the line of the call that a suspend function waits for when it returns here. */
        int awaits(int i) {
            for (int k = i - 1, n = 0; k >= 0 && n < 12; k--) {
                int op = in[k].getOpcode();
                if (op < 0) continue;
                n++;
                if (in[k] instanceof MethodInsnNode) {
                    String m = ((MethodInsnNode) in[k]).name;
                    if (m.equals("getCOROUTINE_SUSPENDED") || m.equals("probeCoroutineSuspended")) continue;
                    return eff[k];
                }
                if (op != DUP && op != ALOAD && op != IF_ACMPNE && op != IF_ACMPEQ && op != CHECKCAST) return 0;
            }
            return 0;
        }

        /** shared is the variable that a store into its box changes: a lambda does so to one of the function around it. */
        Object shared(int i) {
            if (in[i].getOpcode() != PUTFIELD || !((FieldInsnNode) in[i]).owner.startsWith("kotlin/jvm/internal/Ref$") || mn.localVariables == null || eff[i] == 0 || !reached.get(blockOf[i])) return null;
            Object r = null;
            for (int k = previous(i); k > 0 && eff[k] == eff[i]; k = previous(k)) if (in[k].getOpcode() == GETFIELD) {
                FieldInsnNode x = (FieldInsnNode) in[k];
                if (!x.owner.equals(cn.name) || !x.name.startsWith("$") || !x.desc.startsWith("Lkotlin/jvm/internal/Ref$")) continue;
                if (r != null && !(r instanceof FieldInsnNode && ((FieldInsnNode) r).name.equals(x.name))) return null;
                r = x;
            } else if (in[k].getOpcode() == ALOAD) for (LocalVariableNode v : mn.localVariables) {
                if (v.index != ((VarInsnNode) in[k]).var || !v.desc.startsWith("Lkotlin/jvm/internal/Ref$") || at.get(v.start) > i || i >= at.get(v.end)) continue;
                if (r != null && r != v) return null; // which one isn't clear
                r = v;
            }
            return r;
        }

        /** first is the first of the instructions added before one. */
        AbstractInsnNode first(AbstractInsnNode i) {
            AbstractInsnNode p = i;
            while (p.getPrevious() != null && !at.containsKey(p.getPrevious())) p = p.getPrevious();
            return p;
        }

        int afterSuper() {
            int news = 0;
            for (int i = 0; i < in.length; i++) {
                if (in[i].getOpcode() == NEW) news++;
                if (in[i].getOpcode() == INVOKESPECIAL && ((MethodInsnNode) in[i]).name.equals("<init>") && news-- == 0) return i;
            }
            return -1;
        }

        void pad(List<Object> l, int f) {
            int size = 0;
            for (Object o : l) size += o == LONG || o == DOUBLE ? 2 : 1;
            for (; size < f; size++) l.add(TOP);
            l.add("java/lang/Object");
            l.add(INTEGER);
        }

        void value(InsnList l, int f, LocalVariableNode v, int line) { value(l, f, v, line, "v"); }
        void value(InsnList l, int f, LocalVariableNode v, int line, String to) {
            Type t = Type.getType(v.desc);
            l.add(new VarInsnNode(ALOAD, f));
            l.add(number(line));
            l.add(new LdcInsnNode(v.name.startsWith("$") ? v.name.substring(1) : v.name));
            l.add(new VarInsnNode(t.getOpcode(ILOAD), v.index));
            box(l, t);
            l.add(call(to, "(Ljava/lang/Object;ILjava/lang/String;Ljava/lang/Object;)V"));
        }

        MethodInsnNode call(String n, String desc) { return new MethodInsnNode(INVOKESTATIC, RT, n, desc, false); }
        AbstractInsnNode number(int v) { return new LdcInsnNode(v); }
        void box(InsnList l, Type t) {
            String w = null;
            switch (t.getSort()) {
                case Type.BOOLEAN: w = "Boolean"; break;
                case Type.CHAR: w = "Character"; break;
                case Type.BYTE: w = "Byte"; break;
                case Type.SHORT: w = "Short"; break;
                case Type.INT: w = "Integer"; break;
                case Type.LONG: w = "Long"; break;
                case Type.FLOAT: w = "Float"; break;
                case Type.DOUBLE: w = "Double"; break;
                default: return;
            }
            l.add(new MethodInsnNode(INVOKESTATIC, "java/lang/" + w, "valueOf", "(" + t.getDescriptor() + ")Ljava/lang/" + w + ";", false));
        }

        // ---- what the names in the source stand for

        void collect(AbstractInsnNode i, int line) {
            if (line == 0) return;
            if (i instanceof MethodInsnNode) {
                MethodInsnNode m = (MethodInsnNode) i;
                if (m.owner.startsWith("[")) return;
                if (m.name.equals("<init>")) { ref(line, simple(m.owner), m.owner, m.name, m.desc, false); return; }
                String n = m.name.endsWith("$default") ? m.name.substring(0, m.name.length() - 8) : m.name;
                if (src.kotlin && n.indexOf('-') > 0) n = n.substring(0, n.indexOf('-'));
                if (ref(line, n, m.owner, m.name, m.desc, false) || !src.kotlin || n.length() < 3) return;
                if (n.startsWith("get") || n.startsWith("set")) ref(line, Character.toLowerCase(n.charAt(3 < n.length() ? 3 : 2)) + n.substring(Math.min(4, n.length())), m.owner, m.name, m.desc, false);
            } else if (i instanceof FieldInsnNode) {
                FieldInsnNode x = (FieldInsnNode) i;
                ref(line, x.name, x.owner, x.name, x.desc, false);
                if (x.name.equals("INSTANCE")) ref(line, simple(x.owner), x.owner, null, null, true);
            } else if (i instanceof TypeInsnNode && i.getOpcode() != NEW && !((TypeInsnNode) i).desc.startsWith("[")) {
                ref(line, simple(((TypeInsnNode) i).desc), ((TypeInsnNode) i).desc, null, null, true);
            }
        }

        String simple(String c) { return c.substring(Math.max(c.lastIndexOf('/'), c.lastIndexOf('$')) + 1); }

        boolean ref(int line, String word, String owner, String name, String desc, boolean type) {
            boolean any = false;
            for (int k = src.firstOnLine[line]; k >= 0 && k < src.toks.size() && src.toks.get(k).line == line; k++) {
                Tok t = src.toks.get(k);
                if (!t.name || !t.s.equals(word)) continue;
                any = true;
                Ref r = new Ref();
                r.file = file; r.line = line; r.col = t.col; r.len = t.endCol - t.col; r.owner = owner; r.name = name; r.desc = desc; r.type = type;
                refs.add(r);
            }
            return any;
        }
    }
}
