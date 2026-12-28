package planner

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/djtouchette/witness/internal/runner"
)

type dotProject struct {
	Test        bool
	VSTest      bool // runs through the VSTest adapter, whose --filter syntax is known
	Platform    bool // may run through Microsoft.Testing.Platform, which has its own
	NotTest     bool // IsTestProject is literally and unconditionally false
	Refs        []string
	Links       []string // repository-relative patterns of files included from outside the project
	Issues      []string
	Conditional bool
}

func (r *resolver) scanProjects() error {
	if r.scanned {
		return r.projectErr
	}
	r.scanned = true
	r.projects = map[string]dotProject{}
	r.projectErr = r.walkManifests(func(f string) error {
		switch path.Ext(f) {
		case ".csproj", ".fsproj", ".vbproj":
		default:
			return nil
		}
		r.projects[f] = r.inspectProject(f)
		return nil
	})
	if r.projectErr == nil {
		for f, p := range r.projects {
			for _, ref := range p.Refs {
				if _, ok := r.projects[ref]; !ok {
					p.Issues = append(p.Issues, "ProjectReference is outside the scanned project graph (including case mismatch): "+ref)
				}
			}
			r.projects[f] = p
		}
	}
	return r.projectErr
}
func (r *resolver) projectOwner(f string) (string, error) {
	if _, ok := r.projects[f]; ok {
		return f, nil
	}
	for d := path.Dir(f); ; d = path.Dir(d) {
		var found []string
		for p := range r.projects {
			if path.Dir(p) == d {
				found = append(found, p)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			return "", fmt.Errorf("multiple project manifests in %s; use an explicit suite mapping", d)
		}
		if d == "." {
			break
		}
	}
	return "", errors.New("no owning .NET project manifest")
}
func (r *resolver) dotnet(f string) ([]runner.Command, error) {
	switch path.Ext(f) {
	case ".sln", ".slnx", ".props", ".targets":
		return nil, errors.New("solution/imported MSBuild configuration requires explicit test-suite mappings")
	}
	if err := r.scanProjects(); err != nil {
		return nil, err
	}
	// A linked file is compiled into every project that includes it, whichever
	// directory it sits in, and may have no owner by location at all.
	affected := map[string]bool{}
	for p, meta := range r.projects {
		for _, link := range meta.Links {
			if match(link, f) {
				affected[p] = true
			}
		}
	}
	owner, err := r.projectOwner(f)
	if err == nil {
		affected[owner] = true
	} else if len(affected) == 0 {
		return nil, err
	} // solution/props membership needs an explicit mapping
	for progress := true; progress; {
		progress = false
		for p, meta := range r.projects {
			if affected[p] {
				continue
			}
			for _, ref := range meta.Refs {
				if affected[ref] {
					affected[p] = true
					progress = true
					break
				}
			}
		}
	}
	var targets []string
	var unrecognized []error
	for p, meta := range r.projects {
		if !affected[p] {
			continue
		}
		if meta.Test {
			targets = append(targets, p)
		} else if !meta.NotTest && namedLikeTests(p) {
			// Dropping it silently would report a ready plan that skips tests.
			unrecognized = append(unrecognized, fmt.Errorf("%s is named like a test project but declares no recognized test framework; set IsTestProject or add a suite mapping", p))
		}
	}
	sort.Slice(unrecognized, func(i, j int) bool { return unrecognized[i].Error() < unrecognized[j].Error() })
	if len(targets) == 0 {
		return nil, errors.Join(append(append(r.projectGraphIssues(), unrecognized...), fmt.Errorf("no test project covers %s (including transitively)", f))...)
	}
	sort.Strings(targets)
	if r.dotFiles == nil {
		r.dotFiles = map[string][]string{}
	}
	for _, p := range targets {
		r.dotFiles[p] = append(r.dotFiles[p], f)
	}
	var cmds []runner.Command
	for _, p := range targets {
		cmds = append(cmds, runner.Command{Cwd: ".", Lang: "dotnet", Argv: []string{"dotnet", "test", "./" + p}, Reason: "whole test project from static ProjectReference superset (conditional literal edges included)"})
	}
	return cmds, errors.Join(append(r.projectGraphIssues(), unrecognized...)...)
}

// namedLikeTests reports the .NET naming convention for a runnable test project
// (Shop.Tests, Shop.UnitTests). Shop.Tests.Common is a helper library.
func namedLikeTests(p string) bool {
	name := strings.ToLower(strings.TrimSuffix(path.Base(p), path.Ext(p)))
	last := name[strings.LastIndexByte(name, '.')+1:]
	return last == "test" || strings.HasSuffix(last, "tests") || last == "specs"
}

// Report repository-wide uncertainty once per Build; every known target is
// still retained. This avoids repeating the same import graph for each ranked
// test and turning a small plan into megabytes of duplicate diagnostics.
func (r *resolver) projectGraphIssues() []error {
	if r.projectIssuesReported {
		return nil
	}
	r.projectIssuesReported = true
	return projectIssues(r.projects)
}
