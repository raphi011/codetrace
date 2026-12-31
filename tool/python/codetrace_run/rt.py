"""Logs what the project's functions do, from sys.monitoring and the marks that weave.py adds."""
import builtins
import dis
import os
import sys
import threading
import weakref
from itertools import islice

from . import dump, weave

# Tests patch builtins. This module keeps the real ones.
globals().update({k: v for k, v in vars(builtins).items() if k[0] != "_"})
mon = sys.monitoring
E = mon.events
TOOL = 4
SHORT, FULL = 100 << 20, 500 << 20  # bytes of the log: values get short, and it stops
OWN = os.path.dirname(os.path.abspath(__file__))
RUN = os.path.join(os.path.dirname(OWN), "run.py")
getframe = sys._getframe
ident = threading.get_ident
write, open_, getpid = os.write, os.open, os.getpid  # tests patch them
enc = dump.json.encoder.encode_basestring_ascii

on = False
lock = threading.RLock()
q = g = toks = 0
fns = []  # what weave found, by id
seg_fn = []  # the function of each segment
calls = 1000  # of a function that are recorded, later ones are counted
entry = []  # the first segment of each function
codes = {}  # id of a code object: the function
kept = []  # the code objects, so that no id is used again
loaded = {}  # by path: the source, the name and the first ids
woven = {}  # by path: what weave found
bodies = set()  # ids of the code of classes in functions, which runs as part of the function
comps = {}  # ids of the code of comprehensions that has frames of its own, with where their parts start and end
froms = {}  # by code and instruction of a yield: the segment that starts with each value, if it is a yield from
ours = {}  # paths of the project's files, with their name in it
count = []  # calls by function
rest = {}  # calls that are only counted, by who made them: how many, and where the log has that number
silent = set()  # segments that ran in calls that aren't recorded
parked = {}  # suspended calls by the id of their frame
tasks, alive = {}, {}  # tok by the id of an asyncio task, and what tells when it is gone
starting, work = {}, {}  # tok by the id of a thread or of what a pool runs, with a weak reference to it
spans = {}  # by code and place in it: where its expression starts and ends
made, lazy = {}, {}  # who made a generator expression, by the id of its frame, and what tells when it is gone
library = {}  # by the id of a library function's code: what tells that it starts and returns
texts = {}
out = None  # the log
program = None
late = None  # the log of marks for calls that others were called from since
size, behind, lates = 0, 0, 0  # bytes in both logs, and the marks in the late one
short = False
noted = False  # the log has that objects have no number any more


class Call:
    """root is the q of the recorded call that it is counted in, if it isn't recorded itself. began are the segments that started, and last is where the last one did.
    line is where it was called, and threw what left a call that this one made without a library in between, and that line, until something tells what became of it.
    shut is where a generator was closed that has something to do then, until it does. ending is whether it is in a __del__, loop whether an event loop runs on its thread."""
    __slots__ = ("fn", "fid", "q", "quiet", "pending", "closing", "tok", "root", "task", "caught", "before", "test", "began", "last", "line", "threw", "shut", "ending", "loop")


class Test:
    """The test of a loop that sets variables, while it runs: where in the log it began, its segments from the first to the loop's, its lines, and its variables in the log."""
    __slots__ = ("at", "first", "loop", "line", "end", "vals")


class Made:
    """Of a generator expression: the call that made it, where in the log, and whether that was in a loop."""
    __slots__ = ("call", "at", "looped")


class Thread(threading.local):
    def __init__(self):
        global g
        self.busy = False
        self.was, self.tasks = 0, {}
        self.stack = []
        self.ending = False  # what starts now is in a __del__
        self.let = self.hop = None  # the current greenlet, and the tok for what it calls first
        self.others = weakref.WeakKeyDictionary()  # what is suspended in others: stack, g and hop
        with lock:
            g += 1
            self.g = g
            t = threading._active.get(ident())
            self.tok = tok_of(starting, t) if t is not None else 0


here = None


def tok_of(of, x):
    """What was kept for x. The id of something that is gone can be another's now."""
    tok, ref = of.pop(id(x), (0, None))
    return tok if ref is not None and ref() is x else 0


# ---- the log

def word(s):
    """A text, or the number of an earlier one."""
    global q
    if len(s) < 40:
        return enc(s)
    with lock:
        n = texts.get(s)
        if n is None:
            if len(texts) < 200000:
                texts[s] = 0
            return enc(s)
        if n == 0:
            q += 1  # which is a number that no other text has
            n = texts[s] = q
            put(f'{{"q":{q},"k":"t","id":{n},"in":[{enc(s)}]}}\n')
        return str(n)


