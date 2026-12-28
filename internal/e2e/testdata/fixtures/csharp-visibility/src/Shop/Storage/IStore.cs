namespace Shop.Storage;

public interface IStore
{
    string Read(string key);
}
