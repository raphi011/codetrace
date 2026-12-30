"""Adds calls to a syntax tree that tell which pieces of code start, and what variables become.

What a program does stays the same: a mark is a statement of its own, or "mark or value" where the
mark gives None. All other events come from sys.monitoring and need no change of the code.
"""
import ast

FUNCS = (ast.FunctionDef, ast.AsyncFunctionDef)
FORKS = (ast.If, ast.For, ast.AsyncFor, ast.While, ast.Try, ast.TryStar, ast.With, ast.AsyncWith, ast.Match)
COMPS = (ast.ListComp, ast.SetComp, ast.DictComp, ast.GeneratorExp)
AGAIN = (*COMPS, ast.Await, ast.Yield, ast.YieldFrom, ast.IfExp, ast.BoolOp)  # Python comes back to their line
B, T, V, W, X = "__codetrace_b__", "__codetrace_t__", "__codetrace_v__", "__codetrace_w__", "__codetrace_x__"


def start(n):
    at = min([n, *getattr(n, "decorator_list", [])], key=lambda x: (x.lineno, x.col_offset))
    return [at.lineno, at.col_offset + 1]


def end(n):
    return [n.end_lineno, n.end_col_offset + 1]


def below(n):
    """The end of a block: all of its last line is part of it."""
    return [n.end_lineno + 1, 1]


class Fn:
    def __init__(self, id, name, node):
        self.id, self.name, self.node = id, name, node
        self.lambdas = 0
        self.comp = False  # inside a comprehension or a generator expression
        self.cls = ""


