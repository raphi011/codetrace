"""Writes random programs of the shapes that a count of calls and lines doesn't tell apart: throws in a loop, some of the
same exception, yields in a row, generator expressions that others run, some after the loop that made them, tests of loops that
set variables, bodies of classes, expressions over several lines, several statements on a line. A plain tracer runs them and says what ran and what each variable was in each round, to compare a recording with.

    python shapes.py write DIR SEED...
    python shapes.py check DIR TRACE
"""
import ast
import dis
import json
import os
import random
import re
import sys
import threading

from limit import Limit

TICKS = '''"""Not recorded: it tells for whom a generator expression ran, and how often."""
import sys
import threading

told = []  # what is called with the frame and what it was given, for each


class src:
    def __init__(self, n):
        f = sys._getframe(1)
        self.left, self.gave = list(range(n)), []
        for x in told:
            x(f, self.gave)

    def __iter__(self):
        return self

    def __next__(self):
        if not self.left:
            raise StopIteration
        self.gave.append(self.left[0])
        return self.left.pop(0)


def away(f, *args):
    """The result of a call on another thread."""
    out = []

    def run():
        try:
            out.append(f(*args))
        except (ValueError, IndexError):
            pass

    t = threading.Thread(target=run)
    t.by = sys._getframe(1)
    t.start()
    t.join()
    return out[0] if out else 0
'''

HEAD = '''from contextlib import suppress

from ticks import away, src

SAME = ValueError("same")


def boom(x):
    if x % 2:
        raise SAME
    return x


def fresh(x):
    if x % 3 == 0:
        raise ValueError
    return x


def take(it):
    n = 0
    for y in it:
        n += y
    return n


def some(it, k):
    n = 0
    for y in it:
        n += y
        if n > k:
            break
    return n


def ones(it):
    n = 0
    while (y := next(it, None)) is not None:
        n += y
    return n


def later(b):
    return (g + b for g in src(b % 4))


def rec(k, it):
    n = take(it) if it else 0
    if k <= 0:
        return n
    b = n + k
    return b + rec(k - 1, (g * b for g in src(k)))


'''


