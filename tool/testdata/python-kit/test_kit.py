import unittest

import kit


class KitTest(unittest.TestCase):
    def test_all(self):
        kit.everything()

    def test_slow(self):
        kit.slow()

    def test_exits(self):
        kit.exits()

    def test_names(self):
        kit.names()

    def test_fails(self):
        self.assertEqual(kit.failing(), 2)

    def test_speed(self):
        kit.busy()
