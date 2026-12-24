package secsurfaceinfra

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	icgapp "github.com/samuraisatoshi/ukar/internal/app/icg"
	"github.com/samuraisatoshi/ukar/internal/domain/secsurface"
	"github.com/samuraisatoshi/ukar/internal/ontology"
)

func knownClass(c string) bool { return c == "datastore" || c == "endpoint" || c == "container" }

const goodPack = `id: p
version: "1"
layer: stack
checks:
  c1: {class: datastore, severity: high, rationale: r, fix: f, detector: {kind: file_rule, params: {glob: "*.json", mode: forbid, regex: x}}}
`

func TestLoaderRejectsEachBadFile(t *testing.T) {
	cases := map[string]struct {
		files fstest.MapFS
		want  []string
	}{
		"unknown detector kind": {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(goodPack, "file_rule", "llm_judge", 1))}},
			[]string{"file bad.yaml", "check c1", "unknown detector kind"}},
		"missing check field": {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(goodPack, "severity: high, ", "", 1))}},
			[]string{"file bad.yaml", "check c1", "missing field severity"}},
		"missing pack field": {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(goodPack, "version: \"1\"\n", "", 1))}},
			[]string{"file bad.yaml", "pack p", "missing field version"}},
		"duplicate pack id": {fstest.MapFS{"a.yaml": {Data: []byte(goodPack)}, "b.yaml": {Data: []byte(strings.Replace(goodPack, "c1:", "c2:", 1))}},
			[]string{"file b.yaml", "pack p", "duplicate pack id, also in file a.yaml"}},
		"duplicate id across files": {fstest.MapFS{"a.yaml": {Data: []byte(goodPack)}, "b.yaml": {Data: []byte(strings.Replace(goodPack, "id: p", "id: q", 1))}},
			[]string{"file b.yaml", "check c1", "also in file a.yaml"}},
		"duplicate id in one file": {fstest.MapFS{"bad.yaml": {Data: []byte(goodPack + "  c1: {class: datastore, severity: low, rationale: r, detector: {kind: snyk}}\n")}},
			[]string{"file bad.yaml", "already defined"}},
		"misspelled check key": {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(goodPack, "severity: high", "sevrity: high", 1))}},
			[]string{"file bad.yaml", "check c1", "sevrity"}},
		"unknown key": {fstest.MapFS{"bad.yaml": {Data: []byte(goodPack + "owner: me\n")}},
			[]string{"file bad.yaml", "pack level", "owner"}},
		"critical attestation": {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(strings.Replace(goodPack, "high", "critical", 1), "file_rule", "attestation", 1))}},
			[]string{"file bad.yaml", "check c1", "machine detector"}},
		"not a yaml file":    {fstest.MapFS{"genome.yml": {Data: []byte(goodPack)}}, []string{"file genome.yml", "not a *.yaml"}},
		"empty folder":       {fstest.MapFS{}, []string{"empty"}},
		"unknown class":      {fstest.MapFS{"bad.yaml": {Data: []byte(strings.Replace(goodPack, "class: datastore", "class: widget", 1))}}, []string{"file bad.yaml", "check c1", "unknown class"}},
		"pack with no check": {fstest.MapFS{"bad.yaml": {Data: []byte("id: p\nversion: \"1\"\nlayer: stack\nchecks: {}\n")}}, []string{"file bad.yaml", "pack p", "no checks"}},
	}
	for name, tc := range cases {
		_, err := NewPackLoader(tc.files, knownClass).Load()
		if !errors.Is(err, secsurface.ErrPackInvalid) {
			t.Errorf("%s: want ErrPackInvalid, got %v", name, err)
			continue
		}
		for _, w := range tc.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %q must name %q", name, err, w)
			}
		}
	}
}

func TestLoaderMissingFolderFailsClosed(t *testing.T) {
	if _, err := NewDirPackLoader(filepath.Join(t.TempDir(), "absent"), knownClass).Load(); !errors.Is(err, secsurface.ErrPackInvalid) {
		t.Errorf("a missing folder must be an error, got %v", err)
	}
}

// TestLoaderGolden: the valid pack loads to the golden JSON. UKAR_UPDATE_GOLDEN=1 writes it.
func TestLoaderGolden(t *testing.T) {
	set, err := NewDirPackLoader(filepath.Join("testdata", "valid"), knownClass).Load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got, err := json.MarshalIndent(set.Packs, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", "valid.golden.json")
	if os.Getenv("UKAR_UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("write golden: %v", err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("the loaded pack differs from %s (%v)", path, err)
	}
	if len(set.Hash) != 64 {
		t.Errorf("hash: %q", set.Hash)
	}
}

// TestLoaderHashFollowsTheBytes: a pack changed with no version bump changes the hash.
func TestLoaderHashFollowsTheBytes(t *testing.T) {
	a, err1 := NewPackLoader(fstest.MapFS{"p.yaml": {Data: []byte(goodPack)}}, knownClass).Load()
	b, err2 := NewPackLoader(fstest.MapFS{"p.yaml": {Data: []byte(strings.Replace(goodPack, "rationale: r", "rationale: r2", 1))}}, knownClass).Load()
	if err1 != nil || err2 != nil || a.Hash == b.Hash {
		t.Errorf("the hash must follow the bytes: %v %v %s %s", err1, err2, a.Hash, b.Hash)
	}
}

// TestRealPacksLoad: config/security-surface loads against the real TBox, and the genome has its 7 principles.
func TestRealPacksLoad(t *testing.T) {
	tb, err := icgapp.ParseTBox(ontology.TBoxYAML)
	if err != nil {
		t.Fatalf("tbox: %v", err)
	}
	set, err := NewDirPackLoader(filepath.Join("..", "..", "..", DefaultPackDir), tb.KnownClass).Load()
	if err != nil {
		t.Fatalf("the real packs must load: %v", err)
	}
	for _, p := range set.Packs {
		if p.ID == "genome" {
			if p.Layer != secsurface.LayerGenome || len(p.Checks) != 7 {
				t.Errorf("genome: layer %s, %d checks", p.Layer, len(p.Checks))
			}
			return
		}
	}
	t.Errorf("the genome pack is missing")
}
