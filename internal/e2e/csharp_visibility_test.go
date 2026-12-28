package e2e

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// csharpDependents maps each source file of the csharp-visibility fixture to
// the test files that fail when it is broken. TestCSharpSelectionAgainstDotnet
// checks this table against the real compiler and test runner, so it is
// observed behaviour rather than an opinion about what selection should do.
var csharpDependents = map[string][]string{
	"src/Shop/Money.cs":               {"EnclosingNamespaceTests"},
	"src/Shop/Rounding.cs":            {"EnclosingNamespaceTests"},
	"src/Shop/Pricing/Discount.cs":    {"HelperTests", "ProjectUsingTests"},
	"src/Shop/Tax/TaxTable.cs":        {"GlobalUsingTests", "InterpolationTests"},
	"src/Shop/Orders/OrderTotals.cs":  {"QualifiedNameTests"},
	"src/Shop/Text/Shouting.cs":       {"ExtensionMethodTests"},
	"src/Shop/Clocks/OpeningHours.cs": {"StaticUsingTests"},
	"src/Shop/Ledger/Book.cs":         {"AliasTests"},
	"src/Shop/Storage/MemoryStore.cs": {"MemoryStoreContract"},
	"shared/Slug.cs":                  {"LinkedFileTests"},
}

// csharpRuntimeDependents continues the table with files whose ranked selection
// is not exact: used through project-wide directives or found at run time. The
// planned commands must still run every test listed.
var csharpRuntimeDependents = map[string][]string{
	"src/Shop/Text/Casing.cs":            {"GlobalStaticTests"},
	"src/Shop/Text/Repeating.cs":         {"MethodGroupTests"},
	"src/Shop/Kits/Box.cs":               {"GlobalAliasTests"},
	"src/Shop/Kits/Crate.cs":             {"NestedTests"},
	"src/Shop/Kits/BagQueries.cs":        {"QueryTests"},
	"src/Shop/Handlers/RefundHandler.cs": {"RefundHandlerTests", "ScannedHandlerTests"},
	"src/Shop/Handlers/CancelHandler.cs": {"ScannedHandlerTests"},
}

// Exact on purpose: a missing test is a false green, and an extra one (the
// unrelated Billing.Money, prose mentioning a type) means names are being
// matched without regard to what the file can see.
func TestCSharpSelectionFollowsNameVisibility(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	for file, classes := range csharpDependents {
		t.Run(file, func(t *testing.T) {
			var got struct {
				Tests []struct{ Path string }
			}
			res := r.run(t, "select", "--format", "json", file)
			if err := json.Unmarshal([]byte(res.stdout), &got); err != nil {
				t.Fatalf("%v\n%s\n%s", err, res.stdout, res.stderr)
			}
			paths := []string{}
			for _, x := range got.Tests {
				paths = append(paths, x.Path)
			}
			slices.Sort(paths)
			want := []string{}
			for _, c := range classes {
				want = append(want, "tests/Shop.Tests/"+c+".cs")
			}
			if !slices.Equal(paths, want) {
				t.Errorf("selected %v, want %v", paths, want)
			}
		})
	}
}

// A changed helper must select the tests using it, not itself: it holds nothing
// a runner can collect, and listing it would count as coverage.
func TestCSharpHelperIsNotItsOwnTest(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	got := strings.TrimSpace(r.run(t, "select", "--format", "paths", "tests/Shop.Tests/Prices.cs").stdout)
	if got != "tests/Shop.Tests/HelperTests.cs" {
		t.Errorf("selected %q, want the helper's one user", got)
	}
}

type plannedCommand struct {
	Argv   []string
	Reason string
}

func (r *repo) plan(t *testing.T, args ...string) []plannedCommand {
	t.Helper()
	var p struct {
		Status, Coverage string
		Commands         []plannedCommand
	}
	res := r.run(t, append([]string{"select", "--format", "plan"}, args...)...)
	if err := json.Unmarshal([]byte(res.stdout), &p); err != nil || p.Status != "ready" {
		t.Fatalf("status %q: %v\n%s\n%s", p.Status, err, res.stdout, res.stderr)
	}
	filtered := false
	for _, c := range p.Commands {
		filtered = filtered || len(c.Argv) == 5
	}
	if want := map[bool]string{true: "selection", false: "suites"}[filtered]; p.Coverage != want {
		t.Errorf("coverage = %q, want %q", p.Coverage, want)
	}
	return p.Commands
}

func filterFor(t *testing.T, cmds []plannedCommand, project string) (filter, reason string) {
	t.Helper()
	for _, c := range cmds {
		if strings.Contains(c.Argv[2], project) {
			if len(c.Argv) == 5 && c.Argv[3] == "--filter" {
				return c.Argv[4], c.Reason
			}
			return "", c.Reason
		}
	}
	t.Fatalf("no command for %s in %v", project, cmds)
	return "", ""
}

func TestCSharpPlanFiltersToAffectedClasses(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	filter, _ := filterFor(t, r.plan(t, "src/Shop/Tax/TaxTable.cs"), "Shop.Tests")
	if want := "FullyQualifiedName~Shop.Tests.GlobalUsingTests|FullyQualifiedName~Shop.Tests.InterpolationTests"; filter != want {
		t.Errorf("filter = %q, want %q", filter, want)
	}
	// The scanning test runs although nothing connects it to the handler.
	filter, _ = filterFor(t, r.plan(t, "src/Shop/Handlers/RefundHandler.cs"), "Kits.Tests")
	for _, want := range []string{"Kits.Tests.RefundHandlerTests", "Kits.Tests.ScannedHandlerTests"} {
		if !strings.Contains(filter, want) {
			t.Errorf("filter %q lacks %s", filter, want)
		}
	}
	if strings.Contains(filter, "IdleTests") {
		t.Errorf("filter %q runs an unrelated class", filter)
	}
}

