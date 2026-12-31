import unittest

from traps import things


class ThingsTest(unittest.TestCase):
    def test_thing_life(self):
        things.life()

    def test_thing_finals(self):
        things.seen(things.finals())

    def test_thing_reuse(self):
        things.reuse()

    def test_thing_slim(self):
        things.slim()

    def test_thing_together(self):
        self.assertEqual(things.together(), 80)
