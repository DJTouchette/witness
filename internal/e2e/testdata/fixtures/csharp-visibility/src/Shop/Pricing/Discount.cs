namespace Shop.Pricing;

public static class Discount
{
    public static int Apply(int price) => Shop.Diagnostics.Fault.Active("Pricing/Discount.cs") ? -1 : price * 9 / 10;
}
