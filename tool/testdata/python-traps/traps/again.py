"""What a count of lines and calls doesn't show when it is wrong."""
import gc
import threading
import weakref
from collections import Counter, OrderedDict, deque
from decimal import Decimal
from pathlib import PurePosixPath
from types import SimpleNamespace


# ---- throws, rounds and yields

def step(bad):
    if bad:
        raise ValueError
    return 1


def retries(plan):
    got = []
    for bad in plan:
        try:
            step(bad)
            got.append("ok")
            got.append("still ok")
        except ValueError:
            got.append("failed")
    return got


def parsed(texts):
    out = []
    for text in texts:
        try:
            n = int(text)  # only the exception tells that it threw, and the next one can have the same id
            out.append(n)
        except ValueError:
            out.append(None)
    return out


def one(): return 1
def other(): return 2  # not called, but loading the file again runs its line


def letters():
    yield "a"
    yield "b"
    yield "c"


def across():
    g = letters()
    out = [next(g)]
    t = threading.Thread(target=lambda: out.append(next(g)))
    t.start()
    t.join()
    out.append(next(g))
    return out


async def numbers():
    yield
    yield


async def drained():
    return [x async for x in numbers()]


def chunks(read):
    seen = []
    while chunk := read():
        seen.append(chunk)
    return seen


def never(read):
    while (chunk := read()) and (size := len(chunk)):
        return size
    return 0


# ---- expressions that another call runs

def add(it):
    n = 0
    for x in it:
        n += x
    return n


def passed(xs):
    squares = (x * x for x in xs)
    return add(squares)


def down(n, it):
    total = add(it) if it else 0
    if n == 0:
        return total
    return total + down(n - 1, (n * 10 + i for i in range(n)))


def halves(xs):
    return (x / 2 for x in xs)


def later(xs):
    return add(halves(xs))


# ---- places that are easy to get wrong

def classes(flag, n):
    class Kept:
        """In a function."""
        if flag:
            a = 1
        else:
            a = 2
        for i in range(n):
            if i:
                b = i
        try:
            c = int("x")
            d = 1
        except ValueError:
            c = 3

        def size(self):
            return self.a + self.c

    return Kept().size()


def broken(got):
    try:
        class Never:
            got.append("before")
            step(1)
            got.append("after")
    except ValueError:
        got.append("caught")
    return got


def popped(q):
    n = 0
    while sum(x for x in q.pop(0)):
        n += 1
    return n


def biggest(xs):
    n = 0
    while any((hit := x) > n for x in xs):
        n += 1
    return n


def kept(rows):
    all = []
    for r in rows:
        all.append(c + r for c in range(1))
    return [list(g) for g in all]


def torn(d):
    try:
        got = {
            "a": step(0),
            "b": d["no"],
            "c": step(0),
        }
    except KeyError:
        got = None
    return got


def summed(a):
    try:
        return step(0) + int(
            a
        ) + step(
            0
        )
    except ValueError:
        return 0


def ordered(n):
    return [
        10 // k
        for k in range(n)
        if k
    ] if n else (
        None
    )


def spread(k):
    try:
        return [10 // x for x in range(
            k
        )]
    except ZeroDivisionError:
        return None


def unread(k):
    try:
        return [x for x in step(k) + max(
            k, 1
        )]
    except ValueError:
        return None


def chosen(k):
    try:
        return 10 // k if 5 > max(
            k, 0
        ) else abs(
            k
        )
    except ZeroDivisionError:
        return None


def again_chosen(ks):
    out = []
    for k in ks:
        try:
            out.append(10 // k if k < 5 else abs(
                k
            ))
        except ZeroDivisionError:
            out.append(None)
    return out


def paired(xs):
    try:
        return [a for a, b in list(
            xs
        )]
    except ValueError:
        return None


def unpacked(xs):
    try:
        for a, b in list(
            xs
        ):
            return a
    except ValueError:
        return None


def tall(xs):
    return len(xs) + int(
        xs[0]
    )


def beside(xs):
    return [
        sum(
            10 // x for x in xs
        ),
        max(
            1 if xs else 2, 0
        ),
        min(
            10 // x
            for x in xs or [1]
        ),
        sum(
            10 // x
            for x in xs
        ),
    ]


def divided(xs):
    try:
        return sum(
            step(0) // x
            + step(0)
            for x in xs
        )
    except ZeroDivisionError:
        return -1


def handed(xs):
    n = yield from xs
    yield n


# ---- what must stay as it is

class Thing:
    pass


def dropped(o):
    ref = weakref.ref(o)
    del o
    return ref() is None


def freed(o):
    ref = weakref.ref(o)
    yield 1
    del o
    yield ref() is None


def names(a):
    now = locals()
    b = 2
    return now


def shown(x):
    y = x
    return y is x


def made():
    class Local:
        def __init__(self):
            self.a = 1

    shown(Local())
    ref = weakref.ref(Local)
    del Local
    gc.collect()
    return ref() is None


class Loud(type):
    said = []

    def __getattribute__(cls, name):
        Loud.said.append("class " + name)
        return type.__getattribute__(cls, name)

    def __eq__(cls, other):
        Loud.said.append("class ==")
        return cls is other

    def __hash__(cls):
        Loud.said.append("class hash")
        return 1


class Key(metaclass=Loud):
    def __hash__(self):
        Loud.said.append("hash")
        return 1

    def __eq__(self, other):
        Loud.said.append("==")
        return self is other


class LoudError(Exception):
    def __getattribute__(self, name):
        Loud.said.append("error " + name)
        return object.__getattribute__(self, name)


def loud():
    things = [Key(), {Key(): 1}, OrderedDict({Key(): 1}), {Key()}, Counter([Key()])]
    file = OSError(2, "none", Key())
    Loud.said.clear()
    for x in things:
        shown(x)
    shown(file)
    try:
        fails()
    except LoudError:
        pass
    return list(Loud.said)


def fails():
    raise LoudError("loud", 1)


# ---- calls that are only counted

def refuses(n):
    raise ValueError(n)


def checked(n):
    refuses(n)
    return n


def seldom(n):
    if n >= 1200:
        refuses(n)
        n = 0
    return n


def tried(n):
    failed = 0
    for f in (checked, seldom):
        for i in range(n):
            try:
                f(i)
            except ValueError:
                failed += 1
    return failed


# ---- values

class Name(str):
    pass


class Stack(list):
    pass


class Named(dict):
    pass


class Pair:
    def __init__(self, x):
        self.tuple = x


def kinds():
    a = (1, 2)
    b = [1, 2]
    c = {1, 2}
    d = PurePosixPath("a")
    e = "a"
    f = "x" + chr(0xD800) + "y"
    g = SimpleNamespace(n=1)
    h = Decimal("1.10")
    i = deque([1])
    j = Name("a")
    k = OrderedDict(a=1)
    l = bytearray(b"a")
    m, n = Stack([1]), Named(a=1)
    m.limit = 3
    n.owner = "ann"
    m = [m, n]
    o = SimpleNamespace(tuple=[1, 2])
    p = Pair([1, 2])
    return a


def row(n):
    a = step(0); b = [i for i in range(n) if i]
    if n:
        c = [i for i in range(n)]; d = 1; e = step(0)
    if n:
        d += 1; b += [
            i for i in range(n)]; a = [i for i in b]
    return len(a), len(b), len(c), d, e


def early(xs, k):
    for x in xs:
        if x > k:
            break
    return x


if __name__ == "__main__":
    row(1)
