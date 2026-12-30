using Xunit;

namespace Shop.V3;

public class CartSpec
{
    public class Empty
    {
        [Fact]
        public void HasNoTotal() => Assert.Equal(0, new Cart("tok-123").Total());
    }
}
