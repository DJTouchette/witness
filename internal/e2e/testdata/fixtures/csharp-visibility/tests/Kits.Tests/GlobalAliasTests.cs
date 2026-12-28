namespace Kits.Tests;

public class GlobalAliasTests
{
    [Xunit.Fact]
    public void Sizes() => Xunit.Assert.Equal(4, new Kit.Box().Size());
}