class Weaver:
    """One file. fns, segs and loops are as in ADAPTERS.md, with the id that each has in the recording."""

    def __init__(self, src, rel, pkg, fn=0, seg=0, explained=False):
        self.rel, self.pkg, self.first, self.next = rel, pkg, fn, seg
        self.lines = src.split(b"\n")
        self.fns, self.segs, self.loops = [], [], []
        self.exact = {}  # segments whose first line runs once per start: id to line
        self.clauses = set()  # segments of an except with its type: all of a handler has its place
        self.withs = {}  # by where what they enter starts: the first line of the body and the last
        self.left = set()  # lines that the marks can't tell the truth about
        self.unpacks = []  # what doesn't run in the order of the text: where it starts and ends, and where what ran before it ends at the latest
        self.explained = explained  # pytest tells the text of asserts, so they get no marks
        self.dark = []  # segments that nothing tells of
        self.asserts = {}  # by line, those of several lines: the last one
        self.pieces = []  # of comprehensions over several lines: where each starts and ends
        self.froms = {}  # by where a yield from starts: the segment that starts with each value
        self.sets = False  # the expression at hand has something that sets variables
        self.around = 0  # how many loops are around the code at hand
        self.inside = None  # the class in a function whose body is at hand: what its names start with, and its node
        self.bodies = []  # (name, first line) of such classes
        self.heads = []  # (name, first line, fn) of functions, (None, range, fn) of lambdas
        self.names = {}
        self.outer = Fn(-1, "", None)
        self.tree = ast.parse(src)
        self.again = {l for n in ast.walk(self.tree) if isinstance(n, AGAIN) for l in range(n.lineno, n.end_lineno + 1)}
        self.attrs = {n.attr for n in ast.walk(self.tree) if isinstance(n, ast.Attribute) and isinstance(n.ctx, ast.Store)}
        self.attrs |= {n.id for c in ast.walk(self.tree) if isinstance(c, ast.ClassDef) for s in c.body for n in ast.walk(s) if isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store)}
        self.tree.body = [self.plain(s, self.outer, "", None) for s in self.tree.body]
        for s in self.dark:
            s["under"] = max((x["a"], x["id"]) for x in self.segs if x["fn"] == s["fn"] and "under" not in x and x["a"] <= s["a"] and s["b"] <= x["b"] and x not in self.dark)[1]

    # ---- names and places

    def name(self, scope, own):
        full = scope + own
        n = self.names[full] = self.names.get(full, 0) + 1
        return full if n == 1 else f"{full}#{n}"

    def colon(self, n):
        """The end of a signature."""
        a = n.args
        last = [x for x in (*a.posonlyargs, *a.args, a.vararg, *a.kwonlyargs, a.kwarg, *a.defaults, *a.kw_defaults, *getattr(n, "type_params", []), n.returns) if x]
        line, col = max([(x.end_lineno, x.end_col_offset) for x in last], default=(n.lineno, n.col_offset))
        while line <= len(self.lines):
            text = self.lines[line - 1].split(b"#")[0] if not last or line > n.lineno else self.lines[line - 1]
            i, hash = text.find(b":", col), text.find(b"#", col)
            if i >= 0 and not 0 <= hash < i:
                return [line, i + 2]
            line, col = line + 1, 0
        return start(n.body[0])

    # ---- marks

    def call(self, name, ref, *args):
        """Calls one of the runtime's functions, at the place of ref."""
        at = self.at(ref)
        return ast.Call(ast.Name(name, ast.Load(), **at), [a if isinstance(a, ast.AST) else ast.Constant(a, **at) for a in args], [], **at)

    def at(self, n):
        return {"lineno": n.lineno, "col_offset": n.col_offset, "end_lineno": n.lineno, "end_col_offset": n.col_offset}

    def seg(self, f, a, b, dark=False):
        self.segs.append({"id": self.next, "fn": f.id, "a": a, "b": b})
        self.next += 1
        if dark:
            self.dark.append(self.segs[-1])
        return self.next - 1

    def mark(self, ref, *segs):
        c = self.call(B, ref, *segs)
        return ast.Expr(c, lineno=c.lineno, col_offset=c.col_offset, end_lineno=c.lineno, end_col_offset=c.col_offset)

    def orr(self, x, *marks):
        return ast.BoolOp(ast.Or(), [*marks, x], lineno=x.lineno, col_offset=x.col_offset, end_lineno=x.end_lineno, end_col_offset=x.end_col_offset)

    def arm(self, x, f, after=None, before=None):
        """A part of an expression that may not run, or not in the order of the text. It starts after another one, with what is between them.
        What is behind it on its last line is a part of it if the next one begins further down."""
        s = self.seg(f, self.behind(after, x) if after else start(x), self.behind(x, before) if before else end(x))
        return self.orr(self.expr(x, f), self.call(B, x, s))

    def arms(self, values, f, first=1):
        """The parts of an expression where each may be the last to run, from one on."""
        wide = values[-1].end_lineno > values[0].lineno
        return [self.arm(x, f, values[i - 1] if wide else None, values[i + 1] if wide and i + 1 < len(values) else None) if i >= first else self.expr(x, f) for i, x in enumerate(values)]

    def last(self, t, f):
        """What an assignment sets is worked out after the value. The lines of it below its first are a segment of their own."""
        if isinstance(t, (ast.Tuple, ast.List)):
            t.elts[:] = [self.last(x, f) for x in t.elts]
        elif isinstance(t, ast.Starred):
            t.value = self.last(t.value, f)
        elif isinstance(t, (ast.Subscript, ast.Attribute)) and t.end_lineno > t.lineno:
            s = self.seg(f, [t.lineno + 1, 1], end(t))
            part = "value" if t.value.end_lineno > t.lineno or isinstance(t, ast.Attribute) or isinstance(t.slice, ast.Slice) else "slice"
            x = getattr(t, part)
            self.children(t, f)
            setattr(t, part, self.orr(getattr(t, part), self.call(B, x, s)))
        else:
            return self.expr(t, f)
        return t

    def behind(self, n, x):
        """Where the text after n starts that belongs to x."""
        return [n.end_lineno + 1, 1] if x.lineno > n.end_lineno else end(n)

    # ---- variables

    def targets(self, t, f, out):
        """What an assignment sets: the name, and how to get to the value from a variable."""
        if isinstance(t, (ast.Tuple, ast.List)):
            for x in t.elts:
                self.targets(x, f, out)
        elif isinstance(t, ast.Starred):
            self.targets(t.value, f, out)
        else:
            while isinstance(t, ast.Subscript):  # what changes is what it is in
                t = t.value
            path, x = [], t
            while isinstance(x, ast.Attribute):
                path.insert(0, x.attr)
                x = x.value
            if isinstance(x, ast.Name):
                mangled = tuple("_" + f.cls.lstrip("_") + p if p.startswith("__") and not p.endswith("__") and f.cls.strip("_") else p for p in path)
                key = (".".join([x.id, *path]), mangled)
                if not any(o[0] == key for o in out):
                    out.append((key, x.id))
        return out

    def values(self, f, ref, line, targets):
        if not targets or self.inside:  # the variables of a class aren't the function's
            return None
        at = self.at(ref)
        return self.call(V, ref, f.id, line, tuple(k for k, _ in targets), *(ast.Name(n, ast.Load(), **at) for _, n in targets))

    def stmt_of(self, call):
        return ast.Expr(call, lineno=call.lineno, col_offset=call.col_offset, end_lineno=call.lineno, end_col_offset=call.col_offset)

    # ---- functions

    def function(self, n, f, scope, cls):
        """A def. Its decorators and defaults run in the code around it."""
        n.decorator_list = [self.expr(d, f) for d in n.decorator_list]
        n.args.defaults = [self.expr(d, f) for d in n.args.defaults]
        n.args.kw_defaults = [d and self.expr(d, f) for d in n.args.kw_defaults]
        deco = [d.id if isinstance(d, ast.Name) else d.attr if isinstance(d, ast.Attribute) else "" for d in n.decorator_list]
        own = n.name + ("." + deco[-1] if deco and deco[-1] in ("setter", "deleter") else "")
        a = self.colon(n)
        if n.body[0].lineno > a[0]:
            body, a = a[0], [a[0] + 1, 1]
        else:
            body = a[0]
        if n.decorator_list:
            self.left.add(n.lineno)  # trace tells only of the decorators
        was, self.inside, self.around = (self.inside, self.around), None, 0
        x = self.enter(n, self.name(scope, own), f, body, a, below(n), cls is not None and "staticmethod" not in deco)
        x.cls = cls.name if cls else f.cls
        first = start(n)[0]
        self.heads.append((n.name, first, x.id))
        body, doc = n.body, []
        if isinstance(body[0], ast.Expr) and isinstance(body[0].value, ast.Constant) and isinstance(body[0].value.value, str):
            doc, body = body[:1], body[1:]
            if not body:
                self.left.add(n.lineno)  # all that runs is the return, and that has the line of the def
        if body and start(body[0])[0] > a[0] - (a[1] == 1):
            self.often(self.fns[x.id - self.first]["seg"], body[0])
        n.body = doc + self.block(body, x)
        self.inside, self.around = was
        return n

    def enter(self, n, name, f, body, a, b, method=False):
        x = Fn(self.first + len(self.fns), name, n)
        g = n.args
        params = [p.arg for p in (*g.posonlyargs, *g.args, g.vararg, *g.kwonlyargs, g.kwarg) if p]
        out = {"id": x.id, "name": name, "pkg": self.pkg, "file": self.rel, "line": n.lineno, "body": body, "end": n.end_lineno,
               "params": params, "results": [""] if isinstance(n, ast.Lambda) or gives(n) else []}
        if method and (g.posonlyargs or g.args):
            out["recv"] = True
        if f.id >= 0 or isinstance(n, ast.Lambda):
            out["lit"] = True
            if f.id >= 0:
                out["of"] = self.fns[f.id - self.first].get("of") or f.name
        self.fns.append(out)
        self.segs.append({"id": self.next, "fn": x.id, "a": a, "b": b})  # it starts without a mark
        self.next += 1
        out["seg"] = self.next - 1
        return x

    # ---- statements

    def plain(self, n, f, scope, cls):
        """Code outside of functions stays as it is, but for the functions in it."""
        if isinstance(n, FUNCS):
            return self.function(n, f, scope, cls)
        if isinstance(n, ast.ClassDef):
            return self.klass(n, f, scope)
        if isinstance(n, ast.Lambda):
            return self.lamb(n, f, scope)
        for k, v in ast.iter_fields(n):
            if isinstance(v, list):
                v[:] = [self.plain(x, f, scope, cls) if isinstance(x, ast.AST) else x for x in v]
            elif isinstance(v, ast.AST) and k != "annotation":
                setattr(n, k, self.plain(v, f, scope, cls))
        return n

    def klass(self, n, f, scope):
        name = self.name(scope, n.name)
        for l in (n.decorator_list, n.bases):
            l[:] = [self.expr(x, f) if f.id >= 0 else self.plain(x, f, scope, None) for x in l]
        for k in n.keywords:
            k.value = self.expr(k.value, f) if f.id >= 0 else self.plain(k.value, f, scope, None)
        if f.id < 0:
            n.body = [self.plain(s, f, name + ".", n) for s in n.body]
            return n
        if n.decorator_list:
            self.left.add(n.lineno)
        self.bodies.append((n.name, start(n)[0]))
        doc = isinstance(n.body[0], ast.Expr) and isinstance(n.body[0].value, ast.Constant) and isinstance(n.body[0].value.value, str)
        was, self.inside = self.inside, (name + ".", n)
        # The names of the marks are looked up past the class: what it keeps its names in can be the project's.
        n.body = [*n.body[:doc], ast.Global([B, T, V, W, X], **self.at(n.body[0])), *self.block(n.body[doc:], f)]
        self.inside = was
        return n

    def lamb(self, n, f, scope):
        n.args.defaults = [self.expr(d, f) for d in n.args.defaults]
        n.args.kw_defaults = [d and self.expr(d, f) for d in n.args.kw_defaults]
        f.lambdas += 1
        x = self.enter(n, self.name(f.name + "." if f.id >= 0 else scope, f"lambda{f.lambdas}"), f, n.body.lineno, start(n.body), end(n.body))
        x.cls = f.cls
        self.heads.append((None, (start(n.body), end(n.body)), x.id))
        was, self.inside, self.around = (self.inside, self.around), None, 0
        n.body = self.expr(n.body, x)
        self.inside, self.around = was
        return n

    def block(self, body, f, *also, before=(), a=None):
        """The statements of a block. With also, its first segment starts here, after those."""
        out = []
        if not body:
            return out
        if also:
            s = self.open(f, body[0], a or start(body[0]), below(body[-1]), a is None or a[0] < body[0].lineno)
            out.append(self.mark(body[0], *[x for x in also if x is not True], s))
        out += before
        fresh = False
        for i, n in enumerate(body):
            if fresh:
                out.append(self.mark(n, self.open(f, n, start(n), below(body[-1]))))
            fresh = isinstance(n, (*FORKS, ast.ClassDef, ast.Return, ast.Raise, ast.Break, ast.Continue))
            out += self.stmt(n, f)
        return out

    def open(self, f, first, a, b, exact=True):
        s = self.seg(f, a, b)
        if exact:
            self.often(s, first)
        return s

    def often(self, s, first):
        """If the first statement runs once whenever the segment starts, its line tells how often."""
        l, c = start(first)
        if not isinstance(first, (*FORKS, *FUNCS, ast.ClassDef, ast.Global, ast.Nonlocal)) and first.end_lineno == l and not self.lines[l - 1][:c - 1].strip() \
                and l not in self.again and not any(isinstance(x, ast.Lambda) for x in ast.walk(first)):
            self.exact[s] = l

    def stmt(self, n, f):
        after = []
        match n:
            case ast.FunctionDef() | ast.AsyncFunctionDef():
                return [self.function(n, f, *(self.inside or (f.name + ".", None)))]
            case ast.ClassDef():
                return [self.klass(n, f, (self.inside or (f.name + ".",))[0])]
            case ast.Assign():
                t = []
                for x in n.targets:
                    self.targets(x, f, t)
                after = [self.values(f, n, n.lineno, t)]
                tall = max(x.end_lineno for x in n.targets) > n.lineno  # each has its segment, as the one below runs first
                n.value, n.targets[:] = self.arm(n.value, f) if tall else self.expr(n.value, f), [self.last(x, f) for x in n.targets]
                return [n, *[self.stmt_of(a) for a in after if a]]
            case ast.AugAssign():
                after = [self.values(f, n, n.lineno, self.targets(n.target, f, []))]
            case ast.AnnAssign():
                if n.value:
                    after = [self.values(f, n, n.lineno, self.targets(n.target, f, []))]
                    n.value = self.expr(n.value, f)
                return [n, *[self.stmt_of(a) for a in after if a]]
            case ast.If():
                n.test = self.expr(n.test, f)
                n.body = self.block(n.body, f, True)
                e = n.orelse
                if len(e) == 1 and isinstance(e[0], ast.If) and self.lines[e[0].lineno - 1][e[0].col_offset:].startswith(b"elif"):
                    s = self.seg(f, start(e[0]), below(e[0]))
                    self.stmt(e[0], f)
                    e[0].test = self.orr(e[0].test, self.call(B, e[0].test, s))
                else:
                    n.orelse = self.block(e, f, True)
                return [n]
            case ast.For() | ast.AsyncFor():
                n.iter = self.expr(n.iter, f)
                self.unpacks.append((start(n.target), end(n.target), end(n.iter)))
                self.loop(n, f, n.iter.end_lineno, self.targets(n.target, f, []))
                return [n]
            case ast.While():
                line, first = n.test.end_lineno, self.next
                self.sets, at = False, n.test
                n.test = self.expr(at, f)
                if self.sets:
                    n.test = self.orr(n.test, self.call(T, at, first, self.next, at.lineno, line))
                self.loop(n, f, line, [])
                return [n]
            case ast.With() | ast.AsyncWith():
                t = []
                for i in n.items:
                    x = i.context_expr
                    self.withs[x.lineno, x.col_offset] = n.body[0].lineno, n.end_lineno
                    i.context_expr = self.expr(i.context_expr, f)
                    if i.optional_vars:
                        self.targets(i.optional_vars, f, t)
                n.body = [*self.set(f, n.body[0], n.lineno, t), *self.block(n.body, f)]
                return [n]
            case ast.Try() | ast.TryStar():
                last = (n.orelse or n.handlers or n.body)[-1].end_lineno
                n.body = self.block(n.body, f)
                for h in n.handlers:
                    at = start(h.body[0])
                    named = self.set(f, h.body[0], h.lineno, self.targets(ast.Name(h.name), f, []) if h.name else [])
                    if h.type:
                        s = self.seg(f, start(h), self.behind(h.type, h.body[0]))  # with its name
                        self.clauses.add(s)
                        h.type = self.orr(self.expr(h.type, f), self.call(B, h.type, s))
                        h.body = self.block(h.body, f, True, before=named)
                    else:
                        h.body = self.block(h.body, f, True, before=named, a=start(h))
                n.orelse = self.block(n.orelse, f, True)
                if n.finalbody:  # with its keyword, which is on no node
                    at = next((i for i in range(n.finalbody[0].lineno - 1, last, -1) if self.lines[i - 1].lstrip().startswith(b"finally")), 0)
                    n.finalbody = self.block(n.finalbody, f, True, a=[at, n.col_offset + 1] if at else None)
                return [n]
            case ast.Match():
                self.match(n, f)
                return [n]
            case ast.Assert():  # pytest rewrites these, and tells their text
                self.asserts[n.lineno] = n.test.end_lineno
                if self.explained:
                    self.lost(n)
                    self.quiet(n.test, f)
                else:
                    n.test = self.expr(n.test, f)
                n.msg = n.msg and self.arm(n.msg, f, n.test)
                return [n]
        self.children(n, f)
        return [n, *[self.stmt_of(a) for a in after if a]]

    def set(self, f, ref, line, targets):
        v = self.values(f, ref, line, targets)
        return [self.stmt_of(v)] if v else []

    def loop(self, n, f, line, targets):
        s, last = self.next, n.body[-1].end_lineno
        self.around += 1
        n.body = self.block(n.body, f, True, before=self.set(f, n.body[0], n.lineno, targets))
        self.around -= 1
        self.loops.append({"fn": f.id, "line": n.lineno, "body": line, "end": last, "seg": s})
        n.orelse = self.block(n.orelse, f, True)

    def match(self, n, f):
        """A pattern can't have a mark. That a case ran tells that those before it were tried."""
        n.subject = self.expr(n.subject, f)
        tried = []
        for c in n.cases:
            below = c.guard and c.guard.end_lineno > c.pattern.end_lineno  # it runs only if the pattern fits
            to = self.behind(c.pattern, c.guard) if below else end(c.guard or c.pattern)
            tried.append(self.seg(f, [c.pattern.lineno, self.lines[c.pattern.lineno - 1].find(b"case") + 1], to))
            if c.pattern.end_lineno > c.pattern.lineno:
                self.seg(f, [c.pattern.lineno + 1, 1], end(c.pattern), dark=True)
            names = [x for p in ast.walk(c.pattern) for x in (getattr(p, "name", None), getattr(p, "rest", None)) if x]
            if c.guard:
                at = c.guard
                s = [self.seg(f, to, end(at))] if below else []
                if below:
                    self.left.add(at.lineno)  # Python gives the jump over it this line, too
                c.guard = self.orr(self.expr(at, f), self.call(B, at, *tried, *s))
            c.body = self.block(c.body, f, *[True] if c.guard else tried, before=self.set(f, c.body[0], c.pattern.lineno, [((x, ()), x) for x in names]))
        last = n.cases[-1]
        p = last.pattern
        while isinstance(p, ast.MatchOr):
            p = p.patterns[-1]
        while isinstance(p, ast.MatchAs) and p.pattern:
            p = p.pattern
        if last.guard or not isinstance(p, ast.MatchAs):
            at = last.pattern
            n.cases.append(ast.match_case(ast.MatchAs(lineno=at.lineno, col_offset=at.col_offset, end_lineno=at.lineno, end_col_offset=at.col_offset), None, [self.mark(at, *tried)]))

    # ---- expressions

    def children(self, n, f):
        for k, v in ast.iter_fields(n):
            if isinstance(v, list):
                v[:] = [self.expr(x, f) if isinstance(x, ast.AST) else x for x in v]
            elif isinstance(v, ast.AST) and k != "annotation":
                setattr(n, k, self.expr(v, f))

    def quiet(self, n, f):
        """Only the functions in an expression. Nothing tells of its arms."""
        first = n.values if isinstance(n, ast.BoolOp) else n.comparators if isinstance(n, ast.Compare) else None
        if not isinstance(n, ast.expr) or n.lineno == n.end_lineno:
            pass
        elif first and len(first) > 1:
            self.seg(f, self.behind(*first[:2]), end(n), dark=True)
        elif isinstance(n, (ast.IfExp, *COMPS)) or mixed(n):  # not in the order of the text
            self.seg(f, start(n), end(n), dark=True)
            self.unpacks.append((start(n), end(n), end(n)))
        for k, v in ast.iter_fields(n):
            for i, x in enumerate(v if isinstance(v, list) else [v]):
                if isinstance(x, ast.Lambda):
                    x = self.lamb(x, f, "")
                    if isinstance(v, list):
                        v[i] = x
                elif isinstance(x, ast.AST):
                    self.quiet(x, f)

    def lost(self, n):
        if n.end_lineno > n.lineno:
            self.left.update(range(n.lineno, n.end_lineno + 1))

    def expr(self, n, f):
        if f.id < 0:
            return self.plain(n, f, "", None)
        match n:
            case ast.Lambda():
                return self.lamb(n, f, "")
            case ast.IfExp():
                wide, body, test = n.end_lineno > n.lineno, n.body, n.test
                n.test = self.arm(test, f, body, n.orelse) if wide else self.expr(test, f)
                n.body, n.orelse = self.arm(body, f, before=test if wide else None), self.arm(n.orelse, f, test if wide else None)
            case ast.BoolOp():
                n.values = self.arms(n.values, f)
            case ast.NamedExpr():
                n.value = self.expr(n.value, f)
                if self.inside:
                    return n
                self.sets = True
                w = self.call(W, n, f.id, n.lineno, n.target.id, n)
                w.end_lineno, w.end_col_offset = n.end_lineno, n.end_col_offset
                return w
            case ast.Yield() if n.value and isinstance(f.node, ast.AsyncFunctionDef):  # Python hides what it gives
                v = self.expr(n.value, f)
                n.value = self.call(W, v, f.id, n.lineno, "yield", v)
            case ast.ListComp() | ast.SetComp() | ast.DictComp() | ast.GeneratorExp():
                was, self.inside, self.around = (self.inside, self.around), None, self.around
                self.comp(n, f)
                self.inside, self.around = was
                self.sets = True
                if isinstance(n, ast.GeneratorExp):  # another call may run it, also later
                    x = self.call(X, n, n, self.around > 0)
                    x.end_lineno, x.end_col_offset = n.end_lineno, n.end_col_offset
                    return x
            case ast.YieldFrom():
                s = self.froms[n.lineno, n.col_offset] = self.seg(f, end(n), end(n))
                self.loops.append({"fn": f.id, "line": n.lineno, "body": n.lineno, "end": n.end_lineno, "seg": s})
                self.children(n, f)
            case ast.Compare() if len(n.ops) > 1:
                n.left, *n.comparators = self.arms([n.left, *n.comparators], f, 2)
            case ast.Call() if mixed(n):
                below = max(a.lineno for a in n.args if isinstance(a, ast.Starred))
                first = min(k.lineno for k in n.keywords)
                n.func = self.expr(n.func, f)
                for i, a in enumerate(n.args):
                    if isinstance(a, ast.Starred) and a.lineno > first:
                        s = self.seg(f, start(a), end(a))
                        a.value = self.orr(self.expr(a.value, f), self.call(B, a.value, s))
                    else:
                        n.args[i] = self.expr(a, f)
                for k in n.keywords:
                    if k.lineno < below:
                        s = self.seg(f, start(k), end(k))
                        k.value = self.orr(self.expr(k.value, f), self.call(B, k.value, s))
                    else:
                        k.value = self.expr(k.value, f)
            case ast.expr_context() | ast.operator() | ast.unaryop() | ast.cmpop():
                pass
            case _:
                self.children(n, f)
        return n

    def comp(self, n, f):
        """Each round of a comprehension starts with a condition, the next part or the element. Each part starts where the one before it ends:
        they don't run in the order of the text."""
        line, last, had = n.lineno, n.end_lineno, len(self.segs)
        gens = n.generators
        sets = [self.targets(g.target, f, []) for g in gens]
        self.unpacks += [(start(g.target), end(g.target), end(g.iter)) for g in gens]
        one = "key" if isinstance(n, ast.DictComp) and n.key else "elt"
        element = getattr(n, one)
        value = getattr(n, "value", None) or element
        elt = self.seg(f, start(element), end(value))
        if len(gens) > 1 and gens[-1].iter.end_lineno != element.lineno or gens[-1].ifs and gens[-1].ifs[-1].end_lineno != element.lineno:
            self.left.add(element.lineno)  # Python gives the jump over it this line, too

        def first(k, x, s):
            marks = [self.call(B, x, s)]
            if k is not None:
                v = self.values(f, x, gens[k].target.lineno, sets[k])
                marks += [v] if v else []
                self.loops.append({"fn": f.id, "line": line, "body": line, "end": last, "seg": s})
            return marks

        def part(x):
            nonlocal prev
            s, prev = self.seg(f, self.behind(prev, x), end(x)), x
            return s

        prev = value
        todo = None  # the part whose rounds have no start yet
        for k, g in enumerate(gens):
            at, s = g.iter, part(g.iter)
            if todo is not None:
                self.around += 1
            g.iter = self.expr(at, f)
            if todo is not None or last > line:
                g.iter = self.orr(g.iter, *first(todo, at, s))
            todo = k
            for i, c in enumerate(g.ifs):
                s = part(c)
                if todo is not None:
                    self.around += 1
                g.ifs[i] = self.orr(self.expr(c, f), *first(todo, c, s))
                todo = None
        if todo is not None:
            self.around += 1
        if last > line:
            self.pieces += [(s["a"], s["b"]) for s in self.segs[had:]]
        if isinstance(n, ast.DictComp) and n.value:
            n.value = self.expr(n.value, f)
        setattr(n, one, self.orr(self.expr(element, f), *first(todo, element, elt)))


