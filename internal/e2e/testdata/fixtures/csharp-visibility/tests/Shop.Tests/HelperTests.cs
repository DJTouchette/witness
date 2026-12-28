namespace Shop.Tests;

public class HelperTests
{
    [Xunit.Fact]
    public void Sells() => Xunit.Assert.Equal(180, Prices.Sale());
}
