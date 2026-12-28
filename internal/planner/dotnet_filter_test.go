package planner

import (
	"strings"
	"testing"

	"github.com/djtouchette/witness/internal/selector"
)

func filterTree(project, extra string) map[string]string {
	return map[string]string{
		"Core/Core.csproj": `<Project Sdk="Microsoft.NET.Sdk"/>`,
		"Core/Price.cs":    "namespace Core; public class Price {}",
		"Core/Other.cs":    "namespace Core; public class Other {}",
		"T/T.csproj":       project,
		"T/PriceTests.cs":  "using Core; namespace T; public class PriceTests { [Fact] public void A() { new Price(); } }",
		"T/OtherTests.cs":  "using Core; namespace T; public class OtherTests { [Fact] public void A() { new Other(); } }",
		"T/Extra.cs":       extra,
	}
}

const vstestProject = `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup><PackageReference Include="Microsoft.NET.Test.Sdk"/><PackageReference Include="xunit"/><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`

func TestDotnetFilterAndFallbacks(t *testing.T) {
	with := func(s string) string { return strings.Replace(vstestProject, "<ItemGroup>", s+"<ItemGroup>", 1) }
	cases := []struct {
		name, project, extra string
		files                map[string]string
		edit                 func(*selector.SelectResult)
		want                 string // "" means filtered
	}{
		{name: "affected class only", project: vstestProject},
		{name: "scanning test is kept", project: vstestProject, extra: "namespace T; public class ScanTests { [Fact] void A() { typeof(X).Assembly.GetTypes(); } }"},
		{name: "no VSTest SDK", project: strings.Replace(vstestProject, `<PackageReference Include="Microsoft.NET.Test.Sdk"/>`, "", 1), want: "may not run through VSTest"},
		{name: "platform runner", project: with("<PropertyGroup><UseMicrosoftTestingPlatformRunner>true</UseMicrosoftTestingPlatformRunner></PropertyGroup>"), want: "may not run through VSTest"},
		{name: "global.json runner", project: vstestProject, files: map[string]string{"global.json": `{"test": {"runner": "Microsoft.Testing.Platform"}}`}, want: "global.json"},
		{name: "ambient fixture", project: vstestProject, extra: "using Core; namespace T; [CollectionDefinition(\"db\")] public class Db { Price p; }", want: "runs for tests that do not name it"},
		{name: "renamed tests", project: vstestProject, extra: "using Core; namespace T; public class NamedTests { [TestCase(TestName = \"x\")] void A() { new Price(); } }", want: "renames tests"},
		{name: "reported gap", project: vstestProject, edit: func(r *selector.SelectResult) { r.Summary.NotIndexed = []string{"Core/Price.cs"} }, want: "not indexed"},
		{name: "unmapped", project: vstestProject, edit: func(r *selector.SelectResult) { r.Summary.Unmapped = []string{"Core/Price.cs"} }, want: "no selected test covers"},
		{name: "non-C# change", project: vstestProject, edit: func(r *selector.SelectResult) { r.ChangedFiles = append(r.ChangedFiles, "Core/Text.resx") }, want: "not indexed C#"},
		{name: "assembly attributes", project: vstestProject, files: map[string]string{"Core/Price.cs": "[assembly: X] namespace Core; public class Price {}"}, want: "assembly attributes"},
		{name: "global using", project: vstestProject, files: map[string]string{"Core/Price.cs": "global using Core; namespace Core; public class Price {}"}, want: "global usings"},
		{name: "untraceable", project: vstestProject, files: map[string]string{"Core/Scanned.cs": "namespace Core; public class Scanned {}"}, edit: func(r *selector.SelectResult) { r.ChangedFiles = append(r.ChangedFiles, "Core/Scanned.cs") }, want: "no test names Core/Scanned.cs"},
		{name: "deleted file", project: vstestProject, edit: func(r *selector.SelectResult) { r.ChangedFiles = append(r.ChangedFiles, "Core/Gone.cs") }, want: "not indexed C#"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := filterTree(c.project, c.extra)
			for k, v := range c.files {
				files[k] = v
			}
			result := &selector.SelectResult{ChangedFiles: []string{"Core/Price.cs"}}
			if c.edit != nil {
				c.edit(result)
			}
			p, err := Build(tree(t, files), result)
			if err != nil || len(p.Commands) != 1 {
				t.Fatalf("%+v %v", p, err)
			}
			cmd := p.Commands[0]
			if c.want != "" {
				if len(cmd.Argv) != 3 || !strings.Contains(cmd.Reason, c.want) || p.Coverage != "suites" {
					t.Errorf("want whole project because %q: %+v (%s)", c.want, cmd, p.Coverage)
				}
				return
			}
			if len(cmd.Argv) != 5 || p.Coverage != "selection" {
				t.Fatalf("not filtered: %+v (%s)", cmd, p.Coverage)
			}
			if f := cmd.Argv[4]; !strings.Contains(f, "T.PriceTests") || strings.Contains(f, "OtherTests") || strings.Contains(c.extra, "ScanTests") != strings.Contains(f, "ScanTests") {
				t.Errorf("filter = %s", f)
			}
			if got := WithoutFilter(cmd).Argv; len(got) != 3 {
				t.Errorf("WithoutFilter = %v", got)
			}
		})
	}
}

// A whole-repository plan is not a change, so nothing may narrow it.
func TestWholeRepositoryIsNeverFiltered(t *testing.T) {
	p, err := WholeRepository(tree(t, filterTree(vstestProject, "")))
	if err != nil || len(p.Commands) != 1 || len(p.Commands[0].Argv) != 3 {
		t.Fatalf("%+v %v", p, err)
	}
}
