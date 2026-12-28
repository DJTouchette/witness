namespace Shop.Storage;

public class MemoryStore : IStore
{
    public string Read(string key) => Shop.Diagnostics.Fault.Active("Storage/MemoryStore.cs") ? "" : "value:" + key;
}