def mixed(n):
    """Whether a call has a * on a line below a keyword: it runs before that."""
    return isinstance(n, ast.Call) and any(isinstance(a, ast.Starred) and k.lineno < a.lineno for a in n.args for k in n.keywords)


def gives(n):
    """Whether a function returns something."""
    todo = list(n.body)
    while todo:
        x = todo.pop()
        if isinstance(x, ast.Return) and x.value and not (isinstance(x.value, ast.Constant) and x.value.value is None):
            return True
        if not isinstance(x, (*FUNCS, ast.Lambda, ast.ClassDef)):
            todo += ast.iter_child_nodes(x)
    return False


def codes(code, w):
    """Pairs each function's code with its id."""
    defs = {(name, line): id for name, line, id in w.heads if name}
    lambdas = [(at, id) for name, at, id in w.heads if not name]

    def walk(c):
        for x in c.co_consts:
            if not hasattr(x, "co_consts"):
                continue
            if x.co_name == "<lambda>":
                best = None
                at = next(([l, a + 1] for l, _, a, _ in x.co_positions() if l and a is not None and (l, a) != (x.co_firstlineno, 0)), None)
                for (a, b), id in lambdas:
                    if at and a <= at < b and (best is None or a > best[0]):
                        best = a, id
                if best:
                    yield x, best[1]
            elif (x.co_name, x.co_firstlineno) in defs:
                yield x, defs[x.co_name, x.co_firstlineno]
            yield from walk(x)

    return list(walk(code))


def bodies(code, w):
    """The code of classes in functions. It runs as part of the function."""
    for c in code.co_consts:
        if hasattr(c, "co_consts"):
            if (c.co_name, c.co_firstlineno) in w.bodies:
                yield c
            yield from bodies(c, w)


COMP = ("<genexpr>", "<listcomp>", "<setcomp>", "<dictcomp>")


def comps(code):
    """The code of comprehensions that Python didn't put into the function."""
    for c in code.co_consts:
        if hasattr(c, "co_consts"):
            if c.co_name in COMP:
                yield c
            yield from comps(c)
