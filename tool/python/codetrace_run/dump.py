"""Prints values from their fields. No code of the project's is called: no properties, __repr__, __getattr__ or __iter__."""
import builtins
import collections
import datetime
import decimal
import enum
import fractions
import functools
import json
import pathlib
import re
import sys
import types
import uuid
import weakref
from itertools import count, islice

# Tests patch builtins. This module keeps the real ones.
globals().update({k: v for k, v in vars(builtins).items() if k[0] != "_"})

REDACTED = "‹redacted›"
DEPTH, LENGTH, ITEMS, TEXT, RECEIVER = 6, 4000, 50, 1000, 800
MISSING = object()

hide = None  # regexp of names to redact
hushed = set()  # ids of the code of functions with such names
known = set()  # fields that the project's code sets
ours = {}  # modules of the project by name, with the short name of their package

HALF = re.compile(f"[{chr(0xD800)}-{chr(0xDFFF)}]")


def quote(s):
    """A text as JSON. Half of a pair of surrogates is no character, so it can't be written as one."""
    return HALF.sub(lambda m: "\\u" + format(ord(m[0]), "x"), json.encoder.encode_basestring(s))


class Types:
    """Some classes. A class of the project's can say what it is equal to, so they are told apart by what they are."""

    def __init__(self, *of):
        self.ids = {id(c) for c in of}

    def __contains__(self, c):
        return id(c) in self.ids


Module, Function = types.ModuleType, (types.FunctionType, types.MethodType, types.BuiltinFunctionType, types.MethodWrapperType, types.WrapperDescriptorType, types.MethodDescriptorType)
FUNCS = Types(functools.partial, functools.cached_property, property, staticmethod, classmethod, type(functools.lru_cache(int)))
PURE = Types(*(getattr(pathlib, n) for n in ("PurePath", "PosixPath", "WindowsPath", "PurePosixPath", "PureWindowsPath", "Path")))
VIEWS = Types(type({}.keys()), type({}.values()), type({}.items()))
PLAIN = Types(str, int, float, bool, type(None), bytes)
SHORT = Types(str, int, float, bool)
STAMPS = Types(datetime.datetime, datetime.time)
FIELDS = Types(types.GetSetDescriptorType, types.MemberDescriptorType)
BARE, LISTS = Types(list, dict), Types(list, tuple)
mro_of = type.__dict__["__mro__"].__get__
dict_of = type.__dict__["__dict__"].__get__
flags = type.__dict__["__flags__"].__get__
NAME = type.__dict__["__name__"].__get__
trace_of = BaseException.__dict__["__traceback__"].__get__


def home(c):
    """The module of a class."""
    m = dict_of(c).get("__module__")
    return m if type(m) is str else ""


def secret(name):
    return hide is not None and (hide.search(name) is not None or any(hide.search(p) for p in name.split(".")))


PLAINLY = re.compile(r"\w+(\.\w+)*(\[[\w., |\[\]]*\])?")  # Box[int] is a name, too


class Shape:
    """How to read the fields of a class, found out once."""

    def __init__(self, c):
        self.dict, self.slots, self.fields, self.text = None, [], None, None
        for k in mro_of(c):
            d = dict_of(k)
            x = d.get("__dict__")
            if self.dict is None and "__dict__" in d:  # the class, not what is in it, which would keep the class
                self.dict = weakref.ref(k) if type(x) in FIELDS else False
            if "__slots__" in d:
                self.slots += [(n, weakref.ref(k)) for n, m in d.items() if type(m) is types.MemberDescriptorType]
            if self.fields is None and type(d.get("_fields")) is tuple:
                self.fields = d["_fields"]
            if self.text is None and "__str__" in d:
                self.text = d["__str__"] if flags(k) & (1 << 9) == 0 else False  # 1 << 9: a class made by Python code
        self.module = home(c)
        self.name = type.__dict__["__qualname__"].__get__(c).replace("<locals>.", "")
        self.mixed = any(home(k) not in ours and flags(k) & (1 << 9) for k in mro_of(c))
        self.enum = issubclass(type(c), enum.EnumType)
        if not PLAINLY.fullmatch(self.name) or self.name.count("[") != self.name.count("]"):  # type() takes any name, also one with what a value is made of
            self.name = re.sub(r"[^\w.]+", "_", self.name)
        self.ends = any("__del__" in dict_of(k) for k in mro_of(c))
        self.full = (ours.get(self.module) or self.module.rpartition(".")[2]) + "." + self.name if self.module not in ("builtins", "") else self.name


shapes = {}  # by the id of the class, with what tells when it is gone


def shape(c):
    i = id(c)
    s = shapes.get(i)
    if s is None:
        s = shapes[i] = Shape(c), weakref.ref(c, lambda r: shapes.pop(i, None))
    return s[0]


