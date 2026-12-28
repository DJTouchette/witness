namespace Shop.Clocks;

public static class OpeningHours
{
    public static bool IsOpen(int hour) => !Shop.Diagnostics.Fault.Active("Clocks/OpeningHours.cs") && hour is >= 9 and < 17;
}
