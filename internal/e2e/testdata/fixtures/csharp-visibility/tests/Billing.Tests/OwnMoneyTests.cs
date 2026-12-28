using Xunit;

namespace Billing.Tests;

// Same short name as Shop.Money, in a project that cannot see it.
public record Money(int Cents);

public class OwnMoneyTests
{
    [Fact]
    public void Keeps() => Assert.Equal(1, new Money(1).Cents);
}