def put(s):
    """Each line is written at once: the process can end at any time. Returns where it starts."""
    global size, short
    s = s.encode()
    at = size
    write(out, s)
    size += len(s)
    if size + behind > SHORT:
        short = True
        if size + behind > FULL:
            stop()
    return at


def again(k):
    """Counts a call that isn't recorded. The number in the log is changed in place."""
    global q
    with lock:
        x = rest.get(k)
        if x is None:
            of, fn, by, line = k
            more = words("cs", [line]) if line else ""
            q += 1
            s = f'{{"q":{q},"g":0,"k":"o","id":{fn}' + (f',"of":{of}' if of else "") + (f',"by":{by}' if by >= 0 else more) + ',"count":'
            rest[k] = [1, put(f"{s}{1:<12}}}\n") + len(s.encode())]
        else:
            x[0] += 1
            pwrite(out, b"%d" % x[0], x[1])


def pwrite_(fd, b, at):
    """What Windows doesn't have."""
    was = os.lseek(fd, 0, 1)
    os.lseek(fd, at, 0)
    write(fd, b)
    os.lseek(fd, was, 0)


pwrite = getattr(os, "pwrite", pwrite_)


def unknown(segs):
    """Segments that ran in calls that aren't recorded, who knows how often."""
    global q
    for s in segs:
        for s in (entry[seg_fn[s]], s):
            if s not in silent:
                with lock:
                    silent.add(s)
                    q += 1
                    put(f'{{"q":{q},"g":0,"k":"h","id":{s}}}\n')


def note_full():
    """Says once that objects have no number any more, before the first value that lacks one."""
    global q, noted
    if dump.full and not noted:
        noted = True
        q += 1
        put(f'{{"q":{q},"g":0,"k":"u","id":{dump.full}}}\n')


def emit(t, k, id, more="", read=None):
    """Writes an event of the call at the top of a thread. read is what the log had when its values were read: what came since may have changed them."""
    global q
    with lock:
        note_full()
        if read is not None and q > read:
            more += f',"lag":{q - read}'
        q += 1
        put(f'{{"q":{q},"g":{t.g},"k":"{k}","id":{id}{more}}}\n')
        return q


def words(key, values, word=word):
    return f',"{key}":[{",".join([word(v) for v in values])}]' if values else ""


def put_late(s):
    global behind
    s = (s + "\n").encode()
    with lock:
        write(late, s)
        behind += len(s)


def place_of():
    """A place in the log that nothing else has."""
    global q
    with lock:
        q += 1
        return q


def at_once(t, c, gen):
    """Whether a mark of a call stands where the log is now."""
    return not (gen is not None and gen.looped and c.last > gen.at[0]) and bool(t.stack) and t.stack[-1] is c


def note(t, c, k, id, more=None, gen=None, read=None):
    """Writes a mark of a call, and returns what names it. more makes the rest of it. When others were called since, it belongs before
    them, and that of a generator expression into the round that made it: the log is put in order at the end."""
    at = c.before if gen is None else max(c.before, gen.at)  # the call may have gone on without a word since the first
    if gen is not None and gen.looped and c.last > gen.at[0]:
        at = gen.at
    elif t.stack and t.stack[-1] is c:
        return emit(t, k, id, more(word) if more else "", read)
    return late_mark(at, k, id, more(enc) if more else "")


def late_mark(at, k, id, more=""):
    global lates
    with lock:
        note_full()
        put_late(f'{at[0]} "g":{at[1]},"k":"{k}","id":{id}{more}}}')
        lates += 1
        return f"L{lates}"


def item(k, v):
    write(program, (dump.json.dumps({k: v}) + "\n").encode())


# ---- values

def shown(v, receiver=False, tell=True):
    return dump.show(v, 60 if short else dump.LENGTH, receiver, tell)


def given(e, t):
    """What an exception says, as a value. What leaves a function that is to be redacted, or one that such a function calls, hides it."""
    hush = dump.hide is not None and any(dump.secret(fns[c.fn]["name"]) for c in t.stack)
    return "error(" + dump.quote(dump.error(e, hush)[:1000]) + ")"


if sys.version_info >= (3, 13):
    def local(frame, name):
        return frame.f_locals.get(name, dump.MISSING)
