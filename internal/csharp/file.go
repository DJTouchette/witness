package csharp

import (
	"path"
	"regexp"
	"strings"
)

// file is what one source file declares and mentions.
type file struct {
	namespaces     map[string]bool // declared, innermost name fully qualified
	usings         map[string]bool // namespaces and `using static` types
	globals        map[string]bool // `global using`, visible project-wide
	types          map[string]bool // declared type names
	extensions     map[string]bool // declared extension methods
	names          map[string]bool // unqualified identifiers
	qualified      map[string]bool // "Qualifier.Name"
	calls          map[string]bool // ".Name", called or passed as a method group
	aliases        map[string]string
	globalAlias    map[string]string
	assembly       bool // carries [assembly: ...] or [module: ...]
	extensionBlock bool // C# 14 extension(...) members, whose names are not indexed
	bases          map[string][]string
	attributes     map[string]bool
}

func newFile() *file {
	return &file{
		namespaces: map[string]bool{}, usings: map[string]bool{}, globals: map[string]bool{},
		types: map[string]bool{}, extensions: map[string]bool{}, names: map[string]bool{},
		qualified: map[string]bool{}, calls: map[string]bool{}, bases: map[string][]string{},
		attributes: map[string]bool{}, aliases: map[string]string{}, globalAlias: map[string]string{},
	}
}

type parser struct {
	toks []token
	f    *file
}

func (p *parser) text(i int) string {
	if i >= 0 && i < len(p.toks) {
		return p.toks[i].text
	}
	return ""
}
func (p *parser) ident(i int) bool { return i >= 0 && i < len(p.toks) && p.toks[i].ident }

// dotted reads "A.B.C" (or "global::A.B") at i.
func (p *parser) dotted(i int) (string, int) {
	if p.text(i) == "global" && p.text(i+1) == ":" && p.text(i+2) == ":" {
		i += 3
	}
	var parts []string
	for p.ident(i) {
		parts = append(parts, p.text(i))
		i++
		if p.text(i) != "." {
			break
		}
		i++
	}
	return strings.Join(parts, "."), i
}

// skipGroup returns the index after the bracket group opening at i.
func (p *parser) skipGroup(i int, open, end string) int {
	if p.text(i) != open {
		return i
	}
	depth := 0
	for ; i < len(p.toks); i++ {
		switch p.text(i) {
		case open:
			depth++
		case end:
			depth--
			if depth == 0 {
				return i + 1
			}
		case ";", "{":
			if open == "<" { // a comparison, not a type argument list
				return i
			}
		}
	}
	return i
}

func parse(src string) *file {
	p := &parser{toks: lex(src), f: newFile()}
	type scope struct {
		depth int
		ns    string
	}
	var scopes []scope
	depth, fileScoped := 0, ""
	current := func() string {
		if len(scopes) > 0 {
			return scopes[len(scopes)-1].ns
		}
		return fileScoped
	}
	for i := 0; i < len(p.toks); i++ {
		t := p.toks[i]
		if !t.ident {
			switch t.text {
			case "{":
				depth++
			case "}":
				depth--
				if n := len(scopes); n > 0 && depth < scopes[n-1].depth {
					scopes = scopes[:n-1]
				}
			case "[":
				// An index expression follows a name or a call; an attribute
				// section never does. "][" is adjacent attribute sections.
				if prev := p.text(i - 1); !p.ident(i-1) && prev != ")" && prev != "?" && prev != "." {
					p.attributes(i + 1)
				}
			}
			continue
		}
		switch t.text {
		case "using":
			// A directive, not `using (x)`, `using var x` or `using T x = ...`.
			if next, ok := p.usingDirective(i); ok {
				i = next
				continue
			}
		case "namespace":
			name, next := p.dotted(i + 1)
			if name == "" {
				break
			}
			if outer := current(); outer != "" {
				name = outer + "." + name
			}
			p.f.namespaces[name] = true
			if p.text(next) == "{" {
				depth++
				scopes = append(scopes, scope{depth, name})
			} else {
				fileScoped = name
			}
			i = next
			continue
		case "class", "struct", "interface", "enum", "record":
			p.declaration(i)
		case "delegate":
			p.delegate(i)
		case "this":
			if p.text(i-1) == "(" && p.ident(i+1) {
				p.extension(i - 1)
			}
		}
		if t.text == "extension" && (p.text(i+1) == "(" || p.text(i+1) == "<") {
			p.f.extensionBlock = true
		}
		p.mention(i)
	}
	p.impliedCalls()
	return p.f
}

// syntaxCalls maps a keyword to the methods the compiler may call for it. When
// they are extension methods, the calling file never spells their names.
var syntaxCalls = map[string][]string{
	"foreach": {"GetEnumerator", "GetAsyncEnumerator"},
	"await":   {"GetAwaiter", "GetAsyncEnumerator"},
	"from": {"Select", "SelectMany", "Where", "Join", "GroupJoin", "GroupBy", "Cast",
		"OrderBy", "OrderByDescending", "ThenBy", "ThenByDescending"},
	"fixed": {"GetPinnableReference"},
}

func (p *parser) impliedCalls() {
	for keyword, methods := range syntaxCalls {
		if p.f.names[keyword] {
			for _, m := range methods {
				p.f.calls[m] = true
			}
		}
	}
	// Deconstruction has no keyword to look for, and collection
	// initializers and expressions call Add.
	p.f.calls["Deconstruct"] = true
	p.f.calls["Add"] = true
}

