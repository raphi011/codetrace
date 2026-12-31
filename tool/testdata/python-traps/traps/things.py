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
