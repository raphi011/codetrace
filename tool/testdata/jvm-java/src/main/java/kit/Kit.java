package kit;

import java.io.IOException;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.FutureTask;
import java.util.function.IntUnaryOperator;

/** What every adapter has to get right. codetrace adapter test compares a recording with the comments. */
class Kit {
    // record: -run KitTest.all -redact ^(token|breakToken)$

    void all() throws Exception {
        early(1);
        branch(2);
        taken(3);
        skipped(1);
        breaks(2);
        lines(true, new int[] {1, 2});
        partly(new int[] {1, 2});
        try {
            cut();
        } catch (IllegalStateException e) {
            tail();
        }
        loop();
        nested();
        down(3);
        closures();
        caught();
        chosen(1);
        swallowed();
        cleanup();
        tasks();
        values(new Order("A-1", List.of(1, 2)), null);
        objects();
        guarded();
        for (int i = 0; i < 1500; i++) tiny(i);
    }

    // scenario: early return
    String early(int n) {
        if (n > 0) {
            return "early"; // want: yes
        }
        return "late"; // want: no
    }

    // scenario: branches
    String branch(int n) { // want: calls=1; n=2; returns="two"
        switch (n) {
            case 1:
                return "one"; // want: no
            case 2:
                return "two"; // want: yes
            default:
                return "more"; // want: no
        }
    }

    int taken(int n) { // want: calls=1; returns=2
        if (n == 1) {
            return 1; // want: no
        } else if (tail() == 1) { // want: yes; makes=Kit.tail
            return 2; // want: yes
        } else if (tail() == 2) { // want: no
            return 3; // want: no
        }
        return 4; // want: no
    }
    int skipped(int n) { // want: calls=1; returns=4
        if (n == 1) {
            tail(); // want: yes
        } else if (tail() == 1) { // want: no
            tail(); // want: no
        }
        try {
            tail(); // want: yes
        } catch (IllegalStateException e) { // want: no
            tail(); // want: no
        }
        return 4; // want: yes
    }
    void cut() { // want: calls=1; throws="IllegalStateException: cut"
        for (int i = 0; i < 2; i++) {
            try {
                if (tail() == 1) {
                    continue; // want: unknown
                }
                tail(); // want: no
            } finally {
                if (tail() == 1) throw new IllegalStateException("cut"); // want: yes
            }
        }
    }
    int breaks(int n) { // want: calls=1; returns=2
        switch (n) {
            case 1:
                break; // want: no
            case 2:
                if (tail() == 2) {
                    n = 7; // want: no
                }
                break; // want: yes
            default:
                n = 8; // want: no
        }
        return n; // want: yes
    }
    int lines(boolean yes, int[] a) { // want: calls=1; returns=4
        int n = yes
            ? tail() // want: yes
            : a[0]; // want: no
        n += yes
            ? 1 // want: yes
            : 2; // want: no
        Integer m = yes
            ? tail() // want: yes
            : a[1]; // want: no
        n += switch (n) {
            case 2 -> 1; // want: yes
            default -> tail(); // want: no
        };
        if (n == 9
            && a[0] == 1 // want: no
            || a[1] == 2) { // want: yes
            return n + m; // want: yes
        }
        return 5; // want: no
    }

    // scenario: loop rounds
    int loop() { // want: returns=1
        int sum = 0;
        for (int i = 0; i < 9; i++) { // want: rounds=4
            if (i == 0) { // want: each
                continue;
            }
            if (i == 3) {
                break; // want: yes
            }
            if (sum == 0) {
                sum += i; // want: yes
            }
        }
        for (int i = 0;
             i < 3; // want: each
             i++) {
            sum += 0;
        }
        int n = 0;
        do {
            n++;
        } while (n
            < 3); // want: each
        do {
            if (n++ == 4) {
                continue; // want: yes
            }
            tail();
        } while (tail() + n < 7); // want: each; makes=Kit.tail
        for (int i = 0; i < 2; i++) {
            if (tail() == 2) {
                continue; // want: unknown
            }
        }
        return sum; // want: yes
    }

    // scenario: nested loops
    int nested() {
        int n = 0;
        for (int i = 0; i < 3; i++) { // want: rounds=3
            for (int j = 0; j < i; j++) { // want: rounds=3
                n++; // want: n=3
            }
        }
        return n;
    }

    // scenario: recursion
    int down(int n) { // want: calls=4; returns=0; returns=3
        if (n == 0) {
            return 0; // want: yes
        }
        return down(n - 1) + 1; // want: yes; makes=Kit.down
    }

    // scenario: closures
    int closures() { // want: calls=1; returns=5
        int base = 1; // want: base=1
        IntUnaryOperator add = x -> { // want: calls=2; under=Kit.closures; x=2; returns=3
            return x + base; // want: yes
        };
        return add.applyAsInt(1) + add.applyAsInt(2); // want: makes=Kit.closures.lambda1
    }

    // scenario: thrown
    int thrown() throws IOException { // want: throws="IOException: broken"
        broken(); // want: left
        return tail(); // want: no
    }
    void broken() throws IOException { // want: throws="IOException: broken"; under=Kit.thrown
        if (tail() == 1) {
            throw new IOException("broken"); // want: left
        }
        tail(); // want: no
    }
    int tail() { return 1; }

    // scenario: caught
    String caught() { // want: returns="caught"
        try {
            thrown();
            return "not"; // want: no
        } catch (IOException e) {
            return "caught"; // want: yes
        }
    }

    int chosen(Object o) {
        try {
            return o == null
                ? tail() // want: no
                : ((String) o).length() + // want: yes
                  tail(); // want: no
        } catch (ClassCastException e) {
            return 5; // want: yes
        }
    }

