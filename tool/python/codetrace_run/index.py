"""What codetrace index asks: what the code is, which tests there are, and what one of them reaches. See INDEX.md."""
import ast
import hashlib
import importlib.metadata
import importlib.util
import json
import os
import sys

from . import job, program, weave

FUNCTION = 1  # co_flags of code with fast locals: a function, not a module or the body of a class
HELPERS = {"os", "posixpath", "ntpath", "genericpath", "glob", "pathlib", "io", "_io", "codecs", "_collections_abc", "collections", "tempfile", "fnmatch", "contextlib", "functools", "shutil", "zipfile", "encodings", "codetrace_run"}
READERS = {"importlib", "_frozen_importlib", "_frozen_importlib_external", "zipimport", "_pytest", "pytest", "pluggy", "unittest", "argparse", "linecache", "inspect", "tokenize", "traceback", "trace", "pkgutil", "site", "sysconfig", "locale", "_colorize", "logging"}  # what they read is read the same for every test, or known otherwise


def digest(*parts):
    h = hashlib.sha256()
    for p in parts:
        h.update(p.encode("utf-8", "surrogatepass") + b"\0")
    return h.hexdigest()[:32]


# ---- the code

class File:
    """A file as the coverage sees it. Its functions are in the order of weave, and each has its pieces: a line, and where the code on it starts."""

    def __init__(self, dir, rel):
        with open(os.path.join(dir, *rel.split("/")), "rb") as f:
            self.source = importlib.util.decode_source(f.read()).encode()
        self.rel = rel
        self.woven = weave.Weaver(self.source, rel, module(dir, rel))
        self.pieces = {}  # by line: (function, number of the piece), for each function that has code there
        self.of = [[] for _ in self.woven.fns]
        for b in program.coverage(self.woven, self.source, rel, {}, False):
            for fn, col in self.owners(b).items():
                self.pieces.setdefault(b["line"], []).append((fn, len(self.of[fn])))
                self.of[fn].append([b["line"], col, b["line"], len(self.woven.lines[b["line"] - 1]) + 1])

    def owners(self, b):
        out = {}
        for c in b["cols"]:
            at = [b["line"], c]
            inside = [s for s in self.woven.segs if s["a"] <= at < s["b"]]
            if inside:
                fn = max(inside, key=lambda s: (s["a"], s["id"]))["fn"]
                out[fn] = min(c, out.get(fn, c))
        return out

    def describe(self):
        tree = ast.parse(self.source)
        defs = {(n.lineno, n.name): n for n in ast.walk(tree) if isinstance(n, weave.FUNCS)}
        lines = self.source.decode().split("\n")
        fns, blind = [], set()
        for f, ps in zip(self.woven.fns, self.of):
            n = next((defs[k] for k in defs if k[0] == f["line"] and k[1] == f["name"].split("#")[0].removesuffix(".setter").removesuffix(".deleter").rpartition(".")[2]), None)
            code = ast.dump(n) if n else "\n".join(lines[f["line"] - 1:f["end"]])
            if n and not ps:
                blind.add(id(n))  # nothing tells whether it ran, so it counts for all
            fns.append({"name": f["name"], "pkg": f["pkg"], "line": f["line"], "body": f["body"], "end": f["end"], "lit": f.get("lit", False), "of": f.get("of", ""),
                        "hash": digest(code, repr([p[1] for p in ps])), "pieces": ps})
        named = [x.id for x in ast.walk(tree) if isinstance(x, ast.Name)] + [x.attr for x in ast.walk(tree) if isinstance(x, ast.Attribute)]
        tests, is_test = [], job.TEST.search(os.path.basename(self.rel))

        def bare(body, scope):
            """Leaves out what is in functions, and all of a test that nothing else names: a new one changes nothing for the others."""
            out = []
            for n in body:
                if isinstance(n, weave.FUNCS):
                    if n.name.startswith("test"):
                        tests.append(scope + n.name)
                        if is_test and not n.decorator_list and n.name not in named and id(n) not in blind and not n.args.defaults:
                            continue
                    if id(n) not in blind and not any(id(x) in blind for x in ast.walk(n)):
                        n.body = []
                elif isinstance(n, ast.ClassDef):
                    n.body = bare(n.body, scope + n.name + ".")
                out.append(n)
            return out

        tree.body = bare(tree.body, "")
        return {"fns": fns, "shared": digest(ast.dump(tree)), "tests": tests}

    def parts(self, hits):
        """The pieces that ran, by function, and those where nobody can tell."""
        ran, maybe, told = {}, {}, set()
        for b in program.coverage(self.woven, self.source, self.rel, hits, False):
            told.add(b["line"])
            if b["hits"]:
                here = self.pieces.get(b["line"], [])
                for fn, k in here:  # with several functions on the line, one of them ran
                    (ran if len(here) == 1 else maybe).setdefault(fn, []).append(k)
        for l, here in self.pieces.items():
            if l not in told:
                for fn, k in here:
                    if hits.get(str(l)) or fn in ran:
                        maybe.setdefault(fn, []).append(k)
        blind = []
        for f in self.woven.fns:  # lines that the coverage doesn't tell of
            if f["id"] not in ran and f["id"] not in maybe and any(hits.get(str(l)) for l in range(f["body"], f["end"] + 1)):
                blind.append(f["id"])
        return ran, maybe, blind


