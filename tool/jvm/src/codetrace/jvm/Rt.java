package codetrace.jvm;

import java.io.ByteArrayOutputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.lang.ref.ReferenceQueue;
import java.lang.ref.WeakReference;
import java.lang.reflect.Field;
import java.nio.charset.StandardCharsets;
import java.nio.file.Path;
import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.IdentityHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.regex.Pattern;

/**
 * Rt logs what the woven code does. It is in the boot class path, so that every class finds it.
 * It never throws into the traced code and never calls it: while it works, busy keeps out what it may touch.
 */
public final class Rt {
    static final Set<String> ours = ConcurrentHashMap.newKeySet();
    static volatile boolean on;
    static Pattern redact;
    static Path out;
    static Runnable program;

    /** What Rt knows of a function. Read without a lock, so nothing but ran ever changes. */
    private static final class Fn {
        String cls, method, desc, file; int id, line, end, first; volatile boolean ran; boolean result, lambda, resumes, ctor, recv, secret, inlined; boolean[] hide; int[][] smap, spans;
        final AtomicInteger kept = new AtomicInteger(), tops = new AtomicInteger(); // the last: from outside
    }
    /** How many calls of one function are recorded in each call from outside, which a test is. Later ones are only counted, and so is all that they call. */
    static int CALLS = 1000;
    private static final AtomicInteger[] NONE = {};
    /** The first call from outside, with how many calls of each function are recorded in it. */
    private static final class Root {
        private AtomicInteger[] kept = NONE;
        synchronized AtomicInteger of(int fn) {
            if (fn >= kept.length) kept = java.util.Arrays.copyOf(kept, Math.max(fn + 1, kept.length * 2));
            return kept[fn] == null ? kept[fn] = new AtomicInteger() : kept[fn];
        }
    }
    private static volatile Fn[] fns = new Fn[256];

    static synchronized void register(Weaver.Fn w, int[][] smap) {
        Fn f = new Fn();
        f.cls = w.cls.replace('/', '.'); f.method = w.method; f.desc = w.desc; f.file = w.file; f.line = w.line; f.end = w.end; f.smap = smap; f.spans = w.spans.toArray(new int[0][]);
        f.id = w.id; f.recv = w.recv; f.inlined = w.inlined; f.secret = w.secret; f.first = w.segs.get(0).id;
        f.result = w.result; f.lambda = w.lambda; f.resumes = w.resumes; f.ctor = w.ctor;
        f.hide = new boolean[w.params.size()];
        for (int i = 0; i < f.hide.length; i++) f.hide[i] = w.secret && !(w.recv && i == 0) || hide(w.params.get(i));
        Fn[] a = fns;
        if (w.id < a.length && a[w.id] != null) { f.ran = a[w.id].ran; f.kept.set(a[w.id].kept.get()); f.tops.set(a[w.id].tops.get()); }
        if (w.id >= a.length) a = java.util.Arrays.copyOf(a, Math.max(w.id + 1, a.length * 2));
        a[w.id] = f;
        fns = a;
    }

    static boolean ran(int id) { return fns[id].ran; }

    /** Segments that ran in calls that aren't recorded. */
    private static final java.util.BitSet silent = new java.util.BitSet();
    static String silent() { synchronized (silent) { return silent.toString().replace('{', '[').replace('}', ']'); } }
    private static void silent(int seg) { synchronized (silent) { silent.set(seg); } }

    /** hide tells whether a name is to be redacted, or a part of a dotted one. A key may have its quotes. */
    static boolean hide(String n) {
        if (redact == null || n == null) return false;
        if (n.length() > 1 && n.charAt(0) == '"') n = n.substring(1, n.length() - 1);
        if (redact.matcher(n).find()) return true;
        for (String p : n.split("\\.")) if (redact.matcher(p).find()) return true;
        return false;
    }

    private static final class Frame {
        int id; Fn fn; Object[] args; String in; Object key; // key is the continuation a suspend function was called with, or the coroutine itself
        int last, site, threw, was, tok, out, hang; // lines, the tok of the current suspension, the one that the log has it suspended as, or 0, and one for what is called meanwhile
        Throwable thrown, caught; // the latter at line was
        int most; // how long its values may be
        State now; // the thread it runs on, or null
        List<Late> late; // where it hasn't left yet, though it went on elsewhere
        boolean parked, resumed, task, quiet, hush; // quiet: not recorded, hush: what it throws is redacted
        Root root; Frame owner; // the closest recorded call that made it, or itself
        int kind; String via; // for others: the line at which the owner itself made it, or below 0 the function that did
        long q; boolean ended; Map<Long, Integer> rest; // for recorded calls: the event it started with, and what it made that is only counted
        long[] did = new long[1]; byte[] level = new byte[2]; boolean fresh; // segments of this round, the loop that has another one, and whether the last one was new
    }
    /** Late is a thread that is still leaving a call, which another one was faster to resume. */
    private static final class Late { final State on; final int tok; int line; boolean told; /* the log has that it went on */ Late(State on, int tok, int line) { this.on = on; this.tok = tok; this.line = line; } }
    private static final Set<Frame> behind = ConcurrentHashMap.newKeySet(); // those with such threads
    private static final class Ctx { boolean doubt; /* whether tok can be of something else */ int tok; /* below 0: started by a call that isn't recorded */ Frame creator; final ArrayList<Frame> stack = new ArrayList<>(); Frame top() { return stack.isEmpty() ? null : stack.get(stack.size() - 1); } }
    private static final class State { boolean busy; int g; long read = -1; /* what the log had when the values of the next event were read */ final ArrayDeque<Ctx> ctx = new ArrayDeque<>(); }

