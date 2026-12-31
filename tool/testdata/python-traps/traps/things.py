"""What makes the history of an object wrong if a recorder isn't careful."""
import gc
import threading


class Order:
    def __init__(self, status="new"):
        self.status = status
        self.total = 0
        self.items = []

    def __eq__(self, other):
        raise RuntimeError("nobody may ask")

    __hash__ = None


class Slim:
    __slots__ = ("status",)

    def __init__(self):
        self.status = "new"


def seen(o):
    pass


def both(p, q):
    pass


def life():
    a, b = Order(), Order()
    both(a, b)
    a.status = "paid"
    a.items.append(b)
    both(a, b)
    both(a, a)


def finals():
    o = Order()
    try:
        return o
    finally:
        o.status = "finally"


def reuse():
    for i in range(200):
        o = Order()
        seen(o)
        o.total = i + 1
        seen(o)
        del o
        if i % 50 == 0:
            gc.collect()


def slim():
    s = Slim()
    seen(s)
    s.status = "old"
    seen(s)


lock = threading.Lock()


def add(o):
    with lock:
        o.total += 1
        seen(o)


def together():
    o = Order()
    ts = [threading.Thread(target=lambda: [add(o) for _ in range(20)]) for _ in range(4)]
    for t in ts:
        t.start()
    for t in ts:
        t.join()
    return o.total


# ---- equal neighbours are written once, and are still different objects

class Part:
    def __init__(self):
        self.n = 1


class Box:
    def __init__(self):
        self.parts = [Part() for _ in range(100)]
        self.state = "new"


def open_(b):
    pass


def equal():
    b = Box()
    open_(b)
    b.parts[30].n = 2
    open_(b)
    b.state = "shut"
    open_(b)


# ---- attributes that come and go

def comes():
    o = Order()
    seen(o)
    o.paid_at = "noon"
    seen(o)
    del o.paid_at
    seen(o)


# ---- two slots with one name, of which the code sees one

class Base:
    __slots__ = ("id", "__weakref__")


class Child(Base):
    __slots__ = ("id", "name")

    def __init__(self):
        Base.id.__set__(self, 1)
        self.id, self.name = 2, "a"


def shadow():
    c = Child()
    seen(c)
    c.name = "b"
    seen(c)


# ---- an object that is seen once more when it is gone

class Last:
    def __init__(self):
        self.part = Part()
        self.me = self

    def __del__(self):
        close(self.part)


def close(part):
    part.n = 2


def ends():
    seen(Last())
    gc.collect()


# ---- a field that is called like a type

class Bare:
    pass


class Holder:
    def __init__(self):
        self.bare = Bare()


def clash():
    h = Holder()
    seen(h)
    h.bare.set = [1]
    seen(h)
    h.bare.set.append(2)
    seen(h)
    h.bare.x = 1
    seen(h)


# ---- a name with blanks

def odd():
    c = type("an odd {name}", (), {"__module__": __name__})()
    c.n = 1
    seen([c])
    c.n = 2
    seen([c])
