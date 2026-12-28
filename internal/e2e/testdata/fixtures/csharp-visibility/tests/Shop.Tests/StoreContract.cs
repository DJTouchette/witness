using Shop.Storage;
using Xunit;

namespace Shop.Tests;

public abstract class StoreContract
{
    protected abstract IStore Create();

    [Fact]
    public void Reads() => Assert.Equal("value:k", Create().Read("k"));
}
