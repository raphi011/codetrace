using Microsoft.VisualStudio.TestTools.UnitTesting;

namespace Shop.MSTest;

[TestClass]
public class CartTest
{
    [TestMethod]
    [DataRow(300)]
    public void Counts(int cents) => Assert.AreEqual(1, new Cart("tok-123").Add(new Item("pen", cents)).Count);
}
