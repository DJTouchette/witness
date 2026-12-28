namespace Shop.Handlers;

public class CancelHandler : IHandler
{
    public string Handle() => Shop.Diagnostics.Fault.Active("Handlers/CancelHandler.cs") ? "" : "cancel";
}
