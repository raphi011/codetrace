package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The same doubts in Python: what a queue, a future, a pool or a loop got from someone.
func TestTallyPythonDoubts(t *testing.T) {
	dir := pythonProject(t, "python-kit", true)
	must(os.WriteFile(filepath.Join(dir, "shop.py"), []byte(`import asyncio
import queue
import threading
from concurrent.futures import ThreadPoolExecutor

pool = ThreadPoolExecutor(1)
jobs = queue.Queue()


def mark():
    return 1


def plain():
    return 0


def submit():
    return pool.submit(mark)


def submit_plain():
    return pool.submit(plain)


def on_done(f):
    f.add_done_callback(lambda _: mark())


def timer():
    t = threading.Timer(0.01, mark)
    t.start()
    return t


def work():
    while (f := jobs.get()) is not None:
        f()


def give():
    jobs.put(lambda: mark())


async def awork(q):
    while (f := await q.get()) is not None:
        f()


def agive(q):
    q.put_nowait(lambda: mark())


def later():
    asyncio.get_running_loop().call_later(0.001, mark)


def many():
    for _ in range(1100):
        soon()


def soon():
    asyncio.get_running_loop().call_soon(mark)


def send():
    jobs.put(mark)


def shadowed():
    while (mark := jobs.get()) is not None:
        mark()


def told():
    while (f := jobs.get()) is not None:
        f()  # such as mark()


def beside():
    while (f := jobs.get()) is not None:
        f() if f else mark()
`), 0o600))
	must(os.WriteFile(filepath.Join(dir, "test_shop.py"), []byte(`import asyncio
import threading
from concurrent.futures import Future

import shop


def test_pool():
    shop.submit_plain().result()
    shop.submit().result()
    shop.plain()
    shop.timer().join()
    shop.plain()


def test_done():
    f = Future()
    shop.on_done(f)
    f.set_result(1)


def test_queue():
    t = threading.Thread(target=shop.work)
    t.start()
    shop.give()
    shop.plain()
    shop.jobs.put(None)
    t.join()


def test_shadowed():
    shop.send()
    shop.jobs.put(None)
    shop.shadowed()


def test_told():
    shop.send()
    shop.jobs.put(None)
    shop.told()


def test_beside():
    shop.send()
    shop.jobs.put(None)
    shop.beside()


async def queued():
    q = asyncio.Queue()
    t = asyncio.create_task(shop.awork(q))
    await asyncio.sleep(0)
    shop.agive(q)
    shop.plain()
    q.put_nowait(None)
    await t


def test_aqueue():
    asyncio.run(queued())


async def over():
    shop.many()
    shop.later()
    await asyncio.sleep(0.05)


def test_over():
    asyncio.run(over())
`), 0o600))
	for test, truth := range map[string]map[string]string{
		"test_pool":     {"test_shop.test_pool": "2?", "shop.submit_plain": "0?", "shop.submit": "1?", "shop.plain": "0? 0? 0?", "shop.timer": "1?"},
		"test_done":     {"test_shop.test_done": "1", "shop.on_done": "1?", "shop.on_done.lambda1": "1"},
		"test_shadowed": {"test_shop.test_shadowed": "1", "shop.send": "?", "shop.shadowed": "1"},
		"test_told":     {"test_shop.test_told": "1", "shop.send": "?", "shop.told": "1"},
		"test_beside":   {"test_shop.test_beside": "1", "shop.send": "?", "shop.beside": "1"},
		"test_queue":    {"test_shop.test_queue": "1?", "shop.work": "1", "shop.give": "1?", "shop.give.lambda1": "1", "shop.plain": "0?"},
		"test_aqueue":   {"test_shop.test_aqueue": "1", "test_shop.queued": "1", "shop.awork": "1", "shop.agive": "1?", "shop.agive.lambda1": "1", "shop.plain": "0?"},
	} {
		everyNumber(t, recorded(t, "-lang", "python", "-dir", dir, "-run", test), "shop.mark", truth)
	}
	// Some callbacks are only counted.
	tr := recorded(t, "-lang", "python", "-dir", dir, "-run", "test_over")
	for name, n := range map[string]text{"shop.later": "1", "shop.many": "1100", "shop.soon": "1", "test_shop.over": "1101"} {
		for _, k := range []text{"0", "1", "100", "1000", "1100", "1101"} {
			if err := tr.prove(&Ev{Call: call(t, tr, name), Check: "calls", Fn: "shop.mark", Value: k}); err == nil && k != n {
				t.Errorf("%s: %s passes, and it made %s", name, k, n)
			}
		}
	}
}

