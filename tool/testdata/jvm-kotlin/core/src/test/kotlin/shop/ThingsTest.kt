package shop

import org.junit.jupiter.api.Test

/** Names that a value has to be read with. */
class ThingsTest {
    interface Gate { fun pay(n: Int): Int }
    class Till(val gate: Gate) { var sum = 0; fun pay(n: Int) { sum += gate.pay(n) } }
    private fun look(a: Any?) {}

    @Test
    fun `rejects (an order`() {
        class Fake(var paid: Int) : Gate { override fun pay(n: Int): Int { paid += n; return n } }
        val f = Fake(0)
        val t = Till(f)
        t.pay(3)
        look(listOf(f, t))
    }

    @Test
    fun `it's 1) paid - or not`() {
        class Fake(var paid: Int) : Gate { override fun pay(n: Int): Int { paid += n; return n } }
        val f = Fake(0)
        val t = Till(f)
        t.pay(3)
        look(listOf(f, t))
    }

    @Test
    fun `pays (an order), and more`() {
        class Fake(var paid: Int) : Gate { override fun pay(n: Int): Int { paid += n; return n } }
        val f = Fake(0)
        val t = Till(f)
        t.pay(3)
        look(listOf(f, t))
    }
}