def module(dir, rel):
    f = os.path.join(dir, *rel.split("/"))
    d = os.path.dirname(f)
    while os.path.exists(os.path.join(d, "__init__.py")) and d != dir:
        d = os.path.dirname(d)
    return os.path.relpath(f, d)[:-3].replace(os.sep, ".").removesuffix(".__init__")


def describe(j):
    out = {"python": sys.version, "packages": sorted({f"{d.name} {d.version}" for d in importlib.metadata.distributions() if d.name}), "files": {}}
    for rel in j["read"]:
        try:
            out["files"][rel] = File(j["dir"], rel).describe()
        except (SyntaxError, ValueError, RecursionError) as e:
            out["files"][rel] = {"why": f"it can't be read: {e}"}
    with open(os.path.join(j["work"], "described.json"), "w", encoding="utf-8") as f:
        json.dump(out, f)


def convert(j):
    """Turns the lines that ran into pieces of functions, for one test after the other."""
    known = {}
    for line in sys.stdin:
        with open(line.strip(), encoding="utf-8") as f:
            hits = json.load(f)
        out = {"ran": [], "maybe": [], "touch": []}
        for rel, h in hits.items():
            x = known.get(rel) or known.setdefault(rel, File(j["dir"], rel))
            ran, maybe, blind = x.parts(h)
            out["ran"] += [[rel, fn, *ks] for fn, ks in ran.items()]
            out["maybe"] += [[rel, fn, *ks] for fn, ks in maybe.items()]
            out["touch"] += [[rel, fn] for fn in blind]
        print(json.dumps(out), flush=True)


# ---- the tests

def last(text):
    return (text.strip().splitlines() or ["nobody knows why"])[-1].removeprefix("E ").strip()


class Watched(job.Job):
    """Counts lines in functions only, so an import during the test isn't taken for a call, and notes what is read."""

    def __init__(self, path):
        super().__init__(path)
        self.reads, self.starts = set(), {}
        self.skip = lambda code: not code.co_flags & FUNCTION and "<locals>" not in code.co_qualname

    def watch(self):
        sys.addaudithook(self.audit)
        get, job_ = os._Environ.__getitem__, self

        def __getitem__(env, key):
            if isinstance(key, str) and job_.reader():
                job_.reads.add("e " + key)
            return get(env, key)

        os._Environ.__getitem__ = __getitem__

    def reader(self):
        """The module that wants something read, or nothing if that is Python or the test framework."""
        f = sys._getframe(2)
        while f:
            top = f.f_globals.get("__name__", "").partition(".")[0]
            if top not in HELPERS:
                return "" if top in READERS else top
            f = f.f_back
        return ""

    def started(self, event, args):
        """What it starts can run code of the project, and nobody counts there."""
        name, at, env = args[0] if args else "", None, None
        if event == "subprocess.Popen":
            at, env = args[2], args[3]
            if name is None:
                name = args[1] if isinstance(args[1], (str, bytes)) else next(iter(args[1]), "")
        if event in ("os.posix_spawn", "os.exec"):
            env = args[2]
        if event == "os.spawn":
            name, env = args[1], args[3]
        if event == "os.system":
            name = "a shell"
        if event in ("os.fork", "os.forkpty"):
            name = "a copy of itself"
        path = ""  # where it is now, as it can be gone at the end
        if event in ("os.system", "os.fork", "os.forkpty"):
            pass
        elif isinstance(name, (str, bytes, os.PathLike)):
            name = os.fsdecode(name)
            path = self.place(name, os.fsdecode(at) if isinstance(at, (str, bytes, os.PathLike)) else "", env)
            if os.path.realpath(path) == os.path.realpath(sys.executable):
                name, path = "python", ""
        else:
            name = "a program"
        self.starts[name, path] = {"name": os.path.basename(name) or name, "path": path}

    def place(self, name, at, env):
        """The whole path of a program, or nothing if it isn't found."""
        if os.path.dirname(name):
            path = os.path.abspath(os.path.join(at, name))
            return path if os.path.exists(path) else ""
        try:
            dirs = os.get_exec_path(env)
        except (ValueError, TypeError, AttributeError):
            return ""
        for d in dirs:
            path = os.path.abspath(os.path.join(at, os.fsdecode(d), name))
            if os.path.isfile(path) and os.access(path, os.X_OK):
                return path
        return ""

    def audit(self, event, args):
        if event in ("subprocess.Popen", "os.posix_spawn", "os.exec", "os.spawn", "os.system", "os.fork", "os.forkpty"):
            self.started(event, args)
            return
        if event not in ("open", "os.listdir", "os.scandir") or not args:
            return
        path = args[0]
        if event == "open":
            mode, flags = args[1], args[2]
            if isinstance(mode, str) and "+" not in mode and any(x in mode for x in "wxa") or mode is None and isinstance(flags, int) and flags & 3 == os.O_WRONLY:
                return
        if path is None:
            path = "."
        if isinstance(path, bytes):
            path = os.fsdecode(path)
        if isinstance(path, str) and not path.endswith(".pyc") and self.reader():
            path = os.path.abspath(path)
            if (path + os.sep).startswith(self.top_dir + os.sep) and "\n" not in path:
                self.reads.add("f " + os.path.relpath(path, self.dir).replace(os.sep, "/"))

    def note(self):
        """What was loaded counts with all that is outside of its functions."""
        for m in list(sys.modules.values()):
            f = getattr(m, "__file__", None)
            if isinstance(f, str):
                rel = self.files.get(f) or self.files.get(os.path.realpath(f))
                if rel:
                    self.reads.add("s " + rel)
        if any("multiprocessing.popen_" + x in sys.modules for x in ("spawn_posix", "spawn_win32", "forkserver", "fork")):
            self.starts["a copy of itself", ""] = {"name": "a copy of itself", "path": ""}  # Python says nothing of some of them
        self.write("starts.json", [self.starts[k] for k in sorted(self.starts)])
        self.write("reads.json", sorted(self.reads))

    def end(self):
        was = self.active
        super().end()
        if was and os.getpid() == self.pid:
            self.note()


