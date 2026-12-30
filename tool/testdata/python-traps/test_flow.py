import asyncio
import unittest

from traps import flow


class FlowTest(unittest.TestCase):
    def setUp(self):
        flow.done.clear()

    def test_lazy(self):
        x = flow.Lazy(3)
        y = [x, flow.Color.RED, flow.Point(1, 2)]
        self.assertEqual(y[0].hidden(), 7)
        self.assertEqual(flow.Lazy.ran, [])

    def test_generators(self):
        self.assertEqual(flow.first(5), 1)
        self.assertEqual(flow.talk(), [0, "end", "bye"])
        self.assertEqual(flow.drain(), 103)
        self.assertEqual(flow.outside([1, 0, 2]), 5)
        self.assertEqual(flow.managed(), "a")
        flow.close()

    def test_exceptions(self):
        self.assertEqual(flow.swallowed(), "none")
        self.assertEqual(flow.again(), "KeyError")
        with self.assertRaises(RuntimeError):
            flow.chained()
        flow.groups()

    def test_names(self):
        self.assertEqual(flow.add(1), 8)
        self.assertEqual(flow.add(1, 2, 3, c=4, d=5), 30)
        self.assertEqual([flow.pick(x) for x in ({"kind": "a", "z": 1}, flow.Point(0, 5), [1, 2], "s", 5)], [{"z": 1}, 5, [2], "text", None])
        self.assertEqual(flow.loops([[1, 2], [], [3]]), ([1, 3, "else"], {"a": 1, "b": 3}))
        self.assertEqual(flow.nested(2), (0, 3))

    def test_many(self):
        self.assertEqual(flow.many(1500), 750)

    def test_deep(self):
        with self.assertRaises(RecursionError):
            flow.deep(0)
        self.assertEqual(flow.small(3), 1)

    def test_threads(self):
        self.assertEqual(flow.threads(), 6)

    def test_tasks(self):
        self.assertEqual(asyncio.run(flow.gathered()), ("A", 2, [0, 1, "caught", "C"]))


class AsyncTest(unittest.IsolatedAsyncioTestCase):
    async def test_native(self):
        self.assertEqual(await flow.fetch("x", 0), "X")
