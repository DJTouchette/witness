package planner

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDotnetImportedReferences(t *testing.T) {
	files := map[string]string{
		"src/Core/Core.csproj":           `<Project Sdk="Microsoft.NET.Sdk"/>`,
		"tests/Direct/Direct.csproj":     `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup><ItemGroup><ProjectReference Include="../../src/Core/Core.csproj"/></ItemGroup></Project>`,
		"tests/Imported/Imported.csproj": `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup><Import Project="Refs.props"/></Project>`,
		"tests/Imported/Refs.props":      `<Project><ItemGroup><ProjectReference Include="../../src/Core/Core.csproj"/></ItemGroup></Project>`,
	}
	p, err := Build(tree(t, files), selection("src/Core/Core.cs"))
	if err != nil || p.Status != "ready" || len(p.Commands) != 2 {
		t.Fatalf("imported target lost: %+v %v", p, err)
	}
}
func TestDotnetUnresolvableImportsRefuseCompleteness(t *testing.T) {
	for _, imp := range []string{`<Import Project="missing.props"/>`, `<Import Project="$(Unknown)/Refs.props"/>`, `<Import Project="cycle.props"/>`, `<Import Project="missing.props" Condition="'$(Unresolved)' == 'true'"/>`} {
		files := map[string]string{
			"Core/Core.csproj":   `<Project/>`,
			"Tests/Tests.csproj": `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup><ItemGroup><ProjectReference Include="../Core/Core.csproj"/></ItemGroup>` + imp + `</Project>`,
			"Tests/cycle.props":  `<Project><Import Project="cycle.props"/></Project>`,
		}
		p, err := Build(tree(t, files), selection("Core/a.cs"))
		if err == nil || p.Status != "incomplete" || len(p.Diagnostics) == 0 {
			t.Errorf("%s: %+v %v", imp, p, err)
		}
	}
}
func TestDotnetDirectoryBuildAndGlobImports(t *testing.T) {
	files := map[string]string{
		"Core/Core.csproj":              `<Project/>`,
		"tests/Directory.Build.props":   `<Project><PropertyGroup><IsTestProject>true</IsTestProject><CorePath>../../Core/Core.csproj</CorePath></PropertyGroup></Project>`,
		"tests/Directory.Build.targets": `<Project><Import Project="refs/*.props"/></Project>`,
		"tests/refs/core.props":         `<Project><ItemGroup Condition="'$(Configuration)' == 'Release'"><ProjectReference Include="$(CorePath)"/></ItemGroup></Project>`,
		"tests/check/Checks.csproj":     `<Project Sdk="Microsoft.NET.Sdk"/>`,
	}
	p, err := Build(tree(t, files), selection("Core/a.cs"))
	if err != nil || len(p.Commands) != 1 || !strings.Contains(p.Commands[0].Argv[2], "Checks.csproj") {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestDotnetConservativeConditionAndPropertyCases(t *testing.T) {
	cases := []struct {
		name, body string
		ready      bool
	}{
		{"condition union", `<ItemGroup Condition="'$(Configuration)' == 'Release'"><ProjectReference Include="../Core/Core.csproj"/></ItemGroup>`, true},
		{"properties before items", `<ItemGroup><ProjectReference Include="$(CorePath)"/></ItemGroup><PropertyGroup><CorePath>../Core/Core.csproj</CorePath></PropertyGroup>`, true},
		{"conditional property", `<PropertyGroup><CorePath>../Core/Core.csproj</CorePath></PropertyGroup><PropertyGroup Condition="'$(Mode)' == 'Other'"><CorePath>../Other/Other.csproj</CorePath></PropertyGroup><ItemGroup><ProjectReference Include="$(CorePath)"/></ItemGroup>`, false},
		{"choose property", `<Choose><When Condition="'$(Mode)' == 'Other'"><PropertyGroup><CorePath>../Core/Core.csproj</CorePath></PropertyGroup></When></Choose><ItemGroup><ProjectReference Include="$(CorePath)"/></ItemGroup>`, false},
		{"case mismatch", `<ItemGroup><ProjectReference Include="../core/core.csproj"/></ItemGroup>`, false},
		{"target mutation", `<Target Name="AddReferences"><ItemGroup><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Target>`, false},
		{"directory property", `<Import Project="$(MSBuildThisFileDirectory)../shared/refs.props"/>`, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{"Core/Core.csproj": `<Project/>`, "Tests/Tests.csproj": `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup>` + c.body + `</Project>`, "shared/refs.props": `<Project><ItemGroup><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`}
			p, err := Build(tree(t, files), selection("Core/a.cs"))
			if c.ready {
				if err != nil || len(p.Commands) != 1 {
					t.Fatalf("%+v %v", p, err)
				}
			} else if err == nil || p.Status != "incomplete" {
				t.Fatalf("%+v %v", p, err)
			}
		})
	}
}

func TestDotnetInRepositoryAliasReference(t *testing.T) {
	root := tree(t, map[string]string{"Core/Core.csproj": `<Project/>`, "Tests/Tests.csproj": `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup><ItemGroup><ProjectReference Include="../Alias/Core.csproj"/></ItemGroup></Project>`})
	if err := os.Symlink(filepath.Join(root, "Core"), filepath.Join(root, "Alias")); err != nil {
		t.Skip(err)
	}
	p, err := Build(root, selection("Core/a.cs"))
	if err != nil || len(p.Commands) != 1 {
		t.Fatalf("alias lost reverse edge: %+v %v", p, err)
	}
}

// Every framework that marks a test project must be recognized: an unknown one
// was silently dropped from a plan still reported as ready.
func TestDotnetRecognizesTestFrameworks(t *testing.T) {
	for _, pkg := range []string{"xunit", "xunit.v3", "NUnit", "MSTest", "MSTest.TestFramework", "TUnit", "Microsoft.NET.Test.Sdk"} {
		p, err := Build(tree(t, map[string]string{
			"Core/Core.csproj":     `<Project Sdk="Microsoft.NET.Sdk"/>`,
			"Checks/Checks.csproj": `<Project Sdk="Microsoft.NET.Sdk"><ItemGroup><PackageReference Include="` + pkg + `"/><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`,
		}), selection("Core/a.cs"))
		if err != nil || p.Status != "ready" || len(p.Commands) != 1 {
			t.Errorf("%s: %+v %v", pkg, p, err)
		}
	}
	p, err := Build(tree(t, map[string]string{
		"Core/Core.csproj":     `<Project Sdk="Microsoft.NET.Sdk"/>`,
		"Checks/Checks.csproj": `<Project Sdk="MSTest.Sdk/3.6.4"><ItemGroup><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`,
	}), selection("Core/a.cs"))
	if err != nil || len(p.Commands) != 1 {
		t.Errorf("MSTest.Sdk: %+v %v", p, err)
	}
}

func TestDotnetUnrecognizedTestProjectIsNotReady(t *testing.T) {
	for name, want := range map[string]string{"Shop.Tests": "incomplete", "Shop.UnitTests": "incomplete", "Shop.Tests.Common": "ready"} {
		files := map[string]string{
			"Core/Core.csproj":          `<Project Sdk="Microsoft.NET.Sdk"/>`,
			"Known/Known.csproj":        `<Project><ItemGroup><PackageReference Include="xunit"/><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`,
			"Other/" + name + ".csproj": `<Project><ItemGroup><PackageReference Include="HomeGrown.Testing"/><ProjectReference Include="../Core/Core.csproj"/></ItemGroup></Project>`,
		}
		p, _ := Build(tree(t, files), selection("Core/a.cs"))
		if p.Status != want || len(p.Commands) != 1 {
			t.Errorf("%s: %+v", name, p)
		}
		files["Other/"+name+".csproj"] = strings.Replace(files["Other/"+name+".csproj"], "<ItemGroup>", "<PropertyGroup><IsTestProject>false</IsTestProject></PropertyGroup><ItemGroup>", 1)
		if p, _ := Build(tree(t, files), selection("Core/a.cs")); p.Status != "ready" {
			t.Errorf("%s with IsTestProject=false: %+v", name, p)
		}
	}
}

func TestDotnetLinkedSources(t *testing.T) {
	test := func(items string) string {
		return `<Project><PropertyGroup><IsTestProject>true</IsTestProject></PropertyGroup><ItemGroup>` + items + `</ItemGroup></Project>`
	}
	root := tree(t, map[string]string{
		"Lib/Lib.csproj":           `<Project/>`,
		"LibTests/LibTests.csproj": test(`<ProjectReference Include="../Lib/Lib.csproj"/>`),
		"One/One.csproj":           test(`<Compile Include="..\Lib\Linked.cs;..\Lib\Other.cs"/>`),
		"Glob/Glob.csproj":         test(`<Compile Include="..\shared\**\*.cs"/>`),
		"Items/Items.csproj":       test(`<Import Project="..\shared\Shared.projitems"/>`),
		"shared/Shared.projitems":  `<Project><ItemGroup><Compile Include="$(MSBuildThisFileDirectory)Slug.cs"/></ItemGroup></Project>`,
		"Generated/Gen.csproj":     test(`<Compile Include="$(IntermediateOutputPath)x.cs"/><None Include="$(NuGetPackageRoot)y"/>`),
	})
	for file, want := range map[string][]string{
		"Lib/Linked.cs":       {"./LibTests/LibTests.csproj", "./One/One.csproj"},
		"Lib/Plain.cs":        {"./LibTests/LibTests.csproj"},
		"shared/Slug.cs":      {"./Glob/Glob.csproj", "./Items/Items.csproj"},
		"shared/deep/Tail.cs": {"./Glob/Glob.csproj"},
	} {
		p, err := Build(root, selection(file))
		var got []string
		for _, c := range p.Commands {
			got = append(got, c.Argv[2])
		}
		if err != nil || p.Status != "ready" || strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%s: %s %v, want %v (%v)", file, p.Status, got, want, err)
		}
	}
	p, err := Build(tree(t, map[string]string{"T/T.csproj": test(`<Compile Include="$(Elsewhere)/*.cs"/>`)}), selection("T/a.cs"))
	if err == nil || p.Status != "incomplete" {
		t.Errorf("unresolved link: %+v %v", p, err)
	}
}
