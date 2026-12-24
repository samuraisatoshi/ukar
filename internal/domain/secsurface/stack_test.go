package secsurface

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func in(set ...string) func(string) bool {
	return func(s string) bool {
		for _, x := range set {
			if x == s {
				return true
			}
		}
		return false
	}
}

func testVocab() StackVocab {
	return StackVocab{
		Tech:     in("firebase", "firestore", "go", "postgres", "android"),
		Platform: in("gcp", "aws"),
		ICGType:  in("service", "firestore_database"),
		Markers: MarkerVocab{Version: 1, Hash: "mv1", Markers: map[string][]MarkerMatcher{
			"firebase": {{Glob: "firebase.json"}},
			"postgres": {{Glob: "**/go.mod", Contains: "jackc/pgx"}},
			"go":       {{Glob: "**/go.mod"}},
			"android":  {{Glob: "**/AndroidManifest.xml"}},
		}},
	}
}

func testPacks() []Pack {
	return []Pack{
		{ID: "genome", Layer: LayerGenome, File: "genome.yaml"},
		{ID: "core", Layer: LayerPlatform, Activation: Activation{Always: true}, File: "core.yaml"},
		{ID: "fb", Layer: LayerStack, Activation: Activation{Techs: []string{"firebase", "firestore"}, ICGTypes: []string{"firestore_database"}}, File: "fb.yaml"},
		{ID: "gcp", Layer: LayerPlatform, Activation: Activation{Platforms: []string{"gcp"}}, File: "gcp.yaml"},
		{ID: "run", Layer: LayerStack, Activation: Activation{ICGTypes: []string{"service"}}, File: "run.yaml"},
	}
}

func TestValidateActivation(t *testing.T) {
	cases := map[string]struct {
		p    Pack
		want string
	}{
		"no key":            {Pack{ID: "x", Layer: LayerStack, File: "x.yaml"}, "pack x (file x.yaml): no activation key"},
		"unknown tech":      {Pack{ID: "x", Layer: LayerStack, Activation: Activation{Techs: []string{"firestor"}}}, `techs: unknown name "firestor"`},
		"unknown platform":  {Pack{ID: "x", Layer: LayerPlatform, Activation: Activation{Platforms: []string{"gpc"}}}, `platforms: unknown name "gpc"`},
		"unknown icg type":  {Pack{ID: "x", Layer: LayerStack, Activation: Activation{ICGTypes: []string{"servce"}}}, `icg_types: unknown name "servce"`},
		"genome with a key": {Pack{ID: "g", Layer: LayerGenome, Activation: Activation{Always: true}}, "genome pack is always active"},
	}
	for name, tc := range cases {
		err := ValidateActivation([]Pack{tc.p}, testVocab())
		if !errors.Is(err, ErrPackInvalid) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: want %q, got %v", name, tc.want, err)
		}
	}
	dup := append(testPacks(), Pack{ID: "core", Layer: LayerStack, Activation: Activation{Always: true}, File: "core2.yaml"})
	if err := ValidateActivation(dup, testVocab()); err == nil || !strings.Contains(err.Error(), "duplicate pack id, also in file core.yaml") {
		t.Errorf("a duplicate pack id must be refused with both files, got %v", err)
	}
	if err := ValidateActivation(testPacks(), testVocab()); err != nil {
		t.Errorf("valid packs: %v", err)
	}
}

func TestResolveIsTheUnionWithSources(t *testing.T) {
	in := StackInputs{
		Commit: "c1", Techs: []string{"firestore"}, Platforms: []string{"gcp"}, PlatformSource: "deploy_target",
		ManifestTypes: []string{"service"}, ICGTypes: []string{"firestore_database"},
		Markers:      MarkerScan{Hits: map[string]string{"firebase": "firebase.json", "android": "app/AndroidManifest.xml"}, Skipped: 2},
		TechFindings: []Finding{{Kind: "unknown_tech", Value: "cobol"}},
	}
	r, err := Resolve(testPacks(), testVocab(), in)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	want := []ActivePack{
		{ID: "core", Layer: LayerPlatform, Sources: []string{"always"}},
		{ID: "fb", Layer: LayerStack, Sources: []string{"icg_type:firestore_database", "marker:firebase@firebase.json", "tech_stack:firestore"}},
		{ID: "gcp", Layer: LayerPlatform, Sources: []string{"platform:deploy_target:gcp"}},
		{ID: "genome", Layer: LayerGenome, Sources: []string{"layer:genome"}},
		{ID: "run", Layer: LayerStack, Sources: []string{"deploy_manifest:service"}},
	}
	if !reflect.DeepEqual(r.Active, want) {
		t.Errorf("active:\n got %+v\nwant %+v", r.Active, want)
	}
	wantF := []Finding{{Kind: FindingUnknownStackSurface, Value: "android"}, {Kind: "unknown_tech", Value: "cobol"}}
	if len(r.Findings) != 2 || r.Findings[0].Kind != wantF[0].Kind || r.Findings[0].Value != "android" || r.Findings[1].Value != "cobol" {
		t.Errorf("findings: %+v", r.Findings)
	}
	if !strings.Contains(r.Findings[0].Reason, "app/AndroidManifest.xml") || r.SkippedFiles != 2 {
		t.Errorf("the finding names the path, and the skipped count is kept: %+v", r)
	}
}

