using Xunit;

namespace Kits;

public class KitTest
{
    [Fact] public async Task All() => await new Kit().All();

    [Fact] public void Slow() => new Kit().Slow();

    [Fact] public void Exits() => new Kit().Exits();

    [Fact] public void Speed() => new Kit().Busy();

    [Fact] public void Names() => new Kit().Names();

    // record: -pkg Kit -run KitTest.Deep
    // scenario: call limits
    static int left = 1500;
    [Fact]
    public void Deep() // want: calls=1501; recorded=1000
    {
        if (left-- > 0) Deep();
    }

    [Fact] public void Fails() => Assert.Equal(2, new Kit().Failing());
}
