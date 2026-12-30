import unittest

from shop.orders import Checkout, Line, Order
from shop.stock import Stock


class CheckoutTest(unittest.TestCase):
    def setUp(self):
        self.stock = Stock({"lamp": 5, "desk": 1})
        self.checkout = Checkout(self.stock)

    def test_pays(self):
        order = Order("Ada", [Line("lamp", 2, 30.0), Line("desk", 1, 150.0)])
        got = self.checkout.place(order)
        self.assertEqual(got["total"], 189.0)
        self.assertEqual(self.stock.units, {"lamp": 3, "desk": 0})

    def test_gives_back(self):
        got = self.checkout.place(Order("Bob", [Line("lamp", 2, 30.0), Line("desk", 9, 150.0)]))
        self.assertEqual(got, {"ok": False, "missing": "desk"})
        self.assertEqual(self.stock.units["lamp"], 5)

    def test_fails(self):
        self.assertEqual(self.checkout.place(Order("Eve"))["total"], 1)
