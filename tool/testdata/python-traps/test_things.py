import unittest

from traps import things


class ThingsTest(unittest.TestCase):
    def test_thing_life(self):
        things.life()

    def test_thing_finals(self):
        things.seen(things.finals())

    def test_thing_equal(self):
        things.equal()

    def test_thing_comes(self):
        things.comes()

    def test_thing_shadow(self):
        things.shadow()

    def test_thing_ends(self):
        things.ends()

    def test_thing_clash(self):
        things.clash()

    def test_thing_odd(self):
        things.odd()

    def test_thing_reuse(self):
        things.reuse()

    def test_thing_slim(self):
        things.slim()

    def test_thing_together(self):
        self.assertEqual(things.together(), 80)
