package traps;

import static org.junit.jupiter.api.Assertions.assertEquals;

import org.junit.jupiter.api.Test;

class ThingsTest {
    @Test void life() { Things.life(); }
    @Test void finals() { Things.finals(); }
    @Test void equal() { Things.equal(); }
    @Test void shadow() { Things.shadow(); }
    @Test void ends() throws Exception { Things.ends(); }
    @Test void reuse() { Things.reuse(); }
    @Test void together() throws Exception { assertEquals(80, Things.together()); }
}
