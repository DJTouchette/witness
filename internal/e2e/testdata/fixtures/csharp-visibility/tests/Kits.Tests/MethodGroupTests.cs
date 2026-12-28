using Shop.Text;

namespace Kits.Tests;

public class MethodGroupTests
{
    [Xunit.Fact]
    public void Repeats()
    {
        Func<string> twice = "a".Twice;
        Xunit.Assert.Equal("aa", twice());
    }
}
