package kit

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class KitTest {
    @Test
    fun all() = Kit().all()

    @Test
    fun slow() = Kit().slow()

    @Test
    fun exits() = Kit().exits()

    @Test
    fun names() { Kit().names() }

    @Test
    fun fails() = assertEquals(2, Kit().failing())

    @Test
    fun speed() { Kit().busy() }
}
