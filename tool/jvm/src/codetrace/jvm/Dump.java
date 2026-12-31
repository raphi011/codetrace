package codetrace.jvm;

import java.lang.reflect.Array;
import java.lang.reflect.Field;
import java.lang.reflect.Modifier;
import java.lang.reflect.Proxy;
import java.math.BigDecimal;
import java.math.BigInteger;
import java.nio.ByteOrder;
import java.nio.charset.StandardCharsets;
import java.util.ArrayList;
import java.util.Collection;
import java.util.HashMap;
import java.util.HashSet;
import java.util.IdentityHashMap;
import java.util.Iterator;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Set;
import java.util.UUID;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;

/** Dump prints values from their fields. Only methods of the JDK's and Kotlin's own classes are called. */
final class Dump {
    static final String REDACTED = "‹redacted›";
    private static final int DEPTH = 6, LENGTH = 4000, ITEMS = 50, TEXT = 1000, RECEIVER = 800, SCAN = 100000;

    private int length = LENGTH;
    private int extra; // what the numbers of objects take in b. A value is as long as it would be without
    private boolean receiver; // it is in every call, so what is short comes first and the rest may be cut

    private final StringBuilder b = new StringBuilder();
    private final ArrayList<Object> path = new ArrayList<>();

    static String text(Object v) { return text(v, false, 0); }
    /** most is how long a value may be, 0 for as long as usual. */
    static String text(Object v, boolean receiver, int most) {
        Dump d = new Dump();
        d.receiver = receiver;
        if (receiver) d.length = RECEIVER;
        if (most > 0) d.length = Math.min(d.length, most);
        try { d.dump(v, 0); } catch (RuntimeException | LinkageError | StackOverflowError e) { d.b.append('…'); }
        return d.b.toString();
    }

    private boolean full() { return b.length() - extra > length; }
    /** put adds what part gave. */
    private void put(String s) { b.append(s); extra += s.length() - Things.plain(s).length(); }