func TestResolveFailsClosed(t *testing.T) {
	bad := append(testPacks(), Pack{ID: "typo", Layer: LayerStack, Activation: Activation{Techs: []string{"firestor"}}})
	if _, err := Resolve(bad, testVocab(), StackInputs{Commit: "c1"}); !errors.Is(err, ErrPackInvalid) {
		t.Errorf("an unknown activation name must stop the resolution, got %v", err)
	}
	if _, err := Resolve(testPacks(), testVocab(), StackInputs{}); err == nil {
		t.Errorf("no commit must be an error")
	}
}

// TestInputsHash: a non-tree input changes the hash; the order of the inputs does not.
func TestInputsHash(t *testing.T) {
	base := StackInputs{Commit: "c1", Techs: []string{"go", "firestore"}, ICGTypes: []string{"service"}}
	h := func(in StackInputs) string {
		r, err := Resolve(testPacks(), testVocab(), in)
		if err != nil {
			t.Fatalf("resolve: %v", err)
		}
		return r.InputsHash
	}
	h0 := h(base)
	reordered := base
	reordered.Techs = []string{"firestore", "go"}
	if h(reordered) != h0 {
		t.Errorf("the order of the techs must not change the hash")
	}
	for name, mut := range map[string]func(*StackInputs){
		"techs":     func(s *StackInputs) { s.Techs = []string{"go"} },
		"platforms": func(s *StackInputs) { s.Platforms = []string{"aws"} },
		"manifests": func(s *StackInputs) { s.ManifestTypes = []string{"service"} },
		"icg types": func(s *StackInputs) { s.ICGTypes = nil },
		"vocab":     func(s *StackInputs) { s.TechVocabHash = "v2" },
		"commit":    func(s *StackInputs) { s.Commit = "c2" },
	} {
		c := base
		mut(&c)
		if h(c) == h0 {
			t.Errorf("%s: the hash must change", name)
		}
	}
}

func TestScanMarkers(t *testing.T) {
	files := []TreeFile{
		{Path: "svc/go.mod", OID: "a", Size: 40},
		{Path: "go.mod", OID: "b", Size: 40},
		{Path: "big/go.mod", OID: "c", Size: MaxMarkerRead + 1},
		{Path: "firebase.json", OID: "d", Size: 2},
	}
	blobs := map[string]string{"a": "require github.com/jackc/pgx/v5 v5.0.0", "b": "module x"}
	read := func(f TreeFile) ([]byte, error) { return []byte(blobs[f.OID]), nil }
	s, err := ScanMarkers(testVocab().Markers, files, read)
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	want := map[string]string{"firebase": "firebase.json", "go": "big/go.mod", "postgres": "svc/go.mod"}
	if !reflect.DeepEqual(s.Hits, want) || s.Skipped != 1 {
		t.Errorf("hits %v skipped %d", s.Hits, s.Skipped)
	}
	fail := func(TreeFile) ([]byte, error) { return nil, errors.New("object missing") }
	if _, err := ScanMarkers(testVocab().Markers, files, fail); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("a read error must stop the scan and name the file, got %v", err)
	}
}

func TestMarkerVocabValidate(t *testing.T) {
	v := testVocab()
	if err := v.Markers.Validate(v.Tech); err != nil {
		t.Fatalf("valid: %v", err)
	}
	bad := MarkerVocab{Markers: map[string][]MarkerMatcher{"cobol": {{Glob: "*.cbl"}}}}
	if err := bad.Validate(v.Tech); err == nil || !strings.Contains(err.Error(), "cobol") {
		t.Errorf("an unknown tech must be refused, got %v", err)
	}
	bad = MarkerVocab{Markers: map[string][]MarkerMatcher{"go": {{Glob: "["}}}}
	if err := bad.Validate(v.Tech); err == nil {
		t.Errorf("a bad glob must be refused")
	}
}
