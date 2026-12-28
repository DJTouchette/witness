using Shop.Handlers;

namespace Kits.Tests;

public class RefundHandlerTests
{
    [Xunit.Fact]
    public void Handles() => Xunit.Assert.Equal("refund", new RefundHandler().Handle());
}
