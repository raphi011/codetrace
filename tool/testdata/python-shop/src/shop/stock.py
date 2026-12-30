"""What is on the shelf."""


class OutOfStock(Exception):
    def __init__(self, item, left):
        super().__init__(item, left)
        self.item, self.left = item, left

    def __str__(self):
        raise AssertionError("a recorder must not print the project's own classes")


class Stock:
    __slots__ = ("units", "taken")

    def __init__(self, units):
        self.units = units
        self.taken = 0

    @property
    def empty(self):
        self.taken += 1000  # reading this changes something
        return not self.units

    def reserve(self, item, qty):
        """Takes some of an item, or raises without changing anything."""
        left = self.units.get(item, 0)
        if left < qty:
            raise OutOfStock(item, left)
        self.units[item] = left - qty
        self.taken += qty

    def release(self, item, qty):
        self.units[item] += qty
        self.taken -= qty
