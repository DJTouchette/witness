package csharp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func load(t *testing.T, files map[string]string) *Graph {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	g, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// Each case asks whether A.cs refers to the file declaring N.Target.
func TestReferences(t *testing.T) {
	const target = "namespace N;\npublic class Target {}\npublic static class Ext { public static T Go<T>(this T x) => x; }\npublic class MarkAttribute : System.Attribute {}\npublic delegate int Fold<T>(T a);\n"
	cases := []struct {
		name, src string
		want      bool
	}{
		{"same namespace", "namespace N; class A { Target t; }", true},
		{"enclosing namespace", "namespace N.Deep.Er; class A { Target t; }", true},
		{"nested namespace blocks", "namespace N { namespace X { class A { Target t; } } }", true},
		{"using", "using N;\nclass A { Target t; }", true},
		{"qualified", "class A { N.Target t; }", true},
		{"global alias", "class A { global::N.Target t; }", true},
		{"alias", "using T = N.Target;\nclass A { T t; }", true},
		{"generic argument", "using N;\nclass A { List<Target> t; }", true},
		{"attribute short name", "using N;\n[Mark] class A {}", true},
		{"second attribute", "using N;\n[Serializable, Mark(1)] class A {}", true},
		{"extension method", "using N;\nclass A { int B() => 1.Go(); }", true},
		{"extension with type argument", "using N;\nclass A { int B() => 1.Go<int>(); }", true},
		{"delegate", "using N;\nclass A { Fold<int> f; }", true},
		{"interpolation hole", "using N;\nclass A { string s = $\"x {{no}} {new Target()}\"; }", true},
		{"raw interpolation hole", "using N;\nclass A { string s = $$\"\"\"{no} {{new Target()}}\"\"\"; }", true},
		{"after verbatim string", "using N;\nclass A { string s = @\"\\\"; Target t; }", true},
		{"after char literal", "using N;\nclass A { char c = '\"'; Target t; }", true},
		{"using statement is no directive", "using N;\nclass A { void B() { using (var x = new Target()) {} } }", true},

		{"no directive", "namespace M; class A { Target t; }", false},
		{"sibling namespace", "namespace NN; class A { Target t; }", false},
		{"unused using", "using N;\nclass A {}", false},
		{"line comment", "using N;\n// Target\nclass A {}", false},
		{"block comment", "using N;\n/* Target */ class A {}", false},
		{"string", "using N;\nclass A { string s = \"Target\"; }", false},
		{"raw string", "using N;\nclass A { string s = \"\"\"\n \"Target\" \n\"\"\"; }", false},
		{"escaped brace", "using N;\nclass A { string s = $\"{{Target}}\"; }", false},
		{"preprocessor", "using N;\n#region Target\nclass A {}\n#endregion", false},
		{"member of the same name", "using N;\nclass A { int B(X x) => x.Target; }", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			g := load(t, map[string]string{"A.cs": c.src, "Target.cs": target})
			if got := slices.Contains(g.ReferencedBy("Target.cs"), "A.cs"); got != c.want {
				t.Errorf("referenced = %v, want %v", got, c.want)
			}
		})
	}
}

func TestProjectsLimitReferences(t *testing.T) {
	proj := func(items string) string {
		return `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup>` + items + `</ItemGroup></Project>`
	}
	use := "class A { Program p; }"
	g := load(t, map[string]string{
		"One/One.csproj": proj(""), "One/Program.cs": "System.Console.WriteLine();",
		"Two/Two.csproj": proj(""), "Two/Program.cs": "System.Console.WriteLine();",
		"Mid/Mid.csproj":                proj(`<ProjectReference Include="..\One\One.csproj" />`),
		"Transitive/T.csproj":           proj(`<ProjectReference Include="..\Mid\Mid.csproj" />`),
		"Transitive/A.cs":               use,
		"Commented/C.csproj":            proj(`<!-- <ProjectReference Include="..\One\One.csproj" /> -->`),
		"Commented/A.cs":                use,
		"Dynamic/D.csproj":              proj(`<ProjectReference Include="$(Somewhere)\One.csproj" />`),
		"Dynamic/A.cs":                  use,
		"Shared/Directory.Build.props":  proj(`<ProjectReference Include="..\..\Two\Two.csproj" />`),
		"Shared/Inherits/I.csproj":      proj(""),
		"Shared/Inherits/A.cs":          use,
		"One/bin/Debug/net8.0/Stale.cs": use,
	})
	one := []string{"Dynamic/A.cs", "Shared/Inherits/A.cs", "Transitive/A.cs"}
	if got := g.ReferencedBy("One/Program.cs"); !slices.Equal(got, one) {
		t.Errorf("One: %v, want %v", got, one)
	}
	two := []string{"Dynamic/A.cs", "Shared/Inherits/A.cs"}
	if got := g.ReferencedBy("Two/Program.cs"); !slices.Equal(got, two) {
		t.Errorf("Two: %v, want %v", got, two)
	}
}

