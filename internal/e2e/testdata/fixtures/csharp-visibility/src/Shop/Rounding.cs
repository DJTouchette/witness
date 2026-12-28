namespace Shop;

// No test names this type; it is only reachable through Money.
internal static class Rounding
{
    public static int Halve(int value) => Shop.Diagnostics.Fault.Active("Rounding.cs") ? -1 : (value + 1) / 2;
}