def program(seed):
    r = random.Random(seed)
    lines, n = HEAD.split("\n")[:-1], [0]

    def put(depth, s):
        lines.append("    " * depth + s)

    def simple():
        return r.choice(["a", "b", "k", str(r.randint(0, 5))])

    def gen():
        x = r.choice(["g", "g + b", "boom(g)", "fresh(g + 1)", "g * a"])
        return f"{x} for g in src({r.randint(0, 4)})" + r.choice(["", "", " if g != 1", " if boom(g) < 9"])

    def value():
        return r.choice([simple, simple, lambda: f"boom({simple()})", lambda: f"fresh({simple()})", lambda: f"{simple()} + {simple()}", lambda: f"take({gen()})", lambda: f"some(({gen()}), 2)",
                         lambda: f"ones({gen()})", lambda: f"sum({gen()})", lambda: f"rec({r.randint(0, 3)}, ({gen()}))", lambda: f"away(take, ({gen()}))", lambda: f"take(later({simple()}))",
                         lambda: f"call({r.randint(0, 9)}, {simple()}, {simple()})", lambda: f"(w := {simple()}) + 1"])()

    def block(d, deep, loop, gives):
        for _ in range(r.randint(1, 3)):
            stmt(d, deep, loop, gives)

    def calls():
        return r.choice([lambda: f"boom({simple()})", lambda: f"fresh({simple()})", lambda: f"take({gen()})", lambda: "n"])()

    def inner(d, deep, loop):
        """What is in the body of a class. Its variables aren't the function's."""
        for _ in range(r.randint(1, 3)):
            n[0] += 1
            match r.choice(["set", "set"] + ["if", "for", "try", "with"] * (deep > 0) + ["leave"] * loop):
                case "set":
                    put(d, f"z{n[0]} = {calls()}")
                case "if":
                    put(d, f"if {simple()} > {simple()}:")
                    inner(d + 1, deep - 1, loop)
                    put(d, "else:")
                    inner(d + 1, deep - 1, loop)
                case "for":
                    put(d, f"for j in range({r.randint(0, 3)}):")
                    put(d + 1, "y = j")
                    inner(d + 1, deep - 1, True)
                case "try":
                    put(d, "try:")
                    inner(d + 1, deep - 1, loop)
                    put(d, "except ValueError:")
                    inner(d + 1, deep - 1, loop)
                case "with":
                    put(d, "with suppress(ValueError):")
                    inner(d + 1, deep - 1, loop)
                case "leave":
                    put(d, r.choice(["break", "continue"]))

    def body(d, deep, gives):
        put(d, "n += 1")  # it tells the rounds
        block(d, deep, True, gives)

    def stmt(d, deep, loop, gives):
        kinds = ["set", "set", "set", "row", "add", "wide", "list", "late"] + ["for", "for", "while", "test", "test", "list test", "keep", "class", "try", "try", "try", "if", "with"] * (deep > 0) + ["leave"] * loop + ["yields", "yields", "yields", "from"] * gives
        n[0] += 1
        v = r.choice("abk")
        match r.choice(kinds):
            case "set":
                put(d, f"{v} = {value()}")
            case "add":
                put(d, f"{v} += {value()}")
            case "row":
                o = r.choice([x for x in "abk" if x != v])
                put(d, r.choice([f"{v} = {value()}; {o} = {simple()}; c = [i for i in range(3) if i]", f"{v} = {value()}; {o} = {value()}", f"c = [i for i in range(2)]; {v} = {value()}"]))
            case "for":
                put(d, f"for {v} in range({r.randint(0, 4)}):")
                body(d + 1, deep - 1, gives)
                if r.random() < 0.3:
                    put(d, "else:")
                    block(d + 1, deep - 1, loop, gives)
            case "while":
                put(d, f"t{n[0]} = {r.randint(0, 3)}")
                put(d, f"while t{n[0]}:")
                put(d + 1, "n += 1")
                put(d + 1, f"t{n[0]} -= 1")
                block(d + 1, deep - 1, True, gives)
            case "test":  # a list that runs out throws
                x, q = r.choice(["x", "y"]), f"q{n[0]}"
                put(d, f"{q} = {[r.randint(0, 4) for _ in range(r.randint(0, 4))] + [0] * (r.random() < 0.7)}")
                put(d, r.choice([f"while {x} := {q}.pop(0):", f"while ({x} := {q}.pop(0)) and (z := boom({x} * 2)):", f"while a != 99 and ({x} := {q}.pop(0)) > 0:", f"while (z := {q}.pop(0)) or ({x} := {q}.pop(0)):",
                                 f"while ({x} := boom({q}.pop(0))) < 9 and {x}:"]))
                body(d + 1, deep - 1, gives)
                if r.random() < 0.3:
                    put(d, "else:")
                    block(d + 1, deep - 1, loop, gives)
            case "wide":  # nothing is done on its first line before the end
                put(d, f"{v} = (")
                put(d + 1, calls())
                for _ in range(r.randint(1, 3)):
                    put(d + 1, "+ " + calls())
                put(d, ")")
            case "late":  # what is after the first line of it can run before that line is done, or not at all
                m = r.choice(["", "("])  # what starts on the first line, or only after it
                f = r.choice([("take(", gen()), ("fresh(", "b"), ("ones(", gen()), ("boom(", "n")])
                s = "src(", "n % 4"
                a, z, *more = r.choice([("[boom(g) for g in ", "]", s), ("take(boom(g) for g in ", ")", s), ("[fresh(g + 1) for g in ", " if g != 1]", s), ("boom(k) if ", " else a", f),
                                        ("boom(k) if ", " else ", f, ("fresh(", "b")), ("boom(k) or ", "", f), ("boom(a) and ", "", f), ("boom(k) + fresh(a) if a else ", "", f)])
                a = f"c = [{a}"
                for k, (call, given) in enumerate(more):
                    put(d, a + m + call)
                    put(d + 1, given)
                    a = ")" + ")" * len(m) + (z if k == 0 else "")
                put(d, a + "]")
            case "list":
                put(d, "c = [")
                put(d + 1, r.choice(["boom(g)", "fresh(g + 1)", "g"]))
                put(d + 1, f"for g in src({r.randint(0, 4)})")
                if r.random() < 0.5:
                    put(d + 1, r.choice(["if g != 1", "if boom(g) < 9"]))
                put(d, "]")
            case "list test":
                q = f"q{n[0]}"
                put(d, f"{q} = {[r.randint(0, 4) for _ in range(r.randint(0, 3))] + [0] * (r.random() < 0.8)}")
                put(d, r.choice([f"while [g for g in src({q}.pop(0))]:", f"while sum(g for g in src({q}.pop(0))):", f"while any((w := g) > 1 for g in src({q}.pop(0))):", f"while [boom(g) for g in src({q}.pop(0)) if g != 1]:",
                                 f"while {q} and take(g for g in src({q}.pop(0))) < 5:"]))
                body(d + 1, deep - 1, gives)
            case "keep":
                p = f"p{n[0]}"
                put(d, f"{p} = []")
                put(d, f"for {v} in range({r.randint(0, 3)}):")
                put(d + 1, "n += 1")
                put(d + 1, f"{p}.append({gen()})")
                block(d + 1, deep - 1, True, gives)
                put(d, f"while {p}:")
                put(d + 1, "n += 1")
                put(d + 1, f"b = {r.choice(['take', 'sum', 'ones'])}({p}.pop(0))")
            case "class":
                put(d, f"class K{n[0]}:")
                inner(d + 1, 2, False)
            case "from":
                put(d, f"yield from [{', '.join(simple() for _ in range(r.randint(0, 3)))}]")
            case "try":
                put(d, "try:")
                block(d + 1, deep - 1, loop, gives)
                k = r.random()
                if k < 0.85:
                    put(d, r.choice(["except ValueError:", "except (ValueError, IndexError):", "except KeyError:", "except IndexError as e:", "except Exception as e:"]))
                    block(d + 1, deep - 1, loop, gives)
                    if r.random() < 0.3:
                        put(d + 1, "raise")
                    if r.random() < 0.3:
                        put(d, "else:")
                        block(d + 1, deep - 1, loop, gives)
                if k > 0.6:
                    put(d, "finally:")
                    block(d + 1, deep - 1, False, gives)
            case "if":
                put(d, f"if {simple()} > {simple()}:")
                block(d + 1, deep - 1, loop, gives)
                if r.random() < 0.5:
                    put(d, "else:")
                    block(d + 1, deep - 1, loop, gives)
            case "with":
                put(d, "with suppress(ValueError):")
                block(d + 1, deep - 1, loop, gives)
            case "leave":
                put(d, r.choice(["break", "continue"]))
            case "yields":
                for _ in range(r.randint(1, 3)):
                    put(d, f"yield {simple()}")

    count = r.randint(2, 4)
    for i in range(count):
        gives = r.random() < 0.4
        put(0, f"def f{i}(a, b, k=2):")
        put(1, "n = 0")
        for _ in range(r.randint(2, 4)):
            stmt(1, 3, False, gives)
        if gives:
            put(1, "yield n")
        put(1, "return n")
        put(0, "")
        put(0, "")
    put(0, "deep = [0]")
    for s in f'''

def call(i, a, b):
    if deep[0] > 2:
        return a
    deep[0] += 1
    try:
        x = [{", ".join(f"f{i}" for i in range(count))}][i % {count}](a % 5, b % 5)
        if hasattr(x, "send"):
            x = away(take, x) if i % 2 else take(x)
        return x
    finally:
        deep[0] -= 1'''.split("\n"):
        put(0, s)
    return "\n".join(lines) + "\n"


