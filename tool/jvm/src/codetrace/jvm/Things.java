package codetrace.jvm;

import java.lang.ref.ReferenceQueue;
import java.lang.ref.WeakReference;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

/**
 * Things tells the project's objects apart: each has a number for all of the run. Neither equals nor hashCode of theirs is asked,
 * none is kept alive, and one that takes the address of another that is gone has a number of its own.
 */
final class Things {
    static int most = 1 << 20; // at once
    static volatile int full; // how many had a number when there were too many, or 0

    private static final class Key extends WeakReference<Object> {
        final int hash;
        Key(Object o, ReferenceQueue<Object> q) { super(o, q); hash = System.identityHashCode(o); }
        @Override public int hashCode() { return hash; }
        @Override public boolean equals(Object o) {
            if (o == this) return true;
            Object x = o instanceof Key ? ((Key) o).get() : null;
            return x != null && x == get();
        }
    }
    private static final Map<Key, Integer> numbers = new HashMap<>();
    private static final ReferenceQueue<Object> gone = new ReferenceQueue<>();
    private static int last;

    /**
     * number is 0 if nobody can tell which object it is later: its class has a finalize, or there are too many. After the first one without a number no other gets one, also when there is room again:
     * it can have been seen before, and would look like a new one.
     */
    static synchronized int number(Object o) {
        for (Object k; (k = gone.poll()) != null; ) numbers.remove(k);
        Integer n = numbers.get(new Key(o, null));
        if (n != null) return n;
        if (full > 0 || finalizes(o.getClass()) || finalizer()) return 0;
        if (numbers.size() >= most) { full = last; return 0; }
        numbers.put(new Key(o, gone), ++last);
        return last;
    }

    /** Boxes of Kotlin's value classes are made where one is needed, so they say nothing. */
    private static final ClassValue<Boolean> VALUE = new ClassValue<>() {
        @Override protected Boolean computeValue(Class<?> c) {
            try { for (java.lang.reflect.Method m : c.getDeclaredMethods()) if (m.getName().equals("box-impl")) return true; } catch (LinkageError e) { return true; }
            return false;
        }
    };
    static boolean box(Class<?> c) { return VALUE.get(c); }

    /** A weak reference is empty before finalize runs, so what it is called on, and what that has, would look like new objects. */
    private static final ClassValue<Boolean> FINAL = new ClassValue<>() {
        @Override protected Boolean computeValue(Class<?> c) {
            try {
                for (; c != null && !Dump.jdk(c); c = c.getSuperclass()) for (java.lang.reflect.Method m : c.getDeclaredMethods()) if (m.getName().equals("finalize") && m.getParameterCount() == 0) return true;
            } catch (LinkageError e) { return true; }
            return false;
        }
    };
    private static boolean finalizes(Class<?> c) { return FINAL.get(c); }
    private static boolean finalizer() { String n = Thread.currentThread().getName(); return n.equals("Finalizer") || n.equals("Secondary finalizer"); }

    /** tags are the places of the numbers in a value: from the # to the {. What is in strings is the program's. */
    private static List<int[]> tags(String s) {
        List<int[]> l = new ArrayList<>();
        for (int i = 0, n = s.length(); i < n; i++) {
            char c = s.charAt(i);
            if (c == '"') { for (i++; i < n && s.charAt(i) != '"'; i++) if (s.charAt(i) == '\\') i++; continue; }
            if (c != '#') continue;
            int e = i + 1;
            while (e < n && (s.charAt(e) >= '0' && s.charAt(e) <= '9' || s.charAt(e) == '/')) e++;
            if (e > i + 1 && e < n && s.charAt(e) == '{') { l.add(new int[]{i, e}); i = e; }
        }
        return l;
    }

    /** plain is a value without the numbers. */
    static String plain(String s) {
        if (s.indexOf('#') < 0) return s;
        List<int[]> tags = tags(s);
        if (tags.isEmpty()) return s;
        StringBuilder b = new StringBuilder(s.length());
        int from = 0;
        for (int[] t : tags) { b.append(s, from, t[0]); from = t[1]; }
        return b.append(s, from, s.length()).toString();
    }

    private static final int TOGETHER = 20000; // how long the values may be when all are written out

    /** together is one text for values that only differ in the numbers: A#1/2/3{…}, or A#0{…} if that would be too much. */
    static String together(List<String> l) {
        String first = l.get(0);
        boolean same = true;
        for (String s : l) if (!s.equals(first)) { same = false; break; }
        if (same) l = List.of(first);
        boolean all = (long) l.size() * first.length() <= TOGETHER || same;
        List<List<int[]>> tags = new ArrayList<>();
        for (String s : l) { tags.add(tags(s)); if (!all && tags.size() > 1) break; }
        StringBuilder b = new StringBuilder();
        int from = 0;
        for (int k = 0; k < tags.get(0).size(); k++) {
            int[] t = tags.get(0).get(k);
            b.append(first, from, t[0]).append('#');
            String one = first.substring(t[0] + 1, t[1]);
            boolean known = all && one.indexOf('/') < 0, differ = false; // a list in there would look like that of these
            for (int i = 1; known && !differ && i < l.size(); i++) differ = !one.equals(number(l.get(i), tags.get(i).get(k)));
            if (!known) b.append('0');
            else if (!differ) b.append(one);
            else for (int i = 0; i < l.size(); i++) b.append(i > 0 ? "/" : "").append(number(l.get(i), tags.get(i).get(k)));
            from = t[1];
        }
        return b.append(first, from, first.length()).toString();
    }
    private static String number(String s, int[] t) { return s.substring(t[0] + 1, t[1]); }
}
