package e2e

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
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

func TestCSharpLinkedSourcePlansItsConsumers(t *testing.T) {
	r := newRepo(t, "csharp-visibility")
	res := r.run(t, "select", "--format", "exec", "shared/Slug.cs")
	if got := strings.TrimSpace(res.stdout); got != "dotnet test ./tests/Shop.Tests/Shop.Tests.csproj" {
		t.Errorf("commands = %q\n%s", got, res.stderr)
	}
}

// Opt-in: builds the fixture once, then breaks one source file at a time and
// records which test classes really fail. Needs an SDK and NuGet access.
//
//	WITNESS_DOTNET=$(which dotnet) go test ./internal/e2e -run AgainstDotnet
func TestCSharpSelectionAgainstDotnet(t *testing.T) {
	tool := os.Getenv("WITNESS_DOTNET")
	if tool == "" {
		t.Skip("set WITNESS_DOTNET to an SDK binary to check the table against real test runs")
	}
	r := newRepo(t, "csharp-visibility")
	dotnet := func(t *testing.T, fault string, args ...string) (string, error) {
		cmd := exec.Command(tool, args...)
		cmd.Dir = r.root
		cmd.Env = append(os.Environ(), "SHOP_FAULT="+fault)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	projects := []string{"tests/Shop.Tests", "tests/Billing.Tests"}
	for _, p := range projects {
		if out, err := dotnet(t, "", "test", p); err != nil {
			t.Fatalf("unbroken fixture must pass: %v\n%s", err, out)
		}
	}
	failed := regexp.MustCompile(`(?m)^\s*Failed \w+\.Tests\.(\w+)\.`)
	for file, want := range csharpDependents {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			fault := strings.TrimPrefix(file, "src/Shop/")
			if file == "shared/Slug.cs" {
				fault = "Slug"
			}
			got := []string{}
			for _, p := range projects {
				out, err := dotnet(t, fault, "test", p, "--no-build")
				var exit *exec.ExitError
				if err != nil && !errors.As(err, &exit) {
					t.Fatal(err)
				}
				for _, m := range failed.FindAllStringSubmatch(out, -1) {
					// Inherited tests are reported on the class that ran them.
					if !slices.Contains(got, m[1]) {
						got = append(got, m[1])
					}
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Errorf("breaking %s fails %v, table says %v", filepath.Base(file), got, want)
			}
		})
	}
}