def write(d, seeds):
    with open(os.path.join(d, "ticks.py"), "w") as f:
        f.write(TICKS)
    for s in seeds:
        with open(os.path.join(d, f"s{s}.py"), "w") as f:
            f.write(program(int(s)))
    with open(os.path.join(d, "test_shapes.py"), "w") as f:
        f.write("import unittest\n" + "".join(f"import s{s}\n" for s in seeds) + """

def run(m):
    for i in range(6):
        try:
            m.deep[0] = 0
            m.call(i, 1, i)
        except Exception:
            pass


class Shapes(unittest.TestCase):
""" + "".join(f"    def test_{s}(self):\n        run(s{s})\n\n" for s in seeds))


# ---- what a plain run says

class Code:
    """What a line of a file sets, and the loops around it."""

    def __init__(self, path):
        with open(path) as f:
            source = f.read()
        tree, lines = ast.parse(source), source.split("\n")
        self.heads = {g.iter.lineno: g.target.lineno for s in ast.walk(tree) if isinstance(s, (ast.ListComp, ast.GeneratorExp)) for g in s.generators}  # where a recording has what it gives
        self.sets, self.loops, self.yields, self.plain = {}, [], set(), set()
        self.classes = {s.name for s in ast.walk(tree) if isinstance(s, ast.ClassDef)}
        self.tests = {s.lineno for s in ast.walk(tree) if isinstance(s, ast.While)}
        apart = {id(x) for c in ast.walk(tree) if isinstance(c, ast.ClassDef) for x in ast.walk(c)}
        self.returns = {s.lineno for s in ast.walk(tree) if isinstance(s, ast.Return)}
        self.fors = {s.lineno for s in ast.walk(tree) if isinstance(s, ast.For)}
        self.maybe = {(y.lineno, y.target.id) for s in ast.walk(tree) if isinstance(s, (ast.BoolOp, ast.GeneratorExp)) for x in (s.values[1:] if isinstance(s, ast.BoolOp) else [s.elt]) for y in ast.walk(x) if isinstance(y, ast.NamedExpr)}
        for s in ast.walk(tree):
            if not isinstance(s, ast.stmt):
                continue
            if isinstance(s, ast.Assign) and s.end_lineno > s.lineno:
                skip = isinstance(s.value, ast.ListComp) and s.value.generators[0].ifs  # Python tells of the element when it is left out, too
                self.plain.update(l for l in range(s.lineno + 1 + bool(skip), s.end_lineno) if lines[l - 1].strip()[0] != ")")
            elif not isinstance(s, (ast.FunctionDef, ast.ImportFrom, ast.Try)):
                self.plain.add(s.lineno)
            if isinstance(s, (ast.For, ast.While)):
                self.loops.append((s.lineno, s.body[0].lineno, s.body[-1].end_lineno))
            if isinstance(s, ast.Expr) and isinstance(s.value, (ast.Yield, ast.YieldFrom)):
                self.yields.add(s.lineno)
            head = [s.target, s.iter] if isinstance(s, ast.For) else [s.test] if isinstance(s, (ast.While, ast.If)) else [] if hasattr(s, "body") or id(s) in apart else [s]
            for x in head:
                for y in ast.walk(x):
                    if isinstance(y, ast.Name) and isinstance(y.ctx, ast.Store) and y.id not in "gi":
                        self.sets.setdefault(s.lineno, set()).add(y.id)

    def around(self, line):
        """The innermost loop at a line."""
        return max((l for l in self.loops if l[0] <= line <= l[2]), default=None)


