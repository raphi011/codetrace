using Xunit;

namespace Shop.Tests;

public class CartTests
{
    [Fact]
    public void Pays()
    {
        var cart = new Cart("tok-123").Add(new Item("pen", 200)).Add(new Item("ink", 900));
        Assert.Equal(1045, cart.Total());
        Assert.Equal(["pen", "ink"], cart.Skus());
    }
}