func TestTallyKotlin(t *testing.T) {
	if apartJVM(t, "gradle") {
		return
	}
	dir := jvmProject(t, "jvm-kotlin", "gradle")
	put := func(name, text string) {
		must(os.WriteFile(filepath.Join(dir, "core/src", name), []byte(text), 0o600))
	}
	put("main/kotlin/shop/Desk.kt", `package shop

import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.flow.Flow
import java.util.Timer
import java.util.TimerTask
import java.util.concurrent.*

class Desk {
    val jobs = Channel<() -> Unit>(10)

    fun mark() = 1
    fun plain() = 0
    fun got(n: Int) { mark() }

    fun fire(s: CoroutineScope): Job = s.launch { delay(1); mark() }
    fun listen(s: CoroutineScope, f: Flow<Int>): Job = f.onEach { mark() }.launchIn(s)
    fun listenRef(s: CoroutineScope, f: Flow<Int>): Job = f.onEach(::got).launchIn(s)
    fun tick(d: CountDownLatch) {
        Timer(true).schedule(object : TimerTask() { override fun run() { mark(); d.countDown() } }, 5)
    }
    suspend fun work() { for (j in jobs) j() }
    fun offer() { jobs.trySend { mark() } }
    fun onEnd(j: Job) { j.invokeOnCompletion { mark() } }
    fun watch(f: CompletableFuture<Int>) { f.thenAccept { mark() } }
    fun done(f: CompletableFuture<Int>) { f.complete(1) }
    fun submit(p: ExecutorService): Future<*> = p.submit { mark() }
    fun give(l: MutableList<() -> Unit>) { l.add(::note) }
    fun note() { mark() }
    fun shadowed(l: List<() -> Unit>) { for (note in l) note() }
    fun told(l: List<() -> Unit>) {
        for (f in l) f() // such as note()
    }
}
`)
	put("test/kotlin/shop/DeskTest.kt", `package shop

import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import kotlinx.coroutines.flow.Flow
import org.junit.jupiter.api.Test
import java.util.concurrent.*

class DeskTest {
    @Test fun listens(): Unit = runBlocking { val s = Desk(); s.listen(this, flowOf(1, 2, 3)).join(); s.plain() }
    @Test fun refers(): Unit = runBlocking { val s = Desk(); s.listenRef(this, flowOf(1, 2)).join(); s.plain() }
    @Test fun warm(): Unit = runBlocking {
        val s = Desk(); val c = CoroutineScope(Dispatchers.Default.limitedParallelism(1))
        s.fire(c).join(); s.listen(c, flow { delay(2); emit(1) }).join(); s.listenRef(c, flow { delay(2); emit(1) }).join(); s.plain()
    }
    @Test fun ticks() { val s = Desk(); val d = CountDownLatch(1); s.tick(d); d.await(); s.plain() }
    @Test fun works() = runBlocking {
        val s = Desk(); val w = launch { s.work() }; yield()
        s.offer(); s.plain(); s.jobs.close(); w.join()
    }
    @Test fun ends() = runBlocking { val s = Desk(); val j = launch { delay(5) }; s.onEnd(j); s.plain(); j.join() }
    @Test fun pooled() {
        val s = Desk(); val j = Job()
        Pools.old.submit { s.onEnd(j) }.get(); Pools.old.submit { s.plain(); j.complete() }.get(); s.plain()
    }
    @Test fun shadows() { val s = Desk(); val l = mutableListOf<() -> Unit>(); s.give(l); s.shadowed(l) }
    @Test fun tells() { val s = Desk(); val l = mutableListOf<() -> Unit>(); s.give(l); s.told(l) }
    @Test fun watches() { val s = Desk(); val f = CompletableFuture<Int>(); s.watch(f); s.plain(); s.done(f) }
    @Test fun submits() { val s = Desk(); val p = Executors.newSingleThreadExecutor(); 
        s.plain()
        s.submit(p).get()
        s.submit(p).get()
        s.plain(); p.shutdown()
    }
}

object Pools { val old: ExecutorService = Executors.newSingleThreadExecutor() }
`)
	for test, truth := range map[string]map[string]string{
		"listens": {"shop.DeskTest.listens": "3", "shop.DeskTest.listens.lambda1": "3?", "shop.Desk.listen": "3?", "shop.Desk.listen.lambda1": "1?", "shop.Desk.plain": "0"},
		"refers":  {"shop.DeskTest.refers": "2", "shop.DeskTest.refers.lambda1": "2?", "shop.Desk.listenRef": "2?", "shop.Desk.got": "1?", "shop.Desk.plain": "0"},
		"warm": {"shop.DeskTest.warm": "3?", "shop.DeskTest.warm.lambda1": "3?", "shop.DeskTest.warm.lambda2": "1?", "shop.DeskTest.warm.lambda3": "1?", "shop.Desk.fire": "1?", "shop.Desk.fire.lambda1": "1?",
			"shop.Desk.listen": "1?", "shop.Desk.listen.lambda1": "1?", "shop.Desk.listenRef": "1?", "shop.Desk.got": "1?", "shop.Desk.plain": "0"},
		"ticks":   {"shop.DeskTest.ticks": "1?", "shop.Desk.tick": "1?", "shop.Desk.tick.run": "1", "shop.Desk.plain": "0"},
		"works":   {"shop.DeskTest.works": "1", "shop.DeskTest.works.lambda1": "1", "shop.DeskTest.works.lambda2": "1", "shop.Desk.work": "1", "shop.Desk.offer": "1?", "shop.Desk.offer.lambda1": "1", "shop.Desk.plain": "0?"},
		"ends":    {"shop.DeskTest.ends": "1", "shop.DeskTest.ends.lambda1": "1?", "shop.DeskTest.ends.lambda2": "0?", "shop.Desk.onEnd": "1?", "shop.Desk.onEnd.lambda1": "1", "shop.Desk.plain": "0?"},
		"pooled":  {"shop.DeskTest.pooled": "1", "shop.DeskTest.pooled.lambda1": "1?", "shop.DeskTest.pooled.lambda2": "1", "shop.Desk.onEnd": "1?", "shop.Desk.onEnd.lambda1": "1", "shop.Desk.plain": "0? 0"},
		"shadows": {"shop.DeskTest.shadows": "1", "shop.Desk.give": "?", "shop.Desk.shadowed": "1", "shop.Desk.note": "1"},
		"tells":   {"shop.DeskTest.tells": "1", "shop.Desk.give": "?", "shop.Desk.told": "1", "shop.Desk.note": "1"},
		"watches": {"shop.DeskTest.watches": "1", "shop.Desk.watch": "1", "shop.Desk.watch.lambda1": "1", "shop.Desk.plain": "0", "shop.Desk.done": "1?"},
		"submits": {"shop.DeskTest.submits": "2", "shop.Desk.submit": "1", "shop.Desk.submit.lambda1": "1", "shop.Desk.plain": "0"},
	} {
		everyNumber(t, recorded(t, "-dir", dir, "-pkg", ":core", "-run", "DeskTest."+test), "shop.Desk.mark", truth)
	}
}

