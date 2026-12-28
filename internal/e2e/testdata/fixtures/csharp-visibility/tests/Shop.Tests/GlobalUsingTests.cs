namespace Shop.Tests;

public class GlobalUsingTests
{
    [Xunit.Fact]
    public void Rates() => Xunit.Assert.Equal(13, TaxTable.Rate("CA"));
}
