// Package extractor — java_regex_extractor.go
// JavaRegexExtractor maps Java with line regexes and brace depth, for the nocgo build (CD-DOMAINMAP-JAVA).
// It fills the shared javaFile model. It reads no calls: only the tree-sitter extractor gives calls.
package extractor

import (
	"bufio"
	"bytes"
	"context"
	"regexp"
	"strings"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
)

var _ domainmap.Extractor = (*JavaRegexExtractor)(nil)

var (
	javaPackageRE = regexp.MustCompile(`^package\s+([\w.]+)\s*;`)
	javaImportRE  = regexp.MustCompile(`^import\s+(?:static\s+)?([\w.]+(?:\.\*)?)\s*;`)
	javaTypeRE    = regexp.MustCompile(`^(?:@\w+\s+)*(?:(?:public|protected|private|abstract|static|final|sealed|non-sealed|strictfp)\s+)*(class|interface|enum|record)\s+([A-Za-z_]\w*)`)
	javaMethodRE  = regexp.MustCompile(`^(?:(?:public|protected|private|static|final|abstract|synchronized|native|default|strictfp)\s+)*(?:<[^>]*>\s+)?(?:([\w.$]+(?:<.*>)?(?:\[\])*)\s+)?([A-Za-z_]\w*)\s*\(`)
	javaExtendsRE = regexp.MustCompile(`\bextends\s+(.+?)(?:\s+implements\b|\{|$)`)
	javaImplRE    = regexp.MustCompile(`\bimplements\s+(.+?)(?:\{|$)`)
)

// javaStatementWords start a statement, never a method declaration.
var javaStatementWords = map[string]bool{
	"return": true, "new": true, "if": true, "for": true, "while": true, "switch": true, "catch": true,
	"throw": true, "else": true, "do": true, "try": true, "case": true, "assert": true, "yield": true,
}

// JavaRegexExtractor analyses Java source files with regexes.
type JavaRegexExtractor struct{}

// NewJavaRegexExtractor returns a ready-to-use JavaRegexExtractor.
func NewJavaRegexExtractor() *JavaRegexExtractor { return &JavaRegexExtractor{} }

// Extract implements domainmap.Extractor.
func (e *JavaRegexExtractor) Extract(ctx context.Context, opts domainmap.ExtractOptions) (domainmap.ExtractResult, error) {
	return javaExtract(ctx, opts, "java regex extractor", parseJavaRegex, false)
}

// javaOpen is a declaration whose body is open. typeIdx is set for a type; methodIdx is set for a method.
type javaOpen struct {
	typeIdx, methodIdx, depth int
}

type javaRegexParser struct {
	f       javaFile
	stack   []javaOpen
	pending *javaOpen
	depth   int
	inBlock bool
}

func parseJavaRegex(path string, src []byte) (javaFile, error) {
	p := &javaRegexParser{f: javaFile{path: path}}
	sc := bufio.NewScanner(bytes.NewReader(src))
	sc.Buffer(make([]byte, maxScanLineBytes), maxScanLineBytes)
	for line := 1; sc.Scan(); line++ {
		p.line(line, p.code(sc.Text()))
	}
	return p.f, sc.Err()
}

// code removes comments and the text of string and char literals, and keeps block comment state.
func (p *javaRegexParser) code(raw string) string {
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		switch {
		case p.inBlock:
			if strings.HasPrefix(raw[i:], "*/") {
				p.inBlock = false
				i++
			}
		case strings.HasPrefix(raw[i:], "//"):
			return strings.TrimSpace(b.String())
		case strings.HasPrefix(raw[i:], "/*"):
			p.inBlock = true
			i++
		case raw[i] == '"' || raw[i] == '\'':
			q := raw[i]
			for i++; i < len(raw) && raw[i] != q; i++ {
				if raw[i] == '\\' {
					i++
				}
			}
			b.WriteString(`""`)
		default:
			b.WriteByte(raw[i])
		}
	}
	return strings.TrimSpace(b.String())
}

