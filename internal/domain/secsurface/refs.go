package secsurface

// refs.go — the pinned reference ids of the security ontology (CD-SECSURF-ONTOLOGY).
// The app layer loads the file only when its SHA-256 equals the pin.

import "sort"

// RefFamily is one standard: its version as read on the official source, and the labels by id.
type RefFamily struct {
	Version string            `yaml:"version" json:"version"`
	Source  string            `yaml:"source" json:"source"`
	IDs     map[string]string `yaml:"ids" json:"ids"`
}

// References holds the families by name. A check names a ref as "<family>/<id>", for example "cwe/CWE-284".
type References struct {
	Version  int                  `yaml:"version" json:"version"`
	Families map[string]RefFamily `yaml:"families" json:"families"`
}

// Has reports whether ref is in the file.
func (r References) Has(ref string) bool {
	fam, id, ok := splitRef(ref)
	if !ok {
		return false
	}
	_, has := r.Families[fam].IDs[id]
	return has
}

// All gives every ref in the file in sorted order.
func (r References) All() []string {
	var out []string
	for fam, f := range r.Families {
		for id := range f.IDs {
			out = append(out, fam+"/"+id)
		}
	}
	sort.Strings(out)
	return out
}

func splitRef(ref string) (string, string, bool) {
	for i := 0; i < len(ref); i++ {
		if ref[i] == '/' {
			return ref[:i], ref[i+1:], i > 0 && i < len(ref)-1
		}
	}
	return "", "", false
}