else:
    # f_locals would keep all that is in it alive, and is what locals() gives to the program.
    import ctypes

    var = ctypes.PyDLL(None).PyFrame_GetVar
    var.restype, var.argtypes = ctypes.py_object, (ctypes.py_object, ctypes.py_object)

    def local(frame, name):
        try:
            return var(frame, name)
        except NameError:
            return dump.MISSING


def ending():
    return here.ending or bool(here.stack) and here.stack[-1].ending


def params(fn, frame, starts=False):
    f = fns[fn]
    if not f["params"]:
        return ""
    has = []
    for i, n in enumerate(f["params"]):
        x = local(frame, f["slots"][i])
        has.append("…" if x is dump.MISSING else dump.REDACTED if dump.secret(n) else shown(x, i == 0 and f.get("recv"), not (starts and i == 0 and f["name"].rpartition(".")[2] == "__init__")))  # it has nothing yet, and gets it there
    with lock:
        return words("in", has)


def place(f):
    """file:line of a frame."""
    return f"{ours[f.f_code.co_filename]}:{f.f_lineno}"


def walk(f, top):
    """The places from here to the caller, and the library function that it called."""
    cs, via, n = [], "", 0
    while f is not None and n < 1000:
        if top is not None and id(f) == top.fid:
            cs.append(place(f))
            return cs, via, f.f_lineno
        c = f.f_code
        if c.co_filename in ours:
            if len(cs) < 5:
                cs.append(place(f))
            if id(c) in codes:
                via = ""
        elif not c.co_filename.startswith(OWN) and c.co_filename != RUN:
            m = f.f_globals.get("__name__")
            via = (m.rpartition(".")[2] + "." if type(m) is str else "") + c.co_qualname.replace("<locals>.", "")
        f = f.f_back
        n += 1
    return cs, via, 0


# ---- calls

def enter(t):
    """Makes this event the thread's only one. Each greenlet has a stack of its own."""
    t.busy = True
    m = sys.modules.get("greenlet")
    if m is not None and hasattr(m, "getcurrent"):
        now = m.getcurrent()
        was = t.let and t.let()
        if now is not was:
            switch(t, was, now)


def switch(t, was, now):
    global g, toks
    t.let = weakref.ref(now)
    if was is None:  # the first one, or one that is gone with all its calls
        if now not in t.others:
            return
    else:
        t.others[was] = t.stack, t.g, t.hop
    old = t.others.pop(now, None)
    if old is None:
        c = wake(t)
        tok = line = 0
        if c is not None:
            line = walk(was.gr_frame, c)[2]
            tok = -1 if c.quiet else 0
        with lock:
            g += 1
            if line and not tok:
                toks += 1
                tok = toks
                emit(t, "g", line, f',"tok":{tok}')
            old = [], g, tok
    t.stack, t.g, t.hop = old


def wake(t):
    """Says that the call at the top goes on. A chain of awaiting calls wakes up from the inside."""
    c = t.stack[-1] if t.stack else None
    if c is not None and c.pending:
        c.pending = False
        if not c.quiet:
            emit(t, "r", c.fn, f',"tok":{c.tok}')
            if c.shut:
                line, col = c.shut
                emit(t, "j", line, f',"col":{col}' if col else "")
        c.shut = None
    if c is not None and c.threw:  # C code took it, such as hasattr: the statement goes on
        line, c.threw = c.threw[1], None
        emit(t, "j", line, f',"to":{line}')
    return c


def pop(t):
    c = t.stack.pop()
    wake(t)
    return c


def looping():
    a = sys.modules.get("asyncio.events")
    try:
        return a is not None and a._get_running_loop() is not None
    except AttributeError:  # another thread is importing it
        return False


FRAMEWORKS = {("_pytest.python", "pytest_pyfunc_call"), ("_pytest.fixtures", "call_fixture_func"), ("unittest.case", "_callTestMethod"), ("unittest.case", "_callSetUp"), ("unittest.case", "_callTearDown")}


def of_test(f):
    """Whether what runs the tests called this one, and not something that it was given."""
    while f is not None and f.f_code.co_filename.startswith(OWN):
        f = f.f_back
    return f is not None and (f.f_globals.get("__name__"), f.f_code.co_name) in FRAMEWORKS


def task_of():
    a = sys.modules.get("asyncio.events")
    if a is None:
        return 0
    try:
        if a._get_running_loop() is None:
            return 0
        x = sys.modules["asyncio.tasks"].current_task()
    except (AttributeError, KeyError, RuntimeError):
        return 0
    return id(x) if x is not None else 0


