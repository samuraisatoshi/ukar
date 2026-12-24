package extractor_test

// ts_ts_extractor_test.go — unit tests for TSTSFileExtractor covering the
// CD-DOMAINMAP-TS-VUE gaps: object-literal method properties and arrow/function
// consts (the module-API shape that produced empty domain maps in Vue/frontend code).

import (
	"strings"
	"testing"

	"github.com/samuraisatoshi/ukar/internal/domain/domainmap"
	"github.com/samuraisatoshi/ukar/internal/infra/extractor"
)

// hasEntitySuffix reports whether any extracted entity FQN ends with suffix.
func hasEntitySuffix(ents []domainmap.CodeEntity, suffix string) bool {
	for _, e := range ents {
		if strings.HasSuffix(e.FQN, suffix) {
			return true
		}
	}
	return false
}

func fqnList(ents []domainmap.CodeEntity) []string {
	out := make([]string, 0, len(ents))
	for _, e := range ents {
		out = append(out, e.FQN)
	}
	return out
}

func TestTSTS_ObjectLiteralMethodsAndArrowConst(t *testing.T) {
	src := []byte(`
import { http } from "./http";

export const tenantApi = {
  create(payload) { return http.post("/t", payload); },
  update: (id, p) => http.put("/t/" + id, p),
};

export const bootstrap = () => tenantApi.create({});
`)
	res, err := extractor.NewTSTSFileExtractor().ExtractFile("src/api/tenant.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	for _, suf := range []string{".tenantApi", ".tenantApi.create", ".tenantApi.update", ".bootstrap"} {
		if !hasEntitySuffix(res.Entities, suf) {
			t.Errorf("missing entity with suffix %q; got %v", suf, fqnList(res.Entities))
		}
	}
	// The object-literal methods must reference their parent so the API surface
	// survives finalize's prune of isolated nodes.
	var apiFQN, createFQN string
	for _, e := range res.Entities {
		switch {
		case strings.HasSuffix(e.FQN, ".tenantApi"):
			apiFQN = e.FQN
		case strings.HasSuffix(e.FQN, ".tenantApi.create"):
			createFQN = e.FQN
		}
	}
	found := false
	for _, rel := range res.Relations {
		if rel.From == createFQN && rel.To == apiFQN && rel.Kind == domainmap.RelationKindReferences {
			found = true
		}
	}
	if !found {
		t.Errorf("expected References %s→%s so the object survives prune", createFQN, apiFQN)
	}
}

