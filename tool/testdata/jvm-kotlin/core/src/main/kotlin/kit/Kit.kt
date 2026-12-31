package kit

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import java.io.IOException
import java.util.concurrent.FutureTask
import kotlin.system.exitProcess

/** What every adapter has to get right. codetrace adapter test compares a recording with the comments. */
class Kit {
    // record: -pkg :core -run KitTest.all -redact ^(token|breakToken)$

    fun all() {
        early(1)
        branch(2)
        taken(3)
        skipped(1)
        joined(1)
        lines(true, intArrayOf(1, 2))
        back(1)
        loop()
        nested()
        squares(listOf(0, 1, 2, 3))
        down(3)
        closures()
        caught()
        swallowed()
        cleanup()
        tasks()
        async()
        values(Order("A-1", listOf(1, 2)), null)
        objects()
        guarded()
        for (i in 0 until 1500) tiny(i)
    }

    // scenario: early return
    fun early(n: Int): String {
        if (n > 0) {
            return "early" // want: yes
        }
        return "late" // want: no
    }

    // scenario: branches
    fun branch(n: Int): String = when (n) { // want: calls=1; n=2; returns="two"
        1 -> "one" // want: no
        2 -> "two" // want: yes
        else -> "more" // want: no
    }

    fun taken(n: Int): Int { // want: calls=1; returns=2
        if (n == 1) {
            return 1 // want: no
        } else if (tail() == 1) { // want: yes; makes=Kit.tail
            return 2 // want: yes
        } else if (tail() == 2) { // want: no
            return 3 // want: no
        }
        return 4 // want: no
    }
    fun skipped(n: Int): Int { // want: calls=1; returns=4
        if (n == 1) {
            tail() // want: yes
        } else if (tail() == 1) { // want: no
            tail() // want: no
        }
        return 4 // want: yes
    }
    fun back(n: Int): Int { // want: calls=1; returns=1
        try {
            if (n == 1) {
                return n // want: yes
            }
        } finally {
            if (tail() == 1) {
                tail() // want: yes
            } else {
                tail() // want: no
            }
        }
        return 5 // want: no
    }
    fun joined(n: Int): Int { // want: calls=1; returns=6
        try {
            when (n) {
                1 -> {
                    if (tail() == 2) {
                        tail() // want: no
                    }
                }
                else -> {
                    tail() // want: no
                }
            }
        } finally {
            tail() // want: yes
        }
        return 6 // want: yes
    }
    fun lines(yes: Boolean, a: IntArray): Int { // want: calls=1; returns=4
        var n = if (yes)
            tail() // want: yes
        else
            a[0] // want: no
        val m: Int? = if (yes)
            tail() // want: yes
        else
            a[1] // want: no
        n += m ?: 5
        if (n == 9
            && a[0] == 1 // want: no
            || a[1] == 2) { // want: yes
            if (n == 1) {
                tail() // want: no
            } else {
                for (i in 0 until 0) { // want: rounds=0
                    tail() // want: no
                }
            }
            n = 4 // want: yes
        }
        return n // want: yes
    }

    // scenario: loop rounds
    fun loop(): Int { // want: returns=1
        var sum = 0
        for (i in 0 until 9) { // want: rounds=4
            if (i == 0) { // want: each
                continue
            }
            if (i == 3) {
                break // want: yes
            }
            if (sum == 0) {
                sum += i // want: yes
            }
        }
        var n = 0
        while (n
            .plus(1) < 4 // want: each
        ) {
            n++
        }
        do {
            n++
        } while (n
            .plus(1) < 7 // want: each
        )
        do {
            if (n++ == 7) {
                continue // want: yes
            }
        } while (tail() + n < 10) // want: each; makes=Kit.tail
        return sum // want: yes
    }

    // scenario: nested loops
    fun nested(): Int {
        var n = 0
        for (i in 0 until 3) { // want: rounds=3
            for (j in 0 until i) { // want: rounds=3
                n++ // want: n=3
            }
        }
        return n
    }

    // scenario: loop in an expression
    fun squares(ns: List<Int>): List<Int> { // want: returns=[1, 4, 9]
        return ns.filter {
            it > 0 // want: each
        }.map { // want: rounds=3
            val n = it
            n * n // want: each
        }
    }

    // scenario: recursion
    fun down(n: Int): Int { // want: calls=4; returns=0; returns=3
        if (n == 0) {
            return 0 // want: yes
        }
        return down(n - 1) + 1 // want: yes; makes=Kit.down
    }

    // scenario: closures
    fun closures(): Int { // want: calls=1; returns=5
        val base = "a".length // want: base=1
        val add = { x: Int -> // want: calls=2; under=Kit.closures; x=2; returns=3
            x + base // want: yes
        }
        return add(1) + add(2) // want: makes=Kit.closures.lambda1
    }

    // scenario: thrown
    fun thrown(): Int { // want: throws="IOException: broken"
        broken() // want: left
        return tail() // want: no
    }
    fun broken() { // want: throws="IOException: broken"; under=Kit.thrown
        if (tail() == 1) {
            throw IOException("broken") // want: left
        }
        tail() // want: no
    }
    fun tail() = 1

