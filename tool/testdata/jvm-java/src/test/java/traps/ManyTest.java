package traps;

import static org.junit.jupiter.api.Assertions.*;

import org.junit.jupiter.api.*;

@TestMethodOrder(MethodOrderer.MethodName.class)
class ManyTest {
    @Test void aDrives() { assertEquals(2873750, Many.drive(2000)); }
    @Test void bGuards() { assertEquals(1, Many.guarded()); }
    @Test void cPasses() { assertThrows(IllegalStateException.class, Many::pass); }
    @Test void dStarts() throws Exception { assertEquals(505515, Many.threads()); }
    @Test void eIsLate() {
        assertEquals(2, Many.late());
        assertEquals(999, Many.drive(3) + 996);
    }
}
