namespace Shop.Diagnostics;

// Lets the ground-truth test break one source file at a time without rebuilding.
public static class Fault
{
    public static bool Active(string file) =>
        System.Environment.GetEnvironmentVariable("SHOP_FAULT") == file;
}
