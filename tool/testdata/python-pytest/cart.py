"""A cart, with what a test of it needs from pytest."""
from dataclasses import dataclass, field


@dataclass
class Cart:
    owner: str
    items: dict[str, int] = field(default_factory=dict)

    def add(self, name, n=1):
        if n < 1:
            raise ValueError(f"{n} of {name}")
        self.items[name] = self.items.get(name, 0) + n
        return self

    @property
    def total(self):
        return sum(self.items.values())


async def checkout(cart, pay):
    async with pay as receipt:
        receipt.append(cart.total)
    return receipt


class Pay:
    async def __aenter__(self):
        self.lines = []
        return self.lines

    async def __aexit__(self, *_):
        self.lines.append("paid")
