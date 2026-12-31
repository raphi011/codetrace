package codetrace.jvm;

import java.lang.ref.ReferenceQueue;
import java.lang.ref.WeakReference;
import java.util.HashMap;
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
     * number is 0 if there are too many. After the first one without a number no other gets one, also when there is room again:
     * it can have been seen before, and would look like a new one.
     */
    static synchronized int number(Object o) {
        for (Object k; (k = gone.poll()) != null; ) numbers.remove(k);
        Integer n = numbers.get(new Key(o, null));
        if (n != null) return n;
        if (full > 0) return 0;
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

    private static final java.util.regex.Pattern NUMBER = java.util.regex.Pattern.compile("#\\d+\\{");
    /** plain is a text to sort by, so that the order isn't that of the numbers. */
    static String plain(String s) { return s.indexOf('#') < 0 ? s : NUMBER.matcher(s).replaceAll("{"); }
}
