package shop

import kotlin.concurrent.thread
import kotlin.coroutines.intrinsics.COROUTINE_SUSPENDED
import kotlin.coroutines.intrinsics.suspendCoroutineUninterceptedOrReturn
import kotlin.coroutines.resume
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext

/** Goes on in another thread before this one has left the call. That can always happen, and here it has to. */
suspend inline fun handed(n: Int, crossinline stay: (Thread) -> Unit): Int = suspendCoroutineUninterceptedOrReturn { c ->
    stay(thread(isDaemon = true) { c.resume(n) })
    COROUTINE_SUSPENDED
}

/** The other thread suspends it again, before the first has said that it did. */
suspend fun again(): Int {
    val a = handed(1) { it.join() } // first
    delay(5) // then
    val b = handed(2) { it.join() } // once more
    return a + b
}

/** Two others have it before the first has left. */
suspend fun twiceHanded(): Int {
    val a = handed(3) { it.join() } // outer
    val b = handed(4) { it.join() } // inner
    return a * b
}

/** Hands its continuation on, and has not left when its caller goes on. */
suspend fun handsOn(n: Int): Int = handed(n) { it.join() } // it leaves

suspend fun calls(): Int {
    val a = handsOn(5) // hands on
    delay(5) // then
    return a + 1
}

/** The first thread never leaves it: the program ends before. */
suspend fun stays(): Int {
    val a = handed(6) { idle() } // stays
    return a + 1
}

fun idle() {
    Thread.sleep(300_000)
}

suspend fun left(): Int = withContext(Dispatchers.Default) { stays() }