def attributes(v, s=None):
    """The fields that an object has now."""
    s = s or shape(type(v))
    out = {}
    for n, k in s.slots:
        if n in out:  # the class has one of its own with the name of one of its base's, and the code sees that
            continue
        try:
            out[n] = dict_of(k())[n].__get__(v)
        except (AttributeError, KeyError):
            pass
    if s.dict:
        d = dict_of(s.dict())["__dict__"].__get__(v)
        if issubclass(type(d), dict):
            for _ in range(3):
                try:
                    out.update((k, x) for k, x in islice(dict.items(d), 500) if type(k) is str)
                    break
                except RuntimeError:  # another thread changes it
                    pass
    return out


def follow(v, path):
    for name in path:
        v = attributes(v).get(name, MISSING)
        if v is MISSING:
            break
    return v


numbers = {}  # by the id of an object: its number, and what tells when it is gone
number_of = count(1)
most = 1 << 20  # at once
full = 0  # how many had a number when there were too many


ending = None  # tells whether a __del__ is running on this thread


def object_number(v, s):
    """What tells an object of the project from all others, or 0 if nobody can tell later which one it is. Its __eq__ and __hash__ aren't asked, and it isn't kept alive.
    After the first one without a number no other gets one, also when there is room again: it can have been seen before, and
    would look like a new one."""
    global full
    i = id(v)
    x = numbers.get(i)
    if x is not None and x[1]() is v:
        return x[0]
    # The collector clears weak references before it calls __del__, so what that sees would look like new objects.
    if full or s.ends or ending is not None and ending():
        return 0
    try:
        r = weakref.ref(v, lambda r: numbers.pop(i) if numbers.get(i, (0, None))[1] is r else None)
    except TypeError:  # it has slots, and none for that
        return 0
    n = next(number_of)
    if len(numbers) >= most:
        full = n - 1
        return 0
    numbers[i] = n, r
    return n


NUMBER = re.compile(r'("[^"\\]*(?:\\.[^"\\]*)*")|#([0-9/]+)(?=\{)')  # what is in strings is the program's
TOGETHER = 20000  # how long the values may be when all are written out


def unnumbered(s):
    head, some, rest = s.partition("#")
    if not some:
        return s
    if "#" not in rest and '"' not in head:  # most have one number, and this is much faster
        no, brace, body = rest.partition("{")
        if brace and no.isdecimal():
            return head + brace + body
    return NUMBER.sub(r"\1", s)


def together(same):
    """One text for values that only differ in the numbers: A#1/2/3{…}, or A#0{…} if that would be too much."""
    first = same[0]
    if all(s == first for s in same):
        same = same[:1]
    whole = len(same) == 1 or len(same) * len(first) <= TOGETHER
    tags = iter(zip(*([no for _, no in NUMBER.findall(s) if no] for s in (same if whole else same[:1]))))

    def tag(m):
        if m[1]:
            return m[1]
        t = next(tags)
        if not whole or "/" in t[0]:  # a list in there would look like that of these
            return "#0"
        return "#" + (t[0] if all(x == t[0] for x in t) else "/".join(t))

    return NUMBER.sub(tag, first)


