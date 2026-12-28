package planner

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/djtouchette/witness/internal/csharp"
	"github.com/djtouchette/witness/internal/runner"
	"github.com/djtouchette/witness/internal/selector"
)

// cmd.exe accepts 8191 characters; leave room for the rest of the line.
const maxFilterLength = 6000

// filterDotnet narrows whole-project commands to the test classes a change can
// reach, in place, and reports whether it narrowed any. A project it cannot
// narrow safely keeps running whole, with the reason on its command.
func (r *resolver) filterDotnet(cmds []runner.Command, result *selector.SelectResult) bool {
	if len(r.dotFiles) == 0 {
		return false
	}
	changed := map[string]bool{}
	for _, f := range result.ChangedFiles {
		changed[f] = true
	}
	gap := selectionGap(result)
	var graph *csharp.Graph
	narrowed := false
	for i, c := range cmds {
		if c.Lang != "dotnet" || len(c.Argv) != 3 {
			continue
		}
		p := strings.TrimPrefix(c.Argv[2], "./")
		why := gap
		if why == "" {
			why = r.unfilterable(p)
		}
		if why == "" {
			if graph == nil {
				var err error
				if graph, err = csharp.Load(r.root); err != nil {
					return false
				}
			}
			var names []string
			names, why = r.affectedClasses(graph, p, changed, result)
			if why == "" {
				filter := "FullyQualifiedName~" + strings.Join(names, "|FullyQualifiedName~")
				if len(filter) <= maxFilterLength {
					cmds[i].Argv = append(append([]string{}, c.Argv...), "--filter", filter)
					cmds[i].Reason = "test classes that can reach the change, plus any using runtime wiring"
					narrowed = true
					continue
				}
				why = "the class filter would be too long"
			}
		}
		cmds[i].Reason += "; not filtered: " + why
	}
	return narrowed
}

// selectionGap keeps the promise callers read on stderr: a selection that
// reported something it could not account for falls back to whole suites, even
// where the class graph alone would be satisfied.
func selectionGap(result *selector.SelectResult) string {
	s := result.Summary
	switch {
	case s.AnalysisError != "":
		return "analysis failed"
	case len(s.NotIndexed) > 0:
		return s.NotIndexed[0] + " is not indexed"
	case s.Truncated > 0:
		return "the selection was truncated"
	case len(s.Diagnostics) > 0:
		return "the selection is incomplete: " + s.Diagnostics[0]
	}
	for _, f := range s.Unmapped {
		if csharp.Handles(f) {
			return "no selected test covers " + f
		}
	}
	return ""
}

var mtpRunner = regexp.MustCompile(`"runner"\s*:\s*"Microsoft\.Testing\.Platform"`)

// unfilterable gives the project-level reason a VSTest class filter cannot be
// trusted, or "".
func (r *resolver) unfilterable(p string) string {
	meta := r.projects[p]
	switch {
	case path.Ext(p) != ".csproj":
		return "not a C# project"
	case meta.Platform || !meta.VSTest:
		return "it may not run through VSTest"
	}
	if b, err := os.ReadFile(filepath.Join(r.root, "global.json")); err == nil && mtpRunner.Match(b) {
		return "global.json selects Microsoft.Testing.Platform"
	}
	for other := range r.projects {
		if other != p && path.Dir(other) == path.Dir(p) {
			return "it shares a directory with " + other
		}
	}
	// The class graph reads only C#, so an F# or VB project between a change
	// and its test is a blind spot.
	seen := map[string]bool{p: true}
	for queue := []string{p}; len(queue) > 0; queue = queue[1:] {
		for _, ref := range r.projects[queue[0]].Refs {
			if path.Ext(ref) != ".csproj" {
				return "it depends on " + ref
			}
			if !seen[ref] {
				seen[ref] = true
				queue = append(queue, ref)
			}
		}
	}
	return ""
}

func (r *resolver) affectedClasses(g *csharp.Graph, p string, changed map[string]bool, result *selector.SelectResult) ([]string, string) {
	owns := func(f string) bool {
		if g.OwnedBy(f, path.Dir(p)) {
			return true
		}
		for _, link := range r.projects[p].Links {
			if match(link, f) {
				return true
			}
		}
		return false
	}
	var sources, ranked []string
	seen := map[string]bool{}
	for _, f := range r.dotFiles[p] {
		if changed[f] && !seen[f] {
			seen[f] = true
			sources = append(sources, f)
		}
	}
	// Tests ranked by history or naming run even without a reference.
	for _, t := range result.Tests {
		ranked = append(ranked, t.Path)
	}
	if len(sources) == 0 {
		return nil, "only selected by association"
	}
	return g.Impact(sources).Classes(owns, ranked)
}

// WithoutFilter returns c as the whole-project command it narrows.
func WithoutFilter(c runner.Command) runner.Command {
	if n := len(c.Argv); c.Lang == "dotnet" && n == 5 && c.Argv[3] == "--filter" {
		c.Argv = append([]string{}, c.Argv[:3]...)
	}
	return c
}
