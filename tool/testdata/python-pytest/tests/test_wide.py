import pytest


def test_wide():
    n = 3
    assert (
        n
        or not n
    )
    assert sum(
        x
        for x in range(n)
    )
    with pytest.raises(AssertionError, match="told"):
        assert not n, (
            "told"
        )
    assert (
        n > 5
        or n
    )
