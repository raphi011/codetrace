using Xunit;

namespace Shop.Tests;

public class CheckoutTests
{
    [Theory]
    [InlineData(true, 28.5)]
    public async Task Pays(bool member, double want)
    {
        var order = new Order("tok-123") { Id = Guid.Empty }.Add("pen", 2, 10m).Add("ink", 1, 8m).Add("cap", 9, 1m);
        Assert.Equal((decimal)want, await Checkout.Pay(order, member));
        Assert.Equal(State.Paid, order.State);
        Assert.Equal(8m, order["ink"]);
        Assert.Equal(0, Order.Printed);
    }

    [Fact]
    public void Throws() => Assert.Throws<ArgumentNullException>(() => new Cart("t").Add(null!));

    [Fact]
    public void Runs() => Assert.Equal(1, (int)typeof(Till).Assembly.EntryPoint!.Invoke(null, [new[] { "60", "50" }])!);

    [Fact]
    public void Fails() => Assert.Equal(1, new Cart("t").Total());
}
