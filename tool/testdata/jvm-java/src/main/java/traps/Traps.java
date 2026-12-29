package traps;

import java.util.AbstractList;
import java.util.AbstractMap;
import java.util.Collections;
import java.util.Comparator;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.SortedMap;
import java.util.TreeMap;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ForkJoinPool;
import java.util.concurrent.RecursiveTask;

/** What a recording got wrong once. */
public class Traps {
    static void note(int n) {}
    static int take(Object o) { return 1; }

    // ---- rounds

    static int whileTry(int n) {
        int bad = 0;
        while (n > 0) {
            try {
                n--;
                if (n == 1) throw new IllegalStateException("w");
            } catch (IllegalStateException e) {
                bad++;
            }
        }
        return bad;
    }

    static int eachTry(List<String> all) {
        int bad = 0;
        for (String s : all) {
            try {
                bad += Integer.parseInt(s);
            } catch (NumberFormatException e) {
                bad += 100;
            }
        }
        return bad;
    }

    static int retry(int fails) {
        int tries = 0;
        for (;;) {
            try {
                tries++;
                if (tries <= fails) throw new IllegalStateException("t" + tries);
                return tries;
            } catch (IllegalStateException e) {
                note(tries);
            }
        }
    }

    static int first(int n, int limit) {
        while (n < limit) {
            n++;
        }
        return n;
    }

    static StringBuilder built(int n) {
        note(n);
        StringBuilder b =
            new StringBuilder(n > 0 ? "more" : "none"); // one line, with a branch before it is made
        return b;
    }

    // ---- where an exception left

    static final RuntimeException SHARED = new RuntimeException("shared");

    static void late(int n) {
        IllegalStateException e = new IllegalStateException("late");
        int k = n + 1;
        note(k);
        throw e; // late leaves
    }

    static void shared() {
        note(1);
        throw SHARED; // shared leaves
    }

    static void again(CompletableFuture<Integer> f) {
        note(3);
        f.join(); // again leaves
    }

    static int rethrown() {
        try {
            late(1);
        } catch (IllegalStateException e) {
            note(7);
            throw e; // rethrown leaves
        }
        return 0;
    }

    static int future() {
        CompletableFuture<Integer> f = new CompletableFuture<>();
        try {
            late(1);
        } catch (IllegalStateException e) {
            f.completeExceptionally(e);
        }
        try {
            again(f);
        } catch (RuntimeException e) {
            return 1;
        }
        return 0;
    }

    // ---- names

    enum Op {
        ADD {
            @Override int apply(int a, int b) { return a + b; }
        },
        MUL {
            @Override int apply(int a, int b) { return a * b; }
        };
        abstract int apply(int a, int b);
    }

    static int twins() {
        Comparator<Integer> up = new Comparator<>() {
            @Override public int compare(Integer a, Integer b) { return a - b; }
        };
        Comparator<Integer> down = new Comparator<>() {
            @Override public int compare(Integer a, Integer b) { return b - a; }
        };
        return up.compare(5, 2) * 10 + down.compare(5, 2);
    }

    // ---- threads

    static class Sum extends RecursiveTask<Integer> {
        final int a, b;
        Sum(int a, int b) { this.a = a; this.b = b; }
        @Override protected Integer compute() {
            if (b - a == 1) return a;
            int m = (a + b) / 2;
            Sum left = new Sum(a, m), right = new Sum(m, b);
            left.fork(); // forks
            int r = right.compute(); // computes
            return r + left.join();
        }
    }

    static int forkJoin() { return new ForkJoinPool(2).invoke(new Sum(0, 2)); }

    // ---- values that must be left alone

    static class Lazy extends AbstractList<String> {
        int loads;
        @Override public String get(int i) { loads++; return "v" + i; }
        @Override public int size() { loads++; return 2; }
    }

    static class LazyMap extends AbstractMap<String, String> {
        int loads;
        @Override public Set<Entry<String, String>> entrySet() { loads++; return Set.of(); }
    }

