package shop

import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Nested
import org.junit.jupiter.api.Test

class TrapsTest {
    @Test
    fun code() = runBlocking {
        assertEquals(listOf(5), mapped())
        assertEquals(listOf("a", "bb"), sorted(listOf("bb", "a")))
        val w = Watched()
        w.n = 4
        assertEquals(8, w.seen)
        assertEquals(-1, lengthOr(null))
        assertEquals(3, lengthOr("abc"))
        assertEquals(3, steps(1))
        assertEquals(12, collects())
        assertEquals(1, cancelled())
        assertEquals(42, counted())
        assertEquals(3, computed { it.length })
        assertEquals(Meters(6), Meters(5).next())
        assertEquals(9, account())
    }

    @Test
    fun lambdas() = runBlocking {
        assertEquals(15, given())
        assertEquals(4, inline())
    }

    @Nested
    inner class `when empty` {
        @Test
        fun `it is 1_5 big`() {
            assertEquals(4, twice(2))
        }
    }
}
