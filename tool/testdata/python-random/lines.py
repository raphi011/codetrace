"""Writes random programs of expressions and statements over several lines, each part on a line of its own, where most parts can throw.
The same program with a mark on each line says which lines ran, in which round, to compare with what a recording says of every line.

    python lines.py write DIR SEED     DIR/lines.py and its test, and DIR/marked with the same lines and marks
    python lines.py marks DIR          runs the marked ones. One line each: 0 CALL FUNCTION-LINE PARENT, 1 CALL LINE, 2 CALL LOOP-LINE (a round), 3 LINE (has a mark)
"""
import os
import random
import re
import sys

SUP = '''"""Not recorded."""
import asyncio

zero, x = 0, SEED


def chance(k):
    global x
    x ^= x << 13 & 0xffffffff
    x ^= x >> 17
    x ^= x << 5 & 0xffffffff
    return x % k == 0


def add(*a, **k):
    return (sum(map(int, a)) + sum(map(int, k.values()))) % 97


class Box:
    def __init__(self, n=0, **k):
        self.n = n

    def add(self, n):
        self.n = add(self.n, n)
        return self

    def __enter__(self):
        return self

    def __exit__(self, *a):
        return chance(3)

    async def __aenter__(self):
        await tick()
        return self

    async def __aexit__(self, *a):
        await tick()
        return chance(3)


class Base:
    def __init_subclass__(cls, **k):
        pass


def same(*a, **k):
    return lambda f: f


def swallow(f):
    try:
        return int(f(1))
    except (ValueError, TypeError, IndexError, ZeroDivisionError):
        return 0


async def tick(n=1):
    await asyncio.sleep(0)
    return n


async def each(n):
    for i in range(n):
        await asyncio.sleep(0)
        yield i
'''

MARKS = '''import sys

log, n = [], 0


def enter(line):
    global n
    f = sys._getframe(1)
    while f is not None and not (f.f_code.co_filename.endswith("lines.py") and isinstance(f.f_locals.get("zc"), int)):
        f = f.f_back
    n += 1
    log.append(f"0 {n} {line} {f.f_locals['zc'] if f else 0}")
    return n


def m(c, line):
    log.append(f"1 {c} {line}")


def w(c, line, v):
    if v:
        log.append(f"2 {c} {line}")
    return v


def i(c, line, it):
    for v in it:
        log.append(f"2 {c} {line}")
        yield v


async def ai(c, line, it):
    async for v in it:
        log.append(f"2 {c} {line}")
        yield v
'''

HELPERS = '''def one(n):
    return n % 5


def pick(k):
    if chance(k):
        raise ValueError("pick")
    return k


def boom():
    raise ValueError("boom")


def filt(k):
    one(k)
    return chance(k)'''

HEAD = "from sup import Base, Box, add, chance, each, same, swallow, tick\nimport sup\n"


