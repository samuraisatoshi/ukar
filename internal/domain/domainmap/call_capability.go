package domainmap

// call_capability.go — what each language's extractor does with a call into another file
// (CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE; vault 12-Scope-Docs/CD-DOMAINMAP-CROSS-FILE-CALL-CONFORMANCE.md).

import "strings"

// CallKind is a way a call can reach code in another file.
type CallKind string

const (
	CallKindReceiver     CallKind = "receiver"       // a call on a variable whose type is declared elsewhere
	CallKindFreeOrStatic CallKind = "free-or-static" // a free function, or a static member reached by type name
)

// CallResolution says whether calls of one kind end at the callee's own name.
type CallResolution string

const (
	CallResolved      CallResolution = "resolved"
	CallUnresolved    CallResolution = "unresolved"
	CallNotApplicable CallResolution = "n/a"
)

// CallCapability is what an extractor does for one language in one mode. NoCallEdges means it
// emits no calls relation at all, which is different from emitting wrong ones.
type CallCapability struct {
	Receiver     CallResolution
	FreeOrStatic CallResolution
	NoCallEdges  bool
}

// Gaps lists the call kinds that are not resolved across files.
func (c CallCapability) Gaps() []CallKind {
	var out []CallKind
	if c.Receiver == CallUnresolved {
		out = append(out, CallKindReceiver)
	}
	if c.FreeOrStatic == CallUnresolved {
		out = append(out, CallKindFreeOrStatic)
	}
	return out
}

var (
	capResolved = CallCapability{Receiver: CallResolved, FreeOrStatic: CallResolved}
	capNone     = CallCapability{Receiver: CallUnresolved, FreeOrStatic: CallUnresolved}
	capNoEdges  = CallCapability{Receiver: CallUnresolved, FreeOrStatic: CallUnresolved, NoCallEdges: true}
)

// callCapabilities is measured by the cross-file contract suite in internal/infra/extractor, which
// fails when this table and the suite's known gaps disagree. Go is handled by mode below.
var callCapabilities = map[string]CallCapability{
	"kotlin":     capResolved,
	"python":     capNone,
	"typescript": capNone,
	"swift":      capNone,
	"cpp":        capNone,
	"csharp":     {Receiver: CallUnresolved, FreeOrStatic: CallResolved},
	"c":          {Receiver: CallNotApplicable, FreeOrStatic: CallUnresolved},
	"rust":       capNoEdges,
	"dart":       capNoEdges,
}

var callLanguageAliases = map[string]string{
	"ts": "typescript", "js": "typescript", "javascript": "typescript", "tsx": "typescript",
	"c++": "cpp", "c#": "csharp", "cs": "csharp", "py": "python", "kt": "kotlin", "rs": "rust",
}

// NormalizeCallLanguage lower-cases a root's language hint and folds the common aliases.
func NormalizeCallLanguage(language string) string {
	l := strings.ToLower(strings.TrimSpace(language))
	if canonical, ok := callLanguageAliases[l]; ok {
		return canonical
	}
	return l
}

// CallCapabilityFor returns the capability for a language and analysis mode; ok is false for a
// language the contract suite has not measured, so no claim is made about it.
func CallCapabilityFor(language string, mode ExtractMode) (CallCapability, bool) {
	l := NormalizeCallLanguage(language)
	if l == "go" {
		if mode == ExtractModeTypeCheck {
			return capResolved, true
		}
		return capNoEdges, true
	}
	c, ok := callCapabilities[l]
	return c, ok
}
