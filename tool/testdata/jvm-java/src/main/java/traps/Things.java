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

    // ---- equal neighbours are written once, and are still different objects

    static class Part { String name = "a part like any other"; int n = 1; }
    static class Box { List<Part> parts = new ArrayList<>(); String state = "new"; }
    static void open(Box b) {}

    public static void equal() {
        Box b = new Box();
        for (int i = 0; i < 100; i++) b.parts.add(new Part());
        open(b);
        b.parts.get(30).n = 2;
        open(b);
        b.state = "shut";
        open(b);
    }

    // ---- two fields with one name

    static class Base { private int id = 1; int base() { return id; } }
    static class Child extends Base { private int id = 2; String name = "a"; int own() { return id; } }
    static void look(Child c) {}

    public static void shadow() {
        Child c = new Child();
        look(c);
        c.name = "b";
        look(c);
    }

    // ---- an object that is seen once more when it is gone

    static class Last {
        static volatile boolean done;
        final Part part = new Part();
        int n = 1;
        void close() { n = 2; }
        @Override protected void finalize() { close(); done = true; }
    }
    static void last(Last l) {}

    public static void ends() throws InterruptedException {
        last(new Last());
        for (int i = 0; i < 100 && !Last.done; i++) { System.gc(); Thread.sleep(20); }
        if (!Last.done) throw new IllegalStateException("never finalized");
    }
}