class Program:
    def __init__(self, seed):
        self.r = random.Random(seed)
        self.lines, self.marked, self.uid = HEAD.split("\n"), HEAD.split("\n"), 0
        self.lined, self.kinds, self.rows = set(), [], []
        for l in HELPERS.split("\n"):
            d, s = (len(l) - len(l.lstrip())) // 4, l.strip()
            if s.startswith("def"):
                self.head(d, s)
            else:
                self.put(d, s, "if" if s.startswith("if") else s != "")
        for i in range(9):
            self.function(i)

    # ---- lines. What the marks need is in the text: @{ and @} are around a part that has the line for itself, @( and @) around a loop or a lambda,
    # @[ or @a and @] around what it goes over, @w and @W around the test of a while, and @< and @> around the body of the lambda.

    def put(self, d, s, how=True):
        n = len(self.lines) + 1

        def mark(m):
            match m[0]:
                case "@{":
                    self.lined.add(n)
                    return f"(M.m(zc, {n}) or "
                case "@(":
                    self.rows.append(n)
                    return ""
                case "@)":
                    self.rows.pop()
                    return ""
                case "@[" | "@a" | "@w":
                    return f"M.{ {'@[': 'i', '@a': 'ai', '@w': 'w'}[m[0]]}(zc, {self.rows[-1]}, "
                case "@<":
                    return "(lambda zc: ("
                case "@>":
                    return f"))(M.enter({self.rows[-1]}))"
            return ")"

        p, o = re.sub(r"@[{}()<>[\]awW]", "", s), re.sub(r"@[{}()<>[\]awW]", mark, s)
        if how == "if":
            a, b = o.split(" ", 1)
            on, self.enters = f"(zc := M.enter({self.enters})) and " if self.enters else "", 0
            o = f"{a} ({on}M.m(zc, {n}) or {b[:-1]}):"
        elif how:
            o = f"M.m(zc, {n}); {o}"
        if how:
            self.lined.add(n)
        if self.enters and how:
            o, self.enters = f"zc = M.enter({self.enters}); {o}", 0
        self.lines.append("    " * d + p if p else "")
        self.marked.append("    " * d + o if p else "")

    enters = 0

    def head(self, d, s):
        self.put(d, s, False)
        self.enters = len(self.lines)

    def say(self, d, x, how=True):
        """Puts a statement of several lines."""
        for k, l in enumerate(x):
            self.put(d, l, how and k == 0)

    def id(self):
        self.uid += 1
        return self.uid

    def cond(self):
        return self.r.choice(["chance(2)", "chance(2)", "chance(3)", "not chance(3)", "filt(2)", "n[0] % 2 == 0"])

    def part(self):
        return self.r.choice(["pick(4)", "pick(3)", f"one({self.id()})", "a[n[0] & 1]", "a[n[0] & 3]", "n[0]", "7", self.r.choice(["boom()", "one(1)", "one(2)"]), f"(pick(3) if {self.cond()} else one(1))"])

    def many(self, before, x, after=""):
        """An expression, with what is before it on its first line and after it on its last."""
        x = [*x]
        x[0], x[-1] = before + x[0], x[-1] + after
        return x

    def x(self, c, deep=1):
        """The lines of an expression that gives a number."""
        r = self.r

        def p(before="", after="", chance_=0.2):
            """A part on lines of its own."""
            if deep and r.random() < chance_:
                return ["    " + l for l in self.many(before + "@{", self.x(c, deep - 1), "@}" + after)]
            return ["    " + before + "@{" + self.part() + "@}" + after]

        def q(before="", after=""):
            return ["    " + before + "@{" + self.cond() + "@}" + after]

        kinds = ["if", "if", "ifs", "and", "or", "mix", "chain", "call", "call", "words", "stars", "sum", "list", "dict", "text", "text", "row", "index", "slice", "walrus", "lambda", "comp", "comp", "comp", "comps", "dcomp", "same"]
        kinds += ["give"] * 3 * c["gives"] + ["wait", "acomp"] * 2 * c["waits"]
        match r.choice(kinds):
            case "if":
                return ["(", *p(), *q("if "), *p("else "), ")"]
            case "ifs":
                return ["(", *p(), *q("if "), *p("else "), *q("if "), *p("else "), ")"]
            case "and":
                return ["(", *q(), *q("and "), *p("and "), ")"]
            case "or":
                return ["(", *q(), *q("or "), *p("or "), ")"]
            case "mix":
                return ["(", *q(), *q("and "), *p("or "), *q("and not "), ")"]
            case "chain":
                return ["(", *p(), *p(r.choice(["< ", "!= ", ">= "])), *p("<= "), *p("< ")[: r.choice([0, 9])], ")"]
            case "call":
                return ["add(", *p("", ","), *p("", ","), *p(), ")"]
            case "words":
                return ["add(", *p("", ","), *p("k=", ","), *p("j=", ","), ")"]
            case "stars":
                return ["add(", *p("", ","), *p("k=", ","), "    *@{[" + self.part() + "]@},", "    **@{{'j': " + self.part() + "}@},", ")"]
            case "sum":
                return ["(", *p(), *p("+ "), *p("- "), ")"]
            case "list":
                return ["len([", *p("", ","), "    *@{[" + self.part() + "]@},", *p("", ","), "])"]
            case "dict":
                return ["len({", *p("", ":"), *p("", ","), *p("2: ", ","), "    **@{{'j': " + self.part() + "}@},", *p("3: ", ","), "})"]
            case "text":
                return ['len(f"""{@{' + self.part() + '@}}', "a {@{" + self.part() + "@}} b", "{@{" + self.part() + "@}!r:>{@{" + self.part() + "@}}}", '""")']
            case "row":
                return ["Box(", *p(), ").add(", *p(), ").add(", *p(), ").n"]
            case "index":
                return ["a[", *p("", " & 1"), "]"]
            case "slice":
                return ["len(a[", *p("", ":"), *p(), "])"]
            case "walrus":
                return ["(", *p("w := "), ")"]
            case "lambda":
                return ["swallow(@(lambda v:", *self.many("", self.sub({**c, "gives": 0, "waits": 0}, deep), ""), ")@)"]
            case "comp" | "comps" | "same" | "dcomp" as k:
                q1, q2 = f"q{self.id()}", f"q{self.id()}"
                x = [*p("", f" + {q1}", 0)]
                if k == "dcomp":
                    x = [*p("", f" + {q1}:", 0), *p("", "", 0)]
                loop = f"for {q1} in @[@{{" + r.choice(["a", "a", "range(3)", "range(pick(4))", "a[n[0] & 1:]", "a[1]"]) + "@}@]"
                x = [x[0] + " " + loop] if k == "same" else [*x, "    " + loop]
                x += q("if ") if r.random() < 0.5 else []
                x += q("if ") if r.random() < 0.2 else []
                if k == "comps":
                    x += [f"    for {q2} in @{{range(one({q1} + 1))@}}"]
                    x += q("if ") if r.random() < 0.5 else []
                a, b = ("len({", "})") if k == "dcomp" else r.choice([("sum([", "])"), ("sum(", ")"), ("len({", "})"), ("any(", ")")])
                return ["@(" + a, *x, b + "@)"]
            case "acomp":
                q1 = f"q{self.id()}"
                return ["@(len([", "    @{" + r.choice(["await tick()", self.part()]) + "@}", f"    async for {q1} in @a@{{each(one(3))@}}@]", *q("if ")[: r.choice([0, 1])], "])@)"]
            case "give":
                return ["add(", *p("", ","), "    (yield @{" + self.part() + "@}) or 1,", *p(), ")"]
            case "wait":
                return ["add(", *p("", ","), "    await @{tick(" + self.part() + ")@},", *p(), ")"]

    def sub(self, c, deep):
        x = self.x(c, max(deep - 1, 0))
        return ["    @<" + x[0], *["    " + l for l in x[1:]]][:-1] + ["    " + x[-1] + "@>"] if len(x) > 1 else ["    @<" + x[0] + "@>"]

    # ---- statements

    def leave(self, c):
        return {"int": "return n[0]", "gen": "return", "none": "n[0] += 1"}[c["leaves"]]

    def some(self, d, k, c):
        for _ in range(k):
            self.stmt(d, c)

    def branch(self, d, c, k=2):
        self.some(d + 1, self.r.randint(1, k), c)

    def wide(self, d, c):
        r = self.r
        kinds = ["add", "add", "add", "add", "set", "item", "item", "attr", "pair", "assert", "assert", "raise", "test", "test", "elif", "while", "for", "with", "withs", "match", "match", "def", "class", "note", "return", "del"] + ["yield", "yield", "send"] * c["gives"] + ["from"] * (c["gives"] > c["waits"]) + ["await", "awith", "afor"] * c["waits"]
        k, u = r.choice(kinds), self.id()
        x = lambda: self.x(c)
        match k:
            case "add":
                self.say(d, self.many(r.choice(["n[0] += ", "n[0] = "]), x()))
            case "set":
                self.say(d, self.many(f"v{u} = w = ", x()))
            case "note":
                self.say(d, self.many(f"v{u}: int = ", x()))
            case "item":
                self.say(d, ["n[", "    @{" + self.part() + " & 1@}", *self.many(r.choice(["] = ", "] += "]), x())])
            case "attr":
                self.say(d, ["Box(", "    @{" + self.part() + "@}", *self.many(").n = ", x())])
            case "pair":
                self.say(d, [f"v{u}, n[", "    @{" + self.part() + " & 1@}", "] = (", "    @{" + self.part() + "@},", "    @{" + self.part() + "@},", ")"])
            case "assert":
                self.say(d, self.many("assert ", x(), ", (") + ["    @{" + self.part() + "@}", ")"])
            case "raise":
                self.put(d, "if chance(3):", "if")
                self.say(d + 1, ["raise ValueError(", "    @{" + self.part() + "@}", ") from TypeError(", "    @{" + self.part() + "@}", ")"])
            case "test":
                self.say(d, self.many("if ", x(), ":"), False)
                self.branch(d, c, 1)
                if r.random() < 0.5:
                    self.put(d, "else:", False)
                    self.branch(d, c, 1)
            case "elif":
                self.put(d, f"if {self.cond()}:", "if")
                self.branch(d, c, 1)
                self.say(d, self.many("elif ", x(), ":"), False)
                self.branch(d, c, 1)
                self.put(d, "else:", False)
                self.branch(d, c, 1)
            case "while":
                self.put(d, f"g{u} = [1, 2, 3]")
                self.put(d, "@(while @w(", False)
                self.put(d + 1, f"@{{g{u}@}}", False)
                self.put(d + 1, "and @{" + self.cond() + "@}", False)
                self.put(d, ")@W:@)", False)
                self.put(d + 1, f"g{u}.pop()")
                self.branch(d, {**c, "loop": 1}, 1)
            case "for":
                self.say(d, [f"@(for i{u}, j{u} in @[zip(", "    @{a@},", "    @{" + r.choice(["a", "range(pick(3))", "[1, boom()]"]) + "@},", ")@]:@)"], False)
                self.put(d + 1, "n[0] += 1")
                self.branch(d, {**c, "loop": 1}, 1)
                if r.random() < 0.3:
                    self.put(d, "else:", False)
                    self.branch(d, c, 1)
            case "with":
                self.say(d, ["with Box(", "    @{" + self.part() + "@}", f") as b{u}:"], False)
                self.branch(d, c)
            case "withs" | "awith":
                self.say(d, ["with (" if k == "withs" else "async with (", "    Box(@{" + self.part() + f"@}}) as b{u},", "    Box(@{" + self.part() + "@}),", "):"], False)
                self.branch(d, c)
            case "match":
                self.say(d, ["match (", "    @{" + self.part() + "@}", "):"], False)
                for i in range(r.randint(1, 3)):
                    self.say(d + 1, [r.choice([f"case {i}", f"case int(v{u})", f"case {i} | 7"]) + " if (", "    @{" + self.cond() + "@}", "):"], False)
                    self.some(d + 2, 1, c)
                if r.random() < 0.6:
                    self.put(d + 1, "case _:", False)
                    self.some(d + 2, 1, c)
            case "def":
                self.say(d, ["@same(", "    @{" + self.part() + "@}", ")"], False)
                self.put(d, "@same(@{one(1)@})", False)
                self.head(d, f"def g{u}(")
                at, self.enters = self.enters, 0
                self.put(d + 1, "v=@{" + self.part() + "@},", False)
                self.put(d + 1, "*,", False)
                self.put(d + 1, "k=@{" + self.part() + "@},", False)
                self.put(d, "):", False)
                self.enters = at
                c2 = {"leaves": "int", "loop": 0, "gives": 0, "waits": 0, "fn": 0}
                self.put(d + 1, "n[0] += 1")
                self.some(d + 1, r.randint(0, 2), c2)
                self.put(d + 1, "return v")
                self.put(d, f"n[0] += g{u}()")
            case "class":
                self.say(d, ["@same(", "    @{" + self.part() + "@}", ")"], False)
                self.say(d, [f"class K{u}(", "    @{" + r.choice(["Base", "Base", "(Base if pick(4) else 0)"]) + "@},", "    k=@{" + self.part() + "@},", "):"], False)
                self.put(d + 1, "z = one(1)")
                self.say(d + 1, ["y = add(", "    @{" + self.part() + "@},", "    @{" + self.part() + "@},", ")"])
                self.put(d + 1, "z = 2")
            case "return":
                self.put(d, "if chance(3):", "if")
                self.say(d + 1, self.many("return " if c["leaves"] == "int" else "n[0] += ", x()))
            case "del":
                self.say(d, ["del [*a][", "    @{" + self.part() + "@}", "]"])
            case "yield":
                self.say(d, self.many("yield ", x()))
            case "send":
                self.say(d, self.many("n[0] += (yield ", x(), ") or 1"))
            case "from":
                self.say(d, ["yield from range(", "    @{" + self.part() + "@}", ")"])
            case "await":
                self.say(d, self.many("n[0] += await tick(", x(), ")"))
            case "afor":
                self.put(d, f"@(async for i{u} in @aeach(", False)
                self.put(d + 1, "@{" + self.part() + "@}", False)
                self.put(d, ")@]:@)", False)
                self.put(d + 1, "n[0] += 1")
                self.branch(d, {**c, "loop": 1}, 1)

    def stmt(self, d, c):
        r = self.r
        kinds = ["one", "wide", "wide", "wide", "wide", "wide", "throw", "throw", "leave", "if", "for", "while", "try", "try", "try", "with", "call", "call"]
        if d > 5:
            kinds = ["one", "throw", "leave"]
        elif d > 3:
            kinds = ["one", "wide", "throw", "leave", "if", "call"]
        kinds += ["jump", "jump"] * c["loop"]
        k, u, loop = r.choice(kinds), self.id(), {**c, "loop": 1}
        match k:
            case "one":
                self.put(d, f"n[0] += one({u})")
            case "wide":
                self.wide(d, c)
            case "throw":
                self.put(d, "if chance(5):", "if")
                self.put(d + 1, r.choice(["n[0] = a[n[0] + 99]", "n[0] //= sup.zero", "boom()", 'raise ValueError("p")', "n[0] = len(None)", 'n[0] = int("q")', f"v{u}, w = [1]"]))
            case "leave":
                self.put(d, "if chance(6):", "if")
                self.put(d + 1, self.leave(c))
            case "jump":
                self.put(d, f"if {self.cond()}:", "if")
                self.put(d + 1, r.choice(["break", "continue"]))
            case "if":
                self.put(d, f"if {self.cond()}:", "if")
                self.branch(d, c)
                if r.random() < 0.5:
                    self.put(d, f"elif {self.cond()}:", "if")
                    self.branch(d, c)
                if r.random() < 0.5:
                    self.put(d, "else:", False)
                    self.branch(d, c)
            case "for":
                self.put(d, f"@(for i{u} in @[@{{" + r.choice(["a", "range(3)", "range(one(n[0]))", "[]"]) + "@}@]:@)", False)
                self.put(d + 1, f"n[0] += i{u}")
                self.branch(d, loop)
                if r.random() < 0.4:
                    self.put(d, "else:", False)
                    self.branch(d, c, 1)
            case "while":
                self.put(d, f"g{u} = [1, 2, 3]")
                self.put(d, f"@(while @w@{{g{u}@}} and {self.cond()}@W:@)", False)
                self.put(d + 1, f"g{u}.pop()")
                self.branch(d, loop)
                if r.random() < 0.4:
                    self.put(d, "else:", False)
                    self.branch(d, c, 1)
            case "try":
                self.put(d, "try:", False)
                self.branch(d, c, 3)
                has = r.random() < 0.8
                for t in r.choice([["ValueError"], ["Exception"], ["TypeError", "ValueError"], ["(TypeError, IndexError)", "Exception"], [""]]) if has else []:
                    self.put(d, r.choice([f"except @{{{t}@}} as e{u}:", f"except @{{{t}@}}:"]) if t else "except:", False)
                    self.branch(d, c)
                if has and r.random() < 0.4:
                    self.put(d, "else:", False)
                    self.branch(d, c)
                if not has or r.random() < 0.4:
                    self.put(d, "finally:", False)
                    self.branch(d, {**c, "loop": 0, "leaves": "none", "gives": 0})
            case "with":
                self.put(d, f"with @{{Box({self.part()})@}} as b{u}:", False)
                self.branch(d, c)
            case "call":
                if not c["fn"]:
                    return self.put(d, "one(2)")
                j = r.randrange(c["fn"])
                to = self.kinds[j]
                if to == "int":
                    self.put(d, f"n[0] += int(f{j}(a, d + 1))")
                elif to == "async" and c["waits"]:
                    self.put(d, f"n[0] += int(await f{j}(a, d + 1))")
                elif to == "gen":
                    self.put(d, f"@(for i{u} in @[@{{f{j}(a, d + 1)@}}@]:@)", False)
                    self.put(d + 1, "n[0] += 1")
                    self.branch(d, loop, 1)
                elif to == "agen" and c["waits"]:
                    self.put(d, f"@(async for i{u} in @a@{{f{j}(a, d + 1)@}}@]:@)", False)
                    self.put(d + 1, "n[0] += 1")
                    self.branch(d, loop, 1)
                else:
                    self.put(d, "one(3)")

    def function(self, i):
        kind = self.r.choice(["int", "int", "async", "gen", "gen", "agen"])
        self.put(0, "", False)
        self.put(0, "", False)
        c = {"leaves": "gen" if "gen" in kind else "int", "loop": 0, "gives": int("gen" in kind), "waits": int(kind[0] == "a"), "fn": i}
        self.head(0, ("async " if kind[0] == "a" else "") + f"def f{i}(a, d):")
        self.put(1, "n = [0, 0]")
        self.put(1, "if d > 3:", "if")
        self.put(2, self.leave(c))
        if c["gives"]:
            self.put(1, "yield 1")
        self.some(1, self.r.randint(3, 6), c)
        self.put(1, "yield n[0]" if c["gives"] else "return n[0]")
        self.kinds.append(kind)