    private static final ThreadLocal<State> STATE = new ThreadLocal<>();
    private static int threads, toks;
    private static synchronized int nextTok() { return ++toks; }

    private static State state() {
        State s = STATE.get();
        if (s == null) {
            s = new State();
            synchronized (Rt.class) { s.g = ++threads; }
            Ctx c = new Ctx();
            Spawn w = spawns.get(Thread.currentThread());
            if (w != null) { c.tok = w.tok; c.creator = w.of; c.doubt = w.doubt; }
            s.ctx.push(c);
            STATE.set(s);
        }
        return s;
    }

    // ---- where parallel work was started

    private static final class Spawn { final int tok; final Frame by, of; final boolean doubt; Spawn(int tok, Frame by, Frame of, boolean doubt) { this.tok = tok; this.by = by; this.of = of; this.doubt = doubt; } } // by is only there if it was the call at the top
    private static final class Key extends WeakReference<Object> {
        final int hash;
        Key(Object o, ReferenceQueue<Object> q) { super(o, q); hash = System.identityHashCode(o); }
        @Override public int hashCode() { return hash; }
        @Override public boolean equals(Object o) { return o == this || o instanceof Key && get() != null && ((Key) o).get() == get(); }
    }
    private static final class Spawns {
        private final Map<Key, Spawn> map = new HashMap<>();
        private final ReferenceQueue<Object> gone = new ReferenceQueue<>();
        synchronized void put(Object o, Spawn s) {
            for (Object k; (k = gone.poll()) != null; ) map.remove(k);
            Key k = new Key(o, gone);
            map.remove(k);
            map.put(k, s);
        }
        synchronized Spawn get(Object o) { return o == null || map.isEmpty() ? null : map.get(new Key(o, null)); }
    }
    private static final Spawns spawns = new Spawns();

    /** What functions that are to be redacted threw, and what they call. Its text is hidden wherever it goes. */
    private static final Spawns hushed = new Spawns();
    private static void hush(Throwable t) { for (int i = 0; t != null && i < 20; t = cause(t), i++) hushed.put(t, HUSH); }
    static boolean hushed(Throwable t) {
        if (redact != null) for (int i = 0; t != null && i < 20; t = cause(t), i++) if (hushed.get(t) != null) return true;
        return false;
    }
    private static final Spawn HUSH = new Spawn(0, null, null, false);
    private static Throwable cause(Throwable t) { Object c = field(t, "cause"); return c instanceof Throwable && c != t ? (Throwable) c : null; }

