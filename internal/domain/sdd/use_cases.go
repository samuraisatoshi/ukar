package sdd

import (
	"fmt"
	"strings"
)

// CodeScaffold generates a Go domain skeleton from an SDDDocument.
// Returns a multi-file scaffold as a single annotated string (one section per
// file, separated by "// --- <filename> ---" markers).
func CodeScaffold(doc SDDDocument) string {
	var b strings.Builder

	pkg := toPackageName(doc.Title)

	fmt.Fprintf(&b, "// --- internal/domain/%s/entity.go ---\n", pkg)
	fmt.Fprintf(&b, "package %s\n\n", pkg)

	if doc.DataModels != "" {
		for _, model := range splitLines(doc.DataModels) {
			fmt.Fprintf(&b, "// %s\ntype %s struct {\n\t// TODO: define fields\n}\n\n", model, toPascalCase(model))
		}
	}

	fmt.Fprintf(&b, "// --- internal/domain/%s/ports.go ---\n", pkg)
	fmt.Fprintf(&b, "package %s\n\n", pkg)

	if doc.Interfaces != "" {
		for _, iface := range splitLines(doc.Interfaces) {
			fmt.Fprintf(&b, "// %s is a domain port — implemented by infrastructure adapters.\n", toPascalCase(iface))
			fmt.Fprintf(&b, "type %s interface {\n\t// TODO: define methods\n}\n\n", toPascalCase(iface))
		}
	}

	fmt.Fprintf(&b, "// --- internal/domain/%s/use_cases.go ---\n", pkg)
	fmt.Fprintf(&b, "package %s\n\n", pkg)

	if doc.Components != "" {
		for _, comp := range splitLines(doc.Components) {
			fmt.Fprintf(&b, "// %sUseCase executes the %s operation.\n", toPascalCase(comp), comp)
			fmt.Fprintf(&b, "func %sUseCase() error {\n\t// TODO: implement\n\treturn nil\n}\n\n", toPascalCase(comp))
		}
	}

	return b.String()
}

// SpecScaffold generates a TLA+ specification skeleton from an SDDDocument.
func SpecScaffold(doc SDDDocument) string {
	var b strings.Builder

	fmt.Fprintf(&b, "---- MODULE %s ----\n", toPascalCase(doc.Title))
	b.WriteString("EXTENDS Naturals, Sequences\n\n")

	b.WriteString("(* Variables *)\n")
	if doc.DataModels != "" {
		for _, model := range splitLines(doc.DataModels) {
			fmt.Fprintf(&b, "VARIABLE %s_state\n", toSnakeCase(model))
		}
	} else {
		b.WriteString("VARIABLE state\n")
	}
	b.WriteString("\n")

	b.WriteString("(* Initial state *)\n")
	b.WriteString("Init ==\n")
	if doc.DataModels != "" {
		for _, model := range splitLines(doc.DataModels) {
			fmt.Fprintf(&b, "    /\\ %s_state = []\n", toSnakeCase(model))
		}
	} else {
		b.WriteString("    /\\ state = []\n")
	}
	b.WriteString("\n")

	if doc.Components != "" {
		for _, comp := range splitLines(doc.Components) {
			fmt.Fprintf(&b, "(* %s operation *)\n", comp)
			fmt.Fprintf(&b, "%s ==\n    /\\ TRUE (* TODO: define transition *)\n\n", toPascalCase(comp))
		}
	}

	b.WriteString("Next == (* TODO: define next-state relation *)\n    FALSE\n\n")
	b.WriteString("Spec == Init /\\ [][Next]_<<state>>\n\n")
	b.WriteString("(* Safety invariants *)\n")
	b.WriteString("Inv == (* TODO: define invariants *)\n    TRUE\n\n")
	b.WriteString("====\n")

	return b.String()
}

// TestScaffold generates a Go test skeleton from an SDDDocument.
// Each component gets a traced test function with AC markers.
func TestScaffold(doc SDDDocument) string {
	var b strings.Builder

	pkg := toPackageName(doc.Title)

	fmt.Fprintf(&b, "package %s_test\n\n", pkg)
	b.WriteString("import \"testing\"\n\n")

	if doc.Components != "" {
		for i, comp := range splitLines(doc.Components) {
			fmt.Fprintf(&b, "// AC-%d: %s\n", i+1, comp)
			fmt.Fprintf(&b, "func Test%s(t *testing.T) {\n", toPascalCase(comp))
			b.WriteString("\tt.Helper()\n")
			fmt.Fprintf(&b, "\t// TODO: implement test for %s\n", comp)
			b.WriteString("\tt.Skip(\"not implemented\")\n")
			b.WriteString("}\n\n")
		}
	} else {
		fmt.Fprintf(&b, "func Test%s(t *testing.T) {\n", toPascalCase(doc.Title))
		b.WriteString("\t// TODO: implement\n\tt.Skip(\"not implemented\")\n}\n")
	}

	return b.String()
}

// ── helpers ───────────────────────────────────────────────────────────────────

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func toPackageName(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "_"))
}

func toSnakeCase(s string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimSpace(s), " ", "_"))
}

func toPascalCase(s string) string {
	words := strings.Fields(strings.TrimSpace(s))
	var b strings.Builder
	for _, w := range words {
		if len(w) == 0 {
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}