func (p *javaRegexParser) line(n int, s string) {
	switch m := javaPackageRE.FindStringSubmatch(s); {
	case m != nil:
		p.f.pkg, p.f.pkgLine = m[1], n
	case javaImportRE.MatchString(s):
		p.f.imports = append(p.f.imports, javaImportRE.FindStringSubmatch(s)[1])
	default:
		p.declaration(n, s)
	}
	p.braces(n, s)
}

// declaration reads a type header, or a method header directly inside a type body.
func (p *javaRegexParser) declaration(n int, s string) {
	if m := javaTypeRE.FindStringSubmatch(s); m != nil {
		name := m[2]
		if top := p.topType(); top >= 0 {
			name = p.f.types[top].name + "." + name
		}
		t := javaType{name: name, isInterface: m[1] == "interface", line: n, endLine: n}
		rest := s[len(m[0]):]
		if x := javaExtendsRE.FindStringSubmatch(rest); x != nil {
			t.extends = javaSplitTypes(x[1])
		}
		if x := javaImplRE.FindStringSubmatch(rest); x != nil {
			t.implements = javaSplitTypes(x[1])
		}
		p.f.types = append(p.f.types, t)
		p.pending = &javaOpen{typeIdx: len(p.f.types) - 1, methodIdx: -1}
		return
	}
	top := p.topType()
	if top < 0 || len(p.stack) == 0 || p.stack[len(p.stack)-1].methodIdx >= 0 || p.depth != p.stack[len(p.stack)-1].depth+1 {
		return
	}
	m := javaMethodRE.FindStringSubmatch(s)
	if m == nil || javaStatementWords[m[1]] || javaStatementWords[m[2]] {
		return
	}
	t := &p.f.types[top]
	simple := t.name[strings.LastIndex(t.name, ".")+1:]
	if m[1] == "" && m[2] != simple {
		return // a name with no return type is only a constructor
	}
	t.methods = append(t.methods, javaMethod{name: m[2], line: n, endLine: n})
	if !strings.Contains(s, "{") {
		return // an abstract or interface method ends on its line
	}
	p.pending = &javaOpen{typeIdx: top, methodIdx: len(t.methods) - 1}
}

// braces opens the pending declaration at its first brace and closes a declaration when its brace closes.
func (p *javaRegexParser) braces(n int, s string) {
	for _, c := range s {
		switch c {
		case '{':
			if p.pending != nil {
				p.pending.depth = p.depth
				p.stack = append(p.stack, *p.pending)
				p.pending = nil
			}
			p.depth++
		case '}':
			p.depth--
			if k := len(p.stack) - 1; k >= 0 && p.stack[k].depth == p.depth {
				o := p.stack[k]
				if o.methodIdx >= 0 {
					p.f.types[o.typeIdx].methods[o.methodIdx].endLine = n
				} else {
					p.f.types[o.typeIdx].endLine = n
				}
				p.stack = p.stack[:k]
			}
		}
	}
}

// topType is the index of the innermost open type, or -1.
func (p *javaRegexParser) topType() int {
	for k := len(p.stack) - 1; k >= 0; k-- {
		if p.stack[k].methodIdx < 0 {
			return p.stack[k].typeIdx
		}
	}
	return -1
}

// javaSplitTypes splits a type list at the commas outside type arguments: "Map<K, V>, B" gives Map<K, V> and B.
func javaSplitTypes(s string) []string {
	var out []string
	depth, start := 0, 0
	for i, c := range s {
		switch c {
		case '<':
			depth++
		case '>':
			depth--
		case ',':
			if depth == 0 {
				out = appendNonEmpty(out, s[start:i])
				start = i + 1
			}
		}
	}
	return appendNonEmpty(out, s[start:])
}

func appendNonEmpty(out []string, s string) []string {
	if s = strings.TrimSpace(s); s != "" {
		out = append(out, s)
	}
	return out
}
