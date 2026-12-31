"""Writes program.json and coverage.json after the test, from the source and what the runs left."""
import ast
import bisect
import builtins
import dis
import glob
import importlib.util
import json
import os
import re
import shlex
import sys

from . import weave

DOCS = "https://docs.python.org/3/library/"
FUNCS = weave.FUNCS
START = ("RESUME", "COPY_FREE_VARS", "MAKE_CELL", "RETURN_GENERATOR", "POP_TOP", "NOT_TAKEN")
ENDS = ("END_FOR", "POP_ITER", "END_ASYNC_FOR")


def untold(c):
    """Lines after a loop that Python 3.14 and later can't tell of: the code before the loop's end is of the same line, as for a return that is there twice."""
    last, ended = None, False
    for i in dis.get_instructions(c):
        l = i.positions.lineno
        if i.opname in ENDS:
            ended = True
            continue
        if ended and l == last and sys.version_info >= (3, 14):
            yield l
        ended, last = False, l or last


def lines_of(code, w, late):
    """The lines of each function that have code, with the columns where it starts, and those that more than one code object has.
    In a file that was imported late, a line that is also outside of functions is left out: the import ran it."""
    fn = {id(c) for c, _ in weave.codes(code, w)}
    part = {id(c) for c in weave.bodies(code, w)} | {id(c) for c in weave.comps(code)}
    seen, twice, around = {}, set(), set()

    def walk(c, inside):
        for x in c.co_consts:
            if not hasattr(x, "co_consts"):
                continue
            ours = id(x) in fn or inside and id(x) in part
            if ours:
                has, begun = {}, False
                for i in dis.get_instructions(x):
                    p = i.positions
                    if begun and i.opname not in START and p.lineno and p.col_offset is not None and (p.lineno, p.col_offset) != (p.end_lineno, p.end_col_offset):  # which is no code of the source
                        has.setdefault(p.lineno, set()).add((p.col_offset + 1, p.end_lineno, p.end_col_offset + 1))
                    begun = begun or i.opname == "RESUME"
                around.update(untold(x))
                twice.update(has.keys() & seen.keys())
                for l, c in has.items():
                    seen.setdefault(l, set()).update(c)
            else:
                around.update(l for _, _, l in x.co_lines() if l and late)
            walk(x, ours)

    walk(code, False)
    around.update(l for _, _, l in code.co_lines() if l and late)
    return {l: c for l, c in seen.items() if l not in around}, twice


def pieces(tree):
    """Where the statement of each line starts. The body of one isn't a part of it."""
    out = {}
    for n in ast.walk(tree):
        if isinstance(n, ast.stmt):
            inner = [x.lineno for k in ("body", "handlers", "cases") for x in getattr(n, k, ()) if hasattr(x, "lineno")]
            for l in range(n.lineno, (min(inner) if inner else n.end_lineno + 1)):
                out[l] = n.lineno, n.col_offset + 1
    return out


def coverage(w, source, rel, hits, late):
    # The marks are in w.tree, so the lines come from a second look at the source.
    code = compile(source, rel, "exec", dont_inherit=True, optimize=0)
    seen, twice = lines_of(code, w, late)
    exact = {l: s for s, l in w.exact.items() if l not in twice}
    at = {s["id"]: s["a"] for s in w.segs}
    out, on = [], {}
    for s in w.segs:
        for l in range(s["a"][0], s["b"][0] + 1):
            on.setdefault(l, []).append(s)
    whole = pieces(ast.parse(source))

    def parts(l, around=False):
        """The segments of a statement that are on a line, also those around them."""
        for c in {c for c, *_ in seen.get(l, ())} or {len(w.lines[l - 1]) - len(w.lines[l - 1].lstrip()) + 1}:
            inside = [(s["a"], s["id"]) for s in on.get(l, ()) if s["a"] <= [l, c] < s["b"]]
            if inside and l in whole:
                for _, s in inside if around else [max(inside)]:
                    yield whole[l], s

    began = {x for l in whole if hits.get(str(l)) for x in parts(l, True)}
    for a in {whole[l] for l in whole if hits.get(str(l))}:
        inside = [(s["a"], s["id"]) for s in on.get(a[0], ()) if s["a"] <= [*a] < s["b"]]
        if inside:
            began.add((a, max(inside)[1]))
    for l in sorted(seen.keys() - w.left):
        if not hits.get(str(l)) and began.intersection(parts(l)):
            continue  # it was left in the middle, and the trace module tells of a line when something on it is done, which can be the last of all
        cols, need = {}, set()  # one for each segment
        for c, *to in sorted(seen[l]):
            inside = [s for s in on.get(l, ()) if s["a"] <= [l, c] < s["b"]]
            s = max(inside, key=lambda s: (s["a"], s["id"])) if inside else None
            cols.setdefault(s["id"] if s else -1, c)
            around = [x for x in inside if x["b"] >= to]
            if around and s["id"] not in w.clauses:
                need.add(max(around, key=lambda s: (s["a"], s["id"]))["id"])
        if need - cols.keys():  # a part that may not run starts where all of it does, so no column tells of the rest
            continue
        b = {"file": rel, "line": l, "cols": [*cols.values()], "hits": hits.get(str(l), 0)}
        if l in exact:
            b["counts"], b["cols"] = True, [at[exact[l]][1], *b["cols"]]
        out.append(b)
    return out


