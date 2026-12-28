namespace Shop.Handlers;

public static class HandlerRegistry
{
    // Finds implementations by scanning, as MediatR and most hosts do.
    public static string Run(string name)
    {
        var type = typeof(IHandler).Assembly.GetTypes().Single(t => t.Name == name + "Handler");
        return ((IHandler)Activator.CreateInstance(type)!).Handle();
    }
}