class Dump:
    def __init__(self, length, receiver=False, tell=True):
        self.length, self.receiver, self.tell = length, receiver, tell
        self.path = []
        self.size = 0

    def string(self, s):
        most = 100 if self.receiver else min(TEXT, self.length)
        return quote(s) if len(s) <= most else quote(s[:most]) + "…"

    def show(self, v, d=0):
        s = self.text(v, d)
        if type(v) in PLAIN:
            self.size += len(s)
        return s

    def text(self, v, d):
        c = type(v)
        if v is None or c is bool:
            return "None" if v is None else "True" if v else "False"
        if c is int:
            return number(v)
        if c is str:
            return self.string(v)
        if c is float:
            return float.__repr__(v)
        if d > DEPTH or self.size > self.length:
            return "…"
        if c is bytes:
            return octets(v)
        if any(o is v for o in self.path):
            return "…"  # it contains itself
        self.path.append(v)
        try:
            return self.object(v, c, d)
        except RuntimeError:  # another thread changes it
            return "…"
        finally:
            self.path.pop()

    def object(self, v, c, d):
        s = shape(c)
        if issubclass(c, BaseException):
            return "error(" + self.string(error(v)) + ")"
        if s.enum:
            n = attributes(v).get("_name_")
            return s.name + "." + n if type(n) is str else s.name + "(" + number(v) + ")" if issubclass(c, int) else s.name
        if issubclass(c, tuple) and s.fields and len(s.fields) == tuple.__len__(v):
            return s.full + self.fields(zip(s.fields, tuple.__iter__(v)), d)
        t = self.standard(v, c, d)
        if t is not None:
            if c in BARE:
                return t
            has, more = self.own(v, s)
            more = self.fields(has.items(), d, more)
            return typed(s, t + (", " + more[1:-1] if more != "{}" else ""))
        if issubclass(c, type):
            t = shape(v)
            return "class " + t.full
        if issubclass(c, Function) or c in FUNCS:
            return "func"
        if c is Module:
            n = attributes(v).get("__name__")
            return "module " + n if type(n) is str else "module"
        if s.module in ours:
            has, more = self.own(v, s)
            t = self.fields(has.items(), d, more)
            no = f"#{object_number(v, s)}" if self.tell else ""
            return s.full + (typed(s, no + t) if clash(has) else no + t)
        t = self.known(v, c, d)
        return t if t is not None else self.library(v, s, d)

    def own(self, v, s):
        """The fields to show, and whether there are more."""
        has = attributes(v, s)
        if s.module in ours and not s.mixed:
            return has, False
        out = {k: x for k, x in has.items() if k[:1] != "_" or k in known}  # a library's class keeps its own things in there, too
        return out, len(out) < len(has)

    def standard(self, v, c, d):
        """Python's own collections, texts and numbers, and what is derived from them."""
        if issubclass(c, tuple):
            return self.list(tuple.__iter__(v), tuple.__len__(v), d)
        if issubclass(c, list):
            return self.list(list.__iter__(v), list.__len__(v), d)
        if issubclass(c, dict):
            # An OrderedDict looks up each key again, which runs the project's code for its own. Then a move_to_end doesn't show.
            sorts = issubclass(c, collections.OrderedDict) and all(type(k) in PLAIN for k in dict.__iter__(v))
            return self.map(collections.OrderedDict.items(v) if sorts else dict.items(v), dict.__len__(v), d)
        if issubclass(c, (set, frozenset)):
            k = set if issubclass(c, set) else frozenset
            return self.list(k.__iter__(v), k.__len__(v), d, True)
        if issubclass(c, collections.deque):
            return self.list(collections.deque.__iter__(v), collections.deque.__len__(v), d)
        if issubclass(c, str):
            return self.string(str.__str__(v))
        if issubclass(c, int):
            return number(v)
        if issubclass(c, float):
            return float.__repr__(v)
        if issubclass(c, (bytes, bytearray)):
            return octets((bytes if issubclass(c, bytes) else bytearray).__getitem__(v, slice(201)))
        return None

    def known(self, v, c, d):
        if c is range:
            return range.__repr__(v)
        if c in VIEWS:
            return typed(shape(c), self.list(iter(v), len(v), d))
        if c is complex:
            return complex.__repr__(v)
        if c is decimal.Decimal:
            return typed(shape(c), decimal.Decimal.__str__(v))
        if c is fractions.Fraction:
            return typed(shape(c), fractions.Fraction.__str__(v))
        if c is uuid.UUID:
            return uuid.UUID.__str__(v)
        if c in PURE:
            return typed(shape(c), self.string(str(v)))
        if c in STAMPS:
            z = v.tzinfo
            return (v if z is None or home(type(z)) in ("datetime", "zoneinfo") else v.replace(tzinfo=None)).isoformat()
        if c is datetime.date:
            return v.isoformat()
        if c is datetime.timedelta:
            return datetime.timedelta.__str__(v).replace(", ", " ")
        if c is re.Pattern:
            return typed(shape(c), self.string(v.pattern) if type(v.pattern) is str else self.text(v.pattern, d))
        if c is types.SimpleNamespace:
            has = attributes(v)
            t = self.fields(has.items(), d)
            return "types.SimpleNamespace" + (typed(shape(c), t) if clash(has) else t)
        return None

    def library(self, v, s, d):
        """An object of a library gives its name, its short fields and what it has of the project's."""
        out = []
        for n, x in attributes(v, s).items():
            if len(out) == 8 or type(n) is not str or n.startswith("_"):
                continue
            t = type(x)
            if t in SHORT and (t is not str or len(x) <= 100) or shape(t).module in ours:
                out.append((n, x))
        body = self.fields(out, d)
        return s.full + (body[:-1] + (", …}" if out else "…}"))

    def fields(self, items, d, more=False):
        out = []
        for n, x in items:
            if len(out) == ITEMS or self.size > self.length:
                out.append("…")
                break
            if type(n) is str:
                out.append(n + ": " + (REDACTED if secret(n) else self.show(x, d + 1)))
        if more and out[-1:] != ["…"]:
            out.append("…")
        return "{" + ", ".join(out) + "}"

    def map(self, items, n, d):
        out = []
        for k, x in items:
            if len(out) == ITEMS or self.size > self.length:
                out.append(f"… {n - len(out)} more")
                break
            k = self.show(k, d + 1)
            out.append(k + ": " + (REDACTED if hide and secret(plain(unnumbered(k))) else self.show(x, d + 1)))
        return "map{" + ", ".join(out) + "}"

    def list(self, items, n, d, sort=False):
        """Neighbours that look the same are one with a count, and with the numbers of all."""
        out, seen = [], 0
        last, same, prev = None, [], MISSING
        for x in items:
            if len(out) >= ITEMS or self.size > self.length:
                break
            seen += 1
            s = same[-1] if x is prev and type(x) in PLAIN else self.show(x, d + 1)
            prev = x
            p = last if same and s == same[-1] else unnumbered(s)
            if p == last and not sort:
                same.append(s)
                continue
            repeat(out, same)
            last, same = p, [s]
        repeat(out, same)
        if sort:
            out.sort(key=lambda s: (unnumbered(s), s))
        if seen < n:
            out.append(f"… {n - seen} more")
        return "[" + ", ".join(out) + "]"


