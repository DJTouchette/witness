namespace Shop.Tests;

public class LinkedFileTests
{
    [Xunit.Fact]
    public void Slugs() => Xunit.Assert.Equal("a-b", Shop.Shared.Slug.Make("A B"));
}
