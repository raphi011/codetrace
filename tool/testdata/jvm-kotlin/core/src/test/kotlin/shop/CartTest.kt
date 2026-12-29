package shop

import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class CartTest {
    @Test
    fun `a cart describes itself`() {
        val cart = Cart.of("ada", Item("pen", Cents(350), 2), Item("ink", Cents(1000)))
        cart.limit = 500
        assertEquals("cart: PENX2, INKX1", cart.describe())
        assertEquals("small", size(cart))
        assertEquals(6, count(cart))
        assertEquals(1, checkAll(cart))
        assertEquals(1700, cart.total)
        assertEquals(100, cart.limit)
        assertEquals(0, Cart.printed)
    }

    @Test
    fun checksOut() = runBlocking {
        val cart = Cart.of("ada", Item("pen", Cents(350), 2))
        val r = checkout(this, cart)
        assertThrows(OutOfStock::class.java) { check("ink") }
        assertEquals(Result.Paid(Cents(705)), r)
    }
}
