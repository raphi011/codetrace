package shop

@JvmInline
value class Cents(val n: Long)

data class Item(val sku: String, val price: Cents, val count: Int = 1)

sealed interface Result {
    data class Paid(val total: Cents) : Result
    data object Empty : Result
}

class OutOfStock(val sku: String) : Exception("$sku is gone")

/** Prints itself, which a recording must never let it do. */
class Cart(val owner: String, private val apiToken: String) {
    val items = mutableListOf<Item>()
    val big by lazy { items.size > 10 }

    init {
        note("cart of $owner")
    }

    val total: Long
        get() = items.sumOf { it.price.n * it.count }

    var limit = 0
        set(value) {
            field = value.coerceAtMost(100)
        }

    override fun toString(): String {
        printed++
        return "cart"
    }

    companion object {
        var printed = 0

        fun of(owner: String, vararg items: Item): Cart {
            val cart = Cart(owner, "secret-1")
            items.forEach { item ->
                cart.items += item
            }
            return cart
        }
    }
}

fun note(text: String) {}

fun Cart.describe(prefix: String = "cart"): String {
    val names = items
        .filter { it.count > 0 }
        .map { item ->
            val n = "${item.sku}x${item.count}"
            n
        }
    return "$prefix: ${names.joinToString { it.uppercase() }}"
}

fun size(cart: Cart): String = when (cart.items.size) {
    0 -> "empty"
    in 1..3 -> {
        val s = "small"
        s
    }
    else -> "large"
}

inline fun <T> timed(name: String, block: () -> T): T {
    note(name)
    return block()
}

fun count(cart: Cart): Int {
    var sum = 0
    for (i in 0 until 3) {
        sum += i
    }
    for ((sku, _, count) in cart.items) {
        if (sku == "ink") continue
        sum += count
    }
    var left = 2
    do {
        left--
    } while (left > 0)
    fun local(x: Int): Int {
        return x + 1
    }
    return timed("count") {
        local(sum)
    }
}

fun check(sku: String) {
    if (sku == "ink") throw OutOfStock(sku)
}

fun checkAll(cart: Cart): Int {
    var bad = 0
    for (item in cart.items) {
        try {
            check(item.sku)
        } catch (e: OutOfStock) {
            bad++
        }
    }
    runCatching { check("ink") }
    return bad
}
