namespace Shop.Tests;

public class UnrelatedTests
{
    // Mentions Money, TaxTable and OrderTotals only in prose.
    [Xunit.Fact]
    public void Text() => Xunit.Assert.Contains("Money", "Money TaxTable.Rate Slug");
}