    int partly(int[] a) { // want: returns=6
        try {
            return tail() + // want: yes
                a[2] * // want: unknown
                tail(); // want: no
        } catch (ArrayIndexOutOfBoundsException e) {
            return 6; // want: yes
        }
    }

    // scenario: swallowed by a library
    String swallowed() {
        FutureTask<Integer> task = new FutureTask<>(loud()); // want: yes
        task.run(); // want: yes
        String s = task.isDone() + "."; // want: s="true."
        return s; // want: yes
    }
    Callable<Integer> loud() {
        return () -> { // want: throws="IllegalStateException: loud"; under=Kit.swallowed
            throw new IllegalStateException("loud"); // want: left
        };
    }

    // scenario: cleanup
    int cleanup() {
        int n = 0;
        try {
            try {
                thrown(); // want: yes
                n = 5; // want: no
            } finally {
                n++; // want: n=1
            }
        } catch (IOException e) {
            n++; // want: n=2
        }
        return n; // want: yes
    }

    // scenario: tasks
    void tasks() throws InterruptedException {
        List<Thread> all = new ArrayList<>();
        for (int i = 0; i < 2; i++) {
            int n = i;
            Thread t = new Thread(() -> { // want: task; calls=2; under=Kit.tasks
                part(n); // want: yes
            });
            t.start();
            all.add(t);
        }
        for (Thread t : all) t.join(); // want: yes
    }
    int part(int n) { return n * 2; } // want: calls=2; under=Kit.tasks.lambda1; returns=2

    // without: async, loop in an expression: Java has no functions that suspend, and a loop is a statement

    static class Order {
        final String id;
        final List<Integer> rows;
        Order(String id, List<Integer> rows) { this.id = id; this.rows = rows; }
    }

    // scenario: values
    Map<String, Integer> values(Order o, Order none) { // want: o={id: "A-1", rows: [1, 2]}; none=null; returns=map{"rows": 2}
        int rows = o.rows.size(); // want: rows=2
        String text = "a \"b\"\n"; // want: text="a \"b\"\n"
        boolean ok = !text.equals(o.id); // want: ok=true
        return ok && none == null ? Map.of("rows", rows) : null;
    }

    // scenario: objects
    static class Parcel {
        String state = "new";
        @Override public boolean equals(Object o) { throw new IllegalStateException("nobody may ask"); }
        @Override public int hashCode() { throw new IllegalStateException("nobody may ask"); }
    }
    void objects() {
        Parcel a = new Parcel(), b = new Parcel();
        alias(a, a);
        apart(a, b);
        a.state = "sent";
        apart(a, b);
    }
    void alias(Parcel p, Parcel q) {} // want: same=p,q
    void apart(Parcel p, Parcel q) {} // want: other=p,q; between=state="sent"

    // scenario: redaction
    String token() { // want: returns=‹redacted›
        return "kit".toUpperCase() + "-SECRET"; // want: secret=KIT-+SECRET
    }
    void breakToken() { // want: throws="IllegalStateException: ‹redacted›"
        try {
            inner();
        } catch (IllegalArgumentException e) {
            throw new IllegalStateException(e);
        }
    }
    void inner() { throw new IllegalArgumentException("kit".toUpperCase() + "-SECRET"); } // want: throws="IllegalArgumentException: ‹redacted›"
    void through() { breakToken(); } // want: throws="IllegalStateException: ‹redacted›"
    int guarded() {
        try {
            if (token().length() > 0) {
                through();
            }
            return 0;
        } catch (IllegalStateException e) {
            Exception seen = e; // want: seen="IllegalStateException: ‹redacted›"
            return seen == null ? 2 : 1; // want: yes
        }
    }

    // scenario: call limits
    int tiny(int n) { return n + 1; } // want: calls=1500; recorded=1000

    // record: -run KitTest.slow -timeout 10s

    // scenario: timeout
    void slow() throws InterruptedException { // want: late; calls=1
        stuck(); // want: yes
        part(1); // want: no
    }
    void stuck() throws InterruptedException {
        part(1); // want: yes
        Thread.sleep(300_000);
        part(2); // want: unknown
    }

    // record: -run KitTest.exits

    // scenario: process exit
    void exits() {
        for (int i = 0; i < 1500; i++) counts(i);
        leave();
        counts(0); // want: no
    }
    int counts(int n) { return n; } // want: calls=1500; recorded=1000
    void leave() { System.exit(3); }

    // record: -run KitTest.names -redact \Wtoken|\bpin\b|^key$|\dcode

    // scenario: names to redact
    int names() {
        Map<String, Integer> m = new java.util.TreeMap<>(Map.of("étoken", 1, "épin", 2, "KEY", 3, "3code", 4, "key\n", 5, "٣code", 6)); // want: m=map{"3code": ‹redacted›, "KEY": ‹redacted›, "key\n": 5, "épin": ‹redacted›, "étoken": ‹redacted›, "٣code": 6}
        return m.size();
    }

    // record: -run KitTest.fails

    // scenario: failed test
    int failing() { return 1; } // want: test=failed; returns=1

    // record: -run KitTest.speed

    // scenario: speed
    int busy() { // want: fast; returns=4754000
        int sum = 0;
        for (int n = 0; n < 2000; n++) sum += row(n);
        return sum;
    }
    int row(int n) { // want: calls=2000; recorded=1000
        int sum = 0, rounds = n < 1000 ? 2 : 98;
        for (int i = 0; i < rounds; i++) {
            sum += step(i);
        }
        return sum;
    }
    int step(int n) { return n; } // want: calls=100000; recorded=1000
}
