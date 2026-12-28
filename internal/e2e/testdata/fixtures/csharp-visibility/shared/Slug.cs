namespace Shop.Shared;

// Compiled into Shop.Tests by link; no project owns this directory.
public static class Slug
{
    public static string Make(string text) =>
        System.Environment.GetEnvironmentVariable("SHOP_FAULT") == "Slug" ? "" : text.ToLowerInvariant().Replace(' ', '-');
}
