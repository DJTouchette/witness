using Shop.Text;

namespace Shop.Tests;

public class ExtensionMethodTests
{
    [Xunit.Fact]
    public void Shouts() => Xunit.Assert.Equal("HEY", "hey".Shout());
}
