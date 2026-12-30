using NUnit.Framework;

namespace Shop.NUnit;

[TestFixture(200)]
public class CartFixture(int cents)
{
    Cart cart = null!;

    [SetUp]
    public void Fill() => cart = new Cart("tok-123").Add(new Item("pen", cents));

    [TestCase(1, 201)]
    [TestCase(2, 202)]
    public void Adds(int more, int want) => Assert.That(cart.Add(new Item("clip", more)).Total(), Is.EqualTo(want));

    [Test]
    public void AddsNothing() => Assert.That(() => cart.Add(null!), Throws.ArgumentNullException);
}