// TestTSTS_EndLineCapturesFullBody: CD-DOMAINMAP-ENDLINE. A multi-line
// function/class body must persist EndLine at its real closing brace, not
// just Line (start) — the whole point of this field is driving multi-line
// symbol replacement (file.edit-symbol) without a live LSP round-trip.
func TestTSTS_EndLineCapturesFullBody(t *testing.T) {
	src := []byte(`// line 1
export class Greeter {
  greet(name) {
    return "hello " + name;
  }
  farewell(name) {
    return "bye " + name;
  }
}
`)
	res, err := extractor.NewTSTSFileExtractor().ExtractFile("src/greet.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	var classEnt, greetEnt *domainmap.CodeEntity
	for i := range res.Entities {
		e := &res.Entities[i]
		switch {
		case strings.HasSuffix(e.FQN, ".Greeter") && e.Kind == domainmap.EntityKindStruct:
			classEnt = e
		case strings.HasSuffix(e.FQN, ".Greeter.greet"):
			greetEnt = e
		}
	}
	if classEnt == nil {
		t.Fatalf("Greeter class entity not found; got %v", fqnList(res.Entities))
	}
	// class Greeter spans lines 2-9 (closing brace on line 9).
	if classEnt.EndLine != 9 {
		t.Errorf("Greeter.EndLine = %d, want 9 (real closing brace line)", classEnt.EndLine)
	}
	if classEnt.EndLine <= classEnt.Line {
		t.Errorf("Greeter EndLine (%d) must be > Line (%d) for a multi-line body", classEnt.EndLine, classEnt.Line)
	}

	if greetEnt == nil {
		t.Fatalf("greet method entity not found; got %v", fqnList(res.Entities))
	}
	// method greet spans lines 3-5.
	if greetEnt.EndLine != 5 {
		t.Errorf("greet.EndLine = %d, want 5 (real closing brace line)", greetEnt.EndLine)
	}
	if greetEnt.EndLine <= greetEnt.Line {
		t.Errorf("greet EndLine (%d) must be > Line (%d) for a multi-line body", greetEnt.EndLine, greetEnt.Line)
	}
}

func TestTSTS_VueSFC(t *testing.T) {
	src := []byte("<template>\n" +
		"  <div>{{ title }}</div>\n" +
		"</template>\n" +
		"\n" +
		"<script setup lang=\"ts\">\n" +
		"import { ref } from \"vue\";\n" +
		"\n" +
		"export const tenantApi = {\n" +
		"  create(p) { return http.post(\"/t\", p); },\n" +
		"};\n" +
		"\n" +
		"function useTitle() { return ref(\"hi\"); }\n" +
		"</script>\n" +
		"\n" +
		"<style scoped>.x{}</style>\n")
	res, err := extractor.NewTSTSFileExtractor().ExtractFile("src/components/Tenant.vue", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	for _, suf := range []string{".tenantApi", ".tenantApi.create", ".useTitle"} {
		if !hasEntitySuffix(res.Entities, suf) {
			t.Errorf("missing entity %q in .vue SFC; got %v", suf, fqnList(res.Entities))
		}
	}
	// Line numbers must map back to the .vue file (script content starts at file
	// line 5), not to the extracted script substring.
	for _, e := range res.Entities {
		if strings.HasSuffix(e.FQN, ".tenantApi") && e.Line < 6 {
			t.Errorf("expected .vue line offset applied (tenantApi at file line ~8), got %d", e.Line)
		}
	}
}

func TestTSTS_ArrowConstCallAttribution(t *testing.T) {
	src := []byte(`
function target() {}
export const caller = () => { target(); };
`)
	res, err := extractor.NewTSTSFileExtractor().ExtractFile("src/mod.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}
	// The call inside the arrow const must be attributed to the const, not dropped.
	var callerFQN, targetFQN string
	for _, e := range res.Entities {
		if strings.HasSuffix(e.FQN, ".caller") {
			callerFQN = e.FQN
		}
		if strings.HasSuffix(e.FQN, ".target") {
			targetFQN = e.FQN
		}
	}
	if callerFQN == "" || targetFQN == "" {
		t.Fatalf("caller/target entities missing; got %v", fqnList(res.Entities))
	}
	found := false
	for _, rel := range res.Relations {
		if rel.From == callerFQN && rel.To == targetFQN && rel.Kind == domainmap.RelationKindCalls {
			found = true
		}
	}
	if !found {
		t.Errorf("expected Calls %s→%s (arrow-const call attribution)", callerFQN, targetFQN)
	}
}

// TestTSTS_ImplementsRelation_NotMarkedVerified is the negative counterpart
// of go_extractor_test.go's TestGoExtractor_TypeCheck_ImplementsRelation_MarkedVerified:
// a tree-sitter "implements" edge is purely syntactic (no type-checker ever
// confirmed the class actually satisfies the interface) and must NOT carry
// the verified-by-typecheck provenance marker query_service.Implementors
// relies on, even though its Confidence is domainmap.ConfidenceExtracted
// (1.0) — the SAME value a genuinely type-checker-verified Go edge uses
// (CD-DOMAINMAP-SCOPE-OVERLAP-RESIDUALS round-2 review Critical: Confidence
// alone cannot distinguish the two).
func TestTSTS_ImplementsRelation_NotMarkedVerified(t *testing.T) {
	src := []byte(`
export interface Repo {
  get(id: string): string;
}

export class Store implements Repo {
  get(id: string): string { return id; }
}
`)
	res, err := extractor.NewTSTSFileExtractor().ExtractFile("src/store.ts", src, "ws1")
	if err != nil {
		t.Fatalf("ExtractFile: %v", err)
	}

	var found bool
	for _, rel := range res.Relations {
		if rel.Kind == domainmap.RelationKindImplements && strings.HasSuffix(rel.To, ".Repo") {
			found = true
			if v, ok := rel.Metadata[domainmap.MetadataKeyVerifiedBy]; ok {
				t.Errorf("tree-sitter implements edge must NOT carry verification metadata, got %q=%q",
					domainmap.MetadataKeyVerifiedBy, v)
			}
			if rel.Confidence != domainmap.ConfidenceExtracted {
				t.Errorf("expected Confidence=%v, got %v", domainmap.ConfidenceExtracted, rel.Confidence)
			}
		}
	}
	if !found {
		t.Fatalf("expected an implements relation to .Repo; got relations: %v", res.Relations)
	}
}