# ---- what names stand for

class Module:
    def __init__(self, rel, pkg, tree, lines):
        self.rel, self.pkg, self.tree, self.lines = rel, pkg, tree, lines
        self.short = pkg.rpartition(".")[2]
        self.top = {}  # names to meanings: ("def", index), ("class", index, Class), ("module", name), ("var", index, type)


class Class:
    def __init__(self, bases):
        self.bases, self.has = bases, {}


class Names:
    """Finds what most names stand for, without types: what can't be told from the text has no link."""

    def __init__(self, files):
        self.modules, self.defs, self.refs, self.urls = {}, [], {}, {}
        for f in files:
            m = Module(*f)
            self.modules[m.pkg] = m
        for m in self.modules.values():
            self.collect(m)
        for m in self.modules.values():
            self.out = self.refs.setdefault(m.rel, [])
            self.m = m
            self.visit(m.tree, [m.top], None)

    def define(self, m, kind, name, sig, line):
        self.defs.append({"kind": kind, "name": name, "sig": sig, "file": m.rel, "line": line})
        return len(self.defs) - 1

    def url(self, kind, name, url):
        if url not in self.urls:
            self.defs.append({"kind": kind, "name": name, "sig": name, "url": url})
            self.urls[url] = len(self.defs) - 1
        return self.urls[url]

    def text(self, m, n):
        s = m.lines[n.lineno - 1].decode(errors="replace").strip()
        return s if len(s) <= 120 else s[:119] + "…"

    def sig(self, n):
        if isinstance(n, ast.ClassDef):
            of = ", ".join(ast.unparse(x) for x in (*n.bases, *n.keywords))
            return f"class {n.name}" + (f"({of})" if of else "")
        return ("async " if isinstance(n, ast.AsyncFunctionDef) else "") + f"def {n.name}({ast.unparse(n.args)})" + (f" -> {ast.unparse(n.returns)}" if n.returns else "")

    def collect(self, m):
        self.bind(m, m.tree.body, m.top, m.short + ".")

    def bind(self, m, body, scope, prefix, var="var"):
        """The names that statements set, without those in functions and classes."""
        todo = list(body)[::-1]
        while todo:
            n = todo.pop()
            if isinstance(n, FUNCS):
                scope.setdefault(n.name, ("def", self.define(m, "func", prefix + n.name, self.sig(n), n.lineno)))
            elif isinstance(n, ast.ClassDef):
                c = Class(n.bases)
                scope.setdefault(n.name, ("class", self.define(m, "type", prefix + n.name, self.sig(n), n.lineno), c))
                self.bind(m, n.body, c.has, prefix + n.name + ".", "field")
                for f in n.body:
                    if isinstance(f, FUNCS) and f.args.args:
                        me = f.args.args[0].arg
                        for x in ast.walk(f):
                            if isinstance(x, ast.Attribute) and isinstance(x.ctx, ast.Store) and isinstance(x.value, ast.Name) and x.value.id == me and x.attr not in c.has:
                                c.has[x.attr] = ("var", self.define(m, "field", prefix + n.name + "." + x.attr, self.text(m, x), x.lineno), None)
            elif isinstance(n, ast.Import):
                for a in n.names:
                    scope.setdefault(a.asname or a.name.partition(".")[0], ("module", a.name if a.asname else a.name.partition(".")[0]))
            elif isinstance(n, ast.ImportFrom):
                base = n.module or ""
                if n.level:
                    up = m.pkg.split(".")
                    up = up[: len(up) - n.level + (1 if m.rel.endswith("__init__.py") else 0)]
                    base = ".".join([*up, *([n.module] if n.module else [])])
                for a in n.names:
                    scope.setdefault(a.asname or a.name, ("from", base, a.name))
            elif isinstance(n, ast.Lambda):
                pass
            else:
                if isinstance(n, ast.Name) and isinstance(n.ctx, ast.Store) and n.id not in scope:
                    scope[n.id] = ("var", self.define(m, var, prefix + n.id, self.text(m, n), n.lineno), None)
                elif isinstance(n, ast.ExceptHandler) and n.name and n.name not in scope:
                    scope[n.name] = ("var", self.define(m, var, n.name, self.text(m, n), n.lineno), None)
                if isinstance(n, ast.Assign) and isinstance(n.value, ast.Call) or isinstance(n, ast.AnnAssign):
                    t = n.annotation if isinstance(n, ast.AnnAssign) else n.value.func
                    for x in n.targets if isinstance(n, ast.Assign) else [n.target]:
                        if isinstance(x, ast.Name) and x.id not in scope:
                            scope[x.id] = ("var", self.define(m, var, prefix + x.id, self.text(m, x), x.lineno), t)
                todo += list(ast.iter_child_nodes(n))[::-1]

    def meaning(self, x, deep=0):
        """Follows an import to what it brings."""
        if x and x[0] == "from" and deep < 10:
            m = self.modules.get(x[1])
            if m and x[2] in m.top:
                return self.meaning(m.top[x[2]], deep + 1)
            if f"{x[1]}.{x[2]}".lstrip(".") in self.modules:
                return ("module", f"{x[1]}.{x[2]}".lstrip("."))
            return ("lib", x[1], x[2])
        return x

    def look(self, name, scopes):
        for s in reversed(scopes):
            if name in s:
                return self.meaning(s[name])
        return None

    def kind(self, n, scopes, deep=0):
        """What an expression stands for, or None."""
        if deep > 10 or n is None:
            return None
        if isinstance(n, ast.Name):
            return self.look(n.id, scopes)
        if isinstance(n, ast.Constant) and type(n.value) is str:  # an annotation in quotes
            return self.look(n.value, scopes)
        if isinstance(n, ast.Attribute):
            return self.member(self.kind(n.value, scopes, deep + 1), n.attr, scopes, deep + 1)
        if isinstance(n, ast.Call):
            c = self.kind(n.func, scopes, deep + 1)
            return ("object", None, c[2]) if c and c[0] == "class" else None
        return None

    def member(self, x, name, scopes, deep=0):
        x = self.meaning(x)
        if x is None or deep > 10:
            return None
        if x[0] == "var":
            c = self.kind(x[2], scopes, deep + 1) if len(x) > 2 and x[2] is not None else None
            x = ("object", None, c[2]) if c and c[0] == "class" else None
        if x is None:
            return None
        if x[0] in ("class", "object"):
            c = x[-1]
            if name in c.has:
                return self.meaning(c.has[name])
            for b in c.bases:
                k = self.kind(b, scopes, deep + 1)
                if k and k[0] == "class":
                    got = self.member(k, name, scopes, deep + 1)
                    if got:
                        return got
        if x[0] == "module":
            m = self.modules.get(x[1])
            if m and name in m.top:
                return self.meaning(m.top[name])
            if x[1] + "." + name in self.modules:
                return ("module", x[1] + "." + name)
            return ("lib", x[1], name)
        return None

    def ref(self, line, col, name, x):
        x = self.meaning(x)
        if x is None:
            return
        if x[0] in ("def", "class", "var", "object"):
            i = x[1]
            if i is None:
                return
        elif x[0] == "module":
            m = self.modules.get(x[1])
            if m:
                key = "module " + x[1]
                if key not in self.urls:
                    self.urls[key] = self.define(m, "package", x[1], "module " + x[1], 1)
                i = self.urls[key]
            elif x[1].partition(".")[0] in sys.stdlib_module_names:
                i = self.url("package", x[1], f"{DOCS}{x[1]}.html")
            else:
                return
        elif x[0] == "lib" and x[1].partition(".")[0] in sys.stdlib_module_names:
            i = self.url("type" if x[2][:1].isupper() else "func", f"{x[1]}.{x[2]}", f"{DOCS}{x[1]}.html#{x[1]}.{x[2]}")
        else:
            return
        self.out.append([line, col + 1, len(name.encode()), i])

    def visit(self, n, scopes, cls):
        if isinstance(n, (*FUNCS, ast.Lambda)):
            for x in (*getattr(n, "decorator_list", []), *n.args.defaults, *filter(None, n.args.kw_defaults)):
                self.visit(x, scopes, cls)
            own = {}
            a = n.args
            for i, p in enumerate((*a.posonlyargs, *a.args, *filter(None, [a.vararg]), *a.kwonlyargs, *filter(None, [a.kwarg]))):
                me = i == 0 and cls is not None and isinstance(n, FUNCS)
                d = self.define(self.m, "param", p.arg, ast.unparse(p), p.lineno)
                own[p.arg] = ("object", d, cls) if me else ("var", d, p.annotation)
                if p.annotation:
                    self.visit(p.annotation, scopes, cls)
            if getattr(n, "returns", None):
                self.visit(n.returns, scopes, cls)
            body = n.body if isinstance(n.body, list) else [n.body]
            away = {x for s in body for x in ast.walk(s) if isinstance(x, (ast.Global, ast.Nonlocal))}
            self.bind(self.m, body, own, "")
            for x in away:
                for name in x.names:
                    if name not in {p.arg for p in ast.walk(n.args) if isinstance(p, ast.arg)}:
                        own.pop(name, None)
            inner = [s for s in scopes if s is not getattr(cls, "has", None)] + [own]
            for x in body:
                self.visit(x, inner, None)
            return
        if isinstance(n, ast.ClassDef):
            for x in (*n.decorator_list, *n.bases, *n.keywords):
                self.visit(x, scopes, cls)
            c = self.look(n.name, scopes)
            c = c[2] if c and c[0] == "class" else Class([])
            for x in n.body:
                self.visit(x, [*scopes, c.has], c)
            return
        if isinstance(n, ast.Name):
            x = self.look(n.id, scopes)
            if x is None and hasattr(builtins, n.id):
                b = getattr(builtins, n.id)
                page = "exceptions" if isinstance(b, type) and issubclass(b, BaseException) else "functions" if callable(b) else ""
                if page:
                    self.out.append([n.lineno, n.col_offset + 1, len(n.id.encode()), self.url("type" if isinstance(b, type) else "func", n.id, f"{DOCS}{page}.html#{n.id}")])
            self.ref(n.lineno, n.col_offset, n.id, x)
        elif isinstance(n, ast.Attribute):
            self.ref(n.end_lineno, n.end_col_offset - len(n.attr.encode()), n.attr, self.member(self.kind(n.value, scopes), n.attr, scopes))
        elif isinstance(n, ast.ImportFrom):
            for a in n.names:
                self.ref(a.lineno, a.col_offset, a.name, self.look(a.asname or a.name, scopes))
        for x in ast.iter_child_nodes(n):
            self.visit(x, scopes, cls)


