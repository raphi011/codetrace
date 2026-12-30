"""What a recording can get wrong."""
import asyncio
import enum
import threading
from collections import namedtuple
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager, suppress


class Lazy:
    """Reading it runs code, which a recorder must not do."""

    ran = []

    def __init__(self, n):
        self.n = n
        self.__hidden = n * 2

    @property
    def loaded(self):
        self.ran.append("loaded")
        return 1

    def __getattr__(self, name):
        self.ran.append(name)
        raise AttributeError(name)

    def __repr__(self):
        self.ran.append("repr")
        return "Lazy"

    def __iter__(self):
        self.ran.append("iter")
        return iter(())

    def __eq__(self, other):
        self.ran.append("eq")
        return True

    __hash__ = None

    def hidden(self):
        self.__hidden += 1
        return self.__hidden


class Color(enum.Enum):
    RED = 1


Point = namedtuple("Point", "x y")


# ---- generators

def count(n):
    try:
        for i in range(n):
            yield i
    finally:
        done.append(n)


done = []


def first(n):
    for i in count(n):
        if i == 1:
            return i
    return None


def both(n):
    yield from count(n)
    got = yield "end"
    return got


def talk():
    g = both(1)
    out = [next(g), next(g)]
    try:
        g.send("bye")
    except StopIteration as e:
        out.append(e.value)
    return out


def broken(n):
    yield n
    raise ValueError("broken")


def drain():
    total = 0
    try:
        for x in broken(3):
            total += x
    except ValueError:
        total += 100
    return total


def outside(xs):
    squares = (x * x for x in xs if x)
    return consume(squares)


def consume(xs):
    return sum(xs)


@contextmanager
def opened(name):
    done.append("open " + name)
    try:
        yield name
    finally:
        done.append("close " + name)


def managed():
    with opened("a") as a, suppress(KeyError):
        lookup({}, a)
        done.append("never")
    with suppress(ZeroDivisionError):
        1 / 0
    return a


def lookup(d, k):
    return d[k]


# ---- exceptions

def swallowed():
    x = Fails()
    has = hasattr(x, "value")
    if not has:
        return "none"
    return "some"


class Fails:
    @property
    def value(self):
        raise AttributeError("no value")


def again():
    try:
        try:
            lookup({}, "a")
        except KeyError:
            done.append("inner")
            raise
        finally:
            done.append("finally")
    except LookupError as e:
        return type(e).__name__


def chained():
    try:
        lookup({}, "b")
    except KeyError as e:
        raise RuntimeError(
            "chained"
        ) from e


def groups():
    try:
        raise ExceptionGroup("two", [ValueError(1), TypeError(2)])
    except* ValueError:
        done.append("value")
    except* TypeError:
        done.append("type")


# ---- names and shapes

def twice(f):
    def inner(*args, **kwargs):
        return f(*args, **kwargs) + f(*args, **kwargs)

    return inner


@twice
def add(a, /, b=1, *rest, c=2, **more):
    return a + b + sum(rest) + c + sum(more.values())


def pick(x):
    match x:
        case {"kind": "a", **rest}:
            return rest
        case Point(x=0, y=y) if y > 1:
            return y
        case [first, *others]:
            return others
        case str():
            return "text"
    return None


def loops(rows):
    seen = [
        cell
        for row in rows
        if row
        for cell in row
        if cell != 2
    ]
    table = {k: v for k, v in zip("ab", seen)}
    while rows:
        if not (top := rows.pop()):
            continue
        if top[0] == 9:
            break
    else:
        seen.append("else")
    return seen, table


def nested(n):
    def down(k):
        return k and down(k - 1)

    pair = (lambda: 1), (lambda: 2)
    return down(n), pair[0]() + pair[1]()


def many(n):
    total = 0
    for i in range(n):
        total += small(i)
    return total


def small(i):
    return tiny(i)


def tiny(i):
    return i % 2


def deep(n):
    return deep(n + 1)


# ---- threads and tasks

class Counter:
    def __init__(self):
        self.n = 0
        self.lock = threading.Lock()

    def add(self, k):
        with self.lock:
            self.n += k
        return self.n


def threads():
    c = Counter()
    ts = [threading.Thread(target=c.add, args=(k,)) for k in (1, 2)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    with ThreadPoolExecutor(1) as pool:
        pool.submit(c.add, 3).result()
    return c.n


async def fetch(name, wait):
    await asyncio.sleep(wait)
    if name == "bad":
        raise ValueError(name)
    return name.upper()


async def ticks(n):
    for i in range(n):
        await asyncio.sleep(0)
        yield i


async def gathered():
    a = await fetch("a", 0)
    rest = await asyncio.gather(fetch("b", 0.01), fetch("bad", 0), return_exceptions=True)
    seen = [i async for i in ticks(2)]
    try:
        await fetch("bad", 0)
        seen.append("never")
    except ValueError:
        seen.append("caught")
    slow = asyncio.create_task(fetch("slow", 60))
    await asyncio.sleep(0)
    slow.cancel()
    with suppress(asyncio.CancelledError):
        await slow
    async with asyncio.timeout(5):
        seen.append(await asyncio.wait_for(fetch("c", 0), 1))
    return a, len(rest), seen


def close():
    g = count(5)
    next(g)
    g.close()
    h = count(6)
    next(h)
    del h
    return list(done)