def guarded(f, at=None, inner=None):
    """An event may come while another one of the same thread is worked on, such as from a finalizer.
    A library's function that starts others has what to do for this event at a place of its own.
    inner are codes that are part of a function's, and what to do for these."""
    def run(code, *a):
        fn = codes.get(id(code))
        g = f
        if fn is None and inner and id(code) in inner[0]:
            if not on:
                return
            g = inner[1]
        elif fn is None:
            if at is None or id(code) not in library:
                return
            g = library[id(code)][at]
            if g is None:
                return
        elif not on:
            return
        t = here
        if t.busy:
            return
        try:
            enter(t)
            g(t, fn, getframe(1), *a)
        except Exception as e:  # such as near the limit for recursion
            lost(e)
        finally:
            t.busy = False
    return run


missed = 0
broke = ""


def lost(e):
    """An event that can't be recorded. The test must not notice."""
    global missed, broke
    if not issubclass(type(e), RecursionError):
        broke = broke or f"{type(e).__name__} at {own_place(e)}"
    missed += 1


def own_place(e):
    b = e.__traceback__
    while b.tb_next is not None:
        b = b.tb_next
    return f"{os.path.basename(b.tb_frame.f_code.co_filename)}:{b.tb_lineno}"


def top(t, frame, exc=None):
    """The call of this frame, if it is the one at the top. What an event was missing for goes: exc went through it, or it returned."""
    i = id(frame)
    s = t.stack
    if s and s[-1].fid == i:
        return s[-1]
    if any(c.fid == i for c in s):
        while s[-1].fid != i:
            c = s[-1]
            if not c.quiet and not c.pending:
                b = exc and dump.trace_of(exc)
                while b and id(b.tb_frame) != c.fid:
                    b = b.tb_next
                if b:
                    emit(t, "p", c.fn, left_in(b.tb_frame, exc) + words("out", [given(exc, t)]))
                else:
                    emit(t, "x", c.fn)
            s.pop()
        return s[-1]
    return None


def start(t, fn, frame, off):
    up = wake(t)
    c = Call()
    c.fn, c.fid, c.pending, c.closing, c.tok, c.root, c.caught, c.task = fn, id(frame), False, False, 0, 0, False, task_of()
    c.before, c.test, c.began, c.last, c.line, c.threw, c.shut = (q + 1, t.g), None, set(), 0, 0, None, None
    c.loop = bool(c.task) or looping()
    back = c.loop and not c.task and (up is None or not up.loop)  # the event loop called it, and nothing tells who gave it that
    c.ending = up is not None and up.ending or frame.f_code.co_name == "__del__"
    old = parked.pop(c.fid, None)
    if old is not None:  # a generator that was thrown away
        gone(t, old)
    tok = 0
    if c.task and (up is None or up.task != c.task):
        tok = tasks.get(c.task, 0)
    elif up is None:
        tok = t.tok
    if up is None and t.hop:
        tok = t.hop
    with lock:
        n = count[fn] = count[fn] + 1
    c.quiet = n > calls or up is not None and up.quiet or tok < 0
    cs, via, line = walk(frame.f_back, up)
    c.line = 0 if via else line
    if up is not None:
        up.before = q + 1, t.g
    if up is None:  # what runs the tests isn't told
        via = ""
    if c.quiet:
        unknown([entry[fn]])
        if up is None:
            again((0, fn, -1, ""))
        elif up.quiet:
            c.root = up.root
            again((c.root, fn, up.fn, ""))
        else:
            c.root = up.q
            again((c.root, fn, -1, cs[-1] if cs else ""))
    else:
        read = q
        t.ending = c.ending
        try:
            has = params(fn, frame, True)
        finally:
            t.ending = False
        with lock:
            more = has + (f',"tok":{tok}' if tok else "") + words("cs", cs) + (f',"via":{enc(via)}' if via else "") + (',"back":true' if back and not tok or tok in doubtful else ',"own":true' if up is None and not tok and of_test(frame.f_back) else "")
            c.q = emit(t, "e", fn, more, read)
            c.before = c.q + 1, t.g
            if up is not None:
                up.before = c.q, t.g
    t.stack.append(c)


def ret(t, fn, frame, off, value):
    c = top(t, frame)
    if c is None:
        return
    wake(t)
    if not c.quiet:
        settle(c)
        f, read = fns[fn], q
        res = [dump.REDACTED if dump.secret(f["name"]) else shown(value)] if f["results"] or value is not None else []
        now = params(fn, frame)
        with lock:
            c.before = emit(t, "x", fn, now + words("out", res), read), t.g
    pop(t)