def ended(s):
    return re.sub(r'"n":\[[^\]]*\]', lambda m: re.sub(r'"([^":]+)"(?!:)', r'"\1 at the end"', m[0]), s, count=1)


LAG = re.compile(r',"lag":(\d+)}\n$')


def merge(log, late):
    """Puts the marks that were logged late before the event that each names, and numbers all events again. A ~ names
    variables that were set by the last test of a loop."""
    todo, ends = [], set()
    with open(late, encoding="utf-8") as f:
        for l in f:
            n, _, s = l.partition(" ")
            if not l.endswith("\n"):
                break
            if n == "~":
                ends.add(s.strip())
            else:
                todo.append((int(n), f"L{len(todo) + 1}", s))
    if not todo and not ends:
        return
    todo = [(n, ended(s) if key in ends else s) for n, key, s in sorted(todo, key=lambda x: x[0])][::-1]
    q, now, was, new = 0, {}, [0], [0]  # the last two: the numbers of the events here, and there
    with open(log, encoding="utf-8") as f, open(log + ".new", "w", encoding="utf-8") as out:
        for l in f:
            if not l.endswith("\n"):
                break
            n, _, rest = l[len('{"q":'):].partition(",")
            while todo and todo[-1][0] <= int(n):
                q += 1
                out.write(f'{{"q":{q},{todo.pop()[1]}')
            q += 1
            if n in ends:
                rest = ended(rest)
            if '"k":"e"' in rest:
                now[n] = q
            elif '"k":"o"' in rest:
                rest = re.sub(r'"of":(\d+)', lambda m: f'"of":{now[m[1]]}', rest, count=1)
            m = LAG.search(rest)
            if m:  # what is put in between counts, too
                rest = rest[:m.start()] + f',"lag":{q - 1 - new[bisect.bisect_right(was, int(n) - 1 - int(m[1])) - 1]}}}\n'
            was.append(int(n))
            new.append(q)
            out.write(f'{{"q":{q},{rest}')
        for i, (_, s) in enumerate(reversed(todo)):
            out.write(f'{{"q":{q + 1 + i},{s}')
    os.replace(log + ".new", log)