    // scenario: caught
    fun caught(): String { // want: returns="caught"
        try {
            thrown()
            return "not" // want: no
        } catch (e: IOException) {
            return "caught" // want: yes
        }
    }

    // scenario: swallowed by a library
    fun swallowed(): String {
        val task = FutureTask<Int> { // want: throws="IllegalStateException: loud"; under=Kit.swallowed
            throw IllegalStateException("loud") // want: left
        }
        task.run() // want: yes
        val s = "${task.isDone}." // want: s="true."
        return s // want: yes
    }

    // scenario: cleanup
    fun cleanup(): Int {
        var n = 0
        try {
            try {
                thrown() // want: yes
                n = 5 // want: no
            } finally {
                n++ // want: n=1
            }
        } catch (e: IOException) {
            n++ // want: n=2
        }
        return n // want: yes
    }

    // scenario: tasks
    fun tasks() = runBlocking {
        for (i in 0 until 2) {
            launch(Dispatchers.Default) { // want: task; calls=2; under=Kit.tasks.lambda1
                part(i) // want: yes
            }
        }
    }
    fun part(n: Int) = n * 2 // want: calls=2; under=Kit.tasks.lambda2; returns=2

    // scenario: async
    fun async() = runBlocking {
        val a = later(1) // want: waits; a=2
        a + later(2) // want: waits
    }
    suspend fun later(n: Int): Int { // want: calls=2; under=Kit.async.lambda1; returns=2; returns=4
        delay(5) // want: waits
        return n * 2 // want: yes
    }

    class Order(val id: String, val rows: List<Int>)

    // scenario: values
    fun values(o: Order, none: Order?): Map<String, Int>? { // want: o={id: "A-1", rows: [1, 2]}; none=null; returns=map{"rows": 2}
        val rows = o.rows.size // want: rows=2
        val text = "a \"b\"\n" // want: text="a \"b\"\n"
        val ok = text != o.id // want: ok=true
        return if (ok && none == null) mapOf("rows" to rows) else null
    }

    // scenario: objects
    data class Parcel(var state: String)
    fun objects() {
        val a = Parcel("new")
        val b = Parcel("new")
        alias(a, a)
        apart(a, b)
        a.state = "sent"
        apart(a, b)
    }
    fun alias(p: Parcel, q: Parcel) {} // want: same=p,q
    fun apart(p: Parcel, q: Parcel) {} // want: other=p,q; between=state="sent"

    // scenario: redaction
    fun token(): String { // want: returns=‹redacted›
        return "kit".uppercase() + "-SECRET" // want: secret=KIT-+SECRET
    }
    fun breakToken() { // want: throws="IllegalStateException: ‹redacted›"
        try {
            inner()
        } catch (e: IllegalArgumentException) {
            throw IllegalStateException(e)
        }
    }
    fun inner() { throw IllegalArgumentException("kit".uppercase() + "-SECRET") } // want: throws="IllegalArgumentException: ‹redacted›"
    fun through() { breakToken() } // want: throws="IllegalStateException: ‹redacted›"
    fun guarded(): Int {
        try {
            if (token().length > 0) {
                through()
            }
            return 0
        } catch (e: IllegalStateException) {
            val seen: Exception? = e // want: seen="IllegalStateException: ‹redacted›"
            return if (seen == null) 2 else 1 // want: yes
        }
    }

    // scenario: call limits
    fun tiny(n: Int) = n + 1 // want: calls=1500; recorded=1000

    // record: -pkg :core -run KitTest.slow -timeout 15s

    // scenario: timeout
    fun slow() { // want: late; calls=1
        stuck() // want: yes
        part(1) // want: no
    }
    fun stuck() {
        part(1) // want: yes
        Thread.sleep(300_000)
        part(2) // want: unknown
    }

    // record: -pkg :core -run KitTest.exits

    // scenario: process exit
    fun exits() {
        for (i in 0 until 1500) counts(i)
        leave()
        counts(0) // want: no
    }
    fun counts(n: Int) = n // want: calls=1500; recorded=1000
    fun leave() { exitProcess(3) }

    // record: -pkg :core -run KitTest.names -redact \Wtoken|\bpin\b|^key$|\dcode

    // scenario: names to redact
    fun names(): Int {
        val m = sortedMapOf("étoken" to 1, "épin" to 2, "KEY" to 3, "3code" to 4, "key\n" to 5, "٣code" to 6) // want: m=map{"3code": ‹redacted›, "KEY": ‹redacted›, "key\n": 5, "épin": ‹redacted›, "étoken": ‹redacted›, "٣code": 6}
        return m.size
    }

    // record: -pkg :core -run KitTest.fails

    // scenario: failed test
    fun failing() = 1 // want: test=failed; returns=1

    // record: -pkg :core -run KitTest.speed

    // scenario: speed
    fun busy(): Int { // want: fast; returns=4754000
        var sum = 0
        for (n in 0 until 2000) sum += row(n)
        return sum
    }
    fun row(n: Int): Int { // want: calls=2000; recorded=1000
        var sum = 0
        for (i in 0 until if (n < 1000) 2 else 98) {
            sum += step(i)
        }
        return sum
    }
    fun step(n: Int) = n // want: calls=100000; recorded=1000
}
