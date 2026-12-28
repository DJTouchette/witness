package csharp

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// This file answers a stricter question than ReferencedBy: which tests may be
// left out of a run. Every rule widens when unsure, because a class omitted
// here is a test nobody runs.

// runtimeWiring matches names whose presence means code is reached in ways no
// source spells out: hosts that discover endpoints and pages, assembly scans,
// reflection by name, and other processes.
var runtimeWiring = regexp.MustCompile(`Assembl(?:y|ies)|^(?:WebApplication\w*|WebHost\w*|TestServer|Host|\w*HostBuilder|HttpClient|Activator|AppDomain|GetTypes|DefinedTypes|ExportedTypes|CompositionHost|ImportMany|Process|ProcessStartInfo|Migrate|MigrateAsync|EnsureCreated|EnsureCreatedAsync|dynamic|BunitContext|TestContextWrapper)$`)

// ambient attributes make a runner or the runtime execute code for tests that
// never mention it.
var ambientAttributes = map[string]bool{
	"CollectionDefinition": true, "SetUpFixture": true, "AssemblyInitialize": true, "AssemblyCleanup": true,
	"AssemblyFixture": true, "TestFramework": true, "Binding": true, "GlobalTestInitialize": true,
}

func (f *file) wired() bool {
	for _, set := range []map[string]bool{f.names, f.calls} {
		for n := range set {
			if runtimeWiring.MatchString(n) {
				return true
			}
		}
	}
	return f.qualified["Type.GetType"]
}

func (f *file) isAmbient() bool {
	for a := range f.attributes {
		if ambientAttributes[a] {
			return true
		}
	}
	return f.types["Startup"] // Xunit.DependencyInjection's convention
}

// Impact is the set of files a change can reach.
type Impact struct {
	g       *Graph
	reached map[string]bool // from the changed files
	wired   map[string]bool // everything that reaches runtime wiring
	reason  string          // non-empty: no class can safely be omitted anywhere
}

// dependents is the unbounded reverse closure of files, themselves included.
func (g *Graph) dependents(files []string) map[string]bool {
	seen := map[string]bool{}
	for _, f := range files {
		seen[f] = true
	}
	for queue := append([]string{}, files...); len(queue) > 0; queue = queue[1:] {
		for _, f := range g.importers[queue[0]] {
			if !seen[f] {
				seen[f] = true
				queue = append(queue, f)
			}
		}
	}
	return seen
}

// Impact follows changed files to everything that can observe them. Unlike the
// ranked selection it has no depth, fan-out or count limit.
func (g *Graph) Impact(changed []string) *Impact {
	im := &Impact{g: g}
	if len(g.unread) > 0 {
		im.reason = g.unread[0] + " is too large to index"
		return im
	}
	for _, c := range changed {
		f := g.files[c]
		switch {
		case f == nil || !strings.HasSuffix(c, ".cs"):
			im.reason = c + " is not indexed C#"
		case len(f.globals) > 0 || len(f.globalAlias) > 0:
			im.reason = c + " changes global usings"
		case f.assembly:
			im.reason = c + " carries assembly attributes"
		case len(f.types) == 0:
			im.reason = c + " declares no type to trace"
		}
		if im.reason != "" {
			return im
		}
		reached := false
		for d := range g.dependents([]string{c}) {
			if g.mayHoldTests(d) {
				reached = true
				break
			}
		}
		if !reached {
			im.reason = "no test names " + c + ", directly or indirectly"
			return im
		}
	}
	im.reached = g.dependents(changed)
	for _, d := range sorted(im.reached) {
		f := g.files[d]
		if f == nil {
			continue
		}
		if f.attributes["ModuleInitializer"] {
			im.reason = d + " runs when its assembly loads"
			return im
		}
		if f.extensionBlock {
			im.reason = d + " declares extension members"
			return im
		}
	}
	var wired []string
	for rel, f := range g.files {
		if f.wired() {
			wired = append(wired, rel)
		}
	}
	im.wired = g.dependents(wired)
	return im
}

// mayHoldTests is LacksTests read cautiously: a class deriving from one this
// repository does not declare may inherit tests from a package.
func (g *Graph) mayHoldTests(rel string) bool {
	f := g.files[rel]
	if f == nil || !strings.HasSuffix(rel, ".cs") || !g.inTestTree(rel) {
		return false
	}
	if !g.LacksTests(rel) {
		return true
	}
	for _, bases := range f.bases {
		for _, b := range bases {
			if !g.declared[b] && !interfaceName.MatchString(b) {
				return true
			}
		}
	}
	return false
}

var interfaceName = regexp.MustCompile(`^I[A-Z]`)

// inTestTree keeps production classes with external bases (controllers,
// exceptions) from counting as tests: their project must contain a real one.
func (g *Graph) inTestTree(rel string) bool {
	return !g.LacksTests(rel) || g.testDirs[g.owner[rel]]
}

// Classes returns the test classes in one project that must run. owns reports
// whether a file is compiled into that project. extra names files whose tests
// must run regardless. A non-empty reason means the whole project must run.
func (im *Impact) Classes(owns func(string) bool, extra []string) (classes []string, reason string) {
	if im.reason != "" {
		return nil, im.reason
	}
	forced := map[string]bool{}
	for _, e := range extra {
		forced[e] = true
	}
	picked := map[string]bool{}
	total, selected := 0, 0
	for _, rel := range sorted(im.g.files) {
		f := im.g.files[rel]
		if !owns(rel) {
			continue
		}
		if f.isAmbient() && (im.wired[rel] || im.reached[rel]) {
			return nil, rel + " runs for tests that do not name it"
		}
		if !im.g.mayHoldTests(rel) {
			continue
		}
		total++
		if f.names["TestName"] {
			return nil, rel + " renames tests"
		}
		if !im.reached[rel] && !im.wired[rel] && !forced[rel] {
			continue
		}
		selected++
		for t := range f.types {
			// Matched as a substring, so nested, generic and parameterized
			// names (Outer+Inner, Box`1, Fixture("a")) are all included.
			if len(f.namespaces) == 1 {
				for ns := range f.namespaces {
					t = ns + "." + t
				}
			}
			picked[t] = true
		}
	}
	switch {
	case selected == 0:
		return nil, "no test in it is known to use the change"
	case selected == total:
		return nil, "every test class is affected"
	}
	return sorted(picked), ""
}

func sorted[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// OwnedBy reports whether rel belongs to the project in dir by location.
func (g *Graph) OwnedBy(rel, dir string) bool { return g.owner[rel] == path.Clean(dir) }
