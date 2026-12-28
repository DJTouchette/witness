namespace Shop.Text;

public static class Shouting
{
    public static string Shout(this string value) => Shop.Diagnostics.Fault.Active("Text/Shouting.cs") ? "" : value.ToUpperInvariant();
}