func TestCSharpPlanRunsWholeProjectWhenUnsure(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	r.write(t, "src/Shop/Properties/Marks.cs", "[assembly: System.CLSCompliant(false)]\n")
	r.git(t, "add", "-A")
	r.git(t, "commit", "-q", "-m", "assembly attributes")
	for file, reason := range map[string]string{
		"src/Shop/Handlers/CancelHandler.cs": "no selected test covers",
		"src/Shop/Shop.csproj":               "is not indexed C#",
		"src/Shop/Properties/Marks.cs":       "no selected test covers",
	} {
		if filter, why := filterFor(t, r.plan(t, file), "Kits.Tests"); filter != "" || !strings.Contains(why, reason) {
			t.Errorf("%s: filter %q, reason %q; want whole project because %q", file, filter, why, reason)
		}
	}
	if filter, _ := filterFor(t, r.plan(t, "tests/Kits.Tests/GlobalUsings.cs"), "Kits.Tests"); filter != "" {
		t.Errorf("global usings: filter %q, want whole project", filter)
	}
	// One untraceable file in a change widens it all.
	if filter, _ := filterFor(t, r.plan(t, "src/Shop/Tax/TaxTable.cs", "src/Shop/Handlers/CancelHandler.cs"), "Shop.Tests"); filter != "" {
		t.Errorf("mixed change: filter %q, want whole project", filter)
	}
}

// dotnet takes one --filter; the caller's must not collide with witness's.
func TestCSharpCallerFilterReplacesPlannedOne(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	res := r.run(t, "select", "--format", "exec", "src/Shop/Tax/TaxTable.cs", "--", "--filter", "Category=Unit")
	if strings.Contains(res.stdout, "FullyQualifiedName") || !strings.Contains(res.stdout, "--filter Category=Unit") {
		t.Errorf("commands = %s%s", res.stdout, res.stderr)
	}
}

func TestCSharpLinkedSourcePlansItsConsumers(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	res := r.run(t, "select", "--format", "exec", "shared/Slug.cs")
	if got := strings.TrimSpace(res.stdout); got != "dotnet test ./tests/Shop.Tests/Shop.Tests.csproj --filter 'FullyQualifiedName~Shop.Tests.LinkedFileTests'" {
		t.Errorf("commands = %q\n%s", got, res.stderr)
	}
}

// Opt-in: builds the fixture once, then breaks one source file at a time. Each
// time it runs every test, then exactly what witness plans, and requires both to
// report the same failures: a filter may skip tests, never a failing one. Needs
// an SDK and NuGet access.
//
//	WITNESS_DOTNET=$(which dotnet) go test ./internal/e2e -run AgainstDotnet
func TestCSharpSelectionAgainstDotnet(t *testing.T) {
	tool := os.Getenv("WITNESS_DOTNET")
	if tool == "" {
		t.Skip("set WITNESS_DOTNET to an SDK binary to check selection against real test runs")
	}
	r := newRepo(t, "csharp-visibility")
	failed := regexp.MustCompile(`(?m)^\s*Failed \w+\.Tests\.(\w+)[.+]`)
	total := regexp.MustCompile(`Total:\s*(\d+)`)
	run := func(t *testing.T, fault string, args ...string) (failures []string, count int) {
		t.Helper()
		cmd := exec.Command(tool, args...)
		cmd.Dir = r.root
		cmd.Env = append(os.Environ(), "SHOP_FAULT="+fault)
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		m := total.FindSubmatch(out)
		if m == nil {
			t.Fatalf("%v ran no tests\n%s", args, out)
		}
		count, _ = strconv.Atoi(string(m[1]))
		for _, m := range failed.FindAllStringSubmatch(string(out), -1) {
			if !slices.Contains(failures, m[1]) {
				failures = append(failures, m[1])
			}
		}
		return failures, count
	}
	projects := []string{"tests/Shop.Tests", "tests/Kits.Tests", "tests/Billing.Tests"}
	for _, p := range projects {
		if failures, _ := run(t, "", "test", p); len(failures) > 0 {
			t.Fatalf("unbroken fixture must pass: %v", failures)
		}
	}
	table := maps.Clone(csharpDependents)
	maps.Copy(table, csharpRuntimeDependents)
	plans := map[string][]plannedCommand{} // the harness changes directory, so not in parallel
	for file := range table {
		plans[file] = r.plan(t, file)
	}
	for file, want := range table {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			fault := strings.TrimPrefix(file, "src/Shop/")
			if file == "shared/Slug.cs" {
				fault = "Slug"
			}
			var all, planned []string
			everything, chosen := 0, 0
			for _, p := range projects {
				f, n := run(t, fault, "test", p, "--no-build")
				all, everything = append(all, f...), everything+n
			}
			for _, c := range plans[file] {
				f, n := run(t, fault, append(slices.Clone(c.Argv[1:]), "--no-build")...)
				planned, chosen = append(planned, f...), chosen+n
			}
			slices.Sort(all)
			slices.Sort(planned)
			if !slices.Equal(all, want) {
				t.Errorf("breaking it fails %v, table says %v", all, want)
			}
			if !slices.Equal(planned, all) {
				t.Errorf("planned commands catch %v of %v", planned, all)
			}
			t.Logf("ran %d of %d tests", chosen, everything)
		})
	}
}