def suspend(t, fn, frame, off, value):
    global toks
    c = top(t, frame)
    if c is None:
        return
    gives = not async_(c) or dump.NAME(type(value)) == "async_generator_wrapped_value"
    if gives:  # it went on to here, also when nothing else told
        wake(t)
    t.stack.pop()
    parked[c.fid] = c
    if not c.pending:
        if not c.quiet:
            line = frame.f_lineno
            if fns[fn].get("gen"):
                s = froms.get((id(frame.f_code), frame.f_lasti))
                if s is not None:
                    emit(t, "b", s)
                with lock:
                    read = q
                    emit(t, "v", line, ',"n":["yield"]' + words("in", [dump.REDACTED if dump.secret(fns[fn]["name"]) else shown(value)]), read)
            with lock:
                toks += 1
                c.tok = toks
                last = span(frame.f_code, frame.f_lasti)[1] or line
                c.before = emit(t, "s", fn, f',"tok":{c.tok}' + words("cs", [place(frame)]) + (f',"last":{last}' if last > line else "")), t.g
    c.pending = True
    if gives:
        wake(t)  # else those that wait for it leave the thread as well


def resume(t, fn, frame, off, thrown=None):
    c = parked.get(id(frame))
    if c is None or c.fn != fn:
        return
    del parked[c.fid]
    up = t.stack[-1] if t.stack else None
    if up is not None and up.pending and not (async_(up) and fns[fn].get("async")):
        wake(t)
    c.closing = issubclass(type(thrown), GeneratorExit)
    t.stack.append(c)


def async_(c):
    return fns[c.fn].get("async")


def throw(t, fn, frame, off, exc):
    resume(t, fn, frame, off, exc)


def gone(t, c):
    """A suspended call that never goes on."""
    if not c.quiet and c.tok:
        emit(t, "d", c.fn, f',"tok":{c.tok}')


def unwind(t, fn, frame, off, exc):
    c = top(t, frame, exc)
    if c is None:
        return
    if c.threw and c.threw[0] == id(exc):
        c.threw = None
    if c.pending and c.closing:
        t.stack.pop()
        gone(t, c)
        wake(t)
        return
    wake(t)
    if not c.quiet:
        settle(c)
        at = left_in(frame, exc)
        read = q
        now = params(fn, frame)
        with lock:
            if c.closing and type(exc) is GeneratorExit:
                c.before = emit(t, "x", fn, now + at, read), t.g
            else:
                c.before = emit(t, "p", fn, now + at + words("out", [given(exc, t)]), read), t.g
    pop(t)
    up = t.stack[-1] if t.stack else None
    if up is not None and c.line and not c.tok and not c.quiet and not up.quiet:  # one that was suspended may have gone on for another
        up.threw = id(exc), c.line


RAISE = dis.opmap["RAISE_VARARGS"]


