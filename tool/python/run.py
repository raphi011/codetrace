"""Runs one test for codetrace: counted by Python's own trace module, or recorded. See ADAPTERS.md."""
import sys

if __name__ == "__main__":
    here = sys.path.pop(0)
    for out in (sys.stdout, sys.stderr):  # not with a variable, which would reach what the test starts
        out.reconfigure(encoding="utf-8", errors="backslashreplace")
    sys.path.insert(0, here)
    from codetrace_run import job

    sys.path.remove(here)
    job.main(sys.argv.pop(1))
