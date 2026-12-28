using Shop.Storage;

namespace Shop.Tests;

// Runs inherited tests: no attribute of its own.
public class MemoryStoreContract : StoreContract
{
    protected override IStore Create() => new MemoryStore();
}
