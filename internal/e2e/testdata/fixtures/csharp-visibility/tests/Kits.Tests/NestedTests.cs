namespace Kits.Tests;

public class NestedTests
{
    public class WhenPacked
    {
        [Xunit.Fact]
        public void Sizes() => Xunit.Assert.Equal(8, new Kit.Crate().Size());
    }
}
