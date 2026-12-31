"""What every adapter has to get right. codetrace adapter test compares a recording with the comments."""
import asyncio
import contextlib
import os
import threading
import time
from concurrent.futures import Future, ThreadPoolExecutor

# record: -run test_all -redact ^(token|break_token)$


def everything():
    early(1)
    branch(2)
    loop()
    nested()
    squares([0, 1, 2, 3])
    pairs([1, 2])
    lazy([1, 2])
    down(3)
    closures()
    caught()
    swallowed()
    cleanup()
    managed()
    tasks()
    asyncio.run(waiting())
    list(given(3))
    values(Order("A-1", [1, 2]), None)
    objects()
    guarded()
    for i in range(1500):
        tiny(i)


# scenario: early return
def early(n):
    if n > 0:
        return "early"  # want: yes
    return "late"  # want: no


# scenario: branches
def branch(n):  # want: calls=1; n=2; returns="two"
    if n == 1:
        return "one"  # want: no
    elif n == 2:
        return "two"  # want: yes
    return "more"  # want: no


# scenario: loop rounds
def loop():  # want: returns=1
    total = 0
    for i in range(9):  # want: rounds=4
        if i == 0:  # want: each
            continue
        if i == 3:
            break  # want: yes
        if total == 0:
            total += i  # want: yes
    else:
        total = 9  # want: no
    n = 0
    while (
        n + 1 < 4  # want: yes
    ):
        n += 1
    return total  # want: yes


# scenario: nested loops
def nested():
    n = 0
    for i in range(3):  # want: rounds=3
        for _ in range(i):  # want: rounds=3
            n += 1  # want: n=3
    return n


# scenario: loop in an expression
def squares(ns):  # want: returns=[1, 4, 9]
    return [  # want: rounds=4
        n * n  # want: yes
        for n in ns
        if n > 0  # want: each
    ]


def pairs(ns):  # want: returns=[2, 3]
    return [  # want: rounds=2
        n + 1  # want: each
        for n in ns
        if n > 0  # want: each
    ]


def lazy(ns):  # want: returns=6
    return total(n * 2 for n in ns)  # want: rounds=2; makes=total


def total(ns):  # want: calls=1; under=lazy
    n = 0
    for x in ns:  # want: rounds=2
        n += x  # want: each; n=2; n=6
    return n


# scenario: recursion
def down(n):  # want: calls=4; returns=0; returns=3
    if n == 0:
        return 0  # want: yes
    return down(n - 1) + 1  # want: yes; makes=down


# scenario: closures
def closures():  # want: calls=1; returns=5
    base = 1  # want: base=1

    def add(x):  # want: calls=2; under=closures; x=2; returns=3
        return x + base  # want: yes

    return add(1) + add(2)  # want: makes=closures.add


# scenario: thrown
def thrown():  # want: throws="OSError: broken"
    broken()  # want: left
    return tail()  # want: no


def broken():  # want: throws="OSError: broken"; under=thrown
    if tail() == 1:
        raise OSError("broken")  # want: left
    tail()  # want: no


def tail():
    return 1


# scenario: caught
def caught():  # want: returns="caught"
    try:
        thrown()  # want: yes
        return "not"  # want: no
    except OSError:
        return "caught"  # want: yes


# scenario: swallowed by a library
def swallowed():
    f = Future()
    f.add_done_callback(loud)
    f.set_result(1)  # want: yes; makes=loud
    s = f"{f.done()}."  # want: s="True."
    return s  # want: yes


def loud(f):  # want: throws="ValueError: loud"; under=swallowed
    raise ValueError("loud")  # want: left


# scenario: cleanup
def cleanup():
    n = 0
    try:
        try:
            thrown()  # want: yes
            n = 5  # want: no
        finally:
            n += 1  # want: n=1
    except OSError:
        n += 1  # want: n=2
    return n  # want: yes


def managed():
    n = 1
    with contextlib.suppress(OSError):
        thrown()  # want: yes
        n = 5  # want: no
    return n  # want: yes


# scenario: tasks
def tasks():
    def work():  # want: task; calls=1; under=tasks
        part(1)  # want: yes

    t = threading.Thread(target=work)
    t.start()
    t.join()  # want: yes
    with ThreadPoolExecutor(1) as pool:
        pool.submit(part, 2)


