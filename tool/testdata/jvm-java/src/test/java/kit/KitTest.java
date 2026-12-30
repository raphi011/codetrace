package kit;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

class KitTest {
    @Test void all() throws Exception { new Kit().all(); }

    @Test void slow() throws Exception { new Kit().slow(); }

    @Test void exits() { new Kit().exits(); }

    @Test void names() { new Kit().names(); }

    // record: -run KitTest.deep
    // scenario: call limits
    static int left = 1500;
    @Test void deep() { // want: calls=1501; recorded=1000
        if (left-- > 0) deep();
    }

    @Test void fails() { assertEquals(2, new Kit().failing()); }

    @Test void speed() { new Kit().busy(); }
}