    static class Key implements Comparable<Key> {
        static int asked;
        final int n;
        Key(int n) { this.n = n; }
        @Override public int compareTo(Key o) { asked++; return Integer.compare(n, o.n); }
    }

    static class Odd extends RuntimeException {
        static int asked;
        @Override public StackTraceElement[] getStackTrace() { asked++; return super.getStackTrace(); }
    }

    static int touched() {
        Lazy list = new Lazy();
        LazyMap map = new LazyMap();
        take(Collections.unmodifiableList(list));
        take(Collections.synchronizedList(list));
        take(Collections.unmodifiableMap(map));
        TreeMap<Key, String> tree = new TreeMap<>();
        for (int i = 0; i < 4; i++) tree.put(new Key(i), "x");
        SortedMap<Key, String> part = tree.subMap(tree.firstKey(), tree.lastKey());
        Key.asked = 0;
        take(part);
        try { odd(); } catch (Odd e) { note(1); }
        return list.loads + map.loads + Key.asked + Odd.asked;
    }

    static void odd() { throw new Odd(); }

    /** One thread holds a lock while another only passes the object on. */
    static boolean locked(Object o) throws Exception {
        Thread t = new Thread(() -> take(o));
        synchronized (o) {
            t.start();
            t.join(3000);
            return !t.isAlive();
        }
    }

    static int kinds(List<Object> all) {
        int n = 0;
        for (Object o : all) {
            n += take(o);
        }
        return n;
    }

    static int deep(int n) { return deep(n + 1) + 1; }

    static String overflow() {
        try {
            deep(0);
        } catch (StackOverflowError e) {
            return "so";
        }
        return "?";
    }

    static int unbraced() {
        int c = 0;
        for (int i = 0; i < 2; i++)
            for (int j = 0; j < 2; j++)
                c++;
        return c;
    }

    static int reads(java.util.Iterator<String> it) {
        String line;
        int n = 0;
        while ((line = it.next()) != "end")
            n += line.length();
        return n;
    }

    static class Res implements AutoCloseable {
        @Override public void close() { }
    }
    static int closed(boolean early) {
        try (Res a = new Res()) {
            try (Res b = new Res()) {
                if (early) return 1;
                throw new IllegalArgumentException("b");
            } catch (IllegalArgumentException e) {
                if (early) throw e;
                // the inner one is closed on the line of the catch, the outer one on that of the }
            }
        }
        return 2;
    }

    static int one(int n) { return n; }
    static int two(java.util.function.IntSupplier a, java.util.function.IntSupplier b) { return a.getAsInt() * 10 + b.getAsInt(); }
    static int inOneLine() {
        return two(() -> two(() -> one(1), () -> one(2)), () -> {
            return one(3); });
    }

    /** main runs in a JVM of its own. */
    public static void main(String[] args) {
        note(8);
    }

    static int child() throws Exception {
        Process p = new ProcessBuilder(System.getProperty("java.home") + "/bin/java", "-cp", System.getProperty("java.class.path"), "traps.Traps").redirectErrorStream(true).start();
        p.getInputStream().readAllBytes();
        return p.waitFor();
    }

    // ---- too much of it

    static int step(int n) {
        if (n == 4999) {
            note(n); // only the last step
        }
        return n % 2;
    }

    static int many() {
        int n = 0;
        for (int i = 0; i < 5000; i++) {
            n += step(i);
        }
        return n;
    }

    static int spin() {
        int n = 0;
        for (int i = 0; i < 50000; i++) {
            n += i % 3;
        }
        note(n); // after the loop
        return n;
    }

    // ---- secrets

    static class Secret {
        String password = "hunter2";
        String name = "bob";
        Map<String, String> more = Map.of("password", "hunter2", "a", "b");
        String getPassword() { return password; }
        void setPassword(String value) {
            String copy = value;
            password = copy;
        }
    }

    static String login(Secret s, String password) {
        s.setPassword("hunter2");
        return s.name + s.getPassword().length() + password.length();
    }
}
