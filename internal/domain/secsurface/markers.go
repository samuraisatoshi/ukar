package secsurface

// markers.go — the marker vocabulary and the marker scan of one committed tree (CD-SECSURF-STACK-RESOLVER).
// Rules: obsidian-vault/12-Scope-Docs/CD-SECSURF-STACK-RESOLVER.md.

import (
	"bytes"
	"fmt"
	"sort"
)

// MaxMarkerRead is the largest file that a contains matcher reads. A larger file is skipped and counted.
const MaxMarkerRead = 1 << 20

// MarkerMatcher matches a tree path by glob and, when Contains is set, by file content.
type MarkerMatcher struct {
	Glob     string `yaml:"glob" json:"glob"`
	Contains string `yaml:"contains,omitempty" json:"contains,omitempty"`
}

// MarkerVocab maps a tech vocabulary id to the matchers that show the tech in a tree.
type MarkerVocab struct {
	Version int                        `yaml:"version" json:"version"`
	Markers map[string][]MarkerMatcher `yaml:"markers" json:"markers"`
	Hash    string                     `yaml:"-" json:"hash"`
}

// Validate refuses an unknown tech id, a tech with no matcher and a bad glob.
func (v MarkerVocab) Validate(knownTech func(string) bool) error {
	if len(v.Markers) == 0 {
		return fmt.Errorf("%w: marker vocabulary: no markers", ErrPackInvalid)
	}
	for _, tech := range sortedKeys(v.Markers) {
		if !knownTech(tech) {
			return fmt.Errorf("%w: marker vocabulary: %q is not a tech vocabulary id", ErrPackInvalid, tech)
		}
		if len(v.Markers[tech]) == 0 {
			return fmt.Errorf("%w: marker vocabulary: tech %s has no matcher", ErrPackInvalid, tech)
		}
		for _, m := range v.Markers[tech] {
			if m.Glob == "" {
				return fmt.Errorf("%w: marker vocabulary: tech %s: matcher with no glob", ErrPackInvalid, tech)
			}
			if err := ValidGlob(m.Glob); err != nil {
				return fmt.Errorf("%w: marker vocabulary: tech %s: %v", ErrPackInvalid, tech, err)
			}
		}
	}
	return nil
}

// TreeFile is one blob of a committed tree. OID is the git object id.
type TreeFile struct {
	Path string
	OID  string
	Size int64
}

// MarkerScan is the result of a scan: tech id to the first matching path, and the files skipped.
type MarkerScan struct {
	Hits    map[string]string `json:"hits"`
	Skipped int               `json:"skipped"`
}

// ScanMarkers matches the files against the vocabulary. read is called only for a contains matcher
// whose glob matches; a read error stops the scan (fail closed).
func ScanMarkers(v MarkerVocab, files []TreeFile, read func(TreeFile) ([]byte, error)) (MarkerScan, error) {
	sorted := append([]TreeFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	out := MarkerScan{Hits: map[string]string{}}
	skipped := map[string]bool{}
	for _, tech := range sortedKeys(v.Markers) {
		for _, f := range sorted {
			ok, skip, err := matchFile(v.Markers[tech], f, read)
			if err != nil {
				return MarkerScan{}, fmt.Errorf("marker scan: tech %s: file %s: %w", tech, f.Path, err)
			}
			if skip {
				skipped[f.Path] = true
			}
			if ok {
				out.Hits[tech] = f.Path
				break
			}
		}
	}
	out.Skipped = len(skipped)
	return out, nil
}

func matchFile(ms []MarkerMatcher, f TreeFile, read func(TreeFile) ([]byte, error)) (ok, skipped bool, err error) {
	for _, m := range ms {
		if !MatchGlob(m.Glob, f.Path) {
			continue
		}
		if m.Contains == "" {
			return true, skipped, nil
		}
		if f.Size > MaxMarkerRead {
			skipped = true
			continue
		}
		b, err := read(f)
		if err != nil {
			return false, skipped, err
		}
		if bytes.Contains(b, []byte(m.Contains)) {
			return true, skipped, nil
		}
	}
	return false, skipped, nil
}

// TreeListing is the content of one commit tree: the blobs, the submodule paths and the count of other skipped entries.
type TreeListing struct {
	Files      []TreeFile
	Submodules []string
	Skipped    int
}
