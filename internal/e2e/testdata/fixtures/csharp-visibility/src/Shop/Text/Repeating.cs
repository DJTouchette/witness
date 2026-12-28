namespace Shop.Text;

public static class Repeating
{
    public static string Twice(this string value) => Shop.Diagnostics.Fault.Active("Text/Repeating.cs") ? "" : value + value;
}
