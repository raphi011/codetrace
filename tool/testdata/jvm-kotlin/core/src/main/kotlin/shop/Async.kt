package shop

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

suspend fun fetch(id: Int): String {
    delay(5)
    val name = read(id)
    return "$name!"
}

suspend fun read(id: Int): String {
    val s = "item $id"
    delay(1)
    return s
}

/** Hands its continuation on: nothing ever resumes it. */
suspend fun tail(id: Int): String = fetch(id)

suspend fun loop(n: Int): Int {
    var sum = 0
    for (i in 1..n) {
        delay(1)
        sum += i
    }
    return sum
}

suspend fun fail(sku: String): Int {
    delay(1)
    check(sku)
    return 1
}

suspend fun caught(): Int {
    val a = try {
        fail("ink")
    } catch (e: OutOfStock) {
        -1
    }
    return a
}

suspend fun never() {
    CompletableDeferred<Unit>().await()
}

suspend fun all(): List<String> = coroutineScope {
    val jobs = (1..2).map { id ->
        async(Dispatchers.Default) { fetch(id) }
    }
    jobs.awaitAll()
}

fun numbers() = flow {
    for (i in 1..2) {
        delay(1)
        emit(i)
    }
}

suspend fun collected(): List<Int> {
    val doubled = numbers().map { it * 2 }
    return doubled.toList()
}

suspend fun checkout(scope: CoroutineScope, cart: Cart): Result {
    if (cart.items.isEmpty()) return Result.Empty
    val job = scope.launch {
        read(7)
    }
    val names = all()
    val last = tail(3)
    val sum = loop(3)
    val bad = caught()
    val stuck = scope.launch { never() }
    delay(20)
    stuck.cancelAndJoin()
    CoroutineScope(Job()).launch(Dispatchers.Unconfined) { never() } // forgotten
    val seen = collected()
    val total = withContext(Dispatchers.IO) {
        cart.total + sum + bad
    }
    job.join()
    return Result.Paid(Cents(total))
}