class Call:
    def __init__(self, frame, code):
        self.frame, self.code = frame, code
        self.rounds, self.at, self.threw = {}, None, False
        self.values, self.ran, self.given, self.thrown = [], set(), [], set()
        self.tested = []  # of given, those of the test at hand

    def gives(self, line, gave):
        line = self.code.heads.get(line, line)
        self.given.append([line, self.round(line), False, gave])
        if line in self.code.tests:
            self.tested.append(self.given[-1])

    def round(self, line):
        l = self.code.around(line)
        return self.rounds.get(l, 0) if l else 0

    def done(self, next):
        """The line that ran is over."""
        line = self.at
        if next and next == line and not self.threw:  # a comprehension goes on
            return
        l = self.code.around(line) if line else None
        head = l is not None and l[0] == line
        begins = head and next == l[1]
        for x in self.tested:
            x[1], x[2] = x[1] + begins, not begins and x[1] > 0
        self.tested = []
        for m in self.code.loops:
            if next == m[1]:
                self.rounds[m] = self.rounds.get(m, 0) + 1
        if line and not self.threw:
            for name in sorted(self.code.sets.get(line, ())):
                x = self.frame.f_locals.get(name, self)
                if x is self or head and not begins and line in self.code.fors:
                    continue
                self.values.append((line, self.round(line), name, x, head and not begins))
        self.at, self.threw = next, False
        if next:
            self.ran.add((next, 0))
            self.ran.add((next, self.round(next)))


