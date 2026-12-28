package csharp

import "strings"

// token is an identifier or a single punctuation byte. Comments, literals and
// preprocessor lines never become tokens, so a type named only in a string or
// a commented-out line is not a reference.
type token struct {
	text  string
	ident bool
}

func isIdentStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
func isIdentPart(c byte) bool { return isIdentStart(c) || c >= '0' && c <= '9' }

// lex tokenizes C#. It is total: malformed input ends early or yields extra
// tokens, never an error.
func lex(src string) []token {
	l := lexer{src: strings.TrimPrefix(src, "\ufeff")}
	l.run(0)
	return l.out
}

type lexer struct {
	src string
	pos int
	out []token
}

func (l *lexer) at(i int) byte {
	if i < len(l.src) {
		return l.src[i]
	}
	return 0
}

// run lexes until the end of input or, when holeBraces > 0, until the run of
// closing braces ending an interpolation hole.
func (l *lexer) run(holeBraces int) {
	depth, lineStart := 0, true
	for l.pos < len(l.src) {
		c := l.src[l.pos]
		switch {
		case c == '\n':
			lineStart = true
			l.pos++
			continue
		case c == ' ' || c == '\t' || c == '\r':
			l.pos++
			continue
		case c == '#' && lineStart && holeBraces == 0:
			l.skipLine()
			continue
		case c == '/' && l.at(l.pos+1) == '/':
			l.skipLine()
			continue
		case c == '/' && l.at(l.pos+1) == '*':
			if end := strings.Index(l.src[l.pos+2:], "*/"); end >= 0 {
				l.pos += end + 4
			} else {
				l.pos = len(l.src)
			}
			continue
		}
		lineStart = false
		switch {
		case c == '\'':
			l.quoted('\'')
		case c == '"' || (c == '$' || c == '@') && l.startsString():
			l.str()
		case c == '@' && isIdentStart(l.at(l.pos+1)):
			l.pos++ // verbatim identifier
		case isIdentStart(c):
			start := l.pos
			for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
				l.pos++
			}
			l.out = append(l.out, token{l.src[start:l.pos], true})
		case c >= '0' && c <= '9':
			for l.pos < len(l.src) && isIdentPart(l.src[l.pos]) {
				l.pos++
			}
		default:
			if holeBraces > 0 {
				if c == '}' && depth == 0 {
					l.pos += holeBraces
					return
				}
				if c == '{' {
					depth++
				} else if c == '}' {
					depth--
				}
			}
			l.out = append(l.out, token{string(c), false})
			l.pos++
		}
	}
}

func (l *lexer) skipLine() {
	if end := strings.IndexByte(l.src[l.pos:], '\n'); end >= 0 {
		l.pos += end
	} else {
		l.pos = len(l.src)
	}
}

// quoted skips a backslash-escaped literal that cannot span lines.
func (l *lexer) quoted(q byte) {
	for l.pos++; l.pos < len(l.src); l.pos++ {
		switch l.src[l.pos] {
		case '\\':
			l.pos++
		case q:
			l.pos++
			return
		case '\n':
			return
		}
	}
}

// startsString reports whether the $/@ run at pos prefixes a string literal.
func (l *lexer) startsString() bool {
	i := l.pos
	for l.at(i) == '$' || l.at(i) == '@' {
		i++
	}
	return l.at(i) == '"'
}

func (l *lexer) count(c byte) int {
	n := 0
	for l.at(l.pos+n) == c {
		n++
	}
	return n
}

// str skips any string form, lexing the code inside interpolation holes.
func (l *lexer) str() {
	dollars, verbatim := 0, false
	for ; l.at(l.pos) != '"'; l.pos++ {
		if l.src[l.pos] == '$' {
			dollars++
		} else {
			verbatim = true
		}
	}
	quotes := l.count('"')
	raw := quotes >= 3 && !verbatim
	switch {
	case raw:
		l.pos += quotes
	case dollars == 0 && !verbatim:
		l.quoted('"')
		return
	default:
		l.pos++
	}
	for l.pos < len(l.src) {
		switch c := l.src[l.pos]; {
		case c == '"' && raw:
			n := l.count('"')
			l.pos += n
			if n >= quotes {
				return
			}
		case c == '"' && verbatim && l.at(l.pos+1) == '"':
			l.pos += 2
		case c == '"':
			l.pos++
			return
		case c == '\\' && !verbatim && !raw:
			l.pos += 2
		case c == '\n' && !verbatim && !raw:
			return
		case c == '{' && dollars > 0:
			n := l.count('{')
			l.pos += n
			// A raw literal opens a hole with as many braces as it has
			// dollars; elsewhere a doubled brace is an escaped one.
			if raw && n >= dollars {
				l.run(dollars)
			} else if !raw && n%2 == 1 {
				l.run(1)
			}
		default:
			l.pos++
		}
	}
}