class Lister(Watched):
    """Loads all tests as the framework finds them, and runs none. What runs meanwhile is what runs without a test."""

    def main(self):
        self.param = self.path = self.want = ""
        self.framework = "pytest" if importlib.util.find_spec("pytest") else "unittest"
        self.tests, self.gaps = [], []
        if self.framework == "unittest" and self.pytest_too:
            self.write("tests.json", {"lacks": f"the tests of this project are for pytest, which {sys.executable} doesn't have"})
            return
        self.setup()
        self.begin()
        try:
            getattr(self, "list_" + self.framework)()
        finally:
            self.end()
        self.write("tests.json", {"tests": self.tests, "gaps": self.gaps})

    def gap(self, what, why):
        """Tests that the index doesn't have, so that nobody says that no test reaches something."""
        if {"what": what, "why": why} not in self.gaps:
            self.gaps.append({"what": what, "why": why})

    def add(self, path, name, line):
        rel = self.files.get(path) or self.files.get(os.path.realpath(path))
        if rel is None:
            self.gap(os.path.relpath(path, self.dir), "it isn't one of the files that codetrace looks at")
        elif not any(t["file"] == rel and t["name"] == name for t in self.tests):  # one for all its parameters
            self.tests.append({"file": rel, "name": name, "line": line})

    def list_unittest(self):
        import unittest

        files = sorted(f for f in self.files if job.TEST.search(os.path.basename(f)) and os.path.basename(f) != "conftest.py")
        tops = [self.top(f) for f in files]
        self.paths(dict.fromkeys(tops))

        def flat(s, f, name):
            for t in s:
                if isinstance(t, unittest.TestSuite):
                    flat(t, f, name)
                elif isinstance(t, unittest.loader._FailedTest):
                    self.gap(self.files[f], "it can't be loaded: " + last(str(getattr(t, "_exception", ""))))
                else:
                    method = getattr(type(t), t._testMethodName, None)
                    code = getattr(method, "__code__", None)
                    self.add(f, t.id().removeprefix(name + ".").replace(".", "::"), code.co_firstlineno if code else 1)

        for f, top in zip(files, tops):
            name = os.path.relpath(f, top)[:-3].replace(os.sep, ".")
            flat(unittest.defaultTestLoader.loadTestsFromName(name), f, name)

    def list_pytest(self):
        self.paths([])
        import pytest

        lister = self

        class Plugin:
            def pytest_collection_finish(self, session):
                for i in session.items:
                    name = i.nodeid.partition("::")[2].partition("[")[0]
                    if not isinstance(i, pytest.Function) or not name:
                        lister.gap(i.nodeid, "it isn't a function, such as a doctest, and only those are run")
                        continue
                    lister.add(str(i.path), name, i.location[1] + 1)

            def pytest_deselected(self, items):
                for i in items:
                    lister.gap(i.nodeid.partition("[")[0], "the options of pytest leave it out")

            def pytest_collectreport(self, report):
                if report.failed:
                    lister.gap(report.nodeid, "it can't be loaded: " + last(report.longreprtext))

        sys.argv[:] = ["pytest"]
        code = pytest.main([*self.options(), "--collect-only", "-q", "--continue-on-collection-errors"], plugins=[Plugin()])
        if code not in (0, 1, 2, 5):
            sys.exit(f"pytest ended with {code!r}")


def main(path, step):
    if step in ("describe", "convert"):
        with open(path, encoding="utf-8") as f:
            j = json.load(f)
        {"describe": describe, "convert": convert}[step](j)
        return
    j = (Lister if step == "list" else Watched)(path)
    os.chdir(j.dir)
    j.watch()
    j.main()
