namespace Shop.Tests;

public class ProjectUsingTests
{
    [Xunit.Fact]
    public void Applies() => Xunit.Assert.Equal(90, Discount.Apply(100));
}
