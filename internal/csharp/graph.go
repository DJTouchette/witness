// Package csharp finds which C# files refer to types another file declares.
//
// A `using` directive is not a dependency edge in C#: a file sees its own
// namespace, every enclosing namespace, its project's global usings and any
// qualified name without one. Tests conventionally live in `Product.Tests` and
// so see `Product` with no directive at all. This index therefore matches type
// names under C#'s visibility rules instead of matching directives to files.
//
// It is a static, approximate reader and not a compiler: no SDK, restore or
// build is involved. It leans toward extra edges. It cannot see dependencies
// that no source names, such as reflection, assembly scanning, string-keyed
// registration and generated code.
package csharp

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const maxFileSize = 2 << 20

// Handles reports whether p is a file this index describes.
func Handles(p string) bool {
	switch strings.ToLower(path.Ext(filepath.ToSlash(p))) {
	case ".cs", ".razor", ".cshtml":
		return true
	}
	return false
}

type project struct {
	refs map[string]bool // directories of referenced projects
	open bool            // references could not all be read: assume it sees everything
	// globals holds <Using Include> items and `global using` directives.
	globals map[string]bool
	aliases map[string]string
}

// Graph is the reference index of one repository.
type Graph struct {
	files     map[string]*file
	owner     map[string]string // file -> project directory, "" when unowned
	projects  map[string]*project
	reach     map[string]map[string]bool
	importers map[string][]string
	testAttrs map[string]bool
	testBases map[string]bool
	typeNames map[string]bool // "Namespace.Type"
	declared  map[string]bool // short names of every declared type
	testDirs  map[string]bool // projects holding at least one test
	unread    []string        // sources too large to index
}