def write(d, seed):
    p = Program(seed)
    os.makedirs(os.path.join(d, "marked"))
    test = ["import asyncio", "import unittest", "", "import lines", "", "", "class Lines(unittest.TestCase):", "    def test_lines(self):"]
    for i, k in enumerate(p.kinds):
        for much in (99, 1):
            run = {"int": f"lines.f{i}([4, 5], 0)", "async": f"asyncio.run(lines.f{i}([4, 5], 0))", "gen": f"some(lines.f{i}([4, 5], 0), {much})", "agen": f"asyncio.run(asome(lines.f{i}([4, 5], 0), {much}))"}[k]
            test += ["        try:", f"            said.append({run})", "        except Exception as e:", "            said.append(repr(e))"]
    test += ["", "", "said = []", "", "", "def some(it, k):", "    out = []", "    for x in it:", "        out.append(x)", "        if len(out) > k:", "            break", "    return out",
             "", "", "async def asome(it, k):", "    out = []", "    async for x in it:", "        out.append(x)", "        if len(out) > k:", "            break", "    await it.aclose()", "    return out", ""]
    for at, l in ((d, p.lines), (os.path.join(d, "marked"), ["import marks as M; " + p.marked[0], *p.marked[1:]])):
        for name, text in (("lines.py", "\n".join(l) + "\n"), ("sup.py", SUP.replace("SEED", str(seed * 7919 + 1))), ("test_lines.py", "\n".join(test))):
            with open(os.path.join(at, name), "w") as f:
                f.write(text)
    with open(os.path.join(d, "marked", "marks.py"), "w") as f:
        f.write(MARKS)
    with open(os.path.join(d, "marked", "has"), "w") as f:
        f.write("".join(f"3 {n}\n" for n in sorted(p.lined)))


def marks(d):
    sys.path.insert(0, os.path.join(d, "marked"))
    import marks
    import test_lines

    test_lines.Lines("test_lines").test_lines()
    print("\n".join(marks.log))
    with open(os.path.join(d, "marked", "has")) as f:
        print(f.read(), end="")
    with open(os.path.join(d, "said"), "w") as f:
        f.write(repr(test_lines.said))


if __name__ == "__main__":
    if sys.argv[1] == "write":
        write(sys.argv[2], int(sys.argv[3]))
    else:
        marks(sys.argv[2])
