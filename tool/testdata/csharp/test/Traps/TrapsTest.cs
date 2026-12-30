using Xunit;

namespace Traps;

public class TrapsTest
{
    [Fact] public void Throwing()
    {
        Assert.Equal(3, Traps.Retry());
        Assert.Equal(22, Traps.SharedThrow());
        Assert.Equal("inner", Traps.Thrown());
    }
    [Fact] public void Building() => Assert.Equal(15, Traps.Builds());
    [Fact] public void Nested() => Assert.Equal(8, Traps.OneLine());
    [Fact] public void Referring() => Assert.Equal(10, Traps.Refs());
    [Fact] public void Reading()
    {
        Assert.Equal("One() + 2ReadsTruex => (x + 1)2", Traps.Reads());
        Assert.Equal("Where156", Traps.Stack());
    }
    [Fact] public void Typing() => Assert.Equal(23, Traps.Kinds());
    [Fact] public void Sizing()
    {
        Assert.Equal(400, Traps.Depth());
        Assert.Equal(3000, Traps.Many());
        Assert.Equal(100_000, Traps.Big());
    }
    [Fact] public void Matching()
    {
        Assert.Equal(1, Traps.Lazily());
        Assert.Equal("shown then 1", Traps.Lates());
        Assert.Equal("bad low even odd ", Traps.Grades());
    }
    [Fact] public async Task Awaiting()
    {
        Assert.Equal("no 1, at once", await Tasks.Errors());
        Assert.Equal(1, await Tasks.Flows());
        Assert.Equal("cancelled", await Tasks.Cancels());
        Assert.Equal("c,b later", await Tasks.Closes());
    }
    [Fact] public async Task Running()
    {
        Assert.Equal(140 + 14 + 285, await Tasks.Fans());
        Assert.Equal(4, Tasks.Threads());
    }
    [Fact] public void Leaking() => Login("tok-123", "sesame-77");
    static void Login(string token, string word) => throw new InvalidOperationException("bad token tok-123 for " + word.Length);
    [Fact] public void Hanging() => Thread.Sleep(60_000);
    [Fact] public void Leaving() { Traps.Thrown(); Environment.Exit(3); }
}