func TestTallyCSharp(t *testing.T) {
	if apartDotnet(t) {
		return
	}
	dir := csharpProject(t)
	put := func(name, text string) {
		f := filepath.Join(dir, "test/Traps", name)
		must(os.WriteFile(f, []byte(text), 0o600))
		t.Cleanup(func() { os.Remove(f) }) // others use the project, too
	}
	put("Desk.cs", `using System.Collections.Concurrent;
namespace DeskApp;

public class Desk
{
    readonly BlockingCollection<Action> jobs = new();
    public int Mark() => 1;
    public int Plain() => 0;
    public Task Run() => Task.Run(() => Mark());
    public void Tock(ManualResetEventSlim d)
    {
        var t = new System.Timers.Timer(5) { AutoReset = false };
        t.Elapsed += (_, _) => { Mark(); d.Set(); };
        t.Start();
    }
    public void Await(Task t) => t.GetAwaiter().OnCompleted(() => Mark());
    public void Work() { foreach (var j in jobs.GetConsumingEnumerable()) j(); }
    public void Give() => jobs.Add(() => Mark());
    public void End() => jobs.CompleteAdding();
    public void OnCancel(CancellationToken t) => t.Register(() => Mark());
    public void Stop(CancellationTokenSource c) => c.Cancel();
    public void Arm(Timer t) => t.Change(5, Timeout.Infinite);
    readonly Queue<Func<int>> given = new();
    public void Send() => given.Enqueue(Mark);
    public void Told()
    {
        while (given.TryDequeue(out var f)) f(); // such as Mark()
    }
    public void Beside() { while (given.TryDequeue(out var f)) if (f == null) Mark(); else f(); }
}
`)
	put("DeskTest.cs", `using Xunit;
namespace DeskApp;

public class DeskTest
{
    [Fact] public async Task Runs() { var s = new Desk(); s.Plain(); await s.Run(); s.Plain(); }
    [Fact] public void Tocks() { var s = new Desk(); var d = new ManualResetEventSlim(); s.Tock(d); d.Wait(); s.Plain(); }
    [Fact] public async Task Awaits() { var s = new Desk(); var a = new TaskCompletionSource(); s.Await(a.Task); s.Plain(); a.SetResult(); await Task.Delay(30); }
    [Fact] public void Works() { var s = new Desk(); var t = new Thread(s.Work); t.Start(); s.Give(); s.Plain(); s.End(); t.Join(); }
    [Fact] public void Arms() { var s = new Desk(); var d = new ManualResetEventSlim(); using var t = new Timer(_ => { s.Mark(); d.Set(); }); s.Arm(t); d.Wait(); s.Plain(); }
    [Fact] public void Tells() { var s = new Desk(); s.Send(); s.Told(); }
    [Fact] public void Besides() { var s = new Desk(); s.Send(); s.Beside(); }
    [Fact] public void Cancels() { var s = new Desk(); var c = new CancellationTokenSource(); s.OnCancel(c.Token); s.Plain(); s.Stop(c); s.Plain(); }
}
`)
	for test, truth := range map[string]map[string]string{
		"Runs":    {"DeskTest.Runs": "1", "Desk.Run": "1", "Desk.Run.lambda1": "1", "Desk.Plain": "0"},
		"Tocks":   {"DeskTest.Tocks": "1?", "Desk.Tock": "1?", "Desk.Tock.lambda1": "1", "Desk.Plain": "0"},
		"Awaits":  {"DeskTest.Awaits": "1", "Desk.Await": "1?", "Desk.Await.lambda1": "1", "Desk.Plain": "0?"},
		"Works":   {"DeskTest.Works": "1", "Desk.Work": "1", "Desk.Give": "1?", "Desk.Give.lambda1": "1", "Desk.Plain": "0?", "Desk.End": "0?"},
		"Arms":    {"DeskTest.Arms": "1?", "DeskTest.Arms.lambda1": "1", "Desk.Arm": "1?", "Desk.Plain": "0"},
		"Tells":   {"DeskTest.Tells": "1", "Desk.Send": "?", "Desk.Told": "1"},
		"Besides": {"DeskTest.Besides": "1", "Desk.Send": "?", "Desk.Beside": "1"},
		"Cancels": {"DeskTest.Cancels": "1", "Desk.OnCancel": "1", "Desk.OnCancel.lambda1": "1", "Desk.Stop": "1?", "Desk.Plain": "0"},
	} {
		whole := map[string]string{}
		for name, n := range truth {
			whole["DeskApp."+name] = n
		}
		everyNumber(t, recorded(t, "-dir", dir, "-pkg", "Traps", "-run", "DeskTest."+test), "DeskApp.Desk.Mark", whole)
	}
}