    static void quote(StringBuilder b, String s) {
        b.append('"');
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            switch (c) {
                case '"': b.append("\\\""); break;
                case '\\': b.append("\\\\"); break;
                case '\n': b.append("\\n"); break;
                case '\r': b.append("\\r"); break;
                case '\t': b.append("\\t"); break;
                default:
                    boolean lone = Character.isSurrogate(c) && !(Character.isHighSurrogate(c) ? i + 1 < s.length() && Character.isLowSurrogate(s.charAt(i + 1)) : i > 0 && Character.isHighSurrogate(s.charAt(i - 1)));
                    if (c < 0x20 || c == 0x7f || lone) b.append(String.format("\\" + "u%04x", (int) c));
                    else b.append(c);
            }
        }
        b.append('"');
    }

    private void string(String s) {
        int z = s.indexOf("\0\0\0\0");
        if (z >= 0) { // the unused end of a buffer
            int e = z;
            while (e < s.length() && s.charAt(e) == 0) e++;
            if (z > 0) { string(s.substring(0, z)); b.append(' '); }
            b.append("NUL ×").append(e - z);
            if (e < s.length()) { b.append(' '); if (full()) b.append('…'); else string(s.substring(e)); }
            return;
        }
        int most = receiver ? 100 : Math.min(TEXT, length);
        if (s.length() > most) { quote(b, s.substring(0, most)); b.append('…'); }
        else quote(b, s);
    }

    private void dump(Object v, int d) {
        if (v == null) { b.append("null"); return; }
        if (d > DEPTH || full()) { b.append('…'); return; }
        Class<?> c = v.getClass();
        if (c.getName().startsWith("kotlin.jvm.internal.Ref$")) { dump(Rt.field(v, "element"), d); return; } // a variable that a lambda changes
        if (v instanceof String) { string((String) v); return; }
        if (v instanceof Character) { quote(b, v.toString()); return; }
        if (v instanceof Boolean || v instanceof Integer || v instanceof Long || v instanceof Short || v instanceof Byte || v instanceof Double || v instanceof Float) { b.append(v); return; }
        if (c == BigDecimal.class || c == BigInteger.class || c == UUID.class || v instanceof Enum && !c.getName().startsWith("kotlin.coroutines.")) { b.append(v instanceof Enum ? ((Enum<?>) v).name() : v.toString()); return; }
        if (v instanceof Class) { quote(b, ((Class<?>) v).getName()); return; }
        for (Object o : path) if (o == v) { b.append('…'); return; } // it contains itself
        path.add(v);
        try { object(v, c, d); } finally { path.remove(path.size() - 1); }
    }

    private void object(Object v, Class<?> c, int d) {
        if (c.isArray()) { array(v, c, d); return; }
        if (v instanceof Throwable) { error((Throwable) v); return; }
        String n = c.getName();
        if (jdk(c)) { if (library(v, n, d)) return; }
        else if (n.startsWith("kotlin.collections.") && (v instanceof Collection || v instanceof Map)) { if (library(v, n, d)) return; }
        else if (n.equals("kotlin.Unit")) { b.append("Unit"); return; }
        if (function(c, n)) { b.append("func"); return; }
        if (Rt.ours.contains(n) || n.equals("kotlin.Pair") || n.equals("kotlin.Triple") || n.equals("kotlin.collections.IndexedValue")) { fields(v, c, d); return; }
        opaque(v, c, n, d);
    }

    private static boolean function(Class<?> c, String n) {
        if (n.contains("$$Lambda")) return true;
        for (Class<?> s = c.getSuperclass(); s != null; s = s.getSuperclass()) {
            String x = s.getName();
            if (x.equals("kotlin.jvm.internal.Lambda") || x.equals("kotlin.jvm.internal.CallableReference") || x.equals("kotlin.coroutines.jvm.internal.BaseContinuationImpl")) return true;
        }
        return false;
    }

    static boolean jdk(Class<?> c) { ClassLoader l = c.getClassLoader(); return l == null || l == ClassLoader.getPlatformClassLoader(); }

    private void array(Object v, Class<?> c, int d) {
        int n = Array.getLength(v);
        if (v instanceof byte[]) {
            if (n == 0 || n > 32) { b.append("byte[](").append(n).append(" bytes…)"); return; }
            for (byte x : (byte[]) v) b.append(String.format("%02x", x));
            return;
        }
        if (v instanceof char[]) { string(new String((char[]) v)); return; }
        list(new Iterator<Object>() {
            int i;
            @Override public boolean hasNext() { return i < n; }
            @Override public Object next() { return Array.get(v, i++); }
        }, n, d);
    }

    /** list prints what an iterator gives. Neighbours that look the same are one with a count, and with the numbers of all. */
    private void list(Iterator<?> it, int n, int d) {
        int at = b.length(), had = extra;
        try {
            b.append('[');
            String last = null;
            Object prev = null;
            List<String> same = new ArrayList<>();
            int from = 0, was = 0, shown = 0, i = 0;
            for (; it.hasNext(); i++) {
                boolean full = shown == ITEMS || full() || i == SCAN;
                Object x = it.next();
                boolean again = i > 0 && (x == prev || simple(x) && x.equals(prev));
                if (full && (i == SCAN || !again)) break;
                String s = again ? same.get(same.size() - 1) : part(x, d + 1), p = again ? last : Things.plain(s);
                prev = x;
                if (p.equals(last)) { same.add(s); continue; }
                times(same, from, was);
                if (i > 0) b.append(", ");
                from = b.length();
                was = extra;
                put(s);
                same.clear();
                same.add(s);
                last = p; shown++;
            }
            times(same, from, was);
            if (i < n) b.append(i > 0 ? ", … " : "… ").append(n - i).append(" more");
            b.append(']');
        } catch (RuntimeException e) { b.setLength(at); extra = had; b.append("[…]"); } // another thread changes it
    }
    /** times writes the neighbours after the first one, which stands at from. was is extra before it. */
    private void times(List<String> same, int from, int was) {
        if (same.size() > 3) {
            b.setLength(from);
            extra = was;
            put(Things.together(same));
            b.append(" ×").append(same.size());
        } else for (int i = 1; i < same.size(); i++) { b.append(", "); put(same.get(i)); }
    }
    private static boolean simple(Object x) { return x instanceof Number && jdk(x.getClass()) || x instanceof Boolean || x instanceof Character; }

    private static final Field MESSAGE = message();
    private static Field message() { try { Field f = Throwable.class.getDeclaredField("detailMessage"); f.setAccessible(true); return f; } catch (Exception e) { return null; } }

    static String type(Throwable t) { String n = t.getClass().getName(); return n.substring(Math.max(n.lastIndexOf('.'), n.lastIndexOf('$')) + 1); }

    private void error(Throwable t) {
        String m = null;
        try { if (MESSAGE != null) m = (String) MESSAGE.get(t); } catch (IllegalAccessException e) { /* only its type, then */ }
        String n = type(t);
        b.append("error(");
        string(m == null || m.isEmpty() ? n : n + ": " + (Rt.hushed(t) ? REDACTED : m));
        b.append(')');
    }

    /** Collections whose iterators take no lock and call nothing of the project's. All others are read by their fields, or not at all. */
    private static final Set<String> SAFE = Set.of(("java.util.ArrayList java.util.LinkedList java.util.ArrayDeque java.util.PriorityQueue java.util.HashMap java.util.LinkedHashMap java.util.TreeMap java.util.HashSet "
        + "java.util.LinkedHashSet java.util.IdentityHashMap java.util.EnumMap java.util.RegularEnumSet java.util.JumboEnumSet java.util.Arrays$ArrayList java.util.HashMap$KeySet java.util.HashMap$Values java.util.HashMap$EntrySet "
        + "java.util.LinkedHashMap$LinkedKeySet java.util.LinkedHashMap$LinkedValues java.util.LinkedHashMap$LinkedEntrySet java.util.TreeMap$Values java.util.TreeMap$EntrySet "
        + "java.util.concurrent.ConcurrentHashMap java.util.concurrent.ConcurrentHashMap$KeySetView java.util.concurrent.ConcurrentHashMap$ValuesView java.util.concurrent.ConcurrentHashMap$EntrySetView "
        + "java.util.concurrent.ConcurrentSkipListMap java.util.concurrent.ConcurrentLinkedQueue java.util.concurrent.ConcurrentLinkedDeque java.util.concurrent.CopyOnWriteArrayList java.util.concurrent.CopyOnWriteArraySet "
        + "kotlin.collections.EmptyList kotlin.collections.EmptySet kotlin.collections.EmptyMap kotlin.collections.ArrayDeque kotlin.collections.builders.ListBuilder kotlin.collections.builders.MapBuilder kotlin.collections.builders.SetBuilder").split(" "));

    private static boolean safe(String n) { return SAFE.contains(n) || n.startsWith("java.util.ImmutableCollections$") && !n.contains("Sub") || n.startsWith("java.util.Collections$Empty") || n.startsWith("java.util.Collections$Singleton"); }

    /** within is the collection that a wrapper or a view is about, or null. */
    private static Object within(Object v, String n) {
        if (n.startsWith("java.util.Collections$")) {
            for (String f : new String[]{"c", "m", "q"}) { Object x = Rt.field(v, f); if (x instanceof Collection || x instanceof Map) return x; }
            return null;
        }
        if (n.equals("java.util.Properties")) return Rt.field(v, "map");
        return null;
    }

    /** chain follows the nodes of a queue. */
    private static List<Object> chain(Object node) {
        List<Object> l = new ArrayList<>();
        for (; node != null && l.size() < SCAN; node = Rt.field(node, "next")) { Object x = Rt.field(node, "item"); if (x != null) l.add(x); }
        return l;
    }
    private static List<Object> slice(Object items, Object from, Object count) {
        List<Object> l = new ArrayList<>();
        Object[] a = (Object[]) items;
        int n = Math.min((Integer) count, SCAN);
        for (int i = 0; i < n; i++) l.add(a[((Integer) from + i) % a.length]);
        return l;
    }

    /** items are those of a collection that locks or calls others when it is asked, or null. */
    private static List<Object> items(Object v, String n) {
        switch (n) {
            case "java.util.Vector": case "java.util.Stack": return slice(Rt.field(v, "elementData"), 0, Rt.field(v, "elementCount"));
            case "java.util.concurrent.ArrayBlockingQueue": return slice(Rt.field(v, "items"), Rt.field(v, "takeIndex"), Rt.field(v, "count"));
            case "java.util.concurrent.PriorityBlockingQueue": return slice(Rt.field(v, "queue"), 0, Rt.field(v, "size"));
            case "java.util.concurrent.LinkedBlockingQueue": return chain(Rt.field(v, "head"));
            case "java.util.concurrent.LinkedBlockingDeque": return chain(Rt.field(v, "first"));
            case "java.util.ArrayList$SubList": return slice(Rt.field(Rt.field(v, "root"), "elementData"), Rt.field(v, "offset"), Rt.field(v, "size"));
            case "java.util.TreeSet": case "java.util.concurrent.ConcurrentSkipListSet": case "java.util.TreeMap$KeySet": case "java.util.Collections$SetFromMap": {
                Object m = Rt.field(v, "m");
                while (m != null && !safe(m.getClass().getName()) && m.getClass().getName().startsWith("java.util.Collections$")) m = within(m, m.getClass().getName());
                return m != null && safe(m.getClass().getName()) ? new ArrayList<>(((Map<?, ?>) m).keySet()) : null;
            }
            default: return null;
        }
    }

    /** library prints what the JDK's classes stand for. */
    private boolean library(Object v, String n, int d) {
        if (n.equals("java.util.Hashtable")) {
            IdentityHashMap<Object, Object> es = new IdentityHashMap<>();
            for (Object e : (Object[]) Rt.field(v, "table")) for (; e != null && es.size() < SCAN; e = Rt.field(e, "next")) es.put(Rt.field(e, "key"), Rt.field(e, "value"));
            map(es.entrySet(), es.size(), true, d);
            return true;
        }
        if (v instanceof Map || v instanceof Collection) {
            if (!safe(n)) {
                Object x = n.equals("java.util.Collections$SetFromMap") ? null : within(v, n);
                if (x != null) { dump(x, d); return true; }
                List<Object> l = items(v, n);
                if (l != null) { list(l.iterator(), l.size(), d); return true; }
                b.append(short_(n)).append("{…}");
                return true;
            }
        }
        if (v instanceof Map) {
            Map<?, ?> m = (Map<?, ?>) v;
            try { map(m.entrySet(), m.size(), v.getClass() == HashMap.class || v instanceof ConcurrentHashMap || n.startsWith("java.util.ImmutableCollections"), d); } catch (RuntimeException e) { b.append("map{…}"); }
            return true;
        }
        if (v instanceof Collection) {
            try { list(((Collection<?>) v).iterator(), ((Collection<?>) v).size(), d); } catch (RuntimeException e) { b.append("[…]"); }
            return true;
        }
        return other(v, n, d);
    }

    private void map(Collection<? extends Map.Entry<?, ?>> of, int size, boolean sort, int d) {
            int at = b.length(), had = extra;
            try {
                List<String[]> es = new ArrayList<>();
                for (Map.Entry<?, ?> e : of) {
                    if (es.size() == ITEMS) break;
                    String k = part(e.getKey(), d + 1);
                    es.add(new String[]{k, Rt.hide(Things.plain(k)) ? REDACTED : part(e.getValue(), d + 1)});
                }
                if (sort) es.sort((x, y) -> { int k = Things.plain(x[0]).compareTo(Things.plain(y[0])); return k != 0 ? k : x[0].compareTo(y[0]); });
                b.append("map{");
                for (int i = 0; i < es.size(); i++) { if (i > 0) b.append(", "); put(es.get(i)[0]); b.append(": "); put(es.get(i)[1]); }
                if (size > ITEMS) b.append(", … ").append(size - ITEMS).append(" more");
                b.append('}');
            } catch (RuntimeException e) { b.setLength(at); extra = had; b.append("map{…}"); } // another thread changes it
    }

    private boolean other(Object v, String n, int d) {
        if (v instanceof Map.Entry) {
            if (n.startsWith("java.util.Collections$")) { Object x = Rt.field(v, "e"); if (x == null) return false; dump(x, d); return true; }
            Map.Entry<?, ?> e = (Map.Entry<?, ?>) v;
            String k = part(e.getKey(), d + 1);
            b.append("java.Entry{key: ");
            put(k);
            b.append(", value: ");
            if (Rt.hide(Things.plain(k))) b.append(REDACTED); else dump(e.getValue(), d + 1);
            b.append('}');
            return true;
        }
        if (v instanceof Optional) {
            if (((Optional<?>) v).isPresent()) { b.append("java.Optional{value: "); dump(((Optional<?>) v).get(), d + 1); b.append('}'); }
            else b.append("empty");
            return true;
        }
        if (n.startsWith("java.time.")) { b.append(v); return true; }
        if (n.startsWith("java.util.concurrent.atomic.Atomic")) {
            Object x = Rt.field(v, "value");
            if (n.endsWith("AtomicBoolean")) b.append(v);
            else if (x != null || n.endsWith("AtomicReference")) dump(x, d + 1);
            else b.append(short_(n)).append("{…}");
            return true;
        }
        if (n.equals("java.util.concurrent.atomic.LongAdder")) { b.append(v); return true; }
        if (v instanceof CompletableFuture) {
            Object x = Rt.field(v, "result");
            b.append("java.CompletableFuture{");
            if (x != null) {
                Object ex = x.getClass().getName().endsWith("$AltResult") ? Rt.field(x, "ex") : x;
                b.append(ex instanceof Throwable && ex != x ? "failed: " : "value: ");
                dump(ex, d + 1);
            } else b.append("done: false");
            b.append('}');
            return true;
        }
        switch (n) {
            case "java.lang.StringBuffer": { // its methods lock it
                byte[] x = (byte[]) Rt.field(v, "value");
                int size = (Integer) Rt.field(v, "count");
                boolean narrow = (Byte) Rt.field(v, "coder") == 0;
                string(new String(x, 0, Math.min(x.length, narrow ? size : size * 2), narrow ? StandardCharsets.ISO_8859_1 : ByteOrder.nativeOrder() == ByteOrder.BIG_ENDIAN ? StandardCharsets.UTF_16BE : StandardCharsets.UTF_16LE));
                return true;
            }
            case "java.lang.StringBuilder": case "java.net.URI": case "java.net.URL": case "java.io.File": case "java.util.Locale": case "java.util.Currency":
            case "java.util.regex.Pattern": case "java.util.Date": case "java.sql.Timestamp": case "java.sql.Date": case "sun.nio.fs.UnixPath": case "sun.nio.fs.WindowsPath":
                string(v.toString());
                return true;
            case "java.util.OptionalInt": case "java.util.OptionalLong": case "java.util.OptionalDouble":
                b.append(Boolean.TRUE.equals(Rt.field(v, "isPresent")) || !v.toString().endsWith(".empty") ? String.valueOf(Rt.field(v, "value")) : "empty");
                return true;
            case "java.lang.Object": b.append("java.Object{…}"); return true;
            default: return false;
        }
    }

    private String part(Object v, int d) {
        int at = b.length(), had = extra;
        dump(v, d);
        String s = b.substring(at);
        b.setLength(at);
        extra = had;
        return s;
    }

    static String short_(String n) {
        String[] p = n.split("\\.");
        String s = p[p.length - 1].replace('$', '.').replaceAll("\\.(\\d)", ".anonymous$1");
        for (int i = 0; i < s.length(); i++) if (!Character.isLetterOrDigit(s.charAt(i)) && "_$.".indexOf(s.charAt(i)) < 0) { // Kotlin lets a name have what a value is made of
            s = s.replaceAll("[^\\p{L}\\p{N}_$.]+", "_");
            break;
        }
        return (p.length > 1 ? p[p.length - 2] : "main") + "." + s;
    }

    private static final Map<Class<?>, Field[]> FIELDS = new ConcurrentHashMap<>();

    private static Field[] declared(Class<?> c) {
        return FIELDS.computeIfAbsent(c, k -> {
            List<Field> l = new ArrayList<>();
            for (Field f : k.getDeclaredFields()) {
                if (Modifier.isStatic(f.getModifiers()) || f.getName().startsWith("this$") || f.getName().startsWith("$")) continue;
                try { f.setAccessible(true); l.add(f); } catch (RuntimeException e) { /* closed by its module */ }
            }
            return l.toArray(new Field[0]);
        });
    }

    private static final Map<Class<?>, Map<Field, String>> HIDDEN = new ConcurrentHashMap<>();

    /** hidden are the fields of base classes with the name of one further down, and what they are called: Base.id. */
    private static Map<Field, String> hidden(Class<?> c, List<Field> all) {
        return HIDDEN.computeIfAbsent(c, k -> {
            Map<Field, String> m = new HashMap<>();
            Set<String> seen = new HashSet<>();
            for (int i = all.size() - 1; i >= 0; i--) {
                Field f = all.get(i);
                String n = f.getDeclaringClass().getName();
                if (!seen.add(name(f))) m.put(f, short_(n.substring(Math.max(n.lastIndexOf('.'), n.lastIndexOf('$')) + 1)).substring(5) + "." + name(f)); // without main.
            }
            return m;
        });
    }
    private static String name(Field f) {
        String n = f.getName();
        if (n.endsWith("$delegate")) n = n.substring(0, n.length() - 9);
        return n.startsWith("val$") ? n.substring(4) : n;
    }

    private void fields(Object v, Class<?> c, int d) {
        b.append(short_(c.getName()));
        if (Rt.ours.contains(c.getName()) && !Things.box(c)) { int at = b.length(); b.append('#').append(Things.number(v)); extra += b.length() - at; }
        b.append('{');
        List<Class<?>> up = new ArrayList<>();
        for (Class<?> x = c; x != null && (x == c || Rt.ours.contains(x.getName())); x = x.getSuperclass()) up.add(0, x);
        boolean first = true;
        List<Field> all = new ArrayList<>();
        for (Class<?> x : up) all.addAll(List.of(declared(x)));
        Map<Field, String> hidden = hidden(c, all);
        if (receiver) all.sort((p, q) -> Boolean.compare(large(v, p), large(v, q)));
        for (Field f : all) {
            if (!first) b.append(", ");
            first = false;
            if (full()) { b.append('…'); b.append('}'); return; }
            field(v, f, hidden.get(f), d);
        }
        b.append('}');
    }

    private static boolean large(Object v, Field f) {
        if (f.getType().isPrimitive()) return false;
        try { Object x = f.get(v); return !(x == null || simple(x) || x instanceof Enum || x instanceof String && ((String) x).length() < 80); } catch (IllegalAccessException | RuntimeException e) { return true; }
    }

    /** as is what to call it, or null for its name. */
    private void field(Object v, Field f, String as, int d) {
        String n = name(f);
        boolean lazy = f.getName().endsWith("$delegate");
        b.append(as == null ? n : as).append(": ");
        if (Rt.hide(n)) { b.append(REDACTED); return; }
        Object x = null;
        try { x = f.get(v); } catch (IllegalAccessException | RuntimeException e) { b.append('…'); return; }
        if (lazy && x != null) {
            Object y = Rt.field(x, "_value");
            if (y == null || y.getClass().getName().equals("kotlin.UNINITIALIZED_VALUE")) { b.append(y == null ? "…" : "lazy"); return; }
            x = y;
        }
        dump(x, d + 1);
    }

    /** opaque prints a library's object by name, with what identifies it and what it carries of the project. */
    private void opaque(Object v, Class<?> c, String n, int d) {
        if (Proxy.isProxyClass(c)) {
            Class<?>[] i = c.getInterfaces();
            b.append(i.length > 0 ? short_(i[0].getName()) : "java.Proxy").append("{…}");
            return;
        }
        for (Class<?> x = c; x != null; x = x.getSuperclass()) if (n.contains("$$") || n.contains("$Mockito") || n.contains("$HibernateProxy")) { // made at run time from a class of the project
            if (!x.getName().contains("$$") && !x.getName().contains("$Mockito") && !x.getName().contains("$HibernateProxy")) { b.append(short_(x == Object.class && c.getInterfaces().length > 0 ? c.getInterfaces()[0].getName() : x.getName())).append("{…}"); return; }
        }
        if (n.startsWith("org.hibernate.collection.")) for (String k : new String[]{"bag", "list", "set", "map", "values"}) { // reading it through its methods would load it
            Object x = Rt.field(v, k);
            if (x != null) { dump(x, d); return; }
        }
        b.append(short_(n)).append('{');
        if (!jdk(c)) {
            int strings = 0;
            for (Class<?> x = c; x != null && !jdk(x); x = x.getSuperclass()) for (Field f : declared(x)) {
                boolean text = f.getType() == String.class;
                if (text && strings == 3 || !text && f.getType().isPrimitive()) continue;
                Object y = null;
                try { y = f.get(v); } catch (IllegalAccessException | RuntimeException e) { continue; }
                if (y == null || text && ((String) y).isEmpty() || !text && !Rt.ours.contains(y.getClass().getName())) continue;
                if (text) strings++;
                if (full()) break;
                field(v, f, null, d);
                b.append(", ");
            }
        } else if (v instanceof Thread) { b.append("name: "); string(((Thread) v).getName()); b.append(", "); }
        b.append("…}");
    }
}
