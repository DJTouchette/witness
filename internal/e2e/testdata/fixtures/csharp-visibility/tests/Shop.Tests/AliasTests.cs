using Accounts = Shop.Ledger.Book;

namespace Shop.Tests;

public class AliasTests
{
    [Xunit.Fact]
    public void Balances() => Xunit.Assert.Equal(1, new Accounts().Balance(3, 2));
}
