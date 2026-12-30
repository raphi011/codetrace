"""Writes random programs with a test, or runs them under a plain tracer and compares that with a recording.

    python programs.py write DIR SEED...
    python programs.py check DIR TRACE
"""
import json
import os
import random
import sys

from limit import Limit


def gen(seed):
    r = random.Random(seed); out=[]; n=[0]
    def e(d=0):
        k=r.random()
        if d>2 or k<.35: return r.choice(['a','b','k',str(r.randint(0,5))])
        if k<.5: return f"({e(d+1)} {r.choice(['+','-','*'])} {e(d+1)})"
        if k<.62: return f"({e(d+1)} if {c(d+1)} else {e(d+1)})"
        if k<.7: return f"({c(d+1)} and {e(d+1)} or {e(d+1)})"
        if k<.78: return f"sum([x + {e(d+1)} for x in range({r.randint(0,3)}) if {r.choice(['x','True','x % 2'])}])"
        if k<.84: return f"sum(x * {e(d+1)} for x in range({r.randint(0,3)}))"
        if k<.9: return f"(lambda q: q + {e(d+1)})({e(d+1)})"
        if k<.95: return f"(w := {e(d+1)})"
        return f"call({r.randint(0,9)}, {e(d+1)}, {e(d+1)})"
    def c(d=0):
        k=r.random()
        if k<.5: return f"{e(d+1)} {r.choice(['<','>','==','!='])} {e(d+1)}"
        if k<.7: return f"({c(d+1)} or {c(d+1)})"
        if k<.8: return f"not {c(d+1)}"
        return e(d+1)
    def block(ind, d, loop, gen):
        L=[]; 
        for _ in range(r.randint(1,4)): L+=stmt(ind,d,loop,gen)
        return L
    def stmt(ind,d,loop,gen):
        p='    '*ind; k=r.random(); n[0]+=1; v=r.choice('abkz'[:3])
        if d>3 or k<.3: return [f"{p}{v} = {e()}"]
        if k<.36: return [f"{p}{v} {r.choice(['+=','-='])} {e()}"]
        if k<.46:
            L=[f"{p}if {c()}:"]+block(ind+1,d+1,loop,gen)
            for _ in range(r.choice([0,0,1,2])): L+=[f"{p}elif {c()}:"]+block(ind+1,d+1,loop,gen)
            if r.random()<.5: L+=[f"{p}else:"]+block(ind+1,d+1,loop,gen)
            return L
        if k<.56:
            L=[f"{p}for {v} in range({r.randint(0,4)}):"]+block(ind+1,d+1,True,gen)
            if r.random()<.25: L+=[f"{p}else:"]+block(ind+1,d+1,loop,gen)
            return L
        if k<.62:
            t=f"t{n[0]}"
            return [f"{p}{t} = {r.randint(0,4)}",f"{p}while {t} > 0:",f"{p}    {t} -= 1"]+block(ind+1,d+1,True,gen)+([f"{p}else:"]+block(ind+1,d+1,loop,gen) if r.random()<.2 else [])
        if k<.72:
            L=[f"{p}try:"]+block(ind+1,d+1,loop,gen)
            m=r.random()
            if m<.7:
                L+=[f"{p}except {r.choice(['ValueError','(KeyError, ZeroDivisionError)','KeyError'])}{r.choice([' as err',''])}:"]+block(ind+1,d+1,loop,gen)
                if r.random()<.4: L+=[f"{p}except Exception:"]+block(ind+1,d+1,loop,gen)
                if r.random()<.3: L+=[f"{p}else:"]+block(ind+1,d+1,loop,gen)
            if m>.5: L+=[f"{p}finally:"]+block(ind+1,d+1,False,gen)
            return L
        if k<.77: return [f"{p}with {r.choice(['suppress(ValueError)','suppress(KeyError)','Box() as z'])}:"]+block(ind+1,d+1,loop,gen)
        if k<.81: return [f"{p}match {e()} % 4:",f"{p}    case 0:"]+block(ind+2,d+1,loop,gen)+[f"{p}    case 1 | 2:"]+block(ind+2,d+1,loop,gen)+([f"{p}    case z if z > 2:"]+block(ind+2,d+1,loop,gen) if r.random()<.5 else [f"{p}    case _:"]+block(ind+2,d+1,loop,gen) if r.random()<.5 else [])
        if k<.86: return [f"{p}raise {r.choice(['ValueError(a)','KeyError(b)'])}"] if r.random()<.5 else [f"{p}{v} = 1 // {e()}"]
        if k<.89 and loop: return [f"{p}{r.choice(['break','continue'])}"]
        if k<.92 and gen: return [f"{p}yield {e()}"]
        if k<.95: return [f"{p}return {e()}"]
        if k<.97: return [f"{p}pass"]
        return [f"{p}{v} = ({e()}",f"{p}     + {e()})"]
    out=["from contextlib import suppress","","depth = [0]","left = [3000]  # or some would take hours","","class Box:","    def __enter__(self):","        return 3","    def __exit__(self, *a):","        return False","",
     "def call(i, a, b):","    if depth[0] > 3 or left[0] == 0:","        return a","    left[0] -= 1","    depth[0] += 1","    try:","        x = fs[i % len(fs)](a % 7, b % 7)","        if hasattr(x, 'send'):","            x = sum(y for y in x if isinstance(y, int))","        return x or 0","    finally:","        depth[0] -= 1",""]
    m=r.randint(2,4)
    for i in range(m):
        g=r.random()<.35
        out+=[f"def f{i}(a, b, k=2):"]+block(1,0,False,g)+(["    yield a"] if g else [])+[f"    return a if a is not None else 0",""]
    out+=["fs = ["+", ".join(f"f{i}" for i in range(m))+"]",""]
    return "\n".join(out)


