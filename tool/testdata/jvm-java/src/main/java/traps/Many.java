package traps;

/** More calls than are recorded. */
public class Many {
    static int step(int i) {
        if (i >= 1500) {
            return rare(i);
        }
        return i;
    }
    static int rare(int i) { return i * 2; }

    static int drive(int n) {
        int s = 0;
        for (int i = 0; i < n; i++) {
            s += step(i);
        }
        return s;
    }

    static void check(int i) {
        if (i == 1100) throw new IllegalStateException("at " + i);
    }
    static int guarded() {
        int bad = 0;
        int good = 0;
        for (int i = 0; i < 1200; i++) {
            try {
                check(i);
                good++;
            } catch (IllegalStateException e) {
                bad++;
            }
        }
        return bad;
    }
    static void pass() {
        for (int i = 0; i < 1200; i++) {
            check(i);
        }
        guarded(); // never
    }

    static int leaf(int i) { return i + 1; }
    static int spawn(int i) throws Exception {
        int[] r = {0};
        Thread t = new Thread(() -> r[0] = leaf(i));
        t.start();
        t.join();
        return r[0];
    }
    static int threads() throws Exception {
        int s = 0;
        for (int i = 0; i < 1005; i++) s += spawn(i);
        return s;
    }

    static int late() { return leaf(1); }
}