def plain(d):
    sys.path.insert(0, d)
    import test_shapes
    import ticks

    codes, calls, frames, kept, limit = {}, {}, {}, [], Limit()

    def over(frame):
        """Whether a generator returned, not only gave something."""
        return frame.f_code.co_code[frame.f_lasti] != dis.opmap["YIELD_VALUE"]

    ticks.told.append(lambda f, gave: id(f) in frames and frames[id(f)].gives(f.f_lineno, gave))

    def tracer(frame, why, arg):
        c = frame.f_code
        name = os.path.basename(c.co_filename)
        if os.path.dirname(c.co_filename) != d or c.co_name[0] == "<" or name in ("test_shapes.py", "ticks.py"):
            return None
        if name not in codes:
            codes[name] = Code(c.co_filename)
        if c.co_name in codes[name].classes:  # it runs as a part of the function
            if id(frame.f_back) not in frames:
                return None
            frames[id(frame)] = frames[id(frame.f_back)]
            kept.append(frame)
        elif id(frame) not in frames:
            frames[id(frame)] = Call(frame, codes[name])
            up = frame.f_back
            while up is not None and id(up) not in frames:
                up = up.f_back
            if limit.records((name, c.co_name), frame, up or getattr(threading.current_thread(), "by", None)):
                calls.setdefault((name, c.co_name), []).append(frames[id(frame)])
        call = frames[id(frame)]
        part = c.co_name in codes[name].classes

        def local(frame, why, arg):
            if why == "line":
                call.done(frame.f_lineno)
            elif why == "exception":
                call.threw = True
                call.thrown.add(call.at)
            elif why == "return" and not call.threw and not part:
                if frame.f_lineno != call.at and frame.f_lineno in call.code.returns:  # Python doesn't tell of every return after a loop
                    call.done(frame.f_lineno)
                if frame.f_lineno in call.code.yields and frame.f_code.co_flags & 0x20 and not over(frame):
                    call.values.append((frame.f_lineno, call.round(frame.f_lineno), "yield", arg, False))
                    call.at = None
                else:
                    call.done(None)
            return local

        return local

    for name in sorted(n for n in dir(test_shapes.Shapes) if n.startswith("test_")):
        threading.settrace(tracer)
        sys.settrace(tracer)
        getattr(test_shapes.Shapes(name), name)()
        sys.settrace(None)
        threading.settrace(None)
    return calls, limit


# ---- what the recording says

class Recorded:
    def __init__(self, t, n, source, code):
        self.n, self.t = n, t
        f = t["fns"][n["fn"]]
        self.real = {(l[0], l[2]) for l in code.loops}  # the statements
        self.loops = [l for l in t["loops"] if l["fn"] == n["fn"]]
        self.segs = [(i, s) for i, s in enumerate(t["segs"]) if t["fns"][s["fn"]]["file"] == f["file"]]
        self.source = source

    def starts(self, loop):
        return [q for s, q in self.n["segs"] if s == loop["seg"]]

    def loop(self, line, real):
        """The loop statement around a line, or the one in an expression there."""
        for l in sorted(self.loops, key=lambda l: -l["line"]):
            if l["line"] <= line <= l["end"] and ((l["line"], l["end"]) in self.real) == real:
                return l

    def ran(self, line, lo, hi):
        """As the core finds it out: of the segments with code on the line, those that the round is a part of count if it has no other."""
        text, own = self.source[line - 1], {}
        for m in re.finditer(r"\w+", text):
            if m[0] not in ("else", "try", "finally"):
                own[max((s["a"], i) for i, s in self.segs if s["a"] <= [line, m.start() + 1] < s["b"])[1]] = True
        began = next((self.t["segs"][i] for i, q in self.n["segs"] if q == lo), None)
        around = {i for i in own if began and (s := self.t["segs"][i]) is not began and s["a"] <= began["a"] and began["b"] <= s["b"]}
        inner = own.keys() - around
        return any(self.got(i, line, lo, hi) for i in inner) if inner else any(self.got(i, line, 0, hi) for i in around)

    def got(self, seg, line, lo, hi):
        for i, q in self.n["segs"]:
            if i != seg or not lo <= q < hi:
                continue
            left = False
            for x in self.n.get("stops") or []:
                s = self.t["segs"][seg]
                began = [p for j, p in self.n["segs"] if j == seg and p <= x[0]]
                inside = s["a"] <= [x[1], x[3]] < s["b"] if len(x) > 3 else s["a"][0] <= x[1] <= s["b"][0]
                if began and began[-1] == q and inside and x[1] < line and (not x[2] or line < x[2]):
                    left = True
            if not left:
                return True
        return False


