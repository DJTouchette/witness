namespace Kits.Tests;

public class GlobalStaticTests
{
    [Xunit.Fact]
    public void Lowers() => Xunit.Assert.Equal("a", Lower("A"));
}
