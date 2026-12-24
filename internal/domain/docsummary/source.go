package docsummary

import (
	"path"
	"strings"
)

// SourceKind is the kind of a source file. It selects the SectionExtractor.
type SourceKind string

const (
	KindMarkdown SourceKind = "markdown"
	KindGo       SourceKind = "go"
	KindText     SourceKind = "text"
)

// KindOfPath maps a file name to its kind by the extension; an unknown extension is plain text.
func KindOfPath(p string) SourceKind {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown":
		return KindMarkdown
	case ".go":
		return KindGo
	}
	return KindText
}

// Source is a document that a SourceReader resolved: the text, its kind and its hash.
// It is a value: build it with NewSource, which computes the hash.
type Source struct {
	ref  string
	path string
	kind SourceKind
	text string
	hash SourceHash
}

// NewSource checks the parts and computes the hash. The ref is the base of every range ref of the answer.
func NewSource(ref, filePath string, kind SourceKind, text string) (Source, error) {
	if strings.TrimSpace(ref) == "" {
		return Source{}, invalid("source ref is empty")
	}
	switch kind {
	case KindMarkdown, KindGo, KindText:
	default:
		return Source{}, invalid("source kind %q is not one of markdown, go, text", kind)
	}
	if strings.TrimSpace(text) == "" {
		return Source{}, invalid("source %s has no text", ref)
	}
	return Source{ref: ref, path: filePath, kind: kind, text: text, hash: HashOf(text)}, nil
}

func (s Source) Ref() string      { return s.ref }
func (s Source) Path() string     { return s.path }
func (s Source) Kind() SourceKind { return s.kind }
func (s Source) Text() string     { return s.text }
func (s Source) Hash() SourceHash { return s.hash }

// Lines is the number of lines of the text.
func (s Source) Lines() int { return strings.Count(strings.TrimSuffix(s.text, "\n"), "\n") + 1 }
