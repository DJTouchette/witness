using static Shop.Clocks.OpeningHours;

namespace Shop.Tests;

public class StaticUsingTests
{
    [Xunit.Fact]
    public void Opens() => Xunit.Assert.True(IsOpen(9));
}
