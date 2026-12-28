namespace Shop.Tests;

public class QualifiedNameTests
{
    [Xunit.Fact]
    public void Sums() => Xunit.Assert.Equal(6, Shop.Orders.OrderTotals.Sum(1, 2, 3));
}
