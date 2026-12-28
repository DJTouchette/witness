namespace Shop.Orders;

public static class OrderTotals
{
    public static int Sum(params int[] lines) => Shop.Diagnostics.Fault.Active("Orders/OrderTotals.cs") ? -1 : lines.Sum();
}
