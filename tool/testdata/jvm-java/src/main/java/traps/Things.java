package traps;

import java.util.ArrayList;
import java.util.List;

/** What makes the history of an object wrong if a recorder isn't careful. */
public class Things {
    public static class Item {
        public String status = "new";
        public int total;
        public final List<Item> items = new ArrayList<>();
        @Override public boolean equals(Object o) { throw new IllegalStateException("nobody may ask"); }
        @Override public int hashCode() { throw new IllegalStateException("nobody may ask"); }
    }

    static void seen(Item o) {}
    static void both(Item p, Item q) {}

    public static void life() {
        Item a = new Item(), b = new Item();
        both(a, b);
        a.status = "paid";
        a.items.add(b);
        both(a, b);
        both(a, a);
    }

    static Item change() {
        Item o = new Item();
        try {
            return o;
        } finally {
            o.status = "finally";
        }
    }
    public static void finals() { seen(change()); }

    public static void reuse() {
        for (int i = 0; i < 200; i++) {
            Item o = new Item();
            seen(o);
            o.total = i + 1;
            seen(o);
            if (i % 50 == 0) System.gc();
        }
    }

    static void add(Item o) {
        synchronized (o) {
            o.total++;
            seen(o);
        }
    }
    public static int together() throws InterruptedException {
        Item o = new Item();
        List<Thread> ts = new ArrayList<>();
        for (int i = 0; i < 4; i++) ts.add(new Thread(() -> { for (int k = 0; k < 20; k++) add(o); }));
        for (Thread t : ts) t.start();
        for (Thread t : ts) t.join();
        return o.total;
    }
}
