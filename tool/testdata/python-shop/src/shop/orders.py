from dataclasses import dataclass, field
from functools import wraps

from .stock import OutOfStock, Stock


@dataclass
class Line:
    item: str
    qty: int
    price: float

    @property
    def total(self) -> float:
        return self.qty * self.price


@dataclass
class Order:
    customer: str
    lines: list[Line] = field(default_factory=list)
    token: str = "tok-123"


def logged(f):
    @wraps(f)
    def inner(*args, **kwargs):
        try:
            return f(*args, **kwargs)
        finally:
            log.append(f.__name__)

    return inner


log = []


class Checkout:
    def __init__(self, stock: Stock, discount=lambda total: 0.1 if total > 100 else 0):
        self.stock = stock
        self.discount = discount

    @logged
    def place(self, order: Order) -> dict:
        reserved = []
        for line in order.lines:
            try:
                self.stock.reserve(line.item, line.qty)
            except OutOfStock as e:
                for done in reserved:
                    self.stock.release(done.item, done.qty)
                return {"ok": False, "missing": e.item}
            reserved.append(line)
        total = sum(l.total for l in order.lines)
        rate = self.discount(total)
        total -= total * rate
        return {
            "ok": True,
            "total": round(total, 2),
            "kind": "big" if total > 100
            else "small",
        }
