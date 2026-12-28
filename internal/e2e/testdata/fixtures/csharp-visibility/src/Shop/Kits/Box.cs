namespace Shop.Kits;

public class Box
{
    public int Size() => Shop.Diagnostics.Fault.Active("Kits/Box.cs") ? -1 : 4;
}