def said(job, mode):
    p = os.path.join(job.work, mode + ".said")
    if not os.path.exists(p):
        return {}
    with open(p, encoding="utf-8") as f:
        return json.load(f)


def command(job, framework):
    """What a person would type."""
    run = shlex.quote(job.run)
    if framework == "pytest":
        name = job.run.partition("[")[0]
        if "::" in name or name.endswith(".py"):
            return "pytest " + run
        if "." in job.run and "'" not in job.run:
            run = "'" + job.run.replace(".", " and ") + "'"
        return " ".join(["pytest", *([job.pkg] if job.pkg else []), "-k", run])
    return "python -m unittest" + (" discover -s " + job.pkg if job.pkg else "") + " -k " + run


def write(job):
    count, recorded = said(job, "count"), said(job, "record")
    p = {"format": 2, "starts": True, "objects": True, "module": os.path.basename(job.home or job.dir), "command": command(job, count.get("framework") or recorded.get("framework")),
         "files": {}, "fns": [], "segs": [], "loops": [], "refs": {}, "defs": [], "notes": []}
    files, hits, blocks, items = [], None, [], []
    if job.check and os.path.exists(os.path.join(job.work, "hits.json")):
        with open(os.path.join(job.work, "hits.json"), encoding="utf-8") as f:
            hits = json.load(f)
    if os.path.exists(os.path.join(job.work, "program.ndjson")):
        with open(os.path.join(job.work, "program.ndjson"), encoding="utf-8") as f:
            items = [x for l in f if l.endswith("\n") for x in json.loads(l).items()]
    end = dict(items).get("end", {})
    late = {v["file"] if k == "file" else v for k, v in items if k == "again" or k == "file" and v["late"]}
    for v in (v for k, v in items if k == "file"):
        with open(os.path.join(job.dir, *v["file"].split("/")), "rb") as r:
            source = importlib.util.decode_source(r.read()).encode()
        w = weave.Weaver(source, v["file"], v["pkg"], v["fn"], v["seg"], v["explained"])
        p["fns"] += w.fns
        p["segs"] += [{k: s[k] for k in ("fn", "a", "b", "under") if k in s} for s in w.segs]
        p["loops"] += w.loops
        p["files"][v["file"]] = ""
        files.append((v["file"], v["pkg"], ast.parse(source), w.lines))
        if hits is not None:
            blocks += coverage(w, source, v["file"], hits.get(v["file"], {}), v["file"] in late)
    try:
        names = Names(files)
        p["refs"], p["defs"] = names.refs, names.defs
    except RecursionError:  # links are only a help
        pass
    if end.get("short"):
        p["notes"].append("The test handled so much that later values were cut to a few words.")
    if count.get("main"):
        p["notes"].append(count["main"] + " was started as a program inside of the test, such as with runpy. What it did that way isn't recorded.")
    if "fork" in dict(items):
        p["notes"].append("The test started a copy of its process. What that one did isn't recorded.")
    if n := end.get("missed"):
        why = "codetrace failed to record them, with " + end["broke"] if end["broke"] else "the code was too close to Python's limit for recursion to record them"
        p["notes"].append(f"{n} {'event is' if n == 1 else 'events are'} missing: {why}.")
    job.write("program.json", p)
    if hits is not None:
        if count.get("dropped"):  # it didn't see all, so it can't say how often
            for b in blocks:
                b.pop("counts", None)
        job.write("coverage.json", {"tool": "Python's trace module", "blocks": blocks})
    late = os.path.join(job.work, "late.ndjson")
    for e in glob.glob(os.path.join(glob.escape(job.out), "events", "*.ndjson")):  # there is one at most
        merge(e, late)
