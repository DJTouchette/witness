using Shop.Kits;

namespace Kits.Tests;

public class QueryTests
{
    [Xunit.Fact]
    public void Selects() => Xunit.Assert.Equal(3, from count in new Bag() select count + 1);
}