func TestImplicitUsingsNeedNoDirective(t *testing.T) {
	g := load(t, map[string]string{
		"Setup.cs": "namespace Microsoft.Extensions.DependencyInjection; public static class S { public static void AddShop(this object s) {} }",
		"A.cs":     "namespace X; class A { void B(object s) => s.AddShop(); }",
	})
	if got := g.ReferencedBy("Setup.cs"); !slices.Equal(got, []string{"A.cs"}) {
		t.Errorf("got %v", got)
	}
}

func TestRazorReferences(t *testing.T) {
	g := load(t, map[string]string{
		"Models/Order.cs":         "namespace Shop.Models; public class Order {}",
		"Pages/_Imports.razor":    "@using Shop.Models",
		"Pages/List.razor":        "<p>It's a list</p>\n@code { Order o; }",
		"Pages/Home.razor":        "<List />",
		"Pages/Index.cshtml":      "<p/>",
		"Pages/Index.cshtml.cs":   "namespace P; class IndexModel {}",
		"Tests/IndexModelTest.cs": "using P; class T { IndexModel m; }",
	})
	if got := g.ReferencedBy("Models/Order.cs"); !slices.Contains(got, "Pages/List.razor") {
		t.Errorf("Order: %v", got)
	}
	if got := g.ReferencedBy("Pages/List.razor"); !slices.Contains(got, "Pages/Home.razor") {
		t.Errorf("List: %v", got)
	}
	if got := g.ReferencedBy("Pages/Index.cshtml"); !slices.Contains(got, "Pages/Index.cshtml.cs") {
		t.Errorf("Index: %v", got)
	}
}

func TestLacksTests(t *testing.T) {
	g := load(t, map[string]string{
		"Fact.cs":     "class A { [Fact] void B() {} }",
		"Full.cs":     "class A2 { [Xunit.FactAttribute] void B() {} }",
		"Own.cs":      "class SlowAttribute : FactAttribute {}",
		"UsesOwn.cs":  "class A3 { [Slow] void B() {} }",
		"Base.cs":     "abstract class Contract<T> { [Test] public void B() {} }",
		"Derived.cs":  "class Impl : Contract<int> {}",
		"Derived2.cs": "class Impl2 : Impl {}",
		"Helper.cs":   "[Obsolete] class Builder { int[] a; int B() => a[Test]; }",
	})
	for f, want := range map[string]bool{"Fact.cs": false, "Full.cs": false, "UsesOwn.cs": false, "Base.cs": false,
		"Derived.cs": false, "Derived2.cs": false, "Helper.cs": true, "Own.cs": true, "missing.cs": false} {
		if got := g.LacksTests(f); got != want {
			t.Errorf("LacksTests(%s) = %v, want %v", f, got, want)
		}
	}
}

// Source being edited is routinely malformed; reading it must never panic.
func FuzzParse(f *testing.F) {
	for _, s := range []string{"class A<", "$\"{", "$$\"\"\"{{", "'\\", "[a(", "using X =", "namespace", "record", "delegate <>(", "(this", "@", "/*", "}}}"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		parse(s)
		parseRazor("a.razor", s)
	})
}
