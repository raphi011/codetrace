package traps;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.Hashtable;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.TreeSet;
import java.util.Vector;
import java.util.concurrent.ArrayBlockingQueue;

import org.junit.jupiter.api.Test;

class TrapsTest {
    @Test void code() {
        assertEquals(1, Traps.whileTry(3));
        assertEquals(103, Traps.eachTry(List.of("1", "x", "2")));
        assertEquals(3, Traps.retry(2));
        assertEquals(4, Traps.first(2, 4));
        assertEquals("more", Traps.built(1).toString());
        assertThrows(RuntimeException.class, Traps::shared);
        assertThrows(IllegalStateException.class, Traps::rethrown);
        assertEquals(1, Traps.future());
        assertEquals(9, Traps.Op.ADD.apply(4, 5) * Traps.Op.MUL.apply(1, 1));
        assertEquals(27, Traps.twins());
        assertEquals(1, Traps.forkJoin());
        assertEquals(4, Traps.unbraced());
        assertEquals(0, Traps.reads(List.of("end").iterator()));
        assertEquals(3, Traps.reads(List.of("ab", "c", "end").iterator()));
        assertEquals(1, Traps.closed(true));
        assertEquals(2, Traps.closed(false));
        assertEquals(123, Traps.inOneLine());
    }

    @Test void starts() throws Exception { assertEquals(0, Traps.child()); }

    @Test void values() throws Exception {
        assertEquals(0, Traps.touched());
        assertTrue(Traps.locked(Collections.synchronizedList(new ArrayList<>(List.of(1)))));
        assertTrue(Traps.locked(Collections.synchronizedMap(new LinkedHashMap<>(Map.of("k", 1)))));
        assertTrue(Traps.locked(new Vector<>(List.of(2))));
        assertTrue(Traps.locked(new Hashtable<>(Map.of("h", 3))));
        assertTrue(Traps.locked(new StringBuffer("buffer")));
        ArrayBlockingQueue<Integer> q = new ArrayBlockingQueue<>(3);
        q.add(7);
        char[] text = Arrays.copyOf("abc".toCharArray(), 600);
        assertEquals(6, Traps.kinds(Arrays.asList(q, new Object[512], text, new TreeSet<>(List.of(3, 1)), new ArrayList<>(List.of(1, 2, 3)).subList(1, 3), Collections.unmodifiableSet(new TreeSet<>(List.of("u"))))));
    }

    @Test void overflows() {
        assertEquals("so", Traps.overflow());
        assertEquals(1, Traps.take("after"));
    }

    @Test void tooMuch() {
        assertEquals(2500, Traps.many());
        assertEquals(49999, Traps.spin());
    }

    @Test void secrets() {
        assertEquals("bob77", Traps.login(new Traps.Secret(), "hunter2"));
        System.out.println("printed hunter2");
        assertEquals("hunter2", "x");
    }

    /** Fails only while it is recorded. */
    @Test void notices() {
        assertThrows(ClassNotFoundException.class, () -> Class.forName("codetrace.jvm.Rt"));
    }
}
