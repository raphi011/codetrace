package shop

import kotlin.properties.Delegates
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch

fun twice(n: Int): Int = n * 2

/** The library's functions are inlined, and the lambdas with them, into classes of their own. */
suspend fun mapped(): List<Int> {
    return flowOf(1, 2)
        .map { x ->
            val y = twice(x) // in map
            y + 1
        }
        .filter {
            twice(it) > 6 // in filter
        }
        .toList()
}

fun sorted(all: List<String>): List<String> {
    return all.sortedBy { s ->
        twice(s.length) // in sortedBy
    }
}

class Watched {
    var seen = 0
    var n: Int by Delegates.observable(0) { _, old, new ->
        seen = twice(new) + old // in observable
    }
}

fun lengthOr(s: String?): Int {
    s?.let {
        note("let")
        return it.length // in let
    }
    return -1
}

suspend fun slow(n: Int): Int {
    delay(2) // slow waits
    return n
}

suspend fun steps(n: Int): Int {
    val a = slow(n) // first wait
    val b = a + 1
    val c = slow(b) // second wait
    return a + c
}

fun ticks() = flow {
    for (i in 1..3) {
        emit(i)
        delay(3)
    }
}

suspend fun collects(): Int {
    var sum = 0
    ticks().flowOn(Dispatchers.Default).collect {
        sum += twice(it) // in collect
    }
    return sum
}

suspend fun cancelled(): Int = coroutineScope {
    var log = 0
    val job = launch {
        try {
            delay(10_000)
            log += 100
        } catch (e: CancellationException) {
            log += 1
            throw e // cancelled leaves
        }
    }
    delay(5)
    job.cancelAndJoin()
    log
}

fun counted(): Int {
    var n = 40
    val add = { by: Int ->
        n += by
        n
    }
    return add(2)
}

/** The compiler makes a function that hands f on as Java's interface. */
fun computed(f: (String) -> Int): Int? = hashMapOf<String, Int>().computeIfAbsent("key", f)

@JvmInline
value class Meters(val n: Int) {
    fun next(): Meters = Meters(n + 1)
}

class Account(val owner: String) {
    var token: String = ""
        get() {
            val raw = field
            return raw + "!"
        }
        set(value) {
            field = value
        }
}

fun account(): Int {
    val a = Account("bob")
    a.token = "secret-1"
    return a.token.length
}

/** What suspend lambdas are given, and one in the library's code that waits. */
suspend fun given(): Int {
    val pass: suspend (Int) -> Int = { x ->
        delay(1)
        twice(x)
    }
    var sum = 0
    flowOf(1, 2)
        .onEach {
            sum += it
        }
        .first { n ->
            n > 1
        }
    val waited = flowOf(5).map { v ->
        val w = slow(v)
        w + 1
    }.toList()
    return pass(3) + sum + waited[0]
}

fun inline(): Int {
    var n = 0
    java.io.StringReader("a\nb").buffered().useLines { ls ->
        for (l in ls) {
            n += l.length
        }
    }
    run loop@{
        listOf(1, 2, 3).forEach {
            if (it == 3) return@loop
            n++
        }
    }
    return n
}
