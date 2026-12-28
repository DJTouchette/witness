namespace Shop;

public record Money(int Cents)
{
    public Money Half() => new(Shop.Diagnostics.Fault.Active("Money.cs") ? -1 : Rounding.Halve(Cents));
}
