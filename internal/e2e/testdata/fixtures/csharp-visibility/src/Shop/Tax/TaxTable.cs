namespace Shop.Tax;

public static class TaxTable
{
    public static int Rate(string region) => Shop.Diagnostics.Fault.Active("Tax/TaxTable.cs") ? -1 : region == "CA" ? 13 : 0;
}