def check(d, trace):
    with open(trace) as f:
        t = json.load(f)
    value = lambda x: t["values"][x] if isinstance(x, int) else x
    got, sums = {}, [0, 0, 0]
    for n in t["nodes"]:
        f = t["fns"][n["fn"]]
        got.setdefault((os.path.basename(f["file"]), f["name"]), []).append(n)
    all_calls, limit = plain(d)
    if bad := limit.wrong(t, lambda name: name):
        sys.exit("\n".join(bad))
    for key, calls in all_calls.items():
        have = got.get(key, [])
        if len(have) != len(calls):
            sys.exit(f"{key}: called {len(calls)} times, recorded {len(have)}")
        with open(os.path.join(d, key[0])) as f:
            source = f.read().split("\n")
        for k, (call, n) in enumerate(zip(calls, have)):
            rec = Recorded(t, n, source, call.code)
            where = f"{key} call {k}"
            vals, given = [], {}
            for v in n.get("vals") or []:
                q, line = v["q"], v["line"]
                for name, x in zip(v["n"], v["v"]):
                    loop = rec.loop(line, True)
                    r = sum(p <= q for p in rec.starts(loop)) if loop else 0
                    if name.startswith("g"):
                        given.setdefault((line, r, name != "g"), []).append(value(x))
                    elif name != "i":
                        vals.append((line, r, name, value(x)))
            want = [(l, r, name + " at the end" if late and r else name, repr(x)) for l, r, name, x, late in call.values if type(x) in (int, bool, type(None))]
            vals = [x for x in vals if x[3] in ("None", "True", "False") or x[3].lstrip("-").isdigit()]
            maybe = lambda x: (x[0], x[2].partition(" ")[0]) in call.code.maybe
            for l in sorted({l for l, *_ in want + vals}):
                a, b = [x for x in want if x[0] == l], [x for x in vals if x[0] == l]
                sums[0] += len(a)
                if l in call.thrown:  # it may have set some of them before
                    b = [x for x in b if x in a]
                a = [x for x in a if x in b or not maybe(x)]
                b = [x for x in b if x in a or x[2].partition(" ")[0] != "w"]  # it can be there twice
                if sorted(a) != sorted(b):
                    sys.exit(f"{where}: line {l} set {a}, recorded {b}")
            took, all = {}, {}
            for l, r, late, gave in call.given:
                took.setdefault((l, r, late), []).extend(str(x) for x in gave)
                all[l] = all.get(l, 0) + len(gave)
            for l, count in all.items():
                sums[1] += count
                rounds = [len(rec.starts(x)) for x in rec.loops if x["line"] <= l <= x["end"] and (x["line"], x["end"]) not in rec.real]
                if count not in (*rounds, sum(rounds)):
                    sys.exit(f"{where}: the expression at line {l} ran {count} times, recorded {rounds} rounds")
            for x in took.keys() | given.keys():
                if sorted(took.get(x, [])) != sorted(given.get(x, [])):
                    sys.exit(f"{where}: the expression at line {x[0]} ran for {took.get(x)} in round {x[1]}{' at the end' * x[2]}, recorded {given.get(x)}")
            f = t["fns"][n["fn"]]
            for line in range(f["line"] + 1, f["end"] + 1):
                if line not in call.code.plain:
                    continue
                sums[2] += 1
                if rec.ran(line, 0, 1 << 60) != ((line, 0) in call.ran or any(l == line for l, _ in call.ran)):
                    sys.exit(f"{where}: line {line} ran: {(line, 0) in call.ran}, recorded the other way")
                loop = rec.loop(line, True)
                if loop is None or loop["line"] == line:
                    continue
                qs = [*rec.starts(loop), 1 << 60]
                for r in range(1, len(qs)):
                    if rec.ran(line, qs[r - 1], qs[r]) != ((line, r) in call.ran):
                        sys.exit(f"{where}: line {line} ran in round {r}: {(line, r) in call.ran}, recorded the other way")
    print("%d values, %d rounds of expressions and %d lines agree" % tuple(sums))


if __name__ == "__main__":
    if sys.argv[1] == "write":
        write(sys.argv[2], sys.argv[3:])
    else:
        check(os.path.realpath(sys.argv[2]), sys.argv[3])
