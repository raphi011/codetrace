package shop

import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class EarlyTest {
    @Test
    fun again() = runBlocking { assertEquals(3, shop.again()) }

    @Test
    fun twice() = runBlocking { assertEquals(12, twiceHanded()) }

    @Test
    fun calls() = runBlocking { assertEquals(6, shop.calls()) }

    @Test
    fun left() = runBlocking { assertEquals(7, shop.left()) }
}