def typed(s, t):
    """A value whose text would be the same for another type. The page and the checks drop a name before a {, so the type is a field."""
    return "{" + s.name.rpartition(".")[2] + ": " + t + "}"


TYPED = {c.__name__ for c in (tuple, set, frozenset, bytearray, collections.deque, collections.OrderedDict, collections.defaultdict, collections.Counter, decimal.Decimal, fractions.Fraction, re.Pattern)} | {"dict_keys", "dict_values", "dict_items"}


def clash(has):
    """Whether an object with these fields would look like a value with its type."""
    return len(has) == 1 and next(iter(has)) in TYPED


def octets(v):
    return "b" + json.encoder.encode_basestring_ascii(bytes(v[:200]).decode("latin-1")).replace("\\u00", "\\x") + ("…" if len(v) > 200 else "")


def repeat(out, same):
    if len(same) > 3:
        out.append(f"{together(same)} ×{len(same)}")
    else:
        out += same


def plain(k):
    try:
        return json.loads(k) if k[:1] == '"' else k
    except ValueError:
        return k


def number(v):
    n = int.bit_length(v)
    if n > 1000:
        return int.__format__(int.__rshift__(v, n - 64), "#x") + "…"
    return int.__repr__(v)


args_of = BaseException.__dict__["args"].__get__


# What the texts of these also show, apart from args.
SAYS = [(c, [c.__dict__[n] for n in names]) for c, names in (
    (OSError, ("errno", "strerror", "filename", "filename2")), (SyntaxError, ("msg", "filename", "lineno")), (ImportError, ("msg",)),
    (UnicodeEncodeError, ("encoding", "object", "start", "end", "reason")), (UnicodeDecodeError, ("encoding", "object", "start", "end", "reason")), (UnicodeTranslateError, ("object", "start", "end", "reason")))]


def plain_text(e, c):
    """Whether Python's own text of an exception is made of plain values only."""
    return all(type(m.__get__(e)) in PLAIN for k, ms in SAYS if issubclass(c, k) for m in ms)


def told(e):
    """Whether what an exception says is to be redacted: it left a function with such a name, or is of an assert, which can tell the values it compared."""
    if hide is None:
        return False
    b = trace_of(e)
    while b is not None:
        if id(b.tb_frame.f_code) in hushed or secret(b.tb_frame.f_code.co_name):
            return True
        b = b.tb_next
    return issubclass(type(e), AssertionError)


def error(e, hush=False):
    """What an exception says. A __str__ of the project's isn't called. With hush only its type."""
    c = type(e)
    name = NAME(c)
    args = args_of(e)
    if not args:
        return name
    if hush or told(e):
        return name + ": " + REDACTED
    if all(type(a) in PLAIN for a in args):
        s = shape(c).text
        try:
            m = s(e) if s and plain_text(e, c) else args[0] if len(args) == 1 and type(args[0]) is str else ", ".join(repr(a) for a in args)
        except Exception:  # a class that left out what its base needs
            m = ", ".join(repr(a) for a in args)
    elif issubclass(c, BaseExceptionGroup):
        m = f"{args[0]} ({len(args[1])} inside)" if type(args[0]) is str and len(args) > 1 and type(args[1]) in LISTS else ""
    else:
        m = ", ".join(a if type(a) is str else show(a, 200) for a in args)
    return name + ": " + str.__str__(m) if m else name


def show(v, length=LENGTH, receiver=False, tell=True):
    """Without tell, objects have no number: it is for a value that stands before what was logged since."""
    try:
        return Dump(RECEIVER if receiver and length > RECEIVER else length, receiver, tell).show(v)
    except RecursionError:
        return "…"
