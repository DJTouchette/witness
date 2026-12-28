namespace Shop.Tests;

public class InterpolationTests
{
    [Xunit.Fact]
    public void Formats() => Xunit.Assert.Equal("t:13", $"t:{TaxTable.Rate("CA")}");
}
