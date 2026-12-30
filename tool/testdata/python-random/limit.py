"""Which calls of a plain run a recording has: the first 1000 of each function, but for those that a later one makes."""
import os

CALLS = 1000


class Limit:
    def __init__(self):
        self.count, self.later = {}, {}  # by function, and by the id of a frame

    def records(self, key, frame, parent):
        """Tells it of a call. parent is the frame that made it, or any that this one made and that isn't the project's."""
        self.count[key] = self.count.get(key, 0) + 1
        while parent is not None and id(parent) not in self.later:
            parent = parent.f_back
        later = self.later[id(frame)] = self.count[key] > CALLS or parent is not None and self.later[id(parent)]
        return not later

    def wrong(self, t, name):
        """What is wrong with the calls that a trace has, recorded and only counted."""
        got = {}
        for f, n in [(c["fn"], 1) for c in t["nodes"]] + [(r["fn"], r["n"]) for c in [t, *t["nodes"]] for r in c.get("rest") or []]:
            key = os.path.basename(t["fns"][f]["file"]), name(t["fns"][f]["name"])
            got[key] = got.get(key, 0) + n
        return [f"{k}: called {n} times, recorded or counted {got.get(k, 0)}" for k, n in self.count.items() if n != got.get(k, 0)]
