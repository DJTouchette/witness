namespace Shop.Handlers;

public class RefundHandler : IHandler
{
    public string Handle() => Shop.Diagnostics.Fault.Active("Handlers/RefundHandler.cs") ? "" : "refund";
}
