"""Finds the test, and runs it with unittest or pytest."""
import importlib.machinery
import importlib.util
import json
import os
import re
import sys
import threading
import time

from . import dump

if sys.version_info < (3, 12):
    sys.exit("codetrace needs Python 3.12 or later, this is " + sys.version.split()[0])


class Job:
    def __init__(self, path):
        with open(path, encoding="utf-8") as f:
            self.__dict__.update(json.load(f))
        self.names, self.files = self.files, {os.path.join(self.dir, *rel.split("/")): rel for rel in self.files}
        self.said = {"ran": 0, "failed": False, "names": [], "message": "", "skipped": "", "framework": "", "ended": False}
        self.active = False
        self.skip = None  # for the index: tells of code whose lines don't count
        self.pid = os.getpid()
        if self.home == self.dir:
            self.home = ""

    # ---- recording and counting

    def begin(self):
        self.active = True
        self.tell()
        if self.mode == "record":
            from . import rt

            rt.begin()
        else:
            t = self.counter.localtrace
            files = self.files

            def each(frame, why, arg):
                f = frame.f_code.co_filename
                if f not in files:
                    return None
                if self.skip and self.skip(frame.f_code):
                    return None
                if frame.f_globals.get("__name__") in ("__main__", "<run_path>"):  # started by its path: the other run doesn't record it
                    self.said["main"] = self.said.get("main") or files[f]
                    return None
                return t

            def again(code, offset, exc):
                """Near the limit for recursion Python can't call the tracer, and drops it."""
                if type(exc) is RecursionError and self.active and sys.gettrace() is None:
                    self.said["dropped"] = True
                    sys.settrace(each)

            mon = sys.monitoring
            mon.use_tool_id(4, "codetrace")
            for e in (mon.events.PY_UNWIND, mon.events.EXCEPTION_HANDLED):
                mon.register_callback(4, e, again)
            mon.set_events(4, mon.events.PY_UNWIND | mon.events.EXCEPTION_HANDLED)
            threading.settrace(each)
            sys.settrace(each)

    def end(self):
        if not self.active or os.getpid() != self.pid:  # a copy of this process has its own end
            return
        self.active = False
        if self.mode == "record":
            from . import rt

            rt.finish()
        else:
            sys.monitoring.set_events(4, 0)
            sys.settrace(None)
            threading.settrace(None)
            hits = {}
            for (name, line), n in list(self.counter.counts.items()):
                hits.setdefault(self.files[name], {})[line] = n
            self.write("hits.json", hits)
        self.said["ended"] = True
        self.tell()

    def tell(self):
        """Without ended, the test ended the process itself."""
        hidden = {"message": "", "skipped": "", "names": self.said["names"] and [re.sub(r"( \(|\[).*", "", n, flags=re.S) for n in self.said["names"]]}  # what a test was given can be in its name
        self.write(self.mode + ".said", {**self.said, **hidden} if self.redact else self.said)

    def write(self, name, v):
        p = os.path.join(self.work, name)
        with open(p + ".new", "w", encoding="utf-8") as f:
            json.dump(v, f)
        os.replace(p + ".new", p)  # it is there only when it is whole

    def setup(self):
        from . import rt

        if self.redact:
            dump.hide = re.compile(self.redact)
        if self.mode == "count":
            import asyncio  # both runs load the same
            import concurrent.futures.thread  # noqa: F401
            import trace

            self.counter = trace.Trace(count=1, trace=0)
            return
        rt.ours = self.files
        rt.setup(os.path.join(self.out, "events", f"{time.time_ns()}-{self.pid}.ndjson"), os.path.join(self.work, "program.ndjson"), os.path.join(self.work, "late.ndjson"), self.calls, getattr(self, "objects", 0))
        plain = importlib.machinery.SourceFileLoader.get_code
        files = self.files

        def get_code(loader, name):
            path = loader.get_filename(name)
            real = path if path in files else os.path.realpath(path)
            if real not in files or name == "__main__":
                return plain(loader, name)
            source = importlib.util.decode_source(loader.get_data(path)).encode()
            try:
                return rt.load(source, real, name)
            except SyntaxError:
                return plain(loader, name)  # it says it better

        importlib.machinery.SourceFileLoader.get_code = get_code

    # ---- where the code is

    def paths(self, first):
        """Imports work as with python -m, and with src when the project isn't installed."""
        home, d = self.home, self.dir
        if home:  # the test runs in a copy: what is installed from the repository comes from there, too
            def moved(p):
                return d + p[len(home):] if (p + os.sep).startswith(home + os.sep) and not self.library(p) else p

            sys.path[:] = [moved(p) for p in sys.path]
            for f in sys.meta_path:
                m = sys.modules.get(getattr(f, "__module__", ""))
                for name in ("MAPPING", "known_source_files"):
                    known = getattr(m, name, None) if "editable" in getattr(m, "__name__", "") else None
                    if isinstance(known, dict):
                        known.update({k: moved(v) for k, v in known.items() if isinstance(v, str)})
        for p in (d, *first):
            if p in sys.path:
                sys.path.remove(p)
            sys.path.insert(0, p)
        src = os.path.join(d, "src")
        if os.path.isdir(src) and src not in sys.path:
            sys.path.append(src)

    def library(self, p):
        while len(p) > len(self.home):
            if os.path.exists(os.path.join(p, "pyvenv.cfg")) or os.path.isdir(os.path.join(p, "conda-meta")):
                return True
            p = os.path.dirname(p)
        return False

    def stray(self):
        """A test in a copy must not run the code of the repository."""
        if self.home:
            for m in list(sys.modules.values()):
                f = getattr(m, "__file__", None)
                if isinstance(f, str) and f.startswith(self.home + os.sep) and not self.library(f):
                    sys.exit(f"{f} was imported from the repository, not from the copy with the change. Is it installed in a way that codetrace doesn't know?")

    # ---- the test

    def wanted(self, tests, id):
        """Those that -run names. id gives the module of a test, and its class and method with the parameters.
        After a path the name is the whole one, as in pytest. Only if there is none, or without a path, a part of it is enough."""
        whole, part = [], []
        for t in tests:
            module, name = id(t)
            name, _, param = name.partition("[")
            if self.param and self.param != param:
                continue
            if self.path and f"{name}.".startswith(f"{self.want}."):
                whole.append(t)
            if not self.want or f".{self.want}." in (f".{name}." if self.path else f".{module}.{name}."):
                part.append(t)
        return whole or part

    def candidates(self):
        """Files that can have the test. Others aren't loaded."""
        under = self.under()
        names = [n for n in self.want.split(".") if n]
        files = sorted(f for f in self.files if any(f == u or f.startswith(u + os.sep) for u in under))
        if self.path:
            path = os.path.normpath(self.path)
            exact = [f for f in files if f == os.path.join(self.dir, path)]
            return exact or [f for f in files if f.endswith(os.sep + path)]
        said = re.compile(rf"^\s*(?:async\s+)?(?:def|class)\s+(?:{'|'.join(map(re.escape, names))})\b".encode(), re.M)
        found = []
        for f in files:
            with open(f, "rb") as r:
                n = len(set(re.findall(rb"\w+$", b"\n".join(said.findall(r.read())), re.M)))
            module = f"{self.files[f][:-3].replace('/', '.')}."
            n += sum(f".{x}." in "." + module for x in names)
            if n:
                found.append((n, f))
        best = max((n for n, _ in found), default=0)
        found = [f for n, f in found if n == best]
        return [f for f in found if TEST.search(os.path.basename(f))] or found

    def under(self):
        if not self.pkg:
            return [self.dir]
        for p in (self.pkg, self.pkg.replace(".", "/"), self.pkg.replace(".", "/") + ".py", "src/" + self.pkg.replace(".", "/")):
            p = os.path.normpath(os.path.join(self.dir, p))
            if os.path.exists(p):
                return [p]
        sys.exit(f"-pkg: there is no {self.pkg} in {self.dir}. It takes a directory, a file or a package")

    def main(self):
        want, _, self.param = self.run.partition("[")
        self.path = ""
        if "::" in want:
            self.path, _, want = want.partition("::")
        if want.endswith(".py"):
            self.path, want = want, ""
        self.want = want.replace("::", ".")
        self.framework = "pytest" if importlib.util.find_spec("pytest") else "unittest"
        files = self.candidates()
        lacks = f" The project's tests are for pytest, which {sys.executable} doesn't have." if self.framework == "unittest" and self.pytest_too else ""
        if not files:
            sys.exit(f"no test matches {self.run}. -run takes test_name, TestClass.test_name, module.TestClass or tests/test_file.py::test_name, and -pkg a directory, a file or a package." + lacks)
        self.said["framework"] = self.framework
        self.setup()
        try:
            getattr(self, self.framework)(files)
        finally:
            self.end()
        self.stray()
        if not self.said["ran"]:
            sys.exit(f"no test matches {self.run}" + (": it was skipped, " + self.said["skipped"] if self.said["skipped"] else ".") + lacks)

    def top(self, f):
        d = os.path.dirname(f)
        while os.path.exists(os.path.join(d, "__init__.py")) and d != self.dir:
            d = os.path.dirname(d)
        return d

    def unittest(self, files):
        import unittest

        tops = [self.top(f) for f in files]
        self.paths(dict.fromkeys(tops))
        sys.argv[:] = ["python -m unittest"]
        found = []

        def flat(s):
            for t in s:
                if isinstance(t, unittest.TestSuite):
                    flat(t)
                elif isinstance(t, unittest.loader._FailedTest):
                    self.failed(t)
                else:
                    found.append(t)

        for f, top in zip(files, tops):
            name = os.path.relpath(f, top)[:-3].replace(os.sep, ".")
            had = len(found)
            flat(unittest.defaultTestLoader.loadTestsFromName(name))
            found[had:] = [(t, (name, t.id().removeprefix(name + "."))) for t in found[had:]]
        found = [t for t, _ in self.wanted(found, lambda x: x[1])]
        if not found:
            return
        job = self

        class Result(unittest.TextTestResult):
            def startTest(self, test):
                super().startTest(test)
                job.said["ran"] += 1

            def addSkip(self, test, reason):
                super().addSkip(test, reason)
                job.said["ran"] -= 1
                job.said["skipped"] = reason

        runner = unittest.TextTestRunner(resultclass=Result)
        self.begin()
        try:
            r = runner.run(unittest.TestSuite(found))
        except KeyboardInterrupt as e:
            self.stopped(e)
            return
        if not r.wasSuccessful():
            self.said["failed"], self.said["ran"] = True, max(self.said["ran"], 1)
            self.said["names"] = list(dict.fromkeys(t.id() for t in [*(t for t, _ in r.errors + r.failures), *r.unexpectedSuccesses]))
            bad = [t for _, t in r.errors + r.failures] + ["it was expected to fail, and passed"] * len(r.unexpectedSuccesses)
            self.said["message"] = bad[0].rpartition("\n  File ")[2].partition("\n")[2] or bad[0]  # the last place, and what was wrong there

    def stopped(self, e):
        """The test ended all of the run, not only itself."""
        self.said["failed"], self.said["ran"], self.said["message"], self.said["names"] = True, max(self.said["ran"], 1), dump.error(e), None

    def failed(self, t):
        try:
            getattr(t, t._testMethodName)()
        except BaseException as e:
            sys.exit(str(e))

    def pytest(self, files):
        self.paths([])
        import pytest

        if self.mode == "record":
            self.rewrites()
        job = self

        class Plugin:
            @pytest.hookimpl(trylast=True)
            def pytest_collection_modifyitems(self, config, items):
                def id(i):
                    file, _, rest = i.nodeid.partition("::")
                    name, br, param = rest.partition("[")
                    return file.removesuffix(".py").replace("/", "."), name.replace("::", ".") + br + param

                items[:] = job.wanted(items, id)

            @pytest.hookimpl(wrapper=True, tryfirst=True)
            def pytest_runtestloop(self, session):
                if session.testsfailed:
                    return (yield)
                job.begin()
                try:
                    return (yield)
                except (KeyboardInterrupt, pytest.exit.Exception) as e:
                    job.stopped(e)
                    raise
                finally:
                    job.end()

            def pytest_runtest_logreport(self, report):
                skipped = report.skipped and not hasattr(report, "wasxfail")  # one that is expected to fail ran
                if report.when == "call" and not skipped:
                    job.said["ran"] += 1
                if skipped:
                    job.said["skipped"] = str(report.longrepr[-1] if isinstance(report.longrepr, tuple) else report.longrepr)
                if report.failed:
                    job.said["ran"] = max(job.said["ran"], 1)
                    job.said["failed"] = True
                    if report.nodeid not in job.said["names"]:
                        job.said["names"].append(report.nodeid)
                    job.said["message"] = job.said["message"] or getattr(getattr(report.longrepr, "reprcrash", None), "message", "") or report.longreprtext[-1000:]

        sys.argv[:] = ["pytest"]
        code = pytest.main([*self.options(), *files], plugins=[Plugin()])
        if code not in (0, 1, 5) and not self.said["failed"]:
            sys.exit(f"pytest ended with {code!r}")

    def options(self):
        # Each run has a cache of its own: the project's stays as it is, and the second run finds nothing of the first.
        args = ["-o", "cache_dir=" + os.path.join(self.work, self.mode + "-cache")]
        if importlib.util.find_spec("xdist"):
            args += ["-n", "0"]
        if importlib.util.find_spec("pytest_cov"):
            args += ["--no-cov"]
        return args

    def rewrites(self):
        """pytest compiles tests itself, to explain an assert. The marks go in before."""
        from _pytest.assertion import rewrite

        from . import rt

        woven = {}
        asserts, whole = rewrite.rewrite_asserts, rewrite._rewrite_test
        files = self.files

        def rewrite_asserts(mod, source, module_path=None, config=None):
            path = os.path.realpath(module_path) if module_path else ""
            if path in files:
                x = woven[path] = rt.weave_file(source, path, os.path.relpath(path, self.top(path))[:-3].replace(os.sep, "."), True)
                mod.body[:] = x.tree.body
            return asserts(mod, source, module_path, config)

        def _rewrite_test(fn, config):
            stat, code = whole(fn, config)
            x = woven.pop(os.path.realpath(fn), None)
            return stat, rt.bind(code, x) if x else code

        rewrite.rewrite_asserts, rewrite._rewrite_test = rewrite_asserts, _rewrite_test
        rewrite._read_pyc = lambda *a, **k: None  # it has no marks


TEST = re.compile(r"^test.*\.py$|_tests?\.py$|^conftest\.py$")


def main(path):
    with open(path, encoding="utf-8") as f:
        index = json.load(f).get("index")
    if index:  # one of the steps for codetrace index
        from . import index as steps

        steps.main(path, index)
        return
    job = Job(path)
    os.chdir(job.dir)
    if job.mode == "finish":
        from . import program

        program.write(job)
    else:
        job.main()
