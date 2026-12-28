using Shop.Handlers;

namespace Kits.Tests;

public class ScannedHandlerTests
{
    [Xunit.Fact]
    public void Refunds() => Xunit.Assert.Equal("refund", HandlerRegistry.Run("Refund"));

    [Xunit.Fact]
    public void Cancels() => Xunit.Assert.Equal("cancel", HandlerRegistry.Run("Cancel"));
}
