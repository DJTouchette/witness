namespace Shop.Tests;

public class EnclosingNamespaceTests
{
    [Xunit.Fact]
    public void Halves() => Xunit.Assert.Equal(3, new Money(5).Half().Cents);
}