def write(d, seeds):
    for s in seeds:
        with open(os.path.join(d, f"m{s}.py"), "w") as f:
            f.write(gen(int(s)))
    with open(os.path.join(d, "test_all.py"), "w") as f:
        f.write("import unittest\n" + "".join(f"import m{s}\n" for s in seeds) + """

def run(f):
    try:
        x = f(1, 2)
        return list(x) if hasattr(x, "send") else x
    except Exception as e:
        return type(e)


class All(unittest.TestCase):
""" + "".join(f"    def test_{s}(self):\n        run(m{s}.f0)\n\n" for s in seeds))


def plain(d):
    """Each call by its function: its arguments, and what it returned."""
    sys.path.insert(0, d)
    import test_all

    calls, frames, limit = {}, {}, Limit()

    def tracer(frame, why, arg):
        c = frame.f_code
        if os.path.dirname(c.co_filename) != d or c.co_name[0] == "<" or os.path.basename(c.co_filename) == "test_all.py":
            return None
        if id(frame) not in frames:
            given = [frame.f_locals.get(n) for n in c.co_varnames[:c.co_argcount]]
            frames[id(frame)] = frame, [given, None]  # keeps the frame, so its id stays its own
            key = os.path.basename(c.co_filename), c.co_name
            if limit.records(key, frame, frame.f_back):
                calls.setdefault(key, []).append(frames[id(frame)][1])
        call = frames[id(frame)][1]

        def local(frame, why, arg):
            if why == "return":
                call[1] = arg
            return local

        return local

    for name in sorted(n for n in dir(test_all.All) if n.startswith("test_")):
        sys.settrace(tracer)
        getattr(test_all.All(name), name)()
        sys.settrace(None)
    return calls, limit


def check(d, trace):
    with open(trace) as f:
        t = json.load(f)
    value = lambda x: t["values"][x] if isinstance(x, int) else x
    simple = lambda x: x is None or type(x) in (int, bool) and x.bit_length() <= 1000  # longer ones are cut
    got, n = {}, 0
    for c in t["nodes"]:
        f = t["fns"][c["fn"]]
        got.setdefault((os.path.basename(f["file"]), f["name"].rpartition(".")[2]), []).append(c)
    calls, limit = plain(d)
    if bad := limit.wrong(t, lambda name: name.rpartition(".")[2]):
        sys.exit("\n".join(bad))
    for name, want in calls.items():
        have = got.get(name, [])
        if len(have) != len(want):
            sys.exit(f"{name}: called {len(want)} times, recorded {len(have)}")
        for (given, result), c in zip(want, have):
            n += 1
            args = [value(x) for x in c["in"]]
            if any(simple(x) and repr(x) != a for x, a in zip(given, args)):
                sys.exit(f"{name}: given {given}, recorded {args}")
            if c.get("threw"):
                if result is not None:
                    sys.exit(f"{name}{given}: returned {result!r}, recorded as raising")
            elif simple(result) and not c.get("waits") and ([value(x) for x in c["out"]] or ["None"]) != [repr(result)]:
                sys.exit(f"{name}{given}: returned {result!r}, recorded {[value(x) for x in c['out']]}")
    print(n, "calls agree")


if __name__ == "__main__":
    if sys.argv[1] == "write":
        write(sys.argv[2], sys.argv[3:])
    else:
        check(os.path.realpath(sys.argv[2]), sys.argv[3])