func (p *parser) usingDirective(i int) (int, bool) {
	into := p.f.usings
	if p.text(i-1) == "global" {
		into = p.f.globals
	}
	j := i + 1
	if p.text(j) == "static" {
		j++
	}
	if p.text(j) == "unsafe" {
		j++
	}
	if p.ident(j) && p.text(j+1) == "=" { // alias
		j += 2
		name, end := p.dotted(j)
		if name == "" || !strings.Contains(name, ".") && p.text(end) == "(" || name == "new" || name == "await" {
			return i, false
		}
		if p.text(i-1) == "global" {
			p.f.globalAlias[p.text(j-2)] = name
		} else {
			p.f.aliases[p.text(j-2)] = name
		}
		// The alias target may be a type or a namespace, with type arguments.
		into[name] = true
		for ; end < len(p.toks) && p.text(end) != ";"; end++ {
			p.mention(end)
		}
		p.f.mentionQualified(name)
		return end, true
	}
	name, end := p.dotted(j)
	if name == "" || p.text(end) != ";" {
		return i, false
	}
	into[name] = true
	p.f.mentionQualified(name)
	return end, true
}

func (f *file) mentionQualified(name string) {
	parts := strings.Split(name, ".")
	for i := 1; i < len(parts); i++ {
		f.qualified[parts[i-1]+"."+parts[i]] = true
	}
}

func (p *parser) attributes(i int) {
	if p.ident(i) && p.text(i+1) == ":" && p.text(i+2) != ":" {
		if t := p.text(i); t == "assembly" || t == "module" {
			p.f.assembly = true
		}
		i += 2
	}
	for {
		name, next := p.dotted(i)
		if name == "" {
			return
		}
		p.f.attributes[strings.TrimSuffix(path.Ext("." + name)[1:], "Attribute")] = true
		next = p.skipGroup(next, "<", ">")
		next = p.skipGroup(next, "(", ")")
		if p.text(next) != "," {
			return
		}
		i = next + 1
	}
}

func (p *parser) declaration(i int) {
	kind := p.text(i)
	j := i + 1
	if kind == "record" && (p.text(j) == "class" || p.text(j) == "struct") {
		return // the next token declares it
	}
	if !p.ident(j) || p.text(j) == "where" {
		return
	}
	name := p.text(j)
	j = p.skipGroup(j+1, "<", ">")
	if kind == "record" && p.text(j) != "(" && p.text(j) != "{" && p.text(j) != ":" && p.text(j) != ";" {
		return // `record` used as an ordinary identifier
	}
	p.f.types[name] = true
	j = p.skipGroup(j, "(", ")")
	if p.text(j) != ":" || kind == "enum" {
		return
	}
	for j++; j < len(p.toks); {
		base, next := p.dotted(j)
		if base == "" || base == "where" {
			break
		}
		p.f.bases[name] = append(p.f.bases[name], path.Ext("." + base)[1:])
		next = p.skipGroup(next, "<", ">")
		next = p.skipGroup(next, "(", ")")
		if p.text(next) != "," {
			break
		}
		j = next + 1
	}
}

func (p *parser) delegate(i int) {
	if n := p.text(i + 1); n == "(" || n == "{" || n == "*" {
		return
	}
	for j := i + 1; j < len(p.toks); j++ {
		switch p.text(j) {
		case "(":
			if name := p.nameBefore(j); name != "" {
				p.f.types[name] = true
			}
			return
		case ";", "{", "=":
			return
		}
	}
}

func (p *parser) extension(open int) {
	if name := p.nameBefore(open); name != "" {
		p.f.extensions[name] = true
	}
}

// nameBefore returns the method name before the "(" at i, past type parameters.
func (p *parser) nameBefore(i int) string {
	j := i - 1
	if p.text(j) == ">" {
		for depth := 0; j >= 0; j-- {
			if p.text(j) == ">" {
				depth++
			} else if p.text(j) == "<" {
				if depth--; depth == 0 {
					j--
					break
				}
			}
		}
	}
	if p.ident(j) {
		return p.text(j)
	}
	return ""
}

func (p *parser) mention(i int) {
	if !p.ident(i) {
		return
	}
	name := p.text(i)
	if p.text(i-1) != "." {
		// "global::A" and "alias::A" read as unqualified, which is wider.
		p.f.names[name] = true
		return
	}
	if p.ident(i - 2) {
		p.f.qualified[p.text(i-2)+"."+name] = true
	}
	p.f.calls[name] = true
}

var (
	razorComment = regexp.MustCompile(`(?s)@\*.*?\*@|<!--.*?-->`)
	razorUsing   = regexp.MustCompile(`(?m)^\s*@using\s+(?:static\s+)?([\w.]+)`)
	razorWord    = regexp.MustCompile(`(\.?)([A-Za-z_]\w*)`)
)

// parseRazor treats a view as a bag of names. Markup is not C#, so the lexer's
// literal rules do not apply (an apostrophe in prose would swallow the file).
// Component tags are type names, so <OrderList /> reads as one like any other.
func parseRazor(rel, src string) *file {
	f := newFile()
	src = razorComment.ReplaceAllString(src, " ")
	for _, m := range razorUsing.FindAllStringSubmatch(src, -1) {
		f.usings[m[1]] = true
	}
	for _, m := range razorWord.FindAllStringSubmatch(src, -1) {
		if m[1] == "" {
			f.names[m[2]] = true
		} else {
			f.calls[m[2]] = true
		}
	}
	if strings.EqualFold(path.Ext(rel), ".razor") {
		f.types[strings.TrimSuffix(path.Base(rel), path.Ext(rel))] = true
	}
	return f
}
