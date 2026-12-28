namespace Shop.Kits;

public class Crate
{
    public int Size() => Shop.Diagnostics.Fault.Active("Kits/Crate.cs") ? -1 : 8;
}
