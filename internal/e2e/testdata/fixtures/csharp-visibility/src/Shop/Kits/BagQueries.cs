namespace Shop.Kits;

// `from x in bag select x` calls this without spelling its name.
public static class BagQueries
{
    public static int Select(this Bag bag, Func<int, int> pick) => Shop.Diagnostics.Fault.Active("Kits/BagQueries.cs") ? -1 : pick(bag.Count);
}