// Load reads every C# and Razor file below root.
func Load(root string) (*Graph, error) {
	g := &Graph{files: map[string]*file{}, owner: map[string]string{}, projects: map[string]*project{}, reach: map[string]map[string]bool{}, importers: map[string][]string{}}
	var sources, manifests []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if p != root && (strings.HasPrefix(name, ".") || name == "node_modules" || (name == "bin" || name == "obj") && holdsProject(filepath.Dir(p))) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch ext := strings.ToLower(path.Ext(rel)); {
		case Handles(rel):
			sources = append(sources, rel)
		case ext == ".csproj" || ext == ".fsproj" || ext == ".vbproj" || ext == ".props" || ext == ".targets" || ext == ".projitems":
			manifests = append(manifests, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := g.read(root, sources); err != nil {
		return nil, err
	}
	g.loadProjects(root, manifests)
	g.link()
	g.findTests()
	return g, nil
}

// holdsProject reports whether dir contains a project, whose bin and obj are
// build output. Elsewhere those are ordinary directory names the SDK compiles.
func holdsProject(dir string) bool {
	m, _ := filepath.Glob(filepath.Join(dir, "*.*proj"))
	return len(m) > 0
}

func (g *Graph) read(root string, sources []string) error {
	parsed := make([]*file, len(sources))
	errs := make([]error, len(sources))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, rel := range sources {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			full := filepath.Join(root, filepath.FromSlash(rel))
			if st, err := os.Stat(full); err == nil && st.Size() > maxFileSize {
				return // generated bulk; not worth the cost
			}
			b, err := os.ReadFile(full)
			if err != nil {
				errs[i] = err
				return
			}
			if strings.EqualFold(path.Ext(rel), ".cs") {
				parsed[i] = parse(string(b))
			} else {
				parsed[i] = parseRazor(rel, string(b))
			}
		}()
	}
	wg.Wait()
	for i, rel := range sources {
		if errs[i] != nil {
			return errs[i]
		}
		if parsed[i] == nil {
			g.unread = append(g.unread, rel)
		}
		if f := parsed[i]; f != nil {
			// Top-level statements compile into a global Program, the type
			// WebApplicationFactory<Program> names.
			if path.Base(rel) == "Program.cs" && len(f.namespaces) == 0 {
				f.types["Program"] = true
			}
			g.files[rel] = f
		}
	}
	return nil
}

var (
	xmlComment  = regexp.MustCompile(`(?s)<!--.*?-->`)
	projectRef  = regexp.MustCompile(`<ProjectReference\b[^>]*?\bInclude\s*=\s*["']([^"']*)["']`)
	linkedItem  = regexp.MustCompile(`<Compile\b[^>]*?\bInclude\s*=\s*["'][^"']*(?:\.\.|\$\()`)
	usingItem   = regexp.MustCompile(`<Using\b[^>]*?\bInclude\s*=\s*["']([\w.]+)["']`)
	importsItem = regexp.MustCompile(`<Import\b[^>]*?\bProject\s*=`)
	razorImport = map[string]bool{"_imports.razor": true, "_viewimports.cshtml": true}
)

func (g *Graph) loadProjects(root string, manifests []string) {
	shared := map[string]string{} // props/targets directory -> content
	for _, m := range manifests {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(m)))
		if err != nil {
			continue
		}
		text := xmlComment.ReplaceAllString(string(b), "")
		dir := path.Dir(m)
		if !strings.HasSuffix(strings.ToLower(m), "proj") {
			shared[dir] += text
			continue
		}
		p := g.projects[dir]
		if p == nil {
			p = &project{refs: map[string]bool{}, globals: map[string]bool{}, aliases: map[string]string{}}
			g.projects[dir] = p
		}
		// Linked sources are compiled in without any project reference.
		if importsItem.MatchString(text) || linkedItem.MatchString(text) {
			p.open = true
		}
		for _, r := range projectRef.FindAllStringSubmatch(text, -1) {
			ref := strings.ReplaceAll(r[1], `\`, "/")
			if strings.ContainsAny(ref, "$@%*;") {
				p.open = true
				continue
			}
			p.refs[path.Dir(path.Join(dir, ref))] = true
		}
		for _, u := range usingItem.FindAllStringSubmatch(text, -1) {
			p.globals[u[1]] = true
		}
	}
	// Directory.Build.* and friends apply to everything beneath them.
	for dir, text := range shared {
		for pd, p := range g.projects {
			if !within(pd, dir) {
				continue
			}
			if projectRef.MatchString(text) || linkedItem.MatchString(text) {
				p.open = true
			}
			for _, u := range usingItem.FindAllStringSubmatch(text, -1) {
				p.globals[u[1]] = true
			}
		}
	}
	for rel, f := range g.files {
		g.owner[rel] = g.ownerOf(rel)
		if p := g.projects[g.owner[rel]]; p != nil {
			for u := range f.globals {
				p.globals[u] = true
			}
			for a, target := range f.globalAlias {
				p.aliases[a] = target
			}
		}
	}
	// _Imports files apply to the views at and below their directory.
	for rel, f := range g.files {
		if !razorImport[strings.ToLower(path.Base(rel))] {
			continue
		}
		for other, o := range g.files {
			if other != rel && !strings.HasSuffix(other, ".cs") && within(path.Dir(other), path.Dir(rel)) {
				for u := range f.usings {
					o.usings[u] = true
				}
			}
		}
	}
}

func within(dir, ancestor string) bool {
	return ancestor == "." || dir == ancestor || strings.HasPrefix(dir, ancestor+"/")
}

func (g *Graph) ownerOf(rel string) string {
	for d := path.Dir(rel); ; d = path.Dir(d) {
		if g.projects[d] != nil {
			return d
		}
		if d == "." || d == "/" {
			return ""
		}
	}
}

// reaches reports whether code in project from can compile against project to.
// Unowned files (shared sources linked into projects) reach and are reached.
func (g *Graph) reaches(from, to string) bool {
	if from == to || from == "" || to == "" {
		return true
	}
	seen, ok := g.reach[from]
	if !ok {
		seen = map[string]bool{from: true}
		for queue := []string{from}; len(queue) > 0; queue = queue[1:] {
			p := g.projects[queue[0]]
			if p == nil {
				continue
			}
			if p.open {
				seen = nil // nil means unrestricted
				break
			}
			for r := range p.refs {
				if !seen[r] {
					seen[r] = true
					queue = append(queue, r)
				}
			}
		}
		g.reach[from] = seen
	}
	return seen == nil || seen[to]
}

type declaration struct {
	path string
	f    *file
}

func (g *Graph) link() {
	types, extensions := map[string][]declaration{}, map[string][]declaration{}
	byFullName := map[string][]string{}
	g.typeNames = map[string]bool{}
	for rel, f := range g.files {
		for ns := range f.namespaces {
			for n := range f.types {
				g.typeNames[ns+"."+n] = true
				byFullName[ns+"."+n] = append(byFullName[ns+"."+n], rel)
			}
		}
		for n := range f.types {
			types[n] = append(types[n], declaration{rel, f})
		}
		for n := range f.extensions {
			extensions[n] = append(extensions[n], declaration{rel, f})
		}
	}
	for rel, f := range g.files {
		targets := map[string]bool{}
		visible := g.visibility(rel, f)
		connect := func(decls []declaration, qualifier string) {
			for _, d := range decls {
				if d.path == rel || targets[d.path] || !g.reaches(g.owner[rel], g.owner[d.path]) {
					continue
				}
				if qualifier == "" && visible(d.f) || qualifier != "" && namespaceEndsWith(d.f, qualifier) {
					targets[d.path] = true
				}
			}
		}
		for n := range f.names {
			connect(types[n], "")
		}
		for q := range f.qualified {
			dot := strings.LastIndexByte(q, '.')
			connect(types[q[dot+1:]], q[:dot])
			target := f.aliases[q[:dot]]
			if target == "" && g.projects[g.owner[rel]] != nil {
				target = g.projects[g.owner[rel]].aliases[q[:dot]]
			}
			if target != "" { // Models.Order, where Models = Shop.Models
				connect(types[q[dot+1:]], target)
			}
		}
		// `global using static T` and `global using X = T` let any file in the
		// project use T without naming it.
		if p := g.projects[g.owner[rel]]; p != nil {
			for u := range p.globals {
				for _, d := range byFullName[u] {
					if d != rel && g.reaches(g.owner[rel], g.owner[d]) {
						targets[d] = true
					}
				}
			}
		}
		for n := range f.calls {
			connect(extensions[n], "")
		}
		for n := range f.attributes { // [Endpoint] names EndpointAttribute
			connect(types[n+"Attribute"], "")
		}
		// A view and its code-behind are one unit whatever they name.
		if !strings.HasSuffix(rel, ".cs") && g.files[rel+".cs"] != nil {
			targets[rel+".cs"] = true
			g.importers[rel] = append(g.importers[rel], rel+".cs")
		}
		for t := range targets {
			g.importers[t] = append(g.importers[t], rel)
		}
	}
	for t := range g.importers {
		sort.Strings(g.importers[t])
	}
}

func namespaceEndsWith(f *file, segment string) bool {
	for ns := range f.namespaces {
		if ns == segment || strings.HasSuffix(ns, "."+segment) {
			return true
		}
	}
	return false
}

// implicitUsings are the namespaces ImplicitUsings can add without any trace in
// source. Repositories declare extension methods in them so that callers need no
// directive. They are assumed on, since the setting may come from anywhere.
var implicitUsings = []string{
	"System", "System.Collections.Generic", "System.IO", "System.Linq", "System.Net.Http",
	"System.Net.Http.Json", "System.Threading", "System.Threading.Tasks",
	"Microsoft.AspNetCore.Builder", "Microsoft.AspNetCore.Hosting", "Microsoft.AspNetCore.Http",
	"Microsoft.AspNetCore.Routing", "Microsoft.Extensions.Configuration",
	"Microsoft.Extensions.DependencyInjection", "Microsoft.Extensions.Hosting", "Microsoft.Extensions.Logging",
}

// visibility returns whether a declaring file's types are nameable, without a
// qualifier, from f.
func (g *Graph) visibility(rel string, f *file) func(*file) bool {
	scope := map[string]bool{}
	for ns := range f.namespaces {
		for ns != "" {
			scope[ns] = true
			ns = ns[:max(strings.LastIndexByte(ns, '.'), 0)]
		}
	}
	enclosing := make([]string, 0, len(scope))
	for ns := range scope {
		enclosing = append(enclosing, ns)
	}
	add := func(u string) {
		scope[u] = true
		// `using static A.B.Type` and `using X = A.B.Type` name a type.
		if i := strings.LastIndexByte(u, '.'); i > 0 && g.typeNames[u] {
			scope[u[:i]] = true
		}
		// A directive inside a namespace may be relative to it.
		for _, ns := range enclosing {
			scope[ns+"."+u] = true
		}
	}
	for _, u := range implicitUsings {
		scope[u] = true
	}
	for u := range f.usings {
		add(u)
	}
	for u := range f.globals {
		add(u)
	}
	if p := g.projects[g.owner[rel]]; p != nil {
		for u := range p.globals {
			add(u)
		}
	}
	return func(d *file) bool {
		if len(d.namespaces) == 0 { // global namespace, or a component
			return true
		}
		for ns := range d.namespaces {
			if scope[ns] {
				return true
			}
		}
		return false
	}
}

// Indexed reports whether rel was read. A deleted or oversized file was not,
// and its absence from ReferencedBy means nothing.
func (g *Graph) Indexed(rel string) bool { return g.files[rel] != nil }

// ReferencedBy returns the files that name something rel declares.
func (g *Graph) ReferencedBy(rel string) []string { return g.importers[rel] }

var testAttribute = regexp.MustCompile(`(?:Fact|Theory|Test|Tests|TestCase|TestCaseSource|TestMethod|TestFixture|TestClass|Property|Scenario|Binding)$`)

// findTests settles which files hold runnable tests, including classes that
// only inherit them and attributes the repository derives from a framework's.
func (g *Graph) findTests() {
	g.testAttrs, g.testBases = map[string]bool{}, map[string]bool{}
	isAttr := func(n string) bool { return g.testAttrs[n] || testAttribute.MatchString(n) }
	for changed := true; changed; {
		changed = false
		for _, f := range g.files {
			for typ, bases := range f.bases {
				name := strings.TrimSuffix(typ, "Attribute")
				if name == typ || g.testAttrs[name] {
					continue
				}
				for _, b := range bases {
					if isAttr(strings.TrimSuffix(b, "Attribute")) {
						g.testAttrs[name], changed = true, true
					}
				}
			}
		}
	}
	g.declared, g.testDirs = map[string]bool{}, map[string]bool{}
	hasTests := func(f *file) bool {
		for a := range f.attributes {
			if isAttr(a) {
				return true
			}
		}
		return false
	}
	for rel, f := range g.files {
		for t := range f.types {
			g.declared[t] = true
		}
		if hasTests(f) {
			g.testDirs[g.owner[rel]] = true
			for t := range f.types {
				g.testBases[t] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, f := range g.files {
			for typ, bases := range f.bases {
				for _, b := range bases {
					if g.testBases[b] && !g.testBases[typ] {
						g.testBases[typ], changed = true, true
					}
				}
			}
		}
	}
}

// LacksTests reports positive evidence that a C# file holds nothing a test
// runner would collect: it was read, and it neither carries a test attribute
// nor declares a type derived from one that does. An unread file is not
// evidence and reports false.
func (g *Graph) LacksTests(rel string) bool {
	f := g.files[rel]
	if f == nil || !strings.HasSuffix(strings.ToLower(rel), ".cs") {
		return false
	}
	for a := range f.attributes {
		if g.testAttrs[a] || testAttribute.MatchString(a) {
			return false
		}
	}
	for t := range f.types {
		if g.testBases[t] {
			return false
		}
	}
	return true
}