    /** spawn is called where a task is made: a thread, what an executor gets, a coroutine. */
    public static void spawn(Object task) {
        if (!on || task == null) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Ctx c = s.ctx.peek();
            Frame top = c.top();
            boolean doubt = task instanceof Thread && !single((Thread) task);
            if (top == null) { if (c.tok != 0) spawns.put(task, new Spawn(c.tok, null, c.creator, doubt || c.doubt)); return; }
            if (top.quiet) { spawns.put(task, new Spawn(-1, top, top, doubt)); return; }
            goesOn(top);
            int line = new Walk(top, false).line;
            if (line == 0) line = top.last > 0 ? top.last : top.fn.line;
            int tok = nextTok();
            emit(s, top, "g", line, ",\"tok\":" + tok);
            spawns.put(task, new Spawn(tok, top, top, doubt));
        } catch (Throwable t) { fault(t); } finally { s.busy = false; }
    }

    /** single tells whether a thread only runs what it was started for. One of a library, such as a pool's or a timer's, goes on to what others give it. */
    private static boolean single(Thread t) {
        String c = t.getClass().getName();
        if (c.equals("java.lang.VirtualThread") || c.startsWith("java.lang.ThreadBuilders$Bound") || c.startsWith("kotlin.concurrent.ThreadsKt$thread$")) return true;
        if (!c.equals("java.lang.Thread")) return ours(c);
        Object h = field(t, "holder"), r = field(h == null ? t : h, h == null ? "target" : "task");
        return r != null && (r.getClass() == java.util.concurrent.FutureTask.class || ours(r.getClass().getName()));
    }
    private static boolean ours(String c) {
        int i = c.indexOf("$$"); // a lambda's
        return ours.contains(i < 0 ? c : c.substring(0, i));
    }

    /** made is called for each task of a ForkJoinPool. The project's own start where they are forked. */
    public static void made(Object task) { if (on && Dump.jdk(task.getClass())) spawn(task); }

    /** begin and end are around the run of a task. */
    public static void begin(Object task) {
        if (!on) return;
        State s = state();
        if (s.busy) return;
        Ctx c = s.ctx.peek();
        Spawn w = spawns.get(task);
        if (w != null ? w.by == null || w.by != c.top() : c.stack.isEmpty()) {
            c = new Ctx();
            if (w != null) { c.tok = w.tok; c.creator = w.of; c.doubt = w.doubt; }
        }
        s.ctx.push(c);
    }
    public static void end() {
        if (!on) return;
        State s = state();
        if (!s.busy && s.ctx.size() > 1) s.ctx.pop();
    }
    /** next is begin for a pool's thread, which has no end. */
    public static void next(Object task) {
        if (!on) return;
        State s = state();
        if (s.busy) return;
        s.ctx.clear();
        Ctx c = new Ctx();
        Spawn w = spawns.get(task);
        if (w != null) { c.tok = w.tok; c.creator = w.of; c.doubt = w.doubt; }
        s.ctx.push(c);
    }

    // ---- calls

    private static final StackWalker WALKER = StackWalker.getInstance(), DEEP = StackWalker.getInstance(StackWalker.Option.SHOW_REFLECT_FRAMES);

    /** Walk finds the line at which the open call at the top is, and the library function in between. */
    private static final class Walk {
        int line; String via; boolean dispatched;

        Walk(Frame top, boolean callee) {
            WALKER.walk(s -> {
                boolean skip = callee, direct = false;
                int n = 0;
                for (java.util.Iterator<StackWalker.StackFrame> it = s.iterator(); it.hasNext() && n < 1000; n++) {
                    StackWalker.StackFrame f = it.next();
                    String c = f.getClassName();
                    if (c.startsWith("codetrace.jvm.")) continue;
                    if (skip) { skip = false; continue; }
                    if (top != null && c.equals(top.fn.cls) && f.getMethodName().equals(top.fn.method) && f.getDescriptor().equals(top.fn.desc)) { line = effective(top.fn, f.getLineNumber()); return null; }
                    if (c.equals("kotlinx.coroutines.DispatchedTask")) dispatched = true;
                    if (via == null && !direct) {
                        if (ours.contains(c)) direct = true;
                        else if (!plumbing(c)) via = shorten(c, f.getMethodName());
                    }
                }
                return null;
            });
        }
    }
    /** ofTest tells whether a framework for tests called what e is for: by reflection, which nothing recorded can make it do. */
    private static boolean ofTest() {
        return DEEP.walk(s -> {
            boolean skip = true, reflects = false;
            for (java.util.Iterator<StackWalker.StackFrame> it = s.iterator(); it.hasNext(); ) {
                String c = it.next().getClassName();
                if (c.startsWith("codetrace.jvm.")) continue;
                if (skip) { skip = false; continue; }
                if (c.startsWith("java.lang.reflect.") || c.startsWith("jdk.internal.") || c.startsWith("java.lang.invoke.")) { reflects = true; continue; }
                return reflects && (c.startsWith("org.junit.") || c.startsWith("org.testng."));
            }
            return false;
        });
    }
    private static boolean plumbing(String c) {
        return c.startsWith("java.lang.reflect.") || c.startsWith("jdk.internal.") || c.startsWith("java.lang.invoke.") || c.startsWith("kotlin.coroutines.") || c.startsWith("kotlinx.coroutines.internal.")
            || c.startsWith("kotlinx.coroutines.intrinsics.") || c.startsWith("kotlinx.coroutines.Dispatched") || c.contains("$$");
    }
    private static String shorten(String c, String m) {
        c = c.substring(c.lastIndexOf('.') + 1);
        int i = c.indexOf("__");
        if (i > 0) c = c.substring(0, i);
        return c.endsWith("Kt") ? m : c.replaceAll("\\$\\d+", "").replace('$', '.') + "." + (m.equals("<init>") ? "new" : m);
    }
    private static int effective(Fn f, int line) {
        for (int[] r : f.smap) if (line >= r[0] && line < r[1]) { line = r[2]; break; }
        return line >= f.line && line <= f.end ? line : 0;
    }

    /** Suspend functions and coroutines that haven't ended, by key. */
    private static final Map<Object, List<Frame>> waiting = new IdentityHashMap<>();

    private static Frame waits(Fn fn, Object key) {
        synchronized (waiting) {
            List<Frame> l = waiting.get(key);
            if (l != null) for (int i = l.size() - 1; i >= 0; i--) if (l.get(i).fn == fn) return l.get(i);
        }
        return null;
    }

    /** awaiting is the closest suspended or open call that what was given this continuation goes back to. */
    private static Frame awaiting(Object own, Object k) {
        for (int n = 0; n < 50 && k != null; n++) {
            synchronized (waiting) {
                List<Frame> l = waiting.get(k);
                if (l != null) for (int i = l.size() - 1; i >= 0; i--) {
                    Frame f = l.get(i);
                    if (f.fn.lambda || own != null && own.getClass().getName().startsWith(f.fn.cls + "$" + f.fn.method + "$")) return f;
                }
            }
            Object next = field(k, "completion");
            if (next == null) next = field(k, "uCont"); // a scope's
            own = k;
            k = next;
        }
        return null;
    }

    private static int probe(int n) { return n == 0 ? 0 : probe(n - 1) + 1; }

    public static Object e(int id, Object[] args, Object cont, Object result) {
        if (!on) return null;
        State s = state();
        if (s.busy) return null;
        probe(600); // where the stack is nearly full, the call overflows it here and not in the middle of our work
        s.busy = true;
        try {
            Fn fn = fns[id];
            Ctx c = s.ctx.peek();
            if (cont != null) {
                int label = 0;
                if (fn.lambda) label = number(cont, "label");
                else if (fn.resumes && cont.getClass().getName().startsWith(fn.cls + "$") && number(cont, "label") < 0) { label = 1; result = field(cont, "result"); }
                if (label != 0) {
                    Frame f = waits(fn, fn.lambda ? cont : field(cont, "completion"));
                    if (f != null) {
                        tails(s, c, cont, result);
                        resume(s, c, f);
                        return f;
                    }
                }
            }
            if (args == null) return null;
            Frame top = c.top(), f = new Frame();
            f.id = id; f.fn = fn; f.args = args; f.now = s;
            if (!fn.ran) fn.ran = true;
            Walk w = top == null && !fn.lambda || top != null && top.quiet && cont == null ? null : new Walk(top, true);
            int tok = top == null ? c.tok : 0;
            boolean doubt = tok != 0 && c.doubt;
            Frame by = tok != 0 ? c.creator : top;
            if (fn.lambda) {
                Spawn p = spawns.get(cont);
                if (p != null && p.tok != 0 && p.by != top && w.dispatched) { tok = p.tok; by = p.of; doubt = p.doubt; }
            }
            Frame up = cont == null || tok != 0 ? null : awaiting(fn.lambda ? cont : null, fn.lambda ? field(cont, "completion") : cont);
            if (up != null && up.parked && up.hang != 0 && up != top) { tok = up.hang; by = up; doubt = false; } // an event loop runs it inside of another call
            f.hush = fn.secret || by != null && by.hush || up != null && up.hush;
            f.root = by != null ? by.root : new Root();
            AtomicInteger kept = by != null ? f.root.of(id) : fn.tops;
            f.quiet = tok < 0 || by != null && by.quiet || kept.incrementAndGet() > CALLS || size > LIMIT / 4 && fn.kept.get() >= CALLS;
            f.owner = !f.quiet ? f : by == null ? null : by.owner;
            if (f.quiet) {
                silent(fn.first);
                f.task = tok != 0;
                boolean direct = by != null && !by.quiet && !f.task;
                if (direct) { f.site = w.line == 0 && top.fn.inlined ? top.fn.end : w.line; if (f.site > 0) at(s, top, f.site); goesOn(top); f.via = w.via; }
                f.kind = direct ? f.site : by == null || !by.quiet ? 0 : -1 - by.id;
                count(s, f);
                if (cont != null) { f.key = cont; f.tok = nextTok(); synchronized (waiting) { waiting.computeIfAbsent(cont, k -> new ArrayList<>()).add(f); } }
                c.stack.add(f);
                return f;
            }
            fn.kept.incrementAndGet();
            if (by == null) f.root.of(id).incrementAndGet(); // it is one of those in it as well
            StringBuilder b = new StringBuilder();
            s.read = seq;
            values(b, "in", args, fn.hide, fn, f.most = most());
            f.in = b.toString();
            if (tok > 0) { b.append(",\"tok\":").append(tok); if (doubt) b.append(",\"back\":true"); f.task = true; }
            else if (top != null) {
                goesOn(top);
                if (w.line == 0 && top.fn.inlined) w.line = top.fn.end; // the library's part, with what the lambda came to
                f.site = w.line;
                if (w.line > 0) { at(s, top, w.line); b.append(",\"cs\":["); text(b, top.fn.file + ":" + w.line); b.append(']'); }
                if (w.via != null) { b.append(",\"via\":"); Dump.quote(b, w.via); }
            } else if (up == null && cont == null && ofTest()) b.append(",\"own\":true");
            if (cont != null) {
                f.key = cont;
                f.tok = nextTok();
                synchronized (waiting) { waiting.computeIfAbsent(cont, k -> new ArrayList<>()).add(f); }
            }
            c.stack.add(f);
            f.q = emit(s, f, "e", id, b);
            return f;
        } catch (Throwable t) { fault(t); return null; } finally { s.busy = false; }
    }

    private static final Frame OUTSIDE = new Frame();
    private static final Set<Frame> dirty = ConcurrentHashMap.newKeySet(); // those with calls to log
    /** count counts a call that isn't recorded, with the closest recorded one that made it. They are logged before the next event of that. */
    private static void count(State s, Frame f) {
        Frame o = f.owner == null ? OUTSIDE : f.owner;
        long k = (long) f.id << 32 | f.kind & 0xffffffffL;
        synchronized (o) {
            if (o.rest == null) { o.rest = new java.util.LinkedHashMap<>(); dirty.add(o); }
            o.rest.merge(k, 1, Integer::sum);
            if (o.ended) rest(s, o);
        }
    }
    private static void rest(State s, Frame o) {
        if (o.rest == null) return;
        synchronized (o) {
            Map<Long, Integer> l = o.rest;
            if (l == null) return;
            o.rest = null; dirty.remove(o);
            for (Map.Entry<Long, Integer> e : l.entrySet()) rest(s, o, e.getKey(), e.getValue());
        }
    }
    private static void rest(State s, Frame o, long k, int n) {
        int by = (int) k;
        Fn fn = fns[(int) (k >> 32)];
        log(",\"g\":" + s.g + ",\"k\":\"o\",\"id\":" + fn.id + ",\"of\":" + o.q + ",\"count\":" + n + (by < 0 ? ",\"by\":" + (-1 - by) : by > 0 ? ",\"cs\":[" + quoted(o.fn.file + ":" + by) + "]" : "") + "}\n");
    }

    /** resumed is e for a function whose call only starts later in the code: it finds the one that goes on here. */
    public static Object resumed(int id, Object cont) { return on && cont != null ? e(id, null, cont, null) : null; }
    /** e where the call starts, unless it only goes on. */
    public static Object e(Object frame, int id, Object[] args, Object cont) { return frame != null ? frame : e(id, args, cont, null); }

    private static void resume(State s, Ctx c, Frame f) {
        synchronized (f) {
            Late l = null;
            if (!f.parked) { // the other thread hasn't yet logged that it suspended, and can be late for more than one round
                l = new Late(f.now, f.tok, f.last);
                if (f.late == null) f.late = new ArrayList<>();
                f.late.add(l);
                behind.add(f);
            }
            f.parked = false;
            f.resumed = true;
            f.now = s;
            boolean told = emit(s, f, "r", f.id, ",\"tok\":" + f.tok) > 0;
            if (l != null) l.told = told; else if (told) f.out = 0;
            f.tok = nextTok();
        }
        c.stack.add(f);
    }

    /** late is what a thread that leaves a call has missed, or null if the call is still its own. */
    private static Late late(State s, Frame f) {
        if (f.now != s && f.late != null) for (int i = f.late.size() - 1; i >= 0; i--) if (f.late.get(i).on == s) return f.late.get(i);
        return null;
    }

    /** at notes the last line that a call is known to have got to on this thread. */
    private static void at(State s, Frame f, int line) {
        if (f.key == null) { f.last = line; return; }
        synchronized (f) {
            Late l = late(s, f);
            if (l != null) l.line = line; else f.last = line;
        }
    }

    /** tails ends the calls that handed their continuation on, as return foo() does. Nothing resumes them. */
    private static void tails(State s, Ctx c, Object key, Object result) {
        List<Frame> l;
        synchronized (waiting) {
            List<Frame> w = waiting.get(key);
            if (w == null) return;
            l = new ArrayList<>();
            for (int i = w.size() - 1; i >= 0; i--) if (!w.get(i).fn.lambda && (w.get(i).parked || w.get(i).now != null)) l.add(w.get(i)); // the latter is still leaving
        }
        Throwable t = result != null && result.getClass().getName().equals("kotlin.Result$Failure") ? (Throwable) field(result, "exception") : null;
        for (Frame f : l) {
            resume(s, c, f);
            if (t != null) threw(s, c, f, t, 0); else returned(s, c, f, result, true);
        }
    }

    private static void done(Frame f) {
        if (f.key == null) return;
        synchronized (waiting) {
            List<Frame> l = waiting.get(f.key);
            if (l != null) { l.remove(f); if (l.isEmpty()) waiting.remove(f.key); }
        }
    }

    /** settle drops calls above f that never returned: constructors that failed before their object existed. */
    private static boolean settle(State s, Ctx c, Frame f) {
        int i = c.stack.lastIndexOf(f);
        if (i < 0) return false;
        while (c.stack.size() > i + 1) {
            Frame x = c.stack.remove(c.stack.size() - 1);
            emit(s, x, "p", x.id, x.last > 0 ? ",\"cs\":[" + quoted(x.fn.file + ":" + x.last) + "]" : "");
            f.threw = x.site;
            done(x);
        }
        return true;
    }

    /** goesOn notes that what left another call was caught by something that isn't recorded, so this one goes on. */
    private static void goesOn(Frame f) { f.threw = 0; f.thrown = null; }

    public static void x(Object frame) { x(null, frame, 0); }
    /** x: a call returned, or suspended at a line. */
    public static void x(Object value, Object frame, int line) {
        if (frame == null || !on) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Ctx c = s.ctx.peek();
            Frame f = (Frame) frame;
            if (!settle(s, c, f)) return;
            if (f.key != null && value instanceof Enum && value.getClass().getName().equals("kotlin.coroutines.intrinsics.CoroutineSingletons") && ((Enum<?>) value).name().equals("COROUTINE_SUSPENDED")) {
                synchronized (f) {
                    Late l = late(s, f);
                    if (l != null) { if (line <= 0) line = l.line; } // the rest is of the thread that has it now
                    else {
                        if (line > 0) f.last = line; else line = f.last;
                        if (f.quiet) f.hang = -1;
                        else if ((f.fn.resumes || f.fn.lambda) && line > 0) emit(s, f, "g", line, ",\"tok\":" + (f.hang = nextTok()));
                        f.parked = true;
                        f.now = null;
                    }
                    c.stack.remove(c.stack.size() - 1);
                    boolean told = emit(s, f, "s", f.id, ",\"tok\":" + (l != null ? l.tok : f.tok) + (line > 0 ? ",\"cs\":[" + quoted(f.fn.file + ":" + line) + "]" : "")) > 0;
                    if (l == null) { if (told) f.out = f.tok; }
                    else if (told || f.quiet) { f.late.remove(l); if (f.late.isEmpty()) behind.remove(f); }
                }
                return;
            }
            goesOn(f);
            returned(s, c, f, value, f.fn.result);
            if (f.resumed && f.key != null && !f.fn.lambda) tails(s, c, f.key, value);
        } catch (Throwable t) { fault(t); } finally { s.busy = false; }
    }

    private static void returned(State s, Ctx c, Frame f, Object value, boolean result) {
        c.stack.remove(f);
        gone(f);
        done(f);
        if (f.quiet) { if (c.stack.isEmpty()) flush(); return; }
        StringBuilder b = new StringBuilder();
        s.read = seq;
        if (result && !(value != null && value.getClass().getName().equals("kotlin.Unit"))) values(b, "out", new Object[]{value}, new boolean[]{f.fn.secret}, f.fn, most());
        after(b, f);
        emit(s, f, "x", f.id, b);
        if (c.stack.isEmpty()) flush();
    }

    /** p: an exception left a call at a line. It is 0 if Kotlin doesn't tell, and below that if the compiler only passed on what was caught. */
    public static void p(Throwable t, Object frame, int line) {
        if (frame == null || !on) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Ctx c = s.ctx.peek();
            Frame f = (Frame) frame;
            if (!settle(s, c, f)) return;
            threw(s, c, f, t, line);
            if (f.resumed && f.key != null && !f.fn.lambda) tails(s, c, f.key, failure(t));
        } catch (Throwable x) { fault(x); } finally { s.busy = false; }
    }

    private static Object failure(Throwable t) {
        try {
            Class<?> k = Class.forName("kotlin.Result$Failure", false, ClassLoader.getSystemClassLoader());
            return k.getConstructor(Throwable.class).newInstance(t);
        } catch (ReflectiveOperationException e) { return null; }
    }

    private static void gone(Frame f) { synchronized (f) { f.now = null; } }

    private static void threw(State s, Ctx c, Frame f, Throwable t, int line) {
        c.stack.remove(f);
        gone(f);
        done(f);
        if (line < 0 && f.caught == t) line = f.was;
        if (line <= 0) line = f.thrown == t && f.threw > 0 ? f.threw : f.last;
        int[] span = line >> 16 > 0 ? f.fn.spans[(line >> 16) - 1] : null; // see Weaver.place
        line &= 0xffff;
        if (span != null && span[1] > span[0] && !f.quiet) emit(s, f, "j", span[0], ",\"to\":-1");
        StringBuilder b = new StringBuilder();
        if (!f.quiet) { s.read = seq; after(b, f); }
        if (span != null && span[1] != line) b.append(",\"last\":").append(span[1]);
        if (line > 0) b.append(",\"cs\":[").append(quoted(f.fn.file + ":" + line)).append(']');
        b.append(",\"out\":[");
        if (f.hush && redact != null) hush(t);
        text(b, Dump.text(t));
        b.append(']');
        emit(s, f, "p", f.id, b);
        Frame up = c.top();
        if (up != null && !f.task && !f.resumed && (!f.quiet || up == f.owner)) {
            up.threw = f.site > 0 ? f.site : up.last; up.thrown = t;
        }
        if (up == null) flush();
    }

    /** b: a segment starts. */
    public static void b(Object frame, int seg) {
        if (frame == null || !on) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Frame f = (Frame) frame;
            if (!settle(s, s.ctx.peek(), f)) return;
            if (f.quiet) { silent(seg); return; }
            goesOn(f);
            emit(s, f, "b", seg, "");
        } catch (Throwable t) { fault(t); } finally { s.busy = false; }
    }

    /** b with a bit: the segment starts, unless it has in this round. */
    public static void b(Object frame, int seg, int bit) {
        if (frame == null || !on) return;
        Frame f = (Frame) frame;
        if (f.did.length <= bit / 64) f.did = java.util.Arrays.copyOf(f.did, bit / 64 + 1);
        f.fresh = (f.did[bit / 64] & 1L << bit % 64) == 0;
        f.did[bit / 64] |= 1L << bit % 64;
        if (f.fresh) b(frame, seg);
    }
    /** past: a segment starts if a jump is taken: it leads past a break, right to where that goes. */
    public static void past(int a, int b, Object frame, int op, int seg, int bit) {
        int c = Integer.compare(a, b), k = op >= 159 ? op - 159 : op - 153; // ==, !=, <, >=, >, <=, and goto
        if (k == 8 || (k == 0 ? c == 0 : k == 1 ? c != 0 : k == 2 ? c < 0 : k == 3 ? c >= 0 : k == 4 ? c > 0 : c <= 0)) if (bit < 0) b(frame, seg); else b(frame, seg, bit);
    }
    public static void past(Object a, Object frame, int op, int seg, int bit) { if (a == null == (op == 198)) if (bit < 0) b(frame, seg); else b(frame, seg, bit); }

    /** again: a loop has another round, or starts. Where loops share their first instruction, level is its place among them, from the outside in. */
    public static void again(Object frame, int word, long mask, int level) {
        if (frame == null) return;
        Frame f = (Frame) frame;
        if (f.did.length > word && (level < 0 || level >> 8 >= f.level.length || f.level[level >> 8] <= (level & 255))) f.did[word] &= ~mask;
    }
    /** level tells which of them it is, before the jump. */
    public static void level(Object frame, int level) { 
        if (frame == null) return;
        Frame f = (Frame) frame;
        if (f.level.length <= level >> 8) f.level = java.util.Arrays.copyOf(f.level, (level >> 8) + 2);
        f.level[level >> 8] = (byte) level;
    }
    /** w is v for the variable of a loop, if its round is new. */
    public static void w(Object frame, int line, String name, Object value) { if (frame != null && ((Frame) frame).fresh) v(frame, line, name, value); }

    /** c: the code itself catches, at a line, what left another one. Its segment follows. */
    public static void c(Throwable caught, Object frame, int line, int from) {
        if (frame == null || !on) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Frame f = (Frame) frame;
            if (!settle(s, s.ctx.peek(), f)) return;
            int threw = f.threw;
            if (from >= 0 || f.caught != caught) { f.caught = caught; f.was = from > 0 ? from : threw > 0 ? threw : f.last; }
            goesOn(f);
            int[] span = f.was >> 16 > 0 ? f.fn.spans[(f.was >> 16) - 1] : null;
            if (f.was > 0 && (line > 0 || threw > 0)) {
                if (span != null && span[1] > span[0]) emit(s, f, "j", span[0], ",\"to\":-1");
                emit(s, f, "j", span == null ? f.was : span[1], line > 0 ? ",\"to\":" + line : "");
            }
            if (line > 0) at(s, f, line);
        } catch (Throwable t) { fault(t); } finally { s.busy = false; }
    }

    public static void v(Object frame, int line, String name, Object value) {
        if (frame == null || !on) return;
        State s = state();
        if (s.busy) return;
        s.busy = true;
        try {
            Frame f = (Frame) frame;
            if (!settle(s, s.ctx.peek(), f)) return;
            if (f.quiet) return;
            goesOn(f);
            at(s, f, line);
            StringBuilder b = new StringBuilder(",\"n\":[");
            s.read = seq;
            Dump.quote(b, name);
            b.append(']');
            values(b, "in", new Object[]{value}, new boolean[]{f.fn.secret || hide(name)}, f.fn, most());
            emit(s, f, "v", line, b);
        } catch (Throwable t) { fault(t); } finally { s.busy = false; }
    }

    // ---- fields of a continuation

    static Object field(Object o, String name) {
        for (Class<?> c = o.getClass(); c != null; c = c.getSuperclass()) {
            try {
                Field f = c.getDeclaredField(name);
                f.setAccessible(true);
                return f.get(o);
            } catch (NoSuchFieldException e) { /* above */ } catch (Exception e) { return null; }
        }
        return null;
    }
    private static int number(Object o, String name) { Object v = field(o, name); return v instanceof Integer ? (Integer) v : 0; }

    // ---- the log

    private static void values(StringBuilder b, String k, Object[] v, boolean[] hide, Fn fn, int most) {
        if (v.length == 0) return;
        b.append(",\"").append(k).append("\":[");
        for (int i = 0; i < v.length; i++) {
            if (i > 0) b.append(',');
            text(b, hide != null && hide[i] ? Dump.REDACTED : Dump.text(v[i], i == 0 && fn.recv && hide == fn.hide, most));
        }
        b.append(']');
    }
    /** after logs the parameters again if something about them changed. */
    private static void after(StringBuilder b, Frame f) {
        StringBuilder x = new StringBuilder();
        values(x, "in", f.args, f.fn.hide, f.fn, f.most);
        if (!f.in.contentEquals(x)) b.append(x);
    }

    /** Long texts are logged once, as t, and stand as a number after that. They are known by a hash of 128 bits. */
    private static final HashMap<List<Long>, Integer> texts = new HashMap<>();
    private static long written; // all texts as often as they are used, which is what they take in the trace
    static boolean shortened() { return written > MUCH; }
    private static final long MUCH = 40L << 20;
    private static int most() { return written < MUCH ? 0 : written < 2 * MUCH ? 300 : 60; }

    private static void text(StringBuilder b, String s) {
        if (s.length() < 24) { Dump.quote(b, s); return; }
        written += s.length(); // a race costs little
        long x = s.length(), y = 7;
        for (int i = 0; i < s.length(); i++) { char c = s.charAt(i); x = (x ^ c) * 0x100000001b3L; y = (y + c) * 0x9E3779B97F4A7C15L; y ^= y >>> 29; }
        List<Long> k = List.of(x, y);
        synchronized (LOG) {
            Integer id = texts.get(k);
            if (id == null) {
                texts.put(k, id = texts.size() + 1);
                StringBuilder t = new StringBuilder(",\"k\":\"t\",\"id\":").append(id).append(",\"in\":[");
                Dump.quote(t, s);
                log(t.append("]}\n"));
            }
            b.append(id);
        }
    }
    private static String quoted(String s) { StringBuilder b = new StringBuilder(); Dump.quote(b, s); return b.toString(); }

    private static final Object LOG = new Object();
    private static final ByteArrayOutputStream buffer = new ByteArrayOutputStream();
    private static OutputStream file;
    private static volatile long seq;
    static int faults;
    private static long size;
    private static boolean noted; // the log has that objects have no number any more
    private static final long LIMIT = 500L << 20;

    private static long emit(State s, Frame f, String k, int id, CharSequence more) {
        if (f.quiet) { s.read = -1; return 0; }
        rest(s, f);
        if (k.equals("x") || k.equals("p") || k.equals("d")) f.ended = true;
        long read = s.read;
        s.read = -1;
        return log(",\"g\":" + s.g + ",\"k\":\"" + k + "\",\"id\":" + id + more, read);
    }
    private static long log(CharSequence line) { return log(line.subSequence(0, line.length() - 2), -1); }
    /** read is what the log had when the values were read. What came since may have changed them. */
    private static long log(CharSequence line, long read) {
        byte[] b = line.toString().getBytes(StandardCharsets.UTF_8);
        synchronized (LOG) {
            if (finished && Thread.currentThread() != closer) return 0; // what else the log says is up to finish
            if (Things.full > 0 && !noted) { noted = true; log(",\"g\":0,\"k\":\"u\",\"id\":" + Things.full, -1); } // before the first value that lacks a number
            byte[] q = ("{\"q\":" + ++seq).getBytes(StandardCharsets.US_ASCII);
            buffer.write(q, 0, q.length);
            buffer.write(b, 0, b.length);
            byte[] end = (read >= 0 && seq - 1 > read ? ",\"lag\":" + (seq - 1 - read) + "}\n" : "}\n").getBytes(StandardCharsets.US_ASCII);
            buffer.write(end, 0, end.length);
            if ((size += q.length + b.length + end.length) > LIMIT) on = false; // codetrace says what filled it
            if (buffer.size() > 1 << 16) flush();
            return seq;
        }
    }
    private static void flush() {
        synchronized (LOG) {
            try {
                if (file == null) file = new FileOutputStream(out.resolve(name() + ".events").toFile());
                buffer.writeTo(file);
                buffer.reset();
            } catch (IOException e) { on = false; System.err.println("codetrace: " + e); }
        }
    }
    private static final long BEGAN = System.currentTimeMillis();
    /** The names of logs sort by when their process started. */
    static String name() { return BEGAN + "-" + ProcessHandle.current().pid(); }

    static void fault(Throwable t) {
        try {
            synchronized (LOG) { if (faults++ > 3) return; }
            System.err.println("codetrace: a problem in the recorder, not in your code:");
            t.printStackTrace();
        } catch (Throwable x) { /* no stack left for it */ }
    }

    /** stuck tells whether the caller of a function without a state machine still waits for it. */
    private static boolean stuck(Frame f, List<Frame> all) {
        for (Frame c : all) if (c.parked && (c.fn.lambda && c.key == f.key || c.fn.resumes && c.key == field(f.key, "completion"))) return true;
        return false;
    }

    private static boolean finished;
    private static Thread closer;

    /** finish closes the log when the process ends. */
    public static void finish() {
        synchronized (LOG) {
            if (finished) return;
            finished = true;
            closer = Thread.currentThread();
            on = false;
        }
        State s = state();
        s.busy = true;
        for (Frame f : behind) synchronized (f) { // threads that never got to say that they left a call, which went on
            for (Late x : f.late) if (x.told && x.on != null) log(",\"g\":" + x.on.g + ",\"k\":\"s\",\"id\":" + f.id + ",\"tok\":" + x.tok + ",\"of\":" + f.q + "}\n");
        }
        List<Frame> l = new ArrayList<>();
        synchronized (waiting) { for (List<Frame> x : waiting.values()) l.addAll(x); }
        l.sort((a, b) -> b.tok - a.tok);
        for (Frame f : l) if (f.out > 0) {
            if (f.fn.resumes || f.fn.lambda || stuck(f, l)) emit(s, f, "d", f.id, ",\"tok\":" + f.out);
            else { emit(s, f, "r", f.id, ",\"tok\":" + f.out); emit(s, f, "x", f.id, ""); }
        }
        for (Frame f : new ArrayList<>(dirty)) rest(s, f);
        if (seq == 0) { out.resolve(name() + ".pid").toFile().delete(); return; }
        flush();
        try { file.close(); } catch (IOException e) { /* the reader will tell */ }
        program.run();
    }
}
