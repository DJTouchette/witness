namespace Shop.Text;

public static class Casing
{
    public static string Lower(string value) => Shop.Diagnostics.Fault.Active("Text/Casing.cs") ? "" : value.ToLowerInvariant();
}
