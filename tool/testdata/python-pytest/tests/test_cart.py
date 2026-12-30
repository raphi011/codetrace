import asyncio
import os

import pytest

from cart import Cart, Pay, checkout


def test_env():
    assert os.environ["CART_QUIET"] == "1"


@pytest.mark.parametrize("n, want", [(1, 2), (2, 4), pytest.param(3, 6, id="three")])
def test_adds(cart, n, want):
    cart.add("tea", n).add("milk", n)
    assert cart.total == want, "the sum"
    assert [k for k in cart.items if k != "tea"] == ["milk"]


class TestLimits:
    limit = 0

    @pytest.fixture
    def low(self, cart):
        self.limit = 1
        return cart

    def test_refuses(self, low):
        with pytest.raises(ValueError, match="0 of tea"):
            low.add("tea", 0)
        assert low.total < self.limit

    @pytest.mark.skip(reason="not yet")
    def test_later(self):
        assert False


def test_fails(cart):
    cart.add("tea")
    assert cart.total == 2 or cart.items == {"tea": 2}


def test_pays(cart):
    assert asyncio.run(checkout(cart.add("tea"), Pay())) == [1, "paid"]


@pytest.mark.asyncio
async def test_pays_itself(cart):
    assert await checkout(cart.add("tea", 2), Pay()) == [2, "paid"]


@pytest.mark.parametrize("name", ["j::k", "l.m"])
def test_odd(name):
    assert Cart("eve").add(name).total == 1


def test_remembers(cache):
    assert cache.get("cart/seen", None) is None
    cache.set("cart/seen", 1)


def test_cart():  # as the module is called
    assert Cart("eve").add("tea").total == 1


def test_secret():
    token = "hush"
    assert token == "loud"