def part(n):  # want: calls=2; task; returns=2; returns=4
    return n * 2


# scenario: async
async def waiting():
    a = await later(1)  # want: waits; a=2
    two = [asyncio.create_task(also(n)) for n in (1, 2)]
    await asyncio.gather(*two)  # want: waits
    return a + await later(2)  # want: waits


async def later(n):  # want: calls=2; under=waiting; returns=2; returns=4
    await asyncio.sleep(0.005)  # want: waits
    m = tail()  # want: yes; makes=tail
    return n * 2 * m  # want: yes


async def also(n):  # want: calls=2; task; under=waiting
    await asyncio.sleep(0)
    return n


def given(n):  # want: calls=1
    while n > 0:  # want: rounds=3
        yield n  # want: each; yield=3; yield=1; waits
        n -= tail()  # want: each; makes=tail


class Order:
    def __init__(self, id, rows):
        self.id, self.rows = id, rows


# scenario: values
def values(o, none):  # want: o={id: "A-1", rows: [1, 2]}; none=None; returns=map{"rows": 2}
    rows = len(o.rows)  # want: rows=2
    text = 'a "b"\n'  # want: text="a \"b\"\n"
    ok = text != o.id  # want: ok=True
    pair = 1, "1"  # want: pair={tuple: [1, "1"]}
    if ok and none is None and pair:
        return {"rows": rows}
    return None


# scenario: objects
class Parcel:
    def __init__(self):
        self.state = "new"

    def __eq__(self, other):
        raise RuntimeError("nobody may ask")

    def __hash__(self):
        raise RuntimeError("nobody may ask")


def alias(p, q):  # want: same=p,q
    pass


def apart(p, q):  # want: other=p,q; between=state="sent"
    pass


def objects():
    a, b = Parcel(), Parcel()
    alias(a, a)
    apart(a, b)
    a.state = "sent"
    apart(a, b)


# scenario: redaction
def token():  # want: returns=‹redacted›
    return "kit".upper() + "-SECRET"  # want: secret=KIT-+SECRET


def break_token():  # want: throws="RuntimeError: ‹redacted›"
    try:
        inner()
    except ValueError as e:  # want: e="ValueError: ‹redacted›"
        raise RuntimeError(e)


def inner():  # want: throws="ValueError: ‹redacted›"
    raise ValueError("kit".upper() + "-SECRET")


def through():  # want: throws="RuntimeError: ‹redacted›"
    break_token()


def guarded():
    try:
        if len(token()) > 0:
            through()
        return 0
    except RuntimeError as e:
        seen = e  # want: seen="RuntimeError: ‹redacted›"
        return 1 if seen else 2  # want: yes


# scenario: call limits
def tiny(n):  # want: calls=1500; recorded=1000
    return n + 1


# record: -run test_slow -timeout 6s

# scenario: timeout
def slow():  # want: late; calls=1
    stuck()  # want: yes
    part(1)  # want: no


def stuck():
    part(1)  # want: yes
    time.sleep(300)
    part(2)  # want: unknown


# record: -run test_exits

# scenario: process exit
def exits():
    for i in range(1500):
        counts(i)
    leave()
    counts(0)  # want: no


def counts(n):  # want: calls=1500; recorded=1000
    return n


def leave():
    os._exit(3)


# record: -run test_names -redact \Wtoken|\bpin\b|^key$|\dcode

# scenario: names to redact
def names():
    m = {"3code": 4, "KEY": 3, "key\n": 5, "épin": 2, "étoken": 1, "٣code": 6}  # want: m=map{"3code": ‹redacted›, "KEY": ‹redacted›, "key\n": 5, "épin": ‹redacted›, "étoken": ‹redacted›, "٣code": 6}
    return len(m)


# record: -run test_fails

# scenario: failed test
def failing():  # want: test=failed; returns=1
    return 1


# record: -run test_speed

# scenario: speed
def busy():  # want: fast; returns=4754000
    total = 0
    for n in range(2000):
        total += row(n)
    return total


def row(n):  # want: calls=2000; recorded=1000
    total = 0
    for i in range(2 if n < 1000 else 98):
        total += step(i)
    return total


def step(n):  # want: calls=100000; recorded=1000
    return n