def span(code, off):
    """The place of the expression that an instruction is of: its lines and columns."""
    at = id(code), off
    if at not in spans:
        spans[at] = next(islice(code.co_positions(), off // 2, None), (None,) * 4)
    return spans[at]


def left_at(frame, exc):
    """Where in this frame it was thrown: the line, and the last line and column of the expression, since what is before that ran. The column is 0 if that is all of the line."""
    b = dump.trace_of(exc)
    while b is not None:
        if b.tb_frame is frame and b.tb_lineno:
            while (n := b.tb_next) is not None and id(n.tb_frame.f_code) in bodies and n.tb_frame.f_back is b.tb_frame:  # else it is left from an earlier throw
                b = n
            code, line = b.tb_frame.f_code, b.tb_lineno
            x = woven[code.co_filename]
            _, last, col, end = span(code, b.tb_lasti)
            body = x.withs.get((line, col))
            if body and any(l == body[0] for l, *_ in islice(code.co_positions(), b.tb_lasti // 2)):
                return line, body[1], 0  # leaving a with, after its body
            if line in x.asserts and code.co_code[b.tb_lasti] == RAISE:
                return line, x.asserts[line], 0
            for a, z, (to, stop) in x.unpacks:
                if col is not None and to > line and a <= [line, col + 1] and [last, end + 1] <= z:
                    return line, to, stop - 1
            return (line, last, end or 0) if last and last >= line else (line, line, 0)
        b = b.tb_next
    line = frame.f_lineno or frame.f_code.co_firstlineno
    return line, line, 0


def left_in(frame, exc):
    """That for the log."""
    line, last, col = left_at(frame, exc)
    return words("cs", [f"{ours[frame.f_code.co_filename]}:{line}"]) + (f',"last":{last}' if last != line else "") + (f',"col":{col}' if col else "")


def owner(f):
    """The frame of the function that runs the body of a class."""
    while id(f.f_code) in bodies:
        f = f.f_back
    return f


def raised(t, fn, frame, off, exc):
    """Something new was thrown here. What a finally or an except passes on isn't new, and tells nothing about the line."""
    c = top(t, owner(frame), exc)
    if c is not None:
        c.caught = False


def through(t, fn, frame, off, exc):
    """It left a comprehension with a frame of its own. What is after it in that part didn't run, whoever caught it."""
    if type(exc) is GeneratorExit:
        return
    c, gen = call_of(t, frame)
    if c is None or c.quiet:
        return
    _, line, col = left_at(frame, exc)
    end = max(((a, z[0]) for a, z in comps[id(frame.f_code)] if a <= [line, col] and line <= z[0]), default=(None, 0))[1]
    if end > line:
        note(t, c, "j", line, lambda _: (f',"to":{end + 1}' if end < len(woven[frame.f_code.co_filename].lines) else "") + f',"col":{col}', gen)


# What Python catches itself: the end of an async for, and of a generator that something was thrown into.
ENDS = [(StopAsyncIteration, dis.opmap.get("END_ASYNC_FOR")), (StopIteration, dis.opmap.get("CLEANUP_THROW"))]


def handled(t, fn, frame, off, exc):
    c = top(t, owner(frame), exc)
    if c is None:
        return
    if c.pending and c.closing:
        if not c.quiet and not c.shut:
            c.shut = left_at(frame, exc)[1:]
        return
    while frame.f_code.co_code[off] == dis.EXTENDED_ARG:
        off += 2
    if any(type(exc) is x and frame.f_code.co_code[off] == op for x, op in ENDS):
        return
    if c.threw and c.threw[0] == id(exc):
        c.threw = None
    wake(t)
    if not c.quiet and not c.caught:
        settle(c)
        _, line, col = left_at(frame, exc)
        emit(t, "j", line, f',"col":{col}' if col else "")  # each handler starts a segment, and so does what is after a with
    c.caught = True


# ---- marks

def call_of(t, f):
    """The call that a mark in this frame is about, and the generator expression that it is in. That one's call made it, whoever runs it."""
    while id(f.f_code) not in codes:
        if f.f_code.co_name == "<genexpr>":
            m = made.get(id(f))
            return (m.call, m) if m else (None, None)
        f = f.f_back  # a comprehension that Python didn't put into the function, or the body of a class
    return top(t, f), None


def x(gen, looped):
    """A generator expression was made."""
    if on and not here.busy:
        t = here
        try:
            enter(t)
            c = wake(t)
            c = call_of(t, getframe(1))[0] if c is not None else None
            if c is not None:
                i = id(gen.gi_frame if type(gen) is Generator else gen.ag_frame)
                m = Made()
                m.call, m.at, m.looped = c, (place_of(), t.g), looped
                made[i], lazy[i] = m, weakref.ref(gen, lambda r: lazy.get(i) is r and (lazy.pop(i), made.pop(i)))
        except Exception as e:
            lost(e)
        finally:
            t.busy = False
    return gen


Generator = type(i for i in ())


def b(*segs):
    if not on:
        return
    t = here
    if t.busy:
        return
    try:
        enter(t)
        wake(t)
        c, gen = call_of(t, getframe(1))
        if c is None or c.quiet:
            unknown(segs)
            return
        x = c.test
        if x and gen is None and x.loop not in segs and not x.first <= segs[0] < x.loop:
            settle(c)
        for s in segs:
            if x and s == x.loop:  # the round starts with its test
                late_mark(x.at, "b", s)
                c.test = None
            else:
                note(t, c, "b", s, None, gen)
            c.began.add(s)
        if gen is None:
            c.last = q
    except Exception as e:
        lost(e)
    finally:
        t.busy = False


def u(first, loop, line, end):
    """The test of a loop begins, which has these segments and lines."""
    if on and not here.busy:
        t = here
        try:
            enter(t)
            wake(t)
            c = call_of(t, getframe(1))[0]
            if c is not None and not c.quiet:
                settle(c)
                x = c.test = Test()
                x.at, x.first, x.loop, x.line, x.end, x.vals = (place_of(), t.g), first, loop, line, end, []
        except Exception as e:
            lost(e)
        finally:
            t.busy = False


def settle(c):
    """The test of a loop set variables, and no round followed. They must not look like those of the last round: they get other names."""
    x, c.test = c.test, None
    if x and x.loop in c.began:
        for at in x.vals:
            put_late(f"~ {at}")


def v(fn, line, names, *values):
    if not on:
        return
    t = here
    if t.busy:
        return
    try:
        enter(t)
        wake(t)
        f = getframe(1)
        c, gen = call_of(t, f if f.f_code is not w.__code__ else f.f_back)
        if c is None or c.quiet:
            return
        n, has, read, tell = [], [], q, at_once(t, c, gen)
        for (name, path), x in zip(names, values):
            if path:
                x = dump.follow(x, path)
            if x is not dump.MISSING:
                n.append(name)
                has.append(dump.REDACTED if dump.secret(name) or name == "yield" and dump.secret(fns[fn]["name"]) else shown(x, tell=tell))
        if n:
            at = note(t, c, "v", line, lambda word: words("n", n, enc) + words("in", has, word), gen, read)
            if c.test and c.test.line <= line <= c.test.end:
                c.test.vals.append(at)
    except Exception as e:
        lost(e)
    finally:
        t.busy = False


def w(fn, line, name, value):
    """An assignment in an expression."""
    v(fn, line, ((name, ()),), value)
    return value


# ---- what starts others

def spawn(t, frame):
    """The tok for something that the current call starts, or 0. The frame is the library's."""
    global toks
    if not on or not t.stack:
        return 0
    c = wake(t)
    if c.quiet:
        return -1
    line = walk(frame, c)[2]
    if not line:
        return 0
    with lock:
        toks += 1
        emit(t, "g", line, f',"tok":{toks}')
        return toks


def starts(of):
    """The self of a method stands for what runs later."""
    def run(t, fn, frame, off):
        tok = spawn(t, frame)
        if tok:
            x = local(frame, "self")
            of[id(x)] = tok, weakref.ref(x)
    return run


def single(t):
    """Whether a thread only runs what it was started for. One of a library goes on to what others give it."""
    f = getattr(t, "function", None) if type(t) is threading.Timer else getattr(t, "_target", None) if type(t).run is threading.Thread.run else type(t).run
    while hasattr(f, "func"):  # a partial
        f = f.func
    c = getattr(getattr(f, "__func__", f), "__code__", None)
    return c is not None and c.co_filename in ours


doubtful = set()  # the toks of threads that can go on to something else


def begins(t, fn, frame, off):
    starts(starting)(t, fn, frame, off)
    x = local(frame, "self")
    if not single(x) and (tok := starting.get(id(x), (0,))[0]):
        doubtful.add(tok)


def runs(t, fn, frame, off):
    t.was, t.tok = t.tok, tok_of(work, local(frame, "self")) or t.tok


def ran(t, fn, frame, off, value):
    t.tok = t.was


def makes(t, fn, frame, off):
    tok = spawn(t, frame) if sys.modules["asyncio.events"]._get_running_loop() is not None else 0
    if tok:
        t.tasks[id(frame)] = tok


def has_made(t, fn, frame, off, task):
    tok = t.tasks.pop(id(frame), 0)
    if tok and task is not None:
        i = id(task)
        tasks[i], alive[i] = tok, weakref.ref(task, lambda _: (tasks.pop(i, None), alive.pop(i, None)))


def recoded(t, fn, frame, off, value):
    """types.coroutine gives a function other code."""
    old = local(frame, "co")
    if old is not dump.MISSING and id(old) in codes:
        new = local(frame, "func").__code__
        if id(new) not in codes:
            know(new, codes[id(old)])


def watch():
    """Python tells when these run, so none of them is replaced."""
    import asyncio.base_events
    import types
    from concurrent.futures import thread

    for f, *does in (
        (threading.Thread.start, begins, None),
        (thread._WorkItem.__init__, starts(work), None),
        (thread._WorkItem.run, runs, ran),
        (asyncio.base_events.BaseEventLoop.create_task, makes, has_made),
        (types.coroutine, None, recoded),
    ):
        library[id(f.__code__)] = does
        kept.append(f.__code__)
        mon.set_local_events(TOOL, f.__code__, E.PY_START | E.PY_RETURN)


# ---- code

def load(source, path, name, tree=None):
    """Compiles a file of the project with marks."""
    x = weave_file(source, path, name)
    return bind(compile(x.tree, path, "exec", dont_inherit=True), x)


def weave_file(source, path, name, explained=False):
    with lock:
        old = loaded.get(path)
        if old and old[0] != source:
            raise SyntaxError("it changed while the test ran")
        if old:  # loaded again, or under another name
            item("again", ours[path])
            return weave.Weaver(source, ours[path], *old[1:])
        x = weave.Weaver(source, ours[path], name, len(fns), len(seg_fn), explained)
        loaded[path] = source, name, len(fns), len(seg_fn), explained
        for f in x.fns:
            f["slots"] = f["params"]
            fns.append(f)
            count.append(0)
            entry.append(f["seg"])
        seg_fn.extend(s["fn"] for s in x.segs)
        item("file", {"file": ours[path], "late": on, "pkg": name, "explained": explained, "fn": x.first, "seg": x.segs[0]["id"] if x.segs else 0})
        short_ = name.rpartition(".")[2]
        dump.ours[name] = short_
        dump.known |= x.attrs
    return x


def know(c, fn):
    codes[id(c)] = fn
    kept.append(c)
    if dump.secret(fns[fn]["name"]):
        dump.hushed.add(id(c))
    mon.set_local_events(TOOL, c, E.PY_START | E.PY_RETURN | E.PY_YIELD | E.PY_RESUME)


YIELD = dis.opmap["YIELD_VALUE"]


def bind(code, x):
    woven[code.co_filename] = x
    x.tree = None
    for c in weave.bodies(code, x):
        bodies.add(id(c))
        kept.append(c)
    for c in weave.comps(code) if x.pieces else ():
        comps[id(c)] = x.pieces
        kept.append(c)
    for c, fn in weave.codes(code, x):
        know(c, fn)
        f = fns[fn]
        fl = c.co_flags
        if fl & 0x20 and x.froms:
            for i, (l, _, col, _) in enumerate(c.co_positions()):
                if (l, col) in x.froms and c.co_code[2 * i] == YIELD:
                    froms[id(c), 2 * i] = x.froms[l, col]
        f["async"], f["gen"] = bool(fl & 0x380), bool(fl & 0x20)  # coroutines also yield for those they wait for
        n = c.co_argcount
        k = n + c.co_kwonlyargcount
        names = [*c.co_varnames[:n], *(c.co_varnames[k:k + 1] if fl & 4 else ()), *c.co_varnames[n:k], *(c.co_varnames[k + bool(fl & 4):k + bool(fl & 4) + 1] if fl & 8 else ())]
        f["slots"] = names if len(names) == len(f["params"]) else f["params"]  # __x is _Class__x in a class
    return code


def setup(log, items, more, most, objects):
    """Gets ready to record. The logs are open from here on. most is how many calls of a function to record, and objects how many to number, or 0."""
    global out, program, late, here, calls
    flags = os.O_CREAT | os.O_WRONLY | getattr(os, "O_BINARY", 0)
    out, program, late = (open_(p, flags, 0o600) for p in (log, items, more))
    here, calls = Thread(), most
    dump.most, dump.ending = objects or dump.most, ending
    builtins.__codetrace_b__, builtins.__codetrace_t__, builtins.__codetrace_v__, builtins.__codetrace_w__, builtins.__codetrace_x__ = b, u, v, w, x
    mon.use_tool_id(TOOL, "codetrace")
    for e, f, *at in ((E.PY_START, start, 0), (E.PY_RETURN, ret, 1), (E.PY_YIELD, suspend), (E.PY_RESUME, resume), (E.PY_THROW, throw), (E.PY_UNWIND, unwind), (E.RAISE, raised), (E.EXCEPTION_HANDLED, handled)):
        inner = {E.PY_UNWIND: (comps, through), E.RAISE: (bodies, raised), E.EXCEPTION_HANDLED: (bodies, handled)}.get(e)
        mon.register_callback(TOOL, e, guarded(f, *at, inner=inner))
    watch()
    os.register_at_fork(after_in_child=forked)


def begin():
    global on
    on = True
    mon.set_events(TOOL, E.PY_THROW | E.PY_UNWIND | E.RAISE | E.EXCEPTION_HANDLED)


def stop():
    global on
    if on:
        on = False
        mon.set_events(TOOL, 0)


def forked():
    """A copy of this process: what it does isn't recorded."""
    global on, out
    if on:
        item("fork", True)
    on, out = False, None


def finish():
    """Ends the recording and writes down what is only known now."""
    if out is None:
        return
    if on:
        stop()
        for c in list(parked.values()):
            if fns[c.fn].get("gen") and not c.quiet:
                emit(here, "d", c.fn, f',"tok":{c.tok}')
    item("end", {"short": short, "missed": missed, "broke": broke})
