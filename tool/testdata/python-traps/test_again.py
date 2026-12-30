import asyncio
import importlib
import multiprocessing
import os
import runpy
import signal
import subprocess
import sys
import threading
import time
import unittest

from traps import again


class AgainTest(unittest.TestCase):
    def test_throws(self):
        self.assertEqual(again.retries([1, 1, 0]), ["failed", "failed", "ok", "still ok"])
        self.assertEqual(again.parsed(["x", "y", "1", "z"]), [None, None, 1, None])

    def test_yields(self):
        self.assertEqual(list(again.letters()), ["a", "b", "c"])
        self.assertEqual(again.across(), ["a", "b", "c"])
        self.assertEqual(asyncio.run(again.drained()), [None, None])

    def test_passed(self):
        self.assertEqual(again.passed([1, 2, 3]), 14)
        self.assertEqual(again.down(2, None), 51)
        self.assertEqual(again.later([2, 4]), 3)

    def test_chunks(self):
        self.assertEqual(again.chunks(iter(["one", "two", ""]).__next__), ["one", "two"])
        self.assertEqual(again.never(list), 0)

    def test_places(self):
        self.assertEqual([again.classes(True, 3), again.classes(False, 0)], [4, 5])
        self.assertEqual(again.broken([]), ["before", "caught"])
        self.assertEqual(again.popped([[1], [5], []]), 2)
        self.assertEqual(again.biggest([1, 2]), 2)
        self.assertEqual(again.kept([1, 2]), [[2], [2]])
        self.assertIsNone(again.torn({}))
        self.assertEqual(again.summed("z"), 0)
        self.assertEqual(again.ordered(3), [10, 5])
        self.assertEqual(again.divided([1, 0]), -1)
        self.assertEqual([again.spread(1), again.unread(1), again.chosen(0), again.paired(["abc"])], [None] * 4)
        self.assertIsNone(again.unpacked(["abc"]))
        with self.assertRaises(ValueError):
            again.tall(["x"])
        self.assertEqual(again.beside([]), [0, 2, 10, 0])
        self.assertEqual(again.again_chosen([5, 0]), [5, None])
        self.assertEqual(list(again.handed([1, 2])), [1, 2, None])

    def test_untouched(self):
        self.assertTrue(again.dropped(again.Thing()))
        self.assertTrue(list(again.freed(again.Thing()))[1])
        self.assertEqual(again.names(1), {"a": 1})
        self.assertTrue(again.made())
        self.assertEqual(again.loud(), [])
        self.assertEqual(threading.Thread.start.__qualname__, "Thread.start")
        self.assertEqual(signal.getsignal(signal.SIGTERM), signal.SIG_DFL)
        out = subprocess.run([sys.executable, "-c", "import os; print([k for k in ('PYTHONDONTWRITEBYTECODE', 'PYTHONIOENCODING') if k in os.environ])"], capture_output=True, text=True)
        self.assertEqual(out.stdout.strip(), "[]")

    @unittest.skipUnless(hasattr(os, "fork"), "no fork")
    def test_forks(self):
        p = multiprocessing.get_context("fork").Process(target=time.sleep, args=(20,))
        p.start()
        p.terminate()
        p.join()
        self.assertEqual(p.exitcode, -signal.SIGTERM)
        self.assertEqual(again.step(0), 1)

    def test_tried(self):
        self.assertEqual(again.tried(1500), 1800)

    def test_together(self):
        def many(k):
            for i in range(300):
                again.shown(f"a text that is longer than forty characters {k} {i % 30}")

        ts = [threading.Thread(target=many, args=(k % 2,)) for k in range(6)]
        for t in ts:
            t.start()
        for t in ts:
            t.join()

    def test_stopped(self):
        again.step(0)
        raise KeyboardInterrupt

    def test_kinds(self):
        self.assertEqual(again.kinds(), (1, 2))

    def test_row(self):
        self.assertEqual(again.row(3), (5, 5, 3, 2, 1))
        self.assertEqual([again.early([1], 1), again.early([1, 2], 1)], [1, 2])

    def test_reloads(self):
        importlib.reload(again)
        self.assertEqual(again.one(), 1)

    def test_program(self):
        runpy.run_path(again.__file__, run_name="__main__")
        self.assertEqual(again.step(0), 1)

    def test_hangs(self):
        again.step(0)
        time.sleep(60)

    def test_exits(self):
        again.step(0)
        os._exit(0)
        again.step(1)
