import pytest

from cart import Cart


@pytest.fixture
def cart(owner):
    c = Cart(owner)
    yield c
    c.items.clear()


@pytest.fixture(params=["ann", "bob"])
def owner(request):
    return request.param


@pytest.fixture(autouse=True)
def quiet(monkeypatch):
    monkeypatch.setenv("CART_QUIET", "1")


def pytest_assertrepr_compare(op, left, right):
    return None
