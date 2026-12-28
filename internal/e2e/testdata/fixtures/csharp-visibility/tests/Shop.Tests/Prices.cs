namespace Shop.Tests;

// A helper whose name gives nothing away: it holds no tests.
public static class Prices
{
    public static int Sale() => Discount.Apply(200);
}
